package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"slices"
	"tunely/internal/components/lucide"
	"tunely/internal/config"
	"tunely/internal/tunnel"
)

const serverHeaderHeight = 54

func iconButton(c *ui.Context, label string, icon *ui.SVG) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Size(22, 22).Center().Radius(5).Label(label).Tooltip(label)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() { ui.Icon(c, icon).FontSize(13).TextColor(t.TextMuted) })
	return b
}
func (a *App) titleBar(c *ui.Context, p palette) {
	bar := c.TitleBar()
	side := max(bar.Left+8, bar.Right+34, 84)
	ui.Row(c).FillWidth().Height(max(bar.Height, 36)).Shrink(0).AlignItems(ui.Center).
		Background(p.Chrome).DragWindow().Children(func() {
		ui.Box(c).Width(side).Shrink(0)
		ui.Text(c, "Tunely").Grow(1).MinWidth(0).TextAlign(ui.Center).FontSize(12).FontWeight(600).SingleLine()
		ui.Row(c).Width(side).Shrink(0).Padding(0, bar.Right+8, 0, 0).Justify(ui.End).AlignItems(ui.Center).Children(func() {
			mode := a.cfg.Appearance.Appearance
			if mode == "" {
				mode = "system"
			}
			iconButton(c.Key("theme"), "Theme: "+mode, lucide.IconPalette).PopoverMenuButton(func(m *ui.Menu) {
				for _, item := range []struct{ value, label string }{{"system", "System"}, {"light", "Light"}, {"dark", "Dark"}} {
					if m.Item(item.label).Checked(mode == item.value).Chosen() {
						a.setTheme(item.value)
					}
				}
			})
		})
	})
}
func (a *App) view(c *ui.Context) {
	c.OnShortcut(ui.Cmd, ui.KeyQ, mygo.App.Quit)
	p := a.palette(c)
	t := c.Theme()
	ui.Column(c).Fill().Children(func() {
		a.titleBar(c, p)
		// Scrollbars occupy the outer gutter, clear of cards and their controls.
		ui.Scroll(c.Key("servers-scroll")).Grow(1).MinHeight(0).FillWidth().Padding(10, 14, 12, 12).
			ScrollbarInsets(4, 2, 4, 0).Gap(10).Children(func() {
			if a.message != "" {
				ui.Row(c).FillWidth().Gap(6).Padding(8).Background(t.Surface).Radius(5).Children(func() {
					ui.Text(c, a.message).Grow(1).TextColor(t.Danger)
					iconButton(c, "Dismiss notification", lucide.IconX).OnClick(func() { a.message = "" })
				})
			}
			for _, s := range a.cfg.Servers {
				a.serverCard(c.Key(s.ID), s)
			}
			if len(a.cfg.Servers) == 0 {
				ui.Text(c, "No servers yet.").FillWidth().TextAlign(ui.Center).Padding(20).TextColor(t.TextMuted)
			}
			ui.Button(c.Key("add-server"), "+  Add server").BorderWidth(defaultBorderWidth).Label("Add server").FillWidth().Height(30).
				Background(t.Background).BorderStyle(ui.BorderDashed).TextColor(t.TextMuted).OnClick(func() { a.editServer(nil) })
		})
	})
	a.dialogView(c)
	a.applyReorder()
}
func (a *App) serverCard(c *ui.Context, s config.Server) {
	t := c.Theme()
	p := oneDark(t.Dark)
	r := a.runtime[s.ID]
	if r == nil {
		return
	}
	snap := r.snapshot
	card := ui.Column(c).FillWidth().Bind(&r.cardHandle).Label("Server card " + s.Name)
	cardHovered := card.Hovered()
	card.Children(func() {
		panel := ui.Column(c.Key("server-panel")).FillWidth().Background(p.Panel).Border(defaultBorderWidth, t.Border).Radius(6).Clip().Children(func() {
			header := ui.ButtonBase(c.Key("server-header")).FillWidth().Height(serverHeaderHeight).Padding(10, 12).Gap(8).AlignItems(ui.Center).Justify(ui.Start).Background(p.ServerHeader).Label("Expand " + s.Name).Drag(nil)
			if r.open {
				header.BorderWidth(0, 0, defaultBorderWidth, 0).BorderColor(t.Border)
			}
			header.OnClick(func() { r.open = !r.open }).Children(func() {
				iconColor := t.TextMuted
				if snap.State == "Connected" {
					iconColor = p.Accent
				}
				ui.Box(c.Key("server-icon")).Size(17, 24).Margin(0, 7, 0, 0).Shrink(0).Center().Children(func() {
					ui.Icon(c.Key("status-icon"), lucide.IconServer).FontSize(17).TextColor(iconColor).Label("Server icon " + s.Name)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, s.Name).FontSize(12).FontWeight(600).FillWidth().SingleLine().Tooltip(s.Name)
					ui.Text(c, s.Username+"@"+s.Address()).FontSize(11).TextColor(t.TextMuted).FillWidth().SingleLine().Tooltip(s.Username + "@" + s.Address())

				})
				n := 0
				var traffic tunnel.RuleState
				for _, f := range s.Forwards {
					state := snap.Rules[f.ID]
					traffic.Traffic.SentBytes += state.Traffic.SentBytes
					traffic.Traffic.ReceivedBytes += state.Traffic.ReceivedBytes
					if state.State == "Running" {
						n++
						traffic.Traffic.SentPerSecond += state.Traffic.SentPerSecond
						traffic.Traffic.ReceivedPerSecond += state.Traffic.ReceivedPerSecond
						if state.Traffic.LastActivity.After(traffic.Traffic.LastActivity) {
							traffic.Traffic.LastActivity = state.Traffic.LastActivity
						}
					}
				}
				if snap.State == "Connected" {
					traffic.State = "Running"
				}
				ui.Row(c.Key("server-traffic")).AlignItems(ui.Center).Gap(3).Shrink(0).Children(func() {
					trafficIndicator(c.Key("indicator"), "server "+s.Name, traffic)
					ui.Text(c, trafficBytes(float64(traffic.Traffic.SentBytes)+float64(traffic.Traffic.ReceivedBytes))).FontSize(9).TextColor(t.TextMuted).SingleLine().Shrink(0).Tooltip("Total traffic · all forwards · current SSH session")
				})
				ui.Column(c).AlignItems(ui.End).Gap(3).Shrink(0).Children(func() {
					col := t.TextMuted
					if snap.State == "Connected" {
						col = p.Accent
					}
					if snap.State == "Failed" {
						col = t.Danger
					}
					ui.Text(c, snap.State).FontSize(10).TextColor(col)
					ui.Textf(c, "%d / %d running", n, len(s.Forwards)).FontSize(10).TextColor(t.TextMuted)
				})
				ico := lucide.IconChevronRight
				if r.open {
					ico = lucide.IconChevronDown
				}
				iconButton(c, "Toggle "+s.Name, ico).OnClick(func() { r.open = !r.open })
			})
			if !r.open {
				return
			}
			ui.Row(c).FillWidth().Padding(5, 12).Gap(6).Background(p.ServerToolbar).BorderWidth(0, 0, defaultBorderWidth, 0).BorderColor(t.Border).AlignItems(ui.Center).Children(func() {
				ui.Text(c, authLabel(s.Auth.Mode)).FontSize(10).TextColor(t.TextMuted).Grow(1)
				iconButton(c.Key("add-forward"), "Add forward", lucide.IconPlus).OnClick(func() { a.editForward(s.ID, nil) })
				iconButton(c, "Events for "+s.Name, lucide.IconFileText).OnClick(func() { a.logID = s.ID; a.modalKind = "logs"; a.modalOpen = true })
				iconButton(c.Key("delete-server"), "Delete server "+s.Name, lucide.IconTrash).OnClick(func() {
					a.confirm("Delete “"+s.Name+"” and all its forwards? Active connections will close.", func() {
						a.disconnect(s.ID)
						a.cfg.Servers = slices.DeleteFunc(a.cfg.Servers, func(server config.Server) bool { return server.ID == s.ID })
						delete(a.runtime, s.ID)
						a.save()
					})
				})
				ui.Button(c, "Edit").BorderWidth(defaultBorderWidth).OnClick(func() { a.editServer(a.server(s.ID)) })
				if snap.State == "Connected" || snap.State == "Connecting" || snap.State == "Reconnecting" {
					ui.Button(c, "Disconnect").BorderWidth(defaultBorderWidth).OnClick(func() { a.disconnect(s.ID) })
				} else {
					ui.PrimaryButton(c, "Connect").OnClick(func() { a.connect(s.ID) })
				}
			})
			if snap.Error != "" {
				ui.Text(c, snap.Error).FillWidth().Padding(10, 20).TextColor(t.Danger).FontSize(11).Selectable()
			}
			if snap.Host != nil {
				ui.Button(c, "Review host key…").BorderWidth(defaultBorderWidth).OnClick(func() {
					a.editServer(a.server(s.ID))
					a.serverDraft.host = snap.Host
					a.serverDraft.result = "Verify this fingerprint before trusting the server."
				})
			}
			for _, f := range s.Forwards {
				a.forwardRow(c.Key(f.ID), s.ID, f, snap.Rules[f.ID])
			}
			if len(s.Forwards) == 0 {
				ui.Text(c, "No forwards yet.").Padding(14, 12).TextColor(t.TextMuted)
			}
		})
		if card.Dragging() {
			panel.BorderColor(p.Accent)
		}
		// Overlay the header's left padding, before the server icon, without
		// replacing the icon or shifting the header when the grip appears.
		ui.Box(c.Key("server-drag-float")).Absolute().Left(defaultBorderWidth).Top(0).Size(12, serverHeaderHeight+2*defaultBorderWidth).Center().Children(func() {
			dragGrip(c.Key("server-drag-grip"), card, serverDrag{s.ID}, "Drag server "+s.Name, cardHovered || card.Dragging()).Size(12, 24)
		})
	})
	liftedDrag(c, card)
	if drag, over := ui.DragOver[serverDrag](card); over {
		dropMarker(c, card, &r.cardHandle, drag.ID != s.ID)
	}
	if drag, dropped := ui.Drop[serverDrag](card); dropped {
		a.pendingMove = &reorderMove{ID: drag.ID, Target: s.ID, After: dropMarker(c, card, &r.cardHandle, false)}
	}

}
func (a *App) forwardRow(c *ui.Context, serverID string, f config.Forward, state tunnel.RuleState) {
	t := c.Theme()
	p := oneDark(t.Dark)
	if state.State == "" {
		state.State = "Off"
		if f.Enabled {
			state.State = "Waiting for connection"
		}
	}
	r := a.runtime[serverID]
	if r.forwardHandles == nil {
		r.forwardHandles = map[string]*ui.Handle{}
	}
	handle := r.forwardHandles[f.ID]
	if handle == nil {
		handle = &ui.Handle{}
		r.forwardHandles[f.ID] = handle
	}
	row := ui.Row(c).FillWidth().Padding(8, 11, 8, 5).Gap(8).Border(defaultBorderWidth, ui.Color{}).Background(p.Panel).AlignItems(ui.Center).Bind(handle).Label("Forward " + f.Name)
	hovered := row.Hovered()
	if hovered {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		dragGrip(c.Key("drag-grip"), row, forwardDrag{serverID, f.ID}, "Drag "+f.Name, hovered)
		direction := "L → R"
		if f.Type == "remote" {
			direction = "R → L"
		} else if f.Type == "dynamic" {
			direction = "DYN"
		}
		ui.Text(c, direction).FontSize(11).TextColor(t.TextMuted).Width(33)
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, f.Name).FontWeight(600).SingleLine().FillWidth()
			route := f.ListenAddress() + " → " + f.TargetAddress()
			if f.Type == "dynamic" {
				route = f.ListenAddress() + " → SOCKS5"
			}
			ui.Text(c, route).FontSize(11).TextColor(t.TextMuted).FillWidth().SingleLine().Tooltip(route).Selectable()
			if state.Error != "" {
				ui.Text(c, state.Error).TextColor(t.Danger).FontSize(11).FillWidth()
			}
			if state.State == "Failed" {
				ui.Button(c, "Retry").BorderWidth(defaultBorderWidth).OnClick(func() { a.applyForward(serverID, f) })
			}
		})

		display, color := "OFF", t.TextMuted
		if state.State == "Running" {
			display, color = "ON", p.Accent
		} else if state.State == "Failed" {
			color = t.Danger
		}
		trafficIndicator(c.Key("traffic"), f.Name, state)
		ui.Text(c, display).FontSize(10).TextColor(color).Width(28).Shrink(0).TextAlign(ui.Center).Tooltip(state.State)
		iconButton(c, "Edit "+f.Name, lucide.IconSettings).OnClick(func() { a.editForward(serverID, &f) })
		enabled := f.Enabled
		ui.Switch(c, &enabled).Label("Enable " + f.Name).OnClick(func() { f.Enabled = enabled; a.applyForward(serverID, f) })
	})
	liftedDrag(c, row)
	if drag, over := ui.DragOver[forwardDrag](row); over {
		dropMarker(c, row, handle, drag.ServerID == serverID && drag.ID != f.ID)
	}
	if drag, dropped := ui.Drop[forwardDrag](row); dropped && drag.ServerID == serverID {
		a.pendingMove = &reorderMove{ServerID: serverID, ID: drag.ID, Target: f.ID, After: dropMarker(c, row, handle, false)}
	}

}
func authLabel(mode string) string {
	switch mode {
	case "password":
		return "Password"
	case "key_password":
		return "Key + password"
	default:
		return "Private key"
	}
}
