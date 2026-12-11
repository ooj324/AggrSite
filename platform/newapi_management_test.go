package platform

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"sync/atomic"
	"testing"
)

func TestNewAPITokenPaginationSupportsLegacyAndCurrentPanels(t *testing.T) {
	for _, tc := range []struct {
		name   string
		legacy bool
		total  int
		failAt int
	}{
		{name: "legacy first page", legacy: true, total: 1},
		{name: "legacy multiple pages", legacy: true, total: 101},
		{name: "legacy later page fails", legacy: true, total: 101, failAt: 1},
		{name: "current multiple pages", total: 101},
		{name: "current later page fails", total: 101, failAt: 2},
		{name: "legacy empty", legacy: true},
		{name: "current empty"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var requested []int
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/token/" {
					http.NotFound(w, r)
					return
				}
				page, _ := strconv.Atoi(r.URL.Query().Get("p"))
				requested = append(requested, page)
				if tc.failAt > 0 && page == tc.failAt {
					http.Error(w, "later page unavailable", http.StatusBadGateway)
					return
				}
				index := page
				if !tc.legacy {
					if page < 1 {
						page = 1
					}
					index = page - 1
				}
				items := []map[string]interface{}{}
				for i := index * 100; i < (index+1)*100 && i < tc.total; i++ {
					items = append(items, map[string]interface{}{"id": i + 1, "key": "sk-full", "status": 1})
				}
				var data interface{} = items
				if !tc.legacy {
					data = map[string]interface{}{"page": page, "page_size": 100, "items": items, "total": tc.total}
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"success": true, "data": data})
			}))
			defer upstream.Close()
			adapter := &NewApiAdapter{BaseAdapter: BaseAdapter{Name: "new-api"}}
			tokens, err := adapter.GetApiTokens(upstream.URL, "session-token", 42, nil)
			if tc.failAt > 0 {
				if err == nil || tokens != nil {
					t.Fatalf("incomplete pagination returned tokens: %+v, err = %v", tokens, err)
				}
				return
			}
			if err != nil || len(tokens) != tc.total {
				t.Fatalf("token count = %d, want %d, pages = %v, err = %v", len(tokens), tc.total, requested, err)
			}
			for i, token := range tokens {
				if token.ID != strconv.Itoa(i+1) {
					t.Fatalf("missing or repeated key: index %d, token = %+v", i, token)
				}
			}
			wantPages := []int{0}
			if tc.total > 100 {
				if tc.legacy {
					wantPages = append(wantPages, 1)
				} else {
					wantPages = append(wantPages, 2)
				}
			}
			if !reflect.DeepEqual(requested, wantPages) {
				t.Fatalf("pages = %v, want %v", requested, wantPages)
			}
		})
	}
}

func TestManagedTokenIDsRemainDecimal(t *testing.T) {
	for _, name := range []string{"new-api", "sub2api"} {
		t.Run(name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if name == "new-api" {
					_, _ = fmt.Fprint(w, `{"success":true,"data":{"items":[{"id":1000000,"name":"daily","key":"sk-full","status":1}],"total":1}}`)
				} else {
					_, _ = fmt.Fprint(w, `{"code":0,"data":{"items":[{"id":1000000,"name":"daily","key":"sk-full","status":"active","group_id":2000000}],"total":1}}`)
				}
			}))
			defer upstream.Close()
			var adapter AccountManagementAdapter = &NewApiAdapter{BaseAdapter: BaseAdapter{Name: name}}
			if name == "sub2api" {
				adapter = &Sub2ApiAdapter{BaseAdapter: BaseAdapter{Name: name}}
			}
			tokens, err := adapter.GetManagedAccountApiTokens(upstream.URL, "session-token", 42, nil)
			if err != nil || len(tokens) != 1 || tokens[0].ID != "1000000" {
				t.Fatalf("numeric ID changed: tokens = %+v, err = %v", tokens, err)
			}
			if _, err := validatePlatformTokenID(tokens[0].ID); err != nil {
				t.Fatalf("listed key cannot be managed: %v", err)
			}
			if name == "sub2api" && tokens[0].TokenGroup != "2000000" {
				t.Fatalf("numeric group ID changed: %+v", tokens[0])
			}
		})
	}
}

func TestNewAPIRevealFallsBackOnlyWhenKeyEndpointIsMissing(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusUnauthorized, http.StatusTooManyRequests} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var listCalls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/token/21/key":
					http.Error(w, "key endpoint unavailable", status)
				case "/api/token/":
					listCalls.Add(1)
					w.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprint(w, `{"success":true,"data":[{"id":22,"key":"sk-other","status":1},{"id":21,"key":"sk-full","status":1}]}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer upstream.Close()
			adapter := &NewApiAdapter{BaseAdapter: BaseAdapter{Name: "new-api"}}
			key, err := adapter.RevealAccountApiToken(upstream.URL, "session-token", 42, "21", nil)
			if status == http.StatusNotFound || status == http.StatusMethodNotAllowed {
				if err != nil || key != "sk-full" || listCalls.Load() != 1 {
					t.Fatalf("legacy key = %q, list calls = %d, err = %v", key, listCalls.Load(), err)
				}
			} else if err == nil || key != "" || listCalls.Load() != 0 {
				t.Fatalf("auth/rate limit failure was hidden: key = %q, list calls = %d, err = %v", key, listCalls.Load(), err)
			}
		})
	}
}

func TestNewAPICreateUsesFullKeyAlreadyReturnedByList(t *testing.T) {
	var created atomic.Bool
	var keyCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/token/" && r.Method == http.MethodPost:
			created.Store(true)
			_, _ = fmt.Fprint(w, `{"success":true}`)
		case r.URL.Path == "/api/token/":
			if created.Load() {
				_, _ = fmt.Fprint(w, `{"success":true,"data":[{"id":1000000,"name":"daily","key":"sk-created","status":1}]}`)
			} else {
				_, _ = fmt.Fprint(w, `{"success":true,"data":[]}`)
			}
		default:
			keyCalls.Add(1)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	adapter := &NewApiAdapter{BaseAdapter: BaseAdapter{Name: "new-api"}}
	token, err := adapter.CreateAccountApiToken(upstream.URL, "session-token", 42, CreateApiTokenInput{Name: "daily", Group: "default"}, nil)
	if err != nil || token == nil || token.ID != "1000000" || token.Key != "sk-created" || !token.HasFullKey || token.Warning != "" || keyCalls.Load() != 0 {
		t.Fatalf("created token = %+v, key calls = %d, err = %v", token, keyCalls.Load(), err)
	}
}
