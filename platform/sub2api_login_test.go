package platform

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSub2ApiLoginPostsEmailAndParsesTokenPair(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/auth/login" {
			t.Fatalf("unexpected login request: %s %s", r.Method, r.URL.Path)
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode login body: %v", err)
		}
		if body["email"] != "user@example.com" || body["password"] != "secret" {
			t.Fatalf("unexpected credentials: %#v", body)
		}
		if body["turnstile_token"] != "turnstile-answer" {
			t.Fatalf("turnstile token was not forwarded: %#v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"message":"success","data":{"access_token":"access-token","refresh_token":"refresh-token","expires_in":3600,"token_type":"Bearer","user":{"id":42,"email":"user@example.com","username":"user"}}}`))
	}))
	defer server.Close()

	turnstile := "turnstile-answer"
	adapter := &Sub2ApiAdapter{BaseAdapter: BaseAdapter{Name: "sub2api"}}
	before := time.Now().Add(3590 * time.Second).UnixMilli()
	result, err := adapter.Login(server.URL+"/", " user@example.com ", "secret", &RequestOption{TurnstileToken: &turnstile})
	if err != nil {
		t.Fatalf("Login returned error: %v", err)
	}
	if result == nil || !result.Success {
		t.Fatalf("unexpected login result: %+v", result)
	}
	if result.AccessToken != "access-token" || result.RefreshToken != "refresh-token" {
		t.Fatalf("unexpected token pair: %+v", result)
	}
	if result.Username != "user@example.com" || result.PlatformUserID != 42 {
		t.Fatalf("unexpected user identity: %+v", result)
	}
	if result.ExpiresAt < before {
		t.Fatalf("expiry is too early: %d, before %d", result.ExpiresAt, before)
	}
}

func TestSub2ApiLoginReportsTwoFactorRequirement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"requires_2fa":true,"temp_token":"temporary-login"}}`))
	}))
	defer server.Close()

	adapter := &Sub2ApiAdapter{BaseAdapter: BaseAdapter{Name: "sub2api"}}
	result, err := adapter.Login(server.URL, "user@example.com", "secret", nil)
	if err != nil {
		t.Fatalf("Login returned error: %v", err)
	}
	if result == nil || result.Success || !strings.Contains(result.Message, "two-factor") {
		t.Fatalf("expected an explicit 2FA failure, got %+v", result)
	}
}

func TestSub2ApiLoginRejectsMissingAccessToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"refresh_token":"refresh-token"}}`))
	}))
	defer server.Close()

	adapter := &Sub2ApiAdapter{BaseAdapter: BaseAdapter{Name: "sub2api"}}
	result, err := adapter.Login(server.URL, "user@example.com", "secret", nil)
	if err != nil {
		t.Fatalf("Login returned error: %v", err)
	}
	if result == nil || result.Success || !strings.Contains(result.Message, "access_token") {
		t.Fatalf("expected missing access token failure, got %+v", result)
	}
}
