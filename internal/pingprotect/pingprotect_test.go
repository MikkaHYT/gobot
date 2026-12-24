package pingprotect

import (
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestEncodeDecodeRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		rule Rule
	}{
		{"everyone default", Rule{RoleID: "", Threshold: 1, Window: time.Minute}},
		{"role twice a minute", Rule{RoleID: "123456789", Threshold: 2, Window: time.Minute}},
		{"role custom window", Rule{RoleID: "987654321", Threshold: 5, Window: 3 * time.Minute}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			decoded, ok := Decode(tt.rule.Encode())
			if !ok {
				t.Fatalf("expected %q to decode", tt.rule.Encode())
			}
			if decoded.RoleID != tt.rule.RoleID || decoded.Threshold != tt.rule.Threshold || decoded.Window != tt.rule.Window {
				t.Fatalf("round trip mismatch: got %+v want %+v", decoded, tt.rule)
			}
		})
	}
}

func TestDecodeRejectsMalformed(t *testing.T) {
	for _, encoded := range []string{
		"",
		"everyone",
		"everyone:1",
		"everyone:0:60",
		"everyone:1:0",
		"everyone:notanumber:60",
		":1:60",
	} {
		if _, ok := Decode(encoded); ok {
			t.Fatalf("expected %q to be rejected", encoded)
		}
	}
}

func TestParseRulesSkipsInvalid(t *testing.T) {
	rules := ParseRules([]string{"everyone:1:60", "garbage", "123:2:60"})
	if len(rules) != 2 {
		t.Fatalf("expected 2 valid rules, got %d", len(rules))
	}
}

func TestEncodeRulesDeduplicatesTargets(t *testing.T) {
	rules := EncodeRules([]Rule{
		{RoleID: "", Threshold: 1, Window: time.Minute},
		{RoleID: "", Threshold: 3, Window: time.Minute},
		{RoleID: "42", Threshold: 2, Window: time.Minute},
	})
	if len(rules) != 2 {
		t.Fatalf("expected 2 distinct rules, got %d: %v", len(rules), rules)
	}
}

func TestMentioned(t *testing.T) {
	everyone := Rule{RoleID: "", Threshold: 1, Window: time.Minute}
	role := Rule{RoleID: "123", Threshold: 2, Window: time.Minute}

	mentionEveryone := &discordgo.MessageCreate{Message: &discordgo.Message{MentionEveryone: true}}
	mentionRole := &discordgo.MessageCreate{Message: &discordgo.Message{MentionRoles: []string{"123"}}}
	mentionOther := &discordgo.MessageCreate{Message: &discordgo.Message{MentionRoles: []string{"999"}}}

	if !everyone.Mentioned(mentionEveryone) {
		t.Error("everyone rule should match @everyone")
	}
	if everyone.Mentioned(mentionRole) {
		t.Error("everyone rule should not match a plain role mention")
	}
	if !role.Mentioned(mentionRole) {
		t.Error("role rule should match its role mention")
	}
	if role.Mentioned(mentionOther) {
		t.Error("role rule should not match a different role")
	}
	if role.Mentioned(nil) {
		t.Error("nil message should never match")
	}
}

func TestWindowDescription(t *testing.T) {
	cases := map[time.Duration]string{
		0:                "one minute",
		time.Minute:      "one minute",
		2 * time.Minute:  "2 minutes",
		90 * time.Second: "1m30s",
	}
	for window, want := range cases {
		if got := (Rule{Window: window}).WindowDescription(); got != want {
			t.Errorf("window %s: got %q want %q", window, got, want)
		}
	}
}
