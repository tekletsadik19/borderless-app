package screening

import (
	"reflect"
	"testing"
)

func TestTransliterate(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
	}{
		// Open syllables only: one spelling.
		{"አበበ", []string{"Abebe"}},
		{"ቡላቡላ ጎሎሞ ተሴቲ", []string{"Bulabula Golomo Teseti"}},
		{"ሐጎስ", []string{"Hagos"}},
		{"እሸቱ", []string{"Eshetu"}},
		{"ተክለ", []string{"Tekle"}},
		{"ክርስቶስ", []string{"Kirstos", "Kirsitos"}},
		// Sixth order voiced at the start of a word, silent at the end.
		{"ግርማ", []string{"Girma"}},
		{"ብርሃኑ", []string{"Birhanu"}},
		// Sixth order in the middle: sparse and full spellings.
		{"መንግስቱ", []string{"Mengstu", "Mengistu"}},
		{"መቅደስ", []string{"Mekdes"}},
		{"ጸጋዬ", []string{"Tsegaye"}},
		{"ቀለመወርቅ", []string{"Kelemewerk"}},
		// Labialized forms and the eighth (wa) order.
		{"ጓደኛ", []string{"Gwadenya"}},
		{"ሏ", []string{"Lwa"}},
		// Ethiopic word separator and full stop.
		{"ኃይሌ፡ገብረሥላሴ።", []string{"Hayle Gebreslase"}},
		// Latin passes through; mixed names keep their Latin part.
		{"ዮሐንስ Smith", []string{"Yohans Smith"}},
		// Not Ethiopic at all.
		{"Abebe Bikila", nil},
		{"", nil},
	} {
		if got := Transliterate(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Transliterate(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestTransliterate_IsDeterministic(t *testing.T) {
	for range 3 {
		if got := Transliterate("ተክለ ሃይማኖት"); !reflect.DeepEqual(got, Transliterate("ተክለ ሃይማኖት")) {
			t.Fatalf("Transliterate is not deterministic: %q", got)
		}
	}
}

// Every assigned letter of the main Ethiopic syllabary transliterates to
// non-empty Latin: no letter is silently dropped from a name.
func TestTransliterate_CoversTheSyllabary(t *testing.T) {
	for r := rune(0x1200); r <= 0x1357; r++ {
		row, ok := ethiopicRows[r&^7]
		if !ok {
			continue
		}
		order := int(r - r&^7)
		if row.labial && order != 5 && labialVowels[order] == "" {
			continue // unassigned code points in labialized rows
		}
		got := Transliterate(string(r) + "ለ")
		if len(got) == 0 || got[0] == "" || got[0] == "Le" {
			t.Errorf("U+%04X transliterates to %q", r, got)
		}
	}
}

func TestNames_ScreensBothScripts(t *testing.T) {
	got := Names("  ግርማ   ወልደ ")
	want := []string{"ግርማ ወልደ", "Girma Welde"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Names = %q, want %q", got, want)
	}
	if got := Names("Girma Wolde"); !reflect.DeepEqual(got, []string{"Girma Wolde"}) {
		t.Fatalf("Names(latin) = %q", got)
	}
	if Names("   ") != nil {
		t.Fatal("Names(blank) should be nil")
	}
}
