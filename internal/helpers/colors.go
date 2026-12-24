package helpers

import "github.com/bwmarrin/discordgo"

var ColorDefault = 0x2B2D31

const (
	ColorSuccess = 0x57F287
	ColorError   = 0xED4245
	ColorDarkRed = 0x56120B
	ColorWarn    = 0xFEE75C
	ColorPending = 0xFAA61A
	ColorInfo    = 0x3498DB
	ColorPurple  = 0x9B59B6
	ColorBlurple = 0x5865F2
	ColorStarboard = 0xFFAC33
)

const (
	EmojiSuccess = "✅"
	EmojiError   = "❌"
	EmojiWarning = "⚠️"
)

// ClearEmbedColor removes the colored side bar from an embed.
func ClearEmbedColor(embed *discordgo.MessageEmbed) {
	if embed != nil {
		embed.Color = 0
	}
}

// EmojiForColor picks the status emoji that matches an old embed color.
func EmojiForColor(color int) string {
	switch color {
	case ColorSuccess:
		return EmojiSuccess
	case ColorError, ColorDarkRed:
		return EmojiError
	case ColorWarn, ColorPending:
		return EmojiWarning
	default:
		return ""
	}
}
