package platform

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

func (a *Sub2ApiAdapter) GetAccountPlatformInfo(baseURL, accessToken string, _ int64, opt *RequestOption) (*AccountPlatformInfo, error) {
	user, err := fetchSub2AuthMe(a, baseURL, accessToken, opt)
	if err != nil {
		return nil, err
	}
	balance := toFloat(user["balance"])
	info := &AccountPlatformInfo{
		UserInfo: &UserInfo{
			Username: firstPlatformString(user, "username"), Email: firstPlatformString(user, "email"),
			DisplayName: firstPlatformString(user, "display_name", "displayName"),
		},
		CurrentGroup: firstPlatformString(user, "group", "group_name", "group_id", "groupId"),
		Balance:      &BalanceInfo{Balance: balance, Quota: balance},
		Groups:       []PlatformGroup{},
	}
	if info.UserInfo.Username == "" {
		info.UserInfo.Username = info.UserInfo.Email
	}
	path := "/api/v1/groups/available"
	var response map[string]interface{}
	if err := a.FetchJSON(normalizeSub2BaseURL(baseURL)+path, http.MethodGet, sub2AuthHeaders(accessToken), nil, &response, opt); err != nil {
		info.GroupsError = "读取可用分组失败: " + err.Error()
	} else if data, err := parseSub2Envelope(response, path); err != nil {
		info.GroupsError = "读取可用分组失败: " + err.Error()
	} else {
		info.Groups = parsePlatformGroups(data)
	}
	groupID := firstPlatformString(user, "group_id", "groupId")
	for _, group := range info.Groups {
		if group.ID == groupID {
			info.CurrentGroup = group.Name
			break
		}
	}
	// Sub2API assigns groups to keys. Available groups alone do not identify a
	// current user group, so keep CurrentGroup empty when auth/me omits it.
	return info, nil
}

func (a *Sub2ApiAdapter) GetManagedAccountApiTokens(baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]ApiTokenInfo, error) {
	tokens, err := a.GetApiTokens(baseURL, accessToken, platformUserID, opt)
	if err != nil {
		return nil, err
	}
	for i := range tokens {
		tokens[i].HasFullKey = tokens[i].Key != "" && !strings.ContainsAny(tokens[i].Key, "*•")
	}
	return tokens, nil
}

func (a *Sub2ApiAdapter) RevealAccountApiToken(baseURL, accessToken string, _ int64, tokenID string, opt *RequestOption) (string, error) {
	tokenID, err := validatePlatformTokenID(tokenID)
	if err != nil {
		return "", err
	}
	for _, prefix := range []string{"/api/v1/keys/", "/api/v1/api-keys/"} {
		path := prefix + tokenID
		var response map[string]interface{}
		if err := a.FetchJSON(normalizeSub2BaseURL(baseURL)+path, http.MethodGet, sub2AuthHeaders(accessToken), nil, &response, opt); err != nil {
			if prefix == "/api/v1/keys/" && managementEndpointMissing(err) {
				continue
			}
			return "", err
		}
		data, err := parseSub2Envelope(response, path)
		if err != nil {
			return "", err
		}
		items := parseSub2TokenItems(data)
		for _, item := range items {
			if item.ID == tokenID && item.Key != "" && !strings.ContainsAny(item.Key, "*•") {
				return item.Key, nil
			}
		}
		return "", fmt.Errorf("Sub2API 未返回该 API Key 的完整值")
	}
	return "", fmt.Errorf("Sub2API 不支持读取完整 API Key")
}

func (a *Sub2ApiAdapter) CreateAccountApiToken(baseURL, accessToken string, _ int64, input CreateApiTokenInput, opt *RequestOption) (*ApiTokenInfo, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, fmt.Errorf("API Key 名称不能为空")
	}
	payload := map[string]interface{}{"name": name}
	if groupID := strings.TrimSpace(input.Group); groupID != "" {
		id, err := strconv.ParseInt(groupID, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("Sub2API 分组 ID 必须为正整数")
		}
		payload["group_id"] = id
	}
	for _, path := range []string{"/api/v1/keys", "/api/v1/api-keys"} {
		var response map[string]interface{}
		if err := a.FetchJSON(normalizeSub2BaseURL(baseURL)+path, http.MethodPost, sub2AuthHeaders(accessToken), payload, &response, opt); err != nil {
			if path == "/api/v1/keys" && managementEndpointMissing(err) {
				continue
			}
			return nil, fmt.Errorf("创建 Sub2API Key 请求失败，请刷新列表确认结果: %w", err)
		}
		data, err := parseSub2Envelope(response, path)
		if err != nil {
			return nil, fmt.Errorf("创建 Sub2API Key 失败: %w", err)
		}
		items := parseSub2TokenItems(data)
		if len(items) != 1 || items[0].ID == "" {
			return nil, fmt.Errorf("Sub2API 已创建 Key，但未返回令牌 ID；请刷新列表")
		}
		created := items[0]
		created.HasFullKey = created.Key != "" && !strings.ContainsAny(created.Key, "*•")
		if !created.HasFullKey {
			created.Key = ""
			created.Warning = "API Key 已创建，请点击显示或复制以读取完整密钥"
		}
		return &created, nil
	}
	return nil, fmt.Errorf("Sub2API 不支持创建 API Key")
}

func (a *Sub2ApiAdapter) DeleteAccountApiToken(baseURL, accessToken string, _ int64, tokenID string, opt *RequestOption) error {
	tokenID, err := validatePlatformTokenID(tokenID)
	if err != nil {
		return err
	}
	for _, prefix := range []string{"/api/v1/keys/", "/api/v1/api-keys/"} {
		path := prefix + tokenID
		var response map[string]interface{}
		if err := a.FetchJSON(normalizeSub2BaseURL(baseURL)+path, http.MethodDelete, sub2AuthHeaders(accessToken), nil, &response, opt); err != nil {
			if prefix == "/api/v1/keys/" && managementEndpointMissing(err) {
				continue
			}
			return err
		}
		_, err := parseSub2Envelope(response, path)
		return err
	}
	return fmt.Errorf("Sub2API 不支持删除 API Key")
}

func (a *Sub2ApiAdapter) GetAPIKeyModels(baseURL, apiKey string, _ int64, opt *RequestOption) ([]string, error) {
	if models := a.fetchModelsByToken(baseURL, apiKey, opt); len(models) > 0 {
		return models, nil
	}
	return nil, fmt.Errorf("使用所选 API Key 未获取到可用模型，请检查分组、状态和权限")
}
