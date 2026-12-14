package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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
						"settings.tab.shortcuts",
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
							case 5:
								w.settingsShortcutsTab(pal, st)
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
	_ = w.aiTick.Get()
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
					cfg.Update(func(s *Settings) { s.SwitchAgent(chosen) })
					return
				}
			}
		})
	})

	// Model (always bound to the resolved active agent so Auto mode stays in sync with modelMenu)
	dir := ""
	if w.repo != nil {
		dir = w.repo.Root
	}
	targetAgent := st.AIAgent
	initialModel := st.ModelFor(targetAgent)
	var activeAgent agent.Agent
	hasActiveAgent := false
	var activeModels agentModels
	if ag, ok := w.chosenAgent(); ok {
		activeAgent = ag
		hasActiveAgent = true
		targetAgent = ag.Name
		activeModels = modelsOf(ag, dir)
		initialModel = w.effectiveModelFor(ag, activeModels)
	}
	modelSig := ui.NewSignal(initialModel)
	ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Text(w.t("settings.ai_model")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
		ui.Row().Style(s.Gap(8), s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			w.modelMenu()
			ui.TextInput(modelSig).Placeholder("default").Style(s.Grow(1))
			ui.Button(w.t("settings.apply")).OnClick(func() {
				v := strings.TrimSpace(modelSig.Peek())
				cfg.Update(func(s *Settings) { s.SetModelFor(targetAgent, v) })
			})
		})
	})

	// Reasoning effort, for the agents that take one.
	if hasActiveAgent {
		levels := effortLevelsFor(activeAgent, initialModel, activeModels.models)
		if len(levels) > 0 {
			labels := []string{effortLabel("")}
			values := []string{""}
			for _, l := range levels {
				values = append(values, l)
				labels = append(labels, effortLabel(l))
			}
			cur := st.ReasoningFor(activeAgent.Name)
			sel := labels[0]
			for i, v := range values {
				if v == cur {
					sel = labels[i]
				}
			}
			rSig := ui.NewSignal(sel)
			agentName := activeAgent.Name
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

	// Repository review rules (.godiff/rules.md, .godiff/REVIEW.md, REVIEW.md)
	if w.repo != nil {
		_, rulesRel := agent.LoadRepoRules(w.repo.Root)
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text(w.t("settings.repo_rules")).Style(s.FontSize(fontBody), s.FontWeight(s.Medium))
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				if rulesRel != "" {
					ui.Text(rulesRel).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.Padding(3, 8), s.Radius(radiusSm),
						s.Background(pal.pill), s.TextColor(pal.ref), s.Grow(1), s.SingleLine(true))
					abs := filepath.Join(w.repo.Root, filepath.FromSlash(rulesRel))
					ui.Button(w.t("diff.open_in_editor")).OnClick(func() {
						go openEditor(w.settingsSnapshot().EditorCommand, w.repo.Root, abs, 1)
					})
				} else {
					ui.Text(w.t("settings.repo_rules_none")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Grow(1))
					ui.Button(w.t("settings.repo_rules_create")).OnClick(func() {
						target := filepath.Join(w.repo.Root, ".godiff", "rules.md")
						if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
							w.toast(err.Error())
							return
						}
						if _, err := os.Stat(target); os.IsNotExist(err) {
							starter := "# Repository Review Rules\n\n- Focus on correctness, edge cases, and concurrency safety.\n- Flag breaking API or schema changes.\n"
							if err := os.WriteFile(target, []byte(starter), 0o644); err != nil {
								w.toast(err.Error())
								return
							}
						}
						w.bumpAITick()
						go openEditor(w.settingsSnapshot().EditorCommand, w.repo.Root, target, 1)
					})
				}
			})
		})
	}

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

func (w *window) settingsShortcutsTab(pal *palette, st Settings) {
	overrides := st.KeymapMap()
	eff := effectiveShortcutDefs(st)
	errSig := ui.NewSignal("")

	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(w.t("settings.shortcuts_hint")).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted), s.Grow(1))
		if len(overrides) > 0 {
			ui.Button(w.t("settings.shortcuts_reset_all")).OnClick(func() {
				cfg.Update(func(s *Settings) { s.Keymap = "" })
			})
		}
	})

	ui.Show(func() bool { return errSig.Get() != "" }, func() {
		ui.Box().Style(s.Padding(6, 10), s.Radius(radiusSm), s.Background(pal.delBg)).Children(func() {
			ui.Text(errSig).Style(s.FontSize(fontSmall), s.TextColor(pal.delText))
		})
	}, nil)

	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		for _, def := range eff {
			d := def
			if d.ID == "" {
				continue
			}
			curOverride := overrides[d.ID]
			inSig := ui.NewSignal(curOverride)
			ui.Row().Style(s.Width(s.Fill), s.Padding(6, 8), s.Gap(8), s.Radius(radiusSm), s.Align(s.Center),
				s.Background(pal.headerBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
					ui.Text(w.t(d.Help)).Style(s.FontSize(fontBody), s.SingleLine(true))
					ui.Text(d.ID).Style(s.Font(w.codeFont()), s.FontSize(fontMicro), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
				})
				ui.Text(shortcutKeycap(d)).Style(s.Font(w.codeFont()), s.FontSize(fontSmall), s.Padding(2, 6), s.Radius(radiusXs),
					s.Background(pal.pill), s.TextColor(pal.ref), s.NoShrink(true))
				ui.TextInput(inSig).Placeholder("Mod+Shift+k").Style(s.Width(135), s.NoShrink(true))
				ui.Button(w.t("settings.apply")).OnClick(func() {
					spec := strings.TrimSpace(inSig.Peek())
					if spec == "" {
						cfg.Update(func(s *Settings) {
							m := s.KeymapMap()
							if m != nil {
								delete(m, d.ID)
								s.Keymap = canonicalKeymapJSON(m)
							}
						})
						errSig.Set("")
						return
					}
					mods, key, ok := parseBinding(spec)
					if !ok {
						errSig.Set(w.tfPeek("settings.shortcuts_invalid", spec))
						return
					}
					// Check conflict with another shortcut.
					for _, other := range eff {
						if other.ID != d.ID && other.Mods == mods && other.Key == key {
							errSig.Set(w.tfPeek("settings.shortcuts_conflict", spec, other.ID))
							return
						}
					}
					errSig.Set("")
					cfg.Update(func(s *Settings) {
						m := s.KeymapMap()
						if m == nil {
							m = map[string]string{}
						}
						m[d.ID] = spec
						s.Keymap = canonicalKeymapJSON(m)
					})
				})
				if curOverride != "" {
					ui.Button(w.t("settings.shortcuts_reset")).OnClick(func() {
						errSig.Set("")
						cfg.Update(func(s *Settings) {
							m := s.KeymapMap()
							if m != nil {
								delete(m, d.ID)
								s.Keymap = canonicalKeymapJSON(m)
							}
						})
					})
				}
			})
		}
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
