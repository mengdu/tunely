package tunnel

import (
	"io"
	"sync/atomic"
	"time"
)

const trafficUpdateInterval = 200 * time.Millisecond

// TrafficStats counts forwarded payload bytes from this computer's viewpoint,
// excluding SSH framing, keepalives and proxy negotiation.
type TrafficStats struct {
	SentBytes, ReceivedBytes         uint64
	SentPerSecond, ReceivedPerSecond float64
	LastActivity                     time.Time
}

type trafficMeter struct {
	sent, received atomic.Uint64
	lastActivity   atomic.Int64
	// Sampling fields are protected by Session.mu; stream writers only touch
	// atomics and never publish UI updates for individual packets.
	sampledAt                      time.Time
	previousSent, previousReceived uint64
	sentRate, receivedRate         float64
}

func (m *trafficMeter) record(n int, sent bool) {
	if n <= 0 {
		return
	}
	if sent {
		m.sent.Add(uint64(n))
	} else {
		m.received.Add(uint64(n))
	}
	m.lastActivity.Store(time.Now().UnixNano())
}

func (m *trafficMeter) sample(now time.Time, running bool) TrafficStats {
	sent, received := m.sent.Load(), m.received.Load()
	if !running || m.sampledAt.IsZero() {
		m.sentRate, m.receivedRate = 0, 0
		m.previousSent, m.previousReceived, m.sampledAt = sent, received, now
	} else if elapsed := now.Sub(m.sampledAt); elapsed >= trafficUpdateInterval/2 {
		m.sentRate = float64(sent-m.previousSent) / elapsed.Seconds()
		m.receivedRate = float64(received-m.previousReceived) / elapsed.Seconds()
		m.previousSent, m.previousReceived, m.sampledAt = sent, received, now
	}
	stats := TrafficStats{SentBytes: sent, ReceivedBytes: received, SentPerSecond: m.sentRate, ReceivedPerSecond: m.receivedRate}
	if last := m.lastActivity.Load(); last != 0 {
		stats.LastActivity = time.Unix(0, last)
	}
	return stats
}

type trafficWriter struct {
	io.Writer
	meter *trafficMeter
	sent  bool
}

func (w trafficWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.meter.record(n, w.sent)
	return n, err
}
