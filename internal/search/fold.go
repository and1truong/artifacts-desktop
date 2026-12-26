// Package search finds artifacts by their title, description, tags and the text
// of their current version (docs/artifacts/00-overview.md §7).
package search

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// clean makes text fit to be indexed: valid UTF-8, NFC, and a space for every
// control character. It is what Fold and the snippets work on.
func clean(s string) string {
	s = norm.NFC.String(strings.ToValidUTF8(s, " "))
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// Fold is how text is compared: NFC, then each rune without its diacritics, đ
// as d, in lower case. One rune of the NFC text gives one rune, so a position
// in the folded text is the same position in the original.
func Fold(s string) string {
	return strings.Map(foldRune, norm.NFC.String(s))
}

func foldRune(r rune) rune {
	if r < utf8.RuneSelf {
		return unicode.ToLower(r)
	}
	switch r {
	case 'đ', 'Đ':
		return 'd'
	}
	// A letter with its marks falls apart into the letter and the marks. What
	// falls apart otherwise, as Hangul does, and a mark on its own are kept.
	var buf [utf8.UTFMax]byte
	n := utf8.EncodeRune(buf[:], r)
	if d := norm.NFD.Properties(buf[:n]).Decomposition(); d != nil {
		base, size := utf8.DecodeRune(d)
		if onlyMarks(d[size:]) {
			r = base
		}
	}
	return unicode.ToLower(r)
}

func onlyMarks(b []byte) bool {
	for _, r := range string(b) {
		if !unicode.Is(unicode.Mn, r) {
			return false
		}
	}
	return true
}

// tokenRune reports what the unicode61 tokenizer keeps in a token.
func tokenRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Co, r)
}
