package bot

import (
	"fmt"
	"strings"
	"sync"

	"gobot/internal/logger"

	"github.com/bwmarrin/discordgo"
)

// AppEmoji is an application emoji resolved from its name.
type AppEmoji struct {
	ID       string
	Name     string
	Animated bool
}

var appEmojiRegistry = struct {
	mu     sync.RWMutex
	byName map[string]AppEmoji
}{byName: make(map[string]AppEmoji)}

// SyncApplicationEmojis scans the application's emoji list and indexes every
// emoji by name, replacing the previous index.
func SyncApplicationEmojis(s *discordgo.Session, appID string) error {
	if s == nil || appID == "" {
		return fmt.Errorf("cannot scan application emojis: session or app ID is empty")
	}

	emojis, err := s.ApplicationEmojis(appID)
	if err != nil {
		return fmt.Errorf("failed to scan application emojis: %w", err)
	}

	byName := make(map[string]AppEmoji, len(emojis))
	for _, e := range emojis {
		if e == nil || e.ID == "" || e.Name == "" {
			continue
		}
		byName[strings.ToLower(e.Name)] = AppEmoji{ID: e.ID, Name: e.Name, Animated: e.Animated}
	}

	appEmojiRegistry.mu.Lock()
	appEmojiRegistry.byName = byName
	appEmojiRegistry.mu.Unlock()

	logger.Infof("[EMOJI] Scanned %d application emojis and indexed them by name.", len(byName))
	return nil
}

// ApplicationEmoji looks up an application emoji by name.
func ApplicationEmoji(name string) (AppEmoji, bool) {
	appEmojiRegistry.mu.RLock()
	emoji, ok := appEmojiRegistry.byName[strings.ToLower(strings.TrimSpace(name))]
	appEmojiRegistry.mu.RUnlock()
	return emoji, ok
}

// FormatApplicationEmoji renders an application emoji as Markdown, or returns
// the fallback when no emoji with that name has been scanned.
func FormatApplicationEmoji(name, fallback string) string {
	emoji, ok := ApplicationEmoji(name)
	if !ok {
		return fallback
	}
	if emoji.Animated {
		return fmt.Sprintf("<a:%s:%s>", emoji.Name, emoji.ID)
	}
	return fmt.Sprintf("<:%s:%s>", emoji.Name, emoji.ID)
}

// ApplicationEmojiComponent builds the component payload for an application
// emoji, falling back to a Unicode emoji when it has not been scanned.
func ApplicationEmojiComponent(name, fallback string) map[string]interface{} {
	emoji, ok := ApplicationEmoji(name)
	if !ok {
		return map[string]interface{}{"name": fallback}
	}
	component := map[string]interface{}{"id": emoji.ID, "name": emoji.Name}
	if emoji.Animated {
		component["animated"] = true
	}
	return component
}
