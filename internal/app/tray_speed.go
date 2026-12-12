package app

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func trayRate(rate float64) string {
	if math.IsNaN(rate) || math.IsInf(rate, 0) || rate < 0 {
		rate = 0
	}
	units := [...]string{"KB/s", "MB/s", "GB/s", "TB/s", "PB/s", "EB/s"}
	rate /= 1024
	u := 0
	for rate >= 999.5 && u < len(units)-1 {
		rate /= 1024
		u++
	}
	if rate < 0.1 || rate >= 100 {
		return fmt.Sprintf("%.0f%s", rate, units[u])
	}
	return fmt.Sprintf("%.1f%s", rate, units[u])
}

// Only count currently configured, enabled, running forwards. Snapshots can
// still contain a retired rule while its stop notification is in flight.
func (a *App) traySpeedDisplay() string {
	if !a.cfg.Appearance.ShowTraySpeed {
		return ""
	}
	var up, down float64
	for _, server := range a.cfg.Servers {
		r := a.runtime[server.ID]
		if r == nil || r.snapshot.State != "Connected" {
			continue
		}
		for _, f := range server.Forwards {
			state := r.snapshot.Rules[f.ID]
			if f.Enabled && state.State == "Running" {
				up += state.Traffic.SentPerSecond
				down += state.Traffic.ReceivedPerSecond
			}
		}
	}
	return trayRate(up) + "\n" + trayRate(down)
}

// Draw both lines into the template image: AppKit tints the logo and text
// together for light/dark menu bars and the selected menu item. MyGo preserves
// the image aspect ratio at 18 points tall, so use a 2x canvas for Retina.
// The sans-serif text is drawn at 9 points, with integer pixel baselines.
func trayIcon(display string) ([]byte, error) {
	var buf bytes.Buffer
	if display == "" {
		err := png.Encode(&buf, trayLogo.Image(36, 36, nil))
		return buf.Bytes(), err
	}
	ttf, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(ttf, &opentype.FaceOptions{Size: 18, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	canvas := image.NewRGBA(image.Rect(0, 0, 156, 36))
	draw.Draw(canvas, image.Rect(0, 0, 36, 36), trayLogo.Image(36, 36, nil), image.Point{}, draw.Over)
	d := font.Drawer{Dst: canvas, Src: image.Black, Face: face}
	for i, line := range strings.Split(display, "\n") {
		d.Dot = fixed.P(52, 15+i*18)
		d.DrawString(line)
	}
	err = png.Encode(&buf, canvas)
	return buf.Bytes(), err
}

func (a *App) syncTrayIcon() {
	if a.tray == nil || a.closed || a.quitting {
		return
	}
	display := a.traySpeedDisplay()
	if display == a.trayDisplay {
		return
	}
	icon, err := trayIcon(display)
	if err == nil {
		err = a.tray.SetIcon(icon, true)
	}
	if err != nil {
		a.message = "Could not update menu bar speed: " + err.Error()
		return
	}
	a.trayDisplay = display
}
