package richtext

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrTooComplex is returned for Markdown whose emphasis markup would make
// rendering slow.
var ErrTooComplex = errors.New("richtext: markdown has too much emphasis markup in one block")

// delimiterBudget bounds the sum, over blank-line-separated blocks, of the
// squared number of emphasis delimiter runs. goldmark's delimiter matching
// grows faster than quadratically in the runs of one paragraph (about 2s for
// 64 KiB of "*a_" in v1.8.7), so the square keeps the worst case near the
// cost of one 4,000-run block. Real documents stay far below it.
const delimiterBudget = 4000 * 4000

// paragraphStart matches lines that always end the paragraph before them:
// bullet items, items numbered 1, ATX headings, and thematic breaks. Lines
// that may continue a paragraph (other numbers, ">", "|") do not split, so
// a block here is never smaller than goldmark's paragraph.
var paragraphStart = regexp.MustCompile(`^ {0,3}(?:[-*+][ \t]+\S|1[.)][ \t]+\S|#{1,6}(?:[ \t]|$)|(?:[-*_][ \t]*){3,}$)`)

// containerPrefix matches the blockquote and list markers opening a line.
var containerPrefix = regexp.MustCompile(`^(?:[ \t]*(?:>|[-*+][ \t]|[0-9]{1,9}[.)][ \t]))+`)

// checkMarkdownCost rejects Markdown that goldmark renders in more than
// linear time: deep container nesting and dense emphasis delimiters.
func checkMarkdownCost(src string) error {
	for line := range strings.Lines(src) {
		if m := containerPrefix.FindString(line); len(m) > maxDepth {
			if strings.Count(m, ">")+len(listMarkerRe.FindAllString(m, -1)) > maxDepth {
				return ErrTooDeep
			}
		}
	}
	if !emphasisWithinBudget(src) {
		return ErrTooComplex
	}
	return nil
}

var listMarkerRe = regexp.MustCompile(`[-*+][ \t]|[0-9]{1,9}[.)][ \t]`)

// emphasisWithinBudget reports whether src stays within delimiterBudget.
// Fenced code is skipped, as is an underscore inside a word, which cannot
// open or close emphasis.
func emphasisWithinBudget(src string) bool {
	total, runs := 0, 0
	fence := ""
	flush := func() bool {
		total += runs * runs
		runs = 0
		return total <= delimiterBudget
	}
	for line := range strings.Lines(src) {
		trimmed := strings.TrimLeft(line, " ")
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if len(line)-len(trimmed) <= 3 && (strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")) {
			fence = trimmed[:3]
			if !flush() {
				return false
			}
			continue
		}
		if strings.TrimSpace(line) == "" {
			if !flush() {
				return false
			}
			continue
		}
		if paragraphStart.MatchString(line) && !flush() {
			return false
		}
		runs += delimiterRuns(line)
		if runs*runs > delimiterBudget {
			return false
		}
	}
	return flush()
}

func delimiterRuns(line string) int {
	n := 0
	var prev, inRun rune
	for i, c := range line {
		if c != '*' && c != '_' && c != '~' {
			prev, inRun = c, 0
			continue
		}
		if c == inRun {
			continue
		}
		inRun = c
		if c == '_' {
			next, _ := utf8.DecodeRuneInString(line[i+1:])
			if isWordRune(prev) && isWordRune(next) {
				prev = c
				continue
			}
		}
		n++
		prev = c
	}
	return n
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
