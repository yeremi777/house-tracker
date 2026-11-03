package tracker

import (
	"regexp"
	"strings"
)

var mapsLink = regexp.MustCompile(`https?://(?:maps\.app\.goo\.gl|goo\.gl/maps|(?:www\.)?google\.[a-z.]+/maps|maps\.google\.[a-z.]+)\S*`)

// locationsIn finds the shared pin and every Google Maps link in a message.
func locationsIn(m Message) []Location {
	var found []Location
	if m.Location != nil {
		c := *m.Location
		found = append(found, Location{Coordinates: &c})
	}
	for _, link := range mapsLink.FindAllString(m.Text, -1) {
		found = append(found, Location{MapsURL: strings.TrimRight(link, ".,;:!?)")})
	}
	return found
}
