package nutrition

import (
	"math"
	"testing"
)

func TestPublicNumericLimits(t *testing.T) {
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
	if !ValidServings(MaxServings) || ValidServings(MaxServings+1) || ValidServings(0) {
		t.Fatal("invalid servings boundary")
	}
	if !SafeQuantities(0, MaxPublicInteger) || SafeQuantities(-1) || SafeQuantities(MaxPublicInteger+1) ||
		SafeQuantities(math.MaxInt64) {
		t.Fatal("invalid JSON quantity boundary")
	}
	if !SafeVersion(uint64(MaxPublicInteger)) || SafeVersion(uint64(MaxPublicInteger)+1) ||
		SafeVersion(math.MaxUint64) {
		t.Fatal("invalid JSON version boundary")
	}
}
