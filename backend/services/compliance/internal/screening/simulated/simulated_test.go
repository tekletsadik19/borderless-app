package simulated

import (
	"context"
	"testing"
	"time"

	"github.com/borderless/backend/services/compliance/internal/screening"
)

func screen(t *testing.T, dataset string, q screening.Query) screening.Outcome {
	t.Helper()
	res, err := Screener{}.Screen(context.Background(), dataset, []screening.Query{q})
	if err != nil {
		t.Fatal(err)
	}
	return screening.DefaultThresholds.Decide(res[0].Matches)
}

func TestKnownTestEntitiesHit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		dataset string
		q       screening.Query
		want    screening.Outcome
	}{
		{"exact name and birth date", "sanctions", screening.Query{Names: []string{"Ivan Testovich Sanctionov"}, BirthDate: "1970-01-01"}, screening.OutcomeHit},
		{"reordered, different case", "sanctions", screening.Query{Names: []string{"SANCTIONOV Ivan Testovich"}}, screening.OutcomeHit},
		{"different birth date", "sanctions", screening.Query{Names: []string{"Ivan Testovich Sanctionov"}, BirthDate: "1985-05-05"}, screening.OutcomePotentialMatch},
		{"partial name", "sanctions", screening.Query{Names: []string{"Ivan Sanctionov"}}, screening.OutcomeClear},
		{"Ge'ez form", "sanctions", screening.Query{Names: screening.Names("ቡላቡላ ጎሎሞ ተሴቲ")}, screening.OutcomeHit},
		{"Latin form", "sanctions", screening.Query{Names: []string{"Bulabula Golomo Teseti"}}, screening.OutcomeHit},
		{"PEP not in sanctions", "sanctions", screening.Query{Names: []string{"Pepita Examplova Politika"}}, screening.OutcomeClear},
		{"PEP in default", "default", screening.Query{Names: []string{"Pepita Examplova Politika"}}, screening.OutcomeHit},
	} {
		if got := screen(t, tc.dataset, tc.q); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}

// Common Ethiopian names, in both scripts, must not match the fictional
// list: the simulated provider is used in demos with real-looking names.
func TestCommonEthiopianNamesAreClear(t *testing.T) {
	for _, n := range []string{
		"Abebe Bikila", "Almaz Ayana", "Tirunesh Dibaba", "Haile Gebrselassie", "Kenenisa Bekele",
		"Meseret Defar", "Girma Wolde", "Tsegaye Kebede", "Hirut Kassa", "Mekdes Tesfaye",
		"አበበ ቢቂላ", "አልማዝ አያና", "ጥሩነሽ ዲባባ", "ቀነኒሳ በቀለ", "መሰረት ደፋር", "ጸጋዬ ከበደ",
	} {
		if got := screen(t, "default", screening.Query{Names: screening.Names(n)}); got != screening.OutcomeClear {
			t.Errorf("%s: %s, want CLEAR", n, got)
		}
	}
}

func TestListVersionIsFreshAndDaily(t *testing.T) {
	now := time.Date(2026, 12, 4, 15, 30, 0, 0, time.UTC)
	v, err := Screener{Now: func() time.Time { return now }}.ListVersion(context.Background(), "sanctions")
	if err != nil || v.Version != "simulated-20261204" || !v.UpdatedAt.Equal(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("ListVersion = %+v, %v", v, err)
	}
}

func TestNameSimilarity(t *testing.T) {
	if s := NameSimilarity("Abebe Bikila", "bikila abebe"); s != 1 {
		t.Fatalf("order and case must not matter: %v", s)
	}
	if s := NameSimilarity("Abebe", ""); s != 0 {
		t.Fatalf("empty = %v", s)
	}
	if a, b := NameSimilarity("Sanctionov", "Sanctionof"), NameSimilarity("Sanctionov", "Bekele"); a <= b {
		t.Fatalf("near spelling %v should beat a different name %v", a, b)
	}
}
