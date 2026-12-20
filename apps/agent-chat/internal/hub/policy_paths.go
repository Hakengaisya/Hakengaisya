package hub

import (
	_ "embed"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

//go:embed policy/path-case.json
var pathCaseJSON []byte

type policyCasing struct {
	Lower     map[rune][]rune
	Cased     []rune
	Ignorable []rune
}

var pathCase = loadPathCase()

func loadPathCase() map[rune]pathLetter {
	var data policyCasing
	if err := json.Unmarshal(pathCaseJSON, &data); err != nil {
		panic(err)
	}
	letters := make(map[rune]pathLetter, len(data.Cased)+len(data.Ignorable))
	for _, r := range data.Cased {
		letters[r] = pathLetter{cased: true}
	}
	for _, r := range data.Ignorable {
		letters[r] = pathLetter{ignore: true}
	}
	for r, lower := range data.Lower {
		info := letters[r]
		info.lower = string(lower)
		letters[r] = info
	}
	return letters
}

type pathLetter struct {
	lower         string
	cased, ignore bool
}

// Default lowercase has one context-sensitive mapping. Case-ignorable characters
// do not break the search for a cased letter before or after capital sigma.
func policyLowerPath(path string) string {
	if isASCIIPath(path) {
		return strings.ToLower(path)
	}
	var out strings.Builder
	out.Grow(len(path))
	previousCased := false
	for i, r := range path {
		letter := pathCase[r]
		switch {
		case r == '\u03a3' && previousCased && !nextPathLetterCased(path[i+utf8.RuneLen(r):]):
			out.WriteRune('\u03c2')
		case letter.lower != "":
			out.WriteString(letter.lower)
		default:
			out.WriteRune(r)
		}
		if !letter.ignore {
			previousCased = letter.cased
		}
	}
	return out.String()
}

func isASCIIPath(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

func nextPathLetterCased(rest string) bool {
	for _, r := range rest {
		if letter := pathCase[r]; !letter.ignore {
			return letter.cased
		}
	}
	return false
}
