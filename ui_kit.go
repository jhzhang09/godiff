package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func roostSidebarHeader[T1 ui.StringValue, T2 ui.StringValue](pal *palette, title T1, count T2, trailing func()) {
	ui.Row().Style(s.Padding(4, 12, 8), s.Gap(7), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(s.FontSize(fontHeading), s.FontWeight(s.Semibold), s.TextColor(pal.inkPrimary), s.SingleLine(true))
		ui.Show(func() bool { return stringValue(count) != "" }, func() {
			ui.Text(count).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted),
				s.Padding(1, 7), s.Radius(radiusPill), s.Background(pal.pill), s.SingleLine(true))
		}, nil)
		ui.Box().Style(s.Grow(1))
		if trailing != nil {
			trailing()
		}
	})
}

// stringValue resolves a ui.StringValue without a reactive context, for
// conditionals over header counts and similar single-read sites.
func stringValue[T ui.StringValue](v T) string {
	switch x := any(v).(type) {
	case string:
		return x
	case func() string:
		return x()
	case *ui.Signal[string]:
		return x.Get()
	case *ui.Memo[string]:
		return x.Get()
	}
	return ""
}

func roostKeycap(pal *palette, key string) {
	ui.Box().Style(
		s.MinWidth(20),
		s.Height(20),
		s.Padding(0, 6),
		s.Radius(radiusSm),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Background(pal.codeBg),
		s.BorderWidth(1),
		s.BorderColor(pal.cardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 0, Color: pal.cardBorder}),
	).Children(func() {
		ui.Text(key).Style(s.FontSize(fontMicro), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.NoWrap(true))
	})
}

func roostCapsule(pal *palette, children func()) {
	ui.Row().Style(
		s.Height(30),
		s.Padding(0, 3),
		s.Radius(radiusPill),
		s.Gap(1),
		s.Align(s.Center),
		s.NoShrink(true),
		s.Background(pal.codeBg),
		s.BorderWidth(1),
		s.BorderColor(pal.cardBorder),
		s.Shadow(shadowHairline(pal)),
	).Children(children)
}

func roostCapsuleDivider(pal *palette) {
	ui.Box().Style(s.Width(1), s.Height(14), s.Margin(0, 2), s.Background(pal.cardBorder), s.NoShrink(true))
}

func roostAccentBar[T s.ColorValue](col T) {
	ui.Box().Style(s.Width(3), s.Radius(radiusXs), s.Background(col), s.NoShrink(true))
}

func roostCircleIconButton[T ui.StringValue](pal *palette, ic *ui.SVG, label T) ui.Element {
	return ui.ButtonBase().Label(label).Tooltip(label).
		Style(
			s.Width(26),
			s.Height(26),
			s.Radius(radiusPill),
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
		s.Radius(radiusLg),
		s.Background(pal.codeBg),
		s.BorderWidth(1),
		s.BorderColor(pal.cardBorder),
		s.Shadow(shadowDialog(pal)),
	}
}

// roostDialogClose is the close button every dialog shares, so that they
// all close the same way.
func roostDialogClose(pal *palette, onClose func()) {
	label := tr(cfg.Get(), "dialog.close")
	ui.ButtonBase().Label(label).Tooltip(label).
		Style(
			s.Width(26),
			s.Height(26),
			s.Radius(radiusPill),
			s.Align(s.Center),
			s.Justify(s.Center),
			s.NoShrink(true),
			s.Background(pal.pill),
			s.Hover(s.Background(pal.hover)),
		).OnClick(onClose).Children(func() {
		ui.Text("×").Style(s.FontSize(fontSubhead), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
	})
}

func roostDialogHeader[T ui.StringValue](pal *palette, ic *ui.SVG, title T, onClose func()) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
		if ic != nil {
			ui.Icon(ic).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent), s.NoShrink(true))
		}
		ui.Text(title).Style(s.FontSize(fontHeading), s.FontWeight(s.Bold), s.Grow(1), s.SingleLine(true))
		roostDialogClose(pal, onClose)
	})
}

func roostMoreMenu[T ui.StringValue](pal *palette, label T, build func(*ui.Menu)) {
	ui.ButtonBase().Label(label).Tooltip(label).
		Style(s.Width(28), s.Height(26), s.Radius(radiusSm), s.Align(s.Center), s.Justify(s.Center),
			s.NoShrink(true), s.Hover(s.Background(pal.hover))).
		Menu(build).Children(func() {
		ui.Icon(iconMore).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
	})
}

const backToTopThreshold float32 = 240

// backToTopButton renders a floating pill button at the bottom-right of a
// scrollable container once scrolled past backToTopThreshold.
func (w *window) backToTopButton(pal *palette, st *ui.ScrollState, compact bool) {
	if st == nil {
		return
	}
	ui.Show(func() bool { return st.Y() > backToTopThreshold }, func() {
		ui.Dynamic(func() {
			label := w.t("scroll.back_to_top")
			attrs := []s.Attr{
				s.Position(s.Absolute),
				s.ZIndex(20),
				s.Radius(radiusPill),
				s.Align(s.Center),
				s.Justify(s.Center),
				s.Background(pal.surfaceElevated),
				s.BorderWidth(1),
				s.BorderColor(pal.cardBorder),
				s.Shadow(shadowRaised(pal)),
				s.Hover(s.Background(pal.hover)),
			}
			if compact {
				attrs = append(attrs, s.Right(12), s.Bottom(12), s.Width(28), s.Height(28))
			} else {
				attrs = append(attrs, s.Right(18), s.Bottom(18), s.Height(30), s.Padding(0, 11), s.Gap(5))
			}
			ui.ButtonBase().Label(label).Tooltip(label).Style(attrs...).OnClick(func() {
				st.ScrollTo(0, 0, ui.Smooth)
			}).Children(func() {
				ui.Icon(iconArrowUp).Style(s.Width(13), s.Height(13), s.TextColor(pal.inkPrimary), s.NoShrink(true))
				if !compact {
					ui.Text(label).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(pal.inkPrimary), s.NoWrap(true))
				}
			})
		})
	}, nil)
}
