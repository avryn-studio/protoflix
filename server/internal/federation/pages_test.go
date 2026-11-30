package federation

import "testing"

// A page ends at a work only: a series never leaves its episodes behind.
func TestPageBounds(t *testing.T) {
	items := []CatalogItem{
		{ID: "film"},
		{ID: "series"}, {ID: "s1", Parent: "series"}, {ID: "e1", Parent: "s1"}, {ID: "e2", Parent: "s1"},
		{ID: "film2"},
	}
	got := pageBounds(items, 2)
	want := [][2]int{{0, 5}, {5, 6}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("pages %v, want %v", got, want)
	}
	if b := pageBounds(nil, 2); len(b) != 1 || b[0] != [2]int{0, 0} {
		t.Fatalf("empty catalogue: %v", b)
	}
}

// Seasons and episodes listed after every work come back to their work.
func TestWorkOrder(t *testing.T) {
	items := []CatalogItem{{ID: "series"}, {ID: "film"}, {ID: "s1", Parent: "series"}, {ID: "e1", Parent: "s1"}, {ID: "lost", Parent: "gone"}}
	got := workOrder(items)
	var ids []string
	for _, it := range got {
		ids = append(ids, it.ID)
	}
	if len(ids) != 4 || ids[0] != "series" || ids[1] != "s1" || ids[2] != "e1" || ids[3] != "film" {
		t.Fatalf("order %v", ids)
	}
}
