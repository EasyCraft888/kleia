package qdrant

import (
	"hash/fnv"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// sparseVector is a sparse vector of the Qdrant API: its indices, unique
// and ascending, and their values.
type sparseVector struct {
	Indices []uint32  `json:"indices"`
	Values  []float32 `json:"values"`
}

// bm25Vector turns a text into the sparse vector of its words, for the
// keyword half of the search (ADR 0058). The words are the runs of letters
// and numbers, lower-cased with their diacritics removed: unicode61-like,
// close to the SQLite index's tokenizer (unicode61 remove_diacritics 2) but
// stripping every nonspacing mark, in every script. "COMITE" matches
// "Comité". Each word is an index, its FNV-1a 32-bit hash, whose value is
// the word's count in the text; Qdrant weighs it by its IDF (the
// collection's idf modifier): an IDF-weighted term frequency, with no
// saturation or length normalisation.
//
// The text only ever becomes numbers: no word reaches the server, as a
// filter, a query syntax or otherwise.
func bm25Vector(text string) sparseVector {
	counts := map[uint32]float32{}
	for _, word := range strings.FieldsFunc(fold(text), func(character rune) bool { return !unicode.IsLetter(character) && !unicode.IsNumber(character) }) {
		counts[termIndex(word)]++
	}
	vector := sparseVector{Indices: make([]uint32, 0, len(counts)), Values: make([]float32, 0, len(counts))}
	for i := range counts {
		vector.Indices = append(vector.Indices, i)
	}
	sort.Slice(vector.Indices, func(left, right int) bool { return vector.Indices[left] < vector.Indices[right] })
	for _, i := range vector.Indices {
		vector.Values = append(vector.Values, counts[i])
	}
	return vector
}

// fold lower-cases a text and removes its diacritics (every Mn mark after
// NFD): é → e, Ç → c.
func fold(text string) string {
	transformer := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(transformer, text)
	if err != nil {
		out = text // the chain never fails on a string; keep the text if it did
	}
	return strings.ToLower(out)
}

// termIndex is the index of a folded word: its FNV-1a 32-bit hash. Two
// words sharing a hash share an index, a collision BM25 tolerates.
func termIndex(word string) uint32 {
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(word))
	return hasher.Sum32()
}
