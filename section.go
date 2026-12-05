package sight

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/fletchhq/sight/internal/views"
)

// SectionDef is a titled group of a resource's fields: a card on the create
// and edit forms and on the detail page. Build one with Section and add it
// with Resource.Sections.
type SectionDef[T any] struct {
	title, help string
	columns     int
	aside       bool
	fields      []FieldDef[T]
	errs        []error
}

// Section groups fields under title. It has two columns unless Columns
// says otherwise; Field.Span sets a field's width within it.
//
//	sight.Section[Partner]("Payout", bankLast4, w9).Help("Where payouts go.")
func Section[T any](title string, fields ...FieldDef[T]) *SectionDef[T] {
	return &SectionDef[T]{title: title, columns: 2, fields: fields}
}

// Help sets the guidance shown under the section's title on forms; the
// detail page shows the title only.
func (s *SectionDef[T]) Help(text string) *SectionDef[T] { s.help = text; return s }

// Columns sets the section's columns: 1 or 2. Default 2.
func (s *SectionDef[T]) Columns(n int) *SectionDef[T] {
	if n != 1 && n != 2 {
		s.errs = append(s.errs, fmt.Errorf("section %q: Columns %d must be 1 or 2", s.title, n))
		return s
	}
	s.columns = n
	return s
}

// Aside moves the section into a narrow column beside the others, sticky as
// the page scrolls, on forms and the detail page. Its read-only values show
// as compact label and value rows; it has one column.
func (s *SectionDef[T]) Aside() *SectionDef[T] { s.aside = true; return s }

// Sections adds fields in titled groups, after any added with Fields. The
// fields join the resource as Fields would add them, in order, so the index
// shows them too. Fields that are in no section are shown first, in a
// section titled Details.
func (r *Resource[T, ID]) Sections(ss ...*SectionDef[T]) *Resource[T, ID] {
	for _, s := range ss {
		if s == nil {
			r.meta.errs = append(r.meta.errs, errors.New("nil section"))
			continue
		}
		r.sections = append(r.sections, s)
		r.fields = append(r.fields, s.fields...)
	}
	return r
}

// layoutSection is a section with its fields by name, as the form and the
// detail page lay them out.
type layoutSection struct {
	title, help string
	single      bool
	aside       bool
	fields      []string
}

// layout groups the resource's fields into sections: the ungrouped fields
// first, under Details, then each section in order.
func (r *Resource[T, ID]) layout() ([]layoutSection, []error) {
	var errs []error
	grouped := map[string]bool{}
	for _, s := range r.sections {
		errs = append(errs, s.errs...)
		for _, f := range s.fields {
			grouped[f.meta().name] = true
		}
	}
	var out []layoutSection
	rest := layoutSection{title: "Details"}
	for _, f := range r.fields {
		if !grouped[f.meta().name] {
			rest.fields = append(rest.fields, f.meta().name)
		}
	}
	if len(rest.fields) > 0 || len(r.sections) == 0 {
		out = append(out, rest)
	}
	for _, s := range r.sections {
		ls := layoutSection{title: s.title, help: s.help, single: s.columns == 1 || s.aside, aside: s.aside}
		for _, f := range s.fields {
			ls.fields = append(ls.fields, f.meta().name)
		}
		out = append(out, ls)
	}
	return out, errs
}

// sectioned lays fields out in the resource's sections, leaving out
// sections with no field shown. withHelp keeps the sections' help, which
// is for forms.
func (rt *resRT[T, ID]) sectioned(fields map[string]views.FormField, withHelp bool) (main, aside []views.FormSection) {
	for i, ls := range rt.layout {
		s := views.FormSection{ID: "s" + strconv.Itoa(i), Title: ls.title, Single: ls.single, Aside: ls.aside}
		if withHelp {
			s.Help = ls.help
		}
		for _, name := range ls.fields {
			if ff, ok := fields[name]; ok {
				s.Fields = append(s.Fields, ff)
			}
		}
		switch {
		case len(s.Fields) == 0:
		case ls.aside:
			aside = append(aside, s)
		default:
			main = append(main, s)
		}
	}
	return main, aside
}

// readDisplay turns a read-only value that has nothing to show into the
// muted dash, and reports whether it did.
func readDisplay(c views.Cell) (views.Cell, bool) {
	empty := false
	switch c.Kind {
	case "null":
		empty = true
	case "text", "pre", "mono", "num", "money", "date", "badge", "json":
		empty = strings.TrimSpace(c.Text) == ""
	case "chips":
		empty = len(c.Items) == 0
	case "kv":
		empty = len(c.Pairs) == 0
	case "upload", "uploads":
		empty = len(c.Files) == 0
	}
	if empty {
		return views.Cell{Kind: "null", Text: "—"}, true
	}
	return c, false
}
