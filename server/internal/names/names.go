// Package names holds the rules for entity names and descriptions (SPEC §5.1, §14.3): how they are
// cleaned before saving, what they may hold, and the key names are compared by, for uniqueness and
// for name search.
//
// Lengths count Unicode code points after NFC normalization; the GUI counts the same way.
package names

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// The most characters a name and a description may have (SPEC §5.1).
const (
	MaxName        = 100
	MaxDescription = 2000
)

// Code says what is wrong with a field. The values are the API's FieldErrorCode.
type Code string

const (
	Required         Code = "required"         // missing, or empty after trimming
	TooLong          Code = "tooLong"          // over Max characters
	InvalidCharacter Code = "invalidCharacter" // holds Char, which isn't allowed there
)

// Problem is one thing wrong with a field, with what the API's params need.
type Problem struct {
	Code Code
	Max  int  // TooLong: the most characters allowed
	Char rune // InvalidCharacter: the first one found
}

// CharParam is Char as the API sends it: U+200B.
func (p Problem) CharParam() string { return fmt.Sprintf("U+%04X", p.Char) }

// zeroWidthJoiner joins emoji and some scripts' letters: the one invisible format character a name
// may hold.
const zeroWidthJoiner = '\u200d'

// Name cleans a name and checks it: NFC, whitespace trimmed at both ends and every run of spaces
// inside made one space. It answers the cleaned name, or every problem with it: Required alone, or
// InvalidCharacter and TooLong, in that order, as they apply.
func Name(s string) (string, []Problem) {
	s = collapseSpaces(trim(norm.NFC.String(valid(s))))
	if s == "" {
		return "", []Problem{{Code: Required}}
	}
	var problems []Problem
	if c, ok := firstRefused(s, refusedInName); ok {
		problems = append(problems, Problem{Code: InvalidCharacter, Char: c})
	}
	if utf8.RuneCountInString(s) > MaxName {
		problems = append(problems, Problem{Code: TooLong, Max: MaxName})
	}
	if problems != nil {
		return "", problems
	}
	return s, nil
}

// Description cleans a description and checks it: NFC and whitespace trimmed at both ends; inside it
// is kept as typed. An empty one is no description: "" without problems.
func Description(s string) (string, []Problem) {
	s = trim(norm.NFC.String(valid(s)))
	var problems []Problem
	if c, ok := firstRefused(s, refusedInDescription); ok {
		problems = append(problems, Problem{Code: InvalidCharacter, Char: c})
	}
	if utf8.RuneCountInString(s) > MaxDescription {
		problems = append(problems, Problem{Code: TooLong, Max: MaxDescription})
	}
	if problems != nil {
		return "", problems
	}
	return s, nil
}

// Key is what names are compared by, for uniqueness and name search: the full Unicode case folding,
// as the standard's canonical caseless match does it (NFD, fold, then NFC to store it compactly).
// ß, ẞ and SS all give ss; there is no Turkic dotted-I rule, which would be wrong for Kyrgyz.
func Key(s string) string {
	return norm.NFC.String(cases.Fold().String(norm.NFD.String(s)))
}

// SearchKey is the key a name search looks for in names' keys: the text cleaned as a name is, without
// a name's checks; "" searches for nothing in particular.
func SearchKey(s string) string { return Key(collapseSpaces(trim(norm.NFC.String(valid(s))))) }

// valid replaces bytes that aren't UTF-8 with U+FFFD, as the JSON decoder does, so nothing else has
// to care.
func valid(s string) string { return strings.ToValidUTF8(s, "�") }

// trim removes Unicode whitespace at both ends, the no-break space included.
func trim(s string) string { return strings.TrimFunc(s, unicode.IsSpace) }

// collapseSpaces makes every run of space separators (the no-break space included) one plain space.
// Other whitespace, a tab or a line break, isn't a space: it stays, for the character check.
func collapseSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		if unicode.Is(unicode.Zs, r) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String() // a trimmed s doesn't end in a space
}

// refusedInName: control characters (tabs and line breaks too), line and paragraph separators, and
// invisible format characters (zero-width space, bidirectional marks, soft hyphen and the like),
// which would let two names look the same; the zero-width joiner is allowed.
func refusedInName(r rune) bool {
	return unicode.In(r, unicode.Cc, unicode.Zl, unicode.Zp) || unicode.Is(unicode.Cf, r) && r != zeroWidthJoiner
}

// refusedInDescription: control characters other than line breaks and tabs.
func refusedInDescription(r rune) bool {
	return unicode.Is(unicode.Cc, r) && r != '\n' && r != '\r' && r != '\t'
}

func firstRefused(s string, refused func(rune) bool) (rune, bool) {
	for _, r := range s {
		if refused(r) {
			return r, true
		}
	}
	return 0, false
}
