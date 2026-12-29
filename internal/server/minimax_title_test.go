package server

import "testing"

func TestMiniMaxRequiresUniqueCurrentTitle(t *testing.T) {
	names := map[string]string{"a": "NAV 客户月报", "b": " nav 客户月报 ", "c": "客户投资复核", "d": " "}
	for _, id := range []string{"a", "b", "d", "notTracked"} {
		if uniqueMiniTitle(id, names) != "" {
			t.Fatalf("unexpected jump for %q", id)
		}
	}
	if uniqueMiniTitle("c", names) != "客户投资复核" {
		t.Fatal("expected exact title")
	}
}
