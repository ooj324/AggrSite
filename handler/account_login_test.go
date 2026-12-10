package handler

import (
	"encoding/json"
	"metapi/aggrsite/db"
	"metapi/aggrsite/service"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestSub2ApiPasswordLoginCanUpdateCookieIdentifiedAccountWithEmail(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/login":
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600,"user":{"id":42,"email":"owner@example.com"}}}`))
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":42,"email":"owner@example.com","balance":12.5}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"message":"not found"}`))
		}
	}))
	defer upstream.Close()

	setupVerifyTokenTestDB(t, upstream.URL)
	siteID, err := db.CreateSite(db.CreateSiteInput{Name: "Sub2API", URL: upstream.URL, Platform: "sub2api", Status: "active"})
	if err != nil {
		t.Fatalf("CreateSite failed: %v", err)
	}
	accountID, err := db.CreateAccount(db.CreateAccountInput{
		SiteID:         siteID,
		Username:       "cookie-identified-user",
		AccessToken:    "cookie-session-token",
		CheckinEnabled: true,
		Status:         "active",
	})
	if err != nil {
		t.Fatalf("CreateAccount failed: %v", err)
	}

	rec := callJSONRoute(t, http.MethodPost, "/api/accounts/login", func(r chi.Router) {
		r.Post("/api/accounts/login", LoginAccount)
	}, map[string]interface{}{
		"site_id":    siteID,
		"account_id": accountID,
		"username":   "owner@example.com",
		"password":   "saved-password",
	})
	data := responseDataMap(t, rec)
	accountData, ok := data["account"].(map[string]interface{})
	if !ok || int64(accountData["id"].(float64)) != accountID {
		t.Fatalf("login did not update the selected account: %#v", data)
	}

	stored, err := db.GetAccount(accountID)
	if err != nil {
		t.Fatalf("GetAccount failed: %v", err)
	}
	if stored.Username == nil || *stored.Username != "owner@example.com" {
		t.Fatalf("selected account username was not updated from the email login: %v", stored.Username)
	}
	if stored.AccessToken != "new-access" {
		t.Fatalf("selected account access token was not updated: %q", stored.AccessToken)
	}
	if duplicate, err := db.GetAccountBySiteAndUsername(siteID, "owner@example.com"); err != nil || duplicate.ID != accountID {
		t.Fatalf("account was duplicated instead of updated: account=%+v err=%v", duplicate, err)
	}
}

func TestSub2ApiTwoFactorLoginPersistsOnlyLongLivedCredentials(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/login":
			_, _ = w.Write([]byte(`{"code":0,"data":{"requires_2fa":true,"temp_token":"temporary-login-token"}}`))
		case "/api/v1/auth/login/2fa":
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode 2FA body: %v", err)
			}
			if body["temp_token"] != "temporary-login-token" || body["totp_code"] != "123456" {
				t.Errorf("unexpected 2FA body: %#v", body)
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"access_token":"access-final","refresh_token":"refresh-final","expires_in":3600,"user":{"id":42,"email":"user@example.com"}}}`))
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":42,"email":"user@example.com","balance":12.5}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":404,"message":"not found"}`))
		}
	}))
	defer upstream.Close()

	setupVerifyTokenTestDB(t, upstream.URL)
	siteID, err := db.CreateSite(db.CreateSiteInput{Name: "Sub2API", URL: upstream.URL, Platform: "sub2api", Status: "active"})
	if err != nil {
		t.Fatalf("CreateSite failed: %v", err)
	}

	first := callJSONRoute(t, http.MethodPost, "/api/accounts/login", func(r chi.Router) {
		r.Post("/api/accounts/login", LoginAccount)
	}, map[string]interface{}{
		"site_id":  siteID,
		"username": " user@example.com ",
		"password": "saved-password",
	})
	firstData := responseDataMap(t, first)
	if firstData["requires_2fa"] != true || firstData["temp_token"] != "temporary-login-token" {
		t.Fatalf("unexpected 2FA challenge response: %#v", firstData)
	}
	account, err := db.GetAccountBySiteAndUsername(siteID, "user@example.com")
	if err == nil && account != nil {
		t.Fatal("2FA challenge must not create an account")
	}

	second := callJSONRoute(t, http.MethodPost, "/api/accounts/login", func(r chi.Router) {
		r.Post("/api/accounts/login", LoginAccount)
	}, map[string]interface{}{
		"site_id":    siteID,
		"username":   "user@example.com",
		"password":   "saved-password",
		"login_step": "2fa",
		"temp_token": "temporary-login-token",
		"totp_code":  "123456",
	})
	secondData := responseDataMap(t, second)
	accountData, ok := secondData["account"].(map[string]interface{})
	if !ok {
		t.Fatalf("successful 2FA response missing account: %#v", secondData)
	}
	accountID := int64(accountData["id"].(float64))
	stored, err := db.GetAccount(accountID)
	if err != nil {
		t.Fatalf("GetAccount failed: %v", err)
	}
	if stored.AccessToken != "access-final" {
		t.Fatalf("stored access token = %q", stored.AccessToken)
	}
	cfg := accountExtraConfig(t, stored)
	authNode, _ := cfg["sub2apiAuth"].(map[string]interface{})
	if authNode == nil || authNode["refreshToken"] != "refresh-final" {
		t.Fatalf("rotating refresh token missing: %#v", cfg)
	}
	autoRelogin, _ := cfg["autoRelogin"].(map[string]interface{})
	if autoRelogin["username"] != "user@example.com" || service.DecryptPassword(autoRelogin["passwordCipher"].(string)) != "saved-password" {
		t.Fatalf("saved login credentials are incorrect: %#v", autoRelogin)
	}
	encoded, _ := json.Marshal(cfg)
	if strings.Contains(string(encoded), "temporary-login-token") || strings.Contains(string(encoded), "123456") {
		t.Fatalf("temporary authentication values were persisted: %s", encoded)
	}
}

func TestSub2ApiTwoFactorStepRequiresSavedLoginIdentity(t *testing.T) {
	setupVerifyTokenTestDB(t, "https://example.invalid")
	siteID, err := db.CreateSite(db.CreateSiteInput{Name: "Sub2API", URL: "https://example.invalid", Platform: "sub2api", Status: "active"})
	if err != nil {
		t.Fatalf("CreateSite failed: %v", err)
	}

	rec := callJSONRoute(t, http.MethodPost, "/api/accounts/login", func(r chi.Router) {
		r.Post("/api/accounts/login", LoginAccount)
	}, map[string]interface{}{
		"site_id":    siteID,
		"login_step": "2fa",
		"temp_token": "temporary-login-token",
		"totp_code":  "123456",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
}
