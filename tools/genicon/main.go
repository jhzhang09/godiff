// Genicon renders resources/icon.svg to resources/icon.png, the app icon,
// with MyGo's own renderer.
//
//	go run ./tools/genicon
package main

import (
	"image/png"
	"log"
	"os"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func main() {
	data, err := os.ReadFile("resources/icon.svg")
	if err != nil {
		log.Fatal(err)
	}
	svg := ui.MustParseSVG(data)
	img := ui.Render(func() {
		ui.Current().Root().Style(s.Background(s.Transparent))
		ui.Image(svg).Style(s.Width(1024), s.Height(1024))
	}, 1024, 1024, 1)
	f, err := os.Create("resources/icon.png")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}
