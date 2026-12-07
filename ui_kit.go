package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func roostSidebarHeader[T1 ui.StringValue, T2 ui.StringValue](pal *palette, title T1, count T2, trailing func()) {
	ui.Row().Style(s.Padding(4, 12, 8), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(pal.inkPrimary), s.SingleLine(true))
		ui.Text(count).Style(s.FontSize(15), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Grow(1))
		if trailing != nil {
			trailing()
		}
	})
}

func roostKeycap(pal *palette, key string) {
	ui.Box().Style(
		s.MinWidth(20),
		s.Height(20),
		s.Padding(0, 6),
		s.Radius(5),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(pal.codeBg),
		s.BorderWidth(1),
		s.BorderColor(pal.cardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 0, Color: pal.cardBorder}),
	).Children(func() {
		ui.Text(key).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
	})
}

func roostCapsule(pal *palette, children func()) {
	ui.Row().Style(
		s.Height(30),
		s.Padding(0, 3),
		s.Radius(99),
		s.Gap(1),
		s.Align(s.Center),
		s.NoShrink(true),
		s.Background(pal.codeBg),
		s.BorderWidth(1),
		s.BorderColor(pal.cardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(14, 20, 48, 0.05)}),
	).Children(children)
}

func roostCapsuleDivider(pal *palette) {
	ui.Box().Style(s.Width(1), s.Height(14), s.Margin(0, 2), s.Background(pal.cardBorder), s.NoShrink(true))
}

func roostAccentBar[T s.ColorValue](col T) {
	ui.Box().Style(s.Width(3), s.Radius(2), s.Background(col), s.NoShrink(true))
}

func roostCircleIconButton[T ui.StringValue](pal *palette, ic *ui.SVG, label T) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(
			s.Width(26),
			s.Height(26),
			s.Radius(13),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.NoShrink(true),
			s.Background(pal.codeBg),
			s.BorderWidth(1),
			s.BorderColor(pal.cardBorder),
			s.Hover(s.Background(pal.hover)),
		).Children(func() {
			ui.Icon(ic).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
		})
}

func roostDialogPanelStyle(pal *palette, width float32) []s.Attr {
	return []s.Attr{
		s.Width(width),
		s.Padding(18),
		s.Gap(12),
		s.Radius(14),
		s.Background(pal.codeBg),
		s.BorderWidth(1),
		s.BorderColor(pal.cardBorder),
		s.Shadow(s.BoxShadow{Y: 14, Blur: 36, Color: s.RGBA(14, 20, 48, 0.24)}),
	}
}

func roostDialogHeader[T ui.StringValue](pal *palette, ic *ui.SVG, title T, onClose func()) {
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		if ic != nil {
			ui.Icon(ic).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent), s.NoShrink(true))
		}
		ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1), s.SingleLine(true))
		ui.ButtonBase().Label("Close").Tooltip("Close").
			Style(
				s.Width(26),
				s.Height(26),
				s.Radius(13),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.NoShrink(true),
				s.Background(pal.pill),
				s.Hover(s.Background(pal.hover)),
			).OnClick(onClose).Children(func() {
				ui.Text("×").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			})
	})
}
