package db

import (
	"fmt"
	"testing"
)

func TestAccountPlatformRefreshMergesManualCopiesUsingCachedKey(t *testing.T) {
	siteID := setupArchiveTestDB(t)
	accountID := mustCreateAccount(t, siteID, "cached-key", "active")
	if _, err := UpsertAccountPlatformToken(accountID, "21", "daily", "sk-cached", "", true); err != nil {
		t.Fatal(err)
	}
	// Simulate an old import writing the same key without its upstream ID.
	if _, err := Exec(`INSERT INTO account_tokens (account_id, name, token, source, enabled, is_default) VALUES (?, 'historical', 'sk-cached', 'manual', ?, ?)`, accountID, boolDBValue(true), boolDBValue(true)); err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertAccountPlatformToken(accountID, "21", "now-disabled", "", "", false); err != nil {
		t.Fatal(err)
	}
	tokens, err := ListAccountTokens(accountID)
	if err != nil || len(tokens) != 1 || tokens[0].Token != "sk-cached" || tokens[0].Enabled == nil || *tokens[0].Enabled {
		t.Fatalf("cached-key refresh did not merge/disable copies: %+v, err = %v", tokens, err)
	}
	account, err := GetAccount(accountID)
	if err != nil || account.ApiToken != nil && *account.ApiToken != "" {
		t.Fatalf("disabled duplicate remained the default: account = %+v, err = %v", account, err)
	}
}

func TestAccountPlatformFirstSyncClearsDisabledDefaultWithoutTokenRow(t *testing.T) {
	siteID := setupArchiveTestDB(t)
	accountID := mustCreateAccount(t, siteID, "backup-import", "active")
	if err := UpdateAccount(accountID, map[string]interface{}{"api_token": "sk-disabled"}); err != nil {
		t.Fatal(err)
	}
	if _, err := UpsertAccountPlatformToken(accountID, "21", "disabled", "sk-disabled", "", false); err != nil {
		t.Fatal(err)
	}
	account, err := GetAccount(accountID)
	if err != nil || account.ApiToken != nil && *account.ApiToken != "" {
		t.Fatalf("disabled credential from imported account remained active: account = %+v, err = %v", account, err)
	}
}

func TestAccountPlatformRotatedKeyReplacesOnlyItsOwnDefault(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("disabled=%t", disabled), func(t *testing.T) {
			siteID := setupArchiveTestDB(t)
			accountID := mustCreateAccount(t, siteID, "rotated-key", "active")
			if _, err := UpsertAccountPlatformToken(accountID, "21", "daily", "sk-before", "", true); err != nil {
				t.Fatal(err)
			}
			if _, err := UpsertAccountPlatformToken(accountID, "21", "daily", "sk-after", "", !disabled); err != nil {
				t.Fatal(err)
			}
			want := "sk-after"
			if disabled {
				want = ""
			}
			account, err := GetAccount(accountID)
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if account.ApiToken != nil {
				got = *account.ApiToken
			}
			if got != want {
				t.Fatalf("default = %q, want %q", got, want)
			}
			if err := UpdateAccount(accountID, map[string]interface{}{"api_token": "sk-unrelated"}); err != nil {
				t.Fatal(err)
			}
			if _, err := UpsertAccountPlatformToken(accountID, "21", "daily", "sk-next", "", true); err != nil {
				t.Fatal(err)
			}
			account, err = GetAccount(accountID)
			if err != nil || account.ApiToken == nil || *account.ApiToken != "sk-unrelated" {
				t.Fatalf("rotation replaced an unrelated default: account = %+v, err = %v", account, err)
			}
		})
	}
}
