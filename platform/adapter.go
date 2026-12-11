package platform

import (
	"encoding/json"
	"fmt"
	"metapi/aggrsite/config"
	"metapi/aggrsite/db"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// CheckinResult is returned by Checkin calls.
type CheckinResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Reward  string `json:"reward,omitempty"`
}

// BalanceInfo holds balance data from upstream.
type BalanceInfo struct {
	Balance float64 `json:"balance"`
	Used    float64 `json:"used"`
	Quota   float64 `json:"quota"`
}

// LoginResult holds login data from upstream.
type LoginResult struct {
	Success        bool   `json:"success"`
	Message        string `json:"message"`
	AccessToken    string `json:"access_token"`
	Username       string `json:"username"`
	PlatformUserID int64  `json:"platform_user_id"`
	RefreshToken   string `json:"refresh_token,omitempty"`  // Sub2API rotating refresh token
	RefreshCookie  string `json:"refresh_cookie,omitempty"` // new-api fork: rotating refresh cookie value
	Requires2FA    bool   `json:"requires_2fa,omitempty"`
	TempToken      string `json:"temp_token,omitempty"`
	ExpiresAt      int64  `json:"expires_at,omitempty"` // access token expiry, unix millis
}

// UserInfo holds user information from upstream.
type UserInfo struct {
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
	Email       string `json:"email,omitempty"`
	Role        int    `json:"role,omitempty"`
}

// VerifyTokenResult holds the verification result.
type VerifyTokenResult struct {
	TokenType string       `json:"tokenType"` // "session", "apikey", "unknown"
	Message   string       `json:"message,omitempty"`
	UserInfo  *UserInfo    `json:"userInfo,omitempty"`
	Balance   *BalanceInfo `json:"balance,omitempty"`
	ApiToken  string       `json:"apiToken,omitempty"`
	Models    []string     `json:"models,omitempty"`
}

// ApiTokenInfo holds information about a single upstream API token.
type ApiTokenInfo struct {
	ID         string `json:"id,omitempty"`
	Name       string `json:"name"`
	Key        string `json:"key,omitempty"`
	Enabled    bool   `json:"enabled"`
	TokenGroup string `json:"tokenGroup,omitempty"`
	HasFullKey bool   `json:"hasFullKey"`
	Warning    string `json:"warning,omitempty"`
}

// PlatformGroup describes a group the current upstream user can select for a key.
type PlatformGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AccountPlatformInfo contains account details exposed by the upstream session.
type AccountPlatformInfo struct {
	UserInfo     *UserInfo       `json:"userInfo,omitempty"`
	CurrentGroup string          `json:"currentGroup,omitempty"`
	Groups       []PlatformGroup `json:"groups,omitempty"`
	Balance      *BalanceInfo    `json:"balance,omitempty"`
	GroupsError  string          `json:"groupsError,omitempty"`
}

type CreateApiTokenInput struct {
	Name  string `json:"name"`
	Group string `json:"group,omitempty"`
}

// AccountManagementAdapter exposes account detail and key creation operations
// supported by Sub2API and NewAPI compatible panels.
type AccountManagementAdapter interface {
	GetAccountPlatformInfo(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (*AccountPlatformInfo, error)
	GetAPIKeyModels(baseURL, apiKey string, platformUserID int64, opt *RequestOption) ([]string, error)
	GetManagedAccountApiTokens(baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]ApiTokenInfo, error)
	CreateAccountApiToken(baseURL, accessToken string, platformUserID int64, input CreateApiTokenInput, opt *RequestOption) (*ApiTokenInfo, error)
	DeleteAccountApiToken(baseURL, accessToken string, platformUserID int64, tokenID string, opt *RequestOption) error
	RevealAccountApiToken(baseURL, accessToken string, platformUserID int64, tokenID string, opt *RequestOption) (string, error)
}

type RefreshResult struct {
	Success     bool
	AccessToken string
	ExtraConfig string // Merged or updated extraConfig
	Message     string
	// RetryAfter asks the caller to wait at least this long before trying again.
	// Set when the upstream throttled the refresh endpoint (new-api guards it with
	// CriticalRateLimit) or reported a concurrent rotation.
	RetryAfter time.Duration
	// CredentialDead reports that the refresh credential was rejected/revoked or
	// that a one-time rotation had an uncertain outcome and is unsafe to replay.
	// Retrying cannot help safely: a new login is required.
	CredentialDead bool
	// CredentialUncertain means the refresh may have consumed a one-time token
	// without returning its replacement. Do not automatically submit a password
	// login for this transport/response failure.
	CredentialUncertain bool
}

type RequestOption struct {
	ProxyURL       *string
	UseSystemProxy *bool
	CustomHeaders  *string
	TurnstileToken *string
}

// AppendTurnstileParam appends the turnstile token to the URL query string if present in opt.
func AppendTurnstileParam(targetURL string, opt *RequestOption) string {
	if opt == nil || opt.TurnstileToken == nil || *opt.TurnstileToken == "" {
		return targetURL
	}
	token := *opt.TurnstileToken
	u, err := url.Parse(targetURL)
	if err != nil {
		if strings.Contains(targetURL, "?") {
			return targetURL + "&turnstile=" + url.QueryEscape(token)
		}
		return targetURL + "?turnstile=" + url.QueryEscape(token)
	}
	q := u.Query()
	q.Set("turnstile", token)
	u.RawQuery = q.Encode()
	return u.String()
}

// BuildCheckinBodyWithTurnstile returns a body map enriched with turnstile token keys if present.
func BuildCheckinBodyWithTurnstile(body map[string]interface{}, opt *RequestOption) map[string]interface{} {
	if body == nil {
		body = make(map[string]interface{})
	}
	if opt != nil && opt.TurnstileToken != nil && *opt.TurnstileToken != "" {
		body["turnstile"] = *opt.TurnstileToken
		body["cf-turnstile-response"] = *opt.TurnstileToken
	}
	return body
}

// Adapter is the interface each platform must implement.
type Adapter interface {
	PlatformName() string
	Checkin(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (*CheckinResult, error)
	GetBalance(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (*BalanceInfo, error)
	Login(baseURL, username, password string, opt *RequestOption) (*LoginResult, error)
	GetApiToken(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (string, error)
	GetApiTokens(baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]ApiTokenInfo, error)
	GetModels(baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]string, error)
	VerifyToken(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (*VerifyTokenResult, error)
	RefreshAuth(baseURL, accessToken, extraConfig string, opt *RequestOption) (*RefreshResult, error)
	GenerateDashboardAccessToken(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (string, error)
}

// BaseAdapter provides shared HTTP helpers.
type BaseAdapter struct {
	Name string
}

func (b *BaseAdapter) PlatformName() string {
	return b.Name
}

// RefreshAuth default implementation: returns not supported.
func (b *BaseAdapter) RefreshAuth(baseURL, accessToken, extraConfig string, opt *RequestOption) (*RefreshResult, error) {
	return &RefreshResult{Success: false, Message: "RefreshAuth is not supported by " + b.Name}, nil
}

// GenerateDashboardAccessToken default implementation: calls GET /api/user/token.
func (b *BaseAdapter) GenerateDashboardAccessToken(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (string, error) {
	url := fmt.Sprintf("%s/api/user/token", baseURL)
	var res map[string]interface{}

	if IsCookieSessionToken(accessToken) {
		usedCookie, err := fetchJSONWithSessionCookie(url, "GET", accessToken, platformUserID, nil, nil, &res, opt)
		if usedCookie && err != nil {
			return "", err
		} else if !usedCookie {
			headers := AuthHeaders(accessToken, platformUserID)
			if err := b.FetchJSON(url, "GET", headers, nil, &res, opt); err != nil {
				return "", err
			}
		}
	} else {
		headers := AuthHeaders(accessToken, platformUserID)
		if err := b.FetchJSON(url, "GET", headers, nil, &res, opt); err != nil {
			return "", err
		}
	}

	success, _ := res["success"].(bool)
	if !success {
		return "", fmt.Errorf("generate access token failed: %s", ExtractMessage(res))
	}
	if data, ok := res["data"].(string); ok && strings.TrimSpace(data) != "" {
		return strings.TrimSpace(data), nil
	}
	return "", fmt.Errorf("no access token in response")
}

func resolveRequestProxy(opt *RequestOption) (string, *url.URL) {
	if opt == nil {
		return "environment", nil
	}

	if opt.ProxyURL != nil && *opt.ProxyURL != "" {
		proxy, err := url.Parse(*opt.ProxyURL)
		if err != nil {
			return "environment", nil
		}
		return "proxy:" + proxy.String(), proxy
	}
	if opt.UseSystemProxy != nil && *opt.UseSystemProxy {
		systemProxy := config.C.SystemProxyURL
		if dbSetting, err := db.GetSetting("system_proxy_url"); err == nil && dbSetting.Value != nil && *dbSetting.Value != "" {
			systemProxy = strings.Trim(*dbSetting.Value, `"`)
		}
		if systemProxy == "" {
			return "environment", nil
		}
		proxy, err := url.Parse(systemProxy)
		if err != nil {
			return "environment", nil
		}
		return "proxy:" + proxy.String(), proxy
	}
	if opt.UseSystemProxy != nil && !*opt.UseSystemProxy {
		return "direct", nil
	}
	return "environment", nil
}

// RequestRouteFingerprint describes the proxy route buildTransport will use.
// Managed refresh pacing uses it to share an upstream IP budget only between
// requests that actually leave through the same configured route.
func RequestRouteFingerprint(opt *RequestOption) string {
	route, _ := resolveRequestProxy(opt)
	return route
}

// buildTransport creates an http.Transport with proxy settings from opt.
func buildTransport(opt *RequestOption) *http.Transport {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment, // default
	}

	route, proxy := resolveRequestProxy(opt)
	switch {
	case proxy != nil:
		transport.Proxy = http.ProxyURL(proxy)
	case route == "direct":
		transport.Proxy = nil
	}

	return transport
}

func stripBearerPrefix(value string) string {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) >= 7 && strings.EqualFold(trimmed[:7], "Bearer ") {
		return strings.TrimSpace(trimmed[7:])
	}
	return trimmed
}

func headerValueString(value interface{}) (string, bool) {
	if value == nil {
		return "", false
	}
	switch v := value.(type) {
	case string:
		return v, true
	case float64, bool:
		return fmt.Sprintf("%v", v), true
	default:
		bs, err := json.Marshal(v)
		if err != nil {
			return "", false
		}
		return string(bs), true
	}
}

func setRequestHeader(req *http.Request, key, value string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	if strings.EqualFold(key, "Cookie") {
		merged := mergeCookieHeaders(req.Header.Get("Cookie"), value)
		if merged == "" {
			req.Header.Del("Cookie")
			return
		}
		req.Header.Set("Cookie", merged)
		return
	}
	req.Header.Set(key, value)
}

// applyCustomHeaders parses and applies custom headers from opt onto req.
func applyCustomHeaders(req *http.Request, opt *RequestOption) {
	if opt == nil || opt.CustomHeaders == nil || *opt.CustomHeaders == "" || *opt.CustomHeaders == "{}" {
		return
	}
	var custom map[string]interface{}
	if err := json.Unmarshal([]byte(*opt.CustomHeaders), &custom); err == nil {
		for k, raw := range custom {
			v, ok := headerValueString(raw)
			if !ok {
				continue
			}
			setRequestHeader(req, k, v)
		}
	}
}

func sameRedirectHost(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	return strings.EqualFold(a.Host, b.Host)
}

func isRedirectSensitiveHeader(key string) bool {
	return strings.EqualFold(key, "Authorization") || strings.EqualFold(key, "Cookie")
}

// preserveHeadersRedirect preserves auth headers for same-host redirects and
// carries Set-Cookie from the previous response into the redirected request.
func preserveHeadersRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	prev := via[len(via)-1]
	sameHost := sameRedirectHost(prev.URL, req.URL)
	for key, val := range prev.Header {
		if isRedirectSensitiveHeader(key) && !sameHost {
			continue
		}
		req.Header[key] = append([]string(nil), val...)
	}
	if sameHost && req.Response != nil {
		if setCookies := req.Response.Header.Values("Set-Cookie"); len(setCookies) > 0 {
			setRequestHeader(req, "Cookie", mergeSetCookiePairs(req.Header.Get("Cookie"), setCookies))
		}
	}
	return nil
}

// FetchJSON makes a JSON request and decodes response, using retry for shield challenges.
func (b *BaseAdapter) FetchJSON(reqURL, method string, headers map[string]string, body interface{}, out interface{}, opt *RequestOption) error {
	_, err := FetchJSONWithCookieRetry(reqURL, method, "", headers, body, out, opt)
	return err
}

// AuthHeaders builds common user-id headers used by new-api / one-api family.
func AuthHeaders(accessToken string, platformUserID int64) map[string]string {
	cleanToken := stripBearerPrefix(accessToken)

	h := map[string]string{
		"Authorization": "Bearer " + cleanToken,
	}
	if platformUserID > 0 {
		uid := fmt.Sprintf("%d", platformUserID)
		h["New-API-User"] = uid
		h["voapi-user"] = uid
		h["User-id"] = uid
		h["Rix-Api-User"] = uid
		h["neo-api-user"] = uid
	}
	return h
}

func fetchJSONWithSessionCookie(reqURL, method, accessToken string, platformUserID int64, extraHeaders map[string]string, body interface{}, out interface{}, opt *RequestOption) (bool, error) {
	if !IsCookieSessionToken(accessToken) {
		return false, nil
	}

	candidates := BuildCookieCandidates(accessToken)
	if len(candidates) == 0 {
		return false, nil
	}

	headers := mergeMaps(CookieUserIDHeaders(platformUserID), extraHeaders)
	var lastErr error
	for _, cookie := range candidates {
		_, err := FetchJSONWithCookieRetry(reqURL, method, cookie, headers, body, out, opt)
		if err == nil {
			return true, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no valid cookie candidate")
	}
	return true, lastErr
}

func getApiTokensWithSessionCookie(base *BaseAdapter, baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]ApiTokenInfo, error) {
	if IsCookieSessionToken(accessToken) {
		url := fmt.Sprintf("%s/api/token/?p=0&size=100", baseURL)
		var res map[string]interface{}
		usedCookie, err := fetchJSONWithSessionCookie(url, "GET", accessToken, platformUserID, nil, nil, &res, opt)
		if usedCookie {
			if err != nil {
				return nil, err
			}
			tokens := parseApiTokensArray(res)
			if len(tokens) > 0 {
				return tokens, nil
			}
			success, _ := res["success"].(bool)
			if !success {
				return nil, fmt.Errorf("fetch token failed: %s", ExtractMessage(res))
			}
			return tokens, nil
		}
	}
	return base.GetApiTokens(baseURL, accessToken, platformUserID, opt)
}

func getApiTokenWithSessionCookie(base *BaseAdapter, baseURL, accessToken string, platformUserID int64, opt *RequestOption) (string, error) {
	tokens, err := getApiTokensWithSessionCookie(base, baseURL, accessToken, platformUserID, opt)
	if err != nil {
		return "", err
	}
	for _, token := range tokens {
		if token.Enabled && strings.TrimSpace(token.Key) != "" {
			return strings.TrimSpace(token.Key), nil
		}
	}
	if len(tokens) > 0 && strings.TrimSpace(tokens[0].Key) != "" {
		return strings.TrimSpace(tokens[0].Key), nil
	}
	return "", fmt.Errorf("no valid api token found")
}

// probeAlternateCookieUserID tries common user IDs via cookie to find a working one
// that differs from currentUserID. Adapters can use this helper without embedding
// NewApiAdapter.
func probeAlternateCookieUserID(baseURL, accessToken string, currentUserID int64, opt *RequestOption) int64 {
	candidates := BuildUserIDProbeCandidates(accessToken)
	for _, cookie := range BuildCookieCandidates(accessToken) {
		for _, id := range candidates {
			if id == currentUserID {
				continue
			}
			var res map[string]interface{}
			url := fmt.Sprintf("%s/api/user/self", baseURL)
			_, err := FetchJSONWithCookieRetry(url, "GET", cookie, CookieUserIDHeaders(id), nil, &res, opt)
			if err == nil {
				if ok, _ := res["success"].(bool); ok && res["data"] != nil {
					return id
				}
			}
		}
	}
	return 0
}

// verifyTokenWithCookieFallback implements VerifyToken for adapters that use
// fetchJSONWithSessionCookie. It adds
// alternate userId probing when the initial cookie attempt fails, matching
// the TS adapter behavior.
func verifyTokenWithCookieFallback(
	adapter interface {
		GetBalance(string, string, int64, *RequestOption) (*BalanceInfo, error)
		GetApiToken(string, string, int64, *RequestOption) (string, error)
		GetModels(string, string, int64, *RequestOption) ([]string, error)
	},
	base *BaseAdapter,
	baseURL, accessToken string,
	platformUserID int64,
	opt *RequestOption,
) (*VerifyTokenResult, error) {
	userURL := fmt.Sprintf("%s/api/user/self", baseURL)
	var userRes map[string]interface{}

	usedCookie, err := fetchJSONWithSessionCookie(userURL, "GET", accessToken, platformUserID, nil, nil, &userRes, opt)
	if !usedCookie {
		err = base.FetchJSON(userURL, "GET", AuthHeaders(accessToken, platformUserID), nil, &userRes, opt)
	}
	if err == nil {
		success, _ := userRes["success"].(bool)
		if success {
			ui, balance := parseUserInfoAndBalance(userRes["data"])
			if b, err := adapter.GetBalance(baseURL, accessToken, platformUserID, opt); err == nil && b != nil {
				balance = b
			}
			apiToken, _ := adapter.GetApiToken(baseURL, accessToken, platformUserID, opt)
			return &VerifyTokenResult{
				TokenType: "session",
				UserInfo:  ui,
				Balance:   balance,
				ApiToken:  apiToken,
			}, nil
		}
		err = fmt.Errorf("%s", ExtractMessage(userRes))
	}

	lastErr := err

	// When cookie was used but failed, try alternate userId probe before giving up.
	if usedCookie {
		alternateID := probeAlternateCookieUserID(baseURL, accessToken, platformUserID, opt)
		if alternateID > 0 {
			var retryRes map[string]interface{}
			retryUsed, retryErr := fetchJSONWithSessionCookie(userURL, "GET", accessToken, alternateID, nil, nil, &retryRes, opt)
			if retryUsed && retryErr == nil {
				success, _ := retryRes["success"].(bool)
				if success {
					ui, balance := parseUserInfoAndBalance(retryRes["data"])
					if b, err := adapter.GetBalance(baseURL, accessToken, alternateID, opt); err == nil && b != nil {
						balance = b
					}
					apiToken, _ := adapter.GetApiToken(baseURL, accessToken, alternateID, opt)
					return &VerifyTokenResult{
						TokenType: "session",
						UserInfo:  ui,
						Balance:   balance,
						ApiToken:  apiToken,
					}, nil
				}
			}
		}
	}

	models, err := adapter.GetModels(baseURL, accessToken, platformUserID, opt)
	if err == nil && len(models) > 0 {
		return &VerifyTokenResult{TokenType: "apikey", Models: models}, nil
	}

	msg := "Token verification failed"
	if lastErr != nil && strings.TrimSpace(lastErr.Error()) != "" {
		msg = lastErr.Error()
	}
	return &VerifyTokenResult{TokenType: "unknown", Message: msg}, nil
}

// ExtractMessage extracts a human-readable message from a typical API response body.
func ExtractMessage(data map[string]interface{}) string {
	if msg, ok := data["message"].(string); ok && strings.TrimSpace(msg) != "" {
		return strings.TrimSpace(msg)
	}
	if msg, ok := data["msg"].(string); ok && strings.TrimSpace(msg) != "" {
		return strings.TrimSpace(msg)
	}
	if errObj, ok := data["error"].(map[string]interface{}); ok {
		if msg, ok := errObj["message"].(string); ok && strings.TrimSpace(msg) != "" {
			return strings.TrimSpace(msg)
		}
	}
	return ""
}

// Login performs a standard username/password login for new-api compatible platforms.
func (b *BaseAdapter) Login(baseURL, username, password string, opt *RequestOption) (*LoginResult, error) {
	return b.LoginWithCookieFallback(baseURL, username, password, opt)
}

func extractLoginAccessToken(payload map[string]interface{}) string {
	var candidates []interface{}
	if data, ok := payload["data"].(map[string]interface{}); ok {
		// Forks with stateless panel auth: {"data":{"access_token":"<jwt>",...}}
		candidates = append(candidates, data["access_token"], data["accessToken"], data["token"])
	} else {
		// Original new-api: {"data":"<jwt>"}
		candidates = append(candidates, payload["data"])
	}
	candidates = append(candidates,
		payload["token"],
		payload["accessToken"],
		payload["access_token"],
	)
	for _, candidate := range candidates {
		if token, ok := candidate.(string); ok && strings.TrimSpace(token) != "" {
			return strings.TrimSpace(token)
		}
	}
	return ""
}

// LoginWithCookieFallback performs a username/password login and accepts either
// a JSON access token or a usable Set-Cookie session returned by the upstream.
func (b *BaseAdapter) LoginWithCookieFallback(baseURL, username, password string, opt *RequestOption) (*LoginResult, error) {
	url := fmt.Sprintf("%s/api/user/login", baseURL)
	body := map[string]string{
		"username": username,
		"password": password,
	}
	if opt != nil && opt.TurnstileToken != nil && *opt.TurnstileToken != "" {
		body["turnstile"] = *opt.TurnstileToken
		body["cf-turnstile-response"] = *opt.TurnstileToken
	}

	var res map[string]interface{}
	cookieResult, err := FetchJSONWithCookieRetry(url, "POST", "", map[string]string{
		"X-Requested-With": "XMLHttpRequest",
	}, body, &res, opt)
	if err != nil {
		return &LoginResult{Success: false, Message: err.Error()}, nil
	}

	success, _ := res["success"].(bool)
	message := ExtractMessage(res)
	if success {
		token := extractLoginAccessToken(res)
		hasCookie := cookieResult != nil && hasUsableSessionCookie(cookieResult.CookieHeader)

		var platformUserID int64
		var refreshCookie string
		var expiresAt int64
		if data, ok := res["data"].(map[string]interface{}); ok {
			if idFloat, ok := data["id"].(float64); ok && idFloat > 0 {
				platformUserID = int64(idFloat)
			}
			// QuantumNous new-api: extract user id from nested user object
			if user, ok := data["user"].(map[string]interface{}); ok {
				if idFloat, ok := user["id"].(float64); ok && idFloat > 0 {
					platformUserID = int64(idFloat)
				}
			}
			// new-api forks with stateless panel auth report the access token expiry.
			if exp, ok := data["access_expires_at"].(float64); ok && exp > 0 {
				expiresAt = NormalizeEpochMillis(int64(exp))
			}
		}
		if expiresAt <= 0 {
			// Not reported: the access token is a JWT and carries its own exp.
			expiresAt = JwtExpiresAtMillis(token)
		}

		if cookieResult != nil && cookieResult.CookieHeader != "" {
			if val, ok := CookieValueFromHeader(cookieResult.CookieHeader, newApiV1RefreshCookieName); ok && strings.TrimSpace(val) != "" {
				refreshCookie = strings.TrimSpace(val)
			}
		}

		// Prefer cookie when both are available: some new-api forks only accept
		// cookie/session auth on /api/user/checkin (and sign_in), while Bearer JWT
		// is only accepted on read-only endpoints like /api/user/self.
		// A cookie credential can do everything a JWT can (balance, tokens, etc.)
		// but not vice-versa; so cookie takes priority.
		// Exception: forks that pair a short-lived access token with a refresh cookie
		// (QuantumNous new-api) only accept the access token as an API credential,
		// so the JWT wins there - unless the response carried no token at all.
		accessToken := token
		if hasCookie && (token == "" || refreshCookie == "") {
			accessToken = cookieResult.CookieHeader
		}
		if accessToken != "" {
			if platformUserID <= 0 {
				// Try probe /api/user/self to get user id
				selfURL := fmt.Sprintf("%s/api/user/self", baseURL)
				var selfRes map[string]interface{}
				var fetchErr error
				if IsCookieSessionToken(accessToken) {
					_, fetchErr = FetchJSONWithCookieRetry(selfURL, "GET", accessToken, nil, nil, &selfRes, opt)
				} else {
					fetchErr = b.FetchJSON(selfURL, "GET", AuthHeaders(accessToken, 0), nil, &selfRes, opt)
				}
				if fetchErr == nil {
					if ok, _ := selfRes["success"].(bool); ok {
						if selfData, ok := selfRes["data"].(map[string]interface{}); ok {
							if idFloat, ok := selfData["id"].(float64); ok && idFloat > 0 {
								platformUserID = int64(idFloat)
							}
						}
					}
				}
			}
			result := &LoginResult{Success: true, AccessToken: accessToken, Username: username, PlatformUserID: platformUserID}
			if refreshCookie != "" {
				result.RefreshCookie = refreshCookie
				result.ExpiresAt = expiresAt
			}
			return result, nil
		}
	}

	if message == "" {
		message = "登录失败：未获取到可用会话凭据，请改用 Cookie/Token 导入"
	}
	return &LoginResult{Success: false, Message: message}, nil
}

func hasUsableSessionCookie(cookieHeader string) bool {
	if strings.TrimSpace(cookieHeader) == "" {
		return false
	}
	ignored := map[string]bool{
		"acw_tc":     true,
		"acw_sc__v2": true,
		"cdn_sec_tc": true,
	}
	for _, pair := range strings.Split(cookieHeader, ";") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		eq := strings.Index(pair, "=")
		if eq <= 0 {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(pair[:eq]))
		if name == "" || ignored[name] {
			continue
		}
		if name == "session" ||
			name == "token" ||
			name == "auth_token" ||
			name == "access_token" ||
			name == "jwt" ||
			name == "jwt_token" ||
			name == newApiV1RefreshCookieName ||
			strings.Contains(name, "session") ||
			strings.Contains(name, "token") ||
			strings.Contains(name, "auth") {
			return true
		}
	}
	return false
}

// GetApiToken fetches the first enabled API token.
func (b *BaseAdapter) GetApiToken(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (string, error) {
	if IsCookieSessionToken(accessToken) {
		return getApiTokenWithSessionCookie(b, baseURL, accessToken, platformUserID, opt)
	}
	tokens, err := b.GetApiTokens(baseURL, accessToken, platformUserID, opt)
	if err != nil {
		return "", err
	}
	for _, t := range tokens {
		if t.Enabled && t.Key != "" {
			return t.Key, nil
		}
	}
	if len(tokens) > 0 && tokens[0].Key != "" {
		return tokens[0].Key, nil
	}
	return "", fmt.Errorf("no valid api token found")
}

func (b *BaseAdapter) GetApiTokens(baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]ApiTokenInfo, error) {
	url := fmt.Sprintf("%s/api/token/?p=0&size=100", baseURL)
	headers := AuthHeaders(accessToken, platformUserID)

	var res map[string]interface{}
	err := b.FetchJSON(url, "GET", headers, nil, &res, opt)
	if err != nil {
		return nil, err
	}

	tokens := parseApiTokensArray(res)
	if len(tokens) > 0 {
		return tokens, nil
	}
	success, _ := res["success"].(bool)
	if !success {
		return nil, fmt.Errorf("fetch token failed: %s", ExtractMessage(res))
	}

	return tokens, nil
}

func (b *BaseAdapter) GetModels(baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]string, error) {
	url := fmt.Sprintf("%s/v1/models", baseURL)
	headers := AuthHeaders(accessToken, platformUserID)

	var res map[string]interface{}
	err := b.FetchJSON(url, "GET", headers, nil, &res, opt)
	if err != nil {
		return nil, err
	}

	var models []string
	if data, ok := res["data"].([]interface{}); ok {
		for _, item := range data {
			if m, ok := item.(map[string]interface{}); ok {
				if id, ok := m["id"].(string); ok && id != "" {
					models = append(models, id)
				}
			}
		}
		return models, nil
	}

	return nil, fmt.Errorf("no models array in response")
}

func (b *BaseAdapter) VerifyToken(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (*VerifyTokenResult, error) {
	// 1. Try session validation: /api/user/self
	userURL := fmt.Sprintf("%s/api/user/self", baseURL)
	headers := AuthHeaders(accessToken, platformUserID)

	var userRes map[string]interface{}
	err := b.FetchJSON(userURL, "GET", headers, nil, &userRes, opt)
	if err == nil {
		success, _ := userRes["success"].(bool)
		if success {
			var ui *UserInfo
			var bi *BalanceInfo
			if data, ok := userRes["data"].(map[string]interface{}); ok && data != nil {
				ui = &UserInfo{
					Username:    fmt.Sprintf("%v", data["username"]),
					DisplayName: fmt.Sprintf("%v", data["display_name"]),
					Email:       fmt.Sprintf("%v", data["email"]),
				}
				if r, ok := data["role"].(float64); ok {
					ui.Role = int(r)
				}

				divisor := 500000.0
				quota := 0.0
				used := 0.0
				if q, ok := data["quota"].(float64); ok {
					quota = q / divisor
				}
				if u, ok := data["used_quota"].(float64); ok {
					used = u / divisor
				}
				bi = &BalanceInfo{
					Balance: quota,
					Used:    used,
					Quota:   quota + used,
				}
			}

			apiToken, _ := b.GetApiToken(baseURL, accessToken, platformUserID, opt)

			return &VerifyTokenResult{
				TokenType: "session",
				UserInfo:  ui,
				Balance:   bi,
				ApiToken:  apiToken,
			}, nil
		}
	}

	// 2. Try apikey validation: /v1/models
	models, err := b.GetModels(baseURL, accessToken, platformUserID, opt)
	if err == nil && len(models) > 0 {
		return &VerifyTokenResult{
			TokenType: "apikey",
			Models:    models,
		}, nil
	}

	return &VerifyTokenResult{
		TokenType: "unknown",
	}, nil
}
