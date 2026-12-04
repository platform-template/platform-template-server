package domain

// MaxQuantity is the maximum quantity accepted by a new user command.
// Stored quantities and previously accepted Saga operations retain their range.
const MaxQuantity int64 = 1_000_000_000

func ValidQuantity(quantity int64) bool {
	return quantity > 0 && quantity <= MaxQuantity
}

// MaxServings bounds new recipe or meal commands.
const MaxServings int64 = 10_000

func ValidServings(servings int64) bool {
	return servings > 0 && servings <= MaxServings
}
