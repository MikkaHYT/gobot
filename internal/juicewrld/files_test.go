package juicewrld

import (
	"context"
	"testing"
)

func TestSessionTitleWithSuffix(t *testing.T) {
	cases := []struct {
		candidate string
		target    string
		want      bool
	}{
		{"stastruck", "stastruck", true},
		{"stastruck session 1", "stastruck", true},
		{"stastruck - take 2", "stastruck", true},
		{"stastruck_rough", "stastruck", true},
		{"stastruck 2", "stastruck", false},
		{"stastruckless", "stastruck", false},
		{"stastruck -", "stastruck", false},
		{"", "stastruck", false},
	}
	for _, tc := range cases {
		if got := sessionTitleWithSuffix(tc.candidate, tc.target); got != tc.want {
			t.Errorf("sessionTitleWithSuffix(%q, %q) = %v, want %v", tc.candidate, tc.target, got, tc.want)
		}
	}
}

func TestIsSessionFileMatchAcceptsSessionSuffixes(t *testing.T) {
	song := Song{Name: "Stastruck"}

	for _, name := range []string{
		"Stastruck.wav",
		"Stastruck.L.wav",
		"Stastruck - Session 1.wav",
		"02 - Juice WRLD - Stastruck (Take 2).wav",
	} {
		if !isSessionFileMatch(name, song) {
			t.Errorf("expected %q to match song Stastruck", name)
		}
	}

	for _, name := range []string{"Stastruckless.wav", "Another Song.wav"} {
		if isSessionFileMatch(name, song) {
			t.Errorf("expected %q not to match song Stastruck", name)
		}
	}
}

func TestFindSnippetFilesWithoutTitle(t *testing.T) {
	if got := FindSnippetFiles(context.Background(), Song{}); len(got) != 0 {
		t.Fatalf("want no snippet files without a title, got %v", got)
	}
}

func TestIsSnippetPathIgnoresCasing(t *testing.T) {
	for _, path := range []string{"Snippets/Song/file.mp4", "snippets-old/Song/file.mp4", "Artist\\SNIPPETS\\file.mp4"} {
		if !isSnippetPath(path) {
			t.Errorf("expected %q to be a snippet path", path)
		}
	}
	if isSnippetPath("Original Files/Song/file.wav") {
		t.Error("original files are not snippet paths")
	}
}
