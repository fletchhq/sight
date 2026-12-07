package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestFontsAreTheFontsourceLatinSubsets(t *testing.T) {
	want := map[string]string{
		"inter-latin":          "3100e775e8616cd2611beecfa23a4263d7037586789b43f035236a2e6fbd4c62",
		"jetbrains-mono-latin": "18be452724bfdc236c074ca94a249a7f41a86752c7d04ab258ce9ed5651f6a7e",
	}
	css := string(CSS().Body)
	for _, f := range Fonts() {
		base := f.Name[:strings.IndexByte(f.Name, '.')]
		sum := sha256.Sum256(f.Body)
		if got := hex.EncodeToString(sum[:]); got != want[base] {
			t.Errorf("%s sha256 = %s, want %s", base, got, want[base])
		}
		if string(f.Body[:4]) != "wOF2" || f.ContentType != "font/woff2" {
			t.Errorf("%s is not served as woff2", f.Name)
		}
		if !strings.Contains(css, `url("`+f.Name+`")`) {
			t.Errorf("admin.css does not load %s from 'self'", f.Name)
		}
	}
	if strings.Contains(css, "http:") || strings.Contains(css, "https:") || strings.Contains(css, "//fonts.") {
		t.Error("admin.css loads something from another origin")
	}
}

var tokenRE = regexp.MustCompile(`--admin-([a-z-]+): light-dark\((#[0-9a-f]{6}), (#[0-9a-f]{6})\);`)

func TestControlsAndMutedTextMeetWCAGContrast(t *testing.T) {
	light, dark := map[string]string{}, map[string]string{}
	for _, m := range tokenRE.FindAllStringSubmatch(string(adminCSS), -1) {
		light[m[1]], dark[m[1]] = m[2], m[3]
	}
	for _, c := range []struct {
		theme  map[string]string
		name   string
		fg     string
		bgs    []string
		target float64
	}{
		{light, "light control border", "control-border", []string{"raised", "canvas", "sunken"}, 3},
		{dark, "dark control border", "control-border", []string{"raised", "canvas", "sunken"}, 3},
		{light, "light muted text", "muted", []string{"raised", "canvas", "sunken"}, 4.5},
		{dark, "dark muted text", "muted", []string{"raised", "canvas", "sunken"}, 4.5},
	} {
		if c.theme[c.fg] == "" {
			t.Errorf("admin.css has no --admin-%s token", c.fg)
			continue
		}
		for _, bg := range c.bgs {
			if r := contrast(c.theme[c.fg], c.theme[bg]); r < c.target {
				t.Errorf("%s %s on %s %s = %.2f:1, want >= %.1f:1", c.name, c.theme[c.fg], bg, c.theme[bg], r, c.target)
			}
		}
	}
	for _, sel := range []string{`input[type="text"], input[type="search"]`, `.checks {`, `.affix {`, `.tags {`} {
		i := strings.Index(string(adminCSS), sel)
		if i < 0 || !strings.Contains(string(adminCSS)[i:i+400], "var(--admin-control-border)") {
			t.Errorf("%s does not use --admin-control-border", sel)
		}
	}
}

var (
	commentRE  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	selectorRE = regexp.MustCompile(`([^{}]+)\{[^{}]*\}`)
	kindRE     = regexp.MustCompile(`\.k-[a-z]+`)
)

// A form field and a table cell share the k-<kind> class, so a rule meant
// for one must name its scope: .field for the field, or a cell-only class
// (or :not(.field)) for the value.
func TestKindRulesNameTheirScope(t *testing.T) {
	css := commentRE.ReplaceAllString(string(adminCSS), "")
	for _, m := range selectorRE.FindAllStringSubmatch(css, -1) {
		for _, sel := range splitTop(m[1], ',') {
			sel = strings.TrimSpace(sel)
			if strings.HasPrefix(sel, "@") || !kindRE.MatchString(sel) {
				continue
			}
			for _, compound := range splitTop(sel, ' ') {
				if !kindRE.MatchString(compound) {
					continue
				}
				scoped := strings.Contains(compound, ".field") || strings.Contains(compound, ":not(.field)") ||
					strings.Contains(compound, ".cell-link") || strings.Contains(compound, ".readonly")
				if !scoped {
					t.Errorf("selector %q styles a k-<kind> class without .field, :not(.field), .cell-link, or .readonly, so it also matches the other", sel)
				}
			}
		}
	}
}

// splitTop splits s at sep outside parentheses.
func splitTop(s string, sep byte) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

func luminance(hex string) float64 {
	var ch [3]float64
	for i := range ch {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			ch[i] = c / 12.92
		} else {
			ch[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*ch[0] + 0.7152*ch[1] + 0.0722*ch[2]
}

func TestFormLayoutFillsContentWidth(t *testing.T) {
	css := string(adminCSS)
	for _, sel := range []string{".form-layout", ".form-layout.has-aside"} {
		m := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(sel) + ` \{([^}]*)\}`).FindStringSubmatch(css)
		if m == nil {
			t.Fatalf("admin.css has no %s rule", sel)
		}
		if strings.Contains(m[1], "max-width") {
			t.Errorf("%s caps its width: %s", sel, strings.TrimSpace(m[1]))
		}
	}
	if strings.Contains(css, "1000px") || strings.Contains(css, "1180px") {
		t.Error("admin.css still references the old 1000px/1180px form caps")
	}
	if !regexp.MustCompile(`(?m)^\.help, \.section-help \{ max-width: 65ch; \}`).MatchString(css) {
		t.Error(".help and .section-help lost their 65ch cap")
	}
}
