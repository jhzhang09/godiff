package main

import (
	"fmt"
	"math"

	"github.com/egoist/godiff/internal/mermaid"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func renderMermaidBlock(b *markdown.CodeBlockView) {
	showSource := ui.NewSignal(false)
	zoom := ui.NewSignal(float32(1.0))

	ui.Show(b.Open, func() {
		markdown.DefaultCodeBlock(b)
	}, func() {
		ui.Dynamic(func() {
			src := b.Code()
			diag, err := mermaid.Parse(src)
			pal := paletteFor(ui.Current().Theme())

			ui.Column().Style(s.Radius(radiusMd), s.Overflow(s.Clip),
				s.Background(pal.codeBg), s.BorderWidth(1), s.BorderColor(pal.cardBorder)).Children(func() {
				// Header bar
				ui.Row().Style(s.Padding(6, 10), s.Gap(6), s.Align(s.Center),
					s.Background(pal.headerBg), s.BorderWidth(0, 0, 1, 0), s.BorderColor(pal.cardBorder)).Children(func() {
					kindLabel := "Mermaid"
					if diag != nil {
						kindLabel = "Mermaid · " + string(diag.Kind)
					}
					ui.Text(kindLabel).Style(s.FontSize(fontSmall), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Accent), s.Grow(1))
					if err == nil {
						ui.Button(func() string {
							if showSource.Get() {
								return "Diagram"
							}
							return "Source"
						}).OnClick(func() {
							showSource.Update(func(v bool) bool { return !v })
						})
						ui.Show(func() bool { return !showSource.Get() }, func() {
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								ui.Button("−").OnClick(func() {
									zoom.Update(func(z float32) float32 { return max(z-0.2, 0.6) })
								})
								ui.Text(func() string {
									return fmt.Sprintf("%d%%", int(math.Round(float64(zoom.Get()*100))))
								}).Style(s.FontSize(fontSmall), s.TextColor(s.Palette.TextMuted))
								ui.Button("+").OnClick(func() {
									zoom.Update(func(z float32) float32 { return min(z+0.2, 2.0) })
								})
							})
						}, nil)
					}
					b.CopyButton()
				})

				if err != nil {
					b.Body()
					return
				}

				ui.Show(showSource, func() {
					b.Body()
				}, func() {
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(460)).Children(func() {
						ui.Box().Style(
							s.Width(func() float32 { return diag.Width * zoom.Get() }),
							s.Height(func() float32 { return diag.Height * zoom.Get() }),
						).Draw(func(p *ui.Painter, r ui.Rect) {
							paintMermaid(p, r, diag, zoom.Peek())
						})
					})
				})
			})
		})
	})
}

func paintMermaid(p *ui.Painter, r ui.Rect, d *mermaid.Diagram, z float32) {
	pal := paintPaletteFor(p.Theme())
	nodeFill := pal.headerBg
	nodeBorder := s.Palette.Accent.Alpha(0.55)
	edgeColor := pal.muted
	textColor := p.Theme().Text
	labelBg := pal.codeBg

	sx := func(v float32) float32 { return r.X + v*z }
	sy := func(v float32) float32 { return r.Y + v*z }
	sc := func(v float32) float32 { return v * z }

	byID := make(map[string]mermaid.Node, len(d.Nodes))
	for _, n := range d.Nodes {
		byID[n.ID] = n
	}

	// Sequence lifelines
	for _, l := range d.Lifelines {
		x := sx(l.X)
		p.Line(x, sy(l.TopY), x, sy(l.BotY), max(1, z), pal.cardBorder)
	}

	// Edges
	for _, e := range d.Edges {
		from, ok1 := byID[e.From]
		to, ok2 := byID[e.To]
		if !ok1 || !ok2 {
			continue
		}
		var x0, y0, x1, y1 float32
		if d.Kind == mermaid.KindSequence {
			x0 = sx(from.X + from.W/2)
			x1 = sx(to.X + to.W/2)
			y0 = sy(e.SeqY)
			y1 = sy(e.SeqY)
		} else if d.Direction == "LR" || d.Direction == "RL" {
			x0 = sx(from.X + from.W)
			y0 = sy(from.Y + from.H/2)
			x1 = sx(to.X)
			y1 = sy(to.Y + to.H/2)
			if from.X > to.X {
				x0 = sx(from.X)
				x1 = sx(to.X + to.W)
			}
		} else {
			x0 = sx(from.X + from.W/2)
			y0 = sy(from.Y + from.H)
			x1 = sx(to.X + to.W/2)
			y1 = sy(to.Y)
			if from.Y > to.Y {
				y0 = sy(from.Y)
				y1 = sy(to.Y + to.H)
			}
		}
		w := max(1.2, 1.4*z)
		if e.Dashed {
			paintDashedLine(p, x0, y0, x1, y1, w, edgeColor)
		} else {
			p.Line(x0, y0, x1, y1, w, edgeColor)
		}
		if e.Arrow {
			paintArrowHead(p, x0, y0, x1, y1, 6*z, edgeColor)
		}
		if e.Label != "" {
			mx, my := (x0+x1)/2, (y0+y1)/2
			lay := ui.ShapeText(e.Label, s.Of(s.FontSize(11*z)), 0)
			p.Fill(ui.Rect{X: mx - lay.Width/2 - 4, Y: my - lay.Height/2 - 2, W: lay.Width + 8, H: lay.Height + 4}, labelBg, 4)
			p.Text(lay, mx-lay.Width/2, my-lay.Height/2, textColor)
		}
	}

	// Nodes
	for _, n := range d.Nodes {
		nr := ui.Rect{X: sx(n.X), Y: sy(n.Y), W: sc(n.W), H: sc(n.H)}
		if n.Shape == mermaid.ShapeStateStart {
			rad := nr.W / 2
			p.Fill(nr, s.Palette.Accent, rad)
			continue
		}
		rad := float32(6) * z
		switch n.Shape {
		case mermaid.ShapeRound:
			rad = min(nr.H/2, 16*z)
		case mermaid.ShapeCircle:
			rad = min(nr.W, nr.H) / 2
		case mermaid.ShapeDiamond:
			rad = 2 * z
		}
		p.Fill(nr, nodeFill, rad)
		p.Border(nr, nodeBorder, max(1, 1.3*z), rad)

		if len(n.Lines) > 0 {
			titleLay := ui.ShapeText(n.Label, s.Of(s.FontSize(12*z), s.FontWeight(s.Semibold)), max(nr.W-12*z, 40))
			p.Text(titleLay, nr.X+(nr.W-titleLay.Width)/2, nr.Y+7*z, textColor)
			sepY := nr.Y + 26*z
			p.Line(nr.X, sepY, nr.X+nr.W, sepY, 1, pal.cardBorder)
			ly := sepY + 6*z
			for _, line := range n.Lines {
				ll := ui.ShapeText(line, s.Of(s.FontSize(11*z)), max(nr.W-12*z, 40))
				p.Text(ll, nr.X+8*z, ly, pal.muted)
				ly += 17 * z
			}
			continue
		}

		lay := ui.ShapeText(n.Label, s.Of(s.FontSize(12*z), s.FontWeight(s.Semibold)), max(nr.W-12*z, 40))
		p.Text(lay, nr.X+(nr.W-lay.Width)/2, nr.Y+(nr.H-lay.Height)/2, textColor)
	}
}

func paintDashedLine(p *ui.Painter, x0, y0, x1, y1, w float32, c s.Color) {
	dx, dy := x1-x0, y1-y0
	dist := float32(math.Hypot(float64(dx), float64(dy)))
	if dist < 1 {
		return
	}
	step := float32(8)
	for t := float32(0); t < dist; t += step {
		t2 := min(t+step*0.55, dist)
		f0, f1 := t/dist, t2/dist
		p.Line(x0+dx*f0, y0+dy*f0, x0+dx*f1, y0+dy*f1, w, c)
	}
}

func paintArrowHead(p *ui.Painter, x0, y0, x1, y1, size float32, c s.Color) {
	ang := math.Atan2(float64(y1-y0), float64(x1-x0))
	a1 := ang + math.Pi*0.82
	a2 := ang - math.Pi*0.82
	p.Line(x1, y1, x1+float32(math.Cos(a1))*size, y1+float32(math.Sin(a1))*size, max(1.2, size*0.22), c)
	p.Line(x1, y1, x1+float32(math.Cos(a2))*size, y1+float32(math.Sin(a2))*size, max(1.2, size*0.22), c)
}
