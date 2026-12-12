package app

import (
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
	"tunely/internal/config"
	"tunely/internal/logger"
	"tunely/internal/tunnel"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type runtimeServer struct {
	cardHandle     ui.Handle
	forwardHandles map[string]*ui.Handle
	retired        *tunnel.Session
	open           bool
	session        *tunnel.Session
	snapshot       tunnel.Snapshot
	creds          tunnel.Credentials
	events         []string
	generation     int
}
type App struct {
	pendingMove   *reorderMove
	cfg           *config.Config
	file          string
	keys          *tunnel.HostKeys
	window        *mygo.Window
	tray          *mygo.Tray
	trayMenu      *mygo.Menu
	trayDisplay   string
	quitting      bool
	runtime       map[string]*runtimeServer
	saveQueue     chan config.Config
	saveDone      chan struct{}
	jobs          sync.WaitGroup
	modalOpen     bool
	modalKind     string
	serverDraft   *serverDraft
	forwardDraft  *forwardDraft
	confirmText   string
	confirmAction func()
	logID         string
	message       string
	closed        bool
}

func getHomeDir(isDev bool) (string, error) {
	var dir string
	if isDev {
		dir = filepath.Join("tmp", ".tunely")
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".tunely")
	}
	return dir, os.MkdirAll(dir, 0700)
}
func (a *App) init(isDev bool) error {
	dir, err := getHomeDir(isDev)
	if err != nil {
		return err
	}
	if err = logger.Init(filepath.Join(dir, "run.log"), isDev); err != nil {
		return err
	}
	a.file = filepath.Join(dir, "config.yml")
	a.cfg, err = config.Load(a.file)
	if err != nil {
		return err
	}
	a.keys = &tunnel.HostKeys{Path: filepath.Join(dir, "known_hosts")}
	a.runtime = map[string]*runtimeServer{}
	for _, s := range a.cfg.Servers {
		a.runtime[s.ID] = &runtimeServer{snapshot: tunnel.Snapshot{State: "Disconnected"}}
	}
	a.saveQueue = make(chan config.Config, 1)
	a.saveDone = make(chan struct{})
	go func() {
		defer close(a.saveDone)
		for cfg := range a.saveQueue {
			if err := config.Save(a.file, &cfg); err != nil {
				a.post(func() { a.message = "Could not save configuration: " + err.Error() })
			}
		}
	}()
	return nil
}
func (a *App) post(fn func()) {
	if a.window != nil {
		a.window.Update(func() {
			if !a.closed {
				fn()
				a.syncTrayMenu()
			}
		})
	}
}
func (a *App) save() {
	a.syncTrayMenu()
	if a.saveQueue == nil {
		return
	}
	cfg := *a.cfg
	cfg.SchemaVersion = 1
	cfg.Servers = slices.Clone(a.cfg.Servers)
	for i := range cfg.Servers {
		cfg.Servers[i].Forwards = slices.Clone(cfg.Servers[i].Forwards)
	}
	select {
	case a.saveQueue <- cfg:
	default:
		select {
		case <-a.saveQueue:
		default:
		}
		a.saveQueue <- cfg
	}
}
func (a *App) server(id string) *config.Server {
	for i := range a.cfg.Servers {
		if a.cfg.Servers[i].ID == id {
			return &a.cfg.Servers[i]
		}
	}
	return nil
}
func (a *App) disconnect(id string) {
	r := a.runtime[id]
	if r == nil {
		return
	}
	r.generation++
	if r.session != nil {
		r.session.Stop()
		r.retired = r.session
		r.session = nil
	}
	r.snapshot = tunnel.Snapshot{State: "Disconnected"}
	a.syncTrayMenu()
}
func (a *App) connect(id string) {
	s := a.server(id)
	r := a.runtime[id]
	if s == nil || r == nil {
		return
	}
	needProxyPassword := s.SSH.SOCKS5Username != "" && r.creds.SOCKS5Password == ""
	if s.Auth.Mode != "key" && r.creds.Password == "" || needProxyPassword {
		a.editServer(s)
		a.serverDraft.connectAfter = true
		if needProxyPassword {
			a.serverDraft.advancedOpen = true
			a.serverDraft.error = "Enter the SOCKS5 proxy password for this session."
		}
		a.showMainWindow()
		return
	}
	a.disconnect(id)
	previous := r.retired
	generation := r.generation
	r.snapshot = tunnel.Snapshot{State: "Connecting"}
	r.session = tunnel.NewSession(*s, r.creds, a.keys.Check, func(snap tunnel.Snapshot) {
		a.post(func() {
			if a.runtime[id] != r || r.generation != generation {
				return
			}
			r.snapshot = snap
			if snap.Host != nil || snap.State == "Failed" {
				r.open = true
				a.showMainWindow()
			}
			if snap.Event != "" {
				r.events = append(r.events, time.Now().Format("15:04:05")+"  "+snap.Event)
				if len(r.events) > 150 {
					r.events = r.events[len(r.events)-150:]
				}
			}
		})
	})
	a.syncTrayMenu()
	session := r.session
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		if previous != nil {
			<-previous.Done()
		}
		session.Start()
		<-session.Done()
	}()
}
func (a *App) applyForward(serverID string, f config.Forward) {
	s := a.server(serverID)
	if s == nil {
		return
	}
	found := false
	for i := range s.Forwards {
		if s.Forwards[i].ID == f.ID {
			s.Forwards[i] = f
			found = true
			break
		}
	}
	if !found {
		s.Forwards = append(s.Forwards, f)
	}
	a.save()
	r := a.runtime[serverID]
	if r.session != nil && (r.snapshot.State == "Connected" || r.snapshot.State == "Connecting" || r.snapshot.State == "Reconnecting") {
		r.session.SetForward(f)
	} else if f.Enabled {
		a.connect(serverID)
	}
}

func (a *App) closeDialog() {
	if a.serverDraft != nil && a.serverDraft.cancel != nil {
		a.serverDraft.cancel()
	}
	a.modalOpen = false
}
func (a *App) confirm(text string, action func()) {
	a.closeDialog()
	a.modalKind = "confirm"
	a.confirmText = text
	a.confirmAction = action
	a.modalOpen = true
}
func (a *App) setTheme(mode string) {
	a.cfg.Appearance.Appearance = mode
	a.save()
	if a.window != nil {
		mygo.Theme.SetSource(mygo.ThemeSource(mode))
	}
}

const mainWidth, mainHeight = 520, 560

func mainWindowOptions(content mygo.Content) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title: "Tunely", Width: mainWidth, Height: mainHeight,
		MinWidth: mainWidth, MaxWidth: mainWidth, MinHeight: mainHeight, MaxHeight: mainHeight,
		DisableResize: true, DisableMaximize: true, DisableFullScreen: true,
		Hidden: true, SkipTaskbar: true,
		TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 36,
		TrafficLightPosition: &mygo.Point{X: 12, Y: 11},
		StateKey:             "main-compact", Content: content,
	}
}

func (a *App) Start() error {
	if err := a.init(mygo.IsDev()); err != nil {
		return err
	}
	mode := a.cfg.Appearance.Appearance
	if mode == "" {
		mode = "system"
	}
	mygo.Theme.SetSource(mygo.ThemeSource(mode))
	if err := a.startTray(); err != nil {
		a.Shutdown()
		return err
	}
	a.createMainWindow()
	return nil
}

func (a *App) createMainWindow() {
	a.setApplicationMenu()
	a.window = mygo.NewWindow(mainWindowOptions(ui.View(a.view)))
	a.window.OnShow(func() { a.setMainWindowMode(true) })
	a.window.OnHide(func() { a.setMainWindowMode(false) })
	a.window.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			a.window.Hide()
		}
	})
	a.window.OnClosed(a.Shutdown)
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { a.quitting = true })
	mygo.App.OnQuitCanceled(func() { a.quitting = false })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { a.Shutdown() })
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows && !a.quitting {
			a.showMainWindow()
		}
	})
}

func (a *App) Shutdown() {
	if a.closed {
		return
	}
	a.closed = true
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
	a.trayMenu = nil
	a.closeDialog()
	for id := range a.runtime {
		a.disconnect(id)
	}
	if a.saveQueue != nil {
		close(a.saveQueue)
	}
}

// shutdown is useful in tests and when the application loop exits.
func (a *App) Wait() {
	a.jobs.Wait()
	if a.saveDone != nil {
		<-a.saveDone
	}
}
