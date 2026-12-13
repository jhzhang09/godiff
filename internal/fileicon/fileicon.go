// Package fileicon gives files the icons of their kinds, as the file tree of
// codiff, @pierre/trees, draws them: a Go file the gopher's, a TypeScript
// file TypeScript's, each in a color of its own.
package fileicon

import (
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Icon is the icon of a kind of file.
type Icon struct {
	// Token names the kind, as go or typescript; default for the files of
	// no kind known.
	Token       string
	SVG         *ui.SVG
	Light, Dark s.Color
}

// Color is the icon's color in the light or the dark.
func (i *Icon) Color(dark bool) s.Color {
	if dark {
		return i.Dark
	}
	return i.Light
}

var (
	once  sync.Once
	icons map[string]*Icon

	// fallbackSymbols supplies SVGs for tokens referenced by byExtension or
	// byName whose symbol was omitted from the generated data.
	fallbackSymbols = map[string]string{
		"zip": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16">
  <path fill="currentColor" fill-rule="evenodd" d="M8 1v3a3 3 0 0 0 3 3h3v5.5a2.5 2.5 0 0 1-2.5 2.5h-7A2.5 2.5 0 0 1 2 12.5v-9A2.5 2.5 0 0 1 4.5 1z" opacity=".4"/>
  <path fill="currentColor" d="M9.5 1a.5.5 0 0 1 .354.146l4 4A.5.5 0 0 1 14 5.5V6h-3a2 2 0 0 1-2-2V1zM5 3h1.5v1.5H5zm1.5 1.5H8V6H6.5zM5 6h1.5v1.5H5zm1.5 1.5H8V9H6.5zM5 9.5A.5.5 0 0 1 5.5 9h2a.5.5 0 0 1 .5.5v2a.5.5 0 0 1-.5.5h-2a.5.5 0 0 1-.5-.5z"/>
</svg>`,
	}
)

func load() {
	icons = make(map[string]*Icon, len(symbols)+len(fallbackSymbols))
	addIcon := func(token, svg string) {
		light := lightColors[token]
		if light == "" {
			light = lightColors["default"]
		}
		dark := darkColors[token]
		if dark == "" {
			dark = darkColors["default"]
		}
		icons[token] = &Icon{Token: token, SVG: ui.MustParseSVG([]byte(svg)), Light: s.Hex(light), Dark: s.Hex(dark)}
	}
	for token, svg := range symbols {
		addIcon(token, svg)
	}
	for token, svg := range fallbackSymbols {
		if icons[token] == nil {
			addIcon(token, svg)
		}
	}
}

// For returns the icon of a file, by its path: by its whole name, as
// Dockerfile, else by its extensions, the longest first, as .d.ts before
// .ts.
func For(path string) *Icon {
	once.Do(load)
	if ic := icons[Token(path)]; ic != nil {
		return ic
	}
	return icons["default"]
}

// Token returns the kind of a file, by its path.
func Token(path string) string {
	name := strings.ToLower(path[strings.LastIndexByte(path, '/')+1:])
	if t, ok := byName[name]; ok {
		return t
	}
	for i := strings.IndexByte(name, '.'); i >= 0; {
		ext := name[i+1:]
		if t, ok := overrides[ext]; ok {
			return t
		}
		if t, ok := byExtension[ext]; ok {
			return t
		}
		j := strings.IndexByte(ext, '.')
		if j < 0 {
			break
		}
		i += j + 1
	}
	return "default"
}
