package main

import (
	"fmt"
	"image/png"
	"log"
	"os"
	"path"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo/ui"
)

func CurrentDir() string {
	_, filename, _, _ := runtime.Caller(1)
	return path.Dir(filename)
}

func main() {
	f, err := os.Open(filepath.Join(CurrentDir(), "icon.png"))
	if err != nil {
		log.Fatal(err)
	}
	art, err := png.Decode(f)
	f.Close()
	if err != nil {
		log.Fatal(err)
	}

	isDev := len(os.Args) > 1 && os.Args[1] == "dev"
	bitmap := ui.NewBitmap(art)
	view := func(c *ui.Context) {
		c.Root().Background(ui.Transparent)
		ui.Column(c).Fill().Center().Children(func() {
			// The macOS icon grid: an 824 DIP squircle on a 1024 canvas.
			tile := ui.Column(c).Size(824, 824).Radius(185).Clip()
			if isDev {
				tile.LinearGradient(ui.LinearGradient{
					From:  ui.Hex("#FFFFFF"),
					To:    ui.Hex("#EBF0F8"),
					Angle: 180,
					Oklab: true,
				}).
					Border(2, ui.RGBA(15, 23, 42, 0.06)).
					InsetShadow(0, 2, 3, 0, ui.RGBA(255, 255, 255, 0.90)).
					InsetShadow(0, -4, 12, 0, ui.RGBA(140, 158, 190, 0.22))
			} else {
				tile.LinearGradient(ui.LinearGradient{
					From:  ui.Hex("#171C28"),
					To:    ui.Hex("#0B0D14"),
					Angle: 180,
					Oklab: true,
				}).
					Border(2, ui.RGBA(255, 255, 255, 0.08)).
					InsetShadow(0, 2, 3, 0, ui.RGBA(255, 255, 255, 0.14)).
					InsetShadow(0, -3, 8, 0, ui.RGBA(0, 0, 0, 0.45))
			}
			tile.Children(func() {
				if !isDev {
					// Soft ambient glow behind the logo so dark folds stay legible on obsidian.
					ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).
						RadialGradient(ui.RadialGradient{
							Center: ui.Point{X: 0.44, Y: 0.46},
							Radius: 440,
							Oklab:  true,
							Stops: []ui.GradientStop{
								{Color: ui.RGBA(28, 108, 224, 0.28), At: 0},
								{Color: ui.RGBA(28, 108, 224, 0.08), At: 0.55},
								{Color: ui.Transparent, At: 1},
							},
						})
					ui.Column(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).
						RadialGradient(ui.RadialGradient{
							Center: ui.Point{X: 0.64, Y: 0.62},
							Radius: 340,
							Oklab:  true,
							Stops: []ui.GradientStop{
								{Color: ui.RGBA(126, 62, 232, 0.24), At: 0},
								{Color: ui.RGBA(126, 62, 232, 0.06), At: 0.55},
								{Color: ui.Transparent, At: 1},
							},
						})
				}
				// Compensate for the source art's slight rightward weight (74px left vs 37px right).
				ui.Column(c).Fill().Center().
					PaddingTop(92).PaddingBottom(92).
					PaddingLeft(82).PaddingRight(82).
					Children(func() {
						ui.Image(c, bitmap).Fit(ui.Contain)
					})
			})
		})
	}
	img := ui.Render(view, 1024, 1024, 1)
	iconName := "icon.png"
	if isDev {
		iconName = "icon-dev.png"
	}

	out, err := os.Create(filepath.Join(CurrentDir(), fmt.Sprintf("../../resources/%s", iconName)))
	if err != nil {
		log.Fatal(err)
	}
	defer out.Close()

	// An *image.RGBA encodes as an 8-bit PNG; macOS 26 frames an icns of
	// 16-bit ones as a legacy icon.
	if err := png.Encode(out, img); err != nil {
		log.Fatal(err)
	}
}
