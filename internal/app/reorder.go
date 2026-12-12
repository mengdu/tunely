package app

import (
	"github.com/egoist/mygo/ui"
	"tunely/internal/components/lucide"
	"tunely/internal/config"
)

type forwardDrag struct{ ServerID, ID string }
type serverDrag struct{ ID string }
type reorderMove struct {
	ServerID, ID, Target string
	After                bool
}

// The row/card owns the drag, so MyGo lifts its entire contents. A press
// on the grip hands movement to that ancestor after the drag threshold.
func dragGrip(c *ui.Context, source ui.Element, value any, label string, visible bool) ui.Element {
	source.Drag(nil)
	dragging := source.Dragging()
	grip := ui.ButtonBase(c).Size(14, 24).Center().Shrink(0).Label(label).Tooltip("Drag to reorder").Cursor(ui.CursorGrab)
	grip.Children(func() { ui.Icon(c, lucide.IconGripVertical).FontSize(13).TextColor(c.Theme().TextMuted) })
	held := grip.Pressed()
	if visible || dragging || held || grip.FocusVisible() {
		source.Drag(value)
	}
	if dragging {
		grip.Cursor(ui.CursorGrabbing)
	} else if !visible && !held && !grip.FocusVisible() {
		grip.Invisible()
	}
	return grip
}

func liftedDrag(c *ui.Context, source ui.Element) {
	if source.Dragging() {
		// MyGo dims the original but paints the floating copy at full node
		// opacity, above ancestor clips, with its entire subtree.
		source.Opacity(0.22).Radius(6).BorderColor(oneDark(c.Theme().Dark).Accent).
			Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, 0.24)).Cursor(ui.CursorGrabbing)
	}
}

// dropMarker uses committed geometry so error text and expanded server cards
// can have arbitrary heights. The move is applied after building the view.
func dropMarker(c *ui.Context, row ui.Element, handle *ui.Handle, show bool) bool {
	_, y, _ := row.PointerPosition()
	after := y >= handle.Bounds(c).H/2
	if show {
		color := oneDark(c.Theme().Dark).Accent
		row.DrawOver(func(p *ui.Painter, r ui.Rect) {
			top := r.Y
			if after {
				top = r.Y + r.H - 2
			}
			p.Fill(ui.Rect{X: r.X + 4, Y: top, W: r.W - 8, H: 2}, color, 1)
		})
	}
	return after
}

func moveItem[T any](items []T, id, target string, after bool, key func(T) string) bool {
	from, to := -1, -1
	for i, item := range items {
		if key(item) == id {
			from = i
		}
		if key(item) == target {
			to = i
		}
	}
	if from < 0 || to < 0 || from == to {
		return false
	}
	if after {
		to++
	}
	if from < to {
		to--
	}
	if from == to {
		return false
	}
	item := items[from]
	if from < to {
		copy(items[from:to], items[from+1:to+1])
	} else {
		copy(items[to+1:from+1], items[to:from])
	}
	items[to] = item
	return true
}
func (a *App) applyReorder() {
	move := a.pendingMove
	a.pendingMove = nil
	if move == nil {
		return
	}
	changed := false
	if move.ServerID == "" {
		changed = moveItem(a.cfg.Servers, move.ID, move.Target, move.After, func(s config.Server) string { return s.ID })
	} else if s := a.server(move.ServerID); s != nil {
		changed = moveItem(s.Forwards, move.ID, move.Target, move.After, func(f config.Forward) string { return f.ID })
	}
	if changed {
		a.save()
	}
}
