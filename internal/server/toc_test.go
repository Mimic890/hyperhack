package server

import (
	"testing"

	"github.com/Mimic890/hyperhack/internal/content"
)

func TestTOCTree(t *testing.T) {
	items := []content.TOCItem{
		{Level: 2, ID: "a", Title: "A"},
		{Level: 3, ID: "a1", Title: "A1"},
		{Level: 4, ID: "a1x", Title: "A1x"},
		{Level: 3, ID: "a2", Title: "A2"},
		{Level: 2, ID: "b", Title: "B"},
		{Level: 4, ID: "b4", Title: "B4"},
	}
	roots := tocTree(items)
	if len(roots) != 2 || roots[0].ID != "a" || roots[1].ID != "b" {
		t.Fatalf("roots = %+v", roots)
	}
	a := roots[0]
	if len(a.Children) != 2 || a.Children[0].ID != "a1" || a.Children[1].ID != "a2" {
		t.Fatalf("children of a = %+v", a.Children)
	}
	if got := a.Children[0].Children; len(got) != 1 || got[0].ID != "a1x" || got[0].Children != nil {
		t.Fatalf("children of a1 = %+v", got)
	}
	// A heading deeper than 2 directly under b hangs off b.
	if got := roots[1].Children; len(got) != 1 || got[0].ID != "b4" || got[0].Sec {
		t.Fatalf("children of b = %+v", got)
	}
	if a.Children[0].Children[0].Sec {
		t.Error("leaf marked as a section")
	}
	// Heights: a leaf row is 36px; a section adds its 6px top, the children and 6px bottom.
	if h := a.Children[0].Children[0]; h.BodyH != 0 || h.Sec {
		t.Errorf("leaf geometry = %+v", h)
	}
	if h := a.Children[0]; h.BodyH != tocPad*2+tocRow {
		t.Errorf("a1 body = %d, want %d", h.BodyH, tocPad*2+tocRow)
	}
	if h := a; h.BodyH != tocPad*2+(tocRow+(tocPad*2+tocRow))+tocRow {
		t.Errorf("a body = %d", h.BodyH)
	}
	// Branches: the first child of a1 centers in the first 44px row after the 6px pad.
	if want := "M 14 14 A 10 10 0 0 0 24 24 H 32"; a.Children[0].Branch != want {
		t.Errorf("a1 branch = %q, want %q", a.Children[0].Branch, want)
	}
	if want := "M 14 0 V 98"; a.Trunk != want {
		t.Errorf("a trunk = %q, want %q", a.Trunk, want)
	}
	if got := tocTree(nil); got != nil {
		t.Errorf("empty tree = %v", got)
	}
}
