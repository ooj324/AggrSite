package handler

import (
	"encoding/json"
	"log/slog"
	"metapi/aggrsite/db"
	"metapi/aggrsite/platform"
	"metapi/aggrsite/service"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

// storedNewApiV1RefreshCookie returns the refresh cookie currently persisted in cfg.
func storedNewApiV1RefreshCookie(cfg map[string]interface{}) (string, bool) {
	node, _ := cfg[platform.NewApiV1AuthConfigKey].(map[string]interface{})
	if node == nil {
		return "", false
	}
	value, _ := node[platform.RefreshCookieKey].(string)
	value = strings.TrimSpace(value)
	return value, value != ""
}

func isMaskedTokenValue(token string) bool {
	return strings.Contains(token, "*") || strings.Contains(token, "•")
}

// shouldClearStaleRefreshCredentials reports whether an access token that is not a
// cookie session should invalidate stored refresh credentials.
//
// The heuristic only makes sense for platforms whose session credential is a
// cookie (new-api forks). Sub2API issues a JWT access token paired with a rotating
// refresh token, so "not a cookie" says nothing about the refresh token: applying
// the rule there silently dropped the refresh token of every Sub2API account saved
// from the account form, which is why the token appeared to vanish on save.
func shouldClearStaleRefreshCredentials(platformName, accessToken string) bool {
	if strings.EqualFold(strings.TrimSpace(platformName), "sub2api") {
		return false
	}
	return strings.TrimSpace(accessToken) != "" && !platform.IsCookieSessionToken(accessToken)
}

func getRequestOption(site *db.Site) *platform.RequestOption {
	return &platform.RequestOption{
		ProxyURL:       site.ProxyURL,
		UseSystemProxy: site.UseSystemProxy,
		CustomHeaders:  site.CustomHeaders,
	}
}

func isAgentRouterSite(platformName, siteURL string) bool {
	normalized := strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(platformName)))
	return normalized == "agentrouter" || strings.Contains(strings.ToLower(siteURL), "agentrouter")
}

func resolveVerifyCredentialMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "session", "apikey", "auto":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "auto"
	}
}

func isShieldBlockedErrorMessage(message string) bool {
	text := strings.ToLower(message)
	return strings.Contains(text, "acw_sc__v2") ||
		strings.Contains(text, "cdn_sec_tc") ||
		strings.Contains(text, "var arg1") ||
		strings.Contains(text, "challenge") ||
		strings.Contains(text, "cloudflare") ||
		strings.Contains(text, "captcha") ||
		strings.Contains(text, "invalid character")
}

func isUserIDRequiredErrorMessage(message string) bool {
	text := strings.ToLower(message)
	compact := strings.NewReplacer("-", "", "_", "", " ", "").Replace(text)
	return strings.Contains(text, "new-api-user") ||
		strings.Contains(text, "new_api_user") ||
		strings.Contains(compact, "newapiuser") ||
		strings.Contains(text, "user id required")
}

func appendSessionTokenRebindHint(message string) string {
	const hint = "请在中转站重新生成系统访问令牌后重新绑定账号"
	raw := strings.TrimSpace(message)
	if raw == "" || strings.Contains(raw, hint) {
		return raw
	}
	text := strings.ToLower(raw)
	if strings.Contains(raw, "无权进行此操作，access token 无效") ||
		strings.Contains(text, "invalid access token") ||
		strings.Contains(text, "access token is invalid") ||
		(strings.Contains(raw, "access token") && strings.Contains(raw, "无效")) {
		return raw + "，" + hint
	}
	return raw
}

func VerifyToken(w http.ResponseWriter, r *http.Request) {
	var input struct {
		SiteID         int64   `json:"siteId"`
		AccessToken    string  `json:"accessToken"`
		PlatformUserID *int64  `json:"platformUserId"`
		CredentialMode string  `json:"credentialMode"`
		ProxyURL       *string `json:"proxyUrl"`
		UseSystemProxy *bool   `json:"useSystemProxy"`
	}
	if err := parseBody(r, &input); err != nil {
		fail(w, http.StatusBadRequest, "invalid body")
		return
	}

	accessToken := strings.TrimSpace(input.AccessToken)
	if accessToken == "" {
		ok(w, map[string]interface{}{
			"success": false,
			"message": "Token 不能为空",
		})
		return
	}

	site, err := db.GetSite(input.SiteID)
	if err != nil {
		fail(w, http.StatusNotFound, "site not found")
		return
	}

	ad := platform.GetAdapter(site.Platform)
	if ad == nil {
		fail(w, http.StatusBadRequest, "unknown platform")
		return
	}

	opt := getRequestOption(site)
	if input.ProxyURL != nil {
		opt.ProxyURL = input.ProxyURL
	}
	if input.UseSystemProxy != nil {
		opt.UseSystemProxy = input.UseSystemProxy
	}

	credentialMode := resolveVerifyCredentialMode(input.CredentialMode)

	var platformUserID int64
	if input.PlatformUserID != nil && *input.PlatformUserID > 0 {
		platformUserID = *input.PlatformUserID
	}

	if credentialMode == "apikey" {
		// API Key mode: just test if we can fetch models
		models, err := ad.GetModels(site.URL, accessToken, platformUserID, opt)
		if err != nil {
			errStr := err.Error()
			shieldBlocked := isShieldBlockedErrorMessage(errStr)
			if shieldBlocked {
				ok(w, map[string]interface{}{"success": false, "shieldBlocked": true, "message": "被反爬或防火墙拦截"})
				return
			}
			ok(w, map[string]interface{}{"success": false, "message": errStr})
			return
		}
		if len(models) == 0 {
			ok(w, map[string]interface{}{
				"success": false,
				"message": "API Key 验证失败：未获取到可用模型",
			})
			return
		}
		ok(w, map[string]interface{}{
			"success":    true,
			"tokenType":  "apikey",
			"modelCount": len(models),
			"models":     models,
		})
		return
	}

	res, err := ad.VerifyToken(site.URL, accessToken, platformUserID, opt)
	if err != nil {
		errStr := err.Error()
		// Detect needsUserId or shield
		needsUserId := isUserIDRequiredErrorMessage(errStr)
		shieldBlocked := isShieldBlockedErrorMessage(errStr)
		if needsUserId || shieldBlocked {
			ok(w, map[string]interface{}{
				"success":       false,
				"needsUserId":   needsUserId,
				"shieldBlocked": shieldBlocked,
				"message":       errStr,
			})
			return
		}
		ok(w, map[string]interface{}{
			"success": false,
			"message": appendSessionTokenRebindHint(errStr),
		})
		return
	}

	if res == nil || res.TokenType == "" || res.TokenType == "unknown" {
		if isAgentRouterSite(site.Platform, site.URL) {
			message := "AgentRouter Session 验证失败：请确认站点平台为 agentrouter、用户 ID 已填写，并优先粘贴浏览器完整 Cookie header"
			if res != nil && strings.TrimSpace(res.Message) != "" {
				message = "AgentRouter Session 验证失败：" + strings.TrimSpace(res.Message)
			}
			needsUserID := platformUserID <= 0
			if strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(strings.TrimSpace(site.Platform))) != "agentrouter" {
				message = "AgentRouter 站点当前平台不是 agentrouter，请先编辑站点平台后再验证"
			} else if needsUserID {
				message = "AgentRouter 需要用户 ID (New-API-User)，请填写浏览器 localStorage user.id 或请求里的 New-API-User"
			}
			ok(w, map[string]interface{}{
				"success":     false,
				"tokenType":   "unknown",
				"needsUserId": needsUserID,
				"message":     message,
			})
			return
		}
		ok(w, map[string]interface{}{
			"success":   false,
			"tokenType": "unknown",
			"message":   "Token 验证失败：未能识别为有效 Session 或 API Key",
		})
		return
	}

	if res.TokenType == "apikey" && credentialMode == "session" {
		ok(w, map[string]interface{}{
			"success": false,
			"message": "当前凭证是 API Key，请切换到 API Key 模式，或改用 Session Token",
		})
		return
	}

	ok(w, map[string]interface{}{
		"success":    true,
		"tokenType":  res.TokenType,
		"userInfo":   res.UserInfo,
		"balance":    res.Balance,
		"apiToken":   res.ApiToken,
		"modelCount": len(res.Models),
		"models":     res.Models,
	})
}

func GenerateDashboardAccessToken(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "invalid id")
		return
	}

	account, err := db.GetAccount(id)
	if err != nil {
		fail(w, http.StatusNotFound, "account not found")
		return
	}
	site, err := db.GetSite(account.SiteID)
	if err != nil {
		fail(w, http.StatusNotFound, "site not found")
		return
	}

	ad := platform.GetAdapter(site.Platform)
	if ad == nil {
		fail(w, http.StatusBadRequest, "unknown platform")
		return
	}

	var cfg map[string]interface{}
	if account.ExtraConfig != nil && *account.ExtraConfig != "" {
		json.Unmarshal([]byte(*account.ExtraConfig), &cfg)
	}
	if cfg == nil {
		cfg = make(map[string]interface{})
	}

	platformUserID := int64(0)
	if existingID, ok := cfg["platformUserId"].(float64); ok {
		platformUserID = int64(existingID)
	}

	opt := getRequestOption(site)

	newPAT, err := ad.GenerateDashboardAccessToken(site.URL, account.AccessToken, platformUserID, opt)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	updates := map[string]interface{}{
		"access_token": newPAT,
	}

	// Clean up cookie-specific extraConfig
	cfgModified := false
	if _, ok := cfg[platform.RefreshCookieKey]; ok {
		delete(cfg, platform.RefreshCookieKey)
		cfgModified = true
	}
	// Note: in new-api fork, refresh cookie is stored under newApiV1AuthConfigKey
	if node, ok := cfg[platform.NewApiV1AuthConfigKey].(map[string]interface{}); ok {
		if _, has := node[platform.RefreshCookieKey]; has {
			delete(node, platform.RefreshCookieKey)
			cfg[platform.NewApiV1AuthConfigKey] = node
			cfgModified = true
		}
	}

	if cfgModified {
		cfgBytes, _ := json.Marshal(cfg)
		updates["extra_config"] = string(cfgBytes)
	}

	if err := db.UpdateAccount(id, updates); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	ok(w, map[string]interface{}{"success": true, "access_token": newPAT})
}

func RebindSession(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "invalid id")
		return
	}

	var input struct {
		AccessToken    string  `json:"accessToken"`
		PlatformUserID *int64  `json:"platformUserId"`
		RefreshToken   *string `json:"refreshToken"`
		RefreshCookie  *string `json:"refreshCookie"`
		TokenExpiresAt *int64  `json:"tokenExpiresAt"`
	}
	if err := parseBody(r, &input); err != nil {
		fail(w, http.StatusBadRequest, "invalid body")
		return
	}

	accessToken := strings.TrimSpace(input.AccessToken)
	if accessToken == "" {
		fail(w, http.StatusBadRequest, "accessToken is required")
		return
	}

	account, err := db.GetAccount(id)
	if err != nil {
		fail(w, http.StatusNotFound, "account not found")
		return
	}
	site, err := db.GetSite(account.SiteID)
	if err != nil {
		fail(w, http.StatusNotFound, "site not found")
		return
	}

	updates := map[string]interface{}{
		"access_token": accessToken,
	}

	var cfg map[string]interface{}
	if account.ExtraConfig != nil && *account.ExtraConfig != "" {
		json.Unmarshal([]byte(*account.ExtraConfig), &cfg)
	}
	if cfg == nil {
		cfg = make(map[string]interface{})
	}

	platformUserID := int64(0)
	if input.PlatformUserID != nil {
		platformUserID = *input.PlatformUserID
		if platformUserID > 0 {
			cfg["platformUserId"] = platformUserID
		} else {
			delete(cfg, "platformUserId")
			platformUserID = 0
		}
	} else if existingID, ok := cfg["platformUserId"].(float64); ok {
		platformUserID = int64(existingID)
	}

	if input.RefreshToken != nil {
		refreshToken := strings.TrimSpace(*input.RefreshToken)
		platform.SetSub2APIRefreshToken(cfg, refreshToken)
		if refreshToken != "" {
			if input.TokenExpiresAt != nil && *input.TokenExpiresAt > 0 {
				platform.SetManagedTokenExpiresAt(cfg, platform.NormalizeEpochMillis(*input.TokenExpiresAt))
			} else {
				platform.ClearManagedTokenExpiresAt(cfg)
			}
		} else {
			platform.ClearManagedTokenExpiresAt(cfg)
		}
	}

	if input.RefreshCookie != nil {
		platform.SetNewApiV1RefreshCookie(cfg, *input.RefreshCookie)
	}

	cfgBytes, _ := json.Marshal(cfg)
	updates["extra_config"] = string(cfgBytes)

	// Verify the new token
	ad := platform.GetAdapter(site.Platform)
	if ad != nil {
		opt := getRequestOption(site)
		res, err := ad.VerifyToken(site.URL, accessToken, platformUserID, opt)
		if err == nil && res != nil {
			if res.UserInfo != nil && res.UserInfo.Username != "" {
				updates["username"] = res.UserInfo.Username
			}
			if res.ApiToken != "" {
				updates["api_token"] = res.ApiToken
			}
		}
	}

	if err := db.UpdateAccount(id, updates); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	ok(w, map[string]interface{}{"success": true})
}

func ListAccounts(w http.ResponseWriter, r *http.Request) {
	siteID := queryInt64Ptr(r, "siteId")
	// Archived accounts (cascade-archived by a site disable) stay hidden unless
	// the caller explicitly asks for them — they are not actionable while the
	// site is disabled, and enabling the site restores them automatically.
	includeArchived := parseBoolQuery(r, "include_archived")
	accounts, err := db.ListAccountsWithSites(siteID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	result := make([]db.AccountWithSiteName, 0, len(accounts))
	for _, a := range accounts {
		a.Archived = db.IsAccountArchived(a.ExtraConfig)
		a.Display = db.ComputeAccountDisplay(a.Status, a.ExtraConfig)
		if a.Archived && !includeArchived {
			continue
		}
		result = append(result, a)
	}
	ok(w, result)
}

func GetAccount(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "invalid id")
		return
	}

	account, err := db.GetAccount(id)
	if err != nil {
		fail(w, http.StatusNotFound, "account not found")
		return
	}
	ok(w, account)
}

func CreateAccount(w http.ResponseWriter, r *http.Request) {
	var input struct {
		db.CreateAccountInput
		AccessTokens      []string `json:"accessTokens"`
		ApiTokens         []string `json:"apiTokens"`
		SkipModelFetch    *bool    `json:"skipModelFetch"`
		ProxyURL          *string  `json:"proxyUrl"`
		UseSystemProxy    *bool    `json:"useSystemProxy"`
		CheckinCredential *string  `json:"checkin_credential"`
		RefreshToken      *string  `json:"refreshToken"`
		RefreshCookie     *string  `json:"refreshCookie"`
		TokenExpiresAt    *int64   `json:"tokenExpiresAt"`
	}
	if err := parseBody(r, &input); err != nil {
		fail(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}

	if input.SiteID == 0 {
		fail(w, http.StatusBadRequest, "site_id is required")
		return
	}

	input.Username = strings.TrimSpace(input.Username)
	input.AccessToken = strings.TrimSpace(input.AccessToken)
	input.ApiToken = strings.TrimSpace(input.ApiToken)
	input.CredentialMode = strings.TrimSpace(input.CredentialMode)
	trimmedAccessTokens := input.AccessTokens[:0]
	for i := range input.AccessTokens {
		token := strings.TrimSpace(input.AccessTokens[i])
		if token != "" {
			trimmedAccessTokens = append(trimmedAccessTokens, token)
		}
	}
	input.AccessTokens = trimmedAccessTokens

	trimmedApiTokens := input.ApiTokens[:0]
	for i := range input.ApiTokens {
		token := strings.TrimSpace(input.ApiTokens[i])
		if token != "" {
			trimmedApiTokens = append(trimmedApiTokens, token)
		}
	}
	input.ApiTokens = trimmedApiTokens

	if input.AccessToken == "" && input.ApiToken == "" && len(input.AccessTokens) == 0 && len(input.ApiTokens) == 0 {
		fail(w, http.StatusBadRequest, "access_token, api_token, accessTokens or apiTokens is required")
		return
	}

	site, err := db.GetSite(input.SiteID)
	if err != nil {
		fail(w, http.StatusNotFound, "site not found")
		return
	}

	// Accounts created under a disabled site are archived alongside the rest,
	// snapshotting the requested status so enabling the site restores them.
	siteDisabled := site.Status == "disabled"
	requestedStatus := strings.ToLower(strings.TrimSpace(input.Status))
	if requestedStatus != "expired" {
		requestedStatus = "active"
	}
	if siteDisabled {
		input.Status = "disabled"
	}

	ad := platform.GetAdapter(site.Platform)
	if ad == nil {
		fail(w, http.StatusBadRequest, "unknown platform")
		return
	}

	opt := getRequestOption(site)
	if input.ProxyURL != nil {
		opt.ProxyURL = input.ProxyURL
	}
	if input.UseSystemProxy != nil {
		opt.UseSystemProxy = input.UseSystemProxy
	}

	// Batch Processing
	if len(input.AccessTokens) > 0 || len(input.ApiTokens) > 0 {
		var createdCount int
		var failedCount int
		var items []map[string]interface{}

		batchTokens := input.AccessTokens
		isBatchApiKeys := false
		if input.CredentialMode == "apikey" && len(input.ApiTokens) > 0 {
			batchTokens = input.ApiTokens
			isBatchApiKeys = true
		}

		for _, token := range batchTokens {
			if strings.TrimSpace(token) == "" {
				continue
			}
			cloneInput := input.CreateAccountInput
			if isBatchApiKeys {
				cloneInput.AccessToken = ""
				cloneInput.ApiToken = token
			} else {
				cloneInput.AccessToken = token
			}

			id, err := db.CreateAccount(cloneInput)
			if err != nil {
				failedCount++
				items = append(items, map[string]interface{}{"status": "failed", "token": token, "message": err.Error()})
				continue
			}

			// Save extra config
			cfg := make(map[string]interface{})
			if siteDisabled {
				cfg[db.ExtraKeyArchivedBySite] = true
				cfg[db.ExtraKeyArchivedPrevStatus] = requestedStatus
			}
			if input.CredentialMode != "" {
				cfg["credentialMode"] = input.CredentialMode
			}
			if input.PlatformUserID != nil && *input.PlatformUserID > 0 {
				cfg["platformUserId"] = *input.PlatformUserID
			}
			if input.ProxyURL != nil && strings.TrimSpace(*input.ProxyURL) != "" {
				cfg["proxyUrl"] = strings.TrimSpace(*input.ProxyURL)
			}
			if input.UseSystemProxy != nil {
				cfg["useSystemProxy"] = *input.UseSystemProxy
			}
			if input.CheckinCredential != nil && strings.TrimSpace(*input.CheckinCredential) != "" {
				cfg["checkin_credential"] = strings.TrimSpace(*input.CheckinCredential)
			}
			if input.RefreshToken != nil {
				platform.SetSub2APIRefreshToken(cfg, *input.RefreshToken)
			}
			if input.RefreshCookie != nil {
				platform.SetNewApiV1RefreshCookie(cfg, *input.RefreshCookie)
			}
			if input.TokenExpiresAt != nil && *input.TokenExpiresAt > 0 {
				platform.SetManagedTokenExpiresAt(cfg, platform.NormalizeEpochMillis(*input.TokenExpiresAt))
			}

			// 自动清理：如果用户手动更新了 Access Token，且它明显不再是 Cookie 而是 PAT，则自动清除残留的刷新凭据。
			// Sub2API 的 access token 本身就是 JWT，不能用“不像 Cookie”判定为 PAT。
			if shouldClearStaleRefreshCredentials(site.Platform, input.AccessToken) {
				platform.ClearNewApiV1RefreshCookie(cfg)
				platform.ClearSub2APIRefreshToken(cfg)
			}

			bs, _ := json.Marshal(cfg)
			db.UpdateAccount(id, map[string]interface{}{"extra_config": string(bs)})

			createdCount++
			items = append(items, map[string]interface{}{"status": "success", "id": id, "token": token})
		}

		ok(w, map[string]interface{}{
			"batch":        true,
			"createdCount": createdCount,
			"failedCount":  failedCount,
			"items":        items,
		})
		return
	}

	// Single Processing
	apiTokenFound := false
	usernameDetected := false

	// If missing ApiToken and it's a session token, try to fetch it
	if input.ApiToken == "" && input.AccessToken != "" && input.CredentialMode != "apikey" {
		userID := int64(0)
		if input.PlatformUserID != nil && *input.PlatformUserID > 0 {
			userID = *input.PlatformUserID
		}
		if token, err := ad.GetApiToken(site.URL, input.AccessToken, userID, opt); err == nil {
			input.ApiToken = strings.TrimSpace(token)
			apiTokenFound = true
		}
	}

	if input.Username != "" {
		usernameDetected = true
	}

	// Older clients submit the API key in access_token while selecting apikey mode.
	// Normalize it into api_token so the credential is stored in the field the
	// balance/checkin paths read, and the account is not treated as a session.
	if input.CredentialMode == "apikey" {
		if input.ApiToken == "" {
			input.ApiToken = input.AccessToken
		}
		input.AccessToken = ""
	}

	id, err := db.CreateAccount(input.CreateAccountInput)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Update ExtraConfig with Proxy overrides if present
	cfg := make(map[string]interface{})
	if siteDisabled {
		cfg[db.ExtraKeyArchivedBySite] = true
		cfg[db.ExtraKeyArchivedPrevStatus] = requestedStatus
	}
	if input.CredentialMode != "" {
		cfg["credentialMode"] = input.CredentialMode
	}
	if input.PlatformUserID != nil && *input.PlatformUserID > 0 {
		cfg["platformUserId"] = *input.PlatformUserID
	}
	if input.ProxyURL != nil && strings.TrimSpace(*input.ProxyURL) != "" {
		cfg["proxyUrl"] = strings.TrimSpace(*input.ProxyURL)
	}
	if input.UseSystemProxy != nil {
		cfg["useSystemProxy"] = *input.UseSystemProxy
	}
	if input.CheckinCredential != nil && strings.TrimSpace(*input.CheckinCredential) != "" {
		cfg["checkin_credential"] = strings.TrimSpace(*input.CheckinCredential)
	}
	if input.RefreshToken != nil {
		platform.SetSub2APIRefreshToken(cfg, *input.RefreshToken)
	}
	if input.RefreshCookie != nil {
		platform.SetNewApiV1RefreshCookie(cfg, *input.RefreshCookie)
	}
	if input.TokenExpiresAt != nil && *input.TokenExpiresAt > 0 {
		platform.SetManagedTokenExpiresAt(cfg, platform.NormalizeEpochMillis(*input.TokenExpiresAt))
	}

	// 自动清理：如果用户手动更新了 Access Token，且它明显不再是 Cookie 而是 PAT，则自动清除残留的刷新凭据。
	// Sub2API 的 access token 本身就是 JWT，不能用“不像 Cookie”判定为 PAT。
	if shouldClearStaleRefreshCredentials(site.Platform, input.AccessToken) {
		platform.ClearNewApiV1RefreshCookie(cfg)
		platform.ClearSub2APIRefreshToken(cfg)
	}

	bs, _ := json.Marshal(cfg)
	db.UpdateAccount(id, map[string]interface{}{"extra_config": string(bs)})

	// Trigger async sync logic
	go func() {
		userID := int64(0)
		if input.PlatformUserID != nil && *input.PlatformUserID > 0 {
			userID = *input.PlatformUserID
		}
		activeAccessToken := input.AccessToken

		// sync balance
		if input.CredentialMode != "apikey" && activeAccessToken != "" {
			service.RefreshBalance(id, service.RefreshBalanceOption{Force: true})
			if account, err := db.GetAccount(id); err == nil {
				activeAccessToken = account.AccessToken
			}
		}

		// sync tokens
		if input.CredentialMode != "apikey" && activeAccessToken != "" {
			if tokens, err := ad.GetApiTokens(site.URL, activeAccessToken, userID, opt); err == nil {
				if input.ApiToken == "" {
					if preferredToken := preferredApiToken("", tokens); preferredToken != "" {
						_ = db.UpdateAccount(id, map[string]interface{}{"api_token": preferredToken})
					}
				}
				for _, t := range tokens {
					if _, err := saveUpstreamAccountToken(id, t); err != nil {
						slog.Warn("Failed to save upstream API key", "account_id", id, "token_id", t.ID, "err", err)
					}
				}
			}
		}
	}()

	ok(w, map[string]interface{}{
		"id":               id,
		"batch":            false,
		"queued":           true,
		"tokenType":        input.CredentialMode,
		"message":          "账号已添加，后台正在同步初始化信息。",
		"usernameDetected": usernameDetected,
		"apiTokenFound":    apiTokenFound,
	})
}

func UpdateAccount(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "invalid id")
		return
	}

	var fields map[string]interface{}
	if err := parseBody(r, &fields); err != nil {
		fail(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}

	delete(fields, "id")
	delete(fields, "created_at")
	delete(fields, "skipModelFetch")
	delete(fields, "skip_model_fetch")

	// Merge extra config fields
	account, err := db.GetAccount(id)
	if err != nil {
		fail(w, http.StatusNotFound, "account not found")
		return
	}

	var cfg map[string]interface{}
	if account.ExtraConfig != nil && *account.ExtraConfig != "" {
		json.Unmarshal([]byte(*account.ExtraConfig), &cfg)
	}
	if cfg == nil {
		cfg = make(map[string]interface{})
	}

	cfgModified := false
	if v, ok := fields["proxyUrl"]; ok {
		if s, isStr := v.(string); isStr && strings.TrimSpace(s) != "" {
			s = strings.TrimSpace(s)
			cfg["proxyUrl"] = s
		} else {
			delete(cfg, "proxyUrl")
		}
		delete(fields, "proxyUrl")
		cfgModified = true
	}
	if v, ok := fields["useSystemProxy"]; ok {
		if b, isBool := v.(bool); isBool {
			cfg["useSystemProxy"] = b
		} else {
			delete(cfg, "useSystemProxy")
		}
		delete(fields, "useSystemProxy")
		cfgModified = true
	}
	if v, ok := fields["credentialMode"]; ok {
		if s, isStr := v.(string); isStr && strings.TrimSpace(s) != "" {
			s = strings.TrimSpace(s)
			cfg["credentialMode"] = s
		}
		delete(fields, "credentialMode")
		cfgModified = true
	}
	if v, ok := fields["checkin_credential"]; ok {
		if s, isStr := v.(string); isStr {
			s = strings.TrimSpace(s)
			if s != "" {
				cfg["checkin_credential"] = s
			} else {
				delete(cfg, "checkin_credential")
			}
		}
		delete(fields, "checkin_credential")
		cfgModified = true
	}
	if v, ok := fields["platformUserId"]; ok {
		if f, isNum := v.(float64); isNum && f > 0 {
			cfg["platformUserId"] = int64(f)
		} else {
			delete(cfg, "platformUserId")
		}
		delete(fields, "platformUserId")
		cfgModified = true
	}
	if v, ok := fields["refreshToken"]; ok {
		if s, isStr := v.(string); isStr {
			platform.SetSub2APIRefreshToken(cfg, s)
		}
		delete(fields, "refreshToken")
		cfgModified = true
	}
	if v, ok := fields["refreshCookie"]; ok {
		if s, isStr := v.(string); isStr {
			// The refresh cookie rotates upstream on every managed refresh, so replacing a
			// stored value from a form is only correct when the operator really pasted a
			// fresh one: a stale echo makes the next refresh look like a replay and can
			// cost the whole upstream session. Log the replacement so that failure mode
			// is traceable.
			if stored, hadStored := storedNewApiV1RefreshCookie(cfg); hadStored && strings.TrimSpace(s) != stored {
				slog.Info("Replacing stored new-api refresh cookie from account update",
					"account_id", id, "cleared", strings.TrimSpace(s) == "")
			}
			platform.SetNewApiV1RefreshCookie(cfg, s)
		}
		delete(fields, "refreshCookie")
		cfgModified = true
	}
	if v, ok := fields["tokenExpiresAt"]; ok {
		if f, isNum := v.(float64); isNum && f > 0 {
			platform.SetManagedTokenExpiresAt(cfg, platform.NormalizeEpochMillis(int64(f)))
		} else {
			platform.ClearManagedTokenExpiresAt(cfg)
		}
		delete(fields, "tokenExpiresAt")
		cfgModified = true
	}

	delete(fields, "skipModelFetch")
	delete(fields, "accessTokens")

	if token, ok := fields["access_token"].(string); ok {
		fields["access_token"] = strings.TrimSpace(token)
	}
	if token, ok := fields["api_token"].(string); ok {
		fields["api_token"] = strings.TrimSpace(token)
	}
	if username, ok := fields["username"].(string); ok {
		fields["username"] = strings.TrimSpace(username)
	}
	if status, ok := fields["status"].(string); ok {
		newStatus := strings.TrimSpace(status)
		fields["status"] = newStatus
		// An explicit status *change* is user intent: drop any cascade-archive
		// marker so a later site enable/restore does not resurrect or revert
		// this account against what the user just asked for. An unchanged
		// status (e.g. the edit form re-saving "disabled" on an archived
		// account) keeps the marker so the site cascade still applies.
		if newStatus != db.NormalizeAccountStatus(account.Status) {
			if _, exists := cfg[db.ExtraKeyArchivedBySite]; exists {
				delete(cfg, db.ExtraKeyArchivedBySite)
				delete(cfg, db.ExtraKeyArchivedPrevStatus)
				cfgModified = true
			}
		}
	}

	if cfgModified {
		bs, _ := json.Marshal(cfg)
		fields["extra_config"] = string(bs)
	}

	if err := db.UpdateAccount(id, fields); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	account, _ = db.GetAccount(id)
	ok(w, account)
}

func DeleteAccount(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "invalid id")
		return
	}

	if err := db.DeleteAccount(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	ok(w, map[string]interface{}{"deleted": true})
}

// ---- Account Tokens ----

func ListAccountTokens(w http.ResponseWriter, r *http.Request) {
	accountID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid account id")
		return
	}

	tokens, err := db.ListAccountTokens(accountID)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	ok(w, tokens)
}

type createTokenInput struct {
	Name  string `json:"name"`
	Token string `json:"token"`
}

func CreateAccountToken(w http.ResponseWriter, r *http.Request) {
	accountID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "invalid account id")
		return
	}

	var input createTokenInput
	if err := parseBody(r, &input); err != nil {
		fail(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}

	if input.Name == "" || input.Token == "" {
		fail(w, http.StatusBadRequest, "name and token are required")
		return
	}
	if isMaskedTokenValue(input.Token) {
		fail(w, http.StatusBadRequest, "masked token cannot be saved; paste the full token value")
		return
	}

	id, err := db.CreateAccountToken(accountID, input.Name, input.Token)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	ok(w, map[string]interface{}{"id": id})
}

func DeleteAccountToken(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "invalid id")
		return
	}

	if err := db.DeleteAccountToken(id); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}

	ok(w, map[string]interface{}{"deleted": true})
}
