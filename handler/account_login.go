package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"metapi/aggrsite/db"
	"metapi/aggrsite/platform"
	"metapi/aggrsite/service"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type LoginAccountInput struct {
	SiteID    int64  `json:"site_id"`
	AccountID int64  `json:"account_id"`
	Username  string `json:"username"`
	Password  string `json:"password"`
	TempToken string `json:"temp_token"`
	TotpCode  string `json:"totp_code"`
	LoginStep string `json:"login_step"`
}

func isLoginShieldBlocked(message string) bool {
	text := strings.ToLower(message)
	return strings.Contains(text, "acw_sc__v2") ||
		strings.Contains(text, "var arg1") ||
		strings.Contains(text, "cdn_sec_tc") ||
		strings.Contains(text, "challenge") ||
		strings.Contains(text, "cloudflare") ||
		strings.Contains(text, "invalid character")
}

func guessPlatformUserIDFromUsername(username string) int64 {
	text := strings.TrimSpace(username)
	if text == "" {
		return 0
	}
	matches := regexp.MustCompile(`(\d{3,8})$`).FindStringSubmatch(text)
	if len(matches) < 2 {
		return 0
	}
	id, err := strconv.ParseInt(matches[1], 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

func preferredApiToken(apiToken string, apiTokens []platform.ApiTokenInfo) string {
	for _, token := range apiTokens {
		if token.Enabled && strings.TrimSpace(token.Key) != "" {
			return strings.TrimSpace(token.Key)
		}
	}
	if strings.TrimSpace(apiToken) != "" {
		return strings.TrimSpace(apiToken)
	}
	return ""
}

func LoginAccount(w http.ResponseWriter, r *http.Request) {
	var input LoginAccountInput
	if err := parseBody(r, &input); err != nil {
		fail(w, http.StatusBadRequest, "invalid body: "+err.Error())
		return
	}

	input.Username = strings.TrimSpace(input.Username)
	isSub2APITwoFactor := strings.EqualFold(strings.TrimSpace(input.LoginStep), "2fa")
	if input.SiteID == 0 || input.Username == "" || strings.TrimSpace(input.Password) == "" || (isSub2APITwoFactor && (strings.TrimSpace(input.TempToken) == "" || strings.TrimSpace(input.TotpCode) == "")) {
		fail(w, http.StatusBadRequest, "site_id and login credentials are required")
		return
	}

	site, err := db.GetSite(input.SiteID)
	if err != nil {
		fail(w, http.StatusNotFound, "site not found")
		return
	}

	var selectedAccount *db.Account
	if input.AccountID > 0 {
		selectedAccount, err = db.GetAccount(input.AccountID)
		if err != nil || selectedAccount.SiteID != site.ID {
			fail(w, http.StatusBadRequest, "account does not belong to the selected site")
			return
		}
		if !strings.EqualFold(site.Platform, "sub2api") {
			fail(w, http.StatusBadRequest, "selecting an existing account for password login is only available for Sub2API")
			return
		}
	}

	adapter := platform.GetAdapter(site.Platform)
	if adapter == nil {
		fail(w, http.StatusBadRequest, "unsupported platform: "+site.Platform)
		return
	}

	slog.Info("LoginAccount: attempting login", "site_id", site.ID, "username", input.Username)
	opt := &platform.RequestOption{
		ProxyURL:       site.ProxyURL,
		UseSystemProxy: site.UseSystemProxy,
		CustomHeaders:  site.CustomHeaders,
	}

	slog.Info("LoginAccount: attempting login", "site_id", site.ID, "site_url", site.URL, "username", input.Username, "proxy", site.ProxyURL)
	var loginResult *platform.LoginResult
	if isSub2APITwoFactor {
		adapter2FA, ok := adapter.(platform.Sub2ApiTwoFactorAdapter)
		if !ok || site.Platform != "sub2api" {
			fail(w, http.StatusBadRequest, "two-factor login is only available for Sub2API")
			return
		}
		loginResult, err = adapter2FA.Login2FA(site.URL, input.TempToken, input.TotpCode, opt)
	} else {
		loginResult, err = adapter.Login(site.URL, input.Username, input.Password, opt)
	}
	if !isSub2APITwoFactor && site.Platform == "sub2api" && (err != nil || loginResult == nil || !loginResult.Success) {
		loginMessage := ""
		if loginResult != nil {
			loginMessage = loginResult.Message
		}
		if service.AnalyzeCheckinFailure(loginMessage).Code == "TURNSTILE_REQUIRED" && site.TurnstileSiteKey != nil && strings.TrimSpace(*site.TurnstileSiteKey) != "" && service.IsTurnstileSolverConfigured() {
			if solvedToken, solveErr := service.SolveTurnstileIfConfigured(site.URL, *site.TurnstileSiteKey, opt); solveErr == nil && solvedToken != "" {
				opt.TurnstileToken = &solvedToken
				loginResult, err = adapter.Login(site.URL, input.Username, input.Password, opt)
			} else if solveErr != nil {
				slog.Warn("LoginAccount: Turnstile solver failed", "site_id", site.ID, "err", solveErr)
			}
		}
	}
	if err != nil {
		errStr := err.Error()
		slog.Error("LoginAccount: adapter.Login returned error", "site_id", site.ID, "site_url", site.URL, "username", input.Username, "error", errStr)
		if isLoginShieldBlocked(errStr) {
			fail(w, http.StatusBadRequest, fmt.Sprintf("站点存在人机验证或反爬策略 (Shield)，无法直接登录。建议在浏览器登录后提取 Session Token 或使用 API Key。[详细错误: %s]", errStr))
			return
		}
		fail(w, http.StatusInternalServerError, "login error: "+errStr)
		return
	}
	if loginResult == nil {
		fail(w, http.StatusInternalServerError, "login error: empty login result")
		return
	}

	if !loginResult.Success {
		if site.Platform == "sub2api" && loginResult.Requires2FA && strings.TrimSpace(loginResult.TempToken) != "" {
			ok(w, map[string]interface{}{
				"requires_2fa": true,
				"temp_token":   loginResult.TempToken,
				"message":      loginResult.Message,
			})
			return
		}
		slog.Error("LoginAccount: adapter.Login failed", "site_id", site.ID, "site_url", site.URL, "username", input.Username, "message", loginResult.Message)
		if isLoginShieldBlocked(loginResult.Message) {
			fail(w, http.StatusBadRequest, fmt.Sprintf("站点存在人机验证或反爬策略 (Shield)，无法直接登录。建议在浏览器登录后提取 Session Token 或使用 API Key。[详细原因: %s]", loginResult.Message))
			return
		}
		fail(w, http.StatusBadRequest, "login failed: "+loginResult.Message)
		return
	}
	slog.Info("LoginAccount: login succeeded", "site_id", site.ID, "username", input.Username, "platform_user_id", loginResult.PlatformUserID)

	guessedPlatformUserID := loginResult.PlatformUserID
	if guessedPlatformUserID <= 0 {
		guessedPlatformUserID = guessPlatformUserIDFromUsername(input.Username)
	}

	// Match the main app: fetch both the preferred token and the full upstream token list,
	// using the guessed platform user id for linuxdo_* style accounts.
	var apiToken string
	if fetchedApiToken, err := adapter.GetApiToken(site.URL, loginResult.AccessToken, guessedPlatformUserID, opt); err == nil && fetchedApiToken != "" {
		apiToken = fetchedApiToken
	}
	var apiTokens []platform.ApiTokenInfo
	if fetchedTokens, err := adapter.GetApiTokens(site.URL, loginResult.AccessToken, guessedPlatformUserID, opt); err == nil {
		apiTokens = fetchedTokens
	}
	preferredToken := preferredApiToken(apiToken, apiTokens)

	existingUsername := input.Username
	if site.Platform == "sub2api" && strings.TrimSpace(loginResult.Username) != "" {
		existingUsername = strings.TrimSpace(loginResult.Username)
	}
	existing := selectedAccount
	if existing == nil {
		existing, err = db.GetAccountBySiteAndUsername(site.ID, existingUsername)
	}

	// Create extra_config
	var cfg map[string]interface{}
	if existing != nil && existing.ExtraConfig != nil && *existing.ExtraConfig != "" {
		_ = json.Unmarshal([]byte(*existing.ExtraConfig), &cfg)
	}
	if cfg == nil {
		cfg = make(map[string]interface{})
	}
	accountUsername := existingUsername
	// A successful login is an explicit re-activation: drop any cascade-archive
	// marker so the later site restore does not fight this account's status.
	delete(cfg, db.ExtraKeyArchivedBySite)
	delete(cfg, db.ExtraKeyArchivedPrevStatus)
	cfg["credentialMode"] = "session"
	cfg["autoRelogin"] = map[string]interface{}{
		"username":       input.Username,
		"passwordCipher": service.EncryptPassword(input.Password),
		"updatedAt":      time.Now().UTC().Format(time.RFC3339),
	}
	if guessedPlatformUserID > 0 {
		cfg["platformUserId"] = guessedPlatformUserID
	}
	// Persist managed-session credentials (e.g. the rotating refresh cookie used by
	// new-api-v1) so the background refresher can keep this account alive.
	service.ApplyLoginManagedAuth(cfg, loginResult)

	cfgBytes, _ := json.Marshal(cfg)
	cfgString := string(cfgBytes)

	var accountID int64
	if existing != nil {
		accountID = existing.ID
		updates := map[string]interface{}{
			"username":        accountUsername,
			"access_token":    loginResult.AccessToken,
			"checkin_enabled": 1,
			"status":          "active",
			"extra_config":    cfgString,
		}
		// In sqlite, checkin_enabled should be 1
		if db.IsPostgres() {
			updates["checkin_enabled"] = true
		}
		if preferredToken != "" {
			updates["api_token"] = preferredToken
		}
		if err := db.UpdateAccount(accountID, updates); err != nil {
			fail(w, http.StatusInternalServerError, "failed to update account: "+err.Error())
			return
		}
	} else {
		// Create new account
		createInput := db.CreateAccountInput{
			SiteID:         site.ID,
			Username:       accountUsername,
			AccessToken:    loginResult.AccessToken,
			ApiToken:       preferredToken,
			CheckinEnabled: true,
		}
		id, err := db.CreateAccount(createInput)
		if err != nil {
			fail(w, http.StatusInternalServerError, "failed to create account: "+err.Error())
			return
		}
		accountID = id
		// Update extra_config immediately after create
		_ = db.UpdateAccount(accountID, map[string]interface{}{
			"extra_config": cfgString,
		})
	}

	if len(apiTokens) > 0 {
		for _, t := range apiTokens {
			if _, err := saveUpstreamAccountToken(accountID, t); err != nil {
				slog.Warn("LoginAccount: failed to save upstream API key", "account_id", accountID, "token_id", t.ID, "err", err)
			}
		}
	} else if preferredToken != "" {
		_, _ = db.CreateAccountToken(accountID, "default", preferredToken)
	}

	_, _ = service.RefreshBalance(accountID, service.RefreshBalanceOption{Force: true})

	account, _ := db.GetAccount(accountID)
	ok(w, map[string]interface{}{
		"account":         account,
		"api_token_found": preferredToken != "",
		"tokenCount":      len(apiTokens),
		"reusedAccount":   existing != nil,
	})
}
