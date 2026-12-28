package search

import (
	"github.com/adegoodyer/binnacle/internal/beacons"
	"github.com/adegoodyer/binnacle/internal/icons"
)

// Beacons is the saved addresses as things to search, in the order given.
func Beacons(list []beacons.Beacon) []Doc {
	docs := make([]Doc, 0, len(list))
	for i, b := range list {
		d := Doc{RID: "beacon|" + b.ID, Kind: "beacon", Label: []string{b.Name()}, URL: b.URL, Where: where(b.URL), Icon: icons.Icon{Glyph: "link"}, order: i}
		d.fields = []field{{lower(b.Title), strong}, {lower(d.Where), weak}, {lower(b.Description), weak}, {lower(b.Note), label}}
		for _, t := range b.Tags() {
			d.fields = append(d.fields, field{t, label}) // without its #, so that a whole tag counts for more
		}
		docs = append(docs, d)
	}
	return docs
}
