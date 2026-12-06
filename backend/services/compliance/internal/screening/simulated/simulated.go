// Package simulated is a deterministic stand-in for a sanctions matching
// engine, for local development, CI and demos. Its list is a handful of
// obviously fictional people; its scoring is a simple token-level
// Jaro-Winkler, not a real matcher. Never use it to screen real people.
//
// Test entities (all fictional):
//
//	sim-ivan-sanctionov   Ivan Testovich Sanctionov, born 1970-01-01   sanctions
//	sim-bulabula-teseti   ቡላቡላ ጎሎሞ ተሴቲ / Bulabula Golomo Teseti        sanctions
//	sim-pepita-politika   Pepita Examplova Politika                     PEP only ("default" dataset)
//
// Screening "Ivan Testovich Sanctionov" is a HIT; the same name with a
// different birth date (e.g. 1985-05-05) scores 0.8, a POTENTIAL_MATCH
// at the default thresholds; the Ge'ez and Latin forms of the second
// entity both hit; the PEP is only found in the "default" dataset.
package simulated

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/borderless/backend/services/compliance/internal/screening"
)

// Entity is one fictional listed person.
type Entity struct {
	ID        string
	Names     []string
	BirthDate string
	Topics    []string
	Datasets  []string // the source datasets, as OpenSanctions would name them
	// Collections are the yente-style collections the entity is in.
	Collections []string
}

// Entities is the built-in list.
var Entities = []Entity{
	{
		ID: "sim-ivan-sanctionov", Names: []string{"Ivan Testovich Sanctionov"}, BirthDate: "1970-01-01",
		Topics: []string{"sanction"}, Datasets: []string{"sim_eu_fsf"}, Collections: []string{"sanctions", "default"},
	},
	{
		ID: "sim-bulabula-teseti", Names: []string{"ቡላቡላ ጎሎሞ ተሴቲ", "Bulabula Golomo Teseti"},
		Topics: []string{"sanction"}, Datasets: []string{"sim_un_sc"}, Collections: []string{"sanctions", "default"},
	},
	{
		ID: "sim-pepita-politika", Names: []string{"Pepita Examplova Politika"},
		Topics: []string{"role.pep"}, Datasets: []string{"sim_peps"}, Collections: []string{"default"},
	},
}

// birthDateMismatch scales the score when both sides have a birth date
// and they differ.
const birthDateMismatch = 0.8

// minScore drops matches too weak to report, as a real engine's cutoff does.
const minScore = 0.5

// Screener implements screening.Screener over Entities.
type Screener struct {
	// Now dates the list version; time.Now if nil.
	Now func() time.Time
}

var _ screening.Screener = Screener{}

// Provider implements screening.Screener.
func (Screener) Provider() string { return "simulated" }

// ListVersion implements screening.Screener: the list is "published"
// at midnight UTC every day, so it is always fresh.
func (s Screener) ListVersion(_ context.Context, dataset string) (screening.ListVersion, error) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	t := now().UTC()
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return screening.ListVersion{
		Dataset: dataset, Version: "simulated-" + day.Format("20060102"), UpdatedAt: day, Provider: s.Provider(),
	}, nil
}

// Screen implements screening.Screener.
func (s Screener) Screen(ctx context.Context, dataset string, queries []screening.Query) ([]screening.Result, error) {
	list, err := s.ListVersion(ctx, dataset)
	if err != nil {
		return nil, err
	}
	out := make([]screening.Result, len(queries))
	for i, q := range queries {
		out[i].List = list
		for _, e := range Entities {
			if !contains(e.Collections, dataset) {
				continue
			}
			score := Score(q, e)
			if score < minScore {
				continue
			}
			out[i].Matches = append(out[i].Matches, screening.Match{
				EntityID: e.ID, Caption: e.Names[len(e.Names)-1], Score: score, Datasets: e.Datasets, Topics: e.Topics,
			})
		}
		sort.SliceStable(out[i].Matches, func(a, b int) bool { return out[i].Matches[a].Score > out[i].Matches[b].Score })
	}
	return out, nil
}

// Score is the best name similarity between the query and the entity
// (every name form against every alias), lowered on a birth-date
// mismatch.
func Score(q screening.Query, e Entity) float64 {
	var best float64
	for _, qn := range q.Names {
		for _, en := range e.Names {
			if s := NameSimilarity(qn, en); s > best {
				best = s
			}
		}
	}
	if q.BirthDate != "" && e.BirthDate != "" && q.BirthDate != e.BirthDate {
		best *= birthDateMismatch
	}
	return round3(best)
}

// NameSimilarity compares two names token by token: each token of the
// shorter name is paired with its most similar unused token of the
// longer (Jaro-Winkler), and the sum is divided by the longer name's
// token count, so a missing middle name costs a third, not everything.
func NameSimilarity(a, b string) float64 {
	ta, tb := tokens(a), tokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	if len(ta) > len(tb) {
		ta, tb = tb, ta
	}
	used := make([]bool, len(tb))
	var sum float64
	for _, x := range ta {
		bi, bs := -1, 0.0
		for j, y := range tb {
			if used[j] {
				continue
			}
			if s := jaroWinkler(x, y); s > bs {
				bi, bs = j, s
			}
		}
		if bi >= 0 {
			used[bi] = true
			sum += bs
		}
	}
	return sum / float64(len(tb))
}

func tokens(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// jaroWinkler is the standard Jaro-Winkler similarity (prefix scale 0.1,
// up to 4 characters).
func jaroWinkler(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	if string(ra) == string(rb) {
		return 1
	}
	la, lb := len(ra), len(rb)
	if la == 0 || lb == 0 {
		return 0
	}
	window := max(la, lb)/2 - 1
	if window < 0 {
		window = 0
	}
	ma, mb := make([]bool, la), make([]bool, lb)
	matches := 0
	for i := range ra {
		lo, hi := max(0, i-window), min(lb, i+window+1)
		for j := lo; j < hi; j++ {
			if mb[j] || ra[i] != rb[j] {
				continue
			}
			ma[i], mb[j] = true, true
			matches++
			break
		}
	}
	if matches == 0 {
		return 0
	}
	transpositions, k := 0, 0
	for i := range ra {
		if !ma[i] {
			continue
		}
		for !mb[k] {
			k++
		}
		if ra[i] != rb[k] {
			transpositions++
		}
		k++
	}
	m := float64(matches)
	jaro := (m/float64(la) + m/float64(lb) + (m-float64(transpositions)/2)/m) / 3
	prefix := 0
	for i := 0; i < min(4, la, lb) && ra[i] == rb[i]; i++ {
		prefix++
	}
	return jaro + float64(prefix)*0.1*(1-jaro)
}

func round3(f float64) float64 { return float64(int(f*1000+0.5)) / 1000 }

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
