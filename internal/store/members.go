package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidInput = errors.New("invalid input")
)

type HouseholdMember struct {
	ID              string `json:"id,omitempty"`
	Email           string `json:"email"`
	DisplayName     string `json:"display_name"`
	WakeLockDefault bool   `json:"wake_lock_default"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

// OpaqueID returns the member's persisted random UUID identifier (never raw email or email-derived PII).
func (m HouseholdMember) OpaqueID() string {
	trimmed := strings.TrimSpace(m.ID)
	if trimmed == "" {
		return ""
	}
	if _, err := uuid.Parse(trimmed); err != nil {
		return ""
	}
	return trimmed
}

func ParseAllowedEmails(raw string) []string {
	return normalizeEmails(strings.Split(raw, ","))
}

func normalizeEmails(rawEmails []string) []string {
	seen := make(map[string]struct{}, len(rawEmails))
	out := make([]string, 0, len(rawEmails))
	for _, raw := range rawEmails {
		email := strings.ToLower(strings.TrimSpace(raw))
		if email == "" {
			continue
		}
		if _, exists := seen[email]; exists {
			continue
		}
		seen[email] = struct{}{}
		out = append(out, email)
	}
	return out
}

func defaultDisplayName(email string) string {
	local, _, _ := strings.Cut(email, "@")
	if local == "" {
		return email
	}
	return strings.ToUpper(local[:1]) + local[1:]
}

func (s *Store) SyncHouseholdMembers(ctx context.Context, rawEmails []string) error {
	emails := normalizeEmails(rawEmails)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin sync household members tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	now := time.Now().UTC().Format(time.RFC3339)
	for _, email := range emails {
		memberID := uuid.NewString()
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO household_members (id, email, display_name, wake_lock_default, created_at, updated_at)
			VALUES (?, ?, ?, 1, ?, ?)
		`, memberID, email, defaultDisplayName(email), now, now); err != nil {
			return fmt.Errorf("insert household member %q: %w", email, err)
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE household_members
			SET id = ?
			WHERE email = ? AND (id = '' OR id IS NULL)
		`, memberID, email); err != nil {
			return fmt.Errorf("backfill household member id %q: %w", email, err)
		}
	}

	if len(emails) == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM household_members`); err != nil {
			return fmt.Errorf("clear household members: %w", err)
		}
	} else {
		placeholders := make([]string, len(emails))
		args := make([]any, len(emails))
		for i, email := range emails {
			placeholders[i] = "?"
			args[i] = email
		}
		query := fmt.Sprintf("DELETE FROM household_members WHERE email NOT IN (%s)", strings.Join(placeholders, ","))
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			return fmt.Errorf("prune household members: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit sync household members tx: %w", err)
	}
	return nil
}

func (s *Store) GetHouseholdMember(ctx context.Context, email string) (HouseholdMember, error) {
	normalized := strings.ToLower(strings.TrimSpace(email))
	var m HouseholdMember
	var wakeLock int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, email, display_name, wake_lock_default, created_at, updated_at
		FROM household_members
		WHERE email = ?
	`, normalized).Scan(&m.ID, &m.Email, &m.DisplayName, &wakeLock, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return HouseholdMember{}, ErrNotFound
	}
	if err != nil {
		return HouseholdMember{}, fmt.Errorf("get household member: %w", err)
	}
	m.WakeLockDefault = wakeLock != 0
	return m, nil
}

type UpdateProfileInput struct {
	DisplayName     *string
	WakeLockDefault *bool
}

func (s *Store) UpdateMemberProfile(ctx context.Context, email string, in UpdateProfileInput) (HouseholdMember, error) {
	normalized := strings.ToLower(strings.TrimSpace(email))

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return HouseholdMember{}, fmt.Errorf("begin update member profile tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var m HouseholdMember
	var wakeLock int
	err = tx.QueryRowContext(ctx, `
		SELECT id, email, display_name, wake_lock_default, created_at, updated_at
		FROM household_members
		WHERE email = ?
	`, normalized).Scan(&m.ID, &m.Email, &m.DisplayName, &wakeLock, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return HouseholdMember{}, ErrNotFound
	}
	if err != nil {
		return HouseholdMember{}, fmt.Errorf("select household member for update: %w", err)
	}

	if in.DisplayName != nil {
		trimmed := strings.TrimSpace(*in.DisplayName)
		if trimmed == "" {
			return HouseholdMember{}, fmt.Errorf("%w: display_name is required", ErrInvalidInput)
		}
		m.DisplayName = trimmed
	}
	if in.WakeLockDefault != nil {
		wakeLock = boolToInt(*in.WakeLockDefault)
	}
	m.WakeLockDefault = wakeLock != 0

	now := time.Now().UTC().Format(time.RFC3339)
	m.UpdatedAt = now
	if _, err := tx.ExecContext(ctx, `
		UPDATE household_members
		SET display_name = ?, wake_lock_default = ?, updated_at = ?
		WHERE email = ?
	`, m.DisplayName, wakeLock, now, normalized); err != nil {
		return HouseholdMember{}, fmt.Errorf("update household member: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return HouseholdMember{}, fmt.Errorf("commit update member profile tx: %w", err)
	}
	return m, nil
}
