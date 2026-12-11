package handler

import (
	"database/sql"
	"fmt"
	"metapi/aggrsite/db"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAccountPlatformDetailsPreservesLegacyFirstPageAndDefault(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/user/self":
			_, _ = fmt.Fprint(w, `{"success":true,"data":{"id":42,"username":"alice"}}`)
		case "/api/user/self/groups":
			_, _ = fmt.Fprint(w, `{"success":true,"data":{}}`)
		case "/api/token/":
			if r.URL.Query().Get("p") == "0" {
				_, _ = fmt.Fprint(w, `{"success":true,"data":[{"id":21,"name":"daily","key":"sk-current","status":1}]}`)
			} else {
				_, _ = fmt.Fprint(w, `{"success":true,"data":[]}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	accountID := setupAccountManagementTest(t, upstream.URL)
	if _, err := db.UpsertAccountPlatformToken(accountID, "21", "daily", "sk-current", "", true); err != nil {
		t.Fatal(err)
	}
	rec := callAccountManagement(t, http.MethodGet, fmt.Sprintf("/api/accounts/%d/platform-info", accountID), nil)
	data := responseDataMap(t, rec)
	if len(data["tokens"].([]interface{})) != 1 || data["tokensError"] != nil || strings.Contains(rec.Body.String(), "sk-current") {
		t.Fatalf("legacy first page missing or full key exposed: %s", rec.Body.String())
	}
	if _, err := db.GetAccountPlatformToken(accountID, "21"); err != nil {
		t.Fatalf("valid key was removed locally: %v", err)
	}
	account, err := db.GetAccount(accountID)
	if err != nil || account.ApiToken == nil || *account.ApiToken != "sk-current" {
		t.Fatalf("valid default credential changed: account = %+v, err = %v", account, err)
	}
}

func TestAccountPlatformDetailsLinksHistoricalKeysBeforeDeleteOrDisable(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("enabled=%t", enabled), func(t *testing.T) {
			var deleted atomic.Bool
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/user/self":
					_, _ = fmt.Fprint(w, `{"success":true,"data":{"id":42,"username":"alice"}}`)
				case "/api/user/self/groups":
					_, _ = fmt.Fprint(w, `{"success":true,"data":{}}`)
				case "/api/token/":
					status := 2
					if enabled {
						status = 1
					}
					_, _ = fmt.Fprintf(w, `{"success":true,"data":{"items":[{"id":21,"name":"renamed","key":"sk-imported","status":%d}],"total":1}}`, status)
				case "/api/token/21":
					if r.Method != http.MethodDelete {
						t.Errorf("unexpected method: %s", r.Method)
					}
					deleted.Store(true)
					_, _ = fmt.Fprint(w, `{"success":true}`)
				default:
					t.Errorf("metadata refresh should not reveal keys: %s", r.URL)
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			accountID := setupAccountManagementTest(t, upstream.URL)
			if _, err := db.CreateAccountToken(accountID, "old-name", "sk-imported"); err != nil {
				t.Fatal(err)
			}
			rec := callAccountManagement(t, http.MethodGet, fmt.Sprintf("/api/accounts/%d/platform-info", accountID), nil)
			data := responseDataMap(t, rec)
			if strings.Contains(rec.Body.String(), "sk-imported") || data["tokens"].([]interface{})[0].(map[string]interface{})["hasFullKey"] != true {
				t.Fatalf("full key leaked or local association missing: %s", rec.Body.String())
			}
			local, err := db.ListAccountTokens(accountID)
			if err != nil || len(local) != 1 || local[0].UpstreamID == nil || *local[0].UpstreamID != "21" || local[0].Name != "renamed" {
				t.Fatalf("historical key was not linked: %+v, err = %v", local, err)
			}
			if enabled {
				rec = callAccountManagement(t, http.MethodDelete, fmt.Sprintf("/api/accounts/%d/platform-tokens/21", accountID), nil)
				responseDataMap(t, rec)
				if !deleted.Load() {
					t.Fatal("upstream key was not deleted")
				}
				if _, err := db.GetAccountPlatformToken(accountID, "21"); err != sql.ErrNoRows {
					t.Fatalf("deleted key remains locally: %v", err)
				}
			}
			account, err := db.GetAccount(accountID)
			if err != nil || strings.TrimSpace(nullStr(account.ApiToken)) != "" {
				t.Fatalf("deleted/disabled key remains the default: account = %+v, err = %v", account, err)
			}
		})
	}
}

func TestAccountPlatformDeleteLinksMaskedHistoricalKeyBeforeRevokingIt(t *testing.T) {
	for _, readFails := range []bool{false, true} {
		t.Run(fmt.Sprintf("readFails=%t", readFails), func(t *testing.T) {
			var revealCalls, deleteCalls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/token/21/key":
					revealCalls.Add(1)
					if readFails {
						http.Error(w, "try later", http.StatusTooManyRequests)
						return
					}
					_, _ = fmt.Fprint(w, `{"success":true,"data":{"key":"sk-imported"}}`)
				case "/api/token/21":
					deleteCalls.Add(1)
					_, _ = fmt.Fprint(w, `{"success":true}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			accountID := setupAccountManagementTest(t, upstream.URL)
			if _, err := db.CreateAccountToken(accountID, "historical", "sk-imported"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.UpsertAccountPlatformToken(accountID, "21", "masked", "", "", true); err != nil {
				t.Fatal(err)
			}
			rec := callAccountManagement(t, http.MethodDelete, fmt.Sprintf("/api/accounts/%d/platform-tokens/21", accountID), nil)
			account, err := db.GetAccount(accountID)
			if err != nil {
				t.Fatal(err)
			}
			if revealCalls.Load() != 1 {
				t.Fatalf("reveal calls = %d", revealCalls.Load())
			}
			if readFails {
				if rec.Code != http.StatusBadGateway || deleteCalls.Load() != 0 || nullStr(account.ApiToken) != "sk-imported" {
					t.Fatalf("read failure revoked key or lost default: status = %d, deletes = %d, account = %+v", rec.Code, deleteCalls.Load(), account)
				}
				return
			}
			responseDataMap(t, rec)
			local, err := db.ListAccountTokens(accountID)
			if err != nil || len(local) != 0 || nullStr(account.ApiToken) != "" || deleteCalls.Load() != 1 {
				t.Fatalf("revoked key remains locally: tokens = %+v, account = %+v, deletes = %d, err = %v", local, account, deleteCalls.Load(), err)
			}
		})
	}
}
