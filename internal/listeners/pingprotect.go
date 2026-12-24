package listeners

import (
	"fmt"
	"sync"
	"time"

	"gobot/internal/database"
	"gobot/internal/helpers"
	"gobot/internal/logger"
	"gobot/internal/modlog"
	"gobot/internal/pingprotect"

	"github.com/bwmarrin/discordgo"
)

var (
	pingProtectMu         sync.Mutex
	pingProtectMentions   = make(map[string][]time.Time)
	pingProtectSuppressed = make(map[string]time.Time)
)

// recordPingProtectMention appends a mention timestamp for a rule key, drops
// entries older than the rule window, and returns how many mentions remain.
func recordPingProtectMention(key string, window time.Duration, now time.Time) int {
	pingProtectMu.Lock()
	defer pingProtectMu.Unlock()

	cutoff := now.Add(-window)
	existing := pingProtectMentions[key]
	kept := make([]time.Time, 0, len(existing)+1)
	for _, seen := range existing {
		if seen.After(cutoff) {
			kept = append(kept, seen)
		}
	}
	kept = append(kept, now)
	pingProtectMentions[key] = kept
	return len(kept)
}

func resetPingProtectMentions(key string) {
	pingProtectMu.Lock()
	delete(pingProtectMentions, key)
	pingProtectMu.Unlock()
}

// pingProtectIsSuppressed reports whether a rule already fired recently and
// should be ignored so a member without roles is not notified on every ping.
func pingProtectIsSuppressed(key string, now time.Time) bool {
	pingProtectMu.Lock()
	defer pingProtectMu.Unlock()

	until, ok := pingProtectSuppressed[key]
	if !ok {
		return false
	}
	if now.After(until) {
		delete(pingProtectSuppressed, key)
		return false
	}
	return true
}

func suppressPingProtect(key string, until time.Time) {
	pingProtectMu.Lock()
	pingProtectSuppressed[key] = until
	pingProtectMu.Unlock()
}

func resetPingProtectSuppression(key string) {
	pingProtectMu.Lock()
	delete(pingProtectSuppressed, key)
	pingProtectMu.Unlock()
}

// CleanupPingProtectTracker drops tracker entries with no recent activity so
// the in-memory map cannot grow without bound.
func CleanupPingProtectTracker(maxAge time.Duration) {
	pingProtectMu.Lock()
	defer pingProtectMu.Unlock()

	now := time.Now()
	cutoff := now.Add(-maxAge)
	for key, times := range pingProtectMentions {
		latest := time.Time{}
		for _, seen := range times {
			if seen.After(latest) {
				latest = seen
			}
		}
		if latest.Before(cutoff) {
			delete(pingProtectMentions, key)
		}
	}
	for key, until := range pingProtectSuppressed {
		if until.Before(now) {
			delete(pingProtectSuppressed, key)
		}
	}
}

// OnMessageCreateForPingProtect strips a member's roles when they exceed a
// guild's configured ping-protection threshold.
func OnMessageCreateForPingProtect(db *database.DB) func(s *discordgo.Session, m *discordgo.MessageCreate) {
	return func(s *discordgo.Session, m *discordgo.MessageCreate) {
		if m == nil || m.Author == nil || m.Author.Bot || m.GuildID == "" || db == nil {
			return
		}
		if !m.MentionEveryone && len(m.MentionRoles) == 0 {
			return
		}

		cfg, err := db.GetGuildConfig(m.GuildID)
		if err != nil || cfg == nil || len(cfg.PingProtectRules) == 0 {
			return
		}

		// Members holding an exempt role are never stripped by ping protection.
		if memberHasAnyConfiguredRole(s, m.GuildID, m.Author.ID, cfg.PingProtectExcludedRoles) {
			return
		}

		rules := pingprotect.ParseRules(cfg.PingProtectRules)
		if len(rules) == 0 {
			return
		}

		now := time.Now()
		for _, rule := range rules {
			if !rule.Mentioned(m) {
				continue
			}

			key := fmt.Sprintf("%s|%s|%s", m.GuildID, m.Author.ID, rule.Target())
			if pingProtectIsSuppressed(key, now) {
				continue
			}

			count := recordPingProtectMention(key, rule.Window, now)
			if count < rule.Threshold {
				continue
			}

			// Reset the counter and suppress this rule briefly so the member is
			// not stripped and notified again on every subsequent message.
			resetPingProtectMentions(key)
			suppressPingProtect(key, now.Add(suppressionWindow(rule.Window)))

			removed, errStrip := pingprotect.StripAllRoles(s, m.GuildID, m.Author.ID)
			if errStrip != nil {
				logger.Warnf("[PINGPROTECT] Failed to strip roles from %s in guild %s: %v", m.Author.ID, m.GuildID, errStrip)
			} else {
				logger.Infof("[PINGPROTECT] Stripped %d role(s) from %s (%s) in guild %s after %d mention(s) of %s",
					len(removed), m.Author.String(), m.Author.ID, m.GuildID, count, rule.Target())
			}

			reason := fmt.Sprintf("Pinged %s %d time(s) within %s", rule.Label(), count, rule.WindowDescription())
			modlog.Log(s, db, &modlog.MemberAuditEvent{
				GuildID: m.GuildID,
				Action:  "Roles Stripped (Ping Protection)",
				User:    m.Author,
				Reason:  reason,
			})

			sendPingProtectNotice(s, m, rule, count, len(removed))

			// Only one rule should fire per message.
			break
		}
	}
}

func suppressionWindow(window time.Duration) time.Duration {
	if window <= 0 {
		return pingprotect.DefaultWindow
	}
	return window
}

func sendPingProtectNotice(s *discordgo.Session, m *discordgo.MessageCreate, rule pingprotect.Rule, count, removed int) {
	if s == nil || m == nil {
		return
	}

	description := fmt.Sprintf("%s pinged %s **%d** time(s) within %s, so I removed their roles.",
		m.Author.Mention(), rule.Label(), count, rule.WindowDescription())
	if removed > 0 {
		description += fmt.Sprintf("\n> Removed **%d** role(s).", removed)
	} else {
		description += "\n> They had no roles I was able to remove."
	}

	_, err := s.ChannelMessageSendComplex(m.ChannelID, &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{{
			Title:       "Ping Protection Triggered",
			Description: description,
			Color:       helpers.ColorWarn,
		}},
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	})
	if err != nil {
		logger.Warnf("[PINGPROTECT] Failed to send notice in guild %s: %v", m.GuildID, err)
	}
}
