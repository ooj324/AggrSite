package db

import (
	"database/sql"
	"encoding/json"
	"testing"
)

func TestAccountPlatformTokenMetadataPreservesRevealedKey(t *testing.T) {
	siteID := setupArchiveTestDB(t)
	accountID := mustCreateAccount(t, siteID, "managed", "active")
	id, err := UpsertAccountPlatformToken(accountID, "42", "initial", "", "default", true)
	if err != nil {
		t.Fatal(err)
	}
	unread, err := GetAccountPlatformToken(accountID, "42")
	if err != nil || unread.ValueStatus != "unread" || unread.Token != "" {
		t.Fatalf("unread token = %+v, err = %v", unread, err)
	}
	for _, input := range []struct{ name, key string }{{"initial", "sk-revealed"}, {"renamed", ""}} {
		updatedID, err := UpsertAccountPlatformToken(accountID, "42", input.name, input.key, "vip", true)
		if err != nil || updatedID != id {
			t.Fatalf("upsert ID = %d, want %d, err = %v", updatedID, id, err)
		}
	}
	tokens, err := ListAccountTokens(accountID)
	if err != nil || len(tokens) != 1 {
		t.Fatalf("tokens = %+v, err = %v", tokens, err)
	}
	got := tokens[0]
	if got.Token != "sk-revealed" || got.Name != "renamed" || got.ValueStatus != "ready" || got.TokenGroup == nil || *got.TokenGroup != "vip" {
		t.Fatalf("metadata refresh lost key or metadata: %+v", got)
	}
	account, err := GetAccount(accountID)
	if err != nil || account.ApiToken == nil || *account.ApiToken != "sk-revealed" {
		t.Fatalf("account = %+v, err = %v", account, err)
	}
}

func TestAccountPlatformTokenDoesNotSelectDisabledKeys(t *testing.T) {
	siteID := setupArchiveTestDB(t)
	accountID := mustCreateAccount(t, siteID, "disabled-keys", "active")
	if _, err := UpsertAccountPlatformToken(accountID, "1", "disabled", "sk-disabled", "", false); err != nil {
		t.Fatal(err)
	}
	account, err := GetAccount(accountID)
	if err != nil {
		t.Fatal(err)
	}
	if account.ApiToken != nil && *account.ApiToken != "" {
		t.Fatalf("disabled key selected as account API token: %q", *account.ApiToken)
	}
	for _, token := range []struct{ id, key string }{{"2", "sk-current"}, {"3", "sk-fallback"}} {
		if _, err := UpsertAccountPlatformToken(accountID, token.id, token.id, token.key, "", true); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := UpsertAccountPlatformToken(accountID, "2", "now-disabled", "", "", false); err != nil {
		t.Fatal(err)
	}
	account, err = GetAccount(accountID)
	if err != nil || account.ApiToken == nil || *account.ApiToken != "sk-fallback" {
		t.Fatalf("disabled current key was not replaced: account = %+v, err = %v", account, err)
	}
	disabled, err := GetAccountPlatformToken(accountID, "2")
	if err != nil || disabled.IsDefault == nil || *disabled.IsDefault {
		t.Fatalf("disabled token retained default flag: %+v, err = %v", disabled, err)
	}
}

func TestAccountPlatformTokenRevealMergesExistingManualCopy(t *testing.T) {
	siteID := setupArchiveTestDB(t)
	accountID := mustCreateAccount(t, siteID, "imported-key", "active")
	if _, err := CreateAccountToken(accountID, "imported", "sk-imported"); err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertAccountPlatformToken(accountID, "21", "daily", "", "vip", true); err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertAccountPlatformToken(accountID, "21", "daily", "sk-imported", "vip", true); err != nil {
		t.Fatal(err)
	}
	tokens, err := ListAccountTokens(accountID)
	if err != nil || len(tokens) != 1 || tokens[0].UpstreamID == nil || *tokens[0].UpstreamID != "21" || tokens[0].IsDefault == nil || !*tokens[0].IsDefault {
		t.Fatalf("revealing duplicated a previously imported key: %+v, err = %v", tokens, err)
	}
	if err := DeleteAccountPlatformToken(accountID, "21"); err != nil {
		t.Fatal(err)
	}
	account, err := GetAccount(accountID)
	if err != nil || account.ApiToken != nil && *account.ApiToken != "" {
		t.Fatalf("deleted key retained as a duplicate credential: account = %+v, err = %v", account, err)
	}
}

func TestDeleteAccountPlatformTokenSwitchesDefault(t *testing.T) {
	siteID := setupArchiveTestDB(t)
	accountID := mustCreateAccount(t, siteID, "delete-default", "active")
	for _, token := range []struct {
		id, key string
		enabled bool
	}{{"1", "sk-current", true}, {"2", "sk-disabled", false}, {"3", "sk-fallback", true}} {
		if _, err := UpsertAccountPlatformToken(accountID, token.id, token.id, token.key, "", token.enabled); err != nil {
			t.Fatal(err)
		}
	}
	if err := DeleteAccountPlatformToken(accountID, "1"); err != nil {
		t.Fatal(err)
	}
	account, err := GetAccount(accountID)
	if err != nil || account.ApiToken == nil || *account.ApiToken != "sk-fallback" {
		t.Fatalf("default replacement = %+v, err = %v", account, err)
	}
	if _, err := GetAccountPlatformToken(accountID, "1"); err != sql.ErrNoRows {
		t.Fatalf("deleted token lookup error = %v", err)
	}
	if err := DeleteAccountPlatformToken(accountID, "3"); err != nil {
		t.Fatal(err)
	}
	account, err = GetAccount(accountID)
	if err != nil || account.ApiToken != nil && *account.ApiToken != "" {
		t.Fatalf("account without usable keys = %+v, err = %v", account, err)
	}
}

func TestDeleteAccountPlatformTokensExceptPreservesOtherSourcesAndAccounts(t *testing.T) {
	siteID := setupArchiveTestDB(t)
	accountID := mustCreateAccount(t, siteID, "sync-target", "active")
	otherID := mustCreateAccount(t, siteID, "other-account", "active")
	if _, err := CreateAccountToken(accountID, "manual", "sk-manual"); err != nil {
		t.Fatal(err)
	}
	for _, input := range []struct {
		accountID int64
		id        string
	}{{accountID, "1"}, {accountID, "2"}, {otherID, "2"}} {
		if _, err := UpsertAccountPlatformToken(input.accountID, input.id, "managed", "", "", true); err != nil {
			t.Fatal(err)
		}
	}
	if err := DeleteAccountPlatformTokensExcept(accountID, map[string]bool{"1": true}); err != nil {
		t.Fatal(err)
	}
	tokens, err := ListAccountTokens(accountID)
	if err != nil || len(tokens) != 2 {
		t.Fatalf("remaining tokens = %+v, err = %v", tokens, err)
	}
	if _, err := GetAccountPlatformToken(otherID, "2"); err != nil {
		t.Fatalf("another account's token was removed: %v", err)
	}
	if err := DeleteAccountPlatformTokensExcept(accountID, map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	tokens, err = ListAccountTokens(accountID)
	if err != nil || len(tokens) != 1 || tokens[0].Token != "sk-manual" {
		t.Fatalf("empty upstream list removed a manual key: %+v, err = %v", tokens, err)
	}
}

func TestMergeAccountExtraConfigPreservesCredentialsAndRejectsInvalidJSON(t *testing.T) {
	siteID := setupArchiveTestDB(t)
	accountID := mustCreateAccount(t, siteID, "config", "active")
	original := `{"sub2apiAuth":{"refreshToken":"latest-refresh"},"managedAuth":{"tokenExpiresAt":1700000000000},"proxyUrl":"http://proxy.invalid"}`
	if err := UpdateAccount(accountID, map[string]interface{}{"extra_config": original}); err != nil {
		t.Fatal(err)
	}
	if err := MergeAccountExtraConfig(accountID, map[string]interface{}{"platformManagementModels": []string{"gpt-4o"}}); err != nil {
		t.Fatal(err)
	}
	account, err := GetAccount(accountID)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal([]byte(*account.ExtraConfig), &cfg); err != nil {
		t.Fatal(err)
	}
	auth, _ := cfg["sub2apiAuth"].(map[string]interface{})
	if auth["refreshToken"] != "latest-refresh" || cfg["proxyUrl"] != "http://proxy.invalid" || cfg["managedAuth"] == nil || cfg["platformManagementModels"] == nil {
		t.Fatalf("merged config lost data: %#v", cfg)
	}
	if err := UpdateAccount(accountID, map[string]interface{}{"extra_config": "invalid-json"}); err != nil {
		t.Fatal(err)
	}
	if err := MergeAccountExtraConfig(accountID, map[string]interface{}{"platformManagementModels": []string{"other"}}); err == nil {
		t.Fatal("invalid existing config must not be overwritten")
	}
	account, err = GetAccount(accountID)
	if err != nil || account.ExtraConfig == nil || *account.ExtraConfig != "invalid-json" {
		t.Fatalf("invalid config was changed: %+v, err = %v", account, err)
	}
}

func TestEnsureAccountTokensTableMigratesExistingKeys(t *testing.T) {
	siteID := setupArchiveTestDB(t)
	accountID := mustCreateAccount(t, siteID, "migration", "active")
	if _, err := Exec(`DROP TABLE account_tokens`); err != nil {
		t.Fatal(err)
	}
	if _, err := Exec(`CREATE TABLE account_tokens (id INTEGER PRIMARY KEY, account_id INTEGER NOT NULL, name TEXT NOT NULL, token TEXT NOT NULL, token_group TEXT, value_status TEXT, source TEXT, enabled INTEGER, is_default INTEGER, created_at TEXT, updated_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := Exec(`INSERT INTO account_tokens (id, account_id, name, token, value_status, enabled, is_default) VALUES (1, ?, 'existing', 'sk-existing', 'ready', 1, 1)`, accountID); err != nil {
		t.Fatal(err)
	}
	EnsureAccountTokensTable()
	EnsureAccountTokensTable()
	tokens, err := ListAccountTokens(accountID)
	if err != nil || len(tokens) != 1 || tokens[0].Token != "sk-existing" || tokens[0].UpstreamID != nil {
		t.Fatalf("migration lost existing key: %+v, err = %v", tokens, err)
	}
	if _, err := UpsertAccountPlatformToken(accountID, "42", "managed", "", "", true); err != nil {
		t.Fatalf("migrated table cannot store upstream ID: %v", err)
	}
}
