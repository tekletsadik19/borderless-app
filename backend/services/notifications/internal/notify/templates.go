// Package notify turns an event into a push notification: it chooses the
// copy in the person's language, applies their preferences and quiet hours,
// and sends once per event.
package notify

import (
	"sort"
	"strings"
)

// Locale is a language the apps support.
type Locale string

// Locales.
const (
	English  Locale = "en"
	Amharic  Locale = "am"
	Oromo    Locale = "om"
	Tigrinya Locale = "ti"
)

// Locales lists every supported language.
var Locales = []Locale{English, Amharic, Oromo, Tigrinya}

// Valid says whether l is supported.
func (l Locale) Valid() bool {
	for _, k := range Locales {
		if l == k {
			return true
		}
	}
	return false
}

// Kind is a kind of notification.
type Kind string

// Kinds.
const (
	TransferCompleted Kind = "TRANSFER_COMPLETED"
	TransferFailed    Kind = "TRANSFER_FAILED"
	TransferHeld      Kind = "TRANSFER_HELD"
	SecurityNewDevice Kind = "SECURITY_NEW_DEVICE"
	RateAlert         Kind = "RATE_ALERT"
	RecurringSkipped  Kind = "RECURRING_SKIPPED"
)

// Security says whether a kind is a security alert: it is sent during quiet
// hours and when push is turned off.
func (k Kind) Security() bool { return k == SecurityNewDevice }

// Copy is a title and a body. {name} marks a parameter.
type Copy struct{ Title, Body string }

// templates are written for each language by hand, not machine-translated per
// call. Amharic, Afaan Oromo and Tigrinya copy should be reviewed by a native
// speaker before launch (README).
var templates = map[Kind]map[Locale]Copy{
	TransferCompleted: {
		English:  {"Money delivered", "Your transfer to {recipient} arrived."},
		Amharic:  {"ገንዘቡ ደርሷል", "ወደ {recipient} የላኩት ገንዘብ ደርሷል።"},
		Oromo:    {"Maallaqni geessiseera", "Maallaqni ergitan {recipient} bira ga'eera."},
		Tigrinya: {"ገንዘብ በጺሑ", "ናብ {recipient} ዘለኻዮ ገንዘብ በጺሑ።"},
	},
	TransferFailed: {
		English:  {"Transfer didn't go through", "Your transfer to {recipient} could not be completed. Your money is back in your wallet."},
		Amharic:  {"ዝውውሩ አልተሳካም", "ወደ {recipient} የላኩት ገንዘብ አልደረሰም። ገንዘብዎ ወደ ቦርሳዎ ተመልሷል።"},
		Oromo:    {"Ergaan hin milkoofne", "Ergaan gara {recipient} hin xumuramne. Maallaqni kee gara wallet keetii deebi'eera."},
		Tigrinya: {"ምልኣኽ ኣይተዓወተን", "ናብ {recipient} ዝለኣኽካዮ ምልኣኽ ኣይተፈጸመን። ገንዘብካ ናብ ቦርሳኻ ተመሊሱ።"},
	},
	TransferHeld: {
		English:  {"Quick review", "We're reviewing your transfer to {recipient}. It usually takes about two hours."},
		Amharic:  {"ፈጣን ግምገማ", "ወደ {recipient} የላኩትን ዝውውር እየገመገምን ነው። ብዙውን ጊዜ ሁለት ሰዓት ያህል ይወስዳል።"},
		Oromo:    {"Sakatta'iinsa gabaabaa", "Ergaa gara {recipient} deemu ilaalaa jirra. Yeroo baay'ee sa'aatii lama fudhata."},
		Tigrinya: {"ቅልጡፍ ግምገማ", "ናብ {recipient} ዝለኣኽካዮ ምልኣኽ ንገምግም ኣለና። ብዙሕ ግዜ ዓቐን ክልተ ሰዓት ይወስድ።"},
	},
	SecurityNewDevice: {
		English:  {"New sign-in", "Your account was just signed in on a new device. If this wasn't you, freeze your account in the app."},
		Amharic:  {"አዲስ መግቢያ", "መለያዎ አሁን በአዲስ መሣሪያ ላይ ገብቷል። እርስዎ ካልሆኑ በመተግበሪያው ውስጥ መለያዎን ያቁሙ።"},
		Oromo:    {"Seensa haaraa", "Akkaawuntiin kee amma meeshaa haaraa irratti seenameera. Si osoo hin taane yoo ta'e, appii keessatti akkaawuntii kee dhaabi."},
		Tigrinya: {"ሓድሽ መእተዊ", "ሕሳብካ ሕጂ ኣብ ሓዲሽ መሳርሒ ኣቲዩ። ንስኻ እንተዘይኮንካ ኣብ መተግበሪ ሕሳብካ ኣቋርጽ።"},
	},
	RecurringSkipped: {
		English:  {"Recurring transfer skipped", "Your scheduled transfer to {recipient} was skipped: {reason}."},
		Amharic:  {"የታቀደው ዝውውር ተዘሏል", "ወደ {recipient} የታቀደው ዝውውር ተዘሏል፦ {reason}።"},
		Oromo:    {"Ergaan yeroo murtaa'e darbameera", "Ergaan yeroo murtaa'e gara {recipient} darbameera: {reason}."},
		Tigrinya: {"ዝተወጠነ ምልኣኽ ተሓሊፉ", "ናብ {recipient} ዝተወጠነ ምልኣኽ ተሓሊፉ፦ {reason}።"},
	},
	RateAlert: {
		English:  {"Your rate is here", "{pair} reached {rate}."},
		Amharic:  {"የፈለጉት ተመን ደርሷል", "{pair} ወደ {rate} ደርሷል።"},
		Oromo:    {"Gatiin barbaaddan ga'eera", "{pair} gara {rate} ga'eera."},
		Tigrinya: {"ዝደለኹሞ ዋጋ በጺሑ", "{pair} ናብ {rate} በጺሑ።"},
	},
}

// Params each kind needs.
var required = map[Kind][]string{
	TransferCompleted: {"recipient"}, TransferFailed: {"recipient"}, TransferHeld: {"recipient"},
	SecurityNewDevice: nil, RateAlert: {"pair", "rate"}, RecurringSkipped: {"recipient", "reason"},
}

// Known says whether k has a template.
func Known(k Kind) bool { _, ok := templates[k]; return ok }

// Render fills the copy for kind in locale (English if the locale is
// unknown). ok is false when a parameter the copy needs is missing.
func Render(kind Kind, locale Locale, params map[string]string) (Copy, bool) {
	byLocale, known := templates[kind]
	if !known {
		return Copy{}, false
	}
	for _, p := range required[kind] {
		if strings.TrimSpace(params[p]) == "" {
			return Copy{}, false
		}
	}
	c, ok := byLocale[locale]
	if !ok {
		c = byLocale[English]
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, 2*len(keys))
	for _, k := range keys {
		pairs = append(pairs, "{"+k+"}", params[k])
	}
	r := strings.NewReplacer(pairs...)
	return Copy{Title: r.Replace(c.Title), Body: r.Replace(c.Body)}, true
}
