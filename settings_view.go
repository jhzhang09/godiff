package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/godiff/internal/agent"
	"github.com/egoist/godiff/internal/gitlab"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *window) openSettings() {
	w.settingsOpen.Set(true)
}

func (w *window) settingsDialog() {
	ui.Dialog(w.settingsOpen, func(panel ui.Element) {
		c := ui.Current()
		pal := paletteFor(c.Theme())

		panel.Style(
			s.Width(760),
			s.Height(580),
			s.Padding(0),
			s.Radius(radiusLg),
			s.Background(pal.codeBg),
			s.BorderWidth(1),
			s.BorderColor(pal.cardBorder),
			s.Shadow(shadowDialog(pal)),
		).Children(func() {
			// Header
			ui.Row().Style(
				s.Padding(14, 18),
				s.Align(s.Center),
				s.BorderWidth(0, 0, 1, 0),
				s.BorderColor(pal.cardBorder),
			).Children(func() {
				roostDialogHeader(pal, iconSettings, func() string { return w.t("settings.title") }, func() { w.settingsOpen.Set(false) })
			})

			// Body: left nav rail + right scrollable content
			ui.Row().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				// Left navigation
				ui.Column().Style(
					s.Width(168),
					s.NoShrink(true),
					s.Height(s.Fill),
					s.Padding(12, 10),
					s.Gap(4),
					s.Background(pal.headerBg),
					s.BorderWidth(0, 1, 0, 0),
					s.BorderColor(pal.cardBorder),
				).Children(func() {
					tabKeys := []string{
						"settings.tab.appearance",
						"settings.tab.editor",
						"settings.tab.git",
						"settings.tab.ai",
						"settings.tab.integrations",
					}
					for idx, key := range tabKeys {
						i := idx
						k := key
						lbl := func() string { return w.t(k) }
						ui.ButtonBase().Label(lbl).Style(
							s.Width(s.Fill),
							s.Padding(8, 10),
							s.Radius(radiusSm),
							s.Align(s.Start), s.Justify(s.Start),
							s.Background(func() s.Color {
								if w.settingsTab.Get() == i {
									return s.Palette.Accent.Alpha(0.14)
								}
								return s.Transparent
							}),
							s.Hover(s.Background(pal.hover)),
						).OnClick(func() {
							w.settingsTab.Set(i)
						}).Children(func() {
							ui.Text(lbl).Style(
								s.FontSize(fontBody),
								s.SingleLine(true),
								s.FontWeight(func() s.Weight {
									if w.settingsTab.Get() == i {
										return s.Semibold
									}
									return s.Regular
								}),
								s.TextColor(func() s.Color {
									if w.settingsTab.Get() == i {
										return s.Palette.Accent
									}
									return s.Palette.Text
								}),
							)
						})
					}
				})

				// Right form area
				ui.Box().Style(s.Grow(1), s.MinWidth(0), s.MinHeight(0), s.Height(s.Fill)).Children(func() {
					ui.ScrollView().TrackScroll(w.settingsScroll).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.Padding(18, 22, 24, 20), s.Gap(16)).Children(func() {
						ui.Dynamic(func() {
							st := w.settingsSig.Get()
							switch w.settingsTab.Get() {
							case 1:
								w.settingsEditorTab(pal, st)
							case 2:
								w.settingsGitTab(pal, st)
							case 3:
								w.settingsAITab(pal, st)
							case 4:
								w.settingsIntegrationsTab(pal, st)
							default:
								w.settingsAppearanceTab(pal, st)
							}
						})
					})
					})
					w.backToTopButton(pal, w.settingsScroll, false)
				})
			})

			// Footer
			ui.Row().Style(
				s.Padding(10, 18),
				s.Align(s.Center),
				s.Gap(10),
				s.Background(pal.headerBg),
				s.BorderWidth(1, 0, 0, 0),
				s.BorderColor(pal.cardBorder),
			).Children(func() {
				ui.Button(func() string { return w.t("settings.open_json") }).OnClick(func() {
					openConfig()
				})
				ui.Box().Style(s.Grow(1))
				ui.Button(func() string { return w.t("settings.close") }).OnClick(func() {
					w.settingsOpen.Set(false)
				})
			})
		})
	})
}

func (w *window) settingRow(label string, control func()) {
	// Label above control, at a consistent left edge: every row reads
	// the same way regardless of the control's width.
	ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
		ui.Text(label).Style(s.FontSize(fontBody), s.FontWeight(s.Medium), s.SingleLine(true))
		control()
	})
}

func (w *window) settingsAppearanceTab(pal *palette, st Settings) {
	// Language
	langIdx := 0
	switch st.Language {
	case "en":
		langIdx = 1
	case "zh-CN":
		langIdx = 2
	}
	langSig := ui.NewSignal(langIdx)
	w.settingRow(w.t("settings.language"), func() {
		ui.Segmented(langSig,
			w.t("settings.language.auto"),
			w.t("settings.language.en"),
			w.t("settings.language.zh"),
		).OnChange(func() {
			idx := langSig.Peek()
			lang := "auto"
			if idx == 1 {
				lang = "en"
			} else if idx == 2 {
				lang = "zh-CN"
			}
			cfg.Update(func(s *Settings) { s.Language = lang })
		})
	})

	// App Theme
	themeIdx := 0
	switch st.Theme {
	case "light":
		themeIdx = 1
	case "dark":
		themeIdx = 2
	}
	themeSig := ui.NewSignal(themeIdx)
	w.settingRow(w.t("settings.app_theme"), func() {
		ui.Segmented(themeSig,
			w.t("settings.theme.system"),
			w.t("settings.theme.light"),
			w.t("settings.theme.dark"),
		).OnChange(func() {
			idx := themeSig.Peek()
			th := "system"
			if idx == 1 {
				th = "light"
			} else if idx == 2 {
				th = "dark"
			}
			cfg.Update(func(s *Settings) { s.Theme = th })
		})
	})

	// Code Theme
	ctName := st.CodeTheme.Single
	if ctName == "" {
		ctName = "default"
	}
	ctIdx := 0
	presets := []string{"default", "github", "catppuccin", "tokyo-night"}
	for i, p := range presets {
		if ctName == p {
			ctIdx = i
			break
		}
	}
	ctSig := ui.NewSignal(ctIdx)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(w.t("settings.code_theme")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
		ui.Segmented(ctSig, w.t("settings.code_theme.default"), "GitHub", "Catppuccin", "Tokyo Night").OnChange(func() {
			idx := ctSig.Peek()
			if idx < 0 || idx >= len(presets) {
				return
			}
			name := presets[idx]
			if name == "default" {
				name = ""
			}
			cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{Single: name} })
		})
	})

	// Custom Zed theme path
	customVal := ""
	if st.CodeTheme.Single != "" && st.CodeTheme.Single != "default" &&
		st.CodeTheme.Single != "github" && st.CodeTheme.Single != "catppuccin" && st.CodeTheme.Single != "tokyo-night" {
		customVal = st.CodeTheme.Single
	}
	customSig := ui.NewSignal(customVal)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(w.t("settings.code_theme.custom")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
		ui.Row().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
			ui.TextInput(customSig).Placeholder("/path/to/theme.json").Style(s.Grow(1))
			ui.Button(w.t("settings.apply")).OnClick(func() {
				v := strings.TrimSpace(customSig.Peek())
				cfg.Update(func(s *Settings) { s.CodeTheme = CodeThemeSpec{Single: v} })
			})
		})
	})

	// Live Syntax Preview Swatch
	et := editorThemeForSettings(ui.Current().Theme(), st)
	previewMuted := et.LineNumber
	if previewMuted.A == 0 {
		previewMuted = s.Palette.TextMuted
	}
	previewDelBg := pal.delBg
	if et.Deleted.A > 0 {
		previewDelBg = et.Deleted.Alpha(0.18)
	}
	previewAddBg := pal.addBg
	if et.Added.A > 0 {
		previewAddBg = et.Added.Alpha(0.18)
	}
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(12),
		s.Radius(radiusMd),
		s.Gap(4),
		s.Background(et.Background),
		s.BorderWidth(1),
		s.BorderColor(pal.cardBorder),
	).Children(func() {
		ui.Text(w.t("settings.code_theme.preview")).Style(s.FontSize(fontMicro), s.TextColor(previewMuted))
		ui.Text(`func reviewDiff(path string) bool {`).Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.TextColor(et.Text))
		ui.Box().Style(s.Padding(2, 6), s.Radius(radiusXs), s.Background(previewDelBg)).Children(func() {
			ui.Text(`-   return oldCheck(path)`).Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.TextColor(et.Text))
		})
		ui.Box().Style(s.Padding(2, 6), s.Radius(radiusXs), s.Background(previewAddBg)).Children(func() {
			ui.Text(`+   return isReady && path != ""`).Style(s.Font(w.codeFont()), s.FontSize(fontBody), s.TextColor(et.Text))
		})
	})

	// Sidebar Position
	sbIdx := 0
	if st.SidebarPosition == "right" {
		sbIdx = 1
	}
	sbSig := ui.NewSignal(sbIdx)
	w.settingRow(w.t("settings.sidebar_pos"), func() {
		ui.Segmented(sbSig, w.t("settings.sidebar.left"), w.t("settings.sidebar.right")).OnChange(func() {
			pos := "left"
			if sbSig.Peek() == 1 {
				pos = "right"
			}
			cfg.Update(func(s *Settings) { s.SidebarPosition = pos })
		})
	})
}

func (w *window) settingsEditorTab(pal *palette, st Settings) {
	dsIdx := 0
	if st.DiffStyle == "unified" {
		dsIdx = 1
	}
	dsSig := ui.NewSignal(dsIdx)
	w.settingRow(w.t("settings.diff_style"), func() {
		ui.Segmented(dsSig, w.t("diff.split"), w.t("diff.unified")).OnChange(func() {
			style := "split"
			if dsSig.Peek() == 1 {
				style = "unified"
			}
			cfg.Update(func(s *Settings) { s.DiffStyle = style })
		})
	})

	// Font Size
	w.settingRow(w.t("settings.font_size"), func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Button("−").OnClick(func() { changeFontSize(-1) })
			ui.Text(strconv.Itoa(st.CodeFontSize)+" px").Style(s.FontSize(fontBody), s.Width(46))
			ui.Button("+").OnClick(func() { changeFontSize(1) })
		})
	})

	// Font Family
	fontSig := ui.NewSignal(st.CodeFontFamily)
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text(w.t("settings.font_family")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
		ui.Row().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
			ui.TextInput(fontSig).Placeholder("JetBrains Mono, Menlo, monospace").Style(s.Grow(1))
			ui.Button(w.t("settings.apply")).OnClick(func() {
				v := strings.TrimSpace(fontSig.Peek())
				cfg.Update(func(s *Settings) { s.CodeFontFamily = v })
			})
		})
	})

	// Switches
	makeSwitch := func(label string, val bool, apply func(*Settings, bool)) {
		sig := ui.NewSignal(val)
		w.settingRow(label, func() {
			ui.Switch(sig, "").OnChange(func() {
				on := sig.Peek()
				cfg.Update(func(s *Settings) { apply(s, on) })
			})
		})
	}
	makeSwitch(w.t("settings.word_wrap"), st.WordWrap, func(s *Settings, on bool) { s.WordWrap = on })
	makeSwitch(w.t("settings.show_whitespace"), st.ShowWhitespace, func(s *Settings, on bool) { s.ShowWhitespace = on })
	makeSwitch(w.t("settings.ignore_whitespace"), st.IgnoreWhitespace, func(s *Settings, on bool) { s.IgnoreWhitespace = on })
	makeSwitch(w.t("settings.expand_unchanged"), st.ExpandUnchanged, func(s *Settings, on bool) { s.ExpandUnchanged = on })
	makeSwitch(w.t("settings.split_staged"), st.SplitStagedUnstaged, func(s *Settings, on bool) { s.SplitStagedUnstaged = on })
	makeSwitch(w.t("settings.markdown_preview"), st.MarkdownPreview, func(s *Settings, on bool) { s.MarkdownPreview = on })
	makeSwitch(w.t("settings.copy_on_close"), st.CopyCommentsOnClose, func(s *Settings, on bool) { s.CopyCommentsOnClose = on })

	// External Editor
	edSig := ui.NewSignal(st.EditorCommand)
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text(w.t("settings.editor_cmd")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
		ui.Row().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
			ui.TextInput(edSig).Placeholder("code, cursor, zed").Style(s.Grow(1))
			ui.Button(w.t("settings.apply")).OnClick(func() {
				v := strings.TrimSpace(edSig.Peek())
				cfg.Update(func(s *Settings) { s.EditorCommand = v })
			})
		})
	})
}

func (w *window) settingsGitTab(pal *palette, st Settings) {
	prIdx := 0
	if st.PullRebase {
		prIdx = 1
	}
	prSig := ui.NewSignal(prIdx)
	w.settingRow(w.t("settings.pull_strategy"), func() {
		ui.Segmented(prSig, w.t("settings.pull.merge"), w.t("settings.pull.rebase")).OnChange(func() {
			cfg.Update(func(s *Settings) { s.PullRebase = prSig.Peek() == 1 })
		})
	})

	prefixSig := ui.NewSignal(st.ReviewCommentsPrefix)
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text(w.t("settings.comments_prefix")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
		ui.Row().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
			ui.TextInput(prefixSig).Style(s.Grow(1))
			ui.Button(w.t("settings.apply")).OnClick(func() {
				v := prefixSig.Peek()
				cfg.Update(func(s *Settings) { s.ReviewCommentsPrefix = v })
			})
		})
	})
}

func (w *window) settingsAITab(pal *palette, st Settings) {
	// Agent
	opts := []string{w.t("settings.ai_agent.auto")}
	names := []string{""}
	for _, a := range agent.All {
		opts = append(opts, a.Label)
		names = append(names, a.Name)
	}
	curLabel := opts[0]
	for i, n := range names {
		if n == st.AIAgent {
			curLabel = opts[i]
			break
		}
	}
	agSig := ui.NewSignal(curLabel)
	w.settingRow(w.t("settings.ai_agent"), func() {
		ui.Select(agSig, opts).OnChange(func() {
			lbl := agSig.Peek()
			for i, o := range opts {
				if o == lbl {
					chosen := names[i]
					cfg.Update(func(s *Settings) { s.AIAgent = chosen })
					return
				}
			}
		})
	})

	// Model
	modelSig := ui.NewSignal(st.ModelFor(st.AIAgent))
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text(w.t("settings.ai_model")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
		ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			w.modelMenu()
			ui.TextInput(modelSig).Placeholder("default").Style(s.Grow(1))
			ui.Button(w.t("settings.apply")).OnClick(func() {
				v := strings.TrimSpace(modelSig.Peek())
				cfg.Update(func(s *Settings) { s.SetModelFor(st.AIAgent, v) })
			})
		})
	})

	// Reasoning effort, for the agents that take one.
	if ag, ok := w.chosenAgent(); ok {
		dir := ""
		if w.repo != nil {
			dir = w.repo.Root
		}
		levels := effortLevelsFor(ag, st.ModelFor(ag.Name), modelsOf(ag, dir).models)
		if len(levels) > 0 {
			labels := []string{effortLabel("")}
			values := []string{""}
			for _, l := range levels {
				values = append(values, l)
				labels = append(labels, effortLabel(l))
			}
			cur := st.ReasoningFor(ag.Name)
			sel := labels[0]
			for i, v := range values {
				if v == cur {
					sel = labels[i]
				}
			}
			rSig := ui.NewSignal(sel)
			agentName := ag.Name
			w.settingRow(w.t("ai.reasoning"), func() {
				ui.Select(rSig, labels).OnChange(func() {
					lbl := rSig.Peek()
					for i, o := range labels {
						if o == lbl {
							v := values[i]
							cfg.Update(func(s *Settings) { s.SetReasoningFor(agentName, v) })
							return
						}
					}
				})
			})
		}
	}

	// Skip noise files
	skipSig := ui.NewSignal(st.SkipNoiseFiles)
	w.settingRow(w.t("settings.skip_noise"), func() {
		ui.Switch(skipSig, "").OnChange(func() {
			cfg.Update(func(s *Settings) { s.SkipNoiseFiles = skipSig.Peek() })
		})
	})

	// Walkthrough Prompt
	promptSig := ui.NewSignal(st.WalkthroughPrompt)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(w.t("settings.wt_prompt")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
		ui.TextArea(promptSig).Placeholder(func() string { return w.t("settings.wt_prompt_ph") }).
			Style(s.Width(s.Fill), s.Height(100))
		ui.Row().Children(func() {
			ui.Box().Style(s.Grow(1))
			ui.Button(w.t("settings.save_prompt")).OnClick(func() {
				v := promptSig.Peek()
				cfg.Update(func(s *Settings) { s.WalkthroughPrompt = v })
			})
		})
	})
}

func (w *window) settingsIntegrationsTab(pal *palette, st Settings) {
	// GitHub Token
	ghSig := ui.NewSignal(st.GithubToken)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(w.t("settings.github_token")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
		ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.TextInput(ghSig).Placeholder(func() string { return w.t("settings.gh_token_ph") }).Style(s.Grow(1))
			ui.Button(w.t("settings.save")).OnClick(func() {
				v := strings.TrimSpace(ghSig.Peek())
				cfg.Update(func(s *Settings) { s.GithubToken = v })
			})
			ui.Button(w.t("settings.test_conn")).OnClick(func() {
				v := strings.TrimSpace(ghSig.Peek())
				cfg.Update(func(s *Settings) { s.GithubToken = v })
				w.ghTestState.Set(w.t("settings.testing"))
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
					defer cancel()
					u, err := ghClient().Viewer(ctx)
					w.postWork(func() {
						if err != nil {
							w.ghTestState.Set(w.tf("settings.test_error", err.Error()))
						} else {
							w.ghTestState.Set(fmt.Sprintf("Connected as @%s", u.Login))
						}
					})
				}()
			})
		})
		ui.Show(func() bool { return w.ghTestState.Get() != "" }, func() {
			ui.Text(w.ghTestState).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
		}, nil)
	})

	// GitLab Token (scoped to current remote host or gitlab.com)
	glHost := "gitlab.com"
	if w.gl.repo.Host != "" {
		glHost = gitlab.NormalizeHost(w.gl.repo.Host)
	}
	glSig := ui.NewSignal(st.GitlabTokenForHost(glHost))
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(fmt.Sprintf("%s (%s)", w.t("settings.gitlab_token"), glHost)).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
		ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.TextInput(glSig).Placeholder(func() string { return w.t("settings.gl_token_ph") }).Style(s.Grow(1))
			ui.Button(w.t("settings.save")).OnClick(func() {
				v := strings.TrimSpace(glSig.Peek())
				cfg.Update(func(s *Settings) { s.SetGitlabTokenForHost(glHost, v) })
			})
			ui.Button(w.t("settings.test_conn")).OnClick(func() {
				v := strings.TrimSpace(glSig.Peek())
				cfg.Update(func(s *Settings) { s.SetGitlabTokenForHost(glHost, v) })
				w.glTestState.Set(w.t("settings.testing"))
				go func() {
					ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
					defer cancel()
					user, err := glClient(glHost).Viewer(ctx)
					w.postWork(func() {
						if err != nil {
							w.glTestState.Set(w.tf("settings.test_error", err.Error()))
						} else {
							w.glTestState.Set(fmt.Sprintf("Connected as @%s (%s)", user, glHost))
						}
					})
				}()
			})
		})
		ui.Show(func() bool { return w.glTestState.Get() != "" }, func() {
			ui.Text(w.glTestState).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
		}, nil)
	})
}
