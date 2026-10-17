package database

import (
	"path/filepath"
	"testing"
)

func TestAntinukeSettingsRoundTrip(t *testing.T) {
	db, err := InitDBWithOptions(filepath.Join(t.TempDir(), "fresh.db"), 1, 5000)
	if err != nil {
		t.Fatalf("failed to init database: %v", err)
	}
	defer db.Close()

	// Bot protection defaults to enabled.
	mode, err := db.GetGuildSettingString("g1", SettingBotProtectMode)
	if err != nil {
		t.Fatalf("default bot protect mode read failed: %v", err)
	}
	if NormalizeBotProtectMode(mode) != BotProtectModeOn {
		t.Fatalf("default bot protect mode = %q, want on", mode)
	}

	if err := db.UpdateGuildSetting("g1", SettingBotProtectMode, "off"); err != nil {
		t.Fatalf("failed to disable bot protect: %v", err)
	}
	mode, _ = db.GetGuildSettingString("g1", SettingBotProtectMode)
	if NormalizeBotProtectMode(mode) != BotProtectModeOff {
		t.Fatalf("bot protect mode = %q, want off", mode)
	}

	pingExclude := []string{"111", "222"}
	botExclude := []string{"333"}
	if err := db.UpdateGuildSettings("g1", map[GuildSetting]any{
		SettingPingProtectExcludedRoles: pingExclude,
		SettingBotProtectExcludedRoles:  botExclude,
	}); err != nil {
		t.Fatalf("failed to store exemptions: %v", err)
	}

	cfg, err := db.GetGuildConfig("g1")
	if err != nil {
		t.Fatalf("failed to load guild config: %v", err)
	}
	if len(cfg.PingProtectExcludedRoles) != 2 || cfg.PingProtectExcludedRoles[0] != "111" {
		t.Fatalf("unexpected ping exemptions: %v", cfg.PingProtectExcludedRoles)
	}
	if len(cfg.BotProtectExcludedRoles) != 1 || cfg.BotProtectExcludedRoles[0] != "333" {
		t.Fatalf("unexpected bot exemptions: %v", cfg.BotProtectExcludedRoles)
	}
	if NormalizeBotProtectMode(cfg.BotProtectMode) != BotProtectModeOff {
		t.Fatalf("cached config bot protect mode = %q, want off", cfg.BotProtectMode)
	}
}

func TestBotProtectTrustedUsersRoundTrip(t *testing.T) {
	db, err := InitDBWithOptions(filepath.Join(t.TempDir(), "trusted.db"), 1, 5000)
	if err != nil {
		t.Fatalf("failed to init database: %v", err)
	}
	defer db.Close()

	trusted := []string{"111", "222"}
	if err := db.UpdateGuildSetting("g1", SettingBotProtectTrustedUsers, trusted); err != nil {
		t.Fatalf("failed to store trusted users: %v", err)
	}

	cfg, err := db.GetGuildConfig("g1")
	if err != nil {
		t.Fatalf("failed to load guild config: %v", err)
	}
	if len(cfg.BotProtectTrustedUsers) != 2 || cfg.BotProtectTrustedUsers[0] != "111" {
		t.Fatalf("unexpected trusted users in config: %v", cfg.BotProtectTrustedUsers)
	}

	got, err := db.GetGuildSettingSlice("g1", SettingBotProtectTrustedUsers)
	if err != nil {
		t.Fatalf("failed to read trusted users: %v", err)
	}
	if len(got) != 2 || got[1] != "222" {
		t.Fatalf("unexpected trusted users: %v", got)
	}
}

func TestAntinukeSettingsMigrationFromV2(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")

	db, err := InitDBWithOptions(path, 1, 5000)
	if err != nil {
		t.Fatalf("failed to init database: %v", err)
	}
	for _, column := range []string{"ping_protect_excluded_roles", "bot_protect_excluded_roles", "bot_protect_mode"} {
		if _, err := db.conn.Exec("ALTER TABLE guild_configs DROP COLUMN " + column); err != nil {
			db.Close()
			t.Fatalf("failed to drop %s column: %v", column, err)
		}
	}
	if _, err := db.conn.Exec("PRAGMA user_version = 2"); err != nil {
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

	if err := upgraded.UpdateGuildSetting("g1", SettingPingProtectExcludedRoles, []string{"42"}); err != nil {
		t.Fatalf("columns still missing after migration: %v", err)
	}
	if err := upgraded.UpdateGuildSetting("g1", SettingBotProtectTrustedUsers, []string{"43"}); err != nil {
		t.Fatalf("trusted users column missing after migration: %v", err)
	}
	mode, err := upgraded.GetGuildSettingString("g1", SettingBotProtectMode)
	if err != nil {
		t.Fatalf("bot protect mode read failed after migration: %v", err)
	}
	if NormalizeBotProtectMode(mode) != BotProtectModeOn {
		t.Fatalf("migrated default mode = %q, want on", mode)
	}
}
