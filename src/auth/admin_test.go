package auth

import "testing"

func TestIsAdminCharacter(t *testing.T) {
	list := " Skye Meadows , 90000001"
	for _, c := range []struct {
		id   int64
		name string
		want bool
	}{
		{1, "Skye Meadows", true},
		{1, "skye meadows", true},
		{90000001, "An Alt", true},
		{2, "Skye", false},
		{2, "Someone Else", false},
	} {
		if got := IsAdminCharacter(list, c.id, c.name); got != c.want {
			t.Errorf("%d %q: got %v, want %v", c.id, c.name, got, c.want)
		}
	}
	if IsAdminCharacter("", 1, "") || IsAdminCharacter(" , ", 1, "") {
		t.Error("an empty list should make nobody admin")
	}
}
