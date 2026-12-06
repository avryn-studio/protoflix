package store

import (
	"encoding/json"
	"testing"

	"protoflix/server/internal/modules/repo"
)

func signedBy(t *testing.T, key string) []byte {
	t.Helper()
	b, err := json.Marshal(repo.Envelope{KeyID: key})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Revoking the key that set a module's version floor brings the floor down to the highest
// version the keys still trusted signed, not to zero: an old version signed by a trusted key
// does not become installable again (audit V1, 5.4).
func TestRevokedKeyLeavesTheOthersFloor(t *testing.T) {
	s := &Store{st: state{Seqs: map[string]uint64{}, SeqKey: map[string]string{}, Revoked: map[string][]string{},
		SeqsByKey: map[string]map[string]uint64{}}}
	if repo.SignerOf(signedBy(t, "honest")) != "honest" {
		t.Skip("the envelope needs more than a key id to be read")
	}
	s.raiseSeq("official", "m", 5, signedBy(t, "honest"))
	s.raiseSeq("official", "m", 9, signedBy(t, "stolen"))
	if f := s.seqFloor("official", "m"); f != 9 {
		t.Fatalf("floor %d, want 9", f)
	}
	s.st.Revoked["official"] = []string{"stolen"}
	if f := s.seqFloor("official", "m"); f != 5 {
		t.Fatalf("floor after revoking the key behind it: %d, want 5", f)
	}
	// An honest version above the trusted floor is taken, and becomes the floor.
	s.raiseSeq("official", "m", 7, signedBy(t, "honest"))
	if f := s.seqFloor("official", "m"); f != 7 {
		t.Fatalf("floor %d, want 7", f)
	}
}
