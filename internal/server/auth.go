package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/kewalaka/recipe-lab/internal/store"
	"golang.org/x/oauth2"
)

const (
	sessionCookieName    = "recipelab_session"
	oauthStateCookieName = "recipelab_oauth_state"
	sessionDuration      = 30 * 24 * time.Hour
	oauthStateDuration   = 10 * time.Minute
	googleIssuerURL      = "https://accounts.google.com"
)

type OIDCIdentity struct {
	Email         string
	EmailVerified bool
}

type OIDCAuthenticator interface {
	AuthCodeURL(state string) string
	ExchangeAndVerify(ctx context.Context, code string) (OIDCIdentity, error)
}

type googleOIDCAuthenticator struct {
	oauth2Config *oauth2.Config
	verifier     *oidc.IDTokenVerifier
}

func NewGoogleOIDCAuthenticator(ctx context.Context, clientID, clientSecret, redirectURL string) (OIDCAuthenticator, error) {
	provider, err := oidc.NewProvider(ctx, googleIssuerURL)
	if err != nil {
		return nil, fmt.Errorf("init google oidc provider: %w", err)
	}
	cfg := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
	}
	verifier := provider.Verifier(&oidc.Config{ClientID: clientID})
	return &googleOIDCAuthenticator{
		oauth2Config: cfg,
		verifier:     verifier,
	}, nil
}

func (g *googleOIDCAuthenticator) AuthCodeURL(state string) string {
	return g.oauth2Config.AuthCodeURL(state)
}

func (g *googleOIDCAuthenticator) ExchangeAndVerify(ctx context.Context, code string) (OIDCIdentity, error) {
	token, err := g.oauth2Config.Exchange(ctx, code)
	if err != nil {
		return OIDCIdentity{}, fmt.Errorf("exchange oidc code: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return OIDCIdentity{}, errors.New("missing id_token in oidc response")
	}
	idToken, err := g.verifier.Verify(ctx, rawIDToken)
	if err != nil {
		return OIDCIdentity{}, fmt.Errorf("verify id_token: %w", err)
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return OIDCIdentity{}, fmt.Errorf("parse id_token claims: %w", err)
	}
	return OIDCIdentity{
		Email:         claims.Email,
		EmailVerified: claims.EmailVerified,
	}, nil
}

type sessionClaims struct {
	Email string `json:"email"`
	Exp   int64  `json:"exp"`
}

func (s *Server) signSession(email string, now time.Time) (string, error) {
	if s.cfg.SessionSecret == "" {
		return "", errors.New("SESSION_SECRET is not configured")
	}
	payload, err := json.Marshal(sessionClaims{
		Email: strings.ToLower(strings.TrimSpace(email)),
		Exp:   now.Add(sessionDuration).Unix(),
	})
	if err != nil {
		return "", err
	}
	encodedPayload := base64.RawURLEncoding.EncodeToString(payload)
	mac := computeHMAC(encodedPayload, s.cfg.SessionSecret)
	return encodedPayload + "." + base64.RawURLEncoding.EncodeToString(mac), nil
}

func (s *Server) verifySession(value string, now time.Time) (sessionClaims, bool) {
	if s.cfg.SessionSecret == "" {
		return sessionClaims{}, false
	}
	encodedPayload, encodedSig, ok := strings.Cut(value, ".")
	if !ok || encodedPayload == "" || encodedSig == "" {
		return sessionClaims{}, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil {
		return sessionClaims{}, false
	}
	expected := computeHMAC(encodedPayload, s.cfg.SessionSecret)
	if !hmac.Equal(sig, expected) {
		return sessionClaims{}, false
	}
	rawPayload, err := base64.RawURLEncoding.DecodeString(encodedPayload)
	if err != nil {
		return sessionClaims{}, false
	}
	var claims sessionClaims
	if err := json.Unmarshal(rawPayload, &claims); err != nil {
		return sessionClaims{}, false
	}
	if claims.Email == "" || now.Unix() >= claims.Exp {
		return sessionClaims{}, false
	}
	return claims, true
}

func computeHMAC(data, secret string) []byte {
	h := hmac.New(sha256.New, []byte(secret))
	_, _ = h.Write([]byte(data))
	return h.Sum(nil)
}

func randomToken(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Server) isSecureCookie() bool {
	return s.cfg.AppEnv == "prod"
}

func (s *Server) setSessionCookie(w http.ResponseWriter, email string) error {
	now := s.now()
	val, err := s.signSession(email, now)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    val,
		Path:     "/",
		Expires:  now.Add(sessionDuration),
		MaxAge:   int(sessionDuration.Seconds()),
		HttpOnly: true,
		Secure:   s.isSecureCookie(),
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func (s *Server) clearCookie(w http.ResponseWriter, name, path string) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.isSecureCookie(),
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	s.clearCookie(w, sessionCookieName, "/")
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if s.cfg.OIDC == nil {
		writeError(w, http.StatusServiceUnavailable, "google oidc is not configured")
		return
	}
	state, err := randomToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate oauth state")
		return
	}
	now := s.now()
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    state,
		Path:     "/api/auth/",
		Expires:  now.Add(oauthStateDuration),
		MaxAge:   int(oauthStateDuration.Seconds()),
		HttpOnly: true,
		Secure:   s.isSecureCookie(),
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, s.cfg.OIDC.AuthCodeURL(state), http.StatusFound)
}

func (s *Server) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	if s.cfg.OIDC == nil {
		writeError(w, http.StatusServiceUnavailable, "google oidc is not configured")
		return
	}
	stateCookie, err := r.Cookie(oauthStateCookieName)
	queryState := r.URL.Query().Get("state")
	if err != nil || stateCookie.Value == "" || queryState == "" ||
		subtle.ConstantTimeCompare([]byte(stateCookie.Value), []byte(queryState)) != 1 {
		writeError(w, http.StatusBadRequest, "invalid oauth state")
		return
	}

	// Clear one-time state cookie immediately.
	s.clearCookie(w, oauthStateCookieName, "/api/auth/")

	code := r.URL.Query().Get("code")
	if code == "" {
		writeError(w, http.StatusBadRequest, "missing oauth code")
		return
	}

	identity, err := s.cfg.OIDC.ExchangeAndVerify(r.Context(), code)
	if err != nil {
		s.logger.Warn("oidc callback verification failed", "error", err)
		writeError(w, http.StatusUnauthorized, "oidc verification failed")
		return
	}
	if !identity.EmailVerified {
		writeError(w, http.StatusForbidden, "email not verified")
		return
	}

	member, err := s.store.GetHouseholdMember(r.Context(), identity.Email)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusForbidden, "not a household member")
			return
		}
		s.logger.Error("failed to look up household member during oidc callback", "error", err)
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}

	if err := s.setSessionCookie(w, member.Email); err != nil {
		s.logger.Error("failed to sign session cookie", "error", err)
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if _, err := r.Cookie(sessionCookieName); err == nil {
		if !s.verifyCSRF(r) {
			writeError(w, http.StatusForbidden, "csrf check failed")
			return
		}
	}
	s.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func isStateChangingMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

func (s *Server) verifyCSRF(r *http.Request) bool {
	if !isStateChangingMethod(r.Method) {
		return true
	}
	if strings.TrimSpace(r.Header.Get("X-Requested-With")) != "" {
		return true
	}

	expectedOrigin := s.expectedOrigin(r)
	if expectedOrigin == "" {
		return false
	}

	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		return normalizeOrigin(origin) == expectedOrigin
	}
	if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
		return normalizeOrigin(referer) == expectedOrigin
	}
	return false
}

func (s *Server) expectedOrigin(r *http.Request) string {
	if strings.TrimSpace(s.cfg.PublicBaseURL) != "" {
		return normalizeOrigin(s.cfg.PublicBaseURL)
	}
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	if host == "" {
		return ""
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + strings.ToLower(host)
}

func normalizeOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
}
