package platform

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NewApiAdapter handles new-api compatible platforms,
// implementing full cookie session retry and sign_in fallback.
type NewApiAdapter struct {
	BaseAdapter
}

func init() {
	Register(&NewApiAdapter{BaseAdapter: BaseAdapter{Name: "new-api"}})
}

// ---- Resolved user-id cache ----
//
// discoverUserId is the single most expensive step for cookie-session accounts:
// it can probe up to len(BuildUserIDProbeCandidates) x len(BuildCookieCandidates)
// combinations, and it is invoked separately by Checkin, GetBalance,
// GetApiTokens and GetModels. Within one scheduled run a single account would
// therefore re-run the whole probe matrix several times (e.g. Checkin then the
// RefreshBalance that follows a successful checkin).
//
// The resolved id is stable for a given (baseURL, token) pair, so we memoize it.
// The cache key embeds the token, which means a relogin (new token) naturally
// misses the cache instead of reusing a stale id.
const resolvedUserIDCacheTTL = time.Hour

type resolvedUserIDEntry struct {
	userID    int64
	expiresAt time.Time
}

var (
	resolvedUserIDCacheMu     sync.Mutex
	resolvedUserIDCache       = map[string]resolvedUserIDEntry{}
	resolvedUserIDCleanupOnce sync.Once
)

// startResolvedUserIDCleanup launches a background goroutine that periodically
// removes expired entries from the cache, preventing unbounded memory growth
// when many distinct (baseURL, token) pairs are seen over time.
func startResolvedUserIDCleanup() {
	resolvedUserIDCleanupOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(10 * time.Minute)
			defer ticker.Stop()
			for range ticker.C {
				resolvedUserIDCacheMu.Lock()
				now := time.Now()
				for k, entry := range resolvedUserIDCache {
					if now.After(entry.expiresAt) {
						delete(resolvedUserIDCache, k)
					}
				}
				resolvedUserIDCacheMu.Unlock()
			}
		}()
	})
}

func resolvedUserIDCacheKey(baseURL, accessToken string) string {
	return strings.TrimRight(baseURL, "/") + "\x00" + accessToken
}

func lookupResolvedUserID(baseURL, accessToken string) (int64, bool) {
	startResolvedUserIDCleanup()
	key := resolvedUserIDCacheKey(baseURL, accessToken)
	resolvedUserIDCacheMu.Lock()
	defer resolvedUserIDCacheMu.Unlock()
	entry, ok := resolvedUserIDCache[key]
	if !ok {
		return 0, false
	}
	if time.Now().After(entry.expiresAt) {
		delete(resolvedUserIDCache, key)
		return 0, false
	}
	return entry.userID, true
}

func storeResolvedUserID(baseURL, accessToken string, userID int64) {
	if userID <= 0 {
		return
	}
	key := resolvedUserIDCacheKey(baseURL, accessToken)
	resolvedUserIDCacheMu.Lock()
	resolvedUserIDCache[key] = resolvedUserIDEntry{userID: userID, expiresAt: time.Now().Add(resolvedUserIDCacheTTL)}
	resolvedUserIDCacheMu.Unlock()
}

// maxCookieVariantsPerProbe bounds how many cookie header variants we try per
// candidate user id. Every candidate id is always probed with the primary
// (first) cookie candidate so a real id is never starved by the budget; the
// remaining cookie variants are only tried up to this many times total, which
// keeps the worst-case fan-out at roughly len(candidateIDs) + this budget
// instead of the full candidate x cookie cartesian product.
const maxCookieVariantsPerProbe = 8

func (a *NewApiAdapter) Login(baseURL, username, password string, opt *RequestOption) (*LoginResult, error) {
	return a.LoginWithCookieFallback(baseURL, username, password, opt)
}

// tryDecodeJwtUserId attempts to extract the user id from a JWT token payload.
func tryDecodeJwtUserId(token string) int64 {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return 0
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		// Try standard base64
		payloadBytes, err = base64.StdEncoding.DecodeString(parts[1])
		if err != nil {
			return 0
		}
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return 0
	}
	if id, ok := payload["id"].(float64); ok && id > 0 {
		return int64(id)
	}
	if sub, ok := payload["sub"]; ok {
		switch v := sub.(type) {
		case float64:
			if v > 0 {
				return int64(v)
			}
		case string:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

// discoverUserId resolves the real platform user ID for accessToken.
// Priority: passed-in platformUserID → JWT decode → Bearer /api/user/self → cookie probe.
// For cookie session tokens the Bearer steps are skipped to avoid sending a malformed
// Authorization: Bearer session=... header that may trigger server-side protection.
func (a *NewApiAdapter) discoverUserId(baseURL, accessToken string, platformUserID int64, opt *RequestOption) int64 {
	if platformUserID > 0 {
		return platformUserID
	}

	// Reuse a previously resolved id for this (baseURL, token) pair to avoid
	// re-running the full probe matrix on every Checkin/GetBalance/GetApiTokens
	// call within a scheduled run.
	if cached, ok := lookupResolvedUserID(baseURL, accessToken); ok {
		return cached
	}

	id := a.probeUserId(baseURL, accessToken, opt)
	storeResolvedUserID(baseURL, accessToken, id)
	return id
}

// probeUserId runs the actual discovery probes. Callers should prefer
// discoverUserId, which memoizes the result.
func (a *NewApiAdapter) probeUserId(baseURL, accessToken string, opt *RequestOption) int64 {
	isCookie := IsCookieSessionToken(accessToken)

	if !isCookie {
		// 1. Try JWT decode (only meaningful for Bearer tokens)
		raw := strings.TrimPrefix(strings.TrimSpace(accessToken), "Bearer ")
		if jwtID := tryDecodeJwtUserId(raw); jwtID > 0 {
			var res map[string]interface{}
			url := fmt.Sprintf("%s/api/user/self", baseURL)
			if err := a.FetchJSON(url, "GET", AuthHeaders(accessToken, jwtID), nil, &res, opt); err == nil {
				if ok, _ := res["success"].(bool); ok {
					return jwtID
				}
			}
		}

		// 2. Try Bearer without user id header, read id from response data
		{
			var res map[string]interface{}
			url := fmt.Sprintf("%s/api/user/self", baseURL)
			if err := a.FetchJSON(url, "GET", AuthHeaders(accessToken, 0), nil, &res, opt); err == nil {
				if ok, _ := res["success"].(bool); ok {
					if data, ok := res["data"].(map[string]interface{}); ok {
						if id, ok := data["id"].(float64); ok && id > 0 {
							return int64(id)
						}
					}
				}
			}
		}
	}

	// 3. Try cookie probe
	for _, cookie := range BuildCookieCandidates(accessToken) {
		var res map[string]interface{}
		url := fmt.Sprintf("%s/api/user/self", baseURL)
		_, err := FetchJSONWithCookieRetry(url, "GET", cookie, nil, nil, &res, opt)
		if err == nil {
			if ok, _ := res["success"].(bool); ok {
				if data, ok := res["data"].(map[string]interface{}); ok {
					if id, ok := data["id"].(float64); ok && id > 0 {
						return int64(id)
					}
				}
			}
		}
	}

	// 4. Try probing candidate IDs (including Gob/Regex extracted IDs).
	// Every candidate id is probed with the primary cookie so a real id is never
	// starved; extra cookie variants share a bounded budget (maxCookieVariantsPerProbe).
	cookies := BuildCookieCandidates(accessToken)
	extraCookieBudget := maxCookieVariantsPerProbe
	for _, id := range BuildUserIDProbeCandidates(accessToken) {
		for ci, cookie := range cookies {
			if ci > 0 {
				if extraCookieBudget <= 0 {
					break
				}
				extraCookieBudget--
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

// probeBearerUserId tries common user IDs with Bearer auth to find one that works.
// This mirrors the TS probeUserId that handles sites requiring New-Api-User header.
func (a *NewApiAdapter) probeBearerUserId(baseURL, accessToken string, opt *RequestOption) int64 {
	jwtID := tryDecodeJwtUserId(strings.TrimPrefix(strings.TrimSpace(accessToken), "Bearer "))
	if jwtID > 0 {
		var res map[string]interface{}
		url := fmt.Sprintf("%s/api/user/self", baseURL)
		if err := a.FetchJSON(url, "GET", AuthHeaders(accessToken, jwtID), nil, &res, opt); err == nil {
			if ok, _ := res["success"].(bool); ok {
				return jwtID
			}
		}
	}
	candidates := BuildUserIDProbeCandidates(accessToken)
	for _, id := range candidates {
		if id == jwtID {
			continue
		}
		var res map[string]interface{}
		url := fmt.Sprintf("%s/api/user/self", baseURL)
		if err := a.FetchJSON(url, "GET", AuthHeaders(accessToken, id), nil, &res, opt); err == nil {
			if ok, _ := res["success"].(bool); ok && res["data"] != nil {
				return id
			}
		}
	}
	return 0
}

// tryCookieCheckin attempts sign_in then checkin via cookie, with the given userId header.
// Returns a non-nil CheckinResult on success; updates lastErrMsg on failure.
func (a *NewApiAdapter) tryCookieCheckin(baseURL, accessToken string, userID int64, opt *RequestOption) (*CheckinResult, string) {
	var lastErrMsg string
	for _, cookie := range BuildCookieCandidates(accessToken) {
		cookieHeaders := CookieUserIDHeaders(userID)

		// Try /api/user/sign_in first (preferred by some new-api forks).
		// X-Requested-With: XMLHttpRequest is required by new-api POST endpoints as a
		// lightweight CSRF check; GET endpoints (e.g. /api/user/self) don't require it,
		// which is why token verification passes but checkin returns Unauthorized without it.
		signInURL := AppendTurnstileParam(fmt.Sprintf("%s/api/user/sign_in", baseURL), opt)
		var signInRes map[string]interface{}
		signInHeaders := mergeMaps(cookieHeaders, map[string]string{"X-Requested-With": "XMLHttpRequest"})
		signInBody := BuildCheckinBodyWithTurnstile(map[string]interface{}{}, opt)
		_, err := FetchJSONWithCookieRetry(signInURL, "POST", cookie, signInHeaders, signInBody, &signInRes, opt)
		if err == nil {
			if ok, _ := signInRes["success"].(bool); ok {
				msg := ExtractMessage(signInRes)
				if msg == "" {
					msg = "checked in via sign_in"
				}
				reward := ""
				if data, ok := signInRes["data"].(map[string]interface{}); ok {
					if r, ok := data["reward"]; ok {
						reward = fmt.Sprintf("%v", r)
					}
				}
				return &CheckinResult{Success: true, Message: msg, Reward: reward}, ""
			}
			if msg := ExtractMessage(signInRes); msg != "" {
				lastErrMsg = msg
			}
		} else {
			if lastErrMsg == "" {
				lastErrMsg = err.Error()
			}
		}

		// Try /api/user/checkin via cookie
		checkinURL := AppendTurnstileParam(fmt.Sprintf("%s/api/user/checkin", baseURL), opt)
		var checkinRes map[string]interface{}
		checkinHeaders := mergeMaps(cookieHeaders, map[string]string{"X-Requested-With": "XMLHttpRequest"})
		checkinBody := BuildCheckinBodyWithTurnstile(map[string]interface{}{}, opt)
		_, err = FetchJSONWithCookieRetry(checkinURL, "POST", cookie, checkinHeaders, checkinBody, &checkinRes, opt)
		if err == nil {
			if ok, _ := checkinRes["success"].(bool); ok {
				msg := ExtractMessage(checkinRes)
				if msg == "" {
					msg = "checkin success"
				}
				reward := ""
				if data, ok := checkinRes["data"].(map[string]interface{}); ok {
					if r, ok := data["reward"]; ok {
						reward = fmt.Sprintf("%v", r)
					}
				}
				return &CheckinResult{Success: true, Message: msg, Reward: reward}, ""
			}
			if msg := ExtractMessage(checkinRes); msg != "" {
				lastErrMsg = msg
				if !isCookieSessionFailureMessage(msg) {
					return &CheckinResult{Success: false, Message: msg}, ""
				}
			}
		} else {
			if lastErrMsg == "" {
				lastErrMsg = err.Error()
			}
		}
	}
	return nil, lastErrMsg
}

// probeAlternateCookieUserId tries common user id candidates via cookie to find a working one
// that differs from currentUserID. Mirrors TS probeAlternateUserIdByCookie.
func (a *NewApiAdapter) probeAlternateCookieUserId(baseURL, accessToken string, currentUserID int64, opt *RequestOption) int64 {
	candidates := BuildUserIDProbeCandidates(accessToken)
	cookies := BuildCookieCandidates(accessToken)
	extraCookieBudget := maxCookieVariantsPerProbe
	for _, id := range candidates {
		if id == currentUserID {
			continue
		}
		for ci, cookie := range cookies {
			if ci > 0 {
				if extraCookieBudget <= 0 {
					break
				}
				extraCookieBudget--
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

func (a *NewApiAdapter) Checkin(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (*CheckinResult, error) {
	// Resolve the actual user id before anything else (mirrors TS discoverUserId)
	resolvedUserID := a.discoverUserId(baseURL, accessToken, platformUserID, opt)

	var firstFailureMessage string

	// --- Step 1: Bearer token checkin (only for non-cookie tokens) ---
	if !IsCookieSessionToken(accessToken) {
		headers := AuthHeaders(accessToken, resolvedUserID)
		url := AppendTurnstileParam(fmt.Sprintf("%s/api/user/checkin", baseURL), opt)
		body := BuildCheckinBodyWithTurnstile(map[string]interface{}{}, opt)
		var res map[string]interface{}
		err := a.FetchJSON(url, "POST", headers, body, &res, opt)
		if err == nil {
			success, _ := res["success"].(bool)
			message := ExtractMessage(res)
			if success {
				if message == "" {
					message = "checkin success"
				}
				reward := ""
				if data, ok := res["data"].(map[string]interface{}); ok {
					if r, ok := data["reward"]; ok {
						reward = fmt.Sprintf("%v", r)
					}
				}
				return &CheckinResult{Success: true, Message: message, Reward: reward}, nil
			}
			if message != "" {
				firstFailureMessage = message
			}
		} else {
			firstFailureMessage = err.Error()
		}

		// If the failure is a definitive non-auth error, bail out early
		if firstFailureMessage != "" && !shouldFallbackToCookieCheckin(firstFailureMessage) {
			return &CheckinResult{Success: false, Message: firstFailureMessage}, nil
		}
	}

	// --- Step 2: Cookie-based checkin with resolved user id ---
	if result, errMsg := a.tryCookieCheckin(baseURL, accessToken, resolvedUserID, opt); result != nil {
		return result, nil
	} else if errMsg != "" {
		firstFailureMessage = errMsg
	}

	// --- Step 3: Probe alternate user id via cookie and retry (mirrors TS probeAlternateUserIdByCookie) ---
	alternateUserID := a.probeAlternateCookieUserId(baseURL, accessToken, resolvedUserID, opt)
	if alternateUserID > 0 {
		if result, errMsg := a.tryCookieCheckin(baseURL, accessToken, alternateUserID, opt); result != nil {
			// The alternate id is the one that actually works for this token;
			// cache it so the follow-up RefreshBalance reuses it instead of
			// re-running the probe matrix.
			storeResolvedUserID(baseURL, accessToken, alternateUserID)
			return result, nil
		} else if errMsg != "" {
			firstFailureMessage = errMsg
		}
	}

	if firstFailureMessage == "" {
		firstFailureMessage = "checkin failed"
	}
	return &CheckinResult{Success: false, Message: firstFailureMessage}, nil
}

func (a *NewApiAdapter) GetBalance(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (*BalanceInfo, error) {
	resolvedUserID := a.discoverUserId(baseURL, accessToken, platformUserID, opt)
	url := fmt.Sprintf("%s/api/user/self", baseURL)

	var res map[string]interface{}
	var lastErr error

	if !IsCookieSessionToken(accessToken) {
		headers := AuthHeaders(accessToken, resolvedUserID)
		err := a.FetchJSON(url, "GET", headers, nil, &res, opt)
		if err == nil {
			success, _ := res["success"].(bool)
			if success {
				data, _ := res["data"].(map[string]interface{})
				if data != nil {
					return parseNewApiBalance(data, 500000), nil
				}
			} else {
				lastErr = fmt.Errorf("failed: %s", ExtractMessage(res))
			}
		} else {
			lastErr = err
		}

		if lastErr != nil && !isCookieSessionFailureMessage(lastErr.Error()) {
			return nil, lastErr
		}
	}

	cookieCandidates := BuildCookieCandidates(accessToken)
	for _, cookie := range cookieCandidates {
		var cookieRes map[string]interface{}
		cookieHeaders := CookieUserIDHeaders(resolvedUserID)

		_, err := FetchJSONWithCookieRetry(url, "GET", cookie, cookieHeaders, nil, &cookieRes, opt)
		if err != nil {
			lastErr = err
			continue
		}

		success, _ := cookieRes["success"].(bool)
		if success {
			data, _ := cookieRes["data"].(map[string]interface{})
			if data != nil {
				return parseNewApiBalance(data, 500000), nil
			}
		} else {
			lastErr = fmt.Errorf("cookie failed: %s", ExtractMessage(cookieRes))
		}
	}

	if lastErr != nil {
		return nil, fmt.Errorf("failed to fetch balance: %w", lastErr)
	}
	return nil, fmt.Errorf("failed to fetch balance: no valid method found")
}

func (a *NewApiAdapter) GetApiToken(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (string, error) {
	tokens, err := a.GetApiTokens(baseURL, accessToken, platformUserID, opt)
	if err != nil {
		return "", err
	}
	for _, token := range tokens {
		if token.Enabled && strings.TrimSpace(token.Key) != "" {
			return strings.TrimSpace(token.Key), nil
		}
	}
	if len(tokens) > 0 && strings.TrimSpace(tokens[0].Key) != "" {
		return tokens[0].Key, nil
	}
	return "", fmt.Errorf("no valid api token found")
}

func (a *NewApiAdapter) GetApiTokens(baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]ApiTokenInfo, error) {
	userID := a.discoverUserId(baseURL, accessToken, platformUserID, opt)
	zeroBased := false
	return fetchAllAccountTokens(func(page int) (interface{}, error) {
		requestPage := page
		// Legacy NewAPI returns an array and numbers pages from zero. Newer
		// versions return pagination metadata and clamp p=0 to their first page.
		if page == 1 || zeroBased {
			requestPage--
		}
		endpoint := fmt.Sprintf("%s/api/token/?p=%d&size=%d&page_size=%d", strings.TrimRight(baseURL, "/"), requestPage, accountTokenPageSize, accountTokenPageSize)
		readPayload := func(response map[string]interface{}) interface{} {
			payload := response["data"]
			if page == 1 {
				_, zeroBased = payload.([]interface{})
				if metadata, ok := payload.(map[string]interface{}); ok && platformValueString(metadata["page"]) == "0" {
					zeroBased = true
				}
			}
			return payload
		}
		var response map[string]interface{}
		var lastErr error
		if !IsCookieSessionToken(accessToken) {
			lastErr = a.FetchJSON(endpoint, http.MethodGet, AuthHeaders(accessToken, userID), nil, &response, opt)
			if lastErr == nil {
				if success, _ := response["success"].(bool); success {
					return readPayload(response), nil
				}
				lastErr = fmt.Errorf("读取 API Key 列表失败: %s", ExtractMessage(response))
			}
			if !isCookieSessionFailureMessage(lastErr.Error()) {
				return nil, lastErr
			}
		}
		for _, cookie := range BuildCookieCandidates(accessToken) {
			response = nil
			_, lastErr = FetchJSONWithCookieRetry(endpoint, http.MethodGet, cookie, CookieUserIDHeaders(userID), nil, &response, opt)
			if lastErr != nil {
				continue
			}
			if success, _ := response["success"].(bool); success {
				return readPayload(response), nil
			}
			lastErr = fmt.Errorf("读取 API Key 列表失败: %s", ExtractMessage(response))
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("没有可用的账号会话")
		}
		return nil, lastErr
	}, parseApiTokensArray)
}

func (a *NewApiAdapter) GetModels(baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]string, error) {
	resolvedUserID := a.discoverUserId(baseURL, accessToken, platformUserID, opt)
	openAIModelsURL := fmt.Sprintf("%s/v1/models", baseURL)
	sessionModelsURL := fmt.Sprintf("%s/api/user/models", baseURL)
	var res map[string]interface{}
	var lastErr error

	if !IsCookieSessionToken(accessToken) {
		headers := AuthHeaders(accessToken, resolvedUserID)
		err := a.FetchJSON(openAIModelsURL, "GET", headers, nil, &res, opt)
		if err == nil {
			if data, ok := res["data"].([]interface{}); ok {
				if models := parseModelsArray(data); len(models) > 0 {
					return models, nil
				}
			}
			lastErr = fmt.Errorf("no data in models response")
		} else {
			lastErr = err
		}

		if resolvedUserID > 0 {
			var sessionRes map[string]interface{}
			if err := a.FetchJSON(sessionModelsURL, "GET", headers, nil, &sessionRes, opt); err == nil {
				if models := parseUserModelsPayload(sessionRes); len(models) > 0 {
					return models, nil
				}
			} else {
				lastErr = err
			}
		}
	}

	cookieCandidates := BuildCookieCandidates(accessToken)
	for _, cookie := range cookieCandidates {
		var cookieRes map[string]interface{}
		cookieHeaders := CookieUserIDHeaders(resolvedUserID)

		_, err := FetchJSONWithCookieRetry(openAIModelsURL, "GET", cookie, cookieHeaders, nil, &cookieRes, opt)
		if err != nil {
			lastErr = err
		} else if data, ok := cookieRes["data"].([]interface{}); ok {
			if models := parseModelsArray(data); len(models) > 0 {
				return models, nil
			}
		}

		var sessionRes map[string]interface{}
		_, err = FetchJSONWithCookieRetry(sessionModelsURL, "GET", cookie, cookieHeaders, nil, &sessionRes, opt)
		if err != nil {
			lastErr = err
			continue
		}
		if models := parseUserModelsPayload(sessionRes); len(models) > 0 {
			return models, nil
		}
		lastErr = fmt.Errorf("cookie failed: no models in response")
	}

	alternateCookieUserID := a.probeAlternateCookieUserId(baseURL, accessToken, resolvedUserID, opt)
	if alternateCookieUserID > 0 {
		for _, cookie := range cookieCandidates {
			var sessionRes map[string]interface{}
			_, err := FetchJSONWithCookieRetry(sessionModelsURL, "GET", cookie, CookieUserIDHeaders(alternateCookieUserID), nil, &sessionRes, opt)
			if err != nil {
				lastErr = err
				continue
			}
			if models := parseUserModelsPayload(sessionRes); len(models) > 0 {
				return models, nil
			}
		}
	}

	if lastErr != nil && !isCookieSessionFailureMessage(lastErr.Error()) {
		return nil, lastErr
	}
	return []string{}, nil
}

func (a *NewApiAdapter) VerifyToken(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (*VerifyTokenResult, error) {
	resolvedUserID := a.discoverUserId(baseURL, accessToken, platformUserID, opt)
	userURL := fmt.Sprintf("%s/api/user/self", baseURL)
	var lastErr error

	// Try session validation via Bearer
	if !IsCookieSessionToken(accessToken) {
		headers := AuthHeaders(accessToken, resolvedUserID)
		var userRes map[string]interface{}
		err := a.FetchJSON(userURL, "GET", headers, nil, &userRes, opt)
		if err == nil {
			success, _ := userRes["success"].(bool)
			if success {
				ui, bi := parseUserInfoAndBalance(userRes["data"])
				apiToken, _ := a.GetApiToken(baseURL, accessToken, resolvedUserID, opt)
				return &VerifyTokenResult{
					TokenType: "session",
					UserInfo:  ui,
					Balance:   bi,
					ApiToken:  apiToken,
				}, nil
			}
			lastErr = fmt.Errorf("%s", ExtractMessage(userRes))
			// If the failure message mentions New-Api-User, probe for a valid userId
			// and retry with it (mirrors TS probeUserId behavior).
			errMsg := ExtractMessage(userRes)
			if strings.Contains(errMsg, "New-Api-User") || strings.Contains(errMsg, "New-API-User") {
				probedID := a.probeBearerUserId(baseURL, accessToken, opt)
				if probedID > 0 {
					var retryRes map[string]interface{}
					retryErr := a.FetchJSON(userURL, "GET", AuthHeaders(accessToken, probedID), nil, &retryRes, opt)
					if retryErr == nil {
						if retrySuccess, _ := retryRes["success"].(bool); retrySuccess {
							ui, bi := parseUserInfoAndBalance(retryRes["data"])
							apiToken, _ := a.GetApiToken(baseURL, accessToken, probedID, opt)
							return &VerifyTokenResult{
								TokenType: "session",
								UserInfo:  ui,
								Balance:   bi,
								ApiToken:  apiToken,
							}, nil
						}
					}
				}
			}
		} else {
			lastErr = err
		}
	}

	// Try session validation via Cookie
	cookieCandidates := BuildCookieCandidates(accessToken)
	for _, cookie := range cookieCandidates {
		var userRes map[string]interface{}
		cookieHeaders := CookieUserIDHeaders(resolvedUserID)
		_, err := FetchJSONWithCookieRetry(userURL, "GET", cookie, cookieHeaders, nil, &userRes, opt)
		if err == nil {
			success, _ := userRes["success"].(bool)
			if success {
				ui, bi := parseUserInfoAndBalance(userRes["data"])
				apiToken, _ := a.GetApiToken(baseURL, accessToken, resolvedUserID, opt)
				return &VerifyTokenResult{
					TokenType: "session",
					UserInfo:  ui,
					Balance:   bi,
					ApiToken:  apiToken,
				}, nil
			}
			lastErr = fmt.Errorf("%s", ExtractMessage(userRes))
		} else {
			lastErr = err
		}
	}

	// Try with alternate cookie userId (mirrors TS probeAlternateUserIdByCookie)
	alternateCookieUserID := a.probeAlternateCookieUserId(baseURL, accessToken, resolvedUserID, opt)
	if alternateCookieUserID > 0 {
		for _, cookie := range cookieCandidates {
			var userRes map[string]interface{}
			cookieHeaders := CookieUserIDHeaders(alternateCookieUserID)
			_, err := FetchJSONWithCookieRetry(userURL, "GET", cookie, cookieHeaders, nil, &userRes, opt)
			if err == nil {
				success, _ := userRes["success"].(bool)
				if success {
					ui, bi := parseUserInfoAndBalance(userRes["data"])
					apiToken, _ := a.GetApiToken(baseURL, accessToken, alternateCookieUserID, opt)
					return &VerifyTokenResult{
						TokenType: "session",
						UserInfo:  ui,
						Balance:   bi,
						ApiToken:  apiToken,
					}, nil
				}
			}
		}
	}

	// Try apikey validation (mostly Bearer)
	models, err := a.GetModels(baseURL, accessToken, resolvedUserID, opt)
	if err == nil && len(models) > 0 {
		return &VerifyTokenResult{
			TokenType: "apikey",
			Models:    models,
		}, nil
	}

	msg := "Token verification failed"
	if lastErr != nil && strings.TrimSpace(lastErr.Error()) != "" {
		msg = lastErr.Error()
	}
	return &VerifyTokenResult{
		TokenType: "unknown",
		Message:   msg,
	}, nil
}

// Helpers

func tokenItemsFromPayload(payload interface{}) []interface{} {
	if arr, ok := payload.([]interface{}); ok {
		return arr
	}
	m, ok := payload.(map[string]interface{})
	if !ok {
		return nil
	}
	for _, key := range []string{"data", "items", "list"} {
		if arr, ok := m[key].([]interface{}); ok {
			return arr
		}
	}
	if dataMap, ok := m["data"].(map[string]interface{}); ok {
		for _, key := range []string{"items", "data", "list"} {
			if arr, ok := dataMap[key].([]interface{}); ok {
				return arr
			}
		}
	}
	return nil
}

func parseApiTokensArray(payload interface{}) []ApiTokenInfo {
	arr := tokenItemsFromPayload(payload)
	var tokens []ApiTokenInfo
	for i, item := range arr {
		if m, ok := item.(map[string]interface{}); ok {
			enabled := false
			if status, ok := m["status"].(float64); ok && status == 1 {
				enabled = true
			} else if e, ok := m["enabled"].(bool); ok && e {
				enabled = true
			} else if _, hasStatus := m["status"]; !hasStatus {
				if _, hasEnabled := m["enabled"]; !hasEnabled {
					enabled = true
				}
			}

			id := platformTokenID(m["id"])
			if rawID, exists := m["id"]; exists && rawID != nil && id == "" {
				continue
			}
			key, _ := m["key"].(string)
			key = strings.TrimSpace(key)
			if strings.ContainsAny(key, "*•") {
				key = ""
			}
			name, _ := m["name"].(string)
			name = strings.TrimSpace(name)
			if name == "" {
				if i == 0 {
					name = "default"
				} else {
					name = fmt.Sprintf("token-%d", i+1)
				}
			}
			group := ""
			if g, ok := m["group"].(string); ok {
				group = strings.TrimSpace(g)
			} else if gn, ok := m["group_name"].(string); ok {
				group = strings.TrimSpace(gn)
			} else if tg, ok := m["token_group"].(string); ok {
				group = strings.TrimSpace(tg)
			}

			if key != "" || id != "" {
				tokens = append(tokens, ApiTokenInfo{
					ID:         id,
					Name:       name,
					Key:        key,
					Enabled:    enabled,
					TokenGroup: group,
				})
			}
		}
	}
	return tokens
}

func parseModelsArray(data []interface{}) []string {
	var models []string
	for _, item := range data {
		if m, ok := item.(map[string]interface{}); ok {
			if id, ok := m["id"].(string); ok && id != "" {
				models = append(models, id)
			}
		}
	}
	return models
}

func parseUserModelsPayload(payload map[string]interface{}) []string {
	data, ok := payload["data"]
	if !ok || data == nil {
		return nil
	}
	seen := map[string]bool{}
	models := []string{}
	add := func(model string) {
		model = strings.TrimSpace(model)
		if model == "" || seen[model] {
			return
		}
		seen[model] = true
		models = append(models, model)
	}

	switch v := data.(type) {
	case []interface{}:
		for _, item := range v {
			switch m := item.(type) {
			case string:
				add(m)
			case map[string]interface{}:
				if id, ok := m["id"].(string); ok {
					add(id)
				}
			}
		}
	case map[string]interface{}:
		for model := range v {
			add(model)
		}
	}
	return models
}

func parseUserInfoAndBalance(dataObj interface{}) (*UserInfo, *BalanceInfo) {
	data, ok := dataObj.(map[string]interface{})
	if !ok || data == nil {
		return nil, nil
	}
	ui := &UserInfo{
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
	bi := &BalanceInfo{
		Balance: quota,
		Used:    used,
		Quota:   quota + used,
	}
	return ui, bi
}

func parseNewApiBalance(data map[string]interface{}, divisor float64) *BalanceInfo {
	quota := toFloat(data["quota"]) / divisor
	used := toFloat(data["used_quota"]) / divisor
	return &BalanceInfo{
		Balance: quota,
		Used:    used,
		Quota:   quota + used,
	}
}

func isMissingCheckinEndpoint(message string) bool {
	lower := strings.ToLower(message)
	return strings.Contains(lower, "invalid url") ||
		strings.Contains(lower, "404") ||
		strings.Contains(lower, "not found") ||
		strings.Contains(lower, "not support") ||
		strings.Contains(lower, "does not support checkin")
}

// mergeMaps returns a new map combining base and extra; extra keys override base.
// Nil inputs are handled gracefully.
func mergeMaps(base, extra map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func isCookieSessionFailureMessage(message string) bool {
	lower := strings.ToLower(message)
	return strings.Contains(lower, "access token") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "forbidden") ||
		strings.Contains(lower, "new-api-user") ||
		strings.Contains(lower, "user id") ||
		strings.Contains(lower, "invalid token") ||
		strings.Contains(lower, "expired") ||
		strings.Contains(lower, "无权") ||
		strings.Contains(lower, "未登录") ||
		strings.Contains(lower, "未提供") ||
		strings.Contains(lower, "未授权") ||
		strings.Contains(lower, "not login") ||
		strings.Contains(lower, "not logged") ||
		strings.Contains(lower, "invalid url (post /api/user/checkin)") ||
		strings.Contains(lower, "http 404")
}

// shouldFallbackToCookieCheckin mirrors TS shouldFallbackToCookieCheckin.
// Returns true when the Bearer checkin failure message suggests we should
// attempt a cookie-based checkin instead of giving up immediately.
func shouldFallbackToCookieCheckin(message string) bool {
	if message == "" {
		return true
	}
	lower := strings.ToLower(message)
	return strings.Contains(lower, "unexpected token") ||
		strings.Contains(lower, "not valid json") ||
		strings.Contains(lower, "<html") ||
		strings.Contains(lower, "new-api-user") ||
		strings.Contains(lower, "access token") ||
		strings.Contains(lower, "unauthorized") ||
		strings.Contains(lower, "forbidden") ||
		strings.Contains(lower, "not login") ||
		strings.Contains(lower, "not logged") ||
		strings.Contains(lower, "invalid url (post /api/user/checkin)") ||
		(strings.Contains(lower, "http 404") && strings.Contains(lower, "/api/user/checkin")) ||
		strings.Contains(lower, "未登录") ||
		strings.Contains(lower, "未提供") ||
		strings.Contains(lower, "无权")
}

func toFloat(v interface{}) float64 {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0
		}
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return 0
		}
		return parsed
	default:
		return 0
	}
}
