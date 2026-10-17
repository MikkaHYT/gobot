package juicewrld

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	jw "gobot/internal/juicewrld"
)

// coversText returns every text-display string in a component list.
func coversText(components []map[string]interface{}) []string {
	var out []string
	for _, c := range components {
		if content, ok := c["content"].(string); ok {
			out = append(out, content)
		}
	}
	return out
}

func TestRenderCoverSectionShowsSimpleCountLine(t *testing.T) {
	components, extra := renderCoverSection(
		context.Background(),
		jw.Song{Name: "Who Shot Cupid?"},
		"",
		0,
		[]string{"https://example.com/1.png", "https://example.com/2.png", "https://example.com/3.png"},
	)

	if len(extra) != 0 {
		t.Fatalf("single page should not paginate, got %d extra root components", len(extra))
	}

	galleryItems := 0
	for _, c := range components {
		if c["type"] == 12 {
			items, _ := c["items"].([]map[string]interface{})
			galleryItems = len(items)
		}
	}
	if galleryItems != 3 {
		t.Fatalf("media gallery has %d items, want 3", galleryItems)
	}

	texts := coversText(components)
	if len(texts) != 1 {
		t.Fatalf("want exactly one text component, got %d: %#v", len(texts), texts)
	}
	if want := "-# Covers 1-3 of 3 | Page 1/1"; texts[0] != want {
		t.Errorf("count line = %q, want %q", texts[0], want)
	}
}

func TestRenderCoverSectionPaginatedCountLine(t *testing.T) {
	urls := make([]string, 12)
	for i := range urls {
		urls[i] = fmt.Sprintf("https://example.com/%d.png", i)
	}

	components, extra := renderCoverSection(
		context.Background(),
		jw.Song{Name: "Bandit"},
		"",
		0,
		urls,
	)

	if len(extra) != 1 {
		t.Fatalf("12 covers should add one pagination row, got %d", len(extra))
	}
	texts := coversText(components)
	if len(texts) != 1 {
		t.Fatalf("want exactly one text component, got %d: %#v", len(texts), texts)
	}
	if want := "-# Covers 1-10 of 12 | Page 1/2"; texts[0] != want {
		t.Errorf("count line = %q, want %q", texts[0], want)
	}
}

func TestRenderCoverSectionNoCoversReturnsCardText(t *testing.T) {
	// A cancelled context makes the cover-art lookup fail fast and offline, so
	// the "no covers" branch is exercised without touching the network.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	songName := fmt.Sprintf("No Cover Art Probe %d", time.Now().UnixNano())
	components, extra := renderCoverSection(ctx, jw.Song{Name: songName}, "", 0, nil)

	if len(extra) != 0 {
		t.Fatalf("no-cover card should not paginate, got %d extra root components", len(extra))
	}

	texts := coversText(components)
	if len(texts) != 1 {
		t.Fatalf("want exactly one text component, got %d: %#v", len(texts), texts)
	}
	if !strings.HasPrefix(texts[0], "-# No covers found for **") {
		t.Errorf("unexpected no-cover text: %q", texts[0])
	}
	// Like the leak command, the answer stays inside the card instead of a
	// leading divider followed by nothing.
	for _, c := range components {
		if c["type"] == cv2Divider {
			t.Errorf("no-cover card should not start with a divider: %#v", components)
		}
	}
}

func TestRenderCoverSectionNoCoversWithArtistFilter(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	songName := fmt.Sprintf("No Cover Art Artist Probe %d", time.Now().UnixNano())
	components, _ := renderCoverSection(ctx, jw.Song{Name: songName}, "Halsey", 0, nil)

	texts := coversText(components)
	if len(texts) != 1 {
		t.Fatalf("want exactly one text component, got %d: %#v", len(texts), texts)
	}
	if !strings.Contains(texts[0], "by `Halsey`") {
		t.Errorf("artist filter is missing from the no-cover text: %q", texts[0])
	}
}
