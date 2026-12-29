package stdjson

import (
	"regexp"
	"unicode"

	"github.com/Rican7/conjson/transform"
)

// keyPattern matches a JSON object key and the colon that follows it.
var keyPattern = regexp.MustCompile(`"[^"]*?"\s*?:`)

// CamelCaseName converts a Go name to its camelCase JSON form, treating an
// abbreviation as a word, so TeamID becomes teamId and URI becomes uri.
func CamelCaseName(name string) string {
	runes := []rune(foldAbbreviations(name))
	if len(runes) > 0 {
		runes[0] = unicode.ToLower(runes[0])
	}
	return string(runes)
}

// camelCaseKeys is transform.CamelCaseKeys with abbreviations treated as words.
func camelCaseKeys() transform.Transformer {
	camel := transform.CamelCaseKeys(false)
	return func(data []byte, direction transform.Direction) []byte {
		data = keyPattern.ReplaceAllFunc(data, func(key []byte) []byte {
			return []byte(foldAbbreviations(string(key)))
		})
		return camel(data, direction)
	}
}

// foldAbbreviations lower-cases the upper-case letters that continue a word:
// every one that follows another, except the one starting the next word.
func foldAbbreviations(text string) string {
	runes := []rune(text)
	folded := []rune(text)
	for i := 1; i < len(runes); i++ {
		if unicode.IsUpper(runes[i]) && unicode.IsUpper(runes[i-1]) && !startsWord(runes[i+1:]) {
			folded[i] = unicode.ToLower(runes[i])
		}
	}
	return string(folded)
}

// startsWord reports whether the letters after a capital make it the start of
// a new word.  A lone trailing s is a plural, as in IDs.
func startsWord(rest []rune) bool {
	if len(rest) == 0 || !unicode.IsLower(rest[0]) {
		return false
	}
	return rest[0] != 's' || (len(rest) > 1 && unicode.IsLower(rest[1]))
}
