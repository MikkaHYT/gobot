package jtc

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"gobot/internal/database"
	"gobot/internal/helpers"
	"gobot/internal/logger"

	"github.com/bwmarrin/discordgo"
)

const (
	// CounterPrefix is the visible prefix of the live member counter channel.
	CounterPrefix = "Members: "

	counterUpdateDebounce = 3 * time.Second
	counterRetryFallback  = 30 * time.Second
	counterMaxRetryDelay  = 15 * time.Minute
)

var (
	countsMu    sync.RWMutex
	humanCounts = make(map[string]int)

	scheduleMu    sync.Mutex
	scheduledJobs = make(map[string]*time.Timer)
)

// CounterChannelName renders the channel name for a human member count.
func CounterChannelName(humans int) string {
	return CounterPrefix + helpers.FormatNumber(humans)
}

// SetHumanCount stores the known human member count for a guild.
func SetHumanCount(guildID string, count int) {
	if guildID == "" {
		return
	}
	if count < 0 {
		count = 0
	}
	countsMu.Lock()
	humanCounts[guildID] = count
	countsMu.Unlock()
}

// CachedHumanCount returns the last known human member count for a guild.
func CachedHumanCount(guildID string) (int, bool) {
	countsMu.RLock()
	defer countsMu.RUnlock()
	count, ok := humanCounts[guildID]
	return count, ok
}

// AdjustHumanCount applies a delta to the cached count. It reports false when
// no baseline is known yet, in which case the next counter update recounts.
func AdjustHumanCount(guildID string, delta int) (int, bool) {
	if guildID == "" {
		return 0, false
	}
	countsMu.Lock()
	defer countsMu.Unlock()
	count, ok := humanCounts[guildID]
	if !ok {
		return 0, false
	}
	count += delta
	if count < 0 {
		count = 0
	}
	humanCounts[guildID] = count
	return count, true
}

// CountHumans counts non-bot members in a guild, fetching member pages when the
// local cache does not hold the full member list.
func CountHumans(s *discordgo.Session, guildID string) (int, error) {
	if s == nil || guildID == "" {
		return 0, errors.New("session and guildID are required")
	}

	guild, _ := helpers.GetGuild(s, guildID)
	if guild != nil && guild.MemberCount > 0 && len(guild.Members) >= guild.MemberCount {
		return countHumanMembers(guild.Members), nil
	}

	limit := 10000
	if guild != nil {
		if guild.MemberCount > 0 {
			limit = guild.MemberCount + 1
		} else if guild.ApproximateMemberCount > 0 {
			limit = guild.ApproximateMemberCount + 1
		}
	}

	members, err := helpers.FetchGuildMembers(s, guildID, limit)
	if err != nil {
		return 0, err
	}
	return countHumanMembers(members), nil
}

func countHumanMembers(members []*discordgo.Member) int {
	humans := 0
	for _, m := range members {
		if m == nil || m.User == nil || m.User.Bot {
			continue
		}
		humans++
	}
	return humans
}

// CurrentHumanCount returns the cached count, recounting from Discord if needed.
func CurrentHumanCount(s *discordgo.Session, guildID string) (int, error) {
	if count, ok := CachedHumanCount(guildID); ok {
		return count, nil
	}
	count, err := CountHumans(s, guildID)
	if err != nil {
		return 0, err
	}
	SetHumanCount(guildID, count)
	return count, nil
}

// EnsureCounterChannel creates the live member counter channel when it is
// missing, repositions it at the top of the channel list, and refreshes its
// name. The stored channel ID is returned.
func EnsureCounterChannel(s *discordgo.Session, db *database.DB, guildID string) (string, error) {
	if s == nil || db == nil || guildID == "" {
		return "", errors.New("session, database, and guildID are required")
	}

	cfg, err := db.GetGuildConfig(guildID)
	if err != nil {
		return "", err
	}
	if cfg != nil && cfg.JTCMemberCounterChannelID != "" {
		channelID := cfg.JTCMemberCounterChannelID
		existing, err := s.Channel(channelID)
		if err == nil && existing != nil && existing.Type == discordgo.ChannelTypeGuildVoice {
			if count, countErr := CurrentHumanCount(s, guildID); countErr == nil {
				_ = renameCounterChannel(s, channelID, CounterChannelName(count))
			}
			return channelID, nil
		}
		if err != nil && !helpers.IsDiscordNotFound(err) {
			return "", fmt.Errorf("failed to check member counter channel: %w", err)
		}
		_ = db.UpdateGuildSetting(guildID, database.SettingJTCMemberCounterChannelID, "")
	}

	count, countErr := CountHumans(s, guildID)
	if countErr != nil {
		logger.Debugf("[JTC] Failed to count human members for guild %s while creating the counter: %v", guildID, countErr)
		count = 0
	}
	SetHumanCount(guildID, count)

	channel, err := s.GuildChannelCreateComplex(guildID, discordgo.GuildChannelCreateData{
		Name:     CounterChannelName(count),
		Type:     discordgo.ChannelTypeGuildVoice,
		Position: 0,
	})
	if err != nil {
		return "", fmt.Errorf("failed to create member counter channel: %w", err)
	}

	// Position 0 is dropped by the create payload's omitempty, so pin the
	// channel to the top of the list explicitly.
	top := 0
	if _, err := s.ChannelEdit(channel.ID, &discordgo.ChannelEdit{Position: &top}); err != nil {
		logger.Warnf("[JTC] Failed to move member counter channel %s to the top in guild %s: %v", channel.ID, guildID, err)
	}
	// Keep the stats channel read-only; this needs Manage Roles, so it is
	// best-effort rather than blocking setup.
	if err := s.ChannelPermissionSet(channel.ID, guildID, discordgo.PermissionOverwriteTypeRole, 0, discordgo.PermissionVoiceConnect); err != nil {
		logger.Debugf("[JTC] Failed to lock member counter channel %s in guild %s: %v", channel.ID, guildID, err)
	}

	if err := db.UpdateGuildSetting(guildID, database.SettingJTCMemberCounterChannelID, channel.ID); err != nil {
		return channel.ID, fmt.Errorf("created member counter channel but failed to save it: %w", err)
	}
	logger.Infof("[JTC] Created member counter channel %s (%s) in guild %s", channel.Name, channel.ID, guildID)
	return channel.ID, nil
}

// ScheduleCounterUpdate coalesces counter refreshes and applies them shortly
// after the burst of member changes settles.
func ScheduleCounterUpdate(s *discordgo.Session, db *database.DB, guildID string) {
	scheduleCounterUpdate(s, db, guildID, counterUpdateDebounce)
}

func scheduleCounterUpdate(s *discordgo.Session, db *database.DB, guildID string, delay time.Duration) {
	if s == nil || db == nil || guildID == "" {
		return
	}
	cfg, err := db.GetGuildConfig(guildID)
	if err != nil || cfg == nil || cfg.JTCMemberCounterChannelID == "" {
		return
	}
	if delay <= 0 {
		delay = counterUpdateDebounce
	}

	scheduleMu.Lock()
	defer scheduleMu.Unlock()
	if timer, ok := scheduledJobs[guildID]; ok {
		timer.Reset(delay)
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		scheduleMu.Lock()
		if scheduledJobs[guildID] == timer {
			delete(scheduledJobs, guildID)
		}
		scheduleMu.Unlock()
		UpdateCounterChannel(s, db, guildID)
	})
	scheduledJobs[guildID] = timer
}

// UpdateCounterChannel renames the configured counter channel to the current
// human member count.
func UpdateCounterChannel(s *discordgo.Session, db *database.DB, guildID string) {
	if s == nil || db == nil || guildID == "" {
		return
	}
	channelID, err := db.GetGuildSettingString(guildID, database.SettingJTCMemberCounterChannelID)
	if err != nil || channelID == "" {
		return
	}

	count, err := CurrentHumanCount(s, guildID)
	if err != nil {
		logger.Warnf("[JTC] Failed to count human members for guild %s: %v", guildID, err)
		return
	}

	if err := renameCounterChannel(s, channelID, CounterChannelName(count)); err != nil {
		if retryAfter, limited := rateLimitRetryAfter(err); limited {
			if retryAfter <= 0 || retryAfter > counterMaxRetryDelay {
				retryAfter = counterMaxRetryDelay
			}
			logger.Debugf("[JTC] Member counter update in guild %s is rate limited; retrying in %s", guildID, retryAfter)
			scheduleCounterUpdate(s, db, guildID, retryAfter+time.Second)
			return
		}
		if helpers.IsDiscordNotFound(err) {
			logger.Debugf("[JTC] Member counter channel %s in guild %s no longer exists; clearing it", channelID, guildID)
			_ = db.UpdateGuildSetting(guildID, database.SettingJTCMemberCounterChannelID, "")
			return
		}
		logger.Warnf("[JTC] Failed to update member counter channel %s in guild %s: %v", channelID, guildID, err)
	}
}

func renameCounterChannel(s *discordgo.Session, channelID, name string) error {
	channel, err := s.Channel(channelID)
	if err != nil {
		return err
	}
	if channel == nil || channel.Name == name {
		return nil
	}
	_, err = s.ChannelEdit(channelID, &discordgo.ChannelEdit{Name: name})
	return err
}

func rateLimitRetryAfter(err error) (time.Duration, bool) {
	var rateLimitErr *discordgo.RateLimitError
	if errors.As(err, &rateLimitErr) && rateLimitErr != nil && rateLimitErr.RateLimit != nil {
		if rateLimitErr.RetryAfter > 0 {
			return rateLimitErr.RetryAfter, true
		}
		return counterRetryFallback, true
	}
	return 0, false
}
