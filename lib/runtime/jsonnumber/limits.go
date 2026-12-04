package jsonnumber

import "errors"

const MaxSafeInteger int64 = 1<<53 - 1

var ErrUnsafeInteger = errors.New("value exceeds the safe JSON integer range")

func SafeNonnegative(values ...int64) bool {
	for _, value := range values {
		if value < 0 || value > MaxSafeInteger {
			return false
		}
	}
	return true
}

func SafeUnsigned(value uint64) bool {
	return value <= uint64(MaxSafeInteger)
}
