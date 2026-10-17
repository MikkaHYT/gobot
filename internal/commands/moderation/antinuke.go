package moderation

import (
	"fmt"
	"strings"

	"gobot/internal/bot"
	"gobot/internal/commands"
	"gobot/internal/database"
	"gobot/internal/modlog"

	"github.com/bwmarrin/discordgo"
)

type AntinukeCmd struct{}

func (c *AntinukeCmd) Name() string        { return "antinuke" }
func (c *AntinukeCmd) Aliases() []string   { return []string{"antinukeconfig"} }
func (c *AntinukeCmd) Category() string    { return "Moderation" }
func (c *AntinukeCmd) Description() string { return "Configures the server anti-nuke protections." }
func (c *AntinukeCmd) Usage() string {
	return "pingprotect <...> | botprotect <...> | status"
}
func (c *AntinukeCmd) Example() string    { return "pingprotect 2 @snippets" }
func (c *AntinukeCmd) Permissions() int64 { return discordgo.PermissionManageRoles }

func (c *AntinukeCmd) Subcommands() []commands.Subcommand {
	return []commands.Subcommand{
		{Name: "pingprotect", Description: "Manage ping protection rules", Usage: "[count] <@role|@everyone> | exclude <@role> | ...", Example: "2 @snippets"},
		{Name: "botprotect", Description: "Manage bot-add protection", Usage: "<on|off|status> | trust/untrust <@user> | exclude <@role>", Example: "trust @Staff"},
		{Name: "status", Description: "Show the current anti-nuke configuration"},
	}
}

func (c *AntinukeCmd) Execute(ctx *bot.Context) error {
	if !ctx.RequireGuild() {
		return nil
	}
	if ctx.DB == nil {
		return fmt.Errorf("database connection unavailable")
	}

	if len(ctx.Args) == 0 {
		return antinukeStatus(ctx)
	}

	switch strings.ToLower(ctx.Args[0]) {
	case "pingprotect", "pingprotection", "pp":
		return executePingProtect(ctx, ctx.Args[1:])
	case "botprotect", "botprotection", "bp":
		return executeBotProtect(ctx, ctx.Args[1:])
	default:
		return antinukeStatus(ctx)
	}
}

func executeBotProtect(ctx *bot.Context, args []string) error {
	if !ctx.RequireGuild() {
		return nil
	}
	if ctx.DB == nil {
		return fmt.Errorf("database connection unavailable")
	}

	if len(args) == 0 {
		return botProtectStatus(ctx)
	}

	switch strings.ToLower(args[0]) {
	case "enable", "on", "true":
		return setBotProtectMode(ctx, true)
	case "disable", "off", "false":
		return setBotProtectMode(ctx, false)
	case "exclude", "exempt":
		return excludeRole(ctx, database.SettingBotProtectExcludedRoles, "antinuke botprotect exclude", "bot protection", args[1:])
	case "unexclude", "unexempt":
		return unexcludeRole(ctx, database.SettingBotProtectExcludedRoles, "antinuke botprotect unexclude", "bot protection", args[1:])
	case "excludes", "excluded", "exemptions":
		return listExcludedRoles(ctx, database.SettingBotProtectExcludedRoles, "Bot Protection Exemptions")
	case "trust":
		return trustUser(ctx, args[1:])
	case "untrust", "distrust":
		return untrustUser(ctx, args[1:])
	case "trusts", "trusted", "trustlist":
		return listTrustedUsers(ctx)
	default:
		return botProtectStatus(ctx)
	}
}

func setBotProtectMode(ctx *bot.Context, enabled bool) error {
	current, err := ctx.DB.GetGuildSettingString(ctx.Message.GuildID, database.SettingBotProtectMode)
	if err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to read bot protection status: %v", err))
	}
	current = database.NormalizeBotProtectMode(current)

	mode := database.BotProtectModeOff
	if enabled {
		mode = database.BotProtectModeOn
	}
	if current == mode {
		return ctx.SendSuccess("Bot protection is already **%s**.", botProtectStatusWord(enabled))
	}

	if err := ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, database.SettingBotProtectMode, mode); err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to update bot protection: %v", err))
	}

	modlog.Log(ctx.Session, ctx.DB, &modlog.ConfigChangeEvent{
		GuildID:   ctx.Message.GuildID,
		Setting:   "Bot Protection",
		OldValue:  current,
		NewValue:  mode,
		Moderator: ctx.Message.Author,
	})

	if enabled {
		return ctx.SendSuccess("Bot protection is now **enabled**. Bots added to this server will be kicked and the adder's roles stripped.")
	}
	return ctx.SendSuccess("Bot protection is now **disabled**.")
}

func botProtectStatus(ctx *bot.Context) error {
	cfg, err := ctx.DB.GetGuildConfig(ctx.Message.GuildID)
	if err != nil || cfg == nil {
		return ctx.SendError("Failed to read the server configuration.")
	}

	mode := database.NormalizeBotProtectMode(cfg.BotProtectMode)
	status := "disabled"
	if mode == database.BotProtectModeOn {
		status = "enabled"
	}

	description := fmt.Sprintf("Bot protection is **%s**.\nWhen enabled, any bot added to this server is kicked and the member who added it has all roles stripped.", status)
	description += renderTrustedList(cfg.BotProtectTrustedUsers)
	description += renderExemptionList(cfg.BotProtectExcludedRoles, "No roles are exempt from bot protection stripping.")

	_, err = ctx.ReplyEmbed(&discordgo.MessageEmbed{
		Title:       "Bot Protection",
		Description: description,
	})
	return err
}

func antinukeStatus(ctx *bot.Context) error {
	cfg, err := ctx.DB.GetGuildConfig(ctx.Message.GuildID)
	if err != nil || cfg == nil {
		return ctx.SendError("Failed to read the server configuration.")
	}

	rules := loadPingProtectRules(ctx)
	botStatus := "disabled"
	if database.NormalizeBotProtectMode(cfg.BotProtectMode) == database.BotProtectModeOn {
		botStatus = "enabled"
	}

	description := fmt.Sprintf("**Ping Protection** — %d rule(s) configured", len(rules))
	if len(rules) > 0 {
		for _, rule := range rules {
			description += fmt.Sprintf("\n> %s — strips all roles after **%d** ping(s) within %s", rule.Label(), rule.Threshold, rule.WindowDescription())
		}
	}
	description += renderExemptionList(cfg.PingProtectExcludedRoles, "Ping protection has no exempt roles.")
	description += fmt.Sprintf("\n\n**Bot Protection** — %s", botStatus)
	description += renderTrustedList(cfg.BotProtectTrustedUsers)
	description += renderExemptionList(cfg.BotProtectExcludedRoles, "Bot protection has no exempt roles.")
	description += fmt.Sprintf("\n\nUse `%santinuke pingprotect` or `%santinuke botprotect` to configure.", ctx.Prefix, ctx.Prefix)

	_, err = ctx.ReplyEmbed(&discordgo.MessageEmbed{
		Title:       "Anti-Nuke Configuration",
		Description: description,
	})
	return err
}

func botProtectStatusWord(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}

// trustUser adds a user to the bot-protection trust list, so bots they add are
// left alone.
func trustUser(ctx *bot.Context, args []string) error {
	if len(args) == 0 {
		return ctx.SendError(fmt.Sprintf("Usage: `%santinuke botprotect trust <@user>`", ctx.Prefix))
	}

	query := strings.Join(args, " ")
	target, _, err := ctx.ResolveUserAndMember(query)
	if err != nil || target == nil {
		return ctx.SendError(fmt.Sprintf("Member not found: `%s`", query))
	}

	existing, _ := ctx.DB.GetGuildSettingSlice(ctx.Message.GuildID, database.SettingBotProtectTrustedUsers)
	for _, id := range existing {
		if id == target.ID {
			return ctx.SendSuccess("**%s** is already trusted for bot protection.", target.String())
		}
	}

	updated := append(existing, target.ID)
	if err := ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, database.SettingBotProtectTrustedUsers, updated); err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to update trusted users: %v", err))
	}

	modlog.Log(ctx.Session, ctx.DB, &modlog.ConfigChangeEvent{
		GuildID:   ctx.Message.GuildID,
		Setting:   "Bot Protection Trust",
		Details:   fmt.Sprintf("Trusted %s (`%s`) for bot protection", target.String(), target.ID),
		Moderator: ctx.Message.Author,
	})

	return ctx.SendSuccess("Trusted **%s** for bot protection. Bots they add will not be kicked.", target.String())
}

// untrustUser removes a user from the bot-protection trust list.
func untrustUser(ctx *bot.Context, args []string) error {
	if len(args) == 0 {
		return ctx.SendError(fmt.Sprintf("Usage: `%santinuke botprotect untrust <@user>`", ctx.Prefix))
	}

	query := strings.Join(args, " ")
	target, _, err := ctx.ResolveUserAndMember(query)
	if err != nil || target == nil {
		return ctx.SendError(fmt.Sprintf("Member not found: `%s`", query))
	}

	existing, _ := ctx.DB.GetGuildSettingSlice(ctx.Message.GuildID, database.SettingBotProtectTrustedUsers)
	updated := make([]string, 0, len(existing))
	found := false
	for _, id := range existing {
		if id == target.ID {
			found = true
			continue
		}
		updated = append(updated, id)
	}
	if !found {
		return ctx.SendError(fmt.Sprintf("**%s** is not trusted for bot protection.", target.String()))
	}

	if err := ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, database.SettingBotProtectTrustedUsers, updated); err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to update trusted users: %v", err))
	}

	modlog.Log(ctx.Session, ctx.DB, &modlog.ConfigChangeEvent{
		GuildID:   ctx.Message.GuildID,
		Setting:   "Bot Protection Trust",
		Details:   fmt.Sprintf("Removed bot protection trust from %s (`%s`)", target.String(), target.ID),
		Moderator: ctx.Message.Author,
	})

	return ctx.SendSuccess("Removed bot protection trust from **%s**.", target.String())
}

func listTrustedUsers(ctx *bot.Context) error {
	ids, err := ctx.DB.GetGuildSettingSlice(ctx.Message.GuildID, database.SettingBotProtectTrustedUsers)
	if err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to read trusted users: %v", err))
	}

	description := "No users are currently trusted."
	if len(ids) > 0 {
		lines := make([]string, 0, len(ids))
		for _, id := range ids {
			lines = append(lines, fmt.Sprintf("• <@%s> (`%s`)", id, id))
		}
		description = strings.Join(lines, "\n")
	}

	_, err = ctx.ReplyEmbed(&discordgo.MessageEmbed{
		Title:       fmt.Sprintf("Bot Protection Trusted Users (%d)", len(ids)),
		Description: description,
	})
	return err
}

func renderTrustedList(userIDs []string) string {
	if len(userIDs) == 0 {
		return "\n> No users are trusted; use `antinuke botprotect trust @user` to add one."
	}
	mentions := make([]string, 0, len(userIDs))
	for _, id := range userIDs {
		mentions = append(mentions, fmt.Sprintf("<@%s>", id))
	}
	return "\n> Trusted users: " + strings.Join(mentions, ", ")
}

func renderExemptionList(roleIDs []string, emptyText string) string {
	if len(roleIDs) == 0 {
		return "\n> " + emptyText
	}
	mentions := make([]string, 0, len(roleIDs))
	for _, id := range roleIDs {
		mentions = append(mentions, fmt.Sprintf("<@&%s>", id))
	}
	return "\n> Exempt roles: " + strings.Join(mentions, ", ")
}

// excludeRole adds a role to a slice-valued exemption setting.
func excludeRole(ctx *bot.Context, setting database.GuildSetting, usage, label string, args []string) error {
	if len(args) == 0 {
		return ctx.SendError(fmt.Sprintf("Usage: `%s%s <@role>`", ctx.Prefix, usage))
	}

	role, err := ctx.ResolveRole(strings.Join(args, " "))
	if err != nil || role == nil {
		return ctx.SendError(fmt.Sprintf("Role not found: `%s`", strings.Join(args, " ")))
	}

	existing, _ := ctx.DB.GetGuildSettingSlice(ctx.Message.GuildID, setting)
	for _, id := range existing {
		if id == role.ID {
			return ctx.SendSuccess("<@&%s> is already exempt from %s.", role.ID, label)
		}
	}

	updated := append(existing, role.ID)
	if err := ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, setting, updated); err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to update %s exemptions: %v", label, err))
	}

	modlog.Log(ctx.Session, ctx.DB, &modlog.ConfigChangeEvent{
		GuildID:   ctx.Message.GuildID,
		Setting:   "Anti-Nuke Exemptions",
		Details:   fmt.Sprintf("Exempted <@&%s> (`%s`) from %s", role.ID, role.ID, label),
		Moderator: ctx.Message.Author,
	})

	return ctx.SendSuccess("Exempted <@&%s> (`%s`) from %s stripping.", role.ID, role.ID, label)
}

// unexcludeRole removes a role from a slice-valued exemption setting.
func unexcludeRole(ctx *bot.Context, setting database.GuildSetting, usage, label string, args []string) error {
	if len(args) == 0 {
		return ctx.SendError(fmt.Sprintf("Usage: `%s%s <@role>`", ctx.Prefix, usage))
	}

	role, err := ctx.ResolveRole(strings.Join(args, " "))
	if err != nil || role == nil {
		return ctx.SendError(fmt.Sprintf("Role not found: `%s`", strings.Join(args, " ")))
	}

	existing, _ := ctx.DB.GetGuildSettingSlice(ctx.Message.GuildID, setting)
	updated := make([]string, 0, len(existing))
	found := false
	for _, id := range existing {
		if id == role.ID {
			found = true
			continue
		}
		updated = append(updated, id)
	}
	if !found {
		return ctx.SendError(fmt.Sprintf("<@&%s> is not exempt from %s.", role.ID, label))
	}

	if err := ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, setting, updated); err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to update %s exemptions: %v", label, err))
	}

	modlog.Log(ctx.Session, ctx.DB, &modlog.ConfigChangeEvent{
		GuildID:   ctx.Message.GuildID,
		Setting:   "Anti-Nuke Exemptions",
		Details:   fmt.Sprintf("Removed <@&%s> (`%s`) exemption from %s", role.ID, role.ID, label),
		Moderator: ctx.Message.Author,
	})

	return ctx.SendSuccess("Removed the %s exemption for <@&%s>.", label, role.ID)
}

func listExcludedRoles(ctx *bot.Context, setting database.GuildSetting, title string) error {
	roleIDs, err := ctx.DB.GetGuildSettingSlice(ctx.Message.GuildID, setting)
	if err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to read exemptions: %v", err))
	}

	description := "No roles are currently exempt."
	if len(roleIDs) > 0 {
		mentions := make([]string, 0, len(roleIDs))
		for _, id := range roleIDs {
			mentions = append(mentions, fmt.Sprintf("• <@&%s> (`%s`)", id, id))
		}
		description = strings.Join(mentions, "\n")
	}

	_, err = ctx.ReplyEmbed(&discordgo.MessageEmbed{
		Title:       fmt.Sprintf("%s (%d)", title, len(roleIDs)),
		Description: description,
	})
	return err
}
