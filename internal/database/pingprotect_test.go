package database

import (
	"path/filepath"
	"testing"
)

func TestPingProtectRulesSettingRoundTrip(t *testing.T) {
	db, err := InitDBWithOptions(filepath.Join(t.TempDir(), "fresh.db"), 1, 5000)
	if err != nil {
		t.Fatalf("failed to init database: %v", err)
	}
	defer db.Close()

	got, err := db.GetGuildSettingSlice("g1", SettingPingProtectRules)
	if err != nil {
		t.Fatalf("default read failed: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected no default rules, got %v", got)
	}

	rules := []string{"everyone:1:60", "123456789:2:60"}
	if err := db.UpdateGuildSetting("g1", SettingPingProtectRules, rules); err != nil {
		t.Fatalf("failed to store rules: %v", err)
	}

	got, err = db.GetGuildSettingSlice("g1", SettingPingProtectRules)
	if err != nil {
		t.Fatalf("read back failed: %v", err)
	}
	if len(got) != 2 || got[0] != rules[0] || got[1] != rules[1] {
		t.Fatalf("round trip mismatch: got %v want %v", got, rules)
	}

	cfg, err := db.GetGuildConfig("g1")
	if err != nil {
		t.Fatalf("failed to load guild config: %v", err)
	}
	if len(cfg.PingProtectRules) != 2 {
		t.Fatalf("expected rules on cached config, got %v", cfg.PingProtectRules)
	}
}

func TestPingProtectRulesMigrationFromV1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")

	db, err := InitDBWithOptions(path, 1, 5000)
	if err != nil {
		t.Fatalf("failed to init database: %v", err)
	}
	// Simulate a database created before ping protection existed.
	if _, err := db.conn.Exec("ALTER TABLE guild_configs DROP COLUMN ping_protect_rules"); err != nil {
		db.Close()
		t.Fatalf("failed to drop ping_protect_rules column: %v", err)
	}
	if _, err := db.conn.Exec("PRAGMA user_version = 1"); err != nil {
		db.Close()
		t.Fatalf("failed to reset schema version: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("failed to close database: %v", err)
	}

	upgraded, err := InitDBWithOptions(path, 1, 5000)
	if err != nil {
		t.Fatalf("failed to reopen and migrate database: %v", err)
	}
	defer upgraded.Close()

	if err := upgraded.UpdateGuildSetting("g1", SettingPingProtectRules, []string{"everyone:1:60"}); err != nil {
		t.Fatalf("column still missing after migration: %v", err)
	}

	got, err := upgraded.GetGuildSettingSlice("g1", SettingPingProtectRules)
	if err != nil {
		t.Fatalf("read back after migration failed: %v", err)
	}
	if len(got) != 1 || got[0] != "everyone:1:60" {
		t.Fatalf("unexpected value after migration: %v", got)
	}
}
