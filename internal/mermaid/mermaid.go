// Package mermaid parses and lays out common Mermaid diagrams (flowchart,
// sequenceDiagram, stateDiagram, classDiagram) for native 2D rendering.
package mermaid

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Kind identifies the Mermaid diagram family.
type Kind string

const (
	KindFlowchart Kind = "Flowchart"
	KindSequence  Kind = "Sequence"
	KindState     Kind = "State"
	KindClass     Kind = "Class"
)

// Shape identifies a node's visual box shape.
type Shape int

const (
	ShapeRect Shape = iota
	ShapeRound
	ShapeDiamond
	ShapeCircle
	ShapeDatabase
	ShapeClass
	ShapeStateStart
)

// Node is a positioned diagram node.
type Node struct {
	ID    string
	Label string
	Lines []string // extra lines for class members
	Shape Shape
	X, Y  float32
	W, H  float32
}

// Edge connects two nodes (or two lifelines in a sequence diagram).
type Edge struct {
	From   string
	To     string
	Label  string
	Dashed bool
	Arrow  bool
	// Sequence diagram coordinates (Y offset along lifelines).
	SeqY float32
}

// Lifeline is a vertical actor/participant line in a sequence diagram.
type Lifeline struct {
	ID    string
	Label string
	X     float32
	TopY  float32
	BotY  float32
}

// Diagram is a laid-out Mermaid diagram ready to paint.
type Diagram struct {
	Kind      Kind
	Direction string // TD, LR, RL, BT
	Width     float32
	Height    float32
	Nodes     []Node
	Edges     []Edge
	Lifelines []Lifeline
}

var (
	ErrEmpty       = errors.New("empty mermaid diagram")
	ErrUnsupported = errors.New("unsupported mermaid diagram type")
)

// Parse parses Mermaid source and computes a 2D layout.
func Parse(src string) (*Diagram, error) {
	lines := cleanLines(src)
	if len(lines) == 0 {
		return nil, ErrEmpty
	}
	head := strings.Fields(lines[0])
	if len(head) == 0 {
		return nil, ErrEmpty
	}
	kw := strings.ToLower(head[0])
	switch {
	case kw == "flowchart" || kw == "graph":
		dir := "TD"
		if len(head) > 1 {
			d := strings.ToUpper(strings.TrimSuffix(head[1], ";"))
			switch d {
			case "TD", "TB", "LR", "RL", "BT":
				dir = d
			}
		}
		return parseFlowchart(lines[1:], dir)
	case kw == "sequencediagram":
		return parseSequence(lines[1:])
	case kw == "statediagram" || kw == "statediagram-v2":
		return parseState(lines[1:])
	case kw == "classdiagram":
		return parseClass(lines[1:])
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupported, head[0])
	}
}

func cleanLines(src string) []string {
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		s := strings.TrimSpace(raw)
		if s == "" || strings.HasPrefix(s, "%%") {
			continue
		}
		out = append(out, s)
	}
	return out
}

// --- Flowchart ---

var flowEdgeRe = regexp.MustCompile(`^(.+?)\s*(-->|---|-.->|==>|-->\|[^|]+\||--\s+[^-]+?\s+-->)\s*(.+)$`)

func parseFlowchart(lines []string, dir string) (*Diagram, error) {
	nodes := map[string]*Node{}
	var order []string
	var edges []Edge

	ensure := func(token string) string {
		id, label, shape := parseNodeToken(token)
		if id == "" {
			return ""
		}
		n, ok := nodes[id]
		if !ok {
			n = &Node{ID: id, Label: label, Shape: shape}
			nodes[id] = n
			order = append(order, id)
		} else if label != id && n.Label == n.ID {
			n.Label = label
			n.Shape = shape
		}
		return id
	}

	for _, line := range lines {
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "subgraph ") || low == "end" ||
			strings.HasPrefix(low, "classdef ") || strings.HasPrefix(low, "class ") ||
			strings.HasPrefix(low, "style ") || strings.HasPrefix(low, "linkstyle ") ||
			strings.HasPrefix(low, "direction ") {
			continue
		}
		for _, stmt := range strings.Split(line, ";") {
			stmt = strings.TrimSpace(stmt)
			if stmt == "" {
				continue
			}
			if m := flowEdgeRe.FindStringSubmatch(stmt); m != nil {
				left, op, right := strings.TrimSpace(m[1]), strings.TrimSpace(m[2]), strings.TrimSpace(m[3])
				label := ""
				if strings.HasPrefix(op, "-->|") && strings.HasSuffix(op, "|") {
					label = strings.TrimSuffix(strings.TrimPrefix(op, "-->|"), "|")
				} else if strings.HasPrefix(op, "-- ") && strings.HasSuffix(op, " -->") {
					label = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(op, "-- "), " -->"))
				}
				if strings.HasPrefix(right, "|") {
					if end := strings.Index(right[1:], "|"); end >= 0 {
						label = right[1 : 1+end]
						right = strings.TrimSpace(right[2+end:])
					}
				}
				fromID := ensure(left)
				toID := ensure(right)
				if fromID != "" && toID != "" {
					edges = append(edges, Edge{
						From:   fromID,
						To:     toID,
						Label:  label,
						Dashed: strings.Contains(op, "-.-"),
						Arrow:  op != "---",
					})
				}
				continue
			}
			ensure(stmt)
		}
	}

	if len(order) == 0 {
		return nil, ErrEmpty
	}
	return layoutGraph(KindFlowchart, dir, order, nodes, edges), nil
}

func parseNodeToken(tok string) (id, label string, shape Shape) {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return "", "", ShapeRect
	}
	if tok == "[*]" {
		return "[*]", "", ShapeStateStart
	}
	patterns := []struct {
		open, close string
		shape       Shape
	}{
		{"((", "))", ShapeCircle},
		{"[(", ")]", ShapeDatabase},
		{"[", "]", ShapeRect},
		{"(", ")", ShapeRound},
		{"{", "}", ShapeDiamond},
	}
	for _, p := range patterns {
		if i := strings.Index(tok, p.open); i > 0 && strings.HasSuffix(tok, p.close) {
			id = strings.TrimSpace(tok[:i])
			lbl := tok[i+len(p.open) : len(tok)-len(p.close)]
			lbl = strings.Trim(lbl, `"'`)
			if lbl == "" {
				lbl = id
			}
			return id, lbl, p.shape
		}
	}
	// Strip trailing ::class
	if i := strings.Index(tok, ":::"); i > 0 {
		tok = tok[:i]
	}
	return tok, tok, ShapeRect
}

// --- Sequence Diagram ---

var seqEdgeRe = regexp.MustCompile(`^([^-<\s]+)\s*(-->>|->>|-->|->)\s*([^:\s]+)\s*(?::\s*(.*))?$`)

func parseSequence(lines []string) (*Diagram, error) {
	participants := map[string]*Node{}
	var order []string
	var edges []Edge

	ensure := func(id, label string) {
		if _, ok := participants[id]; ok {
			if label != "" && participants[id].Label == id {
				participants[id].Label = label
			}
			return
		}
		if label == "" {
			label = id
		}
		participants[id] = &Node{ID: id, Label: label, Shape: ShapeRound}
		order = append(order, id)
	}

	for _, line := range lines {
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "participant ") || strings.HasPrefix(low, "actor ") {
			rest := strings.TrimSpace(line[strings.IndexByte(line, ' ')+1:])
			if before, after, ok := strings.Cut(rest, " as "); ok {
				ensure(strings.TrimSpace(before), strings.TrimSpace(after))
			} else {
				ensure(rest, rest)
			}
			continue
		}
		if strings.HasPrefix(low, "note ") || strings.HasPrefix(low, "alt ") ||
			strings.HasPrefix(low, "else") || low == "end" ||
			strings.HasPrefix(low, "loop ") || strings.HasPrefix(low, "opt ") ||
			strings.HasPrefix(low, "activate ") || strings.HasPrefix(low, "deactivate ") ||
			strings.HasPrefix(low, "autonumber") {
			continue
		}
		if m := seqEdgeRe.FindStringSubmatch(line); m != nil {
			from, op, to, msg := m[1], m[2], m[3], strings.TrimSpace(m[4])
			ensure(from, from)
			ensure(to, to)
			edges = append(edges, Edge{
				From:   from,
				To:     to,
				Label:  msg,
				Dashed: strings.HasPrefix(op, "--"),
				Arrow:  true,
			})
		}
	}

	if len(order) == 0 {
		return nil, ErrEmpty
	}

	const (
		padX    = float32(28)
		padY    = float32(24)
		colGap  = float32(44)
		boxH    = float32(34)
		rowStep = float32(46)
	)
	d := &Diagram{Kind: KindSequence, Direction: "LR"}
	x := padX
	centerX := map[string]float32{}
	for _, id := range order {
		n := participants[id]
		w := max(float32(len(n.Label))*7.5+28, 96)
		n.X, n.Y, n.W, n.H = x, padY, w, boxH
		d.Nodes = append(d.Nodes, *n)
		centerX[id] = x + w/2
		x += w + colGap
	}
	totalW := max(x-colGap+padX, 240)
	y := padY + boxH + 28
	for i := range edges {
		edges[i].SeqY = y
		y += rowStep
	}
	botY := max(y+12, padY+boxH+60)
	for _, id := range order {
		d.Lifelines = append(d.Lifelines, Lifeline{
			ID:    id,
			Label: participants[id].Label,
			X:     centerX[id],
			TopY:  padY + boxH,
			BotY:  botY,
		})
	}
	d.Edges = edges
	d.Width = totalW
	d.Height = botY + padY
	return d, nil
}

// --- State Diagram ---

var stateEdgeRe = regexp.MustCompile(`^(\[\*\]|[^:\s->]+)\s*-->\s*(\[\*\]|[^:\s]+)\s*(?::\s*(.*))?$`)

func parseState(lines []string) (*Diagram, error) {
	nodes := map[string]*Node{}
	var order []string
	var edges []Edge
	startCount := 0

	ensure := func(tok string) string {
		if tok == "[*]" {
			startCount++
			id := fmt.Sprintf("__star_%d", startCount)
			nodes[id] = &Node{ID: id, Label: "", Shape: ShapeStateStart}
			order = append(order, id)
			return id
		}
		if n, ok := nodes[tok]; ok {
			return n.ID
		}
		nodes[tok] = &Node{ID: tok, Label: tok, Shape: ShapeRound}
		order = append(order, tok)
		return tok
	}

	for _, line := range lines {
		low := strings.ToLower(line)
		if strings.HasPrefix(low, "state ") || low == "{" || low == "}" || strings.HasPrefix(low, "direction ") {
			continue
		}
		if m := stateEdgeRe.FindStringSubmatch(line); m != nil {
			from := ensure(strings.TrimSpace(m[1]))
			to := ensure(strings.TrimSpace(m[2]))
			edges = append(edges, Edge{
				From:  from,
				To:    to,
				Label: strings.TrimSpace(m[3]),
				Arrow: true,
			})
		}
	}
	if len(order) == 0 {
		return nil, ErrEmpty
	}
	return layoutGraph(KindState, "TD", order, nodes, edges), nil
}

// --- Class Diagram ---

var classRelRe = regexp.MustCompile(`^([A-Za-z0-9_.-]+)\s*(<\|--|\*--|o--|-->|--)\s*([A-Za-z0-9_.-]+)\s*(?::\s*(.*))?$`)

func parseClass(lines []string) (*Diagram, error) {
	nodes := map[string]*Node{}
	var order []string
	var edges []Edge

	ensure := func(id string) *Node {
		if n, ok := nodes[id]; ok {
			return n
		}
		n := &Node{ID: id, Label: id, Shape: ShapeClass}
		nodes[id] = n
		order = append(order, id)
		return n
	}

	curClass := ""
	for _, line := range lines {
		if curClass != "" {
			if line == "}" {
				curClass = ""
				continue
			}
			nodes[curClass].Lines = append(nodes[curClass].Lines, line)
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "class ") {
			rest := strings.TrimSpace(line[6:])
			name := strings.TrimSpace(strings.TrimSuffix(rest, "{"))
			ensure(name)
			if strings.HasSuffix(rest, "{") {
				curClass = name
			}
			continue
		}
		if m := classRelRe.FindStringSubmatch(line); m != nil {
			from, op, to, lbl := m[1], m[2], m[3], strings.TrimSpace(m[4])
			ensure(from)
			ensure(to)
			edges = append(edges, Edge{
				From:   from,
				To:     to,
				Label:  lbl,
				Dashed: false,
				Arrow:  op != "--",
			})
			continue
		}
		if before, after, ok := strings.Cut(line, ":"); ok && !strings.ContainsAny(strings.TrimSpace(before), " \t") {
			n := ensure(strings.TrimSpace(before))
			n.Lines = append(n.Lines, strings.TrimSpace(after))
		}
	}
	if len(order) == 0 {
		return nil, ErrEmpty
	}
	return layoutGraph(KindClass, "TD", order, nodes, edges), nil
}

// --- Layered Graph Layout ---

func layoutGraph(kind Kind, dir string, order []string, nodes map[string]*Node, edges []Edge) *Diagram {
	// Size nodes
	for _, id := range order {
		n := nodes[id]
		if n.Shape == ShapeStateStart {
			n.W, n.H = 22, 22
			continue
		}
		maxLen := len(n.Label)
		for _, l := range n.Lines {
			if len(l) > maxLen {
				maxLen = len(l)
			}
		}
		w := max(float32(maxLen)*7.4+28, 92)
		h := float32(36)
		if n.Shape == ShapeDiamond {
			w = max(w+18, 108)
			h = 46
		}
		if len(n.Lines) > 0 {
			h = 34 + float32(len(n.Lines))*18 + 10
		}
		n.W, n.H = w, h
	}

	// Assign layers via longest-path BFS (cycle-safe)
	indeg := map[string]int{}
	adj := map[string][]string{}
	for _, e := range edges {
		adj[e.From] = append(adj[e.From], e.To)
		indeg[e.To]++
	}
	layer := map[string]int{}
	var q []string
	for _, id := range order {
		if indeg[id] == 0 {
			q = append(q, id)
		}
	}
	if len(q) == 0 {
		q = append(q, order[0])
	}
	visits := map[string]int{}
	for len(q) > 0 {
		u := q[0]
		q = q[1:]
		for _, v := range adj[u] {
			if visits[u+"->"+v] > 0 {
				continue
			}
			visits[u+"->"+v]++
			if layer[v] < layer[u]+1 {
				layer[v] = layer[u] + 1
			}
			q = append(q, v)
		}
	}

	maxLayer := 0
	byLayer := map[int][]string{}
	for _, id := range order {
		l := layer[id]
		if l > maxLayer {
			maxLayer = l
		}
		byLayer[l] = append(byLayer[l], id)
	}

	const (
		pad     = float32(24)
		rowGap  = float32(46)
		colGap  = float32(32)
	)
	horizontal := dir == "LR" || dir == "RL"

	var totalW, totalH float32
	if horizontal {
		x := pad
		for l := 0; l <= maxLayer; l++ {
			col := byLayer[l]
			var maxW float32
			y := pad
			for _, id := range col {
				n := nodes[id]
				n.X, n.Y = x, y
				if n.W > maxW {
					maxW = n.W
				}
				y += n.H + colGap
			}
			if y-colGap+pad > totalH {
				totalH = y - colGap + pad
			}
			x += maxW + rowGap
		}
		totalW = x - rowGap + pad
	} else {
		y := pad
		for l := 0; l <= maxLayer; l++ {
			row := byLayer[l]
			var maxH float32
			x := pad
			for _, id := range row {
				n := nodes[id]
				n.X, n.Y = x, y
				if n.H > maxH {
					maxH = n.H
				}
				x += n.W + colGap
			}
			if x-colGap+pad > totalW {
				totalW = x - colGap + pad
			}
			y += maxH + rowGap
		}
		totalH = y - rowGap + pad
	}

	d := &Diagram{
		Kind:      kind,
		Direction: dir,
		Width:     max(totalW, 200),
		Height:    max(totalH, 100),
		Edges:     edges,
	}
	for _, id := range order {
		d.Nodes = append(d.Nodes, *nodes[id])
	}
	return d
}
