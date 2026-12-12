package app

import (
	_ "embed"
	"fmt"
	"tunely/internal/config"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/tray.svg
var trayLogoSVG []byte

var trayLogo = ui.MustParseSVG(trayLogoSVG)

func (a *App) startTray() error {
	display := a.traySpeedDisplay()
	icon, err := trayIcon(display)
	if err != nil {
		return fmt.Errorf("Create menu bar icon: %w", err)
	}
	a.trayMenu = mygo.NewMenu(a.trayItems())
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID: "tunely", Icon: icon, IconIsTemplate: true,
		ToolTip: "Tunely", Menu: a.trayMenu,
	})
	if err != nil {
		return fmt.Errorf("Create menu bar item: %w", err)
	}
	a.tray = tray
	a.trayDisplay = display
	return nil
}

func (a *App) showMainWindow() {
	if a.window == nil || a.closed || a.quitting {
		return
	}
	a.setMainWindowMode(true)
	if a.window.IsMinimized() {
		a.window.Restore()
	}
	a.window.Show()
}

// macOS accessory apps have no application menu. Restore normal app mode
// while the main window is shown, then return to the tray when it is hidden.
func (a *App) setMainWindowMode(visible bool) {
	if a.closed || a.quitting {
		return
	}
	policy := mygo.ActivationPolicyAccessory
	if visible {
		policy = mygo.ActivationPolicyRegular
	}
	if mygo.App.ActivationPolicy() != policy {
		mygo.App.SetActivationPolicy(policy)
	}
}

func forwardMenuID(serverID, forwardID string) string {
	return "forward:" + serverID + "/" + forwardID
}

func (a *App) toggleTrayServer(id string) {
	if a.closed || a.quitting || a.server(id) == nil {
		return
	}
	r := a.runtime[id]
	if r == nil {
		return
	}
	switch r.snapshot.State {
	case "Connected", "Connecting", "Reconnecting":
		a.disconnect(id)
	default:
		a.connect(id)
	}
	if a.window != nil {
		a.window.Invalidate()
	}
}

// Tray callbacks resolve IDs against the current configuration: a menu may
// still be open while a forward is edited or deleted in the main window.
func (a *App) setForwardEnabled(serverID, forwardID string, enabled bool) {
	if a.closed {
		return
	}
	if s := a.server(serverID); s != nil {
		for _, f := range s.Forwards {
			if f.ID == forwardID {
				f.Enabled = enabled
				a.applyForward(serverID, f)
				if a.window != nil {
					a.window.Invalidate()
				}
				return
			}
		}
	}
}

func forwardRoute(f config.Forward) string {
	if f.Type == "dynamic" {
		return f.ListenAddress() + " → SOCKS5"
	}
	return f.ListenAddress() + " → " + f.TargetAddress()
}

// Native keep-open items place the subtitle on the same line as the name.
// Bound their combined length so one long hostname cannot widen the menu.
func trayEllipsis(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	prefix := (limit - 1) * 2 / 3
	suffix := limit - 1 - prefix
	return string(runes[:prefix]) + "…" + string(runes[len(runes)-suffix:])
}

func (a *App) trayItems() []*mygo.MenuItem {
	items := []*mygo.MenuItem{{ID: "open", Label: "Open", Click: func(*mygo.MenuItem, *mygo.Window) {
		a.showMainWindow()
	}}}
	for _, s := range a.cfg.Servers {
		if len(s.Forwards) == 0 {
			continue
		}
		state := "Disconnected"
		if r := a.runtime[s.ID]; r != nil && r.snapshot.State != "" {
			state = r.snapshot.State
		}
		items = append(items, mygo.Separator(), &mygo.MenuItem{
			ID: "server:" + s.ID, Label: trayEllipsis(s.Name, 24) + " · " + state,
			KeepOpen: true, ToolTip: "Click to connect or disconnect",
			Click: func(*mygo.MenuItem, *mygo.Window) { a.toggleTrayServer(s.ID) },
		})
		for _, f := range s.Forwards {
			badge := "OFF"
			if f.Enabled {
				badge = "Waiting"
			}
			if r := a.runtime[s.ID]; r != nil {
				if rule := r.snapshot.Rules[f.ID]; f.Enabled {
					if rule.State == "Running" {
						badge = "ON"
					} else if rule.State == "Failed" {
						badge = "Failed"
					}
				}
			}
			name := trayEllipsis(f.Name, 20)
			route := trayEllipsis(forwardRoute(f), min(36, 46-utf8.RuneCountInString(name)-3))
			items = append(items, &mygo.MenuItem{
				ID: forwardMenuID(s.ID, f.ID), Label: name, Subtitle: route,
				Type: mygo.MenuItemCheckbox, Checked: f.Enabled, KeepOpen: true, Badge: badge,
				Click: func(item *mygo.MenuItem, _ *mygo.Window) {
					a.setForwardEnabled(s.ID, f.ID, item.IsChecked())
				},
			})
		}
	}
	return append(items, mygo.Separator(), &mygo.MenuItem{
		ID: "show-speed", Label: "Show Speed", Type: mygo.MenuItemCheckbox,
		Checked: a.cfg.Appearance.ShowTraySpeed,
		ToolTip: "Combined traffic through Tunely forwards (upload above download)",
		Click: func(item *mygo.MenuItem, _ *mygo.Window) {
			if a.closed || a.quitting {
				return
			}
			a.cfg.Appearance.ShowTraySpeed = item.IsChecked()
			a.save()
		},
	}, a.updateMenuItem(), &mygo.MenuItem{ID: "quit", Label: "Exit", Role: mygo.RoleQuit})
}

// Update existing items in place so checking a forward keeps its menu open.
// Traffic samples update the icon separately without rebuilding an open menu.
func (a *App) syncTrayMenu() {
	if a.trayMenu == nil || a.closed {
		return
	}
	a.syncTrayIcon()
	next := a.trayItems()
	items := a.trayMenu.Items()
	structureChanged := len(items) != len(next)
	if !structureChanged {
		for i, item := range items {
			typ := next[i].Type
			if typ == "" {
				typ = mygo.MenuItemNormal
			}
			if item.ID != next[i].ID || item.Type != typ {
				structureChanged = true
				break
			}
		}
	}
	if structureChanged {
		a.trayMenu = mygo.NewMenu(next)
		if a.tray != nil {
			a.tray.SetMenu(a.trayMenu)
		}
		return
	}
	for i, item := range items {
		n := next[i]
		if item.Label != n.Label {
			item.SetLabel(n.Label)
		}
		if item.Subtitle != n.Subtitle {
			item.SetSubtitle(n.Subtitle)
		}
		if item.Badge != n.Badge {
			item.SetBadge(n.Badge)
		}
		if item.IsChecked() != n.Checked {
			item.SetChecked(n.Checked)
		}
	}
}
