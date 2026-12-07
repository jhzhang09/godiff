package git

// GraphEdge connects a commit row's lane to the next row's lane.
type GraphEdge struct {
	FromCol int
	ToCol   int
	Color   int
}

// GraphRow describes the commit graph layout for a single commit row.
type GraphRow struct {
	Column      int
	Color       int
	NumLanes    int
	HasIncoming bool
	Edges       []GraphEdge
}

// ComputeGraph computes compact IDEA-style commit graph lanes for commits in topological/log order.
func ComputeGraph(commits []Commit) []GraphRow {
	if len(commits) == 0 {
		return nil
	}
	type lane struct {
		hash  string
		color int
	}
	var lanes []lane
	nextColor := 0
	allocColor := func() int {
		c := nextColor
		nextColor++
		return c
	}

	rows := make([]GraphRow, len(commits))
	for i, cm := range commits {
		col := -1
		for idx, l := range lanes {
			if l.hash == cm.Hash {
				col = idx
				break
			}
		}
		hasIncoming := col != -1
		if col == -1 {
			col = len(lanes)
			lanes = append(lanes, lane{hash: cm.Hash, color: allocColor()})
		}
		commitColor := lanes[col].color

		// Build next row's active lanes.
		var next []lane
		placedFirstParent := false
		for idx, l := range lanes {
			if l.hash == cm.Hash {
				if idx == col && len(cm.Parents) > 0 && !placedFirstParent {
					placedFirstParent = true
					next = append(next, lane{hash: cm.Parents[0], color: commitColor})
				}
				continue
			}
			next = append(next, l)
		}
		// Deduplicate if first parent was already tracked in another lane.
		dedup := next[:0]
		seen := map[string]bool{}
		for _, l := range next {
			if seen[l.hash] {
				continue
			}
			seen[l.hash] = true
			dedup = append(dedup, l)
		}
		next = dedup

		// Additional parents (merge commits) fork new lanes if not already present.
		for pIdx := 1; pIdx < len(cm.Parents); pIdx++ {
			p := cm.Parents[pIdx]
			if !seen[p] {
				seen[p] = true
				next = append(next, lane{hash: p, color: allocColor()})
			}
		}

		// Record edges from current lanes/commit to next lanes.
		var edges []GraphEdge
		nextColOf := func(h string) int {
			for ni, nl := range next {
				if nl.hash == h {
					return ni
				}
			}
			return -1
		}
		if len(cm.Parents) > 0 {
			for _, p := range cm.Parents {
				if tc := nextColOf(p); tc >= 0 {
					c := commitColor
					if p != cm.Parents[0] {
						c = next[tc].color
					}
					edges = append(edges, GraphEdge{FromCol: col, ToCol: tc, Color: c})
				}
			}
		}
		for idx, l := range lanes {
			if l.hash == cm.Hash {
				continue
			}
			if tc := nextColOf(l.hash); tc >= 0 {
				edges = append(edges, GraphEdge{FromCol: idx, ToCol: tc, Color: l.color})
			}
		}

		maxCols := max(len(lanes), len(next))
		rows[i] = GraphRow{
			Column:      col,
			Color:       commitColor,
			NumLanes:    maxCols,
			HasIncoming: hasIncoming,
			Edges:       edges,
		}
		lanes = next
	}
	return rows
}
