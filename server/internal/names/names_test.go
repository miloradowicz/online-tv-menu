package names

import (
	"slices"
	"strings"
	"testing"
)

func TestName(t *testing.T) {
	const decomposedE = "e\u0301"        // e + combining acute
	long := strings.Repeat("ю", MaxName) // 2 bytes each: lengths count characters, not bytes
	for _, tt := range []struct {
		name, in, want string
		problems       []Problem
	}{
		{"kept", "Burgers board", "Burgers board", nil},
		{"Cyrillic and Kyrgyz letters", "Бургер Ңөү", "Бургер Ңөү", nil},
		{"NFC", "Caf" + decomposedE, "Café", nil},
		{"trimmed", " \t\u00a0Burgers\u3000\n ", "Burgers", nil},
		{"spaces collapsed", "Burgers \u00a0 \u2003board", "Burgers board", nil},
		{"zero-width joiner allowed", "Chef 👩\u200d🍳", "Chef 👩\u200d🍳", nil},
		{"combining marks kept", "Ӣ" + "\u0300x", "Ӣ\u0300x", nil},
		{"exactly the limit", long, long, nil},
		{"the limit after NFC", strings.Repeat(decomposedE, MaxName), strings.Repeat("é", MaxName), nil},

		{"empty", "", "", []Problem{{Code: Required}}},
		{"only whitespace", " \u00a0\t\n", "", []Problem{{Code: Required}}},
		{"one over", long + "ю", "", []Problem{{Code: TooLong, Max: MaxName}}},
		{"tab inside", "Burgers\tboard", "", []Problem{{Code: InvalidCharacter, Char: '\t'}}},
		{"line break inside", "Burgers\nboard", "", []Problem{{Code: InvalidCharacter, Char: '\n'}}},
		{"other control", "Burgers\x00", "", []Problem{{Code: InvalidCharacter, Char: 0}}},
		{"line separator", "a\u2028b", "", []Problem{{Code: InvalidCharacter, Char: '\u2028'}}},
		{"paragraph separator", "a\u2029b", "", []Problem{{Code: InvalidCharacter, Char: '\u2029'}}},
		{"zero-width space", "Burg\u200bers", "", []Problem{{Code: InvalidCharacter, Char: '\u200b'}}},
		{"bidirectional mark", "\u202eBurgers", "", []Problem{{Code: InvalidCharacter, Char: '\u202e'}}},
		{"soft hyphen", "Bur\u00adgers", "", []Problem{{Code: InvalidCharacter, Char: '\u00ad'}}},
		{"byte order mark", "\ufeffBurgers", "", []Problem{{Code: InvalidCharacter, Char: '\ufeff'}}},
		{"first refused one named", "a\u200bb\x01", "", []Problem{{Code: InvalidCharacter, Char: '\u200b'}}},
		{"both problems", long + "\u200b", "", []Problem{{Code: InvalidCharacter, Char: '\u200b'}, {Code: TooLong, Max: MaxName}}},
		{"not UTF-8 is replaced", "Burgers\xff", "Burgers�", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, problems := Name(tt.in)
			if got != tt.want || !slices.Equal(problems, tt.problems) {
				t.Errorf("Name(%q) = %q, %v; want %q, %v", tt.in, got, problems, tt.want, tt.problems)
			}
		})
	}
}

func TestDescription(t *testing.T) {
	long := strings.Repeat("ө", MaxDescription)
	for _, tt := range []struct {
		name, in, want string
		problems       []Problem
	}{
		{"none", "", "", nil},
		{"only whitespace is none", " \n\t\u00a0", "", nil},
		{"trimmed, inside kept", "\n  Line one\n\n\tLine  two\r\n ", "Line one\n\n\tLine  two", nil},
		{"invisible characters allowed", "a\u200bb\u2028c", "a\u200bb\u2028c", nil},
		{"NFC", "Cafe\u0301", "Café", nil},
		{"exactly the limit", long, long, nil},
		{"one over", long + "ө", "", []Problem{{Code: TooLong, Max: MaxDescription}}},
		{"other control", "a\x07b", "", []Problem{{Code: InvalidCharacter, Char: '\a'}}},
		{"DEL", "a\x7fb", "", []Problem{{Code: InvalidCharacter, Char: '\x7f'}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, problems := Description(tt.in)
			if got != tt.want || !slices.Equal(problems, tt.problems) {
				t.Errorf("Description(%q) = %q, %v; want %q, %v", tt.in, got, problems, tt.want, tt.problems)
			}
		})
	}
}

func TestKey(t *testing.T) {
	same := [][]string{
		{"Straße", "STRASSE", "strasse", "STRAẞE"},
		{"Бургер", "БУРГЕР", "бургер"},
		{"Ңөү", "ҢӨҮ", "ңөү"},
		{"Café", "CAFE\u0301", "cafe\u0301"}, // precomposed and decomposed
		{"Ǆ", "ǅ", "ǆ"},                      // a digraph letter in its three cases
		{"ΣΑΣ", "σας", "σασ"},                // final sigma
		{"I", "i"},                           // no Turkic rule: Kyrgyz text keeps the dotless I apart
	}
	for _, group := range same {
		want := Key(group[0])
		for _, s := range group[1:] {
			if got := Key(s); got != want {
				t.Errorf("Key(%q) = %q, Key(%q) = %q; want the same", s, got, group[0], want)
			}
		}
	}
	for _, pair := range [][2]string{
		{"ы", "и"},
		{"ı", "i"}, // dotless i
		{"е", "e"}, // Cyrillic and Latin look alike, but are different letters
		{"Burgers board", "Burgersboard"},
	} {
		if Key(pair[0]) == Key(pair[1]) {
			t.Errorf("Key(%q) = Key(%q) = %q; want them different", pair[0], pair[1], Key(pair[0]))
		}
	}
	if got := Key("Café"); got != "café" {
		t.Errorf("Key(Café) = %q, want café, NFC", got)
	}
}

// TestSearchKey: a search is cleaned as a name is, then keyed, and nothing in it is refused.
func TestSearchKey(t *testing.T) {
	for in, want := range map[string]string{
		"  BURGER   Кинг ":   Key("burger кинг"),
		"STRAẞE":             "strasse",
		"":                   "",
		"   ":                "",
		"a\tb":               "a\tb", // a name refuses the tab; a search for it just finds nothing
		"100%_off":           "100%_off",
		"CAFE\u0301 Central": Key("Café central"),
	} {
		if got := SearchKey(in); got != want {
			t.Errorf("SearchKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCharParam(t *testing.T) {
	for r, want := range map[rune]string{'\u200b': "U+200B", '\t': "U+0009", '\U0001F600': "U+1F600"} {
		if got := (Problem{Code: InvalidCharacter, Char: r}).CharParam(); got != want {
			t.Errorf("CharParam(%U) = %q, want %q", r, got, want)
		}
	}
}
