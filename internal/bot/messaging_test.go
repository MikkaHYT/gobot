package bot

import (
	"testing"

	"gobot/internal/helpers"

	"github.com/bwmarrin/discordgo"
)

func TestPrepareEmbedStripsColor(t *testing.T) {
	ctx := &Context{}

	embed := ctx.prepareEmbed(&discordgo.MessageEmbed{Color: 0xED4245})
	if embed.Color != 0 {
		t.Fatalf("prepareEmbed kept colour %#x, want 0", embed.Color)
	}
}

func TestColorConstantsAreDisabled(t *testing.T) {
	colors := map[string]int{
		"ColorDefault":   helpers.ColorDefault,
		"ColorSuccess":   helpers.ColorSuccess,
		"ColorError":     helpers.ColorError,
		"ColorDarkRed":   helpers.ColorDarkRed,
		"ColorWarn":      helpers.ColorWarn,
		"ColorPending":   helpers.ColorPending,
		"ColorInfo":      helpers.ColorInfo,
		"ColorPurple":    helpers.ColorPurple,
		"ColorBlurple":   helpers.ColorBlurple,
		"ColorStarboard": helpers.ColorStarboard,
	}
	for name, value := range colors {
		if value != 0 {
			t.Errorf("%s = %#x, want 0 (no colour)", name, value)
		}
	}
}
