package radio

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gobot/internal/helpers"
	jw "gobot/internal/juicewrld"
	coordinator "gobot/internal/radio"

	"github.com/bwmarrin/discordgo"
)

const (
	timedLyricWindow    = 9
	timedLyricsInterval = 2 * time.Second
	timedLyricsMaxLife  = 14 * time.Minute
)

// FetchTimedTrackLyrics returns synced lyrics for the playing track. Callers
// should fall back to the plain lyric sheet when it fails.
func FetchTimedTrackLyrics(ctx context.Context, current *coordinator.Track) (*jw.TimedLyrics, error) {
	if current == nil {
		return nil, fmt.Errorf("no track currently playing")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	fetchCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	return jw.FetchTimedLyrics(fetchCtx, current.Title)
}

// BuildTimedLyricsCV2Card renders the synced lyrics card with a progress bar
// and the current line highlighted.
func BuildTimedLyricsCV2Card(lyrics *jw.TimedLyrics, elapsed time.Duration) []map[string]interface{} {
	if lyrics == nil || len(lyrics.Lines) == 0 {
		return []map[string]interface{}{helpers.TextDisplay("No lyrics available.")}
	}

	total := lyrics.Duration
	if total <= 0 {
		total = lyrics.Lines[len(lyrics.Lines)-1].Time + 10*time.Second
	}
	if elapsed < 0 {
		elapsed = 0
	}
	if total > 0 && elapsed > total {
		elapsed = total
	}

	currentLine := 0
	for i, line := range lyrics.Lines {
		if line.Time <= elapsed {
			currentLine = i
			continue
		}
		break
	}

	start := currentLine - timedLyricWindow/2
	if start < 0 {
		start = 0
	}
	end := start + timedLyricWindow
	if end > len(lyrics.Lines) {
		end = len(lyrics.Lines)
		start = end - timedLyricWindow
		if start < 0 {
			start = 0
		}
	}

	var lines strings.Builder
	for i := start; i < end; i++ {
		text := strings.TrimSpace(lyrics.Lines[i].Text)
		if text == "" {
			continue
		}
		if i == currentLine {
			lines.WriteString("**" + text + "**\n")
		} else {
			lines.WriteString(text + "\n")
		}
	}

	title := strings.TrimSpace(lyrics.Title)
	if title == "" {
		title = "Lyrics"
	}

	content := fmt.Sprintf(
		"### %s\n`%s` %s `%s`\n\n%s",
		title,
		timedClock(elapsed),
		timedProgressBar(elapsed, total),
		timedClock(total),
		strings.TrimRight(lines.String(), "\n"),
	)

	return []map[string]interface{}{helpers.TextDisplay(content)}
}

// RunTimedLyricsUpdater keeps an ephemeral lyrics message in sync with playback
// until the track ends, changes, or the interaction token expires.
func RunTimedLyricsUpdater(m *coordinator.Module, s *discordgo.Session, i *discordgo.InteractionCreate, trackTitle string, lyrics *jw.TimedLyrics) {
	if m == nil || s == nil || i == nil {
		return
	}
	update := func(card []map[string]interface{}) error {
		raw := helpers.RawComponent{
			"type":       helpers.ComponentTypeContainer,
			"components": card,
		}
		_, err := s.InteractionResponseEdit(i.Interaction, &discordgo.WebhookEdit{
			Components: &[]discordgo.MessageComponent{raw},
		})
		return err
	}
	runTimedLyricsLoop(m, i.GuildID, trackTitle, lyrics, update)
}

// RunTimedLyricsMessageUpdater does the same for a normal message sent by the
// lyrics command.
func RunTimedLyricsMessageUpdater(m *coordinator.Module, s *discordgo.Session, guildID, channelID, messageID, trackTitle string, lyrics *jw.TimedLyrics) {
	if m == nil || s == nil || guildID == "" || channelID == "" || messageID == "" {
		return
	}
	update := func(card []map[string]interface{}) error {
		return helpers.PatchCV2Message(s, channelID, messageID, card, nil)
	}
	runTimedLyricsLoop(m, guildID, trackTitle, lyrics, update)
}

func runTimedLyricsLoop(m *coordinator.Module, guildID, trackTitle string, lyrics *jw.TimedLyrics, update func([]map[string]interface{}) error) {
	if m == nil || update == nil {
		return
	}

	ticker := time.NewTicker(timedLyricsInterval)
	defer ticker.Stop()
	deadline := time.Now().Add(timedLyricsMaxLife)

	for {
		select {
		case <-m.LifecycleContext().Done():
			return
		case <-ticker.C:
		}
		if time.Now().After(deadline) {
			return
		}

		snap, ok := m.Snapshot(guildID)
		if !ok || snap.Current == nil || !strings.EqualFold(strings.TrimSpace(snap.Current.Title), strings.TrimSpace(trackTitle)) {
			return
		}

		elapsed := time.Duration(getSnapshotElapsed(snap) * float64(time.Second))
		if err := update(BuildTimedLyricsCV2Card(lyrics, elapsed)); err != nil {
			return
		}

		trackEnd := lyrics.Duration
		if trackEnd <= 0 {
			trackEnd = time.Duration(snap.Current.Duration) * time.Second
		}
		if trackEnd > 0 && elapsed >= trackEnd {
			return
		}
	}
}

func timedClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	seconds := int(d.Seconds())
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}

func timedProgressBar(elapsed, total time.Duration) string {
	const width = 14
	position := 0
	if total > 0 {
		position = int(float64(elapsed) / float64(total) * float64(width))
	}
	if position < 0 {
		position = 0
	}
	if position > width {
		position = width
	}
	return strings.Repeat("─", position) + "●" + strings.Repeat("─", width-position)
}
