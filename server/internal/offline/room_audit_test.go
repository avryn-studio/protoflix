package offline

import "testing"

// A conversion leaves 10 GiB on the disk of the copies, which often holds the database (audit V1, 11.5).
func TestACopyLeavesRoomOnTheDisk(t *testing.T) {
	defer func(f func(string) (int64, bool)) { FreeBytes = f }(FreeBytes)
	FreeBytes = func(string) (int64, bool) { return 15 << 30, true }
	if !roomFor("x", 4<<30) {
		t.Fatal("refused with room left")
	}
	if roomFor("x", 6<<30) {
		t.Fatal("taken below the room to keep")
	}
	FreeBytes = func(string) (int64, bool) { return 0, false }
	if !roomFor("x", 6<<30) {
		t.Fatal("refused when the room is unknown")
	}
}
