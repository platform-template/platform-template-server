package domain

import "testing"

func TestCommandQuantityLimits(t *testing.T) {
	for _, tc := range []struct {
		value int64
		want  bool
	}{
		{0, false}, {-1, false}, {1, true}, {MaxQuantity, true}, {MaxQuantity + 1, false},
	} {
		if ValidQuantity(tc.value) != tc.want {
			t.Errorf("quantity %d: want %t", tc.value, tc.want)
		}
	}
}

func TestCommandServingsLimits(t *testing.T) {
	if !ValidServings(1) || !ValidServings(MaxServings) ||
		ValidServings(MaxServings+1) || ValidServings(0) || ValidServings(-1) {
		t.Fatal("invalid servings boundary")
	}
}
