package domain

import (
	"fmt"
	"time"
)

func WeeklyListName(weekStart string) (string, error) {
	monday, err := time.Parse(time.DateOnly, weekStart)
	if err != nil || monday.Format(time.DateOnly) != weekStart ||
		monday.Weekday() != time.Monday || monday.Year() < 1000 {
		return "", ErrInvalidList
	}
	sunday := monday.AddDate(0, 0, 6)
	if sunday.Year() > 9999 {
		return "", ErrInvalidList
	}
	startFormat := "02.01"
	if monday.Year() != sunday.Year() {
		startFormat = "02.01.2006"
	}
	return fmt.Sprintf("Покупки на %s–%s", monday.Format(startFormat), sunday.Format("02.01.2006")), nil
}
