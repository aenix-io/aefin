package report

import "sort"

// grid holds amounts by category and column key.
type grid map[string]map[string]Dec

func (g grid) add(cat, col string, v Dec) {
	m := g[cat]
	if m == nil {
		m = map[string]Dec{}
		g[cat] = m
	}
	m[col] += v
}

// treeNode is a category row with its subtree's sums.
type treeNode struct {
	id      string
	level   int
	hasKids bool
	vals    map[string]Dec
}

// tree lays out the categories of g as the category tree: every category
// with amounts and its ancestors, parents before children in the tree's
// order, each node holding its own amounts plus its descendants'.
func (c *ctx) tree(g grid) []treeNode {
	in := map[string]bool{}
	for id := range g {
		for x, n := id, 0; x != "" && n < 32; n++ {
			in[x] = true
			x = c.cats[x].Parent
		}
	}
	var roots []string
	for id := range in {
		if p := c.cats[id].Parent; p == "" || !in[p] {
			roots = append(roots, id)
		}
	}
	order := func(ids []string) {
		sort.SliceStable(ids, func(i, j int) bool {
			a, b := c.cats[ids[i]], c.cats[ids[j]]
			if a.Order != b.Order {
				return a.Order < b.Order
			}
			na, nb := c.catName(ids[i]), c.catName(ids[j])
			if na != nb {
				return na < nb
			}
			return ids[i] < ids[j]
		})
	}
	order(roots)
	var out []treeNode
	var walk func(id string, level int) map[string]Dec
	walk = func(id string, level int) map[string]Dec {
		pos := len(out)
		out = append(out, treeNode{id: id, level: level})
		vals := map[string]Dec{}
		for k, v := range g[id] {
			vals[k] += v
		}
		var kids []string
		for _, k := range c.children[id] {
			if in[k] {
				kids = append(kids, k)
			}
		}
		order(kids)
		for _, k := range kids {
			for col, v := range walk(k, level+1) {
				vals[col] += v
			}
		}
		out[pos].vals = vals
		out[pos].hasKids = len(kids) > 0
		return vals
	}
	for _, r := range roots {
		walk(r, 0)
	}
	return out
}
