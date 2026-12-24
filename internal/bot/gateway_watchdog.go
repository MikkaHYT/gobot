package bot

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"gobot/internal/helpers"
	"gobot/internal/logger"

	"github.com/bwmarrin/discordgo"
)

const (
	gatewayWatchdogInterval       = time.Minute
	gatewayIdleReconnectAfter     = 15 * time.Minute
	gatewayAckStaleAfter          = 2 * time.Minute
	gatewayNotReadyReconnectAfter = 3 * time.Minute
	gatewayWatchdogCloseCode      = 4000
)

type gatewayWatchdog struct {
	b           *Bot
	lastEventNs atomic.Int64
	restarting  atomic.Bool
}

// StartGatewayWatchdog monitors the Discord gateway and forces a reconnect when
// the session stops receiving dispatch events or heartbeat ACKs. A WebSocket
// write can succeed into the kernel buffer even when the gateway connection is
// dead, so presence updates alone do not prove the session is healthy.
func (b *Bot) StartGatewayWatchdog() {
	if b == nil || b.Session == nil {
		return
	}

	w := &gatewayWatchdog{b: b}
	w.lastEventNs.Store(time.Now().UnixNano())

	// Fired for every dispatched gateway event, including READY and RESUMED.
	b.Session.AddHandler(func(_ *discordgo.Session, _ *discordgo.Event) {
		w.lastEventNs.Store(time.Now().UnixNano())
	})

	b.StartPeriodicWorker("gateway_watchdog", gatewayWatchdogInterval, w.check)
}

func (w *gatewayWatchdog) check(ctx context.Context) {
	if ctx != nil && ctx.Err() != nil {
		return
	}
	if w.restarting.Load() {
		return
	}

	s := w.b.Session
	if s == nil {
		return
	}

	s.RLock()
	ready := s.DataReady
	lastAck := s.LastHeartbeatAck
	s.RUnlock()

	now := time.Now()
	idleFor := now.Sub(time.Unix(0, w.lastEventNs.Load()))
	ackAge := now.Sub(lastAck)

	reason := ""
	switch {
	case ready && ackAge > gatewayAckStaleAfter:
		reason = fmt.Sprintf("no heartbeat ACK for %s", ackAge.Round(time.Second))
	case ready && idleFor > gatewayIdleReconnectAfter:
		reason = fmt.Sprintf("no gateway events for %s", idleFor.Round(time.Second))
	case !ready && idleFor > gatewayNotReadyReconnectAfter:
		reason = fmt.Sprintf("gateway not ready for %s", idleFor.Round(time.Second))
	}
	if reason == "" {
		return
	}

	w.restart(reason)
}

func (w *gatewayWatchdog) restart(reason string) {
	if !w.restarting.CompareAndSwap(false, true) {
		return
	}

	s := w.b.Session
	if s == nil {
		w.restarting.Store(false)
		return
	}

	logger.Warnf("[SESSION] Gateway watchdog: %s; reconnecting", reason)

	helpers.Spawn(func() {
		defer w.restarting.Store(false)

		// Use a non-1000 close code so Discord keeps the session resumable.
		if err := s.CloseWithCode(gatewayWatchdogCloseCode); err != nil {
			logger.Warnf("[SESSION] Gateway watchdog: failed to close stale connection: %v", err)
		}
		if err := s.Open(); err != nil {
			logger.Warnf("[SESSION] Gateway watchdog: reconnect failed: %v", err)
			return
		}
		w.lastEventNs.Store(time.Now().UnixNano())
		logger.Infof("[SESSION] Gateway watchdog reconnected gateway")
	})
}
