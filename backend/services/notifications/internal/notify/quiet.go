package notify

import "time"

// Preferences are a person's notification settings.
type Preferences struct {
	Locale      Locale
	PushEnabled bool
	// QuietStart and QuietEnd are minutes after local midnight; both -1 means
	// no quiet hours. A window whose end is before its start crosses midnight.
	QuietStart, QuietEnd int
	// UTCOffset is the person's offset from UTC in minutes.
	UTCOffset int
}

// DefaultPreferences is what a person with no saved settings gets.
func DefaultPreferences() Preferences {
	return Preferences{Locale: English, PushEnabled: true, QuietStart: -1, QuietEnd: -1}
}

// HasQuietHours says whether a window is set.
func (p Preferences) HasQuietHours() bool {
	return p.QuietStart >= 0 && p.QuietEnd >= 0 && p.QuietStart != p.QuietEnd
}

// QuietUntil returns when quiet hours end if now falls inside them, and
// whether it does.
func (p Preferences) QuietUntil(now time.Time) (time.Time, bool) {
	if !p.HasQuietHours() {
		return time.Time{}, false
	}
	local := now.UTC().Add(time.Duration(p.UTCOffset) * time.Minute)
	minute := local.Hour()*60 + local.Minute()
	inside := false
	if p.QuietStart < p.QuietEnd {
		inside = minute >= p.QuietStart && minute < p.QuietEnd
	} else {
		inside = minute >= p.QuietStart || minute < p.QuietEnd
	}
	if !inside {
		return time.Time{}, false
	}
	// Minutes until the window ends, possibly tomorrow.
	wait := p.QuietEnd - minute
	if wait <= 0 {
		wait += 24 * 60
	}
	end := now.UTC().Truncate(time.Minute).Add(time.Duration(wait) * time.Minute)
	return end, true
}

// Valid checks a preferences value from a caller.
func (p Preferences) Valid() bool {
	if !p.Locale.Valid() {
		return false
	}
	if p.UTCOffset < -14*60 || p.UTCOffset > 14*60 {
		return false
	}
	if p.QuietStart == -1 && p.QuietEnd == -1 {
		return true
	}
	return p.QuietStart >= 0 && p.QuietStart < 24*60 && p.QuietEnd >= 0 && p.QuietEnd < 24*60
}
