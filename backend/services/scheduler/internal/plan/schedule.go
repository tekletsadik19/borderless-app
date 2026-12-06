// Package plan is the scheduler's domain: when recurring transfers are due,
// how each occurrence runs exactly once, and when a rate alert fires.
package plan

import (
	"fmt"
	"time"
)

// Frequency is how often a plan runs.
type Frequency string

// The supported frequencies.
const (
	Weekly   Frequency = "WEEKLY"
	Biweekly Frequency = "BIWEEKLY"
	Monthly  Frequency = "MONTHLY"
)

// Valid says whether f is a supported frequency.
func (f Frequency) Valid() bool { return f == Weekly || f == Biweekly || f == Monthly }

// Next is the first scheduled time after t. Monthly plans keep their anchor
// day and clamp to the end of short months (anchor 31: Jan 31, Feb 28, Mar 31),
// instead of drifting to the 28th for good. Times are in UTC.
func Next(t time.Time, f Frequency, anchorDay int) (time.Time, error) {
	t = t.UTC()
	switch f {
	case Weekly:
		return t.AddDate(0, 0, 7), nil
	case Biweekly:
		return t.AddDate(0, 0, 14), nil
	case Monthly:
		y, m, _ := t.Date()
		m++
		if m > time.December {
			m, y = time.January, y+1
		}
		day := anchorDay
		if last := daysIn(y, m); day > last {
			day = last
		}
		return time.Date(y, m, day, t.Hour(), t.Minute(), t.Second(), 0, time.UTC), nil
	}
	return time.Time{}, fmt.Errorf("plan: unknown frequency %q", f)
}

// NextAfter is the first scheduled time strictly after now, stepping from t.
// It is how a plan that was down for several periods resumes: it runs the
// missed period once at most, never once per missed period.
func NextAfter(t, now time.Time, f Frequency, anchorDay int) (time.Time, error) {
	for i := 0; i < 1000; i++ {
		n, err := Next(t, f, anchorDay)
		if err != nil {
			return time.Time{}, err
		}
		t = n
		if t.After(now) {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("plan: schedule did not reach %s", now)
}

func daysIn(y int, m time.Month) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
