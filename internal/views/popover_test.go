package views

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/fletchhq/fletch/crest"
	"github.com/fletchhq/sight/internal/assets"
)

func render(t *testing.T, c crest.Component) string {
	t.Helper()
	var b strings.Builder
	if err := c.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestPopoversCloseAndFloat pins what makes each dropdown close on a click
// outside it, on Escape wherever focus is, and when focus leaves it, and
// what keeps it out of a scrolling table's box. The browser test in
// examples/shop drives the same widgets with real input.
func TestPopoversCloseAndFloat(t *testing.T) {
	combo := Combo{Search: "rel.search", Pick: "rel.pick", Field: "category", Label: "Category", Query: "fa",
		Results: []ComboItem{{ID: "fasteners", Title: "Fasteners"}}}
	index := IndexData{
		Columns:       []Column{{Key: "name", Label: "Name"}},
		Rows:          []Row{{ID: "1", Href: "/admin/p/1", Cells: []Cell{{Kind: "text", Text: "Bolt"}}, Actions: []ActionButton{{Key: "archive", Label: "Archive"}}}},
		RowActions:    true,
		Filters:       []FilterControl{{Key: "status", Label: "Status", Input: "select", Options: []FormOption{{Value: "draft", Label: "Draft"}}}},
		ColumnChoices: []ColumnChoice{{Key: "name", Label: "Name", On: true}},
	}
	for _, c := range []struct {
		name string
		html string
		want []string
		not  []string
	}{
		{"belongs-to combobox", render(t, ComboBox{C: combo, ID: "f-category"}),
			[]string{
				`x-on:click.outside="close"`, `x-on:focusout="leave"`, `x-on:keydown.escape="close"`,
				`x-bind:aria-expanded="shown"`, `tabindex="-1"`, `x-effect="float"`,
			}, nil},
		{"empty combobox", render(t, ComboBox{C: Combo{Search: "s", Pick: "p", Field: "f", Query: "zz"}, ID: "f"}),
			[]string{`class="combo-empty" x-show="shown" x-cloak x-effect="float"`}, nil},
		{"row menu", render(t, DataTable{D: index, Ev: "index"}),
			[]string{`x-on:keydown.escape.window="dismiss"`, `x-on:focusout="leave"`, `x-effect="float"`, `x-on:click.outside="close"`},
			[]string{`x-on:keydown.escape="close"`}},
		{"filter, views, and column menus", render(t, FilterBar{D: index}),
			[]string{`x-on:keydown.escape.window="dismiss"`, `x-on:focusout="leave"`, `x-effect="float"`},
			[]string{`x-on:keydown.escape="close"`}},
		{"palette", render(t, &Palette{}),
			[]string{`x-on:keydown.window.escape="dismiss"`, `x-on:focusout="leave"`},
			[]string{`x-on:keydown.escape.prevent="hide"`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			for _, w := range c.want {
				if !strings.Contains(c.html, w) {
					t.Errorf("missing %s in\n%s", w, c.html)
				}
			}
			for _, n := range c.not {
				if strings.Contains(c.html, n) {
					t.Errorf("unexpected %s in\n%s", n, c.html)
				}
			}
			if strings.Contains(c.html, "style=") {
				t.Errorf("inline style in\n%s", c.html)
			}
			if got := strings.Count(c.html, `x-effect="float"`); c.name == "filter, views, and column menus" && got != 3 {
				t.Errorf("%d of 3 menu panels float", got)
			}
		})
	}
}

var (
	componentRE = regexp.MustCompile(`x-data="(admin\w+)"`)
	handlerRE   = regexp.MustCompile(`x-(?:on:keydown\.[\w.]*escape[\w.]*|on:click\.outside|on:focusout|effect)="(\w+)"`)
)

// TestAlpineHandlersExist checks that the close and placement handlers a
// view names on a popover are defined on its own component in admin.js:
// under @alpinejs/csp a missing method is only a console warning at run
// time, and the popover would just stay open.
func TestAlpineHandlersExist(t *testing.T) {
	js := string(assets.JS().Body)
	for _, file := range []string{"combo_box.crest", "data_table.crest", "filter_bar.crest", "palette.crest", "../../ui/dialog.crest"} {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, block := range strings.Split(string(src), "x-data=")[1:] {
			m := componentRE.FindStringSubmatch("x-data=" + block)
			if m == nil {
				continue
			}
			body := componentBody(t, js, m[1])
			for _, h := range handlerRE.FindAllStringSubmatch(block, -1) {
				if !regexp.MustCompile(`\n\s+(get )?` + h[1] + `[:(]`).MatchString(body) {
					t.Errorf("%s: %s has no %q", file, m[1], h[1])
				}
			}
		}
	}
}

func componentBody(t *testing.T, js, name string) string {
	t.Helper()
	start := strings.Index(js, `Alpine.data("`+name+`"`)
	if start < 0 {
		t.Fatalf("admin.js defines no %s", name)
	}
	rest := js[start+1:]
	if end := strings.Index(rest, "Alpine.data("); end > 0 {
		rest = rest[:end]
	}
	return rest
}
