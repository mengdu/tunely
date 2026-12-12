package app

import "github.com/egoist/mygo/ui"

// MyGo rounds borders to at least one device pixel: 0.5pt on Retina,
// automatically one pixel on displays with a scale factor of one.
const defaultBorderWidth float32 = 0.5

// One Dark Pro and One Light colors follow Duckcat's palettes and
// Palette.ApplyUI. Text accents are deliberately separate from button fills.
type palette struct {
	UI                          ui.Theme
	Chrome, Panel, Accent       ui.Color
	ServerHeader, ServerToolbar ui.Color
}

func oneDark(dark bool) palette {
	p := palette{UI: *ui.LightTheme(), Chrome: ui.Hex("#f0f0f0"), Panel: ui.Hex("#ffffff"), Accent: ui.Hex("#4078f2"), ServerHeader: ui.Hex("#f0f0f0"), ServerToolbar: ui.Hex("#e9edf4")}
	t := &p.UI
	if dark {
		*t = *ui.DarkTheme()
		p.Chrome, p.Panel, p.Accent = ui.Hex("#21252b"), ui.Hex("#282c34"), ui.Hex("#61afef")
		p.ServerHeader, p.ServerToolbar = ui.Hex("#2c313a"), ui.Hex("#21252b")
		t.Background = ui.Hex("#282c34")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#1d1f23"), ui.Hex("#323842"), ui.Hex("#323842")
		t.Border = ui.Hex("#181a1f")
		t.Text, t.TextMuted = ui.Hex("#abb2bf"), ui.Hex("#7f848e")
		t.Accent, t.AccentText = ui.Hex("#404754"), ui.Hex("#d7dae0")
		t.AccentHover, t.AccentPressed = t.Accent.Mix(ui.Hex("#ffffff"), 0.1), t.Accent.Mix(ui.Hex("#000000"), 0.15)
		t.Danger, t.Warning, t.Success = ui.Hex("#e06c75"), ui.Hex("#d19a66"), ui.Hex("#98c379")
		t.Selection, t.Focus = ui.Hex("#677696").Alpha(float32(0x60)/255), p.Accent.Alpha(float32(0x80)/255)
		t.Scrollbar = ui.Hex("#4e5666").Alpha(float32(0x60) / 255)
		t.Inverse, t.InverseText = ui.Hex("#21252b"), ui.Hex("#abb2bf")
	} else {
		t.Background = ui.Hex("#fafafa")
		t.Surface, t.SurfaceHover, t.SurfacePressed = ui.Hex("#ffffff"), ui.Hex("#e9edf4"), ui.Hex("#dce3ef")
		t.Border = ui.Hex("#d4d4d4")
		t.Text, t.TextMuted = ui.Hex("#383a42"), ui.Hex("#696c77")
		t.Accent, t.AccentText = ui.Hex("#315fc4"), ui.Hex("#ffffff")
		t.AccentHover, t.AccentPressed = t.Accent.Mix(ui.Hex("#000000"), 0.1), t.Accent.Mix(ui.Hex("#000000"), 0.22)
		t.Danger, t.Warning, t.Success = ui.Hex("#ca1243"), ui.Hex("#986801"), ui.Hex("#388a34")
		t.Selection, t.Focus = p.Accent.Alpha(float32(0x33)/255), p.Accent.Alpha(float32(0x80)/255)
		t.Scrollbar = ui.Hex("#383a42").Alpha(float32(0x33) / 255)
		t.Inverse, t.InverseText = ui.Hex("#ffffff"), ui.Hex("#383a42")
	}
	t.Radius, t.FontSize, t.Spacing = 5, 12, 2.5
	t.ScrollbarStyle = ui.ScrollbarStyle{TrackWidth: 8, ThumbWidth: 4}
	t.InactiveAccent = t.Accent
	return p
}

func (a *App) palette(c *ui.Context) palette {
	dark := c.Theme().Dark
	switch a.cfg.Appearance.Appearance {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	p := oneDark(dark)
	c.SetTheme(&p.UI)
	return p
}
