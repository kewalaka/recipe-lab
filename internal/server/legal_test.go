package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kewalaka/recipe-lab/internal/server"
)

func TestLegalPages(t *testing.T) {
	s := newTestStore(t)
	srv, err := server.New(s, server.Config{
		AppEnv:             "prod",
		PublicBaseURL:      "https://recipelab.eat",
		OriginVerifySecret: "secret-origin-token",
		SessionSecret:      "secret-session-key",
	}, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	cases := []struct {
		path    string
		heading string
	}{
		{path: "/privacy", heading: "<h1>Privacy Policy</h1>"},
		{path: "/terms", heading: "<h1>Terms of Service</h1>"},
	}

	for _, tc := range cases {
		t.Run("GET "+tc.path+" returns 200 HTML without auth", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Header.Set("X-Origin-Verify", "secret-origin-token")
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
				t.Fatalf("expected text/html content type, got %q", ct)
			}
			if !strings.Contains(rec.Body.String(), tc.heading) {
				t.Fatalf("expected body to contain %q", tc.heading)
			}
		})
	}
}
