package main

import (
	"os"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

func (w *window) loadPlanFile(path string) {
	abs, err := filepath.Abs(path)
	if err != nil {
		w.loadErrSig.Set(err)
		w.loadingSig.Set(false)
		return
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		w.loadErrSig.Set(err)
		w.loadingSig.Set(false)
		return
	}
	text := string(data)
	w.planPath.Set(abs)
	w.planText.Set(text)
	buf := editor.NewBuffer(text)
	buf.SetLanguage(editor.LanguageFor(abs))
	w.planBuf = buf
	w.planEditor = &editor.State{
		Buffer: buf,
		Font:   editor.Font{Family: w.codeFont(), Size: w.codeSize()},
		Theme:  editorThemeFor(ui.LightTheme()),
		OnGutterClick: func(line int) {
			w.addComment(filepath.Base(abs), sideNew, line+1, line+1)
		},
	}
	w.planDirty = ui.NewMemo(func() bool {
		if w.planBuf == nil {
			return false
		}
		if w.planEditor != nil {
			w.planEditor.Version()
		}
		return w.planBuf.Modified()
	})
	w.loadErrSig.Set(nil)
	w.loadingSig.Set(false)
}

func (w *window) savePlanFile() {
	if w.planBuf == nil || w.planPath.Peek() == "" {
		return
	}
	text := w.planBuf.String()
	if err := os.WriteFile(w.planPath.Peek(), []byte(text), 0o644); err != nil {
		w.toastErr("plan.save_failed", err)
		return
	}
	w.planBuf.MarkSaved()
	w.planText.Set(text)
	w.toast(w.tf("plan.saved", filepath.Base(w.planPath.Peek())))
}

func (w *window) planSurface() {
	c := ui.Current()
	t := c.Theme()
	pal := paletteFor(t)

	ui.Box().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Background(pal.appBg)).Children(func() {
		ui.ScrollView().TrackScroll(w.planScroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Column().Style(s.MaxWidth(900), s.Width(s.Fill), s.Margin(0, s.AutoMargin), s.Padding(20, 24, 40), s.Gap(14)).Children(func() {
			// Plan header card
			ui.Row().Style(s.Padding(12, 16), s.Radius(radiusMd), s.Gap(10), s.Align(s.Center),
				s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
				ui.Icon(iconFile).Style(s.Width(16), s.Height(16), s.TextColor(pal.ref), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(func() string {
						name := filepath.Base(w.planPath.Get())
						if w.planDirty.Get() {
							return name + " •"
						}
						return name
					}).Style(s.FontSize(fontSubhead), s.FontWeight(s.Bold))
					ui.Text(w.planPath).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
				})
				ui.Segmented(w.planMode, w.t("plan.preview"), w.t("plan.source"))
				ui.Show(w.planDirty, func() {
					ui.PrimaryButton(w.t("diff.save")).OnClick(w.savePlanFile)
				}, nil)
				ui.Button(w.t("plan.comment")).OnClick(func() {
					w.addComment(filepath.Base(w.planPath.Peek()), sideNew, 1, 1)
				})
			})

			// Plan body
			ui.Box().Style(s.Padding(20, 24), s.Radius(radiusMd),
				s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
				ui.Show(func() bool { return w.planMode.Get() == 0 }, func() {
					markdown.View(func() string {
						if w.planEditor != nil {
							w.planEditor.Version()
							return w.planEditor.Buffer.String()
						}
						return w.planText.Get()
					}, w.markdownOptions())
				}, func() {
					ui.Dynamic(func() {
						_ = w.themeTick.Get()
						if w.planBuf == nil {
							return
						}
						abs := w.planPath.Get()
						t := ui.Current().Theme()
						var st *editor.State
						ui.Untrack(func() struct{} {
							st = &editor.State{
								Buffer:     w.planBuf,
								FitContent: true,
								Font:       editor.Font{Family: w.codeFont(), Size: w.codeSize()},
								Theme:      editorThemeForSettings(t, w.settingsSnapshot()),
								OnGutterClick: func(line int) {
									w.addComment(filepath.Base(abs), sideNew, line+1, line+1)
								},
							}
							w.planEditor = st
							return struct{}{}
						})
						editor.View(st).Style(s.Width(s.Fill))
					})
				})
			})

			// Plan review comments
			ui.Dynamic(func() {
				comments := w.commentsSig.Get()
				base := filepath.Base(w.planPath.Get())
				var mine []*comment
				for _, cm := range comments {
					if cm.path == base {
						mine = append(mine, cm)
					}
				}
				if len(mine) == 0 {
					return
				}
				ui.Column().Style(s.Gap(8)).Children(func() {
					ui.Text(w.tf("plan.comments_count", len(mine))).
						Style(s.FontSize(fontBody), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
					for _, cm := range mine {
						w.commentCard(cm, nil)
					}
				})
			})
		})
		})
		w.backToTopButton(pal, w.planScroll, false)
	})
}

func isMarkdownPath(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".md" || ext == ".markdown" || ext == ".mdx"
}
