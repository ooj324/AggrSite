package platform

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
)

func fetchAccountJSON(base *BaseAdapter, baseURL, accessToken string, platformUserID int64, method, path string, body, out interface{}, opt *RequestOption) error {
	endpoint := strings.TrimRight(baseURL, "/") + path
	if IsCookieSessionToken(accessToken) {
		usedCookie, err := fetchJSONWithSessionCookie(endpoint, method, accessToken, platformUserID, nil, body, out, opt)
		if usedCookie {
			return err
		}
	}
	return base.FetchJSON(endpoint, method, AuthHeaders(accessToken, platformUserID), body, out, opt)
}

func (a *NewApiAdapter) GetAccountPlatformInfo(baseURL, accessToken string, platformUserID int64, opt *RequestOption) (*AccountPlatformInfo, error) {
	userID := a.discoverUserId(baseURL, accessToken, platformUserID, opt)
	var response map[string]interface{}
	if err := fetchAccountJSON(&a.BaseAdapter, baseURL, accessToken, userID, http.MethodGet, "/api/user/self", nil, &response, opt); err != nil {
		return nil, fmt.Errorf("读取 NewAPI 用户信息失败: %w", err)
	}
	if success, _ := response["success"].(bool); !success {
		return nil, fmt.Errorf("读取 NewAPI 用户信息失败: %s", ExtractMessage(response))
	}
	info := &AccountPlatformInfo{}
	info.UserInfo, info.Balance = parseUserInfoAndBalance(response["data"])
	if user, ok := response["data"].(map[string]interface{}); ok && user != nil {
		info.CurrentGroup = firstPlatformString(user, "group", "group_name", "user_group")
		info.UserInfo.Username = firstPlatformString(user, "username")
		info.UserInfo.DisplayName = firstPlatformString(user, "display_name")
		info.UserInfo.Email = firstPlatformString(user, "email")
	} else {
		return nil, fmt.Errorf("NewAPI 未返回用户信息")
	}
	for _, path := range []string{"/api/user/self/groups", "/api/user/groups"} {
		var groups map[string]interface{}
		err := fetchAccountJSON(&a.BaseAdapter, baseURL, accessToken, userID, http.MethodGet, path, nil, &groups, opt)
		if err == nil {
			if success, _ := groups["success"].(bool); success {
				info.Groups = parsePlatformGroups(groups)
				info.GroupsError = ""
				return info, nil
			}
			err = fmt.Errorf("%s", ExtractMessage(groups))
		}
		info.GroupsError = "读取可用分组失败: " + err.Error()
		if !managementEndpointMissing(err) {
			break
		}
	}
	return info, nil
}

func parsePlatformGroups(payload interface{}) []PlatformGroup {
	if envelope, ok := payload.(map[string]interface{}); ok {
		if data, exists := envelope["data"]; exists {
			payload = data
		}
	}
	if items := tokenItemsFromPayload(payload); len(items) > 0 {
		payload = items
	}
	groups := make([]PlatformGroup, 0)
	seen := map[string]bool{}
	add := func(id, name string) {
		id, name = strings.TrimSpace(id), strings.TrimSpace(name)
		if id == "" {
			id = name
		}
		if name == "" {
			name = id
		}
		if id != "" && !seen[id] {
			seen[id] = true
			groups = append(groups, PlatformGroup{ID: id, Name: name})
		}
	}
	switch value := payload.(type) {
	case []interface{}:
		for _, raw := range value {
			if item, ok := raw.(map[string]interface{}); ok {
				add(firstPlatformString(item, "id", "group_id", "groupId", "value", "code"), firstPlatformString(item, "name", "label", "group_name", "groupName", "display_name"))
			} else if text, ok := raw.(string); ok {
				add(text, text)
			}
		}
	case map[string]interface{}:
		for key, raw := range value {
			if item, ok := raw.(map[string]interface{}); ok {
				id := firstPlatformString(item, "id", "group_id", "groupId", "value")
				if id == "" {
					id = key
				}
				add(id, firstPlatformString(item, "name", "label", "group_name", "groupName", "display_name"))
			} else if name, ok := raw.(string); ok {
				add(key, name)
			}
		}
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].ID < groups[j].ID })
	return groups
}

func firstPlatformString(data map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if value := platformValueString(data[key]); value != "" {
			return value
		}
	}
	return ""
}

func (a *NewApiAdapter) GetManagedAccountApiTokens(baseURL, accessToken string, platformUserID int64, opt *RequestOption) ([]ApiTokenInfo, error) {
	userID := a.discoverUserId(baseURL, accessToken, platformUserID, opt)
	tokens, err := a.GetApiTokens(baseURL, accessToken, userID, opt)
	if err != nil {
		return nil, err
	}
	for i := range tokens {
		tokens[i].HasFullKey = tokens[i].Key != "" && !strings.ContainsAny(tokens[i].Key, "*•")
	}
	// Keep keys already supplied by the list for exact local reconciliation.
	// The details handler returns a separate response type without a key field.
	return tokens, nil
}

func (a *NewApiAdapter) RevealAccountApiToken(baseURL, accessToken string, platformUserID int64, tokenID string, opt *RequestOption) (string, error) {
	tokenID, err := validatePlatformTokenID(tokenID)
	if err != nil {
		return "", err
	}
	platformUserID = a.discoverUserId(baseURL, accessToken, platformUserID, opt)
	var response map[string]interface{}
	path := "/api/token/" + tokenID + "/key"
	if err := fetchAccountJSON(&a.BaseAdapter, baseURL, accessToken, platformUserID, http.MethodPost, path, nil, &response, opt); err != nil {
		if !managementEndpointMissing(err) {
			return "", err
		}
		// Older panels return full keys in the list and do not have /:id/key.
		// Only fall back for a missing route; preserve auth and rate-limit errors.
		tokens, listErr := a.GetApiTokens(baseURL, accessToken, platformUserID, opt)
		if listErr != nil {
			return "", listErr
		}
		for _, token := range tokens {
			if token.ID == tokenID && token.Key != "" {
				return token.Key, nil
			}
		}
		return "", fmt.Errorf("上游未返回该 API Key 的完整值")
	}
	if success, exists := response["success"].(bool); exists && !success {
		return "", fmt.Errorf("读取 API Key 失败: %s", ExtractMessage(response))
	}
	data, _ := response["data"].(map[string]interface{})
	key, _ := data["key"].(string)
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, "*•") {
		return "", fmt.Errorf("上游未返回完整密钥")
	}
	return key, nil
}

func (a *NewApiAdapter) CreateAccountApiToken(baseURL, accessToken string, platformUserID int64, input CreateApiTokenInput, opt *RequestOption) (*ApiTokenInfo, error) {
	userID := a.discoverUserId(baseURL, accessToken, platformUserID, opt)
	name := strings.TrimSpace(input.Name)
	if name == "" {
		return nil, fmt.Errorf("API Key 名称不能为空")
	}
	before, err := a.GetApiTokens(baseURL, accessToken, userID, opt)
	if err != nil {
		return nil, fmt.Errorf("读取已有 API Key 失败，未提交创建请求: %w", err)
	}
	beforeIDs := make(map[string]bool, len(before))
	for _, token := range before {
		beforeIDs[token.ID] = true
	}
	group := strings.TrimSpace(input.Group)
	if group == "" {
		if info, err := a.GetAccountPlatformInfo(baseURL, accessToken, userID, opt); err == nil {
			group = info.CurrentGroup
		}
	}
	request := map[string]interface{}{
		"name": name, "expired_time": -1, "remain_quota": 0,
		"unlimited_quota": true, "model_limits_enabled": false,
		"allow_ips": "", "group": group,
	}
	var created map[string]interface{}
	if err := fetchAccountJSON(&a.BaseAdapter, baseURL, accessToken, userID, http.MethodPost, "/api/token/", request, &created, opt); err != nil {
		return nil, fmt.Errorf("创建 NewAPI Key 失败: %w", err)
	}
	if success, _ := created["success"].(bool); !success {
		return nil, fmt.Errorf("创建 NewAPI Key 失败: %s", ExtractMessage(created))
	}
	after, err := a.GetApiTokens(baseURL, accessToken, userID, opt)
	if err != nil {
		return nil, fmt.Errorf("Key 已创建，但重新读取令牌失败: %w", err)
	}
	for i := range after {
		if after[i].Name != name || after[i].ID == "" || beforeIDs[after[i].ID] {
			continue
		}
		if after[i].Key != "" {
			after[i].HasFullKey = true
			return &after[i], nil
		}
		key, revealErr := a.RevealAccountApiToken(baseURL, accessToken, userID, after[i].ID, opt)
		if revealErr != nil {
			after[i].Key = ""
			after[i].HasFullKey = false
			after[i].Warning = "API Key 已创建，但完整密钥暂时读取失败，请稍后点击显示或复制"
			return &after[i], nil
		}
		after[i].Key = key
		after[i].HasFullKey = true
		return &after[i], nil
	}
	return nil, fmt.Errorf("NewAPI 已创建 Key，但未能定位新令牌；请刷新令牌列表")
}

func (a *NewApiAdapter) DeleteAccountApiToken(baseURL, accessToken string, platformUserID int64, tokenID string, opt *RequestOption) error {
	tokenID, err := validatePlatformTokenID(tokenID)
	if err != nil {
		return err
	}
	platformUserID = a.discoverUserId(baseURL, accessToken, platformUserID, opt)
	var response map[string]interface{}
	if err := fetchAccountJSON(&a.BaseAdapter, baseURL, accessToken, platformUserID, http.MethodDelete, "/api/token/"+tokenID, nil, &response, opt); err != nil {
		return err
	}
	if success, exists := response["success"].(bool); exists && !success {
		return fmt.Errorf("删除 NewAPI Key 失败: %s", ExtractMessage(response))
	}
	return nil
}
