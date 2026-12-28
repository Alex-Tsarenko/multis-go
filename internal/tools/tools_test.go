package tools

import "testing"

func TestRegistrySpecsOrderIsStable(t *testing.T) {
	r := NewRegistry()
	first := r.Specs()
	if len(first) == 0 {
		t.Fatal("expected non-empty specs")
	}
	for i := 0; i < 20; i++ {
		next := r.Specs()
		if len(next) != len(first) {
			t.Fatalf("len mismatch: got %d, want %d", len(next), len(first))
		}
		for j := range first {
			if next[j].Name != first[j].Name {
				t.Fatalf("iteration %d index %d: got %q, want %q", i, j, next[j].Name, first[j].Name)
			}
		}
	}
}
