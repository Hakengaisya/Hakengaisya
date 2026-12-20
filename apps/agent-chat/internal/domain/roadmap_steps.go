package domain

import (
	"regexp"
	"strings"
)

type DeliveryStep struct {
	Title     string   `json:"title"`
	Parents   []string `json:"parents,omitempty"`
	Line      int      `json:"line"`
	Repeated  bool     `json:"repeated,omitempty"`
	Shortened bool     `json:"shortened,omitempty"`
}

var stepPattern = regexp.MustCompile(`^([ \t]*)(?:[-+*][ \t]+|[0-9]+[.)][ \t]+)?\[([ xX])\][ \t]+(.+)$`)
var codeFence = regexp.MustCompile("^([ \t]*)(`{3,}|~{3,})(.*)$")

// DeliverySteps returns only unchecked leaves. The full entry stays in its original channel.
func DeliverySteps(details string) ([]DeliveryStep, bool) {
	type check struct {
		text  string
		depth int
		line  int
		done  bool
	}
	var rows []check
	fence := ""
	var closingIndent int
	for i, line := range strings.Split(details, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if marker := codeFence.FindStringSubmatch(line); marker != nil {
			// List examples can be deeply indented. A deeper sample must not close an outer fence.
			indent := len(marker[1]) + 3*strings.Count(marker[1], "\t")
			if fence == "" {
				fence = marker[2]
				closingIndent = max(3, indent)
			} else if indent <= closingIndent && strings.HasPrefix(marker[2], fence) && strings.TrimSpace(marker[3]) == "" {
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		parts := stepPattern.FindStringSubmatch(line)
		if parts == nil || strings.TrimSpace(parts[3]) == "" {
			continue
		}
		rows = append(rows, check{text: strings.TrimSpace(parts[3]), line: i + 1,
			depth: len(strings.ReplaceAll(parts[1], "\t", "  ")) / 2, done: parts[2] != " "})
	}
	var parents []check
	var out []DeliveryStep
	counts := map[string]int{}
	for i, row := range rows {
		for len(parents) > 0 && parents[len(parents)-1].depth >= row.depth {
			parents = parents[:len(parents)-1]
		}
		if len(parents) > 0 && parents[len(parents)-1].done {
			row.done = true
		}
		if i+1 < len(rows) && rows[i+1].depth > row.depth {
			parents = append(parents, row)
			continue
		}
		if row.done {
			continue
		}
		step := DeliveryStep{Title: row.text, Line: row.line}
		if title := []rune(row.text); len(title) > 200 {
			step.Title = string(title[:200])
			step.Shortened = true
		}
		for _, p := range parents[max(0, len(parents)-3):] {
			title := []rune(p.text)
			step.Parents = append(step.Parents, string(title[:min(100, len(title))]))
			if len(title) > 100 {
				step.Shortened = true
			}
		}
		if len(parents) > 3 {
			step.Shortened = true
		}
		counts[strings.ToLower(step.Title)]++
		out = append(out, step)
	}
	for i := range out {
		out[i].Repeated = counts[strings.ToLower(out[i].Title)] > 1
	}
	return out, len(rows) > 0
}
