package leads

import (
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
)

// usStates maps postal codes, as used in listing addresses, to state names.
var usStates = map[string]string{
	"AL": "Alabama", "AK": "Alaska", "AZ": "Arizona", "AR": "Arkansas", "CA": "California", "CO": "Colorado",
	"CT": "Connecticut", "DE": "Delaware", "FL": "Florida", "GA": "Georgia", "HI": "Hawaii", "ID": "Idaho",
	"IL": "Illinois", "IN": "Indiana", "IA": "Iowa", "KS": "Kansas", "KY": "Kentucky", "LA": "Louisiana",
	"ME": "Maine", "MD": "Maryland", "MA": "Massachusetts", "MI": "Michigan", "MN": "Minnesota",
	"MS": "Mississippi", "MO": "Missouri", "MT": "Montana", "NE": "Nebraska", "NV": "Nevada",
	"NH": "New Hampshire", "NJ": "New Jersey", "NM": "New Mexico", "NY": "New York", "NC": "North Carolina",
	"ND": "North Dakota", "OH": "Ohio", "OK": "Oklahoma", "OR": "Oregon", "PA": "Pennsylvania",
	"RI": "Rhode Island", "SC": "South Carolina", "SD": "South Dakota", "TN": "Tennessee", "TX": "Texas",
	"UT": "Utah", "VT": "Vermont", "VA": "Virginia", "WA": "Washington", "WV": "West Virginia",
	"WI": "Wisconsin", "WY": "Wyoming",
}

var addressState = regexp.MustCompile(`, ([A-Z]{2}) \d{5}`)

// pickStates returns random states, those with the fewest saved leads first, so
// repeated runs spread over the whole country.
func pickStates(count int, saved []Lead) []string {
	leads := map[string]int{}

	for i := range saved {
		if match := addressState.FindStringSubmatch(saved[i].Address); match != nil {
			leads[match[1]]++
		}
	}

	codes := make([]string, 0, len(usStates))
	for code := range usStates {
		codes = append(codes, code)
	}

	rand.Shuffle(len(codes), func(i, j int) { codes[i], codes[j] = codes[j], codes[i] })
	slices.SortStableFunc(codes, func(a, b string) int { return leads[a] - leads[b] })

	picked := make([]string, 0, count)
	for _, code := range codes[:count] {
		picked = append(picked, usStates[code])
	}

	return picked
}

func inUSA(country, address string) bool {
	if country != "" {
		return country == "US"
	}

	return strings.HasSuffix(address, "United States") || strings.HasSuffix(address, "USA")
}
