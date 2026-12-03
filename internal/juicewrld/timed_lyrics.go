package juicewrld

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gobot/internal/helpers"
)

const (
	juiceWRLDIOSite    = "https://juicewrld.io"
	timedLyricsTTL     = 20 * time.Minute
	timedLyricsMissTTL = 3 * time.Minute
)

// TimedLyricLine is one line of a synced lyric sheet.
type TimedLyricLine struct {
	Time time.Duration
	Text string
}

// TimedLyrics is a synced lyric sheet served by juicewrld.io.
type TimedLyrics struct {
	SongID   string
	Title    string
	Duration time.Duration
	Lines    []TimedLyricLine
}

type ioLyricSong struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	HasLyrics bool   `json:"hasLyrics"`
	Duration  *struct {
		Seconds int `json:"seconds"`
	} `json:"duration"`
}

type ioSongSearchResponse struct {
	Data []ioLyricSong `json:"data"`
}

type ioLyricsResponse struct {
	Plain  string `json:"plain"`
	Synced string `json:"synced"`
}

type cachedTimedLyrics struct {
	lyrics    *TimedLyrics
	err       error
	expiresAt time.Time
}

var (
	timedLyricsCacheMu sync.Mutex
	timedLyricsCache   = make(map[string]cachedTimedLyrics)
	timedLyricsClient  = helpers.NewSafeHTTPClient(10 * time.Second)
	syncedLinePattern  = regexp.MustCompile(`^\[(\d+):(\d+(?:\.\d+)?)\]\s*(.*)$`)
	titleNoisePattern  = regexp.MustCompile(`[^a-z0-9]+`)
)

// FetchTimedLyrics looks up a song on juicewrld.io and returns its synced
// lyrics. It returns an error when the song or its timings are unavailable, so
// callers can fall back to plain lyrics.
func FetchTimedLyrics(ctx context.Context, title string) (*TimedLyrics, error) {
	clean := strings.TrimSpace(title)
	if clean == "" {
		return nil, fmt.Errorf("no track title given")
	}
	cacheKey := normalizeLyricTitle(clean)

	timedLyricsCacheMu.Lock()
	if entry, ok := timedLyricsCache[cacheKey]; ok && time.Now().Before(entry.expiresAt) {
		timedLyricsCacheMu.Unlock()
		if entry.err != nil {
			return nil, entry.err
		}
		return entry.lyrics, nil
	}
	timedLyricsCacheMu.Unlock()

	lyrics, err := fetchTimedLyrics(ctx, clean)

	timedLyricsCacheMu.Lock()
	ttl := timedLyricsTTL
	if err != nil {
		ttl = timedLyricsMissTTL
	}
	if len(timedLyricsCache) >= 500 {
		timedLyricsCache = make(map[string]cachedTimedLyrics)
	}
	timedLyricsCache[cacheKey] = cachedTimedLyrics{lyrics: lyrics, err: err, expiresAt: time.Now().Add(ttl)}
	timedLyricsCacheMu.Unlock()

	return lyrics, err
}

func fetchTimedLyrics(ctx context.Context, title string) (*TimedLyrics, error) {
	song, err := findIOLyricSong(ctx, title)
	if err != nil {
		return nil, err
	}

	endpoint := fmt.Sprintf("%s/api/lyrics/%s", juiceWRLDIOSite, url.PathEscape(song.ID))
	body, err := fetchIOJSON(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	var payload ioLyricsResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("failed to decode timed lyrics: %w", err)
	}

	lines := parseSyncedLyrics(payload.Synced)
	if len(lines) == 0 {
		return nil, fmt.Errorf("no timed lyrics available for %s", song.Title)
	}

	result := &TimedLyrics{
		SongID: song.ID,
		Title:  song.Title,
		Lines:  lines,
	}
	if song.Duration != nil && song.Duration.Seconds > 0 {
		result.Duration = time.Duration(song.Duration.Seconds) * time.Second
	}
	return result, nil
}

func findIOLyricSong(ctx context.Context, title string) (*ioLyricSong, error) {
	endpoint := fmt.Sprintf("%s/api/v1/songs?q=%s&hasLyrics=true&limit=10", juiceWRLDIOSite, url.QueryEscape(title))
	body, err := fetchIOJSON(ctx, endpoint)
	if err != nil {
		return nil, err
	}

	var payload ioSongSearchResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("failed to decode song search: %w", err)
	}
	if len(payload.Data) == 0 {
		return nil, fmt.Errorf("no juicewrld.io match for %s", title)
	}

	best := pickIOLyricSong(payload.Data, title)
	if best == nil {
		return nil, fmt.Errorf("no juicewrld.io match for %s", title)
	}
	return best, nil
}

func pickIOLyricSong(songs []ioLyricSong, title string) *ioLyricSong {
	wanted := normalizeLyricTitle(title)
	if wanted == "" {
		return nil
	}

	var best *ioLyricSong
	bestScore := 0
	for i := range songs {
		song := &songs[i]
		if !song.HasLyrics || song.ID == "" {
			continue
		}

		candidate := normalizeLyricTitle(song.Title)
		score := 0
		switch {
		case candidate == wanted:
			score = 100
		case strings.HasPrefix(candidate, wanted+" "), strings.HasPrefix(candidate, wanted):
			score = 80
		case strings.Contains(candidate, wanted):
			score = 60
		case strings.Contains(wanted, candidate):
			score = 40
		}
		if score == 0 {
			continue
		}

		lowerTitle := strings.ToLower(song.Title)
		if strings.Contains(lowerTitle, "session") {
			score -= 20
		}
		if song.Status == "released" {
			score += 5
		}
		if score > bestScore {
			bestScore = score
			best = song
		}
	}

	if bestScore < 40 {
		return nil
	}
	return best
}

func fetchIOJSON(ctx context.Context, endpoint string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", helpers.GetUserAgent())
	req.Header.Set("Accept", "application/json")

	resp, err := timedLyricsClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("juicewrld.io returned HTTP %d", resp.StatusCode)
	}
	return body, nil
}

func parseSyncedLyrics(raw string) []TimedLyricLine {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	var lines []TimedLyricLine
	for _, line := range strings.Split(raw, "\n") {
		match := syncedLinePattern.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		minutes, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		seconds, err := strconv.ParseFloat(match[2], 64)
		if err != nil {
			continue
		}
		text := strings.TrimSpace(match[3])
		if text == "" {
			continue
		}
		lines = append(lines, TimedLyricLine{
			Time: time.Duration(minutes)*time.Minute + time.Duration(seconds*float64(time.Second)),
			Text: text,
		})
	}
	return lines
}

func normalizeLyricTitle(title string) string {
	lower := strings.ToLower(strings.TrimSpace(title))
	lower = strings.ReplaceAll(lower, "’", "'")
	lower = titleNoisePattern.ReplaceAllString(lower, " ")
	return strings.Join(strings.Fields(lower), " ")
}
