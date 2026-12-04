package domain

const MaxQuantity int64 = 1_000_000_000

func ValidQuantity(quantity int64) bool {
	return quantity > 0 && quantity <= MaxQuantity
}
