package sight_test

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fletchhq/sight"
)

// reasonRepo is widgetRepo that keeps the write-only reason a save sends.
type reasonRepo struct {
	widgetRepo
	reasons *[]string
}

func (r reasonRepo) Update(ctx context.Context, id int64, ch sight.Changes) error {
	if v, ok, _ := sight.Change[string](ch, "reason"); ok {
		*r.reasons = append(*r.reasons, v)
	}
	return r.widgetRepo.Update(ctx, id, ch)
}

func setBank(s *store) *sight.ActionBuilder[widget, int64, struct{}] {
	return sight.Action[widget, int64, struct{}]("set_bank", "Set bank…").
		Run(func(_ context.Context, rows []*widget, _ struct{}, _ sight.RunInfo) (sight.Result, error) {
			s.mu.Lock()
			wd := s.widgets[rows[0].ID]
			wd.Variant = "bank-9"
			s.widgets[rows[0].ID] = wd
			s.mu.Unlock()
			return sight.Toast("Bank set."), nil
		})
}

func reprice(s *store) *sight.ActionBuilder[widget, int64, struct{}] {
	return sight.Action[widget, int64, struct{}]("reprice", "Reprice…").
		Run(func(_ context.Context, rows []*widget, _ struct{}, _ sight.RunInfo) (sight.Result, error) {
			s.mu.Lock()
			wd := s.widgets[rows[0].ID]
			wd.PriceCents = 999
			s.widgets[rows[0].ID] = wd
			s.mu.Unlock()
			return sight.Toast("Repriced."), nil
		})
}

func reveal() *sight.ActionBuilder[widget, int64, struct{}] {
	return sight.Action[widget, int64, struct{}]("reveal", "Reveal…").
		Run(func(context.Context, []*widget, struct{}, sight.RunInfo) (sight.Result, error) { return nil, nil })
}

func layoutWorld(t *testing.T, reasons *[]string) *world {
	t.Helper()
	return newWorldWith(t, func(_ *orderRepo, s *store) []sight.Registrable {
		get := func(fn func(w *widget) string) sight.Getter[widget, string] { return sight.Get(fn) }
		return []sight.Registrable{sight.NewResource("widgets", reasonRepo{widgetRepo{s}, reasons}, sight.Labels("Widget", "Widgets")).
			Key(func(w *widget) int64 { return w.ID }).
			Title(func(w *widget) string { return w.Name }).
			Fields(sight.Text("name", get(func(w *widget) string { return w.Name })).Required()).
			Sections(
				sight.Section[widget]("Pricing",
					sight.Money("price_cents", sight.Get(func(w *widget) int64 { return w.PriceCents }), "USD").Action(reprice(s)),
					sight.Text("sku", get(func(w *widget) string { return w.SKU })).Span(2),
					sight.Textarea("notes", get(func(w *widget) string { return w.Notes })).Span(1),
				).Help("What the widget costs."),
				sight.Section[widget]("Payout",
					sight.Text("variant", get(func(w *widget) string { return w.Variant })).ReadOnly().Action(setBank(s)),
					sight.Text[widget]("reason", nil).WriteOnly().Help("Saved with the change, never shown."),
				).Columns(1),
				sight.Section[widget]("Status",
					sight.Text("kind", get(func(w *widget) string { return w.Kind })).ReadOnly(),
					sight.Text("extra", get(func(w *widget) string { return w.Extra })).ReadOnly(),
					sight.Text("secret", get(func(w *widget) string { return w.Extra })).Label("Hidden extra").ReadOnly().HideWhenEmpty().Action(reveal()),
				).Aside(),
			)}
	})
}

var liveMarkRE = regexp.MustCompile(`<!--/?f[0-9r]*-->|\s?data-fa="[^"]*"`)

// plain drops Live's slot comments and attribute maps from page HTML.
func plain(body string) string { return liveMarkRE.ReplaceAllString(body, "") }

var sectionTitleRE = regexp.MustCompile(`<h2 id="sec-s\d+">([^<]+)</h2>`)

func sectionTitles(body string) []string {
	var out []string
	for _, m := range sectionTitleRE.FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	return out
}

func TestSectionsAndAsideLayOutFormsAndDetail(t *testing.T) {
	w := layoutWorld(t, new([]string))
	ada := w.c.As("ada")
	for _, path := range []string{"/admin/widgets/1/edit", "/admin/widgets/1"} {
		body := plain(ada.Get(path).Body)
		if got := strings.Join(sectionTitles(body), ","); got != "Details,Pricing,Payout,Status" {
			t.Errorf("%s sections = %s, want Details,Pricing,Payout,Status", path, got)
		}
		if !regexp.MustCompile(`class="[^"]*form-layout[^"]* has-aside"`).MatchString(body) || !strings.Contains(body, `<aside class="form-aside">`) {
			t.Errorf("%s has no aside column", path)
		}
		aside := body[strings.Index(body, `<aside class="form-aside">`):]
		if !strings.Contains(aside, `<dl class="aside-row"><dt id=`) || !strings.Contains(aside, ">Kind</dt>") {
			t.Errorf("%s aside does not show read-only values as rows:\n%.1500s", path, aside)
		}
		if strings.Contains(body, `class="fields"`) || strings.Contains(body, "field-row") || strings.Contains(body, "readonly-box") {
			t.Errorf("%s still renders the old detail rows", path)
		}
		if !strings.Contains(body, `<div class="form-grid is-single">`) {
			t.Errorf("%s has no single-column section for Columns(1)", path)
		}
		if !regexp.MustCompile(`class="field k-text field-span-full" data-field="sku"`).MatchString(body) {
			t.Errorf("%s: Span(2) did not make sku full width", path)
		}
		if !regexp.MustCompile(`class="field k-textarea field-span-1" data-field="notes"`).MatchString(body) {
			t.Errorf("%s: Span(1) did not keep notes to one column", path)
		}
	}
	form := plain(ada.Get("/admin/widgets/1/edit").Body)
	if !strings.Contains(form, `<p class="section-help">What the widget costs.</p>`) {
		t.Error("the form does not show the section help")
	}
	if detail := plain(ada.Get("/admin/widgets/1").Body); strings.Contains(detail, "section-help") {
		t.Error("the detail page shows section help, which is editing guidance")
	}
}

func TestReadOnlyValuesAreDisplayOnly(t *testing.T) {
	w := layoutWorld(t, new([]string))
	body := plain(w.c.As("ada").Get("/admin/widgets/1/edit").Body)
	if !strings.Contains(body, `<span class="label" id="f-variant-label">Variant</span>`) {
		t.Errorf("a read-only field is labelled as an input:\n%.3000s", body)
	}
	if !regexp.MustCompile(`<dd class="is-empty"><span class="null">—</span>\s*</dd>`).MatchString(body) {
		t.Error("an empty read-only aside value is not a muted dash")
	}
	if strings.Contains(body, "Hidden extra") {
		t.Error("HideWhenEmpty showed an empty read-only field")
	}
	w.store.mu.Lock()
	wd := w.store.widgets[1]
	wd.Extra = "set"
	w.store.widgets[1] = wd
	w.store.mu.Unlock()
	if body := w.c.As("ada").Get("/admin/widgets/1").Body; !strings.Contains(body, "Hidden extra") {
		t.Error("HideWhenEmpty hid a field that has a value")
	}
}

func TestWriteOnlyFieldReachesTheRepository(t *testing.T) {
	var reasons []string
	w := layoutWorld(t, &reasons)
	ada := w.c.As("ada")
	if body := ada.Get("/admin/widgets/1").Body; strings.Contains(body, `data-field="reason"`) {
		t.Error("the detail page shows a write-only field")
	}
	l := ada.Live("/admin/widgets/1/edit")
	if !regexp.MustCompile(`<input[^>]* id="f-reason" name="reason" value=""`).MatchString(plain(l.HTML)) {
		t.Fatalf("the edit form has no empty reason input:\n%.4000s", l.HTML)
	}
	if f := l.Push("form.save", map[string]any{"name": "Anchor", "reason": "audit 7"}); f.Err != nil {
		t.Fatalf("save failed: %+v", f.Err)
	}
	if len(reasons) != 1 || reasons[0] != "audit 7" {
		t.Fatalf("the repository got reasons %q, want [audit 7]", reasons)
	}
	l = ada.Live("/admin/widgets/1/edit")
	if f := l.Push("form.save", map[string]any{"name": "Anchor 2", "reason": ""}); f.Err != nil {
		t.Fatalf("save failed: %+v", f.Err)
	}
	if len(reasons) != 1 {
		t.Fatalf("an empty write-only value reached the repository: %q", reasons)
	}
}

func TestFieldActionSitsBesideItsValue(t *testing.T) {
	w := layoutWorld(t, new([]string))
	ada := w.c.As("ada")
	body := plain(ada.Get("/admin/widgets/1").Body)
	field := regexp.MustCompile(`(?s)data-field="variant">.*?</div>\s*</div>`).FindString(body)
	if !regexp.MustCompile(`<button class="field-action" [^>]*data-key="set_bank"`).MatchString(field) {
		t.Fatalf("the variant field does not carry its action:\n%s", field)
	}
	head := body[strings.Index(body, `<div class="page-actions">`):]
	head = head[:strings.Index(head, `</header>`)]
	if strings.Contains(head, "set_bank") {
		t.Error("a field's action is also in the page's action bar")
	}
	l := ada.Live("/admin/widgets/1")
	if f := l.Push("action.open", map[string]any{"key": "set_bank"}); f.Err != nil || !strings.Contains(f.Raw, "action-title") {
		t.Fatalf("the field action did not open: %+v", f.Err)
	}
	if idx := ada.Get("/admin/widgets").Body; !strings.Contains(idx, `data-key="set_bank"`) {
		t.Error("the field action was not added to the resource's row actions")
	}
}

func TestFieldActionRunsFromTheEditForm(t *testing.T) {
	w := layoutWorld(t, new([]string))
	ada := w.c.As("ada")
	body := plain(ada.Get("/admin/widgets/1/edit").Body)
	variant := regexp.MustCompile(`(?s)data-field="variant">.*?</div>\s*</div>`).FindString(body)
	if !regexp.MustCompile(`<button class="field-action" type="button" x-on:click="openAction" data-key="set_bank" data-res="widgets" data-row="1">`).MatchString(variant) {
		t.Fatalf("the read-only variant field does not carry its action on the edit form:\n%s", variant)
	}
	price := regexp.MustCompile(`(?s)<div class="[^"]*has-action[^"]*" data-field="price_cents">.*?</button>`).FindString(body)
	if !strings.Contains(price, `data-key="reprice"`) {
		t.Fatalf("the editable price field does not carry its action beside its input:\n%.3000s", body)
	}
	head := body[strings.Index(body, `<header class="page-head">`):]
	head = head[:strings.Index(head, `</header>`)]
	if !strings.Contains(head, `data-key="reveal"`) || strings.Contains(head, "set_bank") || strings.Contains(head, "reprice") {
		t.Errorf("the page head should offer only the action of the hidden field:\n%s", head)
	}
	if !strings.Contains(body, `<section class="page" x-data="adminActions">`) {
		t.Error("the edit form has no scope for openAction")
	}
	if strings.Contains(body, "style=") {
		t.Error("the edit form renders a style attribute")
	}
	if create := plain(ada.Get("/admin/widgets/new").Body); strings.Contains(create, "field-action") || strings.Contains(create, `data-key="reveal"`) {
		t.Error("the create form offers row actions")
	}

	l := ada.Live("/admin/widgets/1/edit")
	l.Push("form.change", map[string]any{"name": "Anchor", "price_cents": "20.00"})
	f := l.Push("action.open", map[string]any{"key": "set_bank", "res": "widgets", "row": "1"})
	if f.Err != nil || !strings.Contains(f.Raw, "action-title") {
		t.Fatalf("the field action did not open on the edit form: %+v %.400s", f.Err, f.Raw)
	}
	dialog := plain(f.Raw)
	if i := strings.Index(dialog, `class="modal-backdrop"`); i >= 0 && strings.Count(dialog[i:], "<form") != 1 {
		t.Errorf("the action dialog nests forms: %.1500s", dialog[i:])
	}
	f = l.Push("action.run", map[string]any{"run": runOf(t, f)})
	if f.Err != nil || !strings.Contains(f.Raw, "bank-9") {
		t.Fatalf("the edit form did not show the record the action changed: %+v %.1500s", f.Err, f.Raw)
	}
	if raw, ok := l.AwaitEvent("admin:toast", 5*time.Second); !ok || !strings.Contains(string(raw), "Bank set.") {
		t.Errorf("toast = %s", raw)
	}
	f = l.Push("action.open", map[string]any{"key": "reprice", "res": "widgets", "row": "1"})
	f = l.Push("action.run", map[string]any{"run": runOf(t, f)})
	if f.Err != nil || strings.Contains(f.Raw, "9.99") {
		t.Errorf("an action replaced a price the user had changed: %+v %.1500s", f.Err, f.Raw)
	}
	if f := l.Push("form.save", map[string]any{"name": "Anchor", "price_cents": "20.00", "sku": "ANC-1", "notes": ""}); f.Err != nil || f.Redirect == "" {
		t.Fatalf("saving after a field action failed: %+v %.800s", f.Err, f.Raw)
	}
	w.store.mu.Lock()
	got := w.store.widgets[1]
	w.store.mu.Unlock()
	if got.Variant != "bank-9" || got.PriceCents != 2000 {
		t.Errorf("after the action and the save, widget = %+v", got)
	}

	l = ada.Live("/admin/widgets/1/edit")
	f = l.Push("action.open", map[string]any{"key": "reprice", "res": "widgets", "row": "1"})
	if f = l.Push("action.run", map[string]any{"run": runOf(t, f)}); !strings.Contains(f.Raw, "9.99") {
		t.Errorf("an untouched price did not follow the action: %.1500s", f.Raw)
	}
	if f := l.Push("action.open", map[string]any{"key": "set_bank", "res": "orders"}); f.Err == nil && strings.Contains(f.Raw, "action-title") {
		t.Error("the edit form opened another resource's action")
	}
}

func TestLayoutOptionsAreChecked(t *testing.T) {
	bulk := sight.Action[widget, int64, struct{}]("bulk_only", "Bulk").Bulk().
		Run(func(context.Context, []*widget, struct{}, sight.RunInfo) (sight.Result, error) { return nil, nil })
	for _, tc := range []struct {
		name, want string
		res        func(*store) *sight.Resource[widget, int64]
	}{
		{"columns", "Columns 3 must be 1 or 2", func(s *store) *sight.Resource[widget, int64] {
			return sight.NewResource("widgets", widgetRepo{s}).Sections(sight.Section[widget]("A").Columns(3))
		}},
		{"span", "Span 3 must be 1 or 2", func(s *store) *sight.Resource[widget, int64] {
			return sight.NewResource("widgets", widgetRepo{s}).Fields(sight.Text("name", sight.Get(func(w *widget) string { return w.Name })).Span(3))
		}},
		{"getter", `field "name" has no getter`, func(s *store) *sight.Resource[widget, int64] {
			return sight.NewResource("widgets", widgetRepo{s}).Fields(sight.Text[widget]("name", nil))
		}},
		{"bulk action", `Action "bulk_only" is not a row action`, func(s *store) *sight.Resource[widget, int64] {
			return sight.NewResource("widgets", widgetRepo{s}).Fields(sight.Text("name", sight.Get(func(w *widget) string { return w.Name })).Action(bulk))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := sight.New("admin")
			r := tc.res(&store{widgets: map[int64]widget{}}).Key(func(w *widget) int64 { return w.ID }).Title(func(w *widget) string { return w.Name })
			err := p.Register(r)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Register = %v, want an error with %q", err, tc.want)
			}
		})
	}
}
