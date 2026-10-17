// Package pingprotect implements the configurable "ping protection" rules that
// strip every manageable role from a member who repeatedly pings a configured
// role (or @everyone) inside a rolling time window.
package pingprotect

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gobot/internal/helpers"

	"github.com/bwmarrin/discordgo"
)

const (
	// EveryoneTarget is the encoded target used for @everyone / @here rules.
	EveryoneTarget = "everyone"
	// DefaultThreshold is how many pings trigger a strip when none is given.
	DefaultThreshold = 1
	// DefaultWindow is the rolling window a rule counts pings within.
	DefaultWindow = time.Minute
	// MaxThreshold caps how many pings a rule may require.
	MaxThreshold = 100
)

// Rule is a single ping-protection configuration entry.
type Rule struct {
	// RoleID is the role whose mention is protected. An empty RoleID means
	// @everyone / @here.
	RoleID string
	// Threshold is how many mentions within Window trigger the strip.
	Threshold int
	// Window is the rolling lookback used to count mentions.
	Window time.Duration
}

// Target returns the stable identifier used to key rule state.
func (r Rule) Target() string {
	if r.RoleID == "" {
		return EveryoneTarget
	}
	return r.RoleID
}

// Label returns a human readable, mention-safe description of the target.
func (r Rule) Label() string {
	if r.RoleID == "" {
		return "`@everyone`"
	}
	return fmt.Sprintf("<@&%s>", r.RoleID)
}

// WindowDescription renders the rolling window in human readable form.
func (r Rule) WindowDescription() string {
	window := r.Window
	if window <= 0 {
		window = DefaultWindow
	}
	if window%time.Minute == 0 {
		minutes := int(window / time.Minute)
		if minutes == 1 {
			return "one minute"
		}
		return fmt.Sprintf("%d minutes", minutes)
	}
	return window.String()
}

// Encode serialises a rule for storage as a single guild setting entry.
func (r Rule) Encode() string {
	windowSec := int(r.Window / time.Second)
	if windowSec <= 0 {
		windowSec = int(DefaultWindow / time.Second)
	}
	threshold := r.Threshold
	if threshold <= 0 {
		threshold = DefaultThreshold
	}
	return fmt.Sprintf("%s:%d:%d", r.Target(), threshold, windowSec)
}

// Decode parses an encoded rule, reporting false when it is malformed.
func Decode(encoded string) (Rule, bool) {
	parts := strings.Split(strings.TrimSpace(encoded), ":")
	if len(parts) != 3 {
		return Rule{}, false
	}

	target := strings.TrimSpace(parts[0])
	if target == "" {
		return Rule{}, false
	}

	threshold, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || threshold < 1 || threshold > MaxThreshold {
		return Rule{}, false
	}

	windowSec, err := strconv.Atoi(strings.TrimSpace(parts[2]))
	if err != nil || windowSec < 1 {
		return Rule{}, false
	}

	roleID := target
	if strings.EqualFold(target, EveryoneTarget) {
		roleID = ""
	}

	return Rule{
		RoleID:    roleID,
		Threshold: threshold,
		Window:    time.Duration(windowSec) * time.Second,
	}, true
}

// ParseRules decodes every valid entry and skips malformed ones.
func ParseRules(encoded []string) []Rule {
	rules := make([]Rule, 0, len(encoded))
	for _, entry := range encoded {
		rule, ok := Decode(entry)
		if !ok {
			continue
		}
		rules = append(rules, rule)
	}
	return rules
}

// EncodeRules serialises a set of rules for storage.
func EncodeRules(rules []Rule) []string {
	encoded := make([]string, 0, len(rules))
	seen := make(map[string]bool, len(rules))
	for _, rule := range rules {
		key := rule.Target()
		if seen[key] {
			continue
		}
		seen[key] = true
		encoded = append(encoded, rule.Encode())
	}
	return encoded
}

// Mentioned reports whether the message pings this rule's target.
func (r Rule) Mentioned(m *discordgo.MessageCreate) bool {
	if m == nil {
		return false
	}
	if r.RoleID == "" {
		return m.MentionEveryone
	}
	for _, roleID := range m.MentionRoles {
		if roleID == r.RoleID {
			return true
		}
	}
	return false
}

// StripAllRoles removes every role the bot is allowed to manage from a member
// and returns the role IDs that were removed.
func StripAllRoles(s *discordgo.Session, guildID, userID string) ([]string, error) {
	if s == nil || guildID == "" || userID == "" {
		return nil, fmt.Errorf("session, guild, and user are required to strip roles")
	}

	member, err := helpers.GetGuildMember(s, guildID, userID)
	if err != nil || member == nil {
		return nil, fmt.Errorf("failed to fetch member %s: %w", userID, err)
	}

	rolesMap := make(map[string]*discordgo.Role)
	if s.State != nil {
		if guild, errG := s.State.Guild(guildID); errG == nil && guild != nil {
			for _, role := range guild.Roles {
				rolesMap[role.ID] = role
			}
		}
	}
	if len(rolesMap) == 0 {
		roles, errRoles := s.GuildRoles(guildID)
		if errRoles != nil {
			return nil, fmt.Errorf("failed to fetch guild roles: %w", errRoles)
		}
		for _, role := range roles {
			rolesMap[role.ID] = role
		}
	}

	var removed []string
	for _, roleID := range member.Roles {
		if roleID == "" || roleID == guildID {
			continue
		}
		role, ok := rolesMap[roleID]
		if !ok || role.Managed {
			continue
		}
		if canManage, errAuth := helpers.CanBotManageRole(s, guildID, role); errAuth != nil || !canManage {
			continue
		}
		if errRemove := s.GuildMemberRoleRemove(guildID, userID, roleID); errRemove != nil {
			continue
		}
		removed = append(removed, roleID)
	}

	return removed, nil
}
