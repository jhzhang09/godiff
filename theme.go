package main

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/godiff/internal/highlight"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// palette is the colors of the review, in the light or the dark: those
// of codiff and of the diff renderer it uses.
type palette struct {
	appBg      s.Color // behind the cards
	code       s.Color // the code's own color
	lineNumber s.Color
	codeBg     s.Color // the background of the cards
	addBg      s.Color
	addGutter  s.Color
	addWord    s.Color
	addBar     s.Color
	addText    s.Color // +N counts
	delBg      s.Color
	delGutter  s.Color
	delWord    s.Color
	delBar     s.Color
	delText    s.Color
	emptySide  s.Color // the side of a split row without a line
	gapBg      s.Color // "N unmodified lines"
	gapText    s.Color
	cardBorder s.Color
	headerBg   s.Color
	pill       s.Color // the background of counts and badges
	hover      s.Color // what is under the pointer
	match      s.Color // a match of the find bar
	matchNow   s.Color // the current match
	selected   s.Color // lines chosen with j and k
	viewed     s.Color
	ref        s.Color // commit hashes and generated files
	muted      s.Color
	syntax     [highlight.NumClasses]s.Color
}

var (
	lightPalette = palette{
		appBg:      s.Hex("#f7f7f5"),
		code:       s.Hex("#111111"),
		lineNumber: s.Hex("#9a9a9a"),
		codeBg:     s.Hex("#ffffff"),
		addBg:      s.Hex("#e2f7ea"),
		addGutter:  s.Hex("#d3f3df"),
		addWord:    s.RGBA(13, 190, 78, 0.20),
		addBar:     s.Hex("#0dbe4e"),
		addText:    s.RGB(31, 122, 68),
		delBg:      s.Hex("#ffe6e8"),
		delGutter:  s.Hex("#ffd9dc"),
		delWord:    s.RGBA(255, 46, 63, 0.17),
		delBar:     s.Hex("#ff2e3f"),
		delText:    s.RGB(184, 49, 47),
		emptySide:  s.Hex("#fafafa"),
		gapBg:      s.Hex("#f4f4f4"),
		gapText:    s.Hex("#8a8a8a"),
		cardBorder: s.RGBA(17, 17, 17, 0.08),
		headerBg:   s.Hex("#ffffff"),
		pill:       s.RGBA(17, 17, 17, 0.055),
		hover:      s.RGBA(17, 17, 17, 0.06),
		match:      s.RGBA(255, 216, 92, 0.65),
		matchNow:   s.RGBA(255, 176, 46, 0.96),
		selected:   s.RGBA(61, 135, 245, 0.13),
		viewed:     s.RGB(31, 122, 68),
		ref:        s.Hex("#c56e0e"),
		muted:      s.RGBA(17, 17, 17, 0.48),
	}
	darkPalette = palette{
		appBg:      s.Hex("#141416"),
		code:       s.Hex("#c8c8c8"),
		lineNumber: s.Hex("#6c6c6c"),
		codeBg:     s.Hex("#18181b"),
		addBg:      s.Hex("#22382a"),
		addGutter:  s.Hex("#2a4632"),
		addWord:    s.RGBA(94, 204, 113, 0.22),
		addBar:     s.Hex("#5ecc71"),
		addText:    s.RGB(111, 208, 148),
		delBg:      s.Hex("#40262a"),
		delGutter:  s.Hex("#52302f"),
		delWord:    s.RGBA(255, 103, 98, 0.24),
		delBar:     s.Hex("#ff6762"),
		delText:    s.RGB(238, 126, 126),
		emptySide:  s.Hex("#1c1c20"),
		gapBg:      s.Hex("#202024"),
		gapText:    s.Hex("#8a8a8a"),
		cardBorder: s.RGBA(255, 255, 255, 0.08),
		headerBg:   s.Hex("#1b1b1e"),
		pill:       s.RGBA(255, 255, 255, 0.07),
		hover:      s.RGBA(255, 255, 255, 0.08),
		match:      s.RGBA(255, 216, 92, 0.38),
		matchNow:   s.RGBA(255, 176, 46, 0.80),
		selected:   s.RGBA(90, 150, 255, 0.12),
		viewed:     s.RGB(111, 208, 148),
		ref:        s.Hex("#eb9a3d"),
		muted:      s.RGBA(230, 230, 230, 0.48),
	}
	lightEditorTheme *editor.Theme
	darkEditorTheme  *editor.Theme
	adaptivePal      palette
)

func init() {
	// Licht and Dunkel, codiff's themes.
	light := map[highlight.Class]string{
		highlight.Comment: "#919191", highlight.Preproc: "#adadad", highlight.Keyword: "#352de3",
		highlight.Type: "#c56e0e", highlight.LangConst: "#626fc9", highlight.Function: "#284181",
		highlight.ClassName: "#bb28c7", highlight.Exception: "#f93232", highlight.Number: "#dd3c2f",
		highlight.String: "#00a33f", highlight.Escape: "#00a33f", highlight.Regexp: "#699d36",
		highlight.Tag: "#0072c8", highlight.Attribute: "#0072c8", highlight.Property: "#444444",
		highlight.Heading: "#111111", highlight.Inserted: "#1a7f37", highlight.Deleted: "#c4232e",
	}
	dark := map[highlight.Class]string{
		highlight.Comment: "#919191", highlight.Preproc: "#adadad", highlight.Keyword: "#6a93cf",
		highlight.Type: "#eb9a3d", highlight.LangConst: "#7b8cfd", highlight.Function: "#7b8cfd",
		highlight.ClassName: "#f06efb", highlight.Exception: "#f93232", highlight.Number: "#db584d",
		highlight.String: "#52ce81", highlight.Escape: "#52ce81", highlight.Regexp: "#699d36",
		highlight.Tag: "#6a93cf", highlight.Attribute: "#6a93cf", highlight.Property: "#c8c8c8",
		highlight.Heading: "#e8e8e8", highlight.Inserted: "#56d364", highlight.Deleted: "#ff7b72",
	}
	lightPalette.syntax[highlight.Plain] = lightPalette.code
	darkPalette.syntax[highlight.Plain] = darkPalette.code
	for k, v := range light {
		lightPalette.syntax[k] = s.Hex(v)
	}
	for k, v := range dark {
		darkPalette.syntax[k] = s.Hex(v)
	}
	lightEditorTheme = buildEditorTheme(ui.LightTheme(), &lightPalette)
	darkEditorTheme = buildEditorTheme(ui.DarkTheme(), &darkPalette)
	adaptivePal = buildAdaptivePalette(lightPalette, darkPalette)
}

func buildAdaptivePalette(l, d palette) palette {
	ld := s.LightDark
	p := palette{
		appBg:      ld(l.appBg, d.appBg),
		code:       ld(l.code, d.code),
		lineNumber: ld(l.lineNumber, d.lineNumber),
		codeBg:     ld(l.codeBg, d.codeBg),
		addBg:      ld(l.addBg, d.addBg),
		addGutter:  ld(l.addGutter, d.addGutter),
		addWord:    ld(l.addWord, d.addWord),
		addBar:     ld(l.addBar, d.addBar),
		addText:    ld(l.addText, d.addText),
		delBg:      ld(l.delBg, d.delBg),
		delGutter:  ld(l.delGutter, d.delGutter),
		delWord:    ld(l.delWord, d.delWord),
		delBar:     ld(l.delBar, d.delBar),
		delText:    ld(l.delText, d.delText),
		emptySide:  ld(l.emptySide, d.emptySide),
		gapBg:      ld(l.gapBg, d.gapBg),
		gapText:    ld(l.gapText, d.gapText),
		cardBorder: ld(l.cardBorder, d.cardBorder),
		headerBg:   ld(l.headerBg, d.headerBg),
		pill:       ld(l.pill, d.pill),
		hover:      ld(l.hover, d.hover),
		match:      ld(l.match, d.match),
		matchNow:   ld(l.matchNow, d.matchNow),
		selected:   ld(l.selected, d.selected),
		viewed:     ld(l.viewed, d.viewed),
		ref:        ld(l.ref, d.ref),
		muted:      ld(l.muted, d.muted),
	}
	for i := range p.syntax {
		p.syntax[i] = ld(l.syntax[i], d.syntax[i])
	}
	return p
}

func buildEditorTheme(t *ui.Theme, p *palette) *editor.Theme {
	et := editor.DefaultTheme(t)
	et.Background = p.codeBg
	et.Text = p.code
	et.LineNumber = p.lineNumber
	et.Added = p.addBar
	et.Deleted = p.delBar
	et.Tokens[editor.TokenComment] = editor.TokenStyle{Color: p.syntax[highlight.Comment]}
	et.Tokens[editor.TokenKeyword] = editor.TokenStyle{Color: p.syntax[highlight.Keyword]}
	et.Tokens[editor.TokenOperator] = editor.TokenStyle{Color: p.syntax[highlight.Keyword]}
	et.Tokens[editor.TokenType] = editor.TokenStyle{Color: p.syntax[highlight.Type]}
	et.Tokens[editor.TokenConstant] = editor.TokenStyle{Color: p.syntax[highlight.LangConst]}
	et.Tokens[editor.TokenFunction] = editor.TokenStyle{Color: p.syntax[highlight.Function]}
	et.Tokens[editor.TokenMeta] = editor.TokenStyle{Color: p.syntax[highlight.Preproc]}
	et.Tokens[editor.TokenNumber] = editor.TokenStyle{Color: p.syntax[highlight.Number]}
	et.Tokens[editor.TokenString] = editor.TokenStyle{Color: p.syntax[highlight.String]}
	et.Tokens[editor.TokenEscape] = editor.TokenStyle{Color: p.syntax[highlight.Escape]}
	et.Tokens[editor.TokenRegexp] = editor.TokenStyle{Color: p.syntax[highlight.Regexp]}
	et.Tokens[editor.TokenTag] = editor.TokenStyle{Color: p.syntax[highlight.Tag]}
	et.Tokens[editor.TokenAttribute] = editor.TokenStyle{Color: p.syntax[highlight.Attribute]}
	et.Tokens[editor.TokenProperty] = editor.TokenStyle{Color: p.syntax[highlight.Property]}
	et.Tokens[editor.TokenHeading] = editor.TokenStyle{Color: p.syntax[highlight.Heading], Bold: true}
	et.Tokens[editor.TokenInserted] = editor.TokenStyle{Color: p.syntax[highlight.Inserted]}
	et.Tokens[editor.TokenDeleted] = editor.TokenStyle{Color: p.syntax[highlight.Deleted]}
	return et
}

func paletteFor(*ui.Theme) *palette {
	return &adaptivePal
}

func paintPaletteFor(t *ui.Theme) *palette {
	if t != nil && t.Dark {
		return &darkPalette
	}
	return &lightPalette
}

func editorThemeFor(t *ui.Theme) *editor.Theme {
	if t.Dark {
		return darkEditorTheme
	}
	return lightEditorTheme
}

// dynamicPalette returns a light/dark color pair via style.LightDark.
func lightDark(l, d s.Color) s.Color {
	return s.LightDark(l, d)
}

// markdownOptions returns shared markdown rendering options with clickable
// file:line code links, Mermaid diagram rendering, and local image loading.
func (w *window) markdownOptions() *markdown.Options {
	var loadImg func(string) (ui.ImageSource, error)
	if w.source.kind == sourcePlan && w.planPath != nil && w.planPath.Peek() != "" {
		loadImg = markdown.FileImages(filepath.Dir(w.planPath.Peek()))
	} else if w.repo != nil {
		loadImg = markdown.FileImages(w.repo.Root)
	}
	return &markdown.Options{
		LoadImage: loadImg,
		Code: map[string]func(*markdown.CodeBlockView){
			"mermaid": renderMermaidBlock,
		},
		CodeLink: func(code string) (string, bool) {
			path, line := parseCodeRef(code)
			if path == "" || !w.hasFilePath(path) {
				return "", false
			}
			if line > 0 {
				return "godiff://file/" + path + "#" + strconv.Itoa(line), true
			}
			return "godiff://file/" + path, true
		},
		OnLink: func(dest string) {
			if rest, ok := strings.CutPrefix(dest, "godiff://file/"); ok {
				path, lineStr, hasLine := strings.Cut(rest, "#")
				line := 0
				if hasLine {
					line, _ = strconv.Atoi(lineStr)
				}
				w.jumpToFileLine(path, line)
				return
			}
			if c := ui.Current(); c != nil {
				c.OpenURL(dest)
			}
		},
	}
}

func parseCodeRef(code string) (string, int) {
	code = strings.TrimSpace(code)
	if code == "" || strings.ContainsAny(code, " \t\n") {
		return "", 0
	}
	path, lineStr, hasColon := strings.Cut(code, ":")
	line := 0
	if hasColon {
		n, err := strconv.Atoi(lineStr)
		if err != nil || n <= 0 {
			return "", 0
		}
		line = n
	}
	if !strings.Contains(path, ".") && !strings.Contains(path, "/") {
		return "", 0
	}
	return path, line
}
