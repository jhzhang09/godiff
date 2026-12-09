package main

import s "github.com/egoist/mygo/style"

// Type scale. Every text style in the app picks one of these six sizes, so
// the scale cannot drift: adding a size means adding a tier here, not typing
// a new number at a call site.
const (
	fontMicro   = 10 // badges, counters, dense metadata
	fontSmall   = 11 // secondary text, chips, row metadata
	fontBody    = 12 // default body and code text
	fontSubhead = 13 // card and section titles
	fontHeading = 15 // panel, dialog and banner titles
	fontTitle   = 20 // empty-state and dialog headlines
)

// Corner scale. radiusPill is larger than any box it is applied to, so the
// renderer clamps it to a full round: use it for circles and pills, never for
// cards.
const (
	radiusXs   = 4
	radiusSm   = 6
	radiusMd   = 8
	radiusLg   = 12
	radiusPill = 99
)

// Elevation presets, so a shadow is chosen from a set instead of being
// re-typed with its own offsets and colour at every call site.
func shadowHairline(p *palette) s.BoxShadow {
	return s.BoxShadow{Y: 1, Blur: 3, Color: p.shadowHair}
}

func shadowThumb(p *palette) s.BoxShadow {
	return s.BoxShadow{Y: 1, Blur: 2, Color: p.shadowThumb}
}

func shadowCard(p *palette) s.BoxShadow {
	return s.BoxShadow{Y: 2, Blur: 10, Color: p.shadowHair}
}

func shadowRaised(p *palette) s.BoxShadow {
	return s.BoxShadow{Y: 3, Blur: 14, Color: p.shadowSoft}
}

func shadowDialog(p *palette) s.BoxShadow {
	return s.BoxShadow{Y: 14, Blur: 36, Color: p.shadowDialog}
}

// laneColors is the commit-graph lane palette, in lane order.
func (p *palette) laneColors() []s.Color {
	return []s.Color{p.blue, p.green, p.purple, p.orange, p.red, p.teal}
}
