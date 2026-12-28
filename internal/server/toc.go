package server

import (
	"fmt"

	"github.com/Mimic890/hyperhack/internal/content"
)

// Geometry of the branched contents tree; the CSS mirrors these numbers.
// A row is the height of one heading; the tree inside a section starts with the
// top padding and ends with the same padding below the last child.
const (
	tocRow    = 44
	tocPad    = 6
	tocTrunk  = 14
	tocRadius = 10
	tocEndX   = 32 // indent 40 minus 8
)

// tocNode is one heading of the contents tree. Children are the deeper headings
// that follow it (h4 under h3 under h2).
type tocNode struct {
	content.TOCItem
	Children []*tocNode

	// The fields below are filled by tocTree for the template.
	Sec    bool   // has children: a folding section instead of a link row
	BodyH  int    // height of the folded-out tree, in px
	Trunk  string // SVG path of the vertical trunk in a section
	Branch string // SVG path of the branch to this row, drawn in the parent section
	Reach  string // SVG path of the accent line from the parent trunk to this row
}

// tocTree turns the flat h2-h4 list into nested sections and rows, and computes the
// branch paths for the SVG lines of each section.
func tocTree(items []content.TOCItem) []*tocNode {
	var roots []*tocNode
	var stack []*tocNode
	for _, it := range items {
		n := &tocNode{TOCItem: it}
		for len(stack) > 0 && stack[len(stack)-1].Level >= n.Level {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			roots = append(roots, n)
		} else {
			p := stack[len(stack)-1]
			p.Children = append(p.Children, n)
		}
		stack = append(stack, n)
	}
	for _, n := range roots {
		measureTOC(n)
	}
	return roots
}

// measureTOC sets the heights and paths of n and its descendants; it returns the
// open height of n (its row plus its folded-out tree).
func measureTOC(n *tocNode) int {
	if len(n.Children) == 0 {
		n.Sec = false
		return tocRow
	}
	n.Sec = true
	y, lastCenter := tocPad, 0
	for _, c := range n.Children {
		h := measureTOC(c)
		center := y + tocRow/2
		c.Branch = fmt.Sprintf("M %d %d A %d %d 0 0 0 %d %d H %d",
			tocTrunk, center-tocRadius, tocRadius, tocRadius, tocTrunk+tocRadius, center, tocEndX)
		c.Reach = fmt.Sprintf("M %d 0 V %d A %d %d 0 0 0 %d %d H %d",
			tocTrunk, center-tocRadius, tocRadius, tocRadius, tocTrunk+tocRadius, center, tocEndX)
		y += h
		lastCenter = center
	}
	n.Trunk = fmt.Sprintf("M %d 0 V %d", tocTrunk, lastCenter-tocRadius)
	n.BodyH = y + tocPad
	return tocRow + n.BodyH
}
