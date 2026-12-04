package jsonnumber

import (
	"math"
	"testing"
)

func TestSafeJSONIntegerBoundaries(t *testing.T) {
	if !SafeNonnegative(0, MaxSafeInteger) || SafeNonnegative(-1) ||
		SafeNonnegative(MaxSafeInteger+1) || SafeNonnegative(math.MaxInt64) {
		t.Fatal("invalid nonnegative JSON integer boundary")
	}
	if !SafeUnsigned(0) || !SafeUnsigned(uint64(MaxSafeInteger)) ||
		SafeUnsigned(uint64(MaxSafeInteger)+1) || SafeUnsigned(math.MaxUint64) {
		t.Fatal("invalid unsigned JSON integer boundary")
	}
}
