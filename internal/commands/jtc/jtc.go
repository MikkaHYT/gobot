package jtc

import (
	"fmt"
	"strings"

	"gobot/internal/bot"
	"gobot/internal/commands"
	"gobot/internal/database"
	"gobot/internal/helpers"
	counter "gobot/internal/jtc"

	"github.com/bwmarrin/discordgo"
)

const joinToCreateChannelName = "Join to Create"

var Commands = []commands.Command{
	&JTCCmd{},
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

	_, err := ctx.ReplyEmbed(&discordgo.MessageEmbed{
		Title:       "Join to Create Configured",
		Description: description,
	})
	return err
}
