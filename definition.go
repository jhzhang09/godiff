package main

import (
	"fmt"
	"path/filepath"
	"unicode"

	"github.com/egoist/godiff/internal/symbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// lookupDefinition searches the repository for likely definitions of symbol
// and opens the definition dialog.
func (w *window) lookupDefinition(currentFile, symbol string) {
	if symbol == "" || w.repo == nil {
		return
	}
	matches := symbols.Find(w.repo.Root, currentFile, symbol)
	w.defSymbol.Set(symbol)
	w.defMatches.Set(matches)
	if len(matches) > 0 {
		w.defSel.Set(0)
	}
	w.defOpen.Set(true)
}

// lookupDefinitionAtCursor extracts the identifier under the active caret of
// f's DiffState and opens definition lookup.
func (w *window) lookupDefinitionAtCursor(f *fileState) {
	if f == nil || f.diffState == nil {
		return
	}
	d := f.diffState
	buf := d.New
	if d.ActiveSide() == editor.DiffOld {
		buf = d.Old
	}
	if buf == nil {
		return
	}
	sym := wordAtOffset(buf.String(), d.Cursor())
	if sym == "" {
		w.toast("Place caret on an identifier to look up its definition")
		return
	}
	w.lookupDefinition(f.Path, sym)
}

func wordAtOffset(text string, off int) string {
	if off < 0 || off > len(text) || len(text) == 0 {
		return ""
	}
	isWord := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_' || (b >= 0x80 && unicode.IsLetter(rune(b)))
	}
	if off == len(text) || !isWord(text[off]) {
		if off > 0 && isWord(text[off-1]) {
			off--
		} else {
			return ""
		}
	}
	start := off
	for start > 0 && isWord(text[start-1]) {
		start--
	}
	end := off + 1
	for end < len(text) && isWord(text[end]) {
		end++
	}
	return text[start:end]
}

// definitionDialog renders the lightweight definition lookup modal.
func (w *window) definitionDialog() {
	ui.Dialog(w.defOpen, func(panel ui.Element) {
		panel.Style(s.Width(680), s.MaxWidth(760), s.Padding(16), s.Gap(12), s.Radius(12),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(func() string {
					return fmt.Sprintf("Definition: %s", w.defSymbol.Get())
				}).Style(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1))
				ui.Button("Close").OnClick(func() { w.defOpen.Set(false) })
			})
			ui.Show(func() bool { return len(w.defMatches.Get()) == 0 }, func() {
				ui.Text("No local definitions found in this repository.").
					Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted), s.Padding(12, 0))
			}, func() {
				ui.Column().Style(s.Gap(6), s.MaxHeight(200), s.Overflow(s.Scroll)).Children(func() {
					ui.For(w.defMatches, func(loc symbols.Location) string {
						return fmt.Sprintf("%s:%d", loc.Path, loc.Line)
					}, func(loc symbols.Location) {
						ui.Row().Style(s.Padding(8, 10), s.Radius(8), s.Gap(8), s.Align(s.Center),
							s.Background(func() s.Color {
								ms := w.defMatches.Get()
								idx := w.defSel.Get()
								if idx >= 0 && idx < len(ms) && ms[idx].Path == loc.Path && ms[idx].Line == loc.Line {
									return s.Palette.Accent.Alpha(0.14)
								}
								return s.Transparent
							}),
							s.Hover(s.Background(s.Palette.SurfaceHover)),
						).OnClick(func() {
							for i, m := range w.defMatches.Peek() {
								if m.Path == loc.Path && m.Line == loc.Line {
									w.defSel.Set(i)
									break
								}
							}
						}).Children(func() {
							ui.Text(loc.Kind).Style(s.FontSize(11), s.FontWeight(s.Semibold),
								s.Padding(2, 6), s.Radius(5), s.Background(s.Palette.Surface),
								s.TextColor(s.Palette.Accent))
							ui.Text(fmt.Sprintf("%s:%d", loc.Path, loc.Line)).
								Style(s.Font(w.codeFont()), s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1))
						})
					})
				})
				ui.Dynamic(func() {
					ms := w.defMatches.Get()
					idx := w.defSel.Get()
					if idx < 0 || idx >= len(ms) {
						return
					}
					loc := ms[idx]
					buf := editor.NewBuffer(loc.Snippet)
					buf.SetLanguage(editor.LanguageFor(loc.Path))
					st := &editor.State{
						Buffer:         buf,
						ReadOnly:       true,
						FitContent:     true,
						LineNumbers:    editor.LineNumbersOff,
						Font:           editor.Font{Family: w.codeFont(), Size: w.codeSize()},
						Theme:          editorThemeFor(ui.Current().Theme()),
						NoScrollbars:   true,
						NoActiveLine:   true,
					}
					ui.Box().Style(s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Overflow(s.Clip)).Children(func() {
						editor.View(st).Style(s.Width(s.Fill))
					})
					ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
						if w.hasFilePath(loc.Path) {
							ui.Button("Jump in Diff").OnClick(func() {
								w.defOpen.Set(false)
								w.jumpToFileLine(loc.Path, loc.Line)
							})
						}
						ui.PrimaryButton("Open in Editor").OnClick(func() {
							w.defOpen.Set(false)
							abs := filepath.Join(w.repo.Root, filepath.FromSlash(loc.Path))
							go openEditor(w.settingsSnapshot().EditorCommand, w.repo.Root, abs, loc.Line)
						})
					})
				})
			})
		})
	})
}
