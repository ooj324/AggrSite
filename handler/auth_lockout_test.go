package handler

import (
	"bytes"
	"encoding/json"
	"metapi/aggrsite/config"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
)

func TestAuthCheckSharesIPLockoutWithProtectedRoutes(t *testing.T) {
	oldToken := config.C.AuthToken
	config.C.AuthToken = "test-admin-token"
	t.Cleanup(func() { config.C.AuthToken = oldToken })

	const ip = "192.0.2.42"
	authMu.Lock()
	delete(failedAuthAttempts, ip)
	delete(lockoutTime, ip)
	authMu.Unlock()
	t.Cleanup(func() {
		authMu.Lock()
		delete(failedAuthAttempts, ip)
		delete(lockoutTime, ip)
		authMu.Unlock()
	})

	router := chi.NewRouter()
	MountRoutes(router)

	request := func(method, path string, body []byte) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.RemoteAddr = ip + ":1234"
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	badBody, err := json.Marshal(map[string]string{"token": "wrong"})
	if err != nil {
		t.Fatal(err)
	}

	for attempt := 1; attempt <= maxFailedAuthAttempts; attempt++ {
		rec := request(http.MethodPost, "/api/auth/check", badBody)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("failed login attempt %d: status = %d, want %d; body = %s", attempt, rec.Code, http.StatusUnauthorized, rec.Body.String())
		}
	}

	validBody, err := json.Marshal(map[string]string{"token": "test-admin-token"})
	if err != nil {
		t.Fatal(err)
	}
	if rec := request(http.MethodPost, "/api/auth/check", validBody); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("valid login probe during lockout: status = %d, want %d", rec.Code, http.StatusTooManyRequests)
	}
	if rec := request(http.MethodGet, "/api/platforms", nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("protected route during login lockout: status = %d, want %d", rec.Code, http.StatusTooManyRequests)
	}

	// Simulate lockout expiry and verify a successful public probe clears the
	// shared failure state for subsequent requests.
	authMu.Lock()
	lockoutTime[ip] = time.Now().Add(-time.Second)
	authMu.Unlock()
	if rec := request(http.MethodPost, "/api/auth/check", validBody); rec.Code != http.StatusOK {
		t.Fatalf("login probe after lockout expiry: status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if rec := request(http.MethodPost, "/api/auth/check", badBody); rec.Code != http.StatusUnauthorized {
		t.Fatalf("failed login after successful probe: status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}
