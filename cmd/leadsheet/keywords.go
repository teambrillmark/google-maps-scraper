package main

import (
	_ "embed"
	"math/rand/v2"
	"strings"
)

//go:embed niches.txt
var nicheList string

//go:embed cities.tsv
var cityList string

const cityColumns = 4

// keyword is one Google Maps search: a business type in one US city.
type keyword struct {
	Niche   string
	Booking bool
	City    string
	State   string
	Geo     string
}

func (k *keyword) String() string {
	return k.Niche + " in " + k.City + ", " + k.State
}

func allKeywords() []keyword {
	var keywords []keyword

	for niche := range strings.Lines(nicheList) {
		niche = strings.TrimSpace(niche)
		if niche == "" || strings.HasPrefix(niche, "#") {
			continue
		}

		name, note, _ := strings.Cut(niche, "\t")

		for city := range strings.Lines(cityList) {
			fields := strings.Split(strings.TrimSpace(city), "\t")
			if len(fields) != cityColumns {
				continue
			}

			keywords = append(keywords, keyword{
				Niche: name, Booking: note == "booking", City: fields[0], State: fields[1], Geo: fields[2] + "," + fields[3],
			})
		}
	}

	return keywords
}

// pickKeywords returns up to count random unused searches. Business types and
// cities are not repeated until every other one has had a turn.
func pickKeywords(used []string, count int) []keyword {
	niches, cities := map[string]int{}, map[string]int{}
	done := make(map[string]bool, len(used))

	for _, name := range used {
		done[name] = true
	}

	var free []keyword

	all := allKeywords()
	for i := range all {
		if done[all[i].String()] {
			niches[all[i].Niche]++
			cities[all[i].City+all[i].State]++
		} else {
			free = append(free, all[i])
		}
	}

	rand.Shuffle(len(free), func(i, j int) { free[i], free[j] = free[j], free[i] })

	var picked []keyword

	for len(picked) < count && len(free) > 0 {
		best, bestUses := 0, -1

		for i := range free {
			uses := niches[free[i].Niche] + cities[free[i].City+free[i].State]
			if bestUses < 0 || uses < bestUses {
				best, bestUses = i, uses
			}
		}

		next := free[best]
		niches[next.Niche]++
		cities[next.City+next.State]++

		picked = append(picked, next)
		free = append(free[:best], free[best+1:]...)
	}

	return picked
}
