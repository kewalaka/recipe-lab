package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/kewalaka/recipe-lab/internal/server"
	"github.com/kewalaka/recipe-lab/internal/store"
)

func TestOriginVerifyAndProdStartupGuard(t *testing.T) {
	s := newTestStore(t, "stu@example.com")

	t.Run("refuses to start when APP_ENV is empty or unrecognized", func(t *testing.T) {
		for _, env := range []string{"", "production", "Prod", "staging"} {
			_, err := server.New(s, server.Config{
				AppEnv: env,
			}, nil)
			if err == nil {
				t.Fatalf("expected error for APP_ENV=%q", env)
			}
		}
	})

	t.Run("refuses to start in prod when ORIGIN_VERIFY_SECRET is unset", func(t *testing.T) {
		_, err := server.New(s, server.Config{
			AppEnv:        "prod",
			PublicBaseURL: "https://recipelab.eat",
			SessionSecret: "session-signing-secret-32-bytes!",
		}, nil)
		if err == nil {
			t.Fatal("expected error when starting in prod without ORIGIN_VERIFY_SECRET")
		}
	})

	t.Run("refuses to start in prod when ORIGIN_VERIFY_SECRET is whitespace", func(t *testing.T) {
		_, err := server.New(s, server.Config{
			AppEnv:             "prod",
			PublicBaseURL:      "https://recipelab.eat",
			SessionSecret:      "session-signing-secret-32-bytes!",
			OriginVerifySecret: "   ",
		}, nil)
		if err == nil {
			t.Fatal("expected error when starting in prod with blank ORIGIN_VERIFY_SECRET")
		}
	})

	t.Run("refuses to start in prod without https PUBLIC_BASE_URL", func(t *testing.T) {
		for _, baseURL := range []string{"", "   ", "http://recipelab.eat", "http://localhost:8080", "https://"} {
			_, err := server.New(s, server.Config{
				AppEnv:             "prod",
				PublicBaseURL:      baseURL,
				OriginVerifySecret: "edge-secret-123",
				SessionSecret:      "session-signing-secret-32-bytes!",
			}, nil)
			if err == nil {
				t.Fatalf("expected error in prod for PUBLIC_BASE_URL=%q", baseURL)
			}
		}
	})

	t.Run("refuses to start in prod without SESSION_SECRET", func(t *testing.T) {
		_, err := server.New(s, server.Config{
			AppEnv:             "prod",
			PublicBaseURL:      "https://recipelab.eat",
			OriginVerifySecret: "edge-secret-123",
		}, nil)
		if err == nil {
			t.Fatal("expected error when starting in prod without SESSION_SECRET")
		}
	})

	t.Run("refuses to start when OIDC is configured without SESSION_SECRET", func(t *testing.T) {
		_, err := server.New(s, server.Config{
			AppEnv: "dev",
			OIDC:   &stubOIDC{},
		}, nil)
		if err == nil {
			t.Fatal("expected error when OIDC is configured without SESSION_SECRET")
		}

		_, err = server.New(s, server.Config{
			AppEnv:        "dev",
			OIDC:          &stubOIDC{},
			SessionSecret: "   ",
		}, nil)
		if err == nil {
			t.Fatal("expected error when OIDC is configured with blank SESSION_SECRET")
		}
	})

	t.Run("enforces X-Origin-Verify on all routes except GET /healthz", func(t *testing.T) {
		webFS := fstest.MapFS{
			"index.html": {Data: []byte("<!doctype html><html><body>SPA</body></html>")},
		}
		srv, err := server.New(s, server.Config{
			AppEnv:             "prod",
			PublicBaseURL:      "https://recipelab.eat",
			OriginVerifySecret: "edge-secret-123",
			SessionSecret:      "session-signing-secret-32-bytes!",
		}, webFS)
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}

		// GET /healthz is exempt from X-Origin-Verify.
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /healthz expected 200, got %d: %s", rec.Code, rec.Body.String())
		}

		// Missing header on /api/* returns 403.
		req = httptest.NewRequest(http.MethodGet, "/api/recipes/abc", nil)
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("missing X-Origin-Verify on /api/* expected 403, got %d: %s", rec.Code, rec.Body.String())
		}

		// Wrong header on /api/* returns 403.
		req = httptest.NewRequest(http.MethodGet, "/api/recipes/abc", nil)
		req.Header.Set("X-Origin-Verify", "wrong-secret")
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("wrong X-Origin-Verify on /api/* expected 403, got %d: %s", rec.Code, rec.Body.String())
		}

		// Missing header on SPA route returns 403.
		req = httptest.NewRequest(http.MethodGet, "/", nil)
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("missing X-Origin-Verify on / expected 403, got %d: %s", rec.Code, rec.Body.String())
		}

		// Matching header on SPA route passes through (200).
		req = httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Origin-Verify", "edge-secret-123")
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("valid X-Origin-Verify on / expected 200, got %d: %s", rec.Code, rec.Body.String())
		}

		// Matching header on /api/* passes edge guard and reaches auth (401).
		req = httptest.NewRequest(http.MethodGet, "/api/recipes/abc", nil)
		req.Header.Set("X-Origin-Verify", "edge-secret-123")
		rec = httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("valid X-Origin-Verify on /api/* expected 401, got %d: %s", rec.Code, rec.Body.String())
		}
	})
}

func TestBearerAuthAndFailClosed(t *testing.T) {
	s := newTestStore(t, "stu@example.com", "agent@example.com")

	t.Run("valid bearer token authenticates GET /api/me and POST /api/recipes without CSRF and logs auth_method bearer", func(t *testing.T) {
		var logBuf bytes.Buffer
		logger := slog.New(slog.NewJSONHandler(&logBuf, nil))

		srv, err := server.New(s, server.Config{
			AppEnv:             "prod",
			PublicBaseURL:      "https://recipelab.eat",
			OriginVerifySecret: "edge-secret",
			SessionSecret:      "session-signing-secret-32-bytes!",
			AgentAPIToken:      "super-secret-agent-token",
			AgentUserEmail:     "agent@example.com",
			Logger:             logger,
		}, nil)
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}

		// GET /api/me
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("X-Origin-Verify", "edge-secret")
		req.Header.Set("Authorization", "Bearer super-secret-agent-token")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/me expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		var me store.HouseholdMember
		if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
			t.Fatalf("decode /api/me: %v", err)
		}
		if me.Email != "agent@example.com" {
			t.Fatalf("expected agent@example.com, got %q", me.Email)
		}

		// State-changing POST /api/recipes without Origin/Referer/X-Requested-With succeeds for bearer.
		postReq := httptest.NewRequest(http.MethodPost, "/api/recipes", strings.NewReader(`{"title":"Agent Pasta"}`))
		postReq.Header.Set("X-Origin-Verify", "edge-secret")
		postReq.Header.Set("Authorization", "Bearer super-secret-agent-token")
		postRec := httptest.NewRecorder()
		srv.ServeHTTP(postRec, postReq)
		if postRec.Code != http.StatusCreated {
			t.Fatalf("POST /api/recipes with bearer expected 201, got %d: %s", postRec.Code, postRec.Body.String())
		}

		// Structured log contains auth_method: "bearer".
		if !strings.Contains(logBuf.String(), `"auth_method":"bearer"`) {
			t.Fatalf("expected structured log with auth_method=bearer, got: %s", logBuf.String())
		}
	})

	t.Run("invalid Authorization header fails closed with 401 and never falls back to DEV_USER_EMAIL", func(t *testing.T) {
		srv, err := server.New(s, server.Config{
			AppEnv:         "dev",
			DevUserEmail:   "stu@example.com",
			AgentAPIToken:  "valid-token",
			AgentUserEmail: "agent@example.com",
		}, nil)
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}

		cases := []struct {
			name string
			hdr  string
		}{
			{"empty authorization header", ""},
			{"whitespace authorization header", "   "},
			{"wrong token", "Bearer wrong-token"},
			{"empty bearer token", "Bearer "},
			{"basic scheme", "Basic dXNlcjpwYXNz"},
			{"bare token", "valid-token"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
				req.Header.Set("Authorization", tc.hdr)
				rec := httptest.NewRecorder()
				srv.ServeHTTP(rec, req)
				if rec.Code != http.StatusUnauthorized {
					t.Fatalf("%s expected 401, got %d: %s", tc.name, rec.Code, rec.Body.String())
				}
			})
		}
	})

	t.Run("bearer auth fails closed when AGENT_API_TOKEN is unset or AGENT_USER_EMAIL is not a household member", func(t *testing.T) {
		// Unset AGENT_API_TOKEN.
		srvNoToken, err := server.New(s, server.Config{
			AppEnv:         "dev",
			DevUserEmail:   "stu@example.com",
			AgentUserEmail: "agent@example.com",
		}, nil)
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("Authorization", "Bearer anything")
		rec := httptest.NewRecorder()
		srvNoToken.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unset token expected 401, got %d", rec.Code)
		}

		// Non-member AGENT_USER_EMAIL.
		srvNonMember, err := server.New(s, server.Config{
			AppEnv:         "dev",
			DevUserEmail:   "stu@example.com",
			AgentAPIToken:  "valid-token",
			AgentUserEmail: "intruder@example.com",
		}, nil)
		if err != nil {
			t.Fatalf("server.New: %v", err)
		}
		req = httptest.NewRequest(http.MethodGet, "/api/me", nil)
		req.Header.Set("Authorization", "Bearer valid-token")
		rec = httptest.NewRecorder()
		srvNonMember.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("non-member agent expected 401, got %d", rec.Code)
		}
	})
}

type stubOIDC struct {
	identity server.OIDCIdentity
	err      error
}

func (s *stubOIDC) AuthCodeURL(state string) string {
	return "https://accounts.google.com/o/oauth2/v2/auth?state=" + url.QueryEscape(state)
}

func (s *stubOIDC) ExchangeAndVerify(_ context.Context, code string) (server.OIDCIdentity, error) {
	if s.err != nil {
		return server.OIDCIdentity{}, s.err
	}
	if code == "" {
		return server.OIDCIdentity{}, errors.New("missing code")
	}
	return s.identity, nil
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func loginViaOIDC(t *testing.T, srv http.Handler, originSecret string) *http.Cookie {
	t.Helper()
	loginReq := httptest.NewRequest(http.MethodGet, "/api/auth/login", nil)
	if originSecret != "" {
		loginReq.Header.Set("X-Origin-Verify", originSecret)
	}
	loginRec := httptest.NewRecorder()
	srv.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusFound {
		t.Fatalf("GET /api/auth/login expected 302, got %d: %s", loginRec.Code, loginRec.Body.String())
	}
	loc, err := url.Parse(loginRec.Header().Get("Location"))
	if err != nil {
		t.Fatalf("parse redirect location: %v", err)
	}
	state := loc.Query().Get("state")
	stateCookie := findCookie(loginRec.Result().Cookies(), "recipelab_oauth_state")
	if state == "" || stateCookie == nil {
		t.Fatalf("expected state query param and state cookie, got state=%q cookie=%v", state, stateCookie)
	}

	cbReq := httptest.NewRequest(http.MethodGet, "/api/auth/callback?state="+url.QueryEscape(state)+"&code=valid-code", nil)
	if originSecret != "" {
		cbReq.Header.Set("X-Origin-Verify", originSecret)
	}
	cbReq.AddCookie(stateCookie)
	cbRec := httptest.NewRecorder()
	srv.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusFound {
		t.Fatalf("GET /api/auth/callback expected 302, got %d: %s", cbRec.Code, cbRec.Body.String())
	}
	sessionCookie := findCookie(cbRec.Result().Cookies(), "recipelab_session")
	if sessionCookie == nil {
		t.Fatal("expected recipelab_session cookie after callback")
	}
	return sessionCookie
}

func TestGoogleOIDCSessionLifecycleAndRevocation(t *testing.T) {
	s := newTestStore(t, "stu@example.com", "partner@example.com")
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	oidcStub := &stubOIDC{
		identity: server.OIDCIdentity{Email: "stu@example.com", EmailVerified: true},
	}

	var logBuf bytes.Buffer
	srv, err := server.New(s, server.Config{
		AppEnv:             "prod",
		PublicBaseURL:      "https://recipelab.eat",
		OriginVerifySecret: "edge-secret",
		SessionSecret:      "session-signing-secret-32-bytes!",
		OIDC:               oidcStub,
		Logger:             slog.New(slog.NewJSONHandler(&logBuf, nil)),
		Now:                func() time.Time { return now },
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	t.Run("callback rejects unverified email with 403", func(t *testing.T) {
		oidcStub.identity = server.OIDCIdentity{Email: "stu@example.com", EmailVerified: false}
		defer func() { oidcStub.identity = server.OIDCIdentity{Email: "stu@example.com", EmailVerified: true} }()

		loginReq := httptest.NewRequest(http.MethodGet, "/api/auth/login", nil)
		loginReq.Header.Set("X-Origin-Verify", "edge-secret")
		loginRec := httptest.NewRecorder()
		srv.ServeHTTP(loginRec, loginReq)
		stateCookie := findCookie(loginRec.Result().Cookies(), "recipelab_oauth_state")
		loc, _ := url.Parse(loginRec.Header().Get("Location"))

		cbReq := httptest.NewRequest(http.MethodGet, "/api/auth/callback?state="+url.QueryEscape(loc.Query().Get("state"))+"&code=c", nil)
		cbReq.Header.Set("X-Origin-Verify", "edge-secret")
		cbReq.AddCookie(stateCookie)
		cbRec := httptest.NewRecorder()
		srv.ServeHTTP(cbRec, cbReq)
		if cbRec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for unverified email, got %d: %s", cbRec.Code, cbRec.Body.String())
		}
	})

	t.Run("callback rejects non-member email with 403", func(t *testing.T) {
		oidcStub.identity = server.OIDCIdentity{Email: "outsider@example.com", EmailVerified: true}
		defer func() { oidcStub.identity = server.OIDCIdentity{Email: "stu@example.com", EmailVerified: true} }()

		loginReq := httptest.NewRequest(http.MethodGet, "/api/auth/login", nil)
		loginReq.Header.Set("X-Origin-Verify", "edge-secret")
		loginRec := httptest.NewRecorder()
		srv.ServeHTTP(loginRec, loginReq)
		stateCookie := findCookie(loginRec.Result().Cookies(), "recipelab_oauth_state")
		loc, _ := url.Parse(loginRec.Header().Get("Location"))

		cbReq := httptest.NewRequest(http.MethodGet, "/api/auth/callback?state="+url.QueryEscape(loc.Query().Get("state"))+"&code=c", nil)
		cbReq.Header.Set("X-Origin-Verify", "edge-secret")
		cbReq.AddCookie(stateCookie)
		cbRec := httptest.NewRecorder()
		srv.ServeHTTP(cbRec, cbReq)
		if cbRec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-member, got %d: %s", cbRec.Code, cbRec.Body.String())
		}
	})

	t.Run("callback rejects mismatched state with 400", func(t *testing.T) {
		cbReq := httptest.NewRequest(http.MethodGet, "/api/auth/callback?state=bad&code=c", nil)
		cbReq.Header.Set("X-Origin-Verify", "edge-secret")
		cbRec := httptest.NewRecorder()
		srv.ServeHTTP(cbRec, cbReq)
		if cbRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for mismatched state, got %d: %s", cbRec.Code, cbRec.Body.String())
		}
	})

	// Happy path login issues 30-day HttpOnly, SameSite=Lax, Secure (in prod) cookie.
	sessionCookie := loginViaOIDC(t, srv, "edge-secret")
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || !sessionCookie.Secure {
		t.Fatalf("unexpected cookie flags: HttpOnly=%v SameSite=%v Secure=%v", sessionCookie.HttpOnly, sessionCookie.SameSite, sessionCookie.Secure)
	}
	if sessionCookie.MaxAge != 30*24*3600 {
		t.Fatalf("expected 30-day MaxAge (%d), got %d", 30*24*3600, sessionCookie.MaxAge)
	}

	// GET /api/me authenticates via cookie, rolls expiry forward, and logs auth_method=cookie.
	now = now.Add(5 * 24 * time.Hour)
	meReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	meReq.Header.Set("X-Origin-Verify", "edge-secret")
	meReq.AddCookie(sessionCookie)
	meRec := httptest.NewRecorder()
	srv.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("GET /api/me expected 200, got %d: %s", meRec.Code, meRec.Body.String())
	}
	var me store.HouseholdMember
	if err := json.Unmarshal(meRec.Body.Bytes(), &me); err != nil {
		t.Fatalf("decode /api/me: %v", err)
	}
	if me.Email != "stu@example.com" {
		t.Fatalf("expected stu@example.com, got %q", me.Email)
	}
	rolledCookie := findCookie(meRec.Result().Cookies(), "recipelab_session")
	if rolledCookie == nil || rolledCookie.Value == sessionCookie.Value {
		t.Fatalf("expected rolled session cookie with updated expiry, got %v", rolledCookie)
	}
	if !strings.Contains(logBuf.String(), `"auth_method":"cookie"`) {
		t.Fatalf("expected structured log with auth_method=cookie, got: %s", logBuf.String())
	}

	// Invalid Authorization header with a valid cookie MUST fail closed with 401 (no fallback to cookie).
	failClosedReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	failClosedReq.Header.Set("X-Origin-Verify", "edge-secret")
	failClosedReq.Header.Set("Authorization", "Bearer bad-token")
	failClosedReq.AddCookie(rolledCookie)
	failClosedRec := httptest.NewRecorder()
	srv.ServeHTTP(failClosedRec, failClosedReq)
	if failClosedRec.Code != http.StatusUnauthorized {
		t.Fatalf("invalid bearer with valid cookie expected 401, got %d", failClosedRec.Code)
	}

	// Tampered cookie is rejected with 401.
	tamperedReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	tamperedReq.Header.Set("X-Origin-Verify", "edge-secret")
	tamperedReq.AddCookie(&http.Cookie{Name: "recipelab_session", Value: rolledCookie.Value + "x"})
	tamperedRec := httptest.NewRecorder()
	srv.ServeHTTP(tamperedRec, tamperedReq)
	if tamperedRec.Code != http.StatusUnauthorized {
		t.Fatalf("tampered cookie expected 401, got %d", tamperedRec.Code)
	}

	// Removing member from ALLOWED_EMAILS immediately revokes existing session cookie.
	if err := s.SyncHouseholdMembers(context.Background(), []string{"partner@example.com"}); err != nil {
		t.Fatalf("SyncHouseholdMembers: %v", err)
	}
	revokedReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	revokedReq.Header.Set("X-Origin-Verify", "edge-secret")
	revokedReq.AddCookie(rolledCookie)
	revokedRec := httptest.NewRecorder()
	srv.ServeHTTP(revokedRec, revokedReq)
	if revokedRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked member cookie expected 401, got %d: %s", revokedRec.Code, revokedRec.Body.String())
	}

	// Expired cookie is rejected with 401 (even if member is restored).
	if err := s.SyncHouseholdMembers(context.Background(), []string{"stu@example.com", "partner@example.com"}); err != nil {
		t.Fatalf("SyncHouseholdMembers restore: %v", err)
	}
	now = now.Add(31 * 24 * time.Hour)
	expiredReq := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	expiredReq.Header.Set("X-Origin-Verify", "edge-secret")
	expiredReq.AddCookie(rolledCookie)
	expiredRec := httptest.NewRecorder()
	srv.ServeHTTP(expiredRec, expiredReq)
	if expiredRec.Code != http.StatusUnauthorized {
		t.Fatalf("expired cookie expected 401, got %d", expiredRec.Code)
	}

	// POST /api/auth/logout clears the session cookie.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutReq.Header.Set("X-Origin-Verify", "edge-secret")
	logoutReq.Header.Set("Origin", "https://recipelab.eat")
	logoutRec := httptest.NewRecorder()
	srv.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/auth/logout expected 204, got %d: %s", logoutRec.Code, logoutRec.Body.String())
	}
	cleared := findCookie(logoutRec.Result().Cookies(), "recipelab_session")
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("expected cleared session cookie with MaxAge < 0, got %v", cleared)
	}
}

func TestTransientStoreErrorPreservesSessionCookie(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	oidcStub := &stubOIDC{
		identity: server.OIDCIdentity{Email: "stu@example.com", EmailVerified: true},
	}

	srv, err := server.New(s, server.Config{
		AppEnv:             "prod",
		PublicBaseURL:      "https://recipelab.eat",
		OriginVerifySecret: "edge-secret",
		SessionSecret:      "session-signing-secret-32-bytes!",
		OIDC:               oidcStub,
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	sessionCookie := loginViaOIDC(t, srv, "edge-secret")

	// Simulate a transient SQLite failure by closing the underlying store.
	if err := s.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req.Header.Set("X-Origin-Verify", "edge-secret")
	req.AddCookie(sessionCookie)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on transient store error, got %d: %s", rec.Code, rec.Body.String())
	}
	if cleared := findCookie(rec.Result().Cookies(), "recipelab_session"); cleared != nil {
		t.Fatalf("expected session cookie to be preserved on transient store error, got Set-Cookie: %+v", cleared)
	}
}

func TestCookieCSRFProtection(t *testing.T) {
	s := newTestStore(t, "stu@example.com")
	oidcStub := &stubOIDC{
		identity: server.OIDCIdentity{Email: "stu@example.com", EmailVerified: true},
	}

	srv, err := server.New(s, server.Config{
		AppEnv:             "prod",
		PublicBaseURL:      "https://recipelab.eat",
		OriginVerifySecret: "edge-secret",
		SessionSecret:      "session-signing-secret-32-bytes!",
		OIDC:               oidcStub,
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	sessionCookie := loginViaOIDC(t, srv, "edge-secret")

	newPost := func() *http.Request {
		req := httptest.NewRequest(http.MethodPost, "/api/recipes", strings.NewReader(`{"title":"CSRF Test"}`))
		req.Header.Set("X-Origin-Verify", "edge-secret")
		req.AddCookie(sessionCookie)
		return req
	}

	t.Run("rejects cookie POST with no Origin, Referer, or X-Requested-With", func(t *testing.T) {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, newPost())
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects cookie POST with mismatched Origin", func(t *testing.T) {
		req := newPost()
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects cookie POST with mismatched Referer", func(t *testing.T) {
		req := newPost()
		req.Header.Set("Referer", "https://evil.example/recipes")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("allows cookie POST with matching Origin", func(t *testing.T) {
		req := newPost()
		req.Header.Set("Origin", "https://recipelab.eat")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("allows cookie POST with matching Referer when Origin is absent", func(t *testing.T) {
		req := newPost()
		req.Header.Set("Referer", "https://recipelab.eat/library")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("allows cookie POST with X-Requested-With header", func(t *testing.T) {
		req := newPost()
		req.Header.Set("X-Requested-With", "fetch")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("enforces CSRF on cookie POST /api/auth/logout", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
		req.Header.Set("X-Origin-Verify", "edge-secret")
		req.AddCookie(sessionCookie)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("logout without CSRF headers expected 403, got %d: %s", rec.Code, rec.Body.String())
		}
	})
}
