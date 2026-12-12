//go:build darwin && !ios

package app

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	updaternative "github.com/egoist/mygo/plugins/updater/native"
)

// The opt-in test uses the actual AppKit event loop and a disposable in-memory
// configuration, without changing the user's servers or opening SSH sessions.
func TestMain(m *testing.M) {
	if os.Getenv("TUNELY_NATIVE_TRAY_TEST") != "1" {
		os.Exit(m.Run())
	}
	mygo.App.SetName("Tunely tray test")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.Use(updaternative.New(updater.Options{Language: "en", DisableAutomaticChecks: true}))
	code := 1
	mygo.App.WhenReady(func() {
		go func() {
			code = m.Run()
			mygo.App.Quit()
		}()
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}

func TestNativeTrayLifecycle(t *testing.T) {
	if os.Getenv("TUNELY_NATIVE_TRAY_TEST") != "1" {
		t.Skip("set TUNELY_NATIVE_TRAY_TEST=1 in a desktop session")
	}
	a := testApp()
	a.cfg.Servers[0].Auth.Mode = "password"
	var err error
	mygo.RunOnMain(func() {
		err = a.startTray()
		if err == nil {
			a.createMainWindow()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var failure string
	mygo.RunOnMain(func() {
		if a.window.IsVisible() || a.tray == nil || mygo.App.ActivationPolicy() != mygo.ActivationPolicyAccessory {
			failure = "startup must be hidden with a menu bar entry and accessory activation policy"
			return
		}
		menu := a.trayMenu
		speed := menu.ItemByID("show-speed")
		speed.SetChecked(true)
		speed.Click(speed, nil)
		if a.trayDisplay != "0KB/s\n0KB/s" || a.window.IsVisible() || a.trayMenu != menu {
			failure = "speed toggle must update the native icon without opening the window or replacing the menu"
			return
		}
		speed.SetChecked(false)
		speed.Click(speed, nil)
		if a.trayDisplay != "" {
			failure = "turning speed off must restore the logo"
			return
		}
		applicationMenu := mygo.App.Menu()
		menu.ItemByID("open").Click(nil, nil)
		if !a.window.IsVisible() || mygo.App.ActivationPolicy() != mygo.ActivationPolicyRegular {
			failure = "Open must show the main window in regular app mode with its application menu"
			return
		}
		if applicationMenu == nil || mygo.App.Menu() != applicationMenu || len(applicationMenu.Items()) < 3 || applicationMenu.Items()[0].Role != mygo.RoleAppMenu {
			failure = "opening the main window lost its original application menu"
			return
		}
		appItems := applicationMenu.Items()[0].Submenu
		if len(appItems) < 3 || appItems[0].Role != mygo.RoleAbout || appItems[1].ID != "check-updates" || appItems[1].Click == nil || appItems[1].Disabled {
			failure = "application menu must offer Check for Updates directly below About"
			return
		}
		a.window.Close()
		if a.window.IsVisible() || a.closed || a.tray == nil || mygo.App.ActivationPolicy() != mygo.ActivationPolicyAccessory {
			failure = "closing the main window must hide it and keep the app alive"
			return
		}
		server := menu.ItemByID("server:dev")
		server.Click(server, nil)
		if !a.window.IsVisible() || !a.modalOpen || !a.serverDraft.connectAfter || mygo.App.ActivationPolicy() != mygo.ActivationPolicyRegular {
			failure = "clicking a disconnected server must show credentials when needed"
			return
		}
		a.closeDialog()
		a.window.Close()
		// Direct show/hide calls must follow the same policy as the tray action.
		a.window.Show()
		if mygo.App.ActivationPolicy() != mygo.ActivationPolicyRegular {
			failure = "direct window show did not restore the application menu"
			return
		}
		a.window.Hide()
		if mygo.App.ActivationPolicy() != mygo.ActivationPolicyAccessory {
			failure = "direct window hide did not restore tray mode"
			return
		}
		item := menu.ItemByID(forwardMenuID("dev", "db"))
		item.SetChecked(false)
		item.Click(item, nil)
		if a.cfg.Servers[0].Forwards[0].Enabled || a.trayMenu != menu || a.window.IsVisible() {
			failure = "unchecking a forward must disable it without opening the window or replacing the menu"
			return
		}
		item.SetChecked(true)
		item.Click(item, nil)
		if !a.cfg.Servers[0].Forwards[0].Enabled || !a.window.IsVisible() || !a.modalOpen || !a.serverDraft.connectAfter {
			failure = "enabling a password server must open the credential dialog"
			return
		}
		a.window.Close()
		if a.window.IsVisible() || a.closed {
			failure = "closing a credential dialog's main window must keep the app alive"
		}
	})
	if failure != "" {
		t.Fatal(failure)
	}
	// Both menu entries must open the native update window from tray mode
	// without opening the main window or disrupting the running app.
	for _, updateMenu := range []*mygo.Menu{a.trayMenu, mygo.App.Menu()} {
		mygo.RunOnMain(func() {
			item := updateMenu.ItemByID("check-updates")
			item.Click(item, nil)
		})
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		poll := time.NewTicker(20 * time.Millisecond)
		defer poll.Stop()
		var updateWindow *mygo.Window
		for updateWindow == nil {
			select {
			case <-deadline.C:
				t.Fatal("checking for updates did not open the native update window")
			case <-poll.C:
				mygo.RunOnMain(func() {
					for _, win := range mygo.Windows() {
						if win.Title() == "Software Update" && win.IsVisible() {
							updateWindow = win
							break
						}
					}
				})
			}
		}
		mygo.RunOnMain(func() {
			updateWindow.Close()
			if a.window.IsVisible() || a.closed || a.tray == nil {
				failure = "checking for updates disrupted tray mode"
			}
		})
		if failure != "" {
			t.Fatal(failure)
		}
	}
	// TestMain quits through the real OnBeforeQuit/OnClose/OnWillQuit sequence.
	mygo.App.OnQuit(func() {
		if !a.closed || a.tray != nil {
			fmt.Fprintln(os.Stderr, "native tray cleanup did not finish on quit")
			os.Exit(1)
		}
	})
}
