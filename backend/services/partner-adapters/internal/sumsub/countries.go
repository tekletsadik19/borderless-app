package sumsub

import "strings"

// alpha3 maps ISO 3166-1 alpha-2 codes to the alpha-3 codes Sumsub
// expects, for the countries Borderless senders live in (the EU/EEA, the
// UK and Switzerland) and the corridor's neighbours. A country outside the
// list is refused rather than guessed.
var alpha3 = map[string]string{
	"AT": "AUT", "BE": "BEL", "BG": "BGR", "HR": "HRV", "CY": "CYP", "CZ": "CZE", "DK": "DNK",
	"EE": "EST", "FI": "FIN", "FR": "FRA", "DE": "DEU", "GR": "GRC", "HU": "HUN", "IE": "IRL",
	"IT": "ITA", "LV": "LVA", "LT": "LTU", "LU": "LUX", "MT": "MLT", "NL": "NLD", "PL": "POL",
	"PT": "PRT", "RO": "ROU", "SK": "SVK", "SI": "SVN", "ES": "ESP", "SE": "SWE",
	"IS": "ISL", "LI": "LIE", "NO": "NOR", "CH": "CHE", "GB": "GBR",
	"ET": "ETH", "ER": "ERI", "KE": "KEN", "DJ": "DJI", "SO": "SOM", "SD": "SDN",
	"US": "USA", "CA": "CAN",
}

// Alpha3 returns the ISO 3166-1 alpha-3 code for an alpha-2 code.
func Alpha3(alpha2 string) (string, bool) {
	v, ok := alpha3[strings.ToUpper(strings.TrimSpace(alpha2))]
	return v, ok
}
