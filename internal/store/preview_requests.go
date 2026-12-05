package store

import (
	"context"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
)

type PreviewRequest struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Email        string `json:"email"`
	ReferralCode string `json:"referral_code"`
	CreatedAt    string `json:"created_at"`
}

type CreatePreviewRequestInput struct {
	Name         string
	Email        string
	ReferralCode string
}

func (s *Store) CreatePreviewRequest(ctx context.Context, in CreatePreviewRequestInput) (PreviewRequest, error) {
	name := strings.TrimSpace(in.Name)
	email := strings.ToLower(strings.TrimSpace(in.Email))
	referralCode := strings.TrimSpace(in.ReferralCode)

	if name == "" {
		return PreviewRequest{}, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	if len(name) > 120 {
		return PreviewRequest{}, fmt.Errorf("%w: name must be 120 characters or fewer", ErrInvalidInput)
	}
	if email == "" {
		return PreviewRequest{}, fmt.Errorf("%w: email is required", ErrInvalidInput)
	}
	if len(email) > 254 {
		return PreviewRequest{}, fmt.Errorf("%w: email is too long", ErrInvalidInput)
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || !isValidEmailDomain(email) {
		return PreviewRequest{}, fmt.Errorf("%w: valid email is required", ErrInvalidInput)
	}
	if len(referralCode) > 64 {
		return PreviewRequest{}, fmt.Errorf("%w: referral_code must be 64 characters or fewer", ErrInvalidInput)
	}

	req := PreviewRequest{
		ID:           uuid.NewString(),
		Name:         name,
		Email:        email,
		ReferralCode: referralCode,
		CreatedAt:    s.now().UTC().Format(time.RFC3339),
	}

	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO preview_requests (id, name, email, referral_code, created_at)
		VALUES (?, ?, ?, ?, ?)
	`, req.ID, req.Name, req.Email, req.ReferralCode, req.CreatedAt); err != nil {
		return PreviewRequest{}, fmt.Errorf("insert preview request: %w", err)
	}

	return req, nil
}

func (s *Store) ListPreviewRequests(ctx context.Context) ([]PreviewRequest, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, email, referral_code, created_at
		FROM preview_requests
		ORDER BY created_at DESC, id DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list preview requests: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]PreviewRequest, 0)
	for rows.Next() {
		var item PreviewRequest
		if err := rows.Scan(&item.ID, &item.Name, &item.Email, &item.ReferralCode, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan preview request: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate preview requests: %w", err)
	}
	return items, nil
}

func isValidEmailDomain(email string) bool {
	at := strings.LastIndexByte(email, '@')
	if at <= 0 || at >= len(email)-1 {
		return false
	}
	domain := email[at+1:]
	if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") || strings.Contains(domain, "..") {
		return false
	}
	return strings.Contains(domain, ".")
}
