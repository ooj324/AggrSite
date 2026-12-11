package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"metapi/aggrsite/db"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-chi/chi/v5"
)

func setupAccountManagementTest(t *testing.T, upstreamURL string) int64 {
	t.Helper()
	siteID := setupVerifyTokenTestDB(t, upstreamURL)
	id, err := db.CreateAccount(db.CreateAccountInput{
		SiteID: siteID, Username: "alice", AccessToken: "panel-session", Status: "active", CredentialMode: "session",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateAccount(id, map[string]interface{}{"extra_config": `{"credentialMode":"session","platformUserId":42,"useSystemProxy":false}`}); err != nil {
		t.Fatal(err)
	}
	return id
}

func callAccountManagement(t *testing.T, method, path string, input map[string]interface{}) *httptest.ResponseRecorder {
	t.Helper()
	return callJSONRoute(t, method, path, func(r chi.Router) {
		r.Get("/api/accounts/{id}/platform-info", ListAccountPlatformInfo)
		r.Post("/api/accounts/{id}/platform-tokens", CreateAccountPlatformToken)
		r.Get("/api/accounts/{id}/platform-tokens/{tokenId}/reveal", RevealAccountPlatformToken)
		r.Delete("/api/accounts/{id}/platform-tokens/{tokenId}", DeleteAccountPlatformToken)
		r.Post("/api/accounts/{id}/platform-models/sync", SyncAccountPlatformModels)
	}, input)
}

func TestAccountPlatformDetailsPreservesTokensWhenLaterPageFails(t *testing.T) {
	var revealCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/user/self":
			_, _ = w.Write([]byte(`{"success":true,"data":{"id":42,"username":"alice","group":"vip","quota":500000}}`))
		case "/api/user/self/groups":
			_, _ = w.Write([]byte(`{"success":true,"data":{"vip":{"ratio":1}}}`))
		case "/api/token/":
			if r.URL.Query().Get("p") == "0" || r.URL.Query().Get("p") == "1" {
				_, _ = w.Write([]byte(`{"success":true,"data":{"items":[{"id":1,"name":"first-page","key":"sk-***","status":1}],"total":2}}`))
			} else {
				http.Error(w, "第二页暂不可用", http.StatusBadGateway)
			}
		default:
			if strings.HasSuffix(r.URL.Path, "/key") {
				revealCalls.Add(1)
			}
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	accountID := setupAccountManagementTest(t, upstream.URL)
	for _, id := range []string{"1", "99"} {
		if _, err := db.UpsertAccountPlatformToken(accountID, id, "saved-"+id, "sk-saved-"+id, "vip", true); err != nil {
			t.Fatal(err)
		}
	}
	rec := callAccountManagement(t, http.MethodGet, fmt.Sprintf("/api/accounts/%d/platform-info", accountID), nil)
	data := responseDataMap(t, rec)
	if data["info"] == nil || data["tokensError"] == nil || len(data["tokens"].([]interface{})) != 0 {
		t.Fatalf("expected independent account info and token error: %#v", data)
	}
	for _, id := range []string{"1", "99"} {
		token, err := db.GetAccountPlatformToken(accountID, id)
		if err != nil || token.Token != "sk-saved-"+id || token.Name != "saved-"+id {
			t.Fatalf("partial list changed local token %s: %+v, err = %v", id, token, err)
		}
	}
	if revealCalls.Load() != 0 || strings.Contains(rec.Body.String(), "sk-saved") {
		t.Fatalf("details revealed a full key: %s", rec.Body.String())
	}
}

func TestAccountPlatformDetailsDegradesInfoAndSynchronizesEmptyLists(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(fmt.Sprintf("empty=%t", empty), func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/user/self":
					http.Error(w, "账号信息暂不可用", http.StatusBadGateway)
				case "/api/token/":
					if empty {
						_, _ = w.Write([]byte(`{"success":true,"data":{"items":[],"total":0}}`))
					} else {
						_, _ = w.Write([]byte(`{"success":true,"data":{"items":[{"id":1,"name":"renamed","key":"sk-***","status":1,"group":"vip"}],"total":1}}`))
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			accountID := setupAccountManagementTest(t, upstream.URL)
			if _, err := db.CreateAccountToken(accountID, "manual", "sk-manual"); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{"1", "99"} {
				if _, err := db.UpsertAccountPlatformToken(accountID, id, "saved-"+id, "sk-saved-"+id, "", true); err != nil {
					t.Fatal(err)
				}
			}
			rec := callAccountManagement(t, http.MethodGet, fmt.Sprintf("/api/accounts/%d/platform-info", accountID), nil)
			data := responseDataMap(t, rec)
			if data["infoError"] == nil || data["tokensError"] != nil || strings.Contains(rec.Body.String(), "sk-saved") {
				t.Fatalf("unexpected partial details: %#v", data)
			}
			tokens := data["tokens"].([]interface{})
			wantCount := 1
			if empty {
				wantCount = 0
			}
			if len(tokens) != wantCount {
				t.Fatalf("token count = %d, want %d", len(tokens), wantCount)
			}
			if !empty {
				token, err := db.GetAccountPlatformToken(accountID, "1")
				if err != nil || token.Name != "renamed" || token.Token != "sk-saved-1" {
					t.Fatalf("existing metadata = %+v, err = %v", token, err)
				}
				if tokens[0].(map[string]interface{})["hasFullKey"] != true {
					t.Fatalf("cached full key flag missing: %#v", tokens)
				}
			}
			if _, err := db.GetAccountPlatformToken(accountID, "99"); err != sql.ErrNoRows {
				t.Fatalf("stale platform metadata was not removed: %v", err)
			}
			local, err := db.ListAccountTokens(accountID)
			if err != nil || len(local) != wantCount+1 || local[0].Token != "sk-manual" {
				t.Fatalf("manual token was removed: %+v, err = %v", local, err)
			}
		})
	}
}

func TestAccountPlatformCreateWarnsWhenFullKeyReadFails(t *testing.T) {
	var created atomic.Bool
	var createCalls, revealCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/token/" && r.Method == http.MethodPost:
			createCalls.Add(1)
			var input map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input["name"] != "daily" || input["group"] != "vip" {
				t.Errorf("unexpected create input: %#v, err = %v", input, err)
			}
			created.Store(true)
			_, _ = w.Write([]byte(`{"success":true,"message":""}`))
		case r.URL.Path == "/api/token/":
			if created.Load() {
				_, _ = w.Write([]byte(`{"success":true,"data":{"items":[{"id":21,"name":"daily","key":"sk-***","status":1,"group":"vip"}],"total":1}}`))
			} else {
				_, _ = w.Write([]byte(`{"success":true,"data":{"items":[],"total":0}}`))
			}
		case r.URL.Path == "/api/token/21/key":
			revealCalls.Add(1)
			if r.Method != http.MethodPost {
				t.Errorf("reveal method = %s", r.Method)
			}
			http.Error(w, "请稍后再试", http.StatusTooManyRequests)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	accountID := setupAccountManagementTest(t, upstream.URL)
	rec := callAccountManagement(t, http.MethodPost, fmt.Sprintf("/api/accounts/%d/platform-tokens", accountID), map[string]interface{}{"name": "daily", "group": "vip"})
	data := responseDataMap(t, rec)
	if data["id"] != "21" || data["key"] != "" || data["warning"] == nil || data["hasFullKey"] != false || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("creation result = %#v, headers = %v", data, rec.Header())
	}
	if createCalls.Load() != 1 || revealCalls.Load() != 1 {
		t.Fatalf("create calls = %d, reveal calls = %d", createCalls.Load(), revealCalls.Load())
	}
	local, err := db.GetAccountPlatformToken(accountID, "21")
	if err != nil || local.ValueStatus != "unread" || local.Token != "" {
		t.Fatalf("created key metadata = %+v, err = %v", local, err)
	}
}

func TestAccountPlatformRevealStoresFullKeyAndDisablesCaching(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/token/21/key" || r.Method != http.MethodPost || r.Header.Get("New-Api-User") != "42" {
			t.Errorf("unexpected reveal request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"key":"sk-revealed"}}`))
	}))
	defer upstream.Close()
	accountID := setupAccountManagementTest(t, upstream.URL)
	if _, err := db.UpsertAccountPlatformToken(accountID, "21", "daily", "", "vip", true); err != nil {
		t.Fatal(err)
	}
	rec := callAccountManagement(t, http.MethodGet, fmt.Sprintf("/api/accounts/%d/platform-tokens/21/reveal", accountID), nil)
	data := responseDataMap(t, rec)
	if data["key"] != "sk-revealed" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("reveal response = %#v, headers = %v", data, rec.Header())
	}
	local, err := db.GetAccountPlatformToken(accountID, "21")
	if err != nil || local.Token != "sk-revealed" || local.Name != "daily" || local.TokenGroup == nil || *local.TokenGroup != "vip" {
		t.Fatalf("revealed local key = %+v, err = %v", local, err)
	}
}

func TestAccountPlatformModelSyncPreservesConcurrentCredentialRotation(t *testing.T) {
	var accountID int64
	var modelCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer sk-selected" {
			t.Errorf("model sync used wrong credential or endpoint: %s %s", r.URL, r.Header.Get("Authorization"))
			http.NotFound(w, r)
			return
		}
		modelCalls.Add(1)
		// Rotate credentials after the handler has loaded its account snapshot.
		if err := db.UpdateAccount(accountID, map[string]interface{}{
			"access_token": "latest-session", "extra_config": `{"credentialMode":"session","platformUserId":42,"sub2apiAuth":{"refreshToken":"latest-refresh"},"managedAuth":{"tokenExpiresAt":1900000000000},"useSystemProxy":false}`,
		}); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-4o"},{"id":"claude-sonnet"}]}`))
	}))
	defer upstream.Close()
	accountID = setupAccountManagementTest(t, upstream.URL)
	if _, err := db.UpsertAccountPlatformToken(accountID, "21", "selected", "sk-selected", "vip", true); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateAccount(accountID, map[string]interface{}{"api_token": "sk-other"}); err != nil {
		t.Fatal(err)
	}
	rec := callAccountManagement(t, http.MethodPost, fmt.Sprintf("/api/accounts/%d/platform-models/sync", accountID), map[string]interface{}{"tokenId": "21"})
	data := responseDataMap(t, rec)
	if modelCalls.Load() != 1 || !reflect.DeepEqual(data["models"], []interface{}{"gpt-4o", "claude-sonnet"}) || data["modelsAt"] == "" {
		t.Fatalf("sync response = %#v, model calls = %d", data, modelCalls.Load())
	}
	account, err := db.GetAccount(accountID)
	if err != nil {
		t.Fatal(err)
	}
	cfg := accountExtraConfig(t, account)
	auth, _ := cfg["sub2apiAuth"].(map[string]interface{})
	if account.AccessToken != "latest-session" || auth["refreshToken"] != "latest-refresh" || cfg["managedAuth"] == nil || !reflect.DeepEqual(cfg["platformManagementModels"], data["models"]) {
		t.Fatalf("model sync overwrote rotated credentials: account = %+v, cfg = %#v", account, cfg)
	}
}

func TestAccountPlatformModelSyncWithKeyDoesNotFallBackToSession(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer sk-rejected" {
			t.Errorf("unexpected session fallback: %s %s", r.URL, r.Header.Get("Authorization"))
		}
		http.Error(w, "API Key 不可用", http.StatusUnauthorized)
	}))
	defer upstream.Close()
	accountID := setupAccountManagementTest(t, upstream.URL)
	if _, err := db.UpsertAccountPlatformToken(accountID, "21", "rejected", "sk-rejected", "", true); err != nil {
		t.Fatal(err)
	}
	if err := db.MergeAccountExtraConfig(accountID, map[string]interface{}{"platformManagementModels": []string{"previous"}}); err != nil {
		t.Fatal(err)
	}
	rec := callAccountManagement(t, http.MethodPost, fmt.Sprintf("/api/accounts/%d/platform-models/sync", accountID), map[string]interface{}{"tokenId": "21"})
	if rec.Code != http.StatusBadGateway || requests.Load() != 1 {
		t.Fatalf("status = %d, requests = %d, body = %s", rec.Code, requests.Load(), rec.Body.String())
	}
	account, err := db.GetAccount(accountID)
	if err != nil {
		t.Fatal(err)
	}
	if models, _ := savedAccountPlatformModels(account); !reflect.DeepEqual(models, []string{"previous"}) {
		t.Fatalf("failed sync replaced saved models: %v", models)
	}
}

func TestAccountPlatformDetailsWithoutSessionRetainsSavedModels(t *testing.T) {
	accountID := setupAccountManagementTest(t, "http://127.0.0.1:1")
	if err := db.UpdateAccount(accountID, map[string]interface{}{"access_token": "", "api_token": "sk-local"}); err != nil {
		t.Fatal(err)
	}
	if err := db.MergeAccountExtraConfig(accountID, map[string]interface{}{"platformManagementModels": []string{"saved-model"}}); err != nil {
		t.Fatal(err)
	}
	rec := callAccountManagement(t, http.MethodGet, fmt.Sprintf("/api/accounts/%d/platform-info", accountID), nil)
	data := responseDataMap(t, rec)
	if data["infoError"] == nil || data["tokensError"] == nil || !reflect.DeepEqual(data["models"], []interface{}{"saved-model"}) {
		t.Fatalf("missing session hid saved models: %#v", data)
	}
}

func TestAccountPlatformDeleteUpdatesLocalDefault(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.URL.Path != "/api/token/21" {
			t.Errorf("unexpected delete request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer upstream.Close()
	accountID := setupAccountManagementTest(t, upstream.URL)
	for _, id := range []string{"21", "22"} {
		if _, err := db.UpsertAccountPlatformToken(accountID, id, id, "sk-key-"+id, "", true); err != nil {
			t.Fatal(err)
		}
	}
	rec := callAccountManagement(t, http.MethodDelete, fmt.Sprintf("/api/accounts/%d/platform-tokens/21", accountID), nil)
	data := responseDataMap(t, rec)
	if data["deleted"] != true {
		t.Fatalf("delete response = %#v", data)
	}
	account, err := db.GetAccount(accountID)
	if err != nil || account.ApiToken == nil || *account.ApiToken != "sk-key-22" {
		t.Fatalf("deleted default was not replaced: account = %+v, err = %v", account, err)
	}
	if _, err := db.GetAccountPlatformToken(accountID, "21"); err != sql.ErrNoRows {
		t.Fatalf("deleted upstream key remains locally: %v", err)
	}
}

func TestAccountPlatformRejectsInvalidKeyIDs(t *testing.T) {
	var requests atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Error(w, "不应请求上游", http.StatusBadGateway)
	}))
	defer upstream.Close()
	accountID := setupAccountManagementTest(t, upstream.URL)
	for _, id := range []string{"0", "-1", "abc", "1.5", "9223372036854775808"} {
		for _, method := range []string{http.MethodGet, http.MethodDelete, http.MethodPost} {
			path := fmt.Sprintf("/api/accounts/%d/platform-tokens/%s", accountID, id)
			var input map[string]interface{}
			if method == http.MethodGet {
				path += "/reveal"
			} else if method == http.MethodPost {
				path = fmt.Sprintf("/api/accounts/%d/platform-models/sync", accountID)
				input = map[string]interface{}{"tokenId": id}
			}
			rec := callAccountManagement(t, method, path, input)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "API Key ID 无效") {
				t.Errorf("%s %s: status = %d, body = %s", method, path, rec.Code, rec.Body.String())
			}
		}
	}
	if requests.Load() != 0 {
		t.Fatalf("invalid IDs caused %d upstream requests", requests.Load())
	}
}
