// Package nutrition defines the limits of public nutrition commands and JSON numbers.
// Internal quantities and Saga counters retain their int64/uint64 range.
package nutrition

import "errors"

const (
	// A billion base units is 1,000 tonnes in grams or a million litres.
	MaxQuantity int64 = 1_000_000_000
	// Enough portions for a large event, with bounded recipe scaling.
	MaxServings int64 = 10_000
	// Maximum integer that JavaScript Number can represent without ambiguity.
	MaxPublicInteger int64 = 1<<53 - 1
)

var ErrUnsafePublicNumber = errors.New("nutrition value exceeds the safe JSON integer range")

func ValidQuantity(quantity int64) bool {
	return quantity > 0 && quantity <= MaxQuantity
}

func ValidServings(servings int64) bool {
	return servings > 0 && servings <= MaxServings
}

// SafeQuantities also accepts zero for accumulated quantities, not command inputs.
func SafeQuantities(quantities ...int64) bool {
	for _, quantity := range quantities {
		if quantity < 0 || quantity > MaxPublicInteger {
			return false
		}
	}
	return true
}

func SafeVersion(version uint64) bool {
	return version <= uint64(MaxPublicInteger)
}
