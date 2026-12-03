package helpers

// Shared embed palette. Command feedback uses these so every success, error and
// warning embed has the same side bar colour.
const (
	ColorSuccess = 0x0FF000 // approve green
	ColorError   = 0xFF0000 // deny red
	ColorWarn    = 0xFFF000 // warn yellow
	ColorPending = 0xFFF000 // warn yellow
	ColorDarkRed = 0xFF0000 // deny red
	ColorInfo    = 0xFFF000 // warn yellow

	// Decorative colours outside the status palette stay unset.
	ColorPurple    = 0
	ColorBlurple   = 0
	ColorStarboard = 0
)

var ColorDefault = 0
