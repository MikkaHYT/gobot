package listeners

import (
	"fmt"
	"gobot/internal/database"
	"gobot/internal/helpers"
	"gobot/internal/modlog"
	"strings"

	"github.com/bwmarrin/discordgo"
)

func isAudioAttachment(att *discordgo.MessageAttachment, strict bool) bool {
	if att == nil {
		return false
	}

	// Discord voice messages are audio attachments carrying waveform data. They
	// are normal chat messages, not shared music files, so they stay allowed.
	if att.Waveform != "" {
		return false
	}

	if att.ContentType != "" && strings.HasPrefix(strings.ToLower(att.ContentType), "audio/") {
		return true
	}

	cleanName := strings.ToLower(strings.TrimSpace(att.Filename))
	if helpers.IsAudioExtension(cleanName) {
		return true
	}

	if strict {
		parts := strings.Split(cleanName, ".")
		if len(parts) > 2 {
			for _, part := range parts[1:] {
				if helpers.SupportedAudioExtensions["."+part] {
					return true
				}
			}
		}
	}
	return false
}

func firstAudioAttachment(attachments []*discordgo.MessageAttachment, strict bool) (string, bool) {
	for _, att := range attachments {
		if isAudioAttachment(att, strict) {
			return att.Filename, true
		}
	}
	return "", false
}

// findAudioAttachment checks the message's own attachments and the snapshots of
// forwarded messages, which carry their files outside the top-level attachments.
func findAudioAttachment(m *discordgo.Message, strict bool) (filename string, forwarded bool, found bool) {
	if m == nil {
		return "", false, false
	}
	if name, ok := firstAudioAttachment(m.Attachments, strict); ok {
		return name, false, true
	}
	for _, snapshot := range m.MessageSnapshots {
		if snapshot.Message == nil {
			continue
		}
		if name, ok := firstAudioAttachment(snapshot.Message.Attachments, strict); ok {
			return name, true, true
		}
	}
	return "", false, false
}

func isRadioPlayCommand(content, serverPrefix string) bool {
	clean := strings.TrimSpace(strings.ToLower(content))
	if clean == "" {
		return false
	}

	if serverPrefix != "" {
		lowerPrefix := strings.ToLower(serverPrefix)
		if strings.HasPrefix(clean, lowerPrefix) {
			withoutPrefix := strings.TrimSpace(clean[len(lowerPrefix):])
			fields := strings.Fields(withoutPrefix)
			if len(fields) > 0 {
				switch fields[0] {
				case "play", "p", "playfile", "pf", "playlist", "pl", "playnext", "pn", "radio", "r":
					return true
				}
			}
		}
	}

	clean = strings.TrimLeft(clean, "?,!.;$/-~+ ")

	fields := strings.Fields(clean)
	if len(fields) == 0 {
		return false
	}

	cmd := fields[0]

	switch cmd {
	case "play", "p", "playfile", "pf", "playlist", "pl", "playnext", "pn", "radio", "r":
		return true
	}

	return false
}

func OnMessageCreateForAntiMP3(db *database.DB) func(s *discordgo.Session, m *discordgo.MessageCreate) {
	return func(s *discordgo.Session, m *discordgo.MessageCreate) {
		if m == nil || m.Author == nil || m.Author.Bot || m.GuildID == "" || db == nil {
			return
		}

		if m.Flags&discordgo.MessageFlagsIsVoiceMessage != 0 {
			return
		}

		mode, err := db.GetGuildSettingString(m.GuildID, database.SettingAntiMP3Mode)
		if err != nil || mode == "" || mode == "disable" {
			return
		}

		serverPrefix, _ := db.GetGuildSettingString(m.GuildID, database.SettingPrefix)
		if serverPrefix == "" {
			serverPrefix = ","
		}

		if isRadioPlayCommand(m.Content, serverPrefix) {
			return
		}

		if mode == "normal" {
			perms, errP := s.UserChannelPermissions(m.Author.ID, m.ChannelID)
			if errP == nil {
				if perms&discordgo.PermissionAdministrator != 0 || perms&discordgo.PermissionManageMessages != 0 || perms&discordgo.PermissionManageGuild != 0 {
					return
				}
			}
			if s.State != nil {
				guild, errG := s.State.Guild(m.GuildID)
				isOwner := errG == nil && guild != nil && guild.OwnerID == m.Author.ID
				if isOwner {
					return
				}
			}
		}

		strict := mode == "strict"
		matchedFilename, forwarded, hasAudio := findAudioAttachment(m.Message, strict)
		if !hasAudio {
			return
		}

		_ = s.ChannelMessageDelete(m.ChannelID, m.ID)

		reason := fmt.Sprintf("Deleted attachment: %s", matchedFilename)
		if forwarded {
			reason = fmt.Sprintf("Deleted forwarded attachment: %s", matchedFilename)
		}

		modlog.Log(s, db, &modlog.MemberAuditEvent{
			GuildID:   m.GuildID,
			Action:    "Audio Upload Deleted (Anti-MP3)",
			User:      m.Author,
			Moderator: nil,
			Reason:    reason,
		})
	}
}
