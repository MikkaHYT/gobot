package juicewrld

import "testing"

func TestBaseSongTitleStripsAnnotations(t *testing.T) {
	cases := map[string]string{
		"Who Shot Cupid?":                              "Who Shot Cupid?",
		"Who Shot Cupid? (v1)":                         "Who Shot Cupid?",
		"Who Shot Cupid? (v4)":                         "Who Shot Cupid?",
		"Bandit (V2)":                                  "Bandit",
		"Life's A Mess (v1)":                           "Life's A Mess",
		"Life's A Mess (feat. Halsey)":                 "Life's A Mess",
		"Life's A Mess (feat. Halsey) [v1]":            "Life's A Mess",
		"Life's A Mess (feat. The Kid LAROI)":          "Life's A Mess",
		"Life's A Mess II (with Clever & Post Malone)": "Life's A Mess II",
		"All Life Long (feat. Kid Cudi) [v6]":          "All Life Long",
		"All Life Long":                                "All Life Long",
		"Surf":                                         "Surf",
	}
	for in, want := range cases {
		got := BaseSongTitle(Song{Name: in})
		if got != want {
			t.Errorf("BaseSongTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGroupCoverSongsCollapsesVersions(t *testing.T) {
	songs := []Song{
		{Name: "Who Shot Cupid? (v1)"},
		{Name: "Who Shot Cupid? (v3)"},
		{Name: "Who Shot Cupid?"},
		{Name: "Who Shot Cupid? (v4)"},
	}

	got := GroupCoverSongs(songs)
	if len(got) != 1 {
		t.Fatalf("GroupCoverSongs returned %d groups, want 1: %#v", len(got), got)
	}
	if got[0].GetName() != "Who Shot Cupid?" {
		t.Errorf("group representative = %q, want the shared base title", got[0].GetName())
	}
}

func TestGroupCoverSongsCollapsesBracketAndFeatureVersions(t *testing.T) {
	songs := []Song{
		{Name: "Life's A Mess (v1)"},
		{Name: "Life's A Mess (feat. Halsey)"},
		{Name: "Life's A Mess (feat. Halsey) [v1]"},
		{Name: "Life's A Mess (feat. Halsey) [v2]"},
		{Name: "Life's A Mess (feat. The Kid LAROI)"},
		{Name: "Life's A Mess II (with Clever & Post Malone)"},
		{Name: "Life's A Mess II (with Clever & Post Malone) [v3]"},
	}

	got := GroupCoverSongs(songs)
	if len(got) != 2 {
		t.Fatalf("GroupCoverSongs returned %d groups, want 2: %#v", len(got), got)
	}
	if got[0].GetName() != "Life's A Mess" || got[1].GetName() != "Life's A Mess II" {
		t.Errorf("unexpected representatives: %q, %q", got[0].GetName(), got[1].GetName())
	}
}

func TestGroupCoverSongsKeepsDistinctSongs(t *testing.T) {
	songs := []Song{
		{Name: "Bandit"},
		{Name: "Bandit (v2)"},
		{Name: "Lucid Dreams"},
	}

	got := GroupCoverSongs(songs)
	if len(got) != 2 {
		t.Fatalf("GroupCoverSongs returned %d groups, want 2: %#v", len(got), got)
	}
	if got[0].GetName() != "Bandit" || got[1].GetName() != "Lucid Dreams" {
		t.Errorf("unexpected representatives: %q, %q", got[0].GetName(), got[1].GetName())
	}
}
