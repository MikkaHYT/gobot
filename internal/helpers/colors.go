package helpers

// Embed colours are disabled across the bot: every embed is sent with no colour
// at all. Discord omits the side bar when the colour is 0, so all of these
// constants resolve to 0 and call sites keep compiling unchanged.
var ColorDefault = 0

const (
	ColorSuccess   = 0
	ColorError     = 0
	ColorDarkRed   = 0
	ColorWarn      = 0
	ColorPending   = 0
	ColorInfo      = 0
	ColorPurple    = 0
	ColorBlurple   = 0
	ColorStarboard = 0
)
