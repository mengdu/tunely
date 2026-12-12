package hello

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

type Hello struct {
	name  string
	count int
}

func (h *Hello) View(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Fill().Center().Gap(16).Padding(24).Children(func() {
		ui.Text(c, "tunely").FontSize(26).Bold()
		ui.TextInput(c, &h.name).Placeholder("Your name").Label("Name").Width(240)
		greeting := "Hello!"
		if h.name != "" {
			greeting = fmt.Sprintf("Hello, %s!", h.name)
		}
		ui.Text(c, greeting).TextColor(t.TextMuted)
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "−").Width(44).Clicked() {
				h.count--
			}
			ui.Textf(c, "%d", h.count).FontSize(20).Width(48).TextAlign(ui.Center)
			if ui.PrimaryButton(c, "+").Width(44).Clicked() {
				h.count++
			}
		})
	})
}
