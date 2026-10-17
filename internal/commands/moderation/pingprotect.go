package moderation

import (
	"fmt"
	"strconv"
	"strings"

	"gobot/internal/bot"
	"gobot/internal/commands"
	"gobot/internal/database"
	"gobot/internal/modlog"
	"gobot/internal/pingprotect"

	"github.com/bwmarrin/discordgo"
)

// PingProtectCmd preserves the original `,pingprotect` entry point. The
// canonical form is `,antinuke pingprotect`.
type PingProtectCmd struct{}

func (c *PingProtectCmd) Name() string      { return "pingprotect" }
func (c *PingProtectCmd) Aliases() []string { return []string{"pingprotection", "mentionprotect"} }
func (c *PingProtectCmd) Category() string  { return "Moderation" }
func (c *PingProtectCmd) Description() string {
	return "Strips a member's roles when they ping protected roles."
}
func (c *PingProtectCmd) Usage() string {
	return "[count] <@role|@everyone> | remove <@role|@everyone> | list | clear"
}
func (c *PingProtectCmd) Example() string    { return "2 @snippets" }
func (c *PingProtectCmd) Permissions() int64 { return discordgo.PermissionManageRoles }

func (c *PingProtectCmd) Subcommands() []commands.Subcommand {
	return pingProtectSubcommands()
}

func (c *PingProtectCmd) Execute(ctx *bot.Context) error {
	return executePingProtect(ctx, ctx.Args)
}

func pingProtectSubcommands() []commands.Subcommand {
	return []commands.Subcommand{
		{Name: "list", Description: "List the configured ping protection rules"},
		{Name: "remove", Description: "Remove a ping protection rule", Usage: "<@role|@everyone>", Example: "@everyone"},
		{Name: "clear", Description: "Remove all ping protection rules"},
		{Name: "exclude", Description: "Exempt a role from ping protection stripping", Usage: "<@role>", Example: "@Staff"},
		{Name: "unexclude", Description: "Remove a ping protection exemption", Usage: "<@role>", Example: "@Staff"},
		{Name: "excludes", Description: "List roles exempt from ping protection"},
	}
}

func executePingProtect(ctx *bot.Context, args []string) error {
	if !ctx.RequireGuild() {
		return nil
	}
	if ctx.DB == nil {
		return fmt.Errorf("database connection unavailable")
	}

	if len(args) == 0 {
		return pingProtectList(ctx)
	}

	switch strings.ToLower(args[0]) {
	case "list", "show", "status", "view":
		return pingProtectList(ctx)
	case "clear", "reset", "disable", "off", "none":
		return pingProtectClear(ctx)
	case "remove", "rem", "delete", "del", "unprotect":
		return pingProtectRemove(ctx, args[1:])
	case "exclude", "exempt":
		return excludeRole(ctx, database.SettingPingProtectExcludedRoles, "antinuke pingprotect exclude", "ping protection", args[1:])
	case "unexclude", "unexempt":
		return unexcludeRole(ctx, database.SettingPingProtectExcludedRoles, "antinuke pingprotect unexclude", "ping protection", args[1:])
	case "excludes", "excluded", "exemptions":
		return listExcludedRoles(ctx, database.SettingPingProtectExcludedRoles, "Ping Protection Exemptions")
	}

	threshold := pingprotect.DefaultThreshold
	if parsed, err := strconv.Atoi(strings.TrimSpace(args[0])); err == nil {
		threshold = parsed
		args = args[1:]
	}
	if threshold < 1 || threshold > pingprotect.MaxThreshold {
		return ctx.SendError(fmt.Sprintf("Count must be between 1 and %d.", pingprotect.MaxThreshold))
	}
	if len(args) == 0 {
		return ctx.SendError(fmt.Sprintf("Usage: `%santinuke pingprotect [count] <@role|@everyone>`", ctx.Prefix))
	}

	roleID, label, err := resolvePingProtectTarget(ctx, strings.Join(args, " "))
	if err != nil {
		return ctx.SendError(err.Error())
	}

	rules := loadPingProtectRules(ctx)
	rule := pingprotect.Rule{RoleID: roleID, Threshold: threshold, Window: pingprotect.DefaultWindow}
	rules = upsertPingProtectRule(rules, rule)
	if err := savePingProtectRules(ctx, rules); err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to update ping protection: %v", err))
	}

	modlog.Log(ctx.Session, ctx.DB, &modlog.ConfigChangeEvent{
		GuildID:   ctx.Message.GuildID,
		Setting:   "Ping Protection",
		Details:   fmt.Sprintf("Set %s to strip roles after %d ping(s) within %s", label, threshold, rule.WindowDescription()),
		Moderator: ctx.Message.Author,
	})

	return ctx.SendSuccess("Ping protection enabled: pinging %s **%d** time(s) within %s will strip all roles.", label, threshold, rule.WindowDescription())
}

func pingProtectList(ctx *bot.Context) error {
	rules := loadPingProtectRules(ctx)
	if len(rules) == 0 {
		_, err := ctx.ReplyEmbed(&discordgo.MessageEmbed{
			Title:       "Ping Protection",
			Description: fmt.Sprintf("No ping protection rules are configured for this server.\nUse `%santinuke pingprotect [count] <@role|@everyone>` to add one.", ctx.Prefix),
		})
		return err
	}

	lines := make([]string, 0, len(rules))
	for _, rule := range rules {
		lines = append(lines, fmt.Sprintf("• %s — strips all roles after **%d** ping(s) within %s", rule.Label(), rule.Threshold, rule.WindowDescription()))
	}

	_, err := ctx.ReplyEmbed(&discordgo.MessageEmbed{
		Title:       fmt.Sprintf("Ping Protection (%d)", len(rules)),
		Description: strings.Join(lines, "\n"),
	})
	return err
}

func pingProtectRemove(ctx *bot.Context, args []string) error {
	if len(args) == 0 {
		return ctx.SendError(fmt.Sprintf("Usage: `%santinuke pingprotect remove <@role|@everyone>`", ctx.Prefix))
	}

	roleID, label, err := resolvePingProtectTarget(ctx, strings.Join(args, " "))
	if err != nil {
		return ctx.SendError(err.Error())
	}

	rules := loadPingProtectRules(ctx)
	filtered := make([]pingprotect.Rule, 0, len(rules))
	found := false
	for _, rule := range rules {
		if rule.RoleID == roleID {
			found = true
			continue
		}
		filtered = append(filtered, rule)
	}
	if !found {
		return ctx.SendError(fmt.Sprintf("No ping protection rule exists for %s.", label))
	}

	if err := savePingProtectRules(ctx, filtered); err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to update ping protection: %v", err))
	}

	modlog.Log(ctx.Session, ctx.DB, &modlog.ConfigChangeEvent{
		GuildID:   ctx.Message.GuildID,
		Setting:   "Ping Protection",
		Details:   fmt.Sprintf("Removed rule for %s", label),
		Moderator: ctx.Message.Author,
	})

	return ctx.SendSuccess("Removed ping protection for %s.", label)
}

func pingProtectClear(ctx *bot.Context) error {
	confirmed, err := ctx.PromptConfirmation("Are you sure you want to remove all ping protection rules for this server?")
	if err != nil || !confirmed {
		return err
	}

	if err := savePingProtectRules(ctx, nil); err != nil {
		return ctx.SendError(fmt.Sprintf("Failed to clear ping protection: %v", err))
	}

	modlog.Log(ctx.Session, ctx.DB, &modlog.ConfigChangeEvent{
		GuildID:   ctx.Message.GuildID,
		Setting:   "Ping Protection",
		Details:   "Cleared all ping protection rules",
		Moderator: ctx.Message.Author,
	})

	return ctx.SendSuccess("Cleared all ping protection rules for this server.")
}

func loadPingProtectRules(ctx *bot.Context) []pingprotect.Rule {
	encoded, err := ctx.DB.GetGuildSettingSlice(ctx.Message.GuildID, database.SettingPingProtectRules)
	if err != nil {
		return nil
	}
	return pingprotect.ParseRules(encoded)
}

func savePingProtectRules(ctx *bot.Context, rules []pingprotect.Rule) error {
	return ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, database.SettingPingProtectRules, pingprotect.EncodeRules(rules))
}

func resolvePingProtectTarget(ctx *bot.Context, raw string) (roleID, label string, err error) {
	cleaned := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
	if cleaned == "" {
		return "", "", fmt.Errorf("Specify a role to protect, e.g. `%santinuke pingprotect @everyone`.", ctx.Prefix)
	}

	switch strings.ToLower(cleaned) {
	case "everyone", "here", "all":
		return "", "`@everyone`", nil
	}

	role, resolveErr := ctx.ResolveRole(cleaned)
	if resolveErr != nil || role == nil {
		return "", "", fmt.Errorf("Role not found: `%s`", strings.TrimSpace(raw))
	}
	return role.ID, fmt.Sprintf("<@&%s>", role.ID), nil
}

func upsertPingProtectRule(rules []pingprotect.Rule, rule pingprotect.Rule) []pingprotect.Rule {
	out := make([]pingprotect.Rule, 0, len(rules)+1)
	replaced := false
	for _, existing := range rules {
		if existing.Target() == rule.Target() {
			out = append(out, rule)
			replaced = true
			continue
		}
		out = append(out, existing)
	}
	if !replaced {
		out = append(out, rule)
	}
	return out
}
