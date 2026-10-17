package listeners

import (
	"testing"
	"time"
)

func TestRecordPingProtectMentionCountsWithinWindow(t *testing.T) {
	key := "guild|user|everyone"
	resetPingProtectMentions(key)
	t.Cleanup(func() { resetPingProtectMentions(key) })

	now := time.Now()
	if got := recordPingProtectMention(key, time.Minute, now); got != 1 {
		t.Fatalf("first mention count = %d, want 1", got)
	}
	// Second mention within the window reaches the configured threshold of 2.
	if got := recordPingProtectMention(key, time.Minute, now.Add(10*time.Second)); got != 2 {
		t.Fatalf("second mention count = %d, want 2", got)
	}

	resetPingProtectMentions(key)

	// After a reset the counter starts over.
	if got := recordPingProtectMention(key, time.Minute, now.Add(20*time.Second)); got != 1 {
		t.Fatalf("post-reset count = %d, want 1", got)
	}

	// Mentions older than the window are dropped rather than counted.
	if got := recordPingProtectMention(key, time.Minute, now.Add(3*time.Minute)); got != 1 {
		t.Fatalf("stale-window count = %d, want 1", got)
	}
}

func TestPingProtectSuppression(t *testing.T) {
	key := "guild|user|suppression"
	resetPingProtectMentions(key)
	resetPingProtectSuppression(key)
	t.Cleanup(func() { resetPingProtectSuppression(key) })

	now := time.Now()
	if pingProtectIsSuppressed(key, now) {
		t.Fatal("key should not start suppressed")
	}

	suppressPingProtect(key, now.Add(time.Minute))
	if !pingProtectIsSuppressed(key, now.Add(30*time.Second)) {
		t.Error("key should be suppressed within the window")
	}
	if pingProtectIsSuppressed(key, now.Add(2*time.Minute)) {
		t.Error("suppression should expire")
	}
}

func TestCleanupPingProtectTracker(t *testing.T) {
	activeKey := "guild|active|everyone"
	staleKey := "guild|stale|everyone"
	resetPingProtectMentions(activeKey)
	resetPingProtectMentions(staleKey)
	resetPingProtectSuppression(activeKey)
	resetPingProtectSuppression(staleKey)
	t.Cleanup(func() {
		resetPingProtectMentions(activeKey)
		resetPingProtectMentions(staleKey)
		resetPingProtectSuppression(activeKey)
		resetPingProtectSuppression(staleKey)
	})

	now := time.Now()
	pingProtectMu.Lock()
	pingProtectMentions[activeKey] = []time.Time{now}
	pingProtectMentions[staleKey] = []time.Time{now.Add(-45 * time.Minute)}
	pingProtectMu.Unlock()

	CleanupPingProtectTracker(10 * time.Minute)

	pingProtectMu.Lock()
	defer pingProtectMu.Unlock()
	if _, ok := pingProtectMentions[staleKey]; ok {
		t.Error("stale tracker entry should have been removed")
	}
	if _, ok := pingProtectMentions[activeKey]; !ok {
		t.Error("active tracker entry should have been kept")
	}
}
