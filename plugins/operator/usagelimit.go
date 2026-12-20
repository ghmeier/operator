package operator

import (
	"fmt"
	"time"
)

type UsageLimitError struct {
	Provider string
	ResetsAt time.Time
}

func (limit *UsageLimitError) Error() string {
	if limit.ResetsAt.IsZero() {
		return limit.Provider + " reached its usage limit"
	}
	return fmt.Sprintf("%s reached its usage limit until %s", limit.Provider, describeMoment(limit.ResetsAt, time.Now()))
}

func describeMoment(at, now time.Time) string {
	const dayLayout = "2006-01-02"
	if at.Local().Format(dayLayout) == now.Local().Format(dayLayout) {
		return at.Local().Format("15:04")
	}
	return at.Local().Format("Mon 15:04")
}
