package platform

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

const accountTokenPageSize = 100

// Never return a partial list: callers use the result to remove stale local metadata.
func fetchAllAccountTokens(fetch func(page int) (interface{}, error), parse func(interface{}) []ApiTokenInfo) ([]ApiTokenInfo, error) {
	tokens := []ApiTokenInfo{}
	seen := map[string]bool{}
	expectedTotal := -1
	for page := 1; page <= 1000; page++ {
		payload, err := fetch(page)
		if err != nil {
			return nil, err
		}
		items := tokenItemsFromPayload(payload)
		metadata, hasMetadata := payload.(map[string]interface{})
		total, hasTotal, err := accountTokenPaginationCount(metadata, "total")
		if err != nil {
			return nil, err
		}
		if hasTotal {
			if expectedTotal >= 0 && total != expectedTotal {
				return nil, fmt.Errorf("上游 API Key 总数在分页期间发生变化，请重新刷新")
			}
			expectedTotal = total
		}
		pages, _, err := accountTokenPaginationCount(metadata, "pages")
		if err != nil {
			return nil, err
		}
		if items == nil {
			validEmpty := false
			if _, ok := payload.([]interface{}); ok {
				validEmpty = true
			}
			for _, field := range []string{"items", "data", "list"} {
				if value, exists := metadata[field]; exists && value == nil {
					validEmpty = true
				}
			}
			if !validEmpty {
				return nil, fmt.Errorf("上游 API Key 列表格式无效")
			}
		}
		pageTokens := parse(payload)
		if len(pageTokens) != len(items) {
			return nil, fmt.Errorf("上游 API Key 列表包含无法识别的记录")
		}
		newCount := 0
		for _, token := range pageTokens {
			identity := token.ID
			if identity == "" {
				identity = token.Name + "\x00" + token.Key
			}
			if !seen[identity] {
				seen[identity] = true
				tokens = append(tokens, token)
				newCount++
			}
		}
		if expectedTotal >= 0 {
			if len(tokens) > expectedTotal {
				return nil, fmt.Errorf("上游 API Key 分页数量与总数不一致")
			}
			if len(tokens) == expectedTotal {
				return tokens, nil
			}
		}
		if len(items) == 0 || newCount == 0 {
			if expectedTotal >= 0 && len(tokens) < expectedTotal || len(items) > 0 {
				return nil, fmt.Errorf("上游 API Key 分页未返回完整列表，请稍后刷新")
			}
			return tokens, nil
		}
		if pages > 0 && page >= pages {
			if expectedTotal >= 0 && len(tokens) < expectedTotal {
				return nil, fmt.Errorf("上游 API Key 分页数量与总数不一致")
			}
			return tokens, nil
		}
		if expectedTotal < 0 && (!hasMetadata || pages == 0) && len(items) < accountTokenPageSize {
			return tokens, nil
		}
	}
	return nil, fmt.Errorf("API Key 分页超过读取上限，请在上游减少令牌数量后重试")
}

func accountTokenPaginationCount(metadata map[string]interface{}, field string) (int, bool, error) {
	value, exists := metadata[field]
	if !exists {
		return 0, false, nil
	}
	count, err := strconv.Atoi(platformValueString(value))
	if err != nil || count < 0 {
		return 0, true, fmt.Errorf("上游 API Key 分页字段 %s 无效", field)
	}
	return count, true, nil
}

// platformValueString keeps numeric identifiers in decimal notation. JSON numbers
// decoded into interface{} are float64, whose default format may use exponents.
func platformValueString(value interface{}) string {
	switch value := value.(type) {
	case string:
		return strings.TrimSpace(value)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case json.Number:
		return value.String()
	case int64:
		return strconv.FormatInt(value, 10)
	case int:
		return strconv.Itoa(value)
	default:
		return ""
	}
}

func platformTokenID(value interface{}) string {
	id, err := validatePlatformTokenID(platformValueString(value))
	if err != nil {
		return ""
	}
	return id
}

func managementEndpointMissing(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "http 404") || strings.Contains(message, "http 405")
}

func validatePlatformTokenID(tokenID string) (string, error) {
	tokenID = strings.TrimSpace(tokenID)
	id, err := strconv.ParseInt(tokenID, 10, 64)
	if err != nil || id <= 0 {
		return "", fmt.Errorf("API Key ID 无效")
	}
	return strconv.FormatInt(id, 10), nil
}

// GetAPIKeyModels reads models using only the selected key, without a panel-session fallback.
func (b *BaseAdapter) GetAPIKeyModels(baseURL, apiKey string, _ int64, opt *RequestOption) ([]string, error) {
	var response map[string]interface{}
	if err := b.FetchJSON(strings.TrimRight(baseURL, "/")+"/v1/models", http.MethodGet, AuthHeaders(apiKey, 0), nil, &response, opt); err != nil {
		return nil, err
	}
	data, ok := response["data"].([]interface{})
	if !ok {
		return nil, fmt.Errorf("上游未返回有效的模型列表")
	}
	models := parseModelsArray(data)
	if models == nil {
		models = []string{}
	}
	return models, nil
}
