package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/godiff/internal/highlight"
	"github.com/egoist/godiff/internal/zedtheme"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// palette is the colors of the review, in the light or the dark: those
// of codiff and of the diff renderer it uses.
type palette struct {
	appBg           s.Color // behind the cards
	code            s.Color // the code's own color
	lineNumber      s.Color
	codeBg          s.Color // the background of the cards
	addBg           s.Color
	addGutter       s.Color
	addWord         s.Color
	addBar          s.Color
	addText         s.Color // +N counts
	delBg           s.Color
	delGutter       s.Color
	delWord         s.Color
	delBar          s.Color
	delText         s.Color
	emptySide       s.Color // the side of a split row without a line
	gapBg           s.Color // "N unmodified lines"
	gapText         s.Color
	cardBorder      s.Color
	headerBg        s.Color
	pill            s.Color // the background of counts and badges
	hover           s.Color // what is under the pointer
	match           s.Color // a match of the find bar
	matchNow        s.Color // the current match
	selected        s.Color // lines chosen with j and k
	viewed          s.Color
	ref             s.Color // commit hashes and generated files
	muted           s.Color
	sidebarBg       s.Color // frosted-mist sidebar surface
	rowSelected     s.Color // Roost .glide selection pill
	surfaceElevated s.Color // active tab pill / elevated card
	lineSubtle      s.Color // hairline divider
	violet          s.Color // Roost violet accent
	inkPrimary      s.Color // high-contrast Roost ink
	shadowHair      s.Color // hairline elevation under cards and rows
	shadowSoft      s.Color // raised empty-state cards
	shadowThumb     s.Color // the selected segment of a segmented control
	shadowDialog    s.Color // dialogs and other floating surfaces
	blue            s.Color // commit-graph lanes, AI note markers, image split line
	green           s.Color
	purple          s.Color // also the remote-branch ref badge
	orange          s.Color
	red             s.Color
	teal            s.Color
	merged          s.Color // the "Merged" pull-request badge
	syntax          [highlight.NumClasses]s.Color
}

var (
	lightPalette = palette{
		appBg:           s.Hex("#e9ecf1"),
		code:            s.Hex("#101217"),
		lineNumber:      s.Hex("#8b93a1"),
		codeBg:          s.Hex("#ffffff"),
		addBg:           s.Hex("#e7f6f1"),
		addGutter:       s.Hex("#d4efe5"),
		addWord:         s.RGBA(21, 162, 133, 0.20),
		addBar:          s.Hex("#15a285"),
		addText:         s.Hex("#117a65"),
		delBg:           s.Hex("#fdeceb"),
		delGutter:       s.Hex("#fad9d7"),
		delWord:         s.RGBA(236, 78, 61, 0.17),
		delBar:          s.Hex("#ec4e3d"),
		delText:         s.Hex("#c03428"),
		emptySide:       s.Hex("#fbfbfa"),
		gapBg:           s.Hex("#eceef3"),
		gapText:         s.Hex("#57606f"),
		cardBorder:      s.Hex("#d3d9e2"),
		headerBg:        s.Hex("#ffffff"),
		pill:            s.RGBA(16, 18, 23, 0.07),
		hover:           s.RGBA(16, 18, 23, 0.06),
		match:           s.RGBA(255, 216, 74, 0.55),
		matchNow:        s.RGBA(255, 176, 46, 0.92),
		selected:        s.RGBA(47, 111, 235, 0.12),
		viewed:          s.Hex("#15a285"),
		ref:             s.Hex("#d98218"),
		muted:           s.Hex("#57606f"),
		sidebarBg:       s.RGBA(244, 246, 250, 0.94),
		rowSelected:     s.Hex("#dfe7f3"),
		surfaceElevated: s.Hex("#ffffff"),
		lineSubtle:      s.Hex("#dde2eb"),
		violet:          s.Hex("#7357f1"),
		inkPrimary:      s.Hex("#101217"),
		shadowHair:      s.RGBA(14, 20, 48, 0.08),
		shadowSoft:      s.RGBA(0, 0, 0, 0.07),
		shadowThumb:     s.RGBA(0, 0, 0, 0.14),
		shadowDialog:    s.RGBA(14, 20, 48, 0.26),
		blue:            s.Hex("#3d87f5"),
		green:           s.Hex("#28a745"),
		purple:          s.Hex("#a371f7"),
		orange:          s.Hex("#e39b3d"),
		red:             s.Hex("#e05d6f"),
		teal:            s.Hex("#2bbac5"),
		merged:          s.Hex("#8250df"),
	}
	darkPalette = palette{
		appBg:           s.Hex("#16171b"),
		code:            s.Hex("#dcdde3"),
		lineNumber:      s.Hex("#7d7f8a"),
		codeBg:          s.Hex("#1e1f23"),
		addBg:           s.Hex("#1b312c"),
		addGutter:       s.Hex("#223e37"),
		addWord:         s.RGBA(63, 208, 168, 0.22),
		addBar:          s.Hex("#3fd0a8"),
		addText:         s.Hex("#4dd8b1"),
		delBg:           s.Hex("#392326"),
		delGutter:       s.Hex("#4a2b2f"),
		delWord:         s.RGBA(255, 111, 97, 0.24),
		delBar:          s.Hex("#ff6f61"),
		delText:         s.Hex("#ff8578"),
		emptySide:       s.Hex("#1a1b1f"),
		gapBg:           s.Hex("#222328"),
		gapText:         s.Hex("#acaeb8"),
		cardBorder:      s.Hex("#3b3e48"),
		headerBg:        s.Hex("#1e1f23"),
		pill:            s.RGBA(255, 255, 255, 0.08),
		hover:           s.RGBA(255, 255, 255, 0.055),
		match:           s.RGBA(255, 216, 74, 0.35),
		matchNow:        s.RGBA(255, 176, 46, 0.80),
		selected:        s.RGBA(88, 147, 255, 0.14),
		viewed:          s.Hex("#3fd0a8"),
		ref:             s.Hex("#f5b84a"),
		muted:           s.Hex("#acaeb8"),
		sidebarBg:       s.RGBA(30, 31, 38, 0.94),
		rowSelected:     s.Hex("#34466a"),
		surfaceElevated: s.Hex("#2a2b32"),
		lineSubtle:      s.Hex("#343742"),
		violet:          s.Hex("#a08bff"),
		inkPrimary:      s.Hex("#ececf0"),
		shadowHair:      s.RGBA(14, 20, 48, 0.05),
		shadowSoft:      s.RGBA(0, 0, 0, 0.06),
		shadowThumb:     s.RGBA(0, 0, 0, 0.12),
		shadowDialog:    s.RGBA(14, 20, 48, 0.24),
		blue:            s.Hex("#3d87f5"),
		green:           s.Hex("#28a745"),
		purple:          s.Hex("#a371f7"),
		orange:          s.Hex("#e39b3d"),
		red:             s.Hex("#e05d6f"),
		teal:            s.Hex("#2bbac5"),
		merged:          s.Hex("#8250df"),
	}
	lightEditorTheme *editor.Theme
	darkEditorTheme  *editor.Theme
	adaptivePal      palette
	curatedThemes    map[string]*editor.Theme
	zedThemeMu       sync.Mutex
	zedThemeCache    = map[string]*editor.Theme{}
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
	lightEditorTheme = buildEditorTheme(roostLightTheme(), &lightPalette)
	darkEditorTheme = buildEditorTheme(roostDarkTheme(), &darkPalette)
	adaptivePal = buildAdaptivePalette(lightPalette, darkPalette)
	curatedThemes = buildCuratedEditorThemes()
}

func roostLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Background = s.Hex("#e9ecf1")
	t.Surface = s.Hex("#ffffff")
	t.SurfaceHover = s.Hex("#edf0f5")
	t.SurfacePressed = s.Hex("#e2e7f0")
	t.Border = s.Hex("#ccd3df")
	t.BorderStrong = s.Hex("#aeb8c8")
	t.Text = s.Hex("#101217")
	t.TextMuted = s.Hex("#57606f")
	t.Accent = s.Hex("#0d7a5f")
	t.AccentHover = s.Hex("#0b6650")
	t.AccentPressed = s.Hex("#09543f")
	t.AccentText = s.Hex("#ffffff")
	t.Danger = s.Hex("#dc3545")
	t.Warning = s.Hex("#d98218")
	t.Success = s.Hex("#15a285")
	t.Inverse = s.RGBA(16, 18, 23, 0.94)
	t.InverseText = s.Hex("#f6f6f3")
	t.Radius = 8
	return t
}

func roostDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Dark = true
	t.Background = s.Hex("#16171b")
	t.Surface = s.Hex("#23242a")
	t.SurfaceHover = s.Hex("#2c2e36")
	t.SurfacePressed = s.Hex("#353742")
	t.Border = s.Hex("#3b3e48")
	t.BorderStrong = s.Hex("#4c505f")
	t.Text = s.Hex("#ececf0")
	t.TextMuted = s.Hex("#acaeb8")
	t.Accent = s.Hex("#3ec79f")
	t.AccentHover = s.Hex("#57d3ae")
	t.AccentPressed = s.Hex("#2cb28c")
	t.AccentText = s.Hex("#052e24")
	t.Danger = s.Hex("#ff6f61")
	t.Warning = s.Hex("#f5b84a")
	t.Success = s.Hex("#3fd0a8")
	t.Inverse = s.RGBA(44, 45, 52, 0.97)
	t.InverseText = s.Hex("#ececf0")
	t.Radius = 8
	return t
}

func buildCuratedEditorThemes() map[string]*editor.Theme {
	makeSyn := func(base *editor.Theme, bg, txt, ln, added, deleted string, tok map[editor.TokenKind]string) *editor.Theme {
		et := editor.DefaultTheme(ui.LightTheme())
		if base == darkEditorTheme {
			et = editor.DefaultTheme(ui.DarkTheme())
		}
		*et = *base
		for k, hex := range tok {
			et.Tokens[k] = editor.TokenStyle{Color: s.Hex(hex)}
		}
		if bg != "" {
			et.Background = s.Hex(bg)
		}
		if txt != "" {
			et.Text = s.Hex(txt)
		}
		if ln != "" {
			et.LineNumber = s.Hex(ln)
		}
		if added != "" {
			et.Added = s.Hex(added)
		}
		if deleted != "" {
			et.Deleted = s.Hex(deleted)
		}
		return et
	}
	return map[string]*editor.Theme{
		"github:light": makeSyn(lightEditorTheme, "#ffffff", "#24292f", "#8c959f", "#1a7f37", "#cf222e", map[editor.TokenKind]string{
			editor.TokenComment: "#6e7781", editor.TokenKeyword: "#cf222e", editor.TokenOperator: "#cf222e",
			editor.TokenType: "#953800", editor.TokenConstant: "#0550ae", editor.TokenFunction: "#8250df",
			editor.TokenNumber: "#0550ae", editor.TokenString: "#0a3069", editor.TokenTag: "#116329",
		}),
		"github:dark": makeSyn(darkEditorTheme, "#0d1117", "#e6edf3", "#6e7681", "#3fb950", "#f85149", map[editor.TokenKind]string{
			editor.TokenComment: "#8b949e", editor.TokenKeyword: "#ff7b72", editor.TokenOperator: "#ff7b72",
			editor.TokenType: "#ffa657", editor.TokenConstant: "#79c0ff", editor.TokenFunction: "#d2a8ff",
			editor.TokenNumber: "#79c0ff", editor.TokenString: "#a5d6ff", editor.TokenTag: "#7ee787",
		}),
		"catppuccin:light": makeSyn(lightEditorTheme, "#eff1f5", "#4c4f69", "#8c8fa1", "#40a02b", "#d20f39", map[editor.TokenKind]string{
			editor.TokenComment: "#9ca0b0", editor.TokenKeyword: "#8839ef", editor.TokenOperator: "#04a5e5",
			editor.TokenType: "#df8e1d", editor.TokenConstant: "#fe640b", editor.TokenFunction: "#1e66f5",
			editor.TokenNumber: "#fe640b", editor.TokenString: "#40a02b", editor.TokenTag: "#1e66f5",
		}),
		"catppuccin:dark": makeSyn(darkEditorTheme, "#1e1e2e", "#cdd6f4", "#6c7086", "#a6e3a1", "#f38ba8", map[editor.TokenKind]string{
			editor.TokenComment: "#6c7086", editor.TokenKeyword: "#cba6f7", editor.TokenOperator: "#89dceb",
			editor.TokenType: "#f9e2af", editor.TokenConstant: "#fab387", editor.TokenFunction: "#89b4fa",
			editor.TokenNumber: "#fab387", editor.TokenString: "#a6e3a1", editor.TokenTag: "#89b4fa",
		}),
		"tokyo-night:light": makeSyn(lightEditorTheme, "#e1e2e7", "#3760bf", "#848cb5", "#587539", "#f52a65", map[editor.TokenKind]string{
			editor.TokenComment: "#848cb5", editor.TokenKeyword: "#9854f1", editor.TokenOperator: "#006a83",
			editor.TokenType: "#8c6c3e", editor.TokenConstant: "#b15c00", editor.TokenFunction: "#2e7de9",
			editor.TokenNumber: "#b15c00", editor.TokenString: "#587539", editor.TokenTag: "#f52a65",
		}),
		"tokyo-night:dark": makeSyn(darkEditorTheme, "#24283b", "#c0caf5", "#565f89", "#9ece6a", "#f7768e", map[editor.TokenKind]string{
			editor.TokenComment: "#565f89", editor.TokenKeyword: "#bb9af7", editor.TokenOperator: "#89ddff",
			editor.TokenType: "#2ac3de", editor.TokenConstant: "#ff9e64", editor.TokenFunction: "#7aa2f7",
			editor.TokenNumber: "#ff9e64", editor.TokenString: "#9ece6a", editor.TokenTag: "#f7768e",
		}),
	}
}

func buildAdaptivePalette(l, d palette) palette {
	ld := s.LightDark
	p := palette{
		appBg:           ld(l.appBg, d.appBg),
		code:            ld(l.code, d.code),
		lineNumber:      ld(l.lineNumber, d.lineNumber),
		codeBg:          ld(l.codeBg, d.codeBg),
		addBg:           ld(l.addBg, d.addBg),
		addGutter:       ld(l.addGutter, d.addGutter),
		addWord:         ld(l.addWord, d.addWord),
		addBar:          ld(l.addBar, d.addBar),
		addText:         ld(l.addText, d.addText),
		delBg:           ld(l.delBg, d.delBg),
		delGutter:       ld(l.delGutter, d.delGutter),
		delWord:         ld(l.delWord, d.delWord),
		delBar:          ld(l.delBar, d.delBar),
		delText:         ld(l.delText, d.delText),
		emptySide:       ld(l.emptySide, d.emptySide),
		gapBg:           ld(l.gapBg, d.gapBg),
		gapText:         ld(l.gapText, d.gapText),
		cardBorder:      ld(l.cardBorder, d.cardBorder),
		headerBg:        ld(l.headerBg, d.headerBg),
		pill:            ld(l.pill, d.pill),
		hover:           ld(l.hover, d.hover),
		match:           ld(l.match, d.match),
		matchNow:        ld(l.matchNow, d.matchNow),
		selected:        ld(l.selected, d.selected),
		viewed:          ld(l.viewed, d.viewed),
		ref:             ld(l.ref, d.ref),
		muted:           ld(l.muted, d.muted),
		sidebarBg:       ld(l.sidebarBg, d.sidebarBg),
		rowSelected:     ld(l.rowSelected, d.rowSelected),
		surfaceElevated: ld(l.surfaceElevated, d.surfaceElevated),
		lineSubtle:      ld(l.lineSubtle, d.lineSubtle),
		violet:          ld(l.violet, d.violet),
		inkPrimary:      ld(l.inkPrimary, d.inkPrimary),
		shadowHair:      ld(l.shadowHair, d.shadowHair),
		shadowSoft:      ld(l.shadowSoft, d.shadowSoft),
		shadowThumb:     ld(l.shadowThumb, d.shadowThumb),
		shadowDialog:    ld(l.shadowDialog, d.shadowDialog),
		blue:            ld(l.blue, d.blue),
		green:           ld(l.green, d.green),
		purple:          ld(l.purple, d.purple),
		orange:          ld(l.orange, d.orange),
		red:             ld(l.red, d.red),
		teal:            ld(l.teal, d.teal),
		merged:          ld(l.merged, d.merged),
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
	if t != nil && t.Dark {
		return darkEditorTheme
	}
	return lightEditorTheme
}

func editorThemeForSettings(t *ui.Theme, st Settings) *editor.Theme {
	dark := t != nil && t.Dark
	spec := strings.TrimSpace(st.CodeTheme.For(dark))
	if spec == "" || strings.EqualFold(spec, "default") {
		return editorThemeFor(t)
	}
	mode := "light"
	if dark {
		mode = "dark"
	}
	if ct, ok := curatedThemes[strings.ToLower(spec)+":"+mode]; ok {
		return ct
	}
	p := spec
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[2:])
		}
	} else if !filepath.IsAbs(p) {
		p = filepath.Join(configDir(), p)
	}
	cacheKey := p + "\x00" + mode
	zedThemeMu.Lock()
	if cached, ok := zedThemeCache[cacheKey]; ok {
		zedThemeMu.Unlock()
		return cached
	}
	zedThemeMu.Unlock()

	zt, err := zedtheme.LoadFile(p, mode)
	if err != nil {
		return editorThemeFor(t)
	}
	base := lightEditorTheme
	if dark {
		base = darkEditorTheme
	}
	et := editor.DefaultTheme(t)
	*et = *base
	setTok := func(kind editor.TokenKind, keys ...string) {
		for _, k := range keys {
			if hex := zt.Syntax[k]; hex != "" {
				et.Tokens[kind] = editor.TokenStyle{Color: s.Hex(hex)}
				return
			}
		}
	}
	setTok(editor.TokenComment, "comment", "comment.doc")
	setTok(editor.TokenKeyword, "keyword")
	setTok(editor.TokenOperator, "operator", "keyword")
	setTok(editor.TokenType, "type", "constructor")
	setTok(editor.TokenConstant, "constant", "boolean")
	setTok(editor.TokenFunction, "function", "function.method")
	setTok(editor.TokenNumber, "number")
	setTok(editor.TokenString, "string")
	setTok(editor.TokenEscape, "string.escape")
	setTok(editor.TokenRegexp, "string.regex")
	setTok(editor.TokenTag, "tag")
	setTok(editor.TokenAttribute, "attribute")
	setTok(editor.TokenProperty, "property")
	if zt.Background != "" {
		et.Background = s.Hex(zt.Background)
	}
	if zt.Text != "" {
		et.Text = s.Hex(zt.Text)
	}
	if zt.LineNumber != "" {
		et.LineNumber = s.Hex(zt.LineNumber)
	}
	if zt.Added != "" {
		et.Added = s.Hex(zt.Added)
	}
	if zt.Deleted != "" {
		et.Deleted = s.Hex(zt.Deleted)
	}
	zedThemeMu.Lock()
	zedThemeCache[cacheKey] = et
	zedThemeMu.Unlock()
	return et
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
