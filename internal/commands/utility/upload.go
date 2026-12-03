package utility

import (
	"fmt"
	"path/filepath"
	"strings"

	"gobot/internal/bot"
	"gobot/internal/helpers"

	"github.com/bwmarrin/discordgo"
)

type UploadCmd struct{}

func (c *UploadCmd) Name() string      { return "upload" }
func (c *UploadCmd) Aliases() []string { return nil }
func (c *UploadCmd) Category() string  { return "Media & Fun" }
func (c *UploadCmd) Description() string {
	return "Turns an attached MP3 into a download embed."
}
func (c *UploadCmd) Usage() string {
	return "<mp3 attachment>"
}
func (c *UploadCmd) Example() string {
	return "upload (with an MP3 file attached)"
}

func (c *UploadCmd) Execute(ctx *bot.Context) error {
	att := firstMP3Attachment(ctx.Message.Attachments)
	if att == nil {
		return ctx.SendError("Attach an MP3 file to the command, e.g. `,upload` with an MP3 attached.")
	}

	embed := &discordgo.MessageEmbed{
		Title: helpers.TruncateStringWithEllipsis(att.Filename, 256),
		Description: fmt.Sprintf("**File size:** `%s`\n\n-# This download link expires in 24 hours.",
			helpers.FormatBytes(uint64(att.Size))),
		Color: helpers.ColorDefault,
	}

	_, err := ctx.Session.ChannelMessageSendComplex(ctx.Message.ChannelID, &discordgo.MessageSend{
		Embeds: []*discordgo.MessageEmbed{embed},
		Components: []discordgo.MessageComponent{
			discordgo.ActionsRow{
				Components: []discordgo.MessageComponent{
					discordgo.Button{
						Label: "Download MP3",
						Style: discordgo.LinkButton,
						URL:   att.URL,
					},
				},
			},
		},
	})
	if err != nil {
		return ctx.SendError("Could not post the upload embed.")
	}

	// The invocation message is only removed once the embed is live, so a failed
	// post never loses the link. Missing Manage Messages permission is not fatal.
	_ = ctx.Session.ChannelMessageDelete(ctx.Message.ChannelID, ctx.Message.ID)
	return nil
}

// firstMP3Attachment picks the first MP3 in the message. Discord reports MP3s
// as audio/mpeg, but extension matching keeps files sent without a content type
// working too.
func firstMP3Attachment(attachments []*discordgo.MessageAttachment) *discordgo.MessageAttachment {
	for _, att := range attachments {
		if att == nil || att.URL == "" {
			continue
		}
		if strings.EqualFold(filepath.Ext(att.Filename), ".mp3") {
			return att
		}
		if strings.HasPrefix(strings.ToLower(att.ContentType), "audio/mpeg") {
			return att
		}
	}
	return nil
}
