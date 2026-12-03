package jtc

import (
	"fmt"
	"strings"

	"gobot/internal/bot"
	"gobot/internal/commands"
	"gobot/internal/commands/voice"
	"gobot/internal/database"
	"gobot/internal/helpers"
	counter "gobot/internal/jtc"

	"github.com/bwmarrin/discordgo"
)

const joinToCreateChannelName = "Join to Create"

var Commands = []commands.Command{
	&JTCCmd{},
	&JTCInterfaceCmd{},
}

type JTCCmd struct{}

func (c *JTCCmd) Name() string { return "jtc" }
func (c *JTCCmd) Aliases() []string {
	return []string{"jointocreate"}
}
func (c *JTCCmd) Category() string { return "Voice & VC" }
func (c *JTCCmd) Description() string {
	return "Set up a Join to Create voice channel with a live human member counter."
}
func (c *JTCCmd) Usage() string   { return "[channel ID]" }
func (c *JTCCmd) Example() string { return "123455939388" }

func (c *JTCCmd) Permissions() int64 { return discordgo.PermissionManageChannels }

func (c *JTCCmd) Execute(ctx *bot.Context) error {
	if !ctx.RequireGuild() {
		return nil
	}

	if len(ctx.Args) > 0 && strings.TrimSpace(ctx.Args[0]) != "" {
		return c.configureExisting(ctx, ctx.Args[0])
	}
	return c.createNew(ctx)
}

func (c *JTCCmd) configureExisting(ctx *bot.Context, query string) error {
	channel, err := ctx.ResolveChannel(query)
	if err != nil {
		return fmt.Errorf("could not find that channel: %w", err)
	}
	if channel.Type != discordgo.ChannelTypeGuildVoice && channel.Type != discordgo.ChannelTypeGuildStageVoice {
		return fmt.Errorf("please provide a voice channel ID or mention")
	}

	if err := ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, database.SettingVoiceMasterTriggerChannelID, channel.ID); err != nil {
		return fmt.Errorf("failed to save the Join to Create channel: %w", err)
	}

	counterID, counterErr := counter.EnsureCounterChannel(ctx.Session, ctx.DB, ctx.Message.GuildID)
	if counterErr != nil {
		bot.Warnf("[JTC] Failed to set up the member counter in guild %s: %v", ctx.Message.GuildID, counterErr)
	}

	return c.sendConfiguredEmbed(ctx, channel.ID, counterID, counterErr)
}

func (c *JTCCmd) createNew(ctx *bot.Context) error {
	prompt := "Set up Join to Create for this server?\n\n" +
		"A **Join to Create** voice channel will be created (or the existing one reused), " +
		"and a live **Members** counter channel will be added at the top of the channel list.\n\n" +
		"The counter only tracks human members, not bots."

	confirmed, err := ctx.PromptConfirmation(prompt)
	if err != nil {
		return err
	}
	if !confirmed {
		return ctx.SendSuccess("Join to Create setup cancelled.")
	}

	triggerID, err := c.ensureTriggerChannel(ctx)
	if err != nil {
		return err
	}
	if err := ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, database.SettingVoiceMasterTriggerChannelID, triggerID); err != nil {
		return fmt.Errorf("failed to save the Join to Create channel: %w", err)
	}

	counterID, counterErr := counter.EnsureCounterChannel(ctx.Session, ctx.DB, ctx.Message.GuildID)
	if counterErr != nil {
		bot.Warnf("[JTC] Failed to set up the member counter in guild %s: %v", ctx.Message.GuildID, counterErr)
	}

	return c.sendConfiguredEmbed(ctx, triggerID, counterID, counterErr)
}

func (c *JTCCmd) ensureTriggerChannel(ctx *bot.Context) (string, error) {
	guildID := ctx.Message.GuildID

	// Reuse the configured trigger, or an existing channel with the default
	// name, so repeated setup does not create duplicates.
	if triggerID, err := ctx.DB.GetGuildSettingString(guildID, database.SettingVoiceMasterTriggerChannelID); err == nil && triggerID != "" {
		if existing, err := ctx.Session.Channel(triggerID); err == nil && existing != nil && existing.Type == discordgo.ChannelTypeGuildVoice {
			return existing.ID, nil
		}
	}

	channels, err := ctx.Session.GuildChannels(guildID)
	if err == nil {
		for _, channel := range channels {
			if channel.Type == discordgo.ChannelTypeGuildVoice && strings.EqualFold(channel.Name, joinToCreateChannelName) {
				return channel.ID, nil
			}
		}
	}

	parentID, _ := ctx.DB.GetGuildSettingString(guildID, database.SettingVoiceMasterCategoryID)
	channel, err := ctx.Session.GuildChannelCreateComplex(guildID, discordgo.GuildChannelCreateData{
		Name:     joinToCreateChannelName,
		Type:     discordgo.ChannelTypeGuildVoice,
		ParentID: parentID,
	})
	if err != nil {
		return "", fmt.Errorf("failed to create the Join to Create channel: %w", err)
	}
	return channel.ID, nil
}

func (c *JTCCmd) sendConfiguredEmbed(ctx *bot.Context, triggerID, counterID string, counterErr error) error {
	description := fmt.Sprintf(
		"Members joining <#%s> will automatically get their own temporary voice channel.",
		triggerID,
	)
	if counterID != "" {
		description += fmt.Sprintf("\nThe live member counter is <#%s> and updates as humans join or leave.", counterID)
	} else if counterErr != nil {
		description += "\nThe live member counter could not be created: " + helpers.TruncateString(counterErr.Error(), 200)
	}
	description += fmt.Sprintf("\nSet a shared control panel channel with `%sjtcinterface #channel`.", ctx.Prefix)

	_, err := ctx.ReplyEmbed(&discordgo.MessageEmbed{
		Title:       "Join to Create Configured",
		Description: description,
	})
	return err
}

// JTCInterfaceCmd posts the voice channel control panel in a normal text
// channel so members manage their own temporary channels from one interface.
type JTCInterfaceCmd struct{}

func (c *JTCInterfaceCmd) Name() string { return "jtcinterface" }
func (c *JTCInterfaceCmd) Aliases() []string {
	return []string{"jtcpanel", "vcinterface"}
}
func (c *JTCInterfaceCmd) Category() string { return "Voice & VC" }
func (c *JTCInterfaceCmd) Description() string {
	return "Post the voice channel control panel in a text channel for everyone to use."
}
func (c *JTCInterfaceCmd) Usage() string   { return "#channel|disable" }
func (c *JTCInterfaceCmd) Example() string { return "#interface" }

func (c *JTCInterfaceCmd) Permissions() int64 { return discordgo.PermissionManageChannels }

func (c *JTCInterfaceCmd) Execute(ctx *bot.Context) error {
	if !ctx.RequireGuild() {
		return nil
	}
	if len(ctx.Args) == 0 {
		return c.showStatus(ctx)
	}

	query := strings.TrimSpace(strings.Join(ctx.Args, " "))
	switch strings.ToLower(query) {
	case "disable", "off", "clear", "reset", "none":
		return c.disable(ctx)
	}

	channel, err := ctx.ResolveChannel(query)
	if err != nil {
		return fmt.Errorf("could not find that channel: %w", err)
	}
	if channel.Type != discordgo.ChannelTypeGuildText && channel.Type != discordgo.ChannelTypeGuildNews {
		return fmt.Errorf("please provide a text channel ID or mention")
	}

	previousID, _ := ctx.DB.GetGuildSettingString(ctx.Message.GuildID, database.SettingJTCInterfaceChannelID)

	if err := ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, database.SettingJTCInterfaceChannelID, channel.ID); err != nil {
		return fmt.Errorf("failed to save the control panel channel: %w", err)
	}
	if err := voice.PostVoiceControlPanel(ctx.Session, ctx.Message.GuildID, channel.ID); err != nil {
		return fmt.Errorf("failed to post the control panel: %w", err)
	}
	if previousID != "" && previousID != channel.ID {
		voice.RemoveVoiceControlPanel(ctx.Session, previousID)
	}

	return ctx.SendSuccess("Voice control panel posted in <#%s>. Members can use it to manage their own temporary voice channels.", channel.ID)
}

func (c *JTCInterfaceCmd) disable(ctx *bot.Context) error {
	if err := ctx.DB.UpdateGuildSetting(ctx.Message.GuildID, database.SettingJTCInterfaceChannelID, ""); err != nil {
		return fmt.Errorf("failed to clear the control panel channel: %w", err)
	}
	return ctx.SendSuccess("Voice control panel disabled. Existing panels stay where they were posted.")
}

func (c *JTCInterfaceCmd) showStatus(ctx *bot.Context) error {
	currentID, _ := ctx.DB.GetGuildSettingString(ctx.Message.GuildID, database.SettingJTCInterfaceChannelID)
	usage := fmt.Sprintf("`%sjtcinterface #channel` posts the panel in a text channel.\n`%sjtcinterface disable` turns it off.", ctx.Prefix, ctx.Prefix)
	if currentID == "" {
		return ctx.SendError("No control panel channel is set.\n\n" + usage)
	}
	return ctx.SendSuccess("The voice control panel is currently in <#%s>.\n\n%s", currentID, usage)
}
