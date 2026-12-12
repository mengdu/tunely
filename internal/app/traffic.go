package app

import (
	"fmt"
	"time"
	"tunely/internal/tunnel"

	"github.com/egoist/mygo/ui"
)

const trafficLightHold = 800 * time.Millisecond
const trafficLightPulse = 120 * time.Millisecond

func trafficBytes(value float64) string {
	units := [...]string{"B", "KiB", "MiB", "GiB", "TiB"}
	unit := 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%.0f %s", value, units[unit])
	}
	return fmt.Sprintf("%.1f %s", value, units[unit])
}

func trafficIndicator(c *ui.Context, name string, state tunnel.RuleState) {
	t := c.Theme()
	age := c.Now().Sub(state.Traffic.LastActivity)
	active := state.State == "Running" && !state.Traffic.LastActivity.IsZero() && age >= 0 && age < trafficLightHold
	color, status := t.TextMuted.Alpha(0.2), "Idle"
	if active {
		status = "Transferring"
		color = t.Success.Alpha(0.25)
		if c.Now().UnixNano()/int64(trafficLightPulse)%2 == 0 {
			color = t.Success
		}
		c.After(min(trafficLightPulse, trafficLightHold-age))
	}
	stats := state.Traffic
	tip := fmt.Sprintf("%s · current SSH session\n↑ Sent: %s · %s/s\n↓ Received: %s · %s/s\nTotal: %s", status,
		trafficBytes(float64(stats.SentBytes)), trafficBytes(stats.SentPerSecond),
		trafficBytes(float64(stats.ReceivedBytes)), trafficBytes(stats.ReceivedPerSecond),
		trafficBytes(float64(stats.SentBytes)+float64(stats.ReceivedBytes)))
	ui.Box(c).Size(10, 20).Center().Shrink(0).Label("Traffic for " + name).Tooltip(tip).Children(func() {
		ui.Box(c).Size(6, 6).Radius(1).Background(color)
	})
}
