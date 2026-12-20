// SPDX-License-Identifier: GPL-3.0-only

package detect

import "slices"

// ahoCorasick finds every pattern occurring in a text in one pass, so that
// thousands of contains patterns and regex literals cost one scan of a body.
// Children are kept sparse: a dense 256-entry table per node would cost about
// 1KB per node, far too much for tens of thousands of patterns.
type ahoCorasick struct {
	nodes []acNode
	root  [256]int32
}

type acNode struct {
	keys     []byte
	children []int32
	fail     int32
	out      []int32
}

func (n *acNode) child(c byte) int32 {
	if i, ok := slices.BinarySearch(n.keys, c); ok {
		return n.children[i]
	}
	return -1
}

func newAhoCorasick(patterns []string) *ahoCorasick {
	ac := &ahoCorasick{nodes: []acNode{{}}}
	for pi, p := range patterns {
		node := int32(0)
		for j := 0; j < len(p); j++ {
			c := p[j]
			next := ac.nodes[node].child(c)
			if next < 0 {
				next = int32(len(ac.nodes))
				ac.nodes = append(ac.nodes, acNode{})
				n := &ac.nodes[node]
				i, _ := slices.BinarySearch(n.keys, c)
				n.keys = slices.Insert(n.keys, i, c)
				n.children = slices.Insert(n.children, i, next)
			}
			node = next
		}
		ac.nodes[node].out = append(ac.nodes[node].out, int32(pi))
	}
	var queue []int32
	for c := range 256 {
		ac.root[c] = 0
		if n := ac.nodes[0].child(byte(c)); n >= 0 {
			ac.root[c] = n
			queue = append(queue, n)
		}
	}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		n := ac.nodes[node]
		for i, c := range n.keys {
			child := n.children[i]
			ac.nodes[child].fail = ac.step(n.fail, c)
			ac.nodes[child].out = append(ac.nodes[child].out, ac.nodes[ac.nodes[child].fail].out...)
			queue = append(queue, child)
		}
	}
	return ac
}

// step follows the goto function from node on c, falling back along fail
// links.
func (ac *ahoCorasick) step(node int32, c byte) int32 {
	for node != 0 {
		if next := ac.nodes[node].child(c); next >= 0 {
			return next
		}
		node = ac.nodes[node].fail
	}
	return ac.root[c]
}

// find calls hit once for each pattern index found in text.
func (ac *ahoCorasick) find(text string, hit func(int32)) {
	var seen map[int32]bool
	node := int32(0)
	for i := 0; i < len(text); i++ {
		node = ac.step(node, text[i])
		for _, p := range ac.nodes[node].out {
			if seen == nil {
				seen = map[int32]bool{}
			}
			if !seen[p] {
				seen[p] = true
				hit(p)
			}
		}
	}
}
