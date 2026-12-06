package notify

import (
	"strings"
	"testing"
	"time"
)

// Every kind has copy in every supported language, and no placeholder is left
// unfilled once its parameters are given.
func TestTemplates_EveryKindEveryLanguage(t *testing.T) {
	params := map[string]string{"recipient": "Tigist", "pair": "EUR/ETB", "rate": "152.40", "reason": "not enough money"}
	for kind := range required {
		for _, l := range Locales {
			c, ok := Render(kind, l, params)
			if !ok || strings.TrimSpace(c.Title) == "" || strings.TrimSpace(c.Body) == "" {
				t.Errorf("%s/%s: %+v ok=%v", kind, l, c, ok)
			}
			if strings.ContainsAny(c.Title+c.Body, "{}") {
				t.Errorf("%s/%s has an unfilled placeholder: %q", kind, l, c.Body)
			}
		}
	}
}

func TestTemplates_UnknownLocaleFallsBackToEnglish(t *testing.T) {
	c, ok := Render(TransferCompleted, Locale("fr"), map[string]string{"recipient": "X"})
	if !ok || c.Title != "Money delivered" {
		t.Fatalf("%+v %v", c, ok)
	}
}

func TestQuietUntil(t *testing.T) {
	p := Preferences{Locale: English, PushEnabled: true, QuietStart: 22 * 60, QuietEnd: 7 * 60, UTCOffset: 0}
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.UTC) }
	if _, q := p.QuietUntil(at(12, 0)); q {
		t.Fatal("noon is not quiet")
	}
	end, q := p.QuietUntil(at(23, 30))
	if !q || !end.Equal(time.Date(2026, 1, 2, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("23:30 -> %v %v", end, q)
	}
	end, q = p.QuietUntil(at(3, 15))
	if !q || !end.Equal(time.Date(2026, 1, 1, 7, 0, 0, 0, time.UTC)) {
		t.Fatalf("03:15 -> %v %v", end, q)
	}
	same := Preferences{QuietStart: 600, QuietEnd: 600}
	if _, q := same.QuietUntil(at(10, 0)); q {
		t.Fatal("an empty window is no quiet hours")
	}
	if (Preferences{Locale: "xx", QuietStart: -1, QuietEnd: -1}).Valid() || !(Preferences{Locale: Oromo, QuietStart: -1, QuietEnd: -1}).Valid() ||
		(Preferences{Locale: English, QuietStart: 5000, QuietEnd: 10}).Valid() || (Preferences{Locale: English, QuietStart: -1, QuietEnd: -1, UTCOffset: 99999}).Valid() {
		t.Fatal("validation")
	}
}
