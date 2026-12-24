package listeners

import (
	"fmt"

	"gobot/internal/database"
	"gobot/internal/helpers"
	"gobot/internal/logger"
	"gobot/internal/modlog"
	"gobot/internal/pingprotect"

	"github.com/bwmarrin/discordgo"
)

// isTrustedBotProtectUser reports whether a user ID is on the bot-protection
// trust list (`antinuke botprotect trust`).
func isTrustedBotProtectUser(trusted []string, userID string) bool {
	if userID == "" {
		return false
	}
	for _, id := range trusted {
		if id == userID {
			return true
		}
	}
	return false
}

// memberHasAnyConfiguredRole reports whether the member holds any of the given
// role IDs. It is used to honour antinuke role exemptions.
func memberHasAnyConfiguredRole(s *discordgo.Session, guildID, userID string, roleIDs []string) bool {
	if s == nil || guildID == "" || userID == "" || len(roleIDs) == 0 {
		return false
	}

	wanted := make(map[string]struct{}, len(roleIDs))
	for _, id := range roleIDs {
		if id != "" {
			wanted[id] = struct{}{}
		}
	}
	if len(wanted) == 0 {
		return false
	}

	member, err := helpers.GetGuildMember(s, guildID, userID)
	if err != nil || member == nil {
		return false
	}
	for _, roleID := range member.Roles {
		if _, ok := wanted[roleID]; ok {
			return true
		}
	}
	return false
}

// OnGuildMemberAddForBotProtect kicks any bot added to a guild and strips the
// roles of the member who added it, unless that member holds an exempt role.
func OnGuildMemberAddForBotProtect(db *database.DB) func(s *discordgo.Session, m *discordgo.GuildMemberAdd) {
	return func(s *discordgo.Session, m *discordgo.GuildMemberAdd) {
		if m == nil || m.Member == nil || m.User == nil || !m.User.Bot || m.GuildID == "" || db == nil {
			return
		}
		// Never act on ourselves (e.g. our own bot joining a guild).
		if s.State == nil || s.State.User == nil || m.User.ID == s.State.User.ID {
			return
		}

		cfg, err := db.GetGuildConfig(m.GuildID)
		if err != nil || cfg == nil {
			return
		}
		if database.NormalizeBotProtectMode(cfg.BotProtectMode) != database.BotProtectModeOn {
			return
		}

		// The adder is not part of the member-add payload, so resolve it from
		// the BOT_ADD audit log entry.
		executor, _ := fetchRecentAuditLog(s, m.GuildID, int(discordgo.AuditLogActionBotAdd), m.User.ID)

		// A member who was explicitly trusted with `antinuke botprotect trust`,
		// or who holds an exempt role, is fully trusted: the bot is left alone
		// and their roles are not touched.
		trusted := executor != nil && executor.ID != "" &&
			(isTrustedBotProtectUser(cfg.BotProtectTrustedUsers, executor.ID) ||
				memberHasAnyConfiguredRole(s, m.GuildID, executor.ID, cfg.BotProtectExcludedRoles))
		if trusted {
			logger.Infof("[ANTINUKE] Allowed bot %s in guild %s added by trusted member %s", m.User.ID, m.GuildID, executor.ID)
			modlog.Log(s, db, &modlog.MemberAuditEvent{
				GuildID: m.GuildID,
				Action:  "Bot Add Allowed (AntiNuke)",
				User:    executor,
				Reason:  fmt.Sprintf("Bot %s (`%s`) added by trusted member", m.User.String(), m.User.ID),
			})
			return
		}

		if kickErr := s.GuildMemberDeleteWithReason(m.GuildID, m.User.ID, "AntiNuke: unauthorized bot addition"); kickErr != nil {
			logger.Warnf("[ANTINUKE] Failed to kick bot %s in guild %s: %v", m.User.ID, m.GuildID, kickErr)
		}

		stripped := 0
		if executor != nil && executor.ID != "" {
			removed, errStrip := pingprotect.StripAllRoles(s, m.GuildID, executor.ID)
			if errStrip != nil {
				logger.Warnf("[ANTINUKE] Failed to strip roles from %s in guild %s: %v", executor.ID, m.GuildID, errStrip)
			} else {
				stripped = len(removed)
			}
		}

		adderName := "unknown member"
		modlogUser := m.User
		if executor != nil {
			adderName = executor.String()
			modlogUser = executor
		}

		reason := fmt.Sprintf("Added bot %s (`%s`)", m.User.String(), m.User.ID)
		switch {
		case stripped > 0:
			reason += fmt.Sprintf(" — stripped %d role(s) from %s", stripped, adderName)
		case executor == nil:
			reason += " — could not determine the adder"
		}

		logger.Infof("[ANTINUKE] Kicked bot %s in guild %s (adder: %s, roles stripped: %d)",
			m.User.ID, m.GuildID, adderName, stripped)

		modlog.Log(s, db, &modlog.MemberAuditEvent{
			GuildID: m.GuildID,
			Action:  "Unauthorized Bot Add (AntiNuke)",
			User:    modlogUser,
			Reason:  reason,
		})
	}
}
