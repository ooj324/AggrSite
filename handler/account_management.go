package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"metapi/aggrsite/db"
	"metapi/aggrsite/platform"
	"metapi/aggrsite/service"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

type managedAccountToken struct {
	ID         string `json:"id,omitempty"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	TokenGroup string `json:"tokenGroup,omitempty"`
	HasFullKey bool   `json:"hasFullKey"`
	CanReveal  bool   `json:"canReveal"`
}

type accountPlatformDetails struct {
	Info        *platform.AccountPlatformInfo `json:"info"`
	Tokens      []managedAccountToken         `json:"tokens"`
	Models      []string                      `json:"models"`
	TokensError string                        `json:"tokensError,omitempty"`
	InfoError   string                        `json:"infoError,omitempty"`
	ModelsAt    string                        `json:"modelsAt,omitempty"`
}

func loadAccountPlatform(id int64) (*db.AccountWithSite, platform.Adapter, int64, *platform.RequestOption, error) {
	row, err := db.GetAccountWithSite(id)
	if err != nil {
		return nil, nil, 0, nil, err
	}
	adapter := platform.GetAdapter(row.SitePlatform)
	if adapter == nil {
		return nil, nil, 0, nil, fmt.Errorf("未知平台：%s", row.SitePlatform)
	}
	site, err := db.GetSite(row.SiteID)
	if err != nil {
		return nil, nil, 0, nil, err
	}
	cfg, err := readAccountManagementConfig(&row.Account)
	if err != nil {
		return nil, nil, 0, nil, err
	}
	userID := 0
	switch value := cfg["platformUserId"].(type) {
	case float64:
		userID = int(value)
	case int64:
		userID = int(value)
	case int:
		userID = value
	case string:
		userID, _ = strconv.Atoi(strings.TrimSpace(value))
	}
	opt := getRequestOption(site)
	if proxyURL, ok := cfg["proxyUrl"].(string); ok && strings.TrimSpace(proxyURL) != "" {
		proxyURL = strings.TrimSpace(proxyURL)
		opt.ProxyURL = &proxyURL
	}
	if useSystemProxy, ok := cfg["useSystemProxy"].(bool); ok {
		opt.UseSystemProxy = &useSystemProxy
	}
	return row, adapter, int64(userID), opt, nil
}

func resolveAccountPlatformSession(row *db.AccountWithSite, opt *platform.RequestOption) (string, error) {
	if row == nil {
		return "", fmt.Errorf("账号不存在")
	}
	accessToken := strings.TrimSpace(row.AccessToken)
	if service.IsManagedSessionPlatform(row.SitePlatform) {
		refreshed, _, _, err := service.EnsureManagedSession(*row, opt)
		if err != nil {
			return "", fmt.Errorf("账号会话暂不可用: %w", err)
		}
		accessToken = strings.TrimSpace(refreshed)
	}
	if accessToken == "" {
		return "", fmt.Errorf("该账号没有可用的面板会话；请先重新绑定账号")
	}
	return accessToken, nil
}

func validateAccountPlatformTokenID(raw string) (string, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || id <= 0 {
		return "", fmt.Errorf("API Key ID 无效")
	}
	return strconv.FormatInt(id, 10), nil
}

func accountPlatformManagement(id int64) (*db.AccountWithSite, platform.AccountManagementAdapter, int64, *platform.RequestOption, error) {
	row, adapter, userID, opt, err := loadAccountPlatform(id)
	if err != nil {
		return nil, nil, 0, nil, err
	}
	management, ok := adapter.(platform.AccountManagementAdapter)
	if !ok {
		return nil, nil, 0, nil, fmt.Errorf("该平台暂不支持账号详情管理")
	}
	return row, management, userID, opt, nil
}

func readAccountManagementConfig(account *db.Account) (map[string]interface{}, error) {
	cfg := map[string]interface{}{}
	if account != nil && account.ExtraConfig != nil && strings.TrimSpace(*account.ExtraConfig) != "" {
		if err := json.Unmarshal([]byte(*account.ExtraConfig), &cfg); err != nil {
			return nil, fmt.Errorf("账号配置格式无效: %w", err)
		}
	}
	if cfg == nil {
		cfg = map[string]interface{}{}
	}
	return cfg, nil
}

func savedAccountPlatformModels(account *db.Account) ([]string, string) {
	cfg, err := readAccountManagementConfig(account)
	if err != nil {
		return []string{}, ""
	}
	models := []string{}
	if raw, ok := cfg["platformManagementModels"].([]interface{}); ok {
		for _, item := range raw {
			if name, ok := item.(string); ok && strings.TrimSpace(name) != "" {
				models = append(models, strings.TrimSpace(name))
			}
		}
	}
	at, _ := cfg["platformManagementModelsAt"].(string)
	return models, at
}

func saveUpstreamAccountToken(accountID int64, token platform.ApiTokenInfo) (int64, error) {
	if token.ID != "" {
		return db.UpsertAccountPlatformToken(accountID, token.ID, token.Name, token.Key, token.TokenGroup, token.Enabled)
	}
	return db.CreateAccountToken(accountID, token.Name, token.Key)
}

func ListAccountPlatformInfo(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "账号 ID 无效")
		return
	}
	row, management, userID, opt, err := accountPlatformManagement(id)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	models, modelsAt := savedAccountPlatformModels(&row.Account)
	details := accountPlatformDetails{Tokens: []managedAccountToken{}, Models: models, ModelsAt: modelsAt}
	accessToken, err := resolveAccountPlatformSession(row, opt)
	if err != nil {
		details.InfoError = err.Error()
		details.TokensError = err.Error()
		ok(w, details)
		return
	}
	info, infoErr := management.GetAccountPlatformInfo(row.SiteURL, accessToken, userID, opt)
	upstreamTokens, tokensErr := management.GetManagedAccountApiTokens(row.SiteURL, accessToken, userID, opt)
	details.Info = info
	if infoErr != nil {
		details.InfoError = "读取上游账号信息失败: " + infoErr.Error()
	}
	if tokensErr != nil {
		details.TokensError = "读取上游 API Key 列表失败: " + tokensErr.Error()
		ok(w, details)
		return
	}
	resultTokens := make([]managedAccountToken, 0, len(upstreamTokens))
	keepIDs := make(map[string]bool, len(upstreamTokens))
	for _, token := range upstreamTokens {
		localHasKey := false
		if token.ID != "" {
			keepIDs[token.ID] = true
			if _, upsertErr := db.UpsertAccountPlatformToken(id, token.ID, token.Name, token.Key, token.TokenGroup, token.Enabled); upsertErr != nil {
				fail(w, http.StatusInternalServerError, "同步 API Key 元数据失败: "+upsertErr.Error())
				return
			}
			if local, getErr := db.GetAccountPlatformToken(id, token.ID); getErr == nil {
				localHasKey = strings.TrimSpace(local.Token) != ""
			} else {
				fail(w, http.StatusInternalServerError, "读取本地 API Key 失败: "+getErr.Error())
				return
			}
		}
		resultTokens = append(resultTokens, managedAccountToken{
			ID: token.ID, Name: token.Name, Enabled: token.Enabled, TokenGroup: token.TokenGroup,
			HasFullKey: localHasKey, CanReveal: token.ID != "",
		})
	}
	if err := db.DeleteAccountPlatformTokensExcept(id, keepIDs); err != nil {
		fail(w, http.StatusInternalServerError, "同步 API Key 列表失败: "+err.Error())
		return
	}
	details.Tokens = resultTokens
	ok(w, details)
}

func CreateAccountPlatformToken(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "账号 ID 无效")
		return
	}
	var input platform.CreateApiTokenInput
	if err := parseBody(r, &input); err != nil {
		fail(w, http.StatusBadRequest, "请求内容无效: "+err.Error())
		return
	}
	if strings.TrimSpace(input.Name) == "" {
		fail(w, http.StatusBadRequest, "API Key 名称不能为空")
		return
	}
	row, management, userID, opt, err := accountPlatformManagement(id)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	accessToken, err := resolveAccountPlatformSession(row, opt)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := management.CreateAccountApiToken(row.SiteURL, accessToken, userID, input, opt)
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	if created == nil || strings.TrimSpace(created.ID) == "" {
		fail(w, http.StatusBadGateway, "上游已处理创建请求，但未返回可管理的 Key ID")
		return
	}
	if _, err := db.UpsertAccountPlatformToken(id, created.ID, created.Name, created.Key, created.TokenGroup, created.Enabled); err != nil {
		fail(w, http.StatusInternalServerError, "Key 已创建，但本地保存失败: "+err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ok(w, map[string]interface{}{
		"id": created.ID, "name": created.Name, "key": created.Key,
		"enabled": created.Enabled, "tokenGroup": created.TokenGroup,
		"hasFullKey": created.Key != "", "canReveal": true, "warning": created.Warning,
	})
}

func RevealAccountPlatformToken(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "账号 ID 无效")
		return
	}
	tokenID, err := validateAccountPlatformTokenID(chi.URLParam(r, "tokenId"))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	row, management, userID, opt, err := accountPlatformManagement(id)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	accessToken, err := resolveAccountPlatformSession(row, opt)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	key, err := management.RevealAccountApiToken(row.SiteURL, accessToken, userID, tokenID, opt)
	if err != nil {
		fail(w, http.StatusBadGateway, "读取完整 API Key 失败: "+err.Error())
		return
	}
	local, getErr := db.GetAccountPlatformToken(id, tokenID)
	if getErr == nil {
		_, err = db.UpsertAccountPlatformToken(id, tokenID, local.Name, key, nullStr(local.TokenGroup), boolValue(local.Enabled))
	} else {
		_, err = db.UpsertAccountPlatformToken(id, tokenID, "token-"+tokenID, key, "", true)
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, "API Key 已读取，但保存到本地失败: "+err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	ok(w, map[string]string{"id": tokenID, "key": key})
}

// reconcileAccountPlatformTokenForDelete identifies legacy credentials before the
// upstream key disappears. Match by its full value, never by a non-unique name.
func reconcileAccountPlatformTokenForDelete(row *db.AccountWithSite, management platform.AccountManagementAdapter, accessToken string, userID int64, tokenID string, opt *platform.RequestOption) error {
	local, err := db.GetAccountPlatformToken(row.ID, tokenID)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if local != nil && strings.TrimSpace(local.Token) != "" {
		return nil
	}
	tokens, err := db.ListAccountTokens(row.ID)
	if err != nil {
		return err
	}
	unlinked := strings.TrimSpace(nullStr(row.ApiToken)) != ""
	for _, token := range tokens {
		if token.Token == nullStr(row.ApiToken) && strings.TrimSpace(nullStr(token.UpstreamID)) != "" {
			unlinked = false
		}
	}
	for _, token := range tokens {
		if strings.TrimSpace(token.Token) != "" && strings.TrimSpace(nullStr(token.UpstreamID)) == "" {
			unlinked = true
			break
		}
	}
	if !unlinked {
		return nil
	}
	key, err := management.RevealAccountApiToken(row.SiteURL, accessToken, userID, tokenID, opt)
	if err != nil {
		return fmt.Errorf("关联历史凭据失败，尚未删除上游 Key: %w", err)
	}
	name, group, enabled := "token-"+tokenID, "", true
	if local != nil {
		name, group, enabled = local.Name, nullStr(local.TokenGroup), boolValue(local.Enabled)
	}
	_, err = db.UpsertAccountPlatformToken(row.ID, tokenID, name, key, group, enabled)
	return err
}

func DeleteAccountPlatformToken(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "账号 ID 无效")
		return
	}
	tokenID, err := validateAccountPlatformTokenID(chi.URLParam(r, "tokenId"))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	row, management, userID, opt, err := accountPlatformManagement(id)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	accessToken, err := resolveAccountPlatformSession(row, opt)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := reconcileAccountPlatformTokenForDelete(row, management, accessToken, userID, tokenID, opt); err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	if err := management.DeleteAccountApiToken(row.SiteURL, accessToken, userID, tokenID, opt); err != nil {
		fail(w, http.StatusBadGateway, "删除上游 API Key 失败: "+err.Error())
		return
	}
	if err := db.DeleteAccountPlatformToken(id, tokenID); err != nil {
		fail(w, http.StatusInternalServerError, "上游 Key 已删除，但本地更新失败: "+err.Error())
		return
	}
	ok(w, map[string]bool{"deleted": true})
}

func SyncAccountPlatformModels(w http.ResponseWriter, r *http.Request) {
	id, valid := parseID(r)
	if !valid {
		fail(w, http.StatusBadRequest, "账号 ID 无效")
		return
	}
	var input struct {
		TokenID string `json:"tokenId"`
	}
	if err := parseBody(r, &input); err != nil {
		fail(w, http.StatusBadRequest, "请求内容无效: "+err.Error())
		return
	}
	row, adapter, userID, opt, err := loadAccountPlatform(id)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	credential := ""
	tokenID := strings.TrimSpace(input.TokenID)
	if tokenID != "" {
		tokenID, err = validateAccountPlatformTokenID(tokenID)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		local, getErr := db.GetAccountPlatformToken(id, tokenID)
		if getErr == nil {
			credential = strings.TrimSpace(local.Token)
		}
		if credential == "" {
			management, ok := adapter.(platform.AccountManagementAdapter)
			if !ok {
				fail(w, http.StatusBadRequest, "该平台暂不支持读取 API Key")
				return
			}
			session, sessionErr := resolveAccountPlatformSession(row, opt)
			if sessionErr != nil {
				fail(w, http.StatusBadRequest, sessionErr.Error())
				return
			}
			credential, err = management.RevealAccountApiToken(row.SiteURL, session, userID, tokenID, opt)
			if err != nil {
				fail(w, http.StatusBadGateway, "读取完整 API Key 失败: "+err.Error())
				return
			}
			name, group, enabled := "token-"+tokenID, "", true
			if getErr == nil {
				name, group, enabled = local.Name, nullStr(local.TokenGroup), boolValue(local.Enabled)
			}
			if _, saveErr := db.UpsertAccountPlatformToken(id, tokenID, name, credential, group, enabled); saveErr != nil {
				fail(w, http.StatusInternalServerError, "读取到 API Key，但本地保存失败: "+saveErr.Error())
				return
			}
		}
	} else if row.ApiToken != nil {
		credential = strings.TrimSpace(*row.ApiToken)
	}
	if credential == "" {
		credential, err = resolveAccountPlatformSession(row, opt)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	var models []string
	if tokenID != "" || (row.ApiToken != nil && credential == strings.TrimSpace(*row.ApiToken)) {
		keyModels, supported := adapter.(interface {
			GetAPIKeyModels(string, string, int64, *platform.RequestOption) ([]string, error)
		})
		if !supported {
			fail(w, http.StatusBadRequest, "该平台不支持使用 API Key 拉取模型")
			return
		}
		models, err = keyModels.GetAPIKeyModels(row.SiteURL, credential, userID, opt)
	} else {
		models, err = adapter.GetModels(row.SiteURL, credential, userID, opt)
	}
	if err != nil {
		fail(w, http.StatusBadGateway, "手动拉取模型失败: "+err.Error())
		return
	}
	if len(models) == 0 {
		fail(w, http.StatusBadGateway, "上游未返回可用模型")
		return
	}
	modelsAt := time.Now().UTC().Format(time.RFC3339)
	if err := db.MergeAccountExtraConfig(id, map[string]interface{}{
		"platformManagementModels": models, "platformManagementModelsAt": modelsAt,
	}); err != nil {
		fail(w, http.StatusInternalServerError, "保存模型列表失败: "+err.Error())
		return
	}
	ok(w, map[string]interface{}{"models": models, "modelsAt": modelsAt})
}

func boolValue(value *bool) bool {
	return value == nil || *value
}
