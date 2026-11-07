package jtc

import (
	"gobot/internal/database"
	"gobot/internal/logger"

	"github.com/bwmarrin/discordgo"
)

const counterSeedConcurrency = 4

var counterSeedSemaphore = make(chan struct{}, counterSeedConcurrency)

// OnMemberAddForCounter bumps the human member count and refreshes the counter
// channel when a real member joins.
func OnMemberAddForCounter(db *database.DB) func(s *discordgo.Session, m *discordgo.GuildMemberAdd) {
	return func(s *discordgo.Session, m *discordgo.GuildMemberAdd) {
		if s == nil || db == nil || m == nil || m.GuildID == "" || m.User == nil || m.User.Bot {
			return
		}
		AdjustHumanCount(m.GuildID, 1)
		ScheduleCounterUpdate(s, db, m.GuildID)
	}
}

// OnMemberRemoveForCounter lowers the human member count and refreshes the
// counter channel when a real member leaves.
func OnMemberRemoveForCounter(db *database.DB) func(s *discordgo.Session, m *discordgo.GuildMemberRemove) {
	return func(s *discordgo.Session, m *discordgo.GuildMemberRemove) {
		if s == nil || db == nil || m == nil || m.GuildID == "" || m.User == nil || m.User.Bot {
			return
		}
		AdjustHumanCount(m.GuildID, -1)
		ScheduleCounterUpdate(s, db, m.GuildID)
	}
}

// OnGuildCreateForCounter seeds the human count from Discord on startup (or on
// joining a new guild) so the counter is accurate before the first join.
func OnGuildCreateForCounter(db *database.DB) func(s *discordgo.Session, g *discordgo.GuildCreate) {
	return func(s *discordgo.Session, g *discordgo.GuildCreate) {
		if s == nil || db == nil || g == nil || g.Guild == nil || g.ID == "" || g.Unavailable {
			return
		}
		guildID := g.ID
		go func() {
			counterSeedSemaphore <- struct{}{}
			defer func() { <-counterSeedSemaphore }()
			seedCounter(s, db, guildID)
		}()
	}
}

func seedCounter(s *discordgo.Session, db *database.DB, guildID string) {
	cfg, err := db.GetGuildConfig(guildID)
	if err != nil || cfg == nil || cfg.JTCMemberCounterChannelID == "" {
		return
	}

	count, err := CountHumans(s, guildID)
	if err != nil {
		logger.Debugf("[JTC] Failed to seed member counter for guild %s: %v", guildID, err)
		return
	}
	SetHumanCount(guildID, count)
	UpdateCounterChannel(s, db, guildID)
}
