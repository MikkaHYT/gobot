package bot

import (
	"testing"

	"gobot/internal/helpers"

	"github.com/bwmarrin/discordgo"
)

func TestPrepareEmbedKeepsColor(t *testing.T) {
	ctx := &Context{}

	embed := ctx.prepareEmbed(&discordgo.MessageEmbed{Color: helpers.ColorError})
	if embed.Color != helpers.ColorError {
		t.Fatalf("prepareEmbed changed colour to %#x, want %#x", embed.Color, helpers.ColorError)
	}
}

func TestStatusColorPalette(t *testing.T) {
	colors := map[string]struct{ got, want int }{
		"ColorError":   {helpers.ColorError, 0xFF0000},
		"ColorSuccess": {helpers.ColorSuccess, 0x0FF000},
		"ColorWarn":    {helpers.ColorWarn, 0xFFF000},
		"ColorPending": {helpers.ColorPending, 0xFFF000},
	}
	for name, c := range colors {
		if c.got != c.want {
			t.Errorf("%s = %#x, want %#x", name, c.got, c.want)
		}
	}
}

func TestWarningClassification(t *testing.T) {
	warnings := []string{
		"You do not have permission to execute this command.",
		"Usage: `,leak <song_name>`",
		"Please wait **5.0 seconds** before using this command again.",
	}
	for _, message := range warnings {
		if !isWarningMessage(message) {
			t.Errorf("isWarningMessage(%q) = false, want true", message)
		}
	}

	failures := []string{
		"No results found matching `blah blah blah`.",
		"I do not have permission to manage this role.",
	}
	for _, message := range failures {
		if isWarningMessage(message) {
			t.Errorf("isWarningMessage(%q) = true, want false", message)
		}
	}
}

func TestWithStatusEmoji(t *testing.T) {
	if got := withStatusEmoji(EmojiError(), "boom"); got != EmojiError()+" boom" {
		t.Errorf("withStatusEmoji added prefix = %q", got)
	}
	if got := withStatusEmoji(EmojiError(), EmojiError()+" boom"); got != EmojiError()+" boom" {
		t.Errorf("withStatusEmoji duplicated prefix = %q", got)
	}
}
