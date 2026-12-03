package voice

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"gobot/internal/bot"
	"gobot/internal/helpers"

	"github.com/bwmarrin/discordgo"
)

// Custom IDs used by the control panel. They all share the vcpanel_ prefix so
// the interaction router can forward them to OnVoiceControlInteraction.
const (
	voicePanelPrefix = "vcpanel_"

	vcPanelLockID             = "vcpanel_lock"
	vcPanelUnlockID           = "vcpanel_unlock"
	vcPanelHideID             = "vcpanel_hide"
	vcPanelRevealID           = "vcpanel_reveal"
	vcPanelClaimID            = "vcpanel_claim"
	vcPanelDisconnectID       = "vcpanel_disconnect"
	vcPanelDisconnectSelectID = "vcpanel_disconnect_select"
	vcPanelActivityID         = "vcpanel_activity"
	vcPanelActivitySelectID   = "vcpanel_activity_select"
	vcPanelInfoID             = "vcpanel_info"
	vcPanelLimitUpID          = "vcpanel_limit_up"
	vcPanelLimitDownID        = "vcpanel_limit_down"

	voicePanelIconURL = "https://cdn.discordapp.com/embed/avatars/0.png"

	maxVoiceUserLimit = 99
)

// voicePanelEmoji is an application emoji addressed by name. Components take an
// emoji object, while text displays need the <:name:id> Markdown form, so the
// emoji is resolved from the bot application's emoji list on each use.
type voicePanelEmoji struct {
	name     string
	fallback string
}

func (e voicePanelEmoji) component() map[string]interface{} {
	return bot.ApplicationEmojiComponent(e.name, e.fallback)
}

func (e voicePanelEmoji) text() string {
	return bot.FormatApplicationEmoji(e.name, e.fallback)
}

var (
	vcEmojiLock       = voicePanelEmoji{"lock", "🔒"}
	vcEmojiUnlock     = voicePanelEmoji{"unlock", "🔓"}
	vcEmojiGhost      = voicePanelEmoji{"ghost", "👻"}
	vcEmojiReveal     = voicePanelEmoji{"reveal", "👁️"}
	vcEmojiClaim      = voicePanelEmoji{"claim", "🙋"}
	vcEmojiDisconnect = voicePanelEmoji{"disconnect", "🔌"}
	vcEmojiStart      = voicePanelEmoji{"activity", "🎮"}
	vcEmojiView       = voicePanelEmoji{"info", "ℹ️"}
	vcEmojiIncrease   = voicePanelEmoji{"increase", "➕"}
	vcEmojiDecrease   = voicePanelEmoji{"decrease", "➖"}
)

// voiceOwnerPermissions is granted to the room owner on the member overwrite so
// locking or hiding the room never locks the owner out of it.
const voiceOwnerPermissions int64 = discordgo.PermissionManageChannels |
	discordgo.PermissionVoiceMoveMembers |
	discordgo.PermissionVoiceMuteMembers |
	discordgo.PermissionVoiceDeafenMembers |
	discordgo.PermissionViewChannel |
	discordgo.PermissionVoiceConnect

// voicePanelActivities are the Discord activities offered from the panel.
var voicePanelActivities = []struct {
	Label string
	AppID string
}{
	{"Watch Together", "880218394199220334"},
	{"Poker Night", "755827207812677713"},
	{"Chess in the Park", "832012774040141894"},
	{"Letter League", "879863686565621790"},
	{"Word Snack", "879863976006127627"},
	{"Sketch Heads", "902271654783242291"},
}

// PostVoiceControlPanel posts the shared control panel into a text channel,
// replacing any panel previously posted there. The panel thumbnail uses the
// server icon.
func PostVoiceControlPanel(s *discordgo.Session, guildID, channelID string) error {
	if s == nil || channelID == "" {
		return fmt.Errorf("session and channelID are required")
	}
	RemoveVoiceControlPanel(s, channelID)
	return helpers.SendCV2Message(s, channelID, voiceControlPanelComponents(serverIconURL(s, guildID)), nil)
}

// serverIconURL resolves the guild icon, falling back to the default avatar
// only when the server has no icon set or cannot be fetched. The state cache is
// consulted first, but a cached guild can be partial (no icon hash), so a miss
// there still falls through to the API instead of using the default avatar.
func serverIconURL(s *discordgo.Session, guildID string) string {
	if s == nil || guildID == "" {
		return voicePanelIconURL
	}
	if s.State != nil {
		if guild, err := s.State.Guild(guildID); err == nil && guild != nil {
			if icon := guild.IconURL("256"); icon != "" {
				return icon
			}
		}
	}
	if guild, err := s.Guild(guildID); err == nil && guild != nil {
		if icon := guild.IconURL("256"); icon != "" {
			return icon
		}
	}
	return voicePanelIconURL
}

// RemoveVoiceControlPanel deletes previously posted control panels from a text
// channel. It is best-effort; missing history or manage-messages access is
// ignored so setup never fails because of it.
func RemoveVoiceControlPanel(s *discordgo.Session, channelID string) {
	if s == nil || channelID == "" {
		return
	}
	messages, err := s.ChannelMessages(channelID, 50, "", "", "")
	if err != nil {
		return
	}
	selfID := ""
	if s.State != nil && s.State.User != nil {
		selfID = s.State.User.ID
	}
	for _, msg := range messages {
		if msg == nil || msg.Author == nil || !msg.Author.Bot {
			continue
		}
		if selfID != "" && msg.Author.ID != selfID {
			continue
		}
		if !messageHasControlPanel(msg) {
			continue
		}
		if err := s.ChannelMessageDelete(channelID, msg.ID); err != nil {
			bot.Debugf("[VOICEMASTER] Failed to remove old control panel %s in %s: %v", msg.ID, channelID, err)
		}
	}
}

func messageHasControlPanel(msg *discordgo.Message) bool {
	for _, component := range msg.Components {
		row, ok := component.(*discordgo.ActionsRow)
		if !ok {
			continue
		}
		for _, inner := range row.Components {
			button, ok := inner.(*discordgo.Button)
			if ok && strings.HasPrefix(button.CustomID, voicePanelPrefix) {
				return true
			}
		}
	}
	return false
}

func voiceControlPanelComponents(iconURL string) []map[string]interface{} {
	guide := "### VoiceMaster Interface\n" +
		"Use the buttons below to control your own voice channel. Only the channel owner can use these controls.\n\n" +
		vcEmojiLock.text() + " **Lock** · " + vcEmojiUnlock.text() + " **Unlock** — stop or allow members joining\n" +
		vcEmojiGhost.text() + " **Ghost** · " + vcEmojiReveal.text() + " **Reveal** — hide or show the channel\n" +
		vcEmojiClaim.text() + " **Claim** — take over when the owner leaves\n" +
		vcEmojiDisconnect.text() + " **Disconnect** — remove a member from the channel\n" +
		vcEmojiStart.text() + " **Activity** — start an activity for everyone\n" +
		vcEmojiView.text() + " **Info** — view channel information\n" +
		vcEmojiIncrease.text() + " **Increase** · " + vcEmojiDecrease.text() + " **Decrease** — change the member limit"

	return []map[string]interface{}{
		helpers.SectionWithAccessory(helpers.MediaAccessory(iconURL), helpers.TextDisplay(guide)), helpers.ActionRow(
			voicePanelButton(vcPanelLockID, "Lock", vcEmojiLock, helpers.ButtonStyleSecondary),
			voicePanelButton(vcPanelUnlockID, "Unlock", vcEmojiUnlock, helpers.ButtonStyleSecondary),
			voicePanelButton(vcPanelHideID, "Ghost", vcEmojiGhost, helpers.ButtonStyleSecondary),
			voicePanelButton(vcPanelRevealID, "Reveal", vcEmojiReveal, helpers.ButtonStyleSecondary),
			voicePanelButton(vcPanelClaimID, "Claim", vcEmojiClaim, helpers.ButtonStyleSecondary),
		),
		helpers.ActionRow(
			voicePanelButton(vcPanelDisconnectID, "Disconnect", vcEmojiDisconnect, helpers.ButtonStyleSecondary),
			voicePanelButton(vcPanelActivityID, "Activity", vcEmojiStart, helpers.ButtonStyleSecondary),
			voicePanelButton(vcPanelInfoID, "Info", vcEmojiView, helpers.ButtonStyleSecondary),
			voicePanelButton(vcPanelLimitUpID, "Increase", vcEmojiIncrease, helpers.ButtonStyleSecondary),
			voicePanelButton(vcPanelLimitDownID, "Decrease", vcEmojiDecrease, helpers.ButtonStyleSecondary),
		),
	}
}

func voicePanelButton(customID, label string, emoji voicePanelEmoji, style int) map[string]interface{} {
	return map[string]interface{}{
		"type":      helpers.ComponentTypeButton,
		"style":     style,
		"custom_id": customID,
		"label":     label,
		"emoji":     emoji.component(),
	}
}

// OnVoiceControlInteraction handles every button and select menu used by the
// shared voice control panel. The channel being controlled is the one owned by
// the member who clicked, so the panel can live in a normal text channel.
// Claim is the one exception: it exists for when the owner has left the room.
func OnVoiceControlInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if s == nil || i == nil || i.Type != discordgo.InteractionMessageComponent {
		return
	}
	if i.GuildID == "" {
		helpers.RespondEphemeral(s, i, "This control panel can only be used inside a server.")
		return
	}

	data := i.MessageComponentData()
	userID := voiceInteractionUserID(i)
	if userID == "" {
		helpers.RespondEphemeral(s, i, "This control panel is no longer active.")
		return
	}

	if data.CustomID == vcPanelClaimID {
		handlePanelClaim(s, i, userID)
		return
	}

	channelID, owned := GlobalManager.GetUserOwnedChannel(i.GuildID, userID)
	if !owned || channelID == "" {
		helpers.RespondEphemeral(s, i, "You do not have an active voice channel. Join the **Join to Create** channel first.")
		return
	}

	switch data.CustomID {
	case vcPanelLockID:
		if err := helpers.UpdateEveryoneRoleOverwrite(s, i.GuildID, channelID, func(allow, deny int64) (int64, int64) {
			return allow &^ discordgo.PermissionVoiceConnect, deny | discordgo.PermissionVoiceConnect
		}); err != nil {
			respondPanelError(s, i, "Failed to lock the channel", err)
			return
		}
		helpers.RespondEphemeral(s, i, "🔒 Voice channel locked.")

	case vcPanelUnlockID:
		if err := helpers.UpdateEveryoneRoleOverwrite(s, i.GuildID, channelID, func(allow, deny int64) (int64, int64) {
			return allow | discordgo.PermissionVoiceConnect, deny &^ discordgo.PermissionVoiceConnect
		}); err != nil {
			respondPanelError(s, i, "Failed to unlock the channel", err)
			return
		}
		helpers.RespondEphemeral(s, i, "🔓 Voice channel unlocked.")

	case vcPanelHideID:
		if err := helpers.HideChannel(s, i.GuildID, channelID); err != nil {
			respondPanelError(s, i, "Failed to hide the channel", err)
			return
		}
		helpers.RespondEphemeral(s, i, "👁 Voice channel hidden.")

	case vcPanelRevealID:
		if err := helpers.UnhideChannel(s, i.GuildID, channelID); err != nil {
			respondPanelError(s, i, "Failed to reveal the channel", err)
			return
		}
		helpers.RespondEphemeral(s, i, "👁 Voice channel visible.")

	case vcPanelDisconnectID:
		respondWithDisconnectMenu(s, i)

	case vcPanelDisconnectSelectID:
		if len(data.Values) == 0 {
			helpers.RespondEphemeral(s, i, "No member was selected.")
			return
		}
		handlePanelDisconnect(s, i, channelID, data.Values[0])

	case vcPanelActivityID:
		respondWithActivityMenu(s, i)

	case vcPanelActivitySelectID:
		if len(data.Values) == 0 {
			helpers.RespondEphemeral(s, i, "No activity was selected.")
			return
		}
		handlePanelActivity(s, i, channelID, data.Values[0])

	case vcPanelInfoID:
		handlePanelInfo(s, i, channelID)

	case vcPanelLimitUpID, vcPanelLimitDownID:
		delta := 1
		if data.CustomID == vcPanelLimitDownID {
			delta = -1
		}
		handlePanelLimit(s, i, channelID, delta)
	}
}

func voiceInteractionUserID(i *discordgo.InteractionCreate) string {
	if i == nil {
		return ""
	}
	if i.Member != nil && i.Member.User != nil {
		return i.Member.User.ID
	}
	if i.User != nil {
		return i.User.ID
	}
	return ""
}

func respondPanelError(s *discordgo.Session, i *discordgo.InteractionCreate, action string, err error) {
	bot.Warnf("[VOICEMASTER] %s: %v", action, err)
	helpers.RespondEphemeral(s, i, action+": "+err.Error())
}

func respondWithDisconnectMenu(s *discordgo.Session, i *discordgo.InteractionCreate) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Select the member you want to disconnect from your channel.",
			Flags:   discordgo.MessageFlagsEphemeral,
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{Components: []discordgo.MessageComponent{
					discordgo.SelectMenu{
						MenuType:    discordgo.UserSelectMenu,
						CustomID:    vcPanelDisconnectSelectID,
						Placeholder: "Choose a member",
					},
				}},
			},
		},
	})
}

func handlePanelDisconnect(s *discordgo.Session, i *discordgo.InteractionCreate, channelID, targetID string) {
	if targetID == voiceInteractionUserID(i) {
		helpers.RespondEphemeral(s, i, "You cannot disconnect yourself.")
		return
	}
	if !isUserInVoiceChannel(s, i.GuildID, channelID, targetID) {
		helpers.RespondEphemeral(s, i, "That member is not in your voice channel.")
		return
	}
	if err := s.GuildMemberMove(i.GuildID, targetID, nil); err != nil {
		respondPanelError(s, i, "Failed to disconnect that member", err)
		return
	}
	helpers.RespondEphemeral(s, i, fmt.Sprintf("🔗 Disconnected <@%s>.", targetID))
}

func respondWithActivityMenu(s *discordgo.Session, i *discordgo.InteractionCreate) {
	options := make([]discordgo.SelectMenuOption, 0, len(voicePanelActivities))
	for _, activity := range voicePanelActivities {
		options = append(options, discordgo.SelectMenuOption{
			Label: activity.Label,
			Value: activity.AppID,
		})
	}

	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: "Select the activity you want to start in your channel.",
			Flags:   discordgo.MessageFlagsEphemeral,
			Components: []discordgo.MessageComponent{
				discordgo.ActionsRow{Components: []discordgo.MessageComponent{
					discordgo.SelectMenu{
						MenuType:    discordgo.StringSelectMenu,
						CustomID:    vcPanelActivitySelectID,
						Placeholder: "Choose an activity",
						Options:     options,
					},
				}},
			},
		},
	})
}

func handlePanelActivity(s *discordgo.Session, i *discordgo.InteractionCreate, channelID, appID string) {
	label := appID
	for _, activity := range voicePanelActivities {
		if activity.AppID == appID {
			label = activity.Label
			break
		}
	}

	invite, err := createActivityInvite(s, channelID, appID)
	if err != nil {
		respondPanelError(s, i, "Failed to start that activity", err)
		return
	}

	helpers.RespondEphemeral(s, i, fmt.Sprintf(
		"🎮 Started **%s** in <#%s>.\nClick to join: https://discord.gg/%s",
		label, channelID, invite.Code,
	))
}

// createActivityInvite creates a voice channel activity invite, which is what
// Discord opens the given activity with.
func createActivityInvite(s *discordgo.Session, channelID, appID string) (*discordgo.Invite, error) {
	payload := map[string]interface{}{
		"max_age":               3600,
		"max_uses":              0,
		"temporary":             false,
		"target_type":           int(discordgo.InviteTargetEmbeddedApplication),
		"target_application_id": appID,
	}
	endpoint := discordgo.EndpointChannels + "/" + channelID + "/invites"
	body, err := s.RequestWithBucketID("POST", endpoint, payload, endpoint)
	if err != nil {
		return nil, err
	}
	var invite discordgo.Invite
	if err := json.Unmarshal(body, &invite); err != nil {
		return nil, err
	}
	if invite.Code == "" {
		return nil, fmt.Errorf("Discord returned an invite without a code")
	}
	return &invite, nil
}

func handlePanelInfo(s *discordgo.Session, i *discordgo.InteractionCreate, channelID string) {
	channel, err := s.Channel(channelID)
	if err != nil {
		respondPanelError(s, i, "Failed to fetch channel information", err)
		return
	}

	ownerID, _ := GlobalManager.GetChannelOwner(channelID)
	limit := "Unlimited"
	if channel.UserLimit > 0 {
		limit = strconv.Itoa(channel.UserLimit)
	}
	visibility := "Visible"
	if helpers.IsChannelHidden(channel, i.GuildID) {
		visibility = "Hidden"
	}

	embed := &discordgo.MessageEmbed{
		Title: "Channel Info: " + channel.Name,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "Owner", Value: fmt.Sprintf("<@%s>", ownerID), Inline: true},
			{Name: "Channel ID", Value: fmt.Sprintf("`%s`", channel.ID), Inline: true},
			{Name: "User Limit", Value: limit, Inline: true},
			{Name: "Visibility", Value: visibility, Inline: true},
			{Name: "Connected", Value: strconv.Itoa(countVoiceMembers(s, i.GuildID, channelID)), Inline: true},
		},
	}

	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Embeds: []*discordgo.MessageEmbed{embed},
			Flags:  discordgo.MessageFlagsEphemeral,
		},
	})
}

func handlePanelLimit(s *discordgo.Session, i *discordgo.InteractionCreate, channelID string, delta int) {
	channel, err := s.Channel(channelID)
	if err != nil {
		respondPanelError(s, i, "Failed to fetch the channel", err)
		return
	}

	newLimit := channel.UserLimit + delta
	if newLimit < 0 {
		newLimit = 0
	}
	if newLimit > maxVoiceUserLimit {
		helpers.RespondEphemeral(s, i, fmt.Sprintf("The member limit is already at the maximum of **%d**.", maxVoiceUserLimit))
		return
	}

	if _, err := s.ChannelEdit(channelID, &discordgo.ChannelEdit{UserLimit: newLimit}); err != nil {
		respondPanelError(s, i, "Failed to update the member limit", err)
		return
	}

	if newLimit == 0 {
		helpers.RespondEphemeral(s, i, "➖ Member limit removed; the channel is now unlimited.")
		return
	}
	helpers.RespondEphemeral(s, i, fmt.Sprintf("Member limit set to **%d**.", newLimit))
}

func handlePanelClaim(s *discordgo.Session, i *discordgo.InteractionCreate, userID string) {
	if ownedChannel, owned := GlobalManager.GetUserOwnedChannel(i.GuildID, userID); owned && ownedChannel != "" {
		helpers.RespondEphemeral(s, i, fmt.Sprintf("You already own <#%s>.", ownedChannel))
		return
	}

	channelID := currentVoiceChannel(s, i.GuildID, userID)
	if channelID == "" || !GlobalManager.IsActiveChannel(channelID) {
		helpers.RespondEphemeral(s, i, "You must be connected to a temporary voice channel to claim it.")
		return
	}

	ownerID, _ := GlobalManager.GetChannelOwner(channelID)
	if ownerID != "" && isUserInVoiceChannel(s, i.GuildID, channelID, ownerID) {
		helpers.RespondEphemeral(s, i, fmt.Sprintf("The owner (<@%s>) is still in the channel.", ownerID))
		return
	}

	if err := GlobalManager.TransferOwnership(channelID, userID); err != nil {
		respondPanelError(s, i, "Failed to claim the channel", err)
		return
	}

	if ownerID != "" {
		if err := s.ChannelPermissionDelete(channelID, ownerID); err != nil {
			bot.Debugf("[VOICEMASTER] Failed to clear permissions for previous owner %s on %s: %v", ownerID, channelID, err)
		}
	}
	if err := s.ChannelPermissionSet(channelID, userID, discordgo.PermissionOverwriteTypeMember, voiceOwnerPermissions, 0); err != nil {
		bot.Warnf("[VOICEMASTER] Failed to grant owner permissions to %s on %s: %v", userID, channelID, err)
	}

	helpers.RespondEphemeral(s, i, fmt.Sprintf("🎙 You now own <#%s>.", channelID))
}

func currentVoiceChannel(s *discordgo.Session, guildID, userID string) string {
	if s == nil || s.State == nil || guildID == "" || userID == "" {
		return ""
	}
	guild, err := s.State.Guild(guildID)
	if err != nil || guild == nil {
		return ""
	}
	for _, vs := range guild.VoiceStates {
		if vs.UserID == userID {
			return vs.ChannelID
		}
	}
	return ""
}

func isUserInVoiceChannel(s *discordgo.Session, guildID, channelID, userID string) bool {
	if s == nil || s.State == nil || guildID == "" || channelID == "" || userID == "" {
		return false
	}
	guild, err := s.State.Guild(guildID)
	if err != nil || guild == nil {
		return false
	}
	for _, vs := range guild.VoiceStates {
		if vs.UserID == userID && vs.ChannelID == channelID {
			return true
		}
	}
	return false
}

func countVoiceMembers(s *discordgo.Session, guildID, channelID string) int {
	if s == nil || s.State == nil {
		return 0
	}
	guild, err := s.State.Guild(guildID)
	if err != nil || guild == nil {
		return 0
	}
	count := 0
	for _, vs := range guild.VoiceStates {
		if vs.ChannelID == channelID {
			count++
		}
	}
	return count
}
