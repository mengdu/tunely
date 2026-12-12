package app

import (
	"github.com/egoist/mygo/ui"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"tunely/internal/config"
	"tunely/internal/tunnel"
)

func testApp() *App {
	s := config.Server{ID: "dev", Name: "Development bastion", Host: "47.84.28.102", Port: 22, Username: "deploy", Auth: config.Auth{Mode: "key", PrivateKeyPath: "~/.ssh/id_ed25519"}, Forwards: []config.Forward{{ID: "db", Name: "PostgreSQL", Type: "local", ListenHost: "127.0.0.1", ListenPort: 15432, TargetHost: "db.internal", TargetPort: 5432, Enabled: true}, {ID: "web", Name: "Local web preview", Type: "remote", ListenHost: "127.0.0.1", ListenPort: 8080, TargetHost: "127.0.0.1", TargetPort: 3000}}}
	return &App{cfg: &config.Config{SchemaVersion: 1, Servers: []config.Server{s}}, runtime: map[string]*runtimeServer{"dev": {open: true, snapshot: tunnel.Snapshot{State: "Disconnected"}}}}
}
func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
}
func capture(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("TUNELY_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
func TestNativeDialogsAndThemes(t *testing.T) {
	a := testApp()
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	tt.SetTitleBar(ui.TitleBar{Height: 36, Left: 78, Bottom: 36})
	tt.Frame()
	capture(t, tt, "native-light")
	if os.Getenv("TUNELY_SNAPSHOT_DIR") != "" {
		tt.SetScale(2)
		tt.Frame()
		capture(t, tt, "native-light-retina")
		tt.SetScale(1)
		tt.Frame()
	}
	click(t, tt, "Theme: system")
	click(t, tt, "Dark")
	if a.cfg.Appearance.Appearance != "dark" {
		t.Fatal("theme not changed")
	}
	tt.Frame()
	capture(t, tt, "native-dark")
	click(t, tt, "Theme: dark")
	click(t, tt, "System")
	if a.cfg.Appearance.Appearance != "system" {
		t.Fatal("system theme not selected")
	}
	tt.SetDark(true)
	tt.Frame()
	capture(t, tt, "native-system-dark")
	click(t, tt, "Add server")
	tt.Frame()
	capture(t, tt, "native-add-server")
	if _, ok := tt.Find("Test connection"); !ok {
		t.Fatal("missing test button")
	}
	click(t, tt, "Server name")
	tt.Type("New server")
	tt.Frame()
	if a.serverDraft.server.Name != "New server" {
		t.Fatal("text input did not survive rebuild")
	}
	// Escape dismisses a dialog and a fresh form must not inherit stale widget state.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.modalOpen {
		t.Fatal("Escape did not dismiss")
	}
	click(t, tt, "Add server")
	tt.Frame()
	if a.serverDraft.server.Name != "" {
		t.Fatal("new form retained old draft")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, "Edit")
	tt.Frame()
	capture(t, tt, "native-edit-server")
	if _, ok := tt.Find("Delete server…"); ok {
		t.Fatal("delete server remains in edit dialog")
	}
	click(t, tt, "Cancel")
	tt.Frame()
	click(t, tt, "Delete server Development bastion")
	tt.Frame()
	click(t, tt, "Cancel")
	tt.Frame()
	if len(a.cfg.Servers) != 1 {
		t.Fatal("cancel deleted server")
	}
	click(t, tt, "Add forward")
	tt.Frame()
	capture(t, tt, "native-add-forward")
	click(t, tt, "Forward name")
	tt.Type("Debug")
	tt.Frame()
	if a.forwardDraft.forward.Name != "Debug" {
		t.Fatal("forward name lost")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click(t, tt, "Toggle Development bastion")
	tt.Frame()
	click(t, tt, "Toggle Development bastion")
	tt.Frame()
	tt.Frame()
}
func TestNativeCompactWindow(t *testing.T) {
	a := testApp()
	a.cfg.Appearance.Appearance = "light"
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	tt.Frame()
	capture(t, tt, "native-compact")
	click(t, tt, "Add server")
	tt.Frame()
	capture(t, tt, "native-compact-dialog")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
}

func TestForwardTrafficIndicator(t *testing.T) {
	a := testApp()
	r := a.runtime["dev"]
	r.snapshot = tunnel.Snapshot{State: "Connected", Rules: map[string]tunnel.RuleState{"db": {State: "Running"}, "web": {State: "Off", Traffic: tunnel.TrafficStats{SentBytes: 4096, ReceivedBytes: 1024}}}}
	var now time.Time
	tt := ui.NewTester(func(c *ui.Context) { now = c.Now(); a.view(c) }, mainWidth, mainHeight)
	tt.Frame()
	rect, ok := tt.Find("Traffic for PostgreSQL")
	if !ok {
		t.Fatal("missing traffic indicator")
	}
	x, y := int(rect.X+rect.W/2), int(rect.Y+rect.H/2)
	idle := tt.Image().RGBAAt(x, y)
	serverRect, ok := tt.Find("Traffic for server Development bastion")
	if !ok || serverRect.Y >= rect.Y {
		t.Fatal("missing traffic indicator in server header")
	}
	sx, sy := int(serverRect.X+serverRect.W/2), int(serverRect.Y+serverRect.H/2)
	serverIdle := tt.Image().RGBAAt(sx, sy)
	r.snapshot.Rules["db"] = tunnel.RuleState{State: "Running", Traffic: tunnel.TrafficStats{SentBytes: 1024, ReceivedBytes: 2048, SentPerSecond: 1024, ReceivedPerSecond: 512, LastActivity: now}}
	tt.Frame()
	if !tt.HasText("8.0 KiB") {
		t.Fatal("server total did not sum sent and received bytes from all forwards")
	}
	first := tt.Image().RGBAAt(x, y)
	if first == idle {
		t.Fatal("traffic did not light the indicator")
	}
	serverFirst := tt.Image().RGBAAt(sx, sy)
	if serverFirst == serverIdle {
		t.Fatal("forward traffic did not light the server indicator")
	}
	capture(t, tt, "native-traffic-active")
	info, ok := tt.Access("Traffic for PostgreSQL")
	if !ok || !strings.Contains(info.Description, "1.0 KiB") || !strings.Contains(info.Description, "2.0 KiB") || !strings.Contains(info.Description, "3.0 KiB") || !strings.Contains(info.Description, "/s") {
		t.Fatalf("traffic details missing from tooltip: %+v", info)
	}
	tt.Advance(trafficLightPulse)
	tt.Frame()
	if tt.Image().RGBAAt(x, y) == first {
		t.Fatal("active traffic light did not blink")
	}
	if tt.Image().RGBAAt(sx, sy) == serverFirst {
		t.Fatal("server traffic light did not blink")
	}
	capture(t, tt, "native-traffic-pulse")
	tt.Move(float32(x), float32(y))
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	capture(t, tt, "native-traffic-tooltip")
	tt.Move(mainWidth-5, 20)
	tt.Advance(trafficLightHold)
	tt.Frame()
	if tt.Image().RGBAAt(x, y) != idle {
		t.Fatal("idle light did not stop blinking")
	}
	if tt.Image().RGBAAt(sx, sy) != serverIdle {
		t.Fatal("idle server light did not stop blinking")
	}
	info, _ = tt.Access("Traffic for PostgreSQL")
	if !strings.Contains(info.Description, "Idle") || !strings.Contains(info.Description, "3.0 KiB") {
		t.Fatal("idle indicator lost totals or stayed active")
	}
	state := r.snapshot.Rules["db"]
	state.State, state.Traffic.LastActivity = "Off", now
	r.snapshot.Rules["db"] = state
	tt.Frame()
	if tt.Image().RGBAAt(x, y) != idle {
		t.Fatal("disabled forward flashed its activity light")
	}
	if tt.Image().RGBAAt(sx, sy) != serverIdle {
		t.Fatal("disabled forward flashed the server activity light")
	}
	click(t, tt, "Toggle Development bastion")
	tt.Frame()
	if !tt.HasText("8.0 KiB") {
		t.Fatal("collapsed server lost its traffic total")
	}
	capture(t, tt, "native-server-traffic-total")
	state = r.snapshot.Rules["web"]
	state.State, state.Traffic.LastActivity = "Running", now
	r.snapshot.Rules["web"] = state
	tt.Frame()
	if tt.Image().RGBAAt(sx, sy) == serverIdle {
		t.Fatal("collapsed server did not show another forward's activity")
	}
	capture(t, tt, "native-server-traffic-active")
	serverFirst = tt.Image().RGBAAt(sx, sy)
	tt.Advance(trafficLightPulse)
	tt.Frame()
	if tt.Image().RGBAAt(sx, sy) == serverFirst {
		t.Fatal("collapsed server traffic light did not blink")
	}
	r.snapshot.State = "Disconnected"
	tt.Frame()
	serverRect, ok = tt.Find("Traffic for server Development bastion")
	if !ok {
		t.Fatal("disconnected server lost its activity indicator")
	}
	sx, sy = int(serverRect.X+serverRect.W/2), int(serverRect.Y+serverRect.H/2)
	if tt.Image().RGBAAt(sx, sy) != serverIdle {
		t.Fatal("disconnected server flashed its activity light")
	}
}

func TestAdvancedSSHSettings(t *testing.T) {
	a := testApp()
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	a.editServer(a.server("dev"))
	tt.Frame()
	click(t, tt, "Advanced SSH settings")
	tt.Frame()
	// Scroll the advanced fields into view while the action bar stays visible.
	tt.Scroll(260, 400, 0, 260)
	tt.Frame()
	capture(t, tt, "native-advanced-ssh")
	field, ok := tt.AccessByRole(ui.RoleTextField, "ServerAliveInterval (s)")
	if !ok {
		t.Fatal("missing keepalive input")
	}
	tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("0")
	tt.Frame()
	field, ok = tt.AccessByRole(ui.RoleTextField, "SOCKS5 proxy")
	if !ok {
		t.Fatal("missing proxy input")
	}
	tt.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	tt.Type(" 127.0.0.1:7890 ")
	tt.Frame()
	click(t, tt, "ExitOnForwardFailure")
	click(t, tt, "Advanced SSH settings")
	tt.Frame()
	click(t, tt, "Advanced SSH settings")
	tt.Frame()
	if a.serverDraft.aliveInterval != "0" || !a.serverDraft.server.SSH.ExitOnForwardFailure {
		t.Fatalf("advanced settings lost after collapse and rebuild: interval=%q, exit=%v", a.serverDraft.aliveInterval, a.serverDraft.server.SSH.ExitOnForwardFailure)
	}
	click(t, tt, "Save server")
	tt.Frame()
	if a.modalOpen {
		t.Fatalf("advanced settings were not saved: %s", a.serverDraft.error)
	}
	s := a.server("dev")
	if s.SSH.AliveInterval() != 0 || !s.SSH.ExitOnForwardFailure || s.SSH.SOCKS5Address != "127.0.0.1:7890" {
		t.Fatalf("wrong SSH settings: %+v", s.SSH)
	}
	a.editServer(s)
	tt.Frame()
	if a.serverDraft.aliveInterval != "0" || a.serverDraft.aliveCount != "3" || a.serverDraft.timeout != "10" {
		t.Fatal("saved SSH settings were not restored")
	}
	if a.serverDraft.server.SSH.SOCKS5Address != "127.0.0.1:7890" {
		t.Fatal("saved SOCKS5 address was not restored")
	}
	a.serverDraft.aliveCount = "invalid"
	click(t, tt, "Save server")
	tt.Frame()
	if !a.modalOpen || !a.serverDraft.advancedOpen || !strings.Contains(a.serverDraft.error, "ServerAliveCountMax") {
		t.Fatal("invalid advanced settings were accepted")
	}
}

func TestSOCKS5PasswordSession(t *testing.T) {
	a := testApp()
	a.saveQueue = make(chan config.Config, 1)
	a.editServer(a.server("dev"))
	a.serverDraft.socks5 = "admin:123456@127.0.0.1:7890"
	a.saveServer(a.serverDraft)
	if a.modalOpen {
		t.Fatalf("authenticated SOCKS5 address was not saved: %s", a.serverDraft.error)
	}
	s := a.server("dev")
	if s.SSH.SOCKS5Address != "127.0.0.1:7890" || s.SSH.SOCKS5Username != "admin" || a.runtime["dev"].creds.SOCKS5Password != "123456" {
		t.Fatal("proxy endpoint and credentials were not separated")
	}
	saved := <-a.saveQueue
	file := filepath.Join(t.TempDir(), "config.yml")
	if err := config.Save(file, &saved); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "123456") {
		t.Fatal("proxy password was persisted")
	}
	a.editServer(s)
	if a.serverDraft.socks5 != "admin:123456@127.0.0.1:7890" {
		t.Fatal("session proxy password lost on edit")
	}
	a.closeDialog()
	// Restarted apps restore the endpoint and username, and request the secret.
	a.runtime["dev"].creds = tunnel.Credentials{}
	a.connect("dev")
	if !a.modalOpen || !a.serverDraft.advancedOpen || !a.serverDraft.connectAfter || a.serverDraft.socks5 != "admin:@127.0.0.1:7890" {
		t.Fatal("connect did not request the proxy password after restart")
	}
	if a.runtime["dev"].session != nil {
		t.Fatal("connection started without proxy credentials")
	}
	// Replacing an authenticated proxy with a plain address clears its secret.
	a.serverDraft.connectAfter = false
	a.serverDraft.socks5 = "localhost:1080"
	a.saveServer(a.serverDraft)
	if a.modalOpen || a.server("dev").SSH.SOCKS5Username != "" || a.runtime["dev"].creds.SOCKS5Password != "" {
		t.Fatal("removed proxy authentication retained its credentials")
	}
}

func TestNativeSaveAndDelete(t *testing.T) {
	a := testApp()
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	tt.Frame()
	click(t, tt, "Add server")
	tt.Frame()
	click(t, tt, "Test connection")
	tt.Frame()
	if a.serverDraft.error == "" {
		t.Fatal("test accepted an empty form")
	}
	d := a.serverDraft
	d.server.Name = "New server"
	d.server.Host = "localhost"
	d.server.Username = "deploy"
	d.server.Auth.PrivateKeyPath = "~/.ssh/id_ed25519"
	tt.Frame()
	click(t, tt, "Save server")
	tt.Frame()
	if len(a.cfg.Servers) != 2 {
		t.Fatal("server not saved")
	}
	id := a.cfg.Servers[1].ID
	a.editForward(id, nil)
	tt.Frame()
	f := a.forwardDraft
	f.forward.Name = "Saved forward"
	f.listenAddress = "127.0.0.1:8080"
	f.targetAddress = "127.0.0.1:3000"
	tt.Frame()
	click(t, tt, "Save forward")
	tt.Frame()
	if len(a.server(id).Forwards) != 1 {
		t.Fatal("forward not saved")
	}
	a.editForward(id, &a.server(id).Forwards[0])
	tt.Frame()
	click(t, tt, "Delete forward…")
	tt.Frame()
	click(t, tt, "Delete")
	tt.Frame()
	if len(a.server(id).Forwards) != 0 {
		t.Fatal("forward not deleted")
	}
	click(t, tt, "Delete server New server")
	tt.Frame()
	click(t, tt, "Delete")
	tt.Frame()
	if len(a.cfg.Servers) != 1 {
		t.Fatal("server not deleted")
	}
}

func TestCombinedEndpointEditor(t *testing.T) {
	a := testApp()
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	a.editForward("dev", nil)
	tt.Frame()
	click(t, tt, "Forward name")
	tt.Type("IPv6 database")
	tt.Key(0, ui.KeyTab) // Direction
	tt.Key(0, ui.KeyTab) // Listener
	tt.Type("[::1]:15432")
	tt.Key(0, ui.KeyTab) // Target
	tt.Type("db.internal:5432")
	click(t, tt, "Forward direction")
	click(t, tt, "Remote Forward")
	tt.Frame()
	if a.forwardDraft.listenAddress != "[::1]:15432" {
		t.Fatalf("direction change lost address: %q / %q", a.forwardDraft.listenAddress, a.forwardDraft.targetAddress)
	}
	click(t, tt, "Save forward")
	tt.Frame()
	f := a.server("dev").Forwards[2]
	if f.Type != "remote" || f.ListenHost != "::1" || f.ListenPort != 15432 || f.TargetHost != "db.internal" || f.TargetPort != 5432 {
		t.Fatalf("wrong endpoints: %+v", f)
	}
	a.editForward("dev", &f)
	tt.Frame()
	if a.forwardDraft.listenAddress != "[::1]:15432" {
		t.Fatal("existing IPv6 address not formatted correctly")
	}
	a.forwardDraft.listenAddress = "127.0.0.1"
	tt.Frame()
	click(t, tt, "Save forward")
	tt.Frame()
	if !a.modalOpen || a.forwardDraft.error == "" {
		t.Fatal("invalid endpoint was saved")
	}
	a.forwardDraft.listenAddress = "[::1]:15432"
	a.forwardDraft.error = ""
	tt.Frame()
	capture(t, tt, "native-edit-forward")
}

func TestDynamicForwardEditor(t *testing.T) {
	a := testApp()
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	a.editForward("dev", nil)
	a.forwardDraft.forward.Name = "SOCKS5 proxy"
	a.forwardDraft.listenAddress = "127.0.0.1:1080"
	a.forwardDraft.targetAddress = "db.internal:5432"
	tt.Frame()
	click(t, tt, "Forward direction")
	click(t, tt, dynamicForwardLabel)
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleTextField, "Remote target address"); ok {
		t.Fatal("dynamic forward still requires a fixed target")
	}
	if _, ok := tt.AccessByRole(ui.RoleTextField, "SOCKS5 listen address"); !ok {
		t.Fatal("dynamic listener input is missing")
	}
	capture(t, tt, "native-dynamic-forward")
	// Switching modes preserves drafts before saving, including the hidden target.
	click(t, tt, "Forward direction")
	click(t, tt, "Local Forward")
	tt.Frame()
	if a.forwardDraft.targetAddress != "db.internal:5432" || a.forwardDraft.listenAddress != "127.0.0.1:1080" {
		t.Fatal("switching modes discarded the address drafts")
	}
	click(t, tt, "Forward direction")
	click(t, tt, dynamicForwardLabel)
	click(t, tt, "Save forward")
	tt.Frame()
	if a.modalOpen {
		t.Fatalf("dynamic forward did not save: %s", a.forwardDraft.error)
	}
	f := a.server("dev").Forwards[2]
	if f.Type != "dynamic" || f.TargetHost != "" || f.TargetPort != 0 || f.ListenPort != 1080 {
		t.Fatalf("incorrect dynamic forward: %+v", f)
	}
	if !tt.HasText("127.0.0.1:1080 → SOCKS5") {
		t.Fatal("dynamic route displayed a fixed target")
	}
	a.editForward("dev", &f)
	tt.Frame()
	if a.forwardDraft.direction != dynamicForwardLabel || a.forwardDraft.targetAddress != "" {
		t.Fatal("dynamic forward did not restore its editor mode")
	}
}

func TestScrollGutter(t *testing.T) {
	a := testApp()
	for i := 0; i < 10; i++ {
		s := a.cfg.Servers[0]
		s.ID = config.NewID()
		s.Name = "Extra server"
		a.cfg.Servers = append(a.cfg.Servers, s)
		a.runtime[s.ID] = &runtimeServer{snapshot: tunnel.Snapshot{State: "Disconnected"}}
	}
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	tt.Frame()
	tt.Move(mainWidth-6, mainHeight/2)
	tt.Frame()
	capture(t, tt, "native-scroll-gutter")
	rect, ok := tt.Find("Enable PostgreSQL")
	if !ok || rect.X+rect.W > mainWidth-14 {
		t.Fatalf("rule switch extends into scrollbar gutter: %+v", rect)
	}
	// Expanded error content may scroll, but input edges stay clear of the bar.
	a.editServer(&a.cfg.Servers[0])
	a.serverDraft.error = "Connection failed. " + strings.Repeat("Please check the host and authentication settings. ", 30)
	tt.Frame()
	panel, panelOK := tt.Find("Tunely dialog")
	tt.Move(panel.X+panel.W-7, panel.Y+panel.H/2)
	tt.Frame()
	capture(t, tt, "native-scroll-dialog")
	field, fieldOK := tt.AccessByRole(ui.RoleTextField, "Server name")
	saveControl, saveOK := tt.AccessByRole(ui.RoleButton, "Save server")
	saveButton := saveControl.Bounds
	rect = field.Bounds
	left, right := rect.X-panel.X, panel.X+panel.W-rect.X-rect.W
	if !panelOK || !fieldOK || !saveOK || left != right || rect.X+rect.W != saveButton.X+saveButton.W {
		t.Fatalf("scrolled form has uneven margins or footer alignment: left=%v right=%v input=%+v button=%+v", left, right, rect, saveButton)
	}
}

func hoverForward(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	row, ok := tt.Find("Forward " + name)
	if !ok {
		t.Fatalf("missing forward %s", name)
	}
	tt.Move(row.X+row.W/2, row.Y+row.H/2)
	tt.Frame()
}

func hoverServer(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	header, ok := tt.Find("Expand " + name)
	if !ok {
		t.Fatalf("missing server %s", name)
	}
	tt.Move(header.X+header.W/2, header.Y+header.H/2)
	tt.Frame()
}

func dragTo(t *testing.T, tt *ui.Tester, source, target string, after bool) {
	t.Helper()
	if name, ok := strings.CutPrefix(source, "Drag server "); ok {
		hoverServer(t, tt, name)
	} else if name, ok := strings.CutPrefix(source, "Drag "); ok {
		hoverForward(t, tt, name)
	}
	src, ok := tt.Find(source)
	if !ok {
		t.Fatalf("missing source %s", source)
	}
	dst, ok := tt.Find(target)
	if !ok {
		t.Fatalf("missing target %s", target)
	}
	x, y := src.X+src.W/2, src.Y+src.H/2
	tx, ty := dst.X+dst.W/2, dst.Y+3
	if after {
		ty = dst.Y + dst.H - 3
	}
	tt.Press(x, y)
	tt.Move(x+5, y)
	tt.Move(tx, ty)
	tt.Release(tx, ty)
	tt.Frame()
}
func TestDragReorderForwards(t *testing.T) {
	a := testApp()
	s := a.server("dev")
	third := s.Forwards[0]
	third.ID = "third"
	third.Name = "Third"
	s.Forwards = append(s.Forwards, third)
	r := a.runtime["dev"]
	r.generation = 7
	r.snapshot = tunnel.Snapshot{State: "Connected", Rules: map[string]tunnel.RuleState{"db": {State: "Running"}, "web": {State: "Off"}, "third": {State: "Running"}}}
	a.saveQueue = make(chan config.Config, 1)
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	tt.Frame()
	if _, ok := tt.Find("Drag PostgreSQL"); ok {
		t.Fatal("drag grip visible before hover")
	}
	if _, ok := tt.Find("Reorder forwards for Development bastion"); ok {
		t.Fatal("obsolete sorting button remains")
	}
	before, _ := tt.Find("PostgreSQL")
	hoverForward(t, tt, "PostgreSQL")
	tt.Frame()
	if _, ok := tt.Find("Drag PostgreSQL"); !ok {
		t.Fatal("hover did not reveal drag grip")
	}
	if _, ok := tt.Find("Drag Local web preview"); ok {
		t.Fatal("hover revealed another row's grip")
	}
	after, _ := tt.Find("PostgreSQL")
	if before != after {
		t.Fatalf("hover shifted row content: before=%+v after=%+v", before, after)
	}
	// Hovering a nested control still counts as hovering its row.
	switchBounds, _ := tt.Find("Enable PostgreSQL")
	tt.Move(switchBounds.X+switchBounds.W/2, switchBounds.Y+switchBounds.H/2)
	tt.Frame()
	if _, ok := tt.Find("Drag PostgreSQL"); !ok {
		t.Fatal("nested control hover hid the drag grip")
	}
	capture(t, tt, "native-reorder-hover")
	a.cfg.Appearance.Appearance = "dark"
	tt.Frame()
	capture(t, tt, "native-reorder-hover-dark")
	a.cfg.Appearance.Appearance = "light"
	tt.Frame()
	dragTo(t, tt, "Drag Third", "Forward PostgreSQL", false)
	if ids := []string{a.server("dev").Forwards[0].ID, a.server("dev").Forwards[1].ID, a.server("dev").Forwards[2].ID}; !slices.Equal(ids, []string{"third", "db", "web"}) {
		t.Fatalf("wrong drag order: %v", ids)
	}
	dragTo(t, tt, "Drag Third", "Forward Local web preview", true)
	if a.server("dev").Forwards[2].ID != "third" {
		t.Fatal("drag to end failed")
	}
	// Escape cancels an in-progress drag without saving.
	<-a.saveQueue
	hoverForward(t, tt, "PostgreSQL")
	src, _ := tt.Find("Drag PostgreSQL")
	dst, _ := tt.Find("Forward Third")
	tt.Press(src.X+5, src.Y+5)
	tt.Move(dst.X+20, dst.Y+dst.H-3)
	tt.Key(0, ui.KeyEscape)
	tt.Release(dst.X+20, dst.Y+dst.H-3)
	tt.Frame()
	if a.server("dev").Forwards[0].ID != "db" {
		t.Fatal("Escape did not cancel drag")
	}
	select {
	case <-a.saveQueue:
		t.Fatal("canceled drag saved")
	default:
	}
	dragTo(t, tt, "Drag PostgreSQL", "Forward Local web preview", true)
	cfg := <-a.saveQueue
	file := filepath.Join(t.TempDir(), "config.yml")
	if err := config.Save(file, &cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Servers[0].Forwards[0].ID != "web" {
		t.Fatal("drag order not persisted")
	}
	if r.generation != 7 || r.snapshot.State != "Connected" || r.snapshot.Rules["db"].State != "Running" {
		t.Fatal("drag interrupted runtime state")
	}
	tt.Move(mainWidth-10, 20)
	tt.Frame()
	if _, ok := tt.Find("Drag PostgreSQL"); ok {
		t.Fatal("grip remained after pointer left the row")
	}
	click(t, tt, "Edit PostgreSQL")
	tt.Frame()
	if a.forwardDraft.forward.ID != "db" {
		t.Fatal("edit lost rule identity")
	}
}
func TestLiftedDragBlocks(t *testing.T) {
	a := testApp()
	r := a.runtime["dev"]
	var rowDragging, cardDragging bool
	tt := ui.NewTester(func(c *ui.Context) {
		a.view(c)
		rowDragging = c.Resolve(*r.forwardHandles["db"]).Dragging()
		cardDragging = c.Resolve(r.cardHandle).Dragging()
	}, mainWidth, mainHeight)
	tt.Frame()
	hoverForward(t, tt, "PostgreSQL")
	grip, ok := tt.Find("Drag PostgreSQL")
	if !ok {
		t.Fatal("missing forward grip")
	}
	x, y := grip.X+grip.W/2, grip.Y+grip.H/2
	tt.Move(x, y)
	tt.Press(x, y)
	tt.Move(x+12, y+62)
	tt.Frame()
	if !rowDragging || cardDragging {
		t.Fatal("forward drag did not lift the whole row independently")
	}
	capture(t, tt, "native-forward-lift")
	tt.Key(0, ui.KeyEscape)
	tt.Release(x+12, y+62)
	tt.Frame()
	if rowDragging || cardDragging || a.server("dev").Forwards[0].ID != "db" {
		t.Fatal("canceling the lifted row changed order or left a drag active")
	}
	hoverServer(t, tt, "Development bastion")
	grip, ok = tt.Find("Drag server Development bastion")
	if !ok {
		t.Fatal("missing server grip")
	}
	x, y = grip.X+grip.W/2, grip.Y+grip.H/2
	tt.Move(x, y)
	tt.Press(x, y)
	tt.Move(x+10, y+180)
	tt.Frame()
	if !cardDragging || rowDragging || !r.open {
		t.Fatal("server drag did not lift the expanded card with its contents")
	}
	capture(t, tt, "native-server-lift")
	tt.Key(0, ui.KeyEscape)
	tt.Release(x+10, y+180)
	tt.Frame()
	if cardDragging || rowDragging || !r.open {
		t.Fatal("canceling the lifted server changed its expanded state")
	}
}

func TestDragReorderServers(t *testing.T) {
	a := testApp()
	other := a.cfg.Servers[0]
	other.ID = "other"
	other.Name = "Staging"
	other.Forwards = nil
	a.cfg.Servers = append(a.cfg.Servers, other)
	a.runtime[other.ID] = &runtimeServer{snapshot: tunnel.Snapshot{State: "Disconnected"}}
	a.saveQueue = make(chan config.Config, 1)
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	tt.Frame()
	if _, ok := tt.Find("Drag server Staging"); ok {
		t.Fatal("server grip visible before hover")
	}
	// The header still expands/collapses; only the grip starts a server drag.
	dragTo(t, tt, "Expand Staging", "Server card Development bastion", false)
	if a.cfg.Servers[0].ID != "dev" {
		t.Fatal("dragging outside the grip reordered servers")
	}
	r := a.runtime["dev"]
	wasOpen := r.open
	iconBefore, iconOK := tt.Find("Server icon Staging")
	headerBounds, _ := tt.Find("Expand Staging")
	iconOffset := iconBefore.Y + iconBefore.H/2 - headerBounds.Y - headerBounds.H/2
	if !iconOK || iconOffset < -1 || iconOffset > 1 {
		t.Fatal("server icon is not vertically centered")
	}
	hoverServer(t, tt, "Staging")
	gripBounds, ok := tt.Find("Drag server Staging")
	if !ok {
		t.Fatal("hover did not reveal server grip")
	}
	iconAfter, iconOK := tt.Find("Server icon Staging")
	cardBounds, _ := tt.Find("Server card Staging")
	if !iconOK || iconBefore != iconAfter || gripBounds.X <= cardBounds.X || gripBounds.X+gripBounds.W > iconBefore.X {
		t.Fatal("server grip is not inside the card before the unchanged server icon")
	}
	capture(t, tt, "native-server-hover")
	dragTo(t, tt, "Drag server Staging", "Server card Development bastion", false)
	if a.cfg.Servers[0].ID != "other" {
		t.Fatalf("server grip did not reorder servers: %s", a.cfg.Servers[0].ID)
	}
	if a.runtime["dev"] != r || r.open != wasOpen {
		t.Fatal("server reorder lost state")
	}
	cfg := <-a.saveQueue
	file := filepath.Join(t.TempDir(), "config.yml")
	if err := config.Save(file, &cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Servers[0].ID != "other" {
		t.Fatal("server order not persisted")
	}
	dragTo(t, tt, "Drag server Staging", "Server card Development bastion", true)
	if a.cfg.Servers[1].ID != "other" {
		t.Fatal("server move downward failed")
	}
	// Clicking a grip without dragging must not toggle the server.
	hoverServer(t, tt, "Development bastion")
	click(t, tt, "Drag server Development bastion")
	tt.Frame()
	if r.open != wasOpen {
		t.Fatal("grip click toggled the card")
	}
	click(t, tt, "Expand Development bastion")
	tt.Frame()
	if r.open == wasOpen {
		t.Fatal("regular click no longer toggles the card")
	}
	capture(t, tt, "native-server-reorder")
}

func TestDragIsolationAndCancel(t *testing.T) {
	a := testApp()
	other := a.cfg.Servers[0]
	other.ID = "other"
	other.Name = "Staging"
	other.Forwards = append([]config.Forward(nil), other.Forwards...)
	for i := range other.Forwards {
		other.Forwards[i].ID = "other-" + other.Forwards[i].ID
	}
	a.cfg.Servers = append(a.cfg.Servers, other)
	a.runtime["other"] = &runtimeServer{open: true, snapshot: tunnel.Snapshot{State: "Disconnected"}}
	tt := ui.NewTester(a.view, mainWidth, mainHeight)
	tt.Frame()
	dragTo(t, tt, "Drag PostgreSQL", "Forward Local web preview", true)
	// This target is the other server's row (the first server's PostgreSQL is now second).
	hoverForward(t, tt, "PostgreSQL")
	src, _ := tt.Find("Drag PostgreSQL")
	// Find the second matching row by its committed handle using a temporary view-independent position.
	targetServer, _ := tt.Find("Server card Staging")
	tt.Press(src.X+5, src.Y+5)
	tt.Move(targetServer.X+70, targetServer.Y+100)
	tt.Release(targetServer.X+70, targetServer.Y+100)
	tt.Frame()
	if len(a.server("dev").Forwards) != 2 || len(a.server("other").Forwards) != 2 || a.server("dev").Forwards[0].ID != "web" {
		t.Fatal("cross-server forward drop changed order or ownership")
	}
	// Moving the header outside its grip does not start a server drag.
	header, _ := tt.Find("Expand Staging")
	target, _ := tt.Find("Server card Development bastion")
	x, y := header.X+80, header.Y+20
	tt.Press(x, y)
	tt.Move(x+10, y)
	tt.Move(target.X+50, target.Y+2)
	tt.Release(target.X+50, target.Y+2)
	tt.Frame()
	if a.cfg.Servers[0].ID != "dev" {
		t.Fatal("moving the header started a server drag")
	}
	// A server grip drag is also cancellable with Escape.
	hoverServer(t, tt, "Staging")
	grip, _ := tt.Find("Drag server Staging")
	x, y = grip.X+grip.W/2, grip.Y+grip.H/2
	tt.Press(x, y)
	tt.Move(x+5, y)
	tt.Move(target.X+50, target.Y+2)
	tt.Key(0, ui.KeyEscape)
	tt.Release(target.X+50, target.Y+2)
	tt.Frame()
	if a.cfg.Servers[0].ID != "dev" {
		t.Fatal("Escape did not cancel server drag")
	}
}
