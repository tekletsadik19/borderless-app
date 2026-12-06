package screening

import (
	"strings"
	"unicode"
)

// Ethiopic (Ge'ez script) to Latin transliteration, for screening names
// written in Amharic, Tigrinya or Afaan Oromo script against lists that
// are overwhelmingly Latin. Cross-script fuzzy matching is unreliable
// (OpenSanctions says so itself), so a name in Ethiopic script is
// screened in its original form and in the Latin forms below.
//
// The table follows the way Ethiopians commonly spell their names in
// Latin (passports, diaspora usage), not a scholarly scheme: ቀ is "k"
// (Mekdes, Kidus), ጸ/ፀ "ts" (Tsegaye), the glottal and h rows take "a"
// in the first order (Abebe, Hagos), and ejectives lose their mark (ጠ
// is "t"). Homophone letters (ሰ/ሠ, ሀ/ሐ/ኀ, አ/ዐ, ጸ/ፀ) collapse, which is
// what the Latin spelling of a name does too.
//
// The sixth order (ə) is the hard part: it is silent at the end of a
// word and often within it (ተክለ "Tekle"), but voiced as "i" at the
// start (ግርማ "Girma") and where it breaks up three consonants in a
// row (መንግስቱ "Mengistu"). Transliterate therefore returns up to two
// spellings: the sparse one (sixth order voiced only word-initially)
// and, when it differs, the full one (also voiced after a bare
// consonant, never word-finally). Both are screened.

// ethiopicRow describes one consonant row of the Ethiopic block: its
// Latin consonant, and the vowels of its seven orders plus the eighth
// (labialized "wa") form. An empty vowel string for the sixth order is
// filled in by the sixth-order rule.
type ethiopicRow struct {
	consonant string
	// labial rows (ቈ, ኈ, ኰ, ዀ, ጐ, ቘ) have the five labialized vowels in
	// orders 0, 2, 3, 4, 5 and nothing in 1, 6, 7.
	labial bool
	// first overrides the first-order vowel ("e" otherwise).
	first string
}

// Standard vowels of the seven orders and the eighth (wa) form. The
// sixth order is handled separately.
var orderVowels = [8]string{"e", "u", "i", "a", "e", "", "o", "wa"}

// Labialized rows: order 0 is "we", 2 "wi", 3 "wa", 4 "we", 5 "w".
var labialVowels = [8]string{"we", "", "wi", "wa", "we", "", "", ""}

// ethiopicRows is keyed by the row's first code point (a multiple of 8
// from U+1200).
var ethiopicRows = map[rune]ethiopicRow{
	0x1200: {consonant: "h", first: "a"},   // ሀ
	0x1208: {consonant: "l"},               // ለ
	0x1210: {consonant: "h", first: "a"},   // ሐ
	0x1218: {consonant: "m"},               // መ
	0x1220: {consonant: "s"},               // ሠ
	0x1228: {consonant: "r"},               // ረ
	0x1230: {consonant: "s"},               // ሰ
	0x1238: {consonant: "sh"},              // ሸ
	0x1240: {consonant: "k"},               // ቀ
	0x1248: {consonant: "k", labial: true}, // ቈ
	0x1250: {consonant: "k"},               // ቐ (Tigrinya)
	0x1258: {consonant: "k", labial: true}, // ቘ
	0x1260: {consonant: "b"},               // በ
	0x1268: {consonant: "v"},               // ቨ
	0x1270: {consonant: "t"},               // ተ
	0x1278: {consonant: "ch"},              // ቸ
	0x1280: {consonant: "h", first: "a"},   // ኀ
	0x1288: {consonant: "h", labial: true}, // ኈ
	0x1290: {consonant: "n"},               // ነ
	0x1298: {consonant: "ny"},              // ኘ
	0x12A0: {consonant: "", first: "a"},    // አ (glottal: the vowel alone)
	0x12A8: {consonant: "k"},               // ከ
	0x12B0: {consonant: "k", labial: true}, // ኰ
	0x12B8: {consonant: "h"},               // ኸ (Tigrinya kh)
	0x12C0: {consonant: "h", labial: true}, // ዀ
	0x12C8: {consonant: "w"},               // ወ
	0x12D0: {consonant: "", first: "a"},    // ዐ
	0x12D8: {consonant: "z"},               // ዘ
	0x12E0: {consonant: "zh"},              // ዠ
	0x12E8: {consonant: "y"},               // የ
	0x12F0: {consonant: "d"},               // ደ
	0x12F8: {consonant: "d"},               // ዸ
	0x1300: {consonant: "j"},               // ጀ
	0x1308: {consonant: "g"},               // ገ
	0x1310: {consonant: "g", labial: true}, // ጐ
	0x1318: {consonant: "g"},               // ጘ
	0x1320: {consonant: "t"},               // ጠ
	0x1328: {consonant: "ch"},              // ጨ
	0x1330: {consonant: "p"},               // ጰ
	0x1338: {consonant: "ts"},              // ጸ
	0x1340: {consonant: "ts"},              // ፀ
	0x1348: {consonant: "f"},               // ፈ
	0x1350: {consonant: "p"},               // ፐ
}

// glottalSixth is how a sixth-order glottal letter (እ, ዕ) is spelled:
// there is no consonant to leave bare, so it is always voiced.
const glottalSixth = "e"

// syllable is one transliterated Ethiopic letter.
type syllable struct {
	consonant string
	vowel     string
	sixth     bool // sixth order: the vowel depends on position
}

// IsEthiopic reports whether s contains any Ethiopic letter.
func IsEthiopic(s string) bool {
	for _, r := range s {
		if isEthiopicLetter(r) {
			return true
		}
	}
	return false
}

func isEthiopicLetter(r rune) bool {
	return (r >= 0x1200 && r <= 0x135A) || (r >= 0x1380 && r <= 0x1399) || (r >= 0x2D80 && r <= 0x2DDE) || (r >= 0xAB01 && r <= 0xAB2E)
}

// Transliterate returns the Latin spellings of an Ethiopic-script name
// (see the package comment above): the sparse spelling first, then the
// full one if it differs. Non-Ethiopic letters pass through unchanged,
// Ethiopic punctuation separates words, and each word is capitalized. It
// returns nil for a name with no Ethiopic letters.
func Transliterate(name string) []string {
	if !IsEthiopic(name) {
		return nil
	}
	words := splitWords(name)
	sparse := make([]string, 0, len(words))
	full := make([]string, 0, len(words))
	for _, w := range words {
		s, f := transliterateWord(w)
		if s != "" {
			sparse = append(sparse, capitalize(s))
			full = append(full, capitalize(f))
		}
	}
	out := []string{strings.Join(sparse, " ")}
	if f := strings.Join(full, " "); f != out[0] {
		out = append(out, f)
	}
	if out[0] == "" {
		return nil
	}
	return out
}

// splitWords splits on whitespace and Ethiopic punctuation (፡ word
// space, ። full stop, ፣ comma, ፤ ፥ ፦ ፧ ፨).
func splitWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || (r >= 0x1360 && r <= 0x1368) || r == ',' || r == '.'
	})
}

func transliterateWord(w string) (sparse, full string) {
	var syl []syllable
	var passthrough strings.Builder
	flush := func() {
		if passthrough.Len() > 0 {
			syl = append(syl, syllable{consonant: passthrough.String()})
			passthrough.Reset()
		}
	}
	for _, r := range w {
		s, ok := letter(r)
		if !ok {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '\'' {
				passthrough.WriteRune(r)
			}
			continue
		}
		flush()
		syl = append(syl, s)
	}
	flush()

	var sb, fb strings.Builder
	prevBare := false // the full spelling's previous letter was a bare consonant
	for i, s := range syl {
		sb.WriteString(s.consonant)
		fb.WriteString(s.consonant)
		if !s.sixth {
			sb.WriteString(s.vowel)
			fb.WriteString(s.vowel)
			prevBare = false
			continue
		}
		switch {
		case s.consonant == "":
			// Glottal sixth order (እ): always voiced.
			sb.WriteString(glottalSixth)
			fb.WriteString(glottalSixth)
			prevBare = false
		case i == len(syl)-1:
			// Silent at the end of a word (ተክለ... ክ is not last, but
			// መቅደስ's ስ is).
			prevBare = true
		case i == 0:
			// Voiced at the start: ግርማ "Girma".
			sb.WriteString("i")
			fb.WriteString("i")
			prevBare = false
		case prevBare:
			// Full spelling only: break a three-consonant cluster, as
			// speech does (መንግስቱ "Mengistu", not "Mengstu").
			fb.WriteString("i")
			prevBare = false
		default:
			prevBare = true
		}
	}
	return sb.String(), fb.String()
}

// letter transliterates one Ethiopic letter.
func letter(r rune) (syllable, bool) {
	if r < 0x1200 || r > 0x1357 {
		return syllable{}, false
	}
	base := r &^ 7
	order := int(r - base)
	row, ok := ethiopicRows[base]
	if !ok {
		return syllable{}, false
	}
	if row.labial {
		v := labialVowels[order]
		if order == 5 {
			return syllable{consonant: row.consonant + "w", sixth: true}, true
		}
		if v == "" {
			return syllable{}, false // unassigned code point
		}
		return syllable{consonant: row.consonant, vowel: v}, true
	}
	if order == 5 {
		return syllable{consonant: row.consonant, sixth: true}, true
	}
	v := orderVowels[order]
	if order == 0 && row.first != "" {
		v = row.first
	}
	if row.consonant == "" && order == 7 {
		v = "e" // ኧ (ä), not a labialized form
	}
	return syllable{consonant: row.consonant, vowel: v}, true
}

func capitalize(s string) string {
	for i, r := range s {
		return string(unicode.ToUpper(r)) + s[i+len(string(r)):]
	}
	return s
}
