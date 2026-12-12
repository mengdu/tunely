package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"net"
	"slices"
	"strconv"
	"strings"
	"tunely/internal/components/lucide"
	"tunely/internal/config"
	"tunely/internal/tunnel"
)

type serverDraft struct {
	server                             config.Server
	creds                              tunnel.Credentials
	port, auth                         string
	busy                               bool
	result, error                      string
	host                               *tunnel.UnknownHost
	cancel                             context.CancelFunc
	connectAfter                       bool
	advancedOpen                       bool
	timeout, aliveInterval, aliveCount string
	socks5                             string
}
type forwardDraft struct {
	serverID                                       string
	forward                                        config.Forward
	listenAddress, targetAddress, direction, error string
}

const dynamicForwardLabel = "Dynamic Forward (SOCKS5)"

func (a *App) editServer(s *config.Server) {
	a.closeDialog()
	d := &serverDraft{server: config.Server{ID: config.NewID(), Port: 22, Auth: config.Auth{Mode: "key"}}, port: "22", auth: "Private key"}
	if s != nil {
		d.server = *s
		d.server.Forwards = slices.Clone(s.Forwards)
		d.port = strconv.Itoa(s.Port)
		d.auth = authLabel(s.Auth.Mode)
		d.creds = a.runtime[s.ID].creds
	}
	d.timeout = strconv.Itoa(d.server.SSH.Timeout())
	d.aliveInterval = strconv.Itoa(d.server.SSH.AliveInterval())
	d.aliveCount = strconv.Itoa(d.server.SSH.AliveCountMax())
	d.socks5 = d.server.SSH.SOCKS5Address
	if d.server.SSH.SOCKS5Username != "" {
		d.socks5 = d.server.SSH.SOCKS5Username + ":" + d.creds.SOCKS5Password + "@" + d.socks5
	}
	a.serverDraft = d
	a.modalKind = "server"
	a.modalOpen = true
}
func (a *App) editForward(serverID string, f *config.Forward) {
	d := &forwardDraft{serverID: serverID, forward: config.Forward{ID: config.NewID(), Type: "local", ListenHost: "127.0.0.1", TargetHost: "127.0.0.1"}, direction: "Local Forward"}
	if f != nil {
		d.forward = *f
		d.listenAddress = f.ListenAddress()
		if f.Type != "dynamic" {
			d.targetAddress = f.TargetAddress()
		}
		switch f.Type {
		case "remote":
			d.direction = "Remote Forward"
		case "dynamic":
			d.direction = dynamicForwardLabel
		}
	}
	a.forwardDraft = d
	a.modalKind = "forward"
	a.modalOpen = true
}
func (d *serverDraft) parse() error {
	d.server.Name = strings.TrimSpace(d.server.Name)
	d.server.Host = strings.Trim(strings.TrimSpace(d.server.Host), "[]")
	d.server.Username = strings.TrimSpace(d.server.Username)
	port, err := strconv.Atoi(d.port)
	if err != nil {
		return fmt.Errorf("SSH port must be a number")
	}
	d.server.Port = port
	var timeout, interval, count int
	for _, field := range []struct {
		name, text string
		value      *int
		min, max   int
	}{
		{"ConnectTimeout", d.timeout, &timeout, 1, 86400},
		{"ServerAliveInterval", d.aliveInterval, &interval, 0, 86400},
		{"ServerAliveCountMax", d.aliveCount, &count, 1, 100},
	} {
		value, err := strconv.Atoi(strings.TrimSpace(field.text))
		if err != nil || value < field.min || value > field.max {
			d.advancedOpen = true
			return fmt.Errorf("%s must be between %d and %d", field.name, field.min, field.max)
		}
		*field.value = value
	}
	d.server.SSH.ConnectTimeout = timeout
	d.server.SSH.ServerAliveInterval = &interval
	d.server.SSH.ServerAliveCountMax = count
	address, username, password, err := config.ParseSOCKS5Address(d.socks5)
	if err != nil {
		d.advancedOpen = true
		return err
	}
	d.server.SSH.SOCKS5Address = address
	d.server.SSH.SOCKS5Username = username
	d.creds.SOCKS5Password = password
	switch d.auth {
	case "Password":
		d.server.Auth.Mode = "password"
	case "Private key":
		d.server.Auth.Mode = "key"
	case "Key + password":
		d.server.Auth.Mode = "key_password"
	}
	if err := d.server.Validate(); err != nil {
		return err
	}
	if d.server.Auth.Mode != "key" && d.creds.Password == "" {
		return fmt.Errorf("SSH password is required for this session")
	}
	return nil
}
func (a *App) testConnection(d *serverDraft) {
	if d.busy {
		return
	}
	if err := d.parse(); err != nil {
		d.error = err.Error()
		return
	}
	d.error = ""
	d.result = "Testing SSH connection…"
	d.host = nil
	d.busy = true
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	s, cred := d.server, d.creds
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		defer cancel()
		err := tunnel.Test(ctx, s, cred, a.keys.Check)
		a.post(func() {
			if a.serverDraft != d || !a.modalOpen || a.modalKind != "server" {
				return
			}
			d.busy = false
			if err != nil {
				d.result = ""
				d.error = err.Error()
				errors.As(err, &d.host)
			} else {
				d.result = "Connection successful. No forwards started."
			}
		})
	}()
}
func (a *App) trustAndTest(d *serverDraft) {
	host := d.host
	if host == nil || d.busy {
		return
	}
	d.busy = true
	d.error = ""
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		err := a.keys.Trust(host)
		a.post(func() {
			if a.serverDraft != d || !a.modalOpen {
				return
			}
			d.busy = false
			if err != nil {
				d.error = err.Error()
				return
			}
			d.host = nil
			a.testConnection(d)
		})
	}()
}
func (a *App) saveServer(d *serverDraft) {
	if err := d.parse(); err != nil {
		d.error = err.Error()
		return
	}
	s := d.server
	old := a.server(s.ID)
	reconnect := d.connectAfter
	if old != nil {
		r := a.runtime[s.ID]
		reconnect = reconnect || r.snapshot.State == "Connected" || r.snapshot.State == "Connecting" || r.snapshot.State == "Reconnecting"
		a.disconnect(s.ID)
		*old = s
	} else {
		a.cfg.Servers = append(a.cfg.Servers, s)
		a.runtime[s.ID] = &runtimeServer{open: true, snapshot: tunnel.Snapshot{State: "Disconnected"}}
	}
	a.runtime[s.ID].creds = d.creds
	a.save()
	a.closeDialog()
	if reconnect {
		a.connect(s.ID)
	}
}
func (a *App) dialogView(c *ui.Context) {
	if !a.modalOpen {
		return
	}
	t := c.Theme()
	width, height := c.Size()
	preferred := float32(440)
	switch a.modalKind {
	case "forward":
		preferred = 360
	case "confirm":
		preferred = 340
	case "logs":
		preferred = 420
	}
	contentHeight := max(180, height-84)
	if a.modalKind == "server" {
		contentHeight -= 40
	}
	const panelPadding, scrollbarGutter float32 = 14, 10
	panelWidth := min(preferred, width-32)
	panel := ui.Modal(c.Key("dialog-"+a.modalKind), &a.modalOpen, func() {
		// Put the scrollbar in the panel's outer padding, keeping the form
		// content aligned with the footer and equally inset on both sides.
		ui.Scroll(c).Width(panelWidth-2*panelPadding+scrollbarGutter).MaxHeight(contentHeight).
			Padding(0, scrollbarGutter, 0, 0).ScrollbarInsets(2, 0, 2, 0).Gap(7).Children(func() {
			switch a.modalKind {
			case "server":
				a.serverForm(c)
			case "forward":
				a.forwardForm(c)
			case "confirm":
				ui.Text(c, "Confirm deletion").FontSize(16).FontWeight(600)
				ui.Text(c, a.confirmText).FillWidth()
				ui.Row(c).FillWidth().Gap(8).Justify(ui.End).Children(func() {
					dialogButton(c, "Cancel").OnClick(a.closeDialog)
					dialogButton(c, "Delete").TextColor(t.Danger).OnClick(func() { action := a.confirmAction; a.closeDialog(); action() })
				})
			case "logs":
				ui.Text(c, "Connection events").FontSize(16).FontWeight(600)
				if r := a.runtime[a.logID]; r != nil {
					for _, line := range r.events {
						ui.Text(c, line).FillWidth().FontSize(12).Selectable()
					}
					if len(r.events) == 0 {
						ui.Text(c, "No events yet.").TextColor(t.TextMuted)
					}
				}
				dialogButton(c, "Close").OnClick(a.closeDialog)
			}
		})
		if a.modalKind == "server" {
			a.serverFormActions(c)
		}
	})
	panel.Width(panelWidth).Padding(panelPadding).Gap(8).Radius(8).Label("Tunely dialog")
	if panel.Dismissed() {
		a.closeDialog()
	}
}

func dialogButton(c *ui.Context, label string) ui.Element {
	return ui.Button(c, label).BorderWidth(defaultBorderWidth).Height(32).Padding(6, 10).Shrink(0)
}

func dialogPrimaryButton(c *ui.Context, label string) ui.Element {
	return ui.PrimaryButton(c, label).Height(32).Padding(6, 10).Shrink(0)
}

func input(c *ui.Context, label string, value *string, secret bool, disabled bool, onChange func()) {
	ui.Column(c.Key(label + "-field")).FillWidth().Gap(3).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(c.Theme().TextMuted)
		el := ui.TextInput(c, value).BorderWidth(defaultBorderWidth).FillWidth().Height(32).Padding(6, 9).FontSize(12).Label(label).Disabled(disabled).OnChange(onChange)
		if secret {
			el.Password()
		}
		if strings.HasSuffix(label, "listen address") {
			el.Placeholder("127.0.0.1:8080")
		}
		if strings.HasSuffix(label, "target address") {
			el.Placeholder("127.0.0.1:3000")
		}
		if label == "SOCKS5 proxy" {
			el.Placeholder("127.0.0.1:7890")
		}
		if label == "SOCKS5 listen address" {
			el.Placeholder("127.0.0.1:1080")
		}
	})
}
func (a *App) serverForm(c *ui.Context) {
	d := a.serverDraft
	t := c.Theme()
	existing := a.server(d.server.ID) != nil
	title := "Add server"
	if existing {
		title = "Edit server"
	}
	ui.Text(c, title).FontSize(16).FontWeight(600)
	dirty := func() { d.host = nil; d.result = ""; d.error = "" }
	input(c, "Server name", &d.server.Name, false, d.busy, dirty)
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		ui.Column(c).Grow(1).Gap(3).Children(func() { input(c, "Host", &d.server.Host, false, d.busy, dirty) })
		ui.Column(c).Width(72).Gap(3).Children(func() { input(c, "SSH port", &d.port, false, d.busy, dirty) })
	})
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Children(func() { input(c, "Username", &d.server.Username, false, d.busy, dirty) })
		ui.Column(c).Width(150).Gap(3).Children(func() {
			ui.Text(c, "Authentication").FontSize(11).TextColor(t.TextMuted)
			ui.Select(c, &d.auth, []string{"Password", "Private key", "Key + password"}).BorderWidth(defaultBorderWidth).FillWidth().Height(32).Label("Authentication").Disabled(d.busy).OnChange(dirty)
		})
	})
	if d.auth != "Password" {
		ui.Text(c, "Private key file").FontSize(11).TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.TextInput(c, &d.server.Auth.PrivateKeyPath).BorderWidth(defaultBorderWidth).Label("Private key file").Grow(1).MinWidth(0).Height(32).Padding(6, 9).Disabled(d.busy).Placeholder("~/.ssh/id_ed25519").OnChange(dirty)
			iconButton(c, "Choose private key", lucide.IconFileText).Size(32, 32).Disabled(d.busy).OnClick(func() {
				if a.window == nil {
					return
				}
				d.busy = true
				window := a.window
				a.jobs.Add(1)
				go func() {
					defer a.jobs.Done()
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Title: "Choose private key", ShowHiddenFiles: true})
					a.post(func() {
						if a.serverDraft != d || !a.modalOpen {
							return
						}
						d.busy = false
						if err != nil {
							d.error = err.Error()
						} else if len(paths) > 0 {
							d.server.Auth.PrivateKeyPath = paths[0]
							dirty()
						}
					})
				}()
			})
		})
	}
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		if d.auth != "Password" {
			ui.Column(c.Key("key-secret")).Grow(1).MinWidth(0).Children(func() { input(c, "Key passphrase (optional)", &d.creds.Passphrase, true, d.busy, dirty) })
		}
		if d.auth != "Private key" {
			ui.Column(c.Key("login-secret")).Grow(1).MinWidth(0).Children(func() { input(c, "SSH password", &d.creds.Password, true, d.busy, dirty) })
		}
	})
	a.advancedSSHForm(c, d, dirty)
	ui.Text(c, "Credentials are kept for this session only.").FontSize(11).TextColor(t.TextMuted).FillWidth()

	if d.result != "" {
		ui.Text(c, d.result).TextColor(oneDark(t.Dark).Accent).FillWidth().Role(ui.RoleStatus)
	}
	if d.error != "" {
		ui.Text(c, d.error).TextColor(t.Danger).FillWidth().Role(ui.RoleAlert).Selectable()
	}
	if d.host != nil {
		host := d.host
		ui.Column(c).FillWidth().Padding(12).Gap(8).Border(defaultBorderWidth, t.Warning).Radius(8).Children(func() {
			ui.Text(c, "Verify this host key").Bold()
			ui.Text(c, host.Address+"\n"+host.Algorithm+"\n"+host.Fingerprint).FillWidth().Selectable().FontSize(11)
			ui.Text(c, "Confirm this fingerprint with the server owner before trusting it.").FillWidth().FontSize(11)
			dialogButton(c, "Trust host & test again").Disabled(d.busy).OnClick(func() { a.trustAndTest(d) })
		})
	}
}

func (a *App) serverFormActions(c *ui.Context) {
	d := a.serverDraft
	ui.Row(c).FillWidth().Gap(8).Children(func() {
		label := "Test connection"
		if d.busy {
			label = "Testing…"
		}
		dialogButton(c, label).Disabled(d.busy).OnClick(func() { a.testConnection(d) })
		ui.Box(c).Grow(1)
		dialogButton(c, "Cancel").OnClick(a.closeDialog)
		label = "Save server"
		if a.server(d.server.ID) != nil && a.runtime[d.server.ID].snapshot.State == "Connected" {
			label = "Save & reconnect"
		}
		dialogPrimaryButton(c, label).Disabled(d.busy).OnClick(func() { a.saveServer(d) })
	})
}

func (a *App) advancedSSHForm(c *ui.Context, d *serverDraft, dirty func()) {
	t := c.Theme()
	icon := lucide.IconChevronRight
	if d.advancedOpen {
		icon = lucide.IconChevronDown
	}
	ui.ButtonBase(c.Key("advanced-ssh")).FillWidth().Height(32).Gap(6).AlignItems(ui.Center).
		Label("Advanced SSH settings").OnClick(func() { d.advancedOpen = !d.advancedOpen }).Children(func() {
		ui.Icon(c, icon).FontSize(12).TextColor(t.TextMuted)
		ui.Text(c, "Advanced SSH settings").TextColor(t.TextMuted)
	})
	if !d.advancedOpen {
		return
	}
	ui.Column(c.Key("ssh-options")).FillWidth().Padding(10).Gap(8).Border(defaultBorderWidth, t.Border).Radius(5).Children(func() {
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { input(c, "ServerAliveInterval (s)", &d.aliveInterval, false, d.busy, dirty) })
			ui.Column(c).Grow(1).MinWidth(0).Children(func() { input(c, "ServerAliveCountMax", &d.aliveCount, false, d.busy, dirty) })
		})
		ui.Text(c, "Set interval to 0 to disable keepalive.").FontSize(10).TextColor(t.TextMuted)
		input(c, "ConnectTimeout (s)", &d.timeout, false, d.busy, dirty)
		ui.Checkbox(c, &d.server.SSH.ExitOnForwardFailure, "ExitOnForwardFailure").Disabled(d.busy).OnChange(dirty)
		ui.Text(c, "Disconnect if a forward listener cannot start.").FontSize(10).TextColor(t.TextMuted).FillWidth()
		input(c, "SOCKS5 proxy", &d.socks5, false, d.busy, dirty)
		ui.Text(c, "host:port or username:password@host:port. Leave blank for direct.").FontSize(10).TextColor(t.TextMuted).FillWidth()
	})
}
func (a *App) forwardForm(c *ui.Context) {
	d := a.forwardDraft
	t := c.Theme()
	ui.Text(c, "Forward settings").FontSize(16).FontWeight(600)
	input(c, "Forward name", &d.forward.Name, false, false, func() { d.error = "" })
	ui.Select(c, &d.direction, []string{"Local Forward", "Remote Forward", dynamicForwardLabel}).BorderWidth(defaultBorderWidth).FillWidth().Height(32).Label("Forward direction")
	dynamic := d.direction == dynamicForwardLabel
	listen, target := "Local listen address", "Remote target address"
	if d.direction == "Remote Forward" {
		listen, target = "Remote listen address", "Local target address"
	} else if dynamic {
		listen = "SOCKS5 listen address"
	}
	input(c, listen, &d.listenAddress, false, false, func() { d.error = "" })
	ui.Column(c.Key("forward-target")).FillWidth().Hidden(dynamic).Children(func() {
		input(c, target, &d.targetAddress, false, false, func() { d.error = "" })
	})
	if dynamic {
		ui.Text(c, "Local SOCKS5 server · TCP · no authentication").FontSize(11).TextColor(t.TextMuted).FillWidth()
		ui.Text(c, "Clients choose destinations. Connections and DNS go through SSH.").FontSize(11).TextColor(t.TextMuted).FillWidth()
	}
	if host, _, err := config.ParseAddress(d.listenAddress); err == nil {
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			ui.Text(c, "Non-loopback listener: other devices may connect.").FillWidth().FontSize(10).TextColor(t.Warning)
		}
	}
	ui.Checkbox(c, &d.forward.Enabled, "Enable forward")
	if d.error != "" {
		ui.Text(c, d.error).FillWidth().TextColor(t.Danger).Role(ui.RoleAlert)
	}
	ui.Row(c).FillWidth().Gap(6).Children(func() {
		s := a.server(d.serverID)
		if s != nil && slices.ContainsFunc(s.Forwards, func(f config.Forward) bool { return f.ID == d.forward.ID }) {
			iconButton(c, "Delete forward…", lucide.IconTrash).Size(32, 32).TextColor(t.Danger).OnClick(func() {
				a.confirm("Delete “"+d.forward.Name+"”? Its active connections will close.", func() {
					s := a.server(d.serverID)
					if s == nil {
						return
					}
					s.Forwards = slices.DeleteFunc(s.Forwards, func(f config.Forward) bool { return f.ID == d.forward.ID })
					if r := a.runtime[s.ID]; r.session != nil {
						r.session.RemoveForward(d.forward.ID)
					}
					a.save()
				})
			})
		}
		ui.Box(c).Grow(1)
		dialogButton(c, "Cancel").OnClick(a.closeDialog)
		dialogPrimaryButton(c, "Save forward").OnClick(func() {
			f := d.forward
			f.Name = strings.TrimSpace(f.Name)
			f.Type = "local"
			if d.direction == "Remote Forward" {
				f.Type = "remote"
			} else if d.direction == dynamicForwardLabel {
				f.Type = "dynamic"
			}
			var err error
			f.ListenHost, f.ListenPort, err = config.ParseAddress(d.listenAddress)
			if err != nil {
				d.error = "Listener: " + err.Error()
				return
			}
			if f.Type == "dynamic" {
				f.TargetHost, f.TargetPort = "", 0
			} else {
				f.TargetHost, f.TargetPort, err = config.ParseAddress(d.targetAddress)
				if err != nil {
					d.error = "Target: " + err.Error()
					return
				}
			}
			if err = f.Validate(); err != nil {
				d.error = err.Error()
				return
			}
			a.closeDialog()
			a.applyForward(d.serverID, f)
		})
	})
}
