package app

import (
	"slices"
	"strings"
	"testing"
	"tunely/internal/config"
	"tunely/internal/tunnel"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

func chooseTrayItem(t *testing.T, item *mygo.MenuItem) {
	t.Helper()
	if item == nil || item.Click == nil {
		t.Fatal("missing tray action")
	}
	// Native checkbox menus toggle their value before invoking Click.
	if item.Type == mygo.MenuItemCheckbox {
		item.SetChecked(!item.IsChecked())
	}
	item.Click(item, nil)
}

func TestTrayGroupsForwardsAndTracksState(t *testing.T) {
	a := testApp()
	s := &a.cfg.Servers[0]
	s.Forwards[1].TargetHost = "lolrxjrawz.ap-southeast-1.aws.clickhouse.cloud"
	s.Forwards = append(s.Forwards, config.Forward{ID: "socks", Name: "Browser proxy", Type: "dynamic", ListenHost: "127.0.0.1", ListenPort: 1080})
	a.cfg.Servers = append(a.cfg.Servers, config.Server{ID: "empty", Name: "Other server", Host: "other", Port: 22, Username: "user"})
	a.runtime["dev"].snapshot = tunnel.Snapshot{State: "Connected", Rules: map[string]tunnel.RuleState{"db": {State: "Running"}}}
	a.trayMenu = mygo.NewMenu(a.trayItems())
	menu := a.trayMenu
	items := menu.Items()
	if items[0].ID != "open" || items[0].Label != "Open" || items[len(items)-1].Role != mygo.RoleQuit || items[len(items)-1].Label != "Exit" {
		t.Fatal("menu has no open/quit entry")
	}
	updates := menu.ItemByID("check-updates")
	if updates == nil || updates.Label != "Check for Updates…" || updates.Click == nil || updates.Disabled {
		t.Fatal("menu has no enabled update check")
	}
	var groupOrder []string
	for _, item := range items {
		if strings.HasPrefix(item.ID, "server:") || strings.HasPrefix(item.ID, "forward:") {
			groupOrder = append(groupOrder, item.ID)
		}
	}
	if !slices.Equal(groupOrder, []string{"server:dev", "forward:dev/db", "forward:dev/web", "forward:dev/socks"}) {
		t.Fatalf("forwards are not grouped in the configured order: %v", groupOrder)
	}
	if header := menu.ItemByID("server:dev"); header.Disabled || header.Click == nil || !header.KeepOpen || header.Label != "Development bastion · Connected" || header.Subtitle != "" {
		t.Fatal("server entry must be actionable and show its connection status after its name without account/address details")
	}
	db := menu.ItemByID(forwardMenuID("dev", "db"))
	if db.Type != mygo.MenuItemCheckbox || !db.IsChecked() || !db.KeepOpen || db.Badge != "ON" {
		t.Fatalf("running forward is not a checked, persistent menu item: %+v", db)
	}
	if socks := menu.ItemByID(forwardMenuID("dev", "socks")); socks.IsChecked() || socks.Subtitle != "127.0.0.1:1080 → SOCKS5" {
		t.Fatalf("wrong dynamic forward menu item: %+v", socks)
	}
	if menu.ItemByID("server:empty") != nil || menu.ItemByID("empty:empty") != nil {
		t.Fatal("server without forwards remains in the menu")
	}
	web := menu.ItemByID(forwardMenuID("dev", "web"))
	if !strings.Contains(web.Subtitle, "…") || !strings.HasSuffix(web.Subtitle, ":3000") || !utf8.ValidString(web.Subtitle) || utf8.RuneCountInString(web.Label+" — "+web.Subtitle) > 46 {
		t.Fatalf("long forwarding route was not shortened to fit the menu: %s — %s", web.Label, web.Subtitle)
	}
	// Traffic updates must not replace the menu underneath an open popup.
	a.runtime["dev"].snapshot.Rules["db"] = tunnel.RuleState{State: "Running", Traffic: tunnel.TrafficStats{SentBytes: 1024}}
	a.syncTrayMenu()
	if a.trayMenu != menu || menu.ItemByID(db.ID) != db || menu.ItemByID("check-updates") != updates {
		t.Fatal("traffic update rebuilt the menu")
	}
	a.cfg.Servers[0].Forwards[0].Enabled = false
	a.runtime["dev"].snapshot.Rules["db"] = tunnel.RuleState{State: "Off"}
	a.save() // Changes from the main window must update the same menu item.
	if a.trayMenu != menu || db.IsChecked() || db.Badge != "OFF" {
		t.Fatal("main-window changes did not update the existing tray item")
	}
	a.cfg.Servers[0].Forwards = slices.Delete(a.cfg.Servers[0].Forwards, 0, 1)
	a.save()
	if a.trayMenu.ItemByID(db.ID) != nil {
		t.Fatal("deleted forward remains in the menu")
	}
	a.cfg.Servers[0].Forwards = nil
	a.save()
	if items := a.trayMenu.Items(); len(items) != 5 || items[0].Label != "Open" || items[2].ID != "show-speed" || items[3].ID != "check-updates" || items[4].Label != "Exit" {
		t.Fatal("a menu without forwards should show Open, the speed preference, Check for Updates and Exit")
	}
}

func TestTrayToggleUsesCurrentForwardAndRequestsCredentials(t *testing.T) {
	a := testApp()
	a.cfg.Servers[0].Auth.Mode = "password"
	a.trayMenu = mygo.NewMenu(a.trayItems())
	menu := a.trayMenu
	db := menu.ItemByID(forwardMenuID("dev", "db"))
	chooseTrayItem(t, db)
	if a.cfg.Servers[0].Forwards[0].Enabled || a.trayMenu != menu || db.IsChecked() {
		t.Fatal("unchecking did not disable the forward in place")
	}
	a.cfg.Servers[0].Forwards[0].Name = "Updated database"
	a.cfg.Servers[0].Forwards[0].TargetHost = "new.internal"
	a.save()
	chooseTrayItem(t, db)
	f := a.cfg.Servers[0].Forwards[0]
	if !f.Enabled || f.Name != "Updated database" || f.TargetHost != "new.internal" {
		t.Fatal("tray action overwrote the edited forward with its old configuration")
	}
	if !a.modalOpen || a.serverDraft == nil || !a.serverDraft.connectAfter {
		t.Fatal("enabling a disconnected password server did not request credentials")
	}
	a.closeDialog()
	a.cfg.Servers[0].Forwards = nil
	a.save()
	chooseTrayItem(t, db) // An obsolete callback must not recreate a deleted rule.
	if len(a.cfg.Servers[0].Forwards) != 0 {
		t.Fatal("stale menu action recreated a deleted forward")
	}
}

func TestTrayServerConnectDisconnectAndStaleActions(t *testing.T) {
	a := testApp()
	a.cfg.Servers[0].Auth.Mode = "password"
	a.trayMenu = mygo.NewMenu(a.trayItems())
	menu := a.trayMenu
	header := menu.ItemByID("server:dev")
	chooseTrayItem(t, header)
	if !a.modalOpen || a.serverDraft == nil || !a.serverDraft.connectAfter {
		t.Fatal("clicking a disconnected server did not request credentials for connection")
	}
	a.closeDialog()
	for _, state := range []string{"Connected", "Connecting", "Reconnecting"} {
		a.runtime["dev"].snapshot.State = state
		a.syncTrayMenu()
		chooseTrayItem(t, header)
		if a.runtime["dev"].snapshot.State != "Disconnected" || a.trayMenu != menu || !strings.HasSuffix(header.Label, "Disconnected") {
			t.Fatalf("server click did not disconnect/cancel %s in place", state)
		}
		if !a.cfg.Servers[0].Forwards[0].Enabled || a.cfg.Servers[0].Forwards[1].Enabled {
			t.Fatal("disconnecting from the menu changed forward preferences")
		}
	}
	a.cfg.Servers = nil
	a.save()
	chooseTrayItem(t, header)
	if a.modalOpen {
		t.Fatal("an obsolete server menu action opened a dialog after deletion")
	}
}
