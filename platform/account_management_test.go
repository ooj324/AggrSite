package platform

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestFetchAllAccountTokensRequiresCompletePagination(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pages   []string
		failAt  int
		wantIDs []string
		wantErr bool
	}{
		{name: "all pages", pages: []string{`{"items":[{"id":1}],"total":2,"pages":2}`, `{"items":[{"id":2}],"total":2,"pages":2}`}, wantIDs: []string{"1", "2"}},
		{name: "empty list", pages: []string{`{"items":[],"total":0}`}, wantIDs: []string{}},
		{name: "null empty list", pages: []string{`{"items":null,"total":0}`}, wantIDs: []string{}},
		{name: "legacy array", pages: []string{`[{"id":7}]`}, wantIDs: []string{"7"}},
		{name: "second page fails", pages: []string{`{"items":[{"id":1}],"total":2}`}, failAt: 2, wantErr: true},
		{name: "repeated page", pages: []string{`{"items":[{"id":1}],"total":2}`, `{"items":[{"id":1}],"total":2}`}, wantErr: true},
		{name: "premature empty page", pages: []string{`{"items":[{"id":1}],"total":2}`, `{"items":[],"total":2}`}, wantErr: true},
		{name: "pages end before total", pages: []string{`{"items":[{"id":1}],"total":2,"pages":1}`}, wantErr: true},
		{name: "invalid items", pages: []string{`{"items":["invalid"],"total":1}`}, wantErr: true},
		{name: "invalid shape", pages: []string{`{"total":0}`}, wantErr: true},
		{name: "invalid total", pages: []string{`{"items":[],"total":"invalid"}`}, wantErr: true},
		{name: "total smaller than records", pages: []string{`{"items":[{"id":1}],"total":0}`}, wantErr: true},
		{name: "total changes between pages", pages: []string{`{"items":[{"id":1}],"total":3}`, `{"items":[{"id":2}],"total":2}`}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			tokens, err := fetchAllAccountTokens(func(page int) (interface{}, error) {
				calls++
				if page == tc.failAt {
					return nil, fmt.Errorf("模拟分页失败")
				}
				if page > len(tc.pages) {
					return nil, fmt.Errorf("超出预期分页")
				}
				var payload interface{}
				if err := json.Unmarshal([]byte(tc.pages[page-1]), &payload); err != nil {
					t.Fatal(err)
				}
				return payload, nil
			}, parseApiTokensArray)
			if tc.wantErr {
				if err == nil || tokens != nil {
					t.Fatalf("incomplete pagination returned tokens: %+v, err = %v", tokens, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(tokens))
			for _, token := range tokens {
				ids = append(ids, token.ID)
			}
			if !reflect.DeepEqual(ids, tc.wantIDs) || calls != len(tc.pages) {
				t.Fatalf("IDs = %v, calls = %d; want %v, %d", ids, calls, tc.wantIDs, len(tc.pages))
			}
		})
	}
}

func TestNewAPIManagedTokenListDoesNotRequestFullKeys(t *testing.T) {
	listCalls, revealCalls := 0, 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/token/":
			listCalls++
			if r.URL.Query().Get("page_size") != "100" || r.Header.Get("New-Api-User") != "42" {
				t.Errorf("unexpected list request: %s, headers = %v", r.URL, r.Header)
			}
			if r.URL.Query().Get("p") == "0" || r.URL.Query().Get("p") == "1" {
				_, _ = w.Write([]byte(`{"success":true,"data":{"items":[{"id":1,"name":"masked","key":"sk-***","status":1}],"total":2}}`))
			} else {
				_, _ = w.Write([]byte(`{"success":true,"data":{"items":[{"id":2,"name":"complete","key":"sk-complete","status":1}],"total":2}}`))
			}
		case strings.HasSuffix(r.URL.Path, "/key"):
			revealCalls++
			http.Error(w, "不应读取完整密钥", http.StatusTooManyRequests)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	adapter := &NewApiAdapter{BaseAdapter: BaseAdapter{Name: "new-api"}}
	tokens, err := adapter.GetManagedAccountApiTokens(upstream.URL, "session-token", 42, nil)
	if err != nil || len(tokens) != 2 || listCalls != 2 || revealCalls != 0 {
		t.Fatalf("tokens = %+v, list calls = %d, reveal calls = %d, err = %v", tokens, listCalls, revealCalls, err)
	}
	if tokens[0].Key != "" || tokens[0].HasFullKey || tokens[1].Key != "sk-complete" || !tokens[1].HasFullKey {
		t.Fatalf("managed list lost a supplied full key or treated a masked key as complete: %+v", tokens)
	}
}

func TestNewAPICreateDoesNotSubmitWhenInitialListFails(t *testing.T) {
	createCalls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			createCalls++
		}
		http.Error(w, "暂时无法读取令牌", http.StatusBadGateway)
	}))
	defer upstream.Close()
	adapter := &NewApiAdapter{BaseAdapter: BaseAdapter{Name: "new-api"}}
	created, err := adapter.CreateAccountApiToken(upstream.URL, "session-token", 42, CreateApiTokenInput{Name: "daily", Group: "default"}, nil)
	if err == nil || created != nil || createCalls != 0 {
		t.Fatalf("created = %+v, err = %v, POST calls = %d", created, err, createCalls)
	}
}

func TestSub2APIManagementUsesNumericGroupAndLeavesUserGroupUnset(t *testing.T) {
	var groupID interface{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/auth/me":
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":42,"email":"alice@example.com","balance":5}}`))
		case "/api/v1/groups/available":
			_, _ = w.Write([]byte(`{"code":0,"data":[{"id":7,"name":"Claude"}]}`))
		case "/api/v1/keys":
			var input map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				t.Error(err)
			}
			groupID = input["group_id"]
			_, _ = w.Write([]byte(`{"code":0,"data":{"id":21,"name":"daily","key":"sk-created","group_id":7,"status":"active"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	adapter := &Sub2ApiAdapter{BaseAdapter: BaseAdapter{Name: "sub2api"}}
	info, err := adapter.GetAccountPlatformInfo(upstream.URL, "session-token", 42, nil)
	if err != nil || info.CurrentGroup != "" || len(info.Groups) != 1 || info.Groups[0].ID != "7" {
		t.Fatalf("account info = %+v, err = %v", info, err)
	}
	created, err := adapter.CreateAccountApiToken(upstream.URL, "session-token", 42, CreateApiTokenInput{Name: "daily", Group: "7"}, nil)
	if err != nil || created.ID != "21" || created.Key != "sk-created" || groupID != float64(7) {
		t.Fatalf("created = %+v, group ID = %#v, err = %v", created, groupID, err)
	}
	for _, invalid := range []string{"default", "0", "-1", "7.5"} {
		if _, err := adapter.CreateAccountApiToken(upstream.URL, "session-token", 42, CreateApiTokenInput{Name: "daily", Group: invalid}, nil); err == nil {
			t.Errorf("accepted invalid numeric group %q", invalid)
		}
	}
}

func TestSub2APIKeyListOnlyFallsBackForMissingEndpoint(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusTooManyRequests} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			fallbackCalls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/keys" {
					http.Error(w, "上游暂不可用", status)
					return
				}
				if r.URL.Path == "/api/v1/api-keys" {
					fallbackCalls++
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(`{"code":0,"data":{"items":[],"total":0}}`))
					return
				}
				http.NotFound(w, r)
			}))
			defer upstream.Close()
			adapter := &Sub2ApiAdapter{BaseAdapter: BaseAdapter{Name: "sub2api"}}
			tokens, err := adapter.GetManagedAccountApiTokens(upstream.URL, "session-token", 42, nil)
			if status == http.StatusNotFound {
				if err != nil || len(tokens) != 0 || fallbackCalls != 1 {
					t.Fatalf("fallback result = %+v, calls = %d, err = %v", tokens, fallbackCalls, err)
				}
			} else if err == nil || fallbackCalls != 0 {
				t.Fatalf("rate-limited request fell back: calls = %d, err = %v", fallbackCalls, err)
			}
		})
	}
}

func TestTokenParsersDiscardMaskedKeys(t *testing.T) {
	for name, parse := range map[string]func(interface{}) []ApiTokenInfo{
		"new-api": parseApiTokensArray,
		"sub2api": parseSub2TokenItems,
	} {
		t.Run(name, func(t *testing.T) {
			var payload interface{}
			if err := json.Unmarshal([]byte(`[{"id":1,"name":"masked","key":"sk-***","status":1},{"id":2,"name":"full","key":"sk-complete","status":1}]`), &payload); err != nil {
				t.Fatal(err)
			}
			tokens := parse(payload)
			if len(tokens) != 2 || tokens[0].ID != "1" || tokens[0].Key != "" || tokens[1].Key != "sk-complete" {
				t.Fatalf("masked key was treated as a usable credential: %+v", tokens)
			}
		})
	}
}

func TestNewAPIAccountInfoRejectsNullUserData(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":null}`))
	}))
	defer upstream.Close()
	adapter := &NewApiAdapter{BaseAdapter: BaseAdapter{Name: "new-api"}}
	info, err := adapter.GetAccountPlatformInfo(upstream.URL, "session-token", 42, nil)
	if info != nil || err == nil {
		t.Fatalf("null user data was accepted: info = %+v, err = %v", info, err)
	}
}
