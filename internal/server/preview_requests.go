package server

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kewalaka/recipe-lab/internal/store"
)

const (
	previewRequestMaxBytes      = 4 << 10 // 4 KiB
	previewRequestRateLimit     = 5
	previewRequestRateWindow    = 15 * time.Minute
	previewRequestMaxTrackedIPs = 2048
)

type previewRateLimiter struct {
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newPreviewRateLimiter() *previewRateLimiter {
	return &previewRateLimiter{
		buckets: make(map[string][]time.Time),
	}
}

func (l *previewRateLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	cutoff := now.Add(-previewRequestRateWindow)

	if len(l.buckets) >= previewRequestMaxTrackedIPs {
		for k, times := range l.buckets {
			kept := pruneTimes(times, cutoff)
			if len(kept) == 0 {
				delete(l.buckets, k)
			} else {
				l.buckets[k] = kept
			}
		}
		if len(l.buckets) >= previewRequestMaxTrackedIPs {
			clear(l.buckets)
		}
	}

	recent := pruneTimes(l.buckets[key], cutoff)
	if len(recent) >= previewRequestRateLimit {
		l.buckets[key] = recent
		return false
	}
	l.buckets[key] = append(recent, now)
	return true
}

func pruneTimes(times []time.Time, cutoff time.Time) []time.Time {
	if len(times) == 0 {
		return nil
	}
	kept := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	return kept
}

func clientIP(r *http.Request) string {
	if cfIP := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cfIP != "" {
		return cfIP
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			if ip := strings.TrimSpace(first); ip != "" {
				return ip
			}
		} else {
			return xff
		}
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	if addr := strings.TrimSpace(r.RemoteAddr); addr != "" {
		return addr
	}
	return "unknown"
}

type createPreviewRequestPayload struct {
	Name         string `json:"name"`
	Email        string `json:"email"`
	ReferralCode string `json:"referral_code"`
	Website      string `json:"website"` // honeypot
}

func (s *Server) handleCreatePreviewRequest(w http.ResponseWriter, r *http.Request) {
	if !s.verifyCSRF(r) {
		writeError(w, http.StatusForbidden, "csrf check failed")
		return
	}

	if !s.previewLimiter.allow(clientIP(r), s.now()) {
		writeError(w, http.StatusTooManyRequests, "too many preview requests; please try again later")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, previewRequestMaxBytes)
	defer func() { _ = r.Body.Close() }()

	var payload createPreviewRequestPayload
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request body")
		return
	}

	// Honeypot field: silently accept bot submissions without persisting.
	if strings.TrimSpace(payload.Website) != "" {
		writeJSON(w, http.StatusCreated, map[string]string{
			"status": "received",
		})
		return
	}

	created, err := s.store.CreatePreviewRequest(r.Context(), store.CreatePreviewRequestInput{
		Name:         payload.Name,
		Email:        payload.Email,
		ReferralCode: payload.ReferralCode,
	})
	if err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), store.ErrInvalidInput.Error()+": "))
			return
		}
		s.logger.Error("failed to save preview request", "error", err)
		writeError(w, http.StatusInternalServerError, "could not save preview request")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]string{
		"id":     created.ID,
		"status": "received",
	})
}

func (s *Server) handleListPreviewRequests(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListPreviewRequests(r.Context())
	if err != nil {
		s.logger.Error("failed to list preview requests", "error", err)
		writeError(w, http.StatusInternalServerError, "could not list preview requests")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"preview_requests": items,
	})
}
