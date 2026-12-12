package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"tunely/internal/config"
	"tunely/internal/tunnel"

	"github.com/egoist/mygo"
)

func TestTraySpeedPreferenceAndAggregation(t *testing.T) {
	a := testApp()
	a.trayMenu = mygo.NewMenu(a.trayItems())
	menu := a.trayMenu
	if a.traySpeedDisplay() != "" {
		t.Fatal("speed should be hidden by default")
	}
	chooseTrayItem(t, menu.ItemByID("show-speed"))
	if !a.cfg.Appearance.ShowTraySpeed || a.traySpeedDisplay() != "0KB/s\n0KB/s" || a.trayMenu != menu {
		t.Fatal("enabling speed should show idle rates and preserve the menu")
	}
	running := tunnel.RuleState{State: "Running", Traffic: tunnel.TrafficStats{SentPerSecond: 1024, ReceivedPerSecond: 2048}}
	a.runtime["dev"].snapshot = tunnel.Snapshot{State: "Connected", Rules: map[string]tunnel.RuleState{"db": running, "web": running, "deleted": running}}
	a.cfg.Servers = append(a.cfg.Servers, config.Server{ID: "second", Forwards: []config.Forward{{ID: "other", Enabled: true}}})
	a.runtime["second"] = &runtimeServer{snapshot: tunnel.Snapshot{State: "Connected", Rules: map[string]tunnel.RuleState{"other": running}}}
	if got := a.traySpeedDisplay(); got != "2.0KB/s\n4.0KB/s" {
		t.Fatalf("wrong combined rates (including disabled or deleted rules?): %s", got)
	}
	a.disconnect("second")
	a.runtime["dev"].snapshot.State = "Reconnecting"
	if got := a.traySpeedDisplay(); got != "0KB/s\n0KB/s" {
		t.Fatalf("stale rates remain after disconnect: %s", got)
	}
	chooseTrayItem(t, menu.ItemByID("show-speed"))
	if a.cfg.Appearance.ShowTraySpeed || a.traySpeedDisplay() != "" {
		t.Fatal("turning the preference off did not clear the rates")
	}
}

func TestTraySpeedImages(t *testing.T) {
	for name, display := range map[string]string{"logo": "", "idle": "0KB/s\n0KB/s", "busy": "99.9MB/s\n999GB/s"} {
		data, err := trayIcon(display)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dy() != 36 || (display != "" && img.Bounds().Dx() != 156) {
			t.Fatalf("unexpected template dimensions: %v", img.Bounds())
		}
		if dir := os.Getenv("TUNELY_SNAPSHOT_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "tray-speed-"+name+".png"), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
