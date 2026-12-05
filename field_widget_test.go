package sight_test

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/fletchhq/fletch/crest"
	"github.com/fletchhq/fletch/storage"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/sighttest"
)

// pad is a widget whose markup is asterisks and upload keys: Text drops
// them, Clean drops
// <x> tags and refuses BAD, and its values reference uploads by key.
type pad struct {
	uploads, release bool
	err              error
}

var padKeyRE = regexp.MustCompile(`pad/\d{4}/\d{2}/[0-9a-f]{32}\.png`)

func (pad) WidgetKind() string { return "test-pad" }

func (pad) Assets() []sight.Asset {
	return []sight.Asset{
		{Base: "pad", Ext: "js", ContentType: "text/javascript; charset=utf-8", Body: []byte("/*pad*/"), Kind: sight.AssetScript},
		{Base: "pad", Ext: "css", ContentType: "text/css; charset=utf-8", Body: []byte(".pad{}"), Kind: sight.AssetStyle},
		{Base: "pad-icons", Body: []byte(`<symbol id="i-pad" viewBox="0 0 24 24"><path d="M4 4h16"/></symbol>`), Kind: sight.AssetSprite},
	}
}

func (pad) Input(_ context.Context, in sight.WidgetInput) crest.Component {
	return crest.RawString(`<div class="pad" data-name="` + html.EscapeString(in.Name) + `" data-ro="` + strconv.FormatBool(in.ReadOnly) +
		`" data-max="` + strconv.Itoa(in.MaxLen) + `" data-labelledby="` + in.LabelID + `" data-describedby="` + in.DescribedBy +
		`" data-value="` + html.EscapeString(in.Value) + `"></div>`)
}

func (pad) Clean(_ context.Context, raw string) (string, error) {
	if strings.Contains(raw, "BAD") {
		return "", errors.New("holds something bad")
	}
	return strings.NewReplacer("<x>", "", "</x>", "").Replace(raw), nil
}

func (pad) Display(_ context.Context, v string) (crest.Component, error) {
	return crest.RawString(`<em class="pad-out">` + html.EscapeString(v) + `</em>`), nil
}

func (pad) Text(v string) string {
	return strings.ReplaceAll(padKeyRE.ReplaceAllString(v, ""), "*", "")
}

func (pad) Event(ctx context.Context, h sight.WidgetHost, op string, data json.RawMessage) (any, error) {
	var in struct {
		Type, Token string
		Size        int64
	}
	_ = json.Unmarshal(data, &in)
	switch op {
	case "echo":
		return map[string]json.RawMessage{"got": data}, nil
	case "begin":
		return h.BeginUpload(ctx, in.Type, in.Size)
	case "done":
		return h.FinishUpload(ctx, in.Token)
	}
	return nil, errors.New("unknown op")
}

func (w pad) WidgetUpload() (sight.Upload, bool) {
	return sight.Upload{Prefix: "pad", MaxBytes: 1 << 20}, w.uploads
}

func (pad) UploadKeys(v string) []string { return padKeyRE.FindAllString(v, -1) }

func (w pad) ReleaseRemoved() bool { return w.release }

func (pad) CSPSources() map[string][]string {
	return map[string][]string{"img-src": {"https://cdn.example.com"}}
}

func (w pad) Err() error { return w.err }

// padWorld has a widgets resource whose notes and extra fields use w: notes
// is required with a visible MaxLen of 5, extra needs widget:edit-extra to
// edit, and sku is read-only.
func padWorld(t *testing.T, w pad, opts ...sight.PanelOption) *world {
	t.Helper()
	return newWorldWith(t, func(_ *orderRepo, s *store) []sight.Registrable {
		return []sight.Registrable{sight.NewResource("widgets", widgetRepo{s}, sight.Labels("Widget", "Widgets")).
			Key(func(w *widget) int64 { return w.ID }).
			Title(func(w *widget) string { return w.Name }).
			Fields(
				sight.Text("name", sight.Get(func(w *widget) string { return w.Name })).Required(),
				sight.Textarea("notes", sight.Get(func(w *widget) string { return w.Notes })).Widget(w).Required().MaxLen(5).Help("Asterisks are free."),
				sight.Text("extra", sight.Get(func(w *widget) string { return w.Extra })).Widget(w).CanEdit("widget:edit-extra"),
				sight.Text("sku", sight.Get(func(w *widget) string { return w.SKU })).Widget(w).ReadOnly(),
			)}
	}, opts...)
}

func TestWidgetDefinitionErrors(t *testing.T) {
	cases := map[string]struct {
		field sight.FieldDef[widget]
		want  string
	}{
		"non-string field": {sight.Number("price_cents", sight.Get(func(w *widget) int64 { return w.PriceCents })).Widget(pad{}), "Widget needs a string field"},
		"bad kind":         {sight.Text("name", sight.Get(func(w *widget) string { return w.Name })).Widget(badKind{}), `widget kind "Bad_Kind"`},
		"widget error":     {sight.Text("name", sight.Get(func(w *widget) string { return w.Name })).Widget(pad{err: errors.New("media base is not allowed")}), "media base is not allowed"},
		"bad upload":       {sight.Text("name", sight.Get(func(w *widget) string { return w.Name })).Widget(badUpload{pad{uploads: true}}), "Upload needs MaxBytes"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			p := sight.New("admin")
			err := p.Register(sight.NewResource("widgets", widgetRepo{&store{widgets: map[int64]widget{}}}, sight.Labels("Widget", "Widgets")).
				Key(func(w *widget) int64 { return w.ID }).Fields(tc.field))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Register = %v, want an error containing %q", err, tc.want)
			}
		})
	}
}

type badKind struct{ pad }

func (badKind) WidgetKind() string { return "Bad_Kind" }

type badUpload struct{ pad }

func (badUpload) WidgetUpload() (sight.Upload, bool) { return sight.Upload{Prefix: "pad"}, true }

func TestWidgetAssetsAreServedOnceAfterTheAdminAssets(t *testing.T) {
	w := padWorld(t, pad{})
	res := w.c.As("ada").Get("/admin/widgets/1/edit")
	if res.Status != http.StatusOK {
		t.Fatalf("GET edit = %d", res.Status)
	}
	body := res.Body
	scripts := regexp.MustCompile(`<script src="(/admin/_assets/[^"]+)" nonce="[^"]+"></script>`).FindAllStringSubmatch(body, -1)
	if len(scripts) != 2 || !strings.Contains(scripts[0][1], "/admin.") || !strings.Contains(scripts[1][1], "/pad.") {
		t.Fatalf("scripts = %q, want admin.js then one pad.js", scripts)
	}
	styles := regexp.MustCompile(`<link rel="stylesheet" href="(/admin/_assets/[^"]+)">`).FindAllStringSubmatch(body, -1)
	if len(styles) != 3 || !strings.Contains(styles[0][1], "/admin.") || !strings.Contains(styles[1][1], "/theme.") || !strings.Contains(styles[2][1], "/pad.") {
		t.Fatalf("stylesheets = %q, want admin.css, theme.css, then one pad.css", styles)
	}
	if n := strings.Count(body, `id="i-pad"`); n != 1 {
		t.Fatalf("the sprite holds i-pad %d times, want 1", n)
	}
	js := w.c.As("ada").Get(scripts[1][1])
	if js.Status != http.StatusOK || js.Body != "/*pad*/" || !strings.HasPrefix(js.Header.Get("Content-Type"), "text/javascript") {
		t.Fatalf("GET %s = %d %q %q", scripts[1][1], js.Status, js.Header.Get("Content-Type"), js.Body)
	}
}

func TestWidgetCSPSourcesJoinThePolicy(t *testing.T) {
	w := padWorld(t, pad{})
	if got := sight.CSPSources(w.panel)["img-src"]; len(got) != 1 || got[0] != "https://cdn.example.com" {
		t.Fatalf("CSPSources img-src = %q", got)
	}
	csp := w.c.As("ada").Get("/admin/widgets").Header.Get("Content-Security-Policy")
	if !regexp.MustCompile(`img-src 'self' data: https://cdn\.example\.com`).MatchString(csp) {
		t.Fatalf("the panel's policy lacks the widget's img-src: %s", csp)
	}
}

func TestWidgetRendersTheFormIndexAndDetail(t *testing.T) {
	w := padWorld(t, pad{})
	w.store.mu.Lock()
	wd := w.store.widgets[1]
	wd.Notes = "**hi**"
	w.store.widgets[1] = wd
	w.store.mu.Unlock()
	ada := w.c.As("ada")
	form := plain(ada.Get("/admin/widgets/1/edit").Body)
	notes := regexp.MustCompile(`<div class="pad" data-name="notes"[^>]*>`).FindString(form)
	for _, want := range []string{`data-ro="false"`, `data-max="5"`, `data-labelledby="f-notes-label"`, `data-describedby="f-notes-help"`, `data-value="**hi**"`} {
		if !strings.Contains(notes, want) {
			t.Errorf("the notes widget lacks %s: %s", want, notes)
		}
	}
	if !strings.Contains(form, `<span class="label" id="f-notes-label">`) || !strings.Contains(form, `<p class="help" id="f-notes-help">`) {
		t.Error("the widget's label or help has no id for aria")
	}
	if sku := regexp.MustCompile(`<div class="pad" data-name="sku"[^>]*>`).FindString(form); !strings.Contains(sku, `data-ro="true"`) {
		t.Errorf("the read-only sku field is not a read-only widget: %q", sku)
	}
	if idx := plain(ada.Get("/admin/widgets").Body); strings.Contains(idx, "**hi**") || !strings.Contains(idx, ">hi<") {
		t.Error("the index does not show the widget's visible text")
	}
	if detail := plain(ada.Get("/admin/widgets/1").Body); !strings.Contains(detail, `<em class="pad-out">**hi**</em>`) {
		t.Error("the detail page does not show the widget's Display")
	}
}

func TestWidgetCleanRequiredAndMaxLen(t *testing.T) {
	w := padWorld(t, pad{})
	l := w.c.As("ada").Live("/admin/widgets/1/edit")
	for _, tc := range []struct{ notes, err string }{
		{"****", "is required"},
		{"**abcdef**", "must be at most 5 characters"},
		{"BAD", "holds something bad"},
	} {
		f := l.Push("form.save", map[string]any{"name": "Anchor", "notes": tc.notes})
		if !strings.Contains(f.Raw, tc.err) {
			t.Errorf("saving notes %q: the form does not say %q: %.600s", tc.notes, tc.err, f.Raw)
		}
	}
	if f := l.Push("form.save", map[string]any{"name": "Anchor", "notes": "<x>**abc**</x>"}); f.Err != nil || f.Redirect == "" {
		t.Fatalf("save: %+v %.400s", f.Err, f.Raw)
	}
	if got := w.widget(1).Notes; got != "**abc**" {
		t.Fatalf("stored notes = %q, want the cleaned **abc**", got)
	}
}

func widgetReply(t *testing.T, f sighttest.Frame) (result json.RawMessage, msg string) {
	t.Helper()
	var r struct {
		Result json.RawMessage
		Error  string
	}
	raw, ok := f.Events["admin:widget"]
	if !ok || json.Unmarshal(raw, &r) != nil {
		t.Fatalf("no admin:widget reply: %s", f.Raw)
	}
	return r.Result, r.Error
}

func TestWidgetCallNeedsAnEditableField(t *testing.T) {
	w := padWorld(t, pad{})
	ada := w.c.As("ada").Live("/admin/widgets/1/edit")
	res, _ := widgetReply(t, ada.Push("widget.call", map[string]any{"field": "notes", "op": "echo", "seq": 7, "data": map[string]int{"n": 1}}))
	if string(res) != `{"got":{"n":1}}` {
		t.Fatalf("echo = %s", res)
	}
	for _, field := range []string{"sku", "nope", "name"} {
		if f := ada.Push("widget.call", map[string]any{"field": field, "op": "echo"}); f.Err == nil {
			t.Errorf("widget.call on %s was not refused: %s", field, f.Raw)
		}
	}
	otto := w.c.As("otto").Live("/admin/widgets/1/edit")
	if f := otto.Push("widget.call", map[string]any{"field": "extra", "op": "echo"}); f.Err == nil {
		t.Errorf("widget.call on a field otto may not edit was not refused: %s", f.Raw)
	}
	if _, msg := widgetReply(t, otto.Push("widget.call", map[string]any{"field": "notes", "op": "echo"})); msg != "" {
		t.Errorf("otto's echo on notes failed: %s", msg)
	}
}

// padUpload uploads a PNG through the widget on l and returns its key.
func padUpload(t *testing.T, l *sighttest.Live, body []byte) string {
	t.Helper()
	res, msg := widgetReply(t, l.Push("widget.call", map[string]any{"field": "notes", "op": "begin", "data": map[string]any{"type": "image/png", "size": len(body)}}))
	var tk sight.UploadTicket
	if msg != "" || json.Unmarshal(res, &tk) != nil || tk.Token == "" {
		t.Fatalf("begin: %s %s", res, msg)
	}
	if r := l.Put(tk.URL, "image/png", body); r.Status != http.StatusNoContent {
		t.Fatalf("PUT = %d %s", r.Status, r.Body)
	}
	res, msg = widgetReply(t, l.Push("widget.call", map[string]any{"field": "notes", "op": "done", "data": map[string]string{"token": tk.Token}}))
	var key string
	if msg != "" || json.Unmarshal(res, &key) != nil || !padKeyRE.MatchString(key) {
		t.Fatalf("done: %s %s", res, msg)
	}
	return key
}

func TestWidgetUploadsCommitOnSave(t *testing.T) {
	files, state := storage.Memory(), sight.MemoryState()
	w := padWorld(t, pad{uploads: true, release: true}, sight.WithStorage(files), sight.WithState(state))
	ctx := context.Background()
	ada := w.c.As("ada").Live("/admin/widgets/1/edit")
	img := tinyPNG(t)
	key := padUpload(t, ada, img)
	foreign := padUpload(t, w.c.As("otto").Live("/admin/widgets/1/edit"), img)

	if f := ada.Push("form.save", map[string]any{"name": "Anchor", "notes": "pic " + key + " " + foreign}); f.Redirect == "" {
		t.Fatalf("save: %.600s", f.Raw)
	}
	if rec, err := state.Uploads().Get(ctx, key); err != nil || !rec.Committed {
		t.Fatalf("the upload of this form was not committed: %+v %v", rec, err)
	}
	if rec, err := state.Uploads().Get(ctx, foreign); err != nil || rec.Committed {
		t.Fatalf("another subject's pending upload was committed: %+v %v", rec, err)
	}

	ada = w.c.As("ada").Live("/admin/widgets/1/edit")
	if f := ada.Push("form.save", map[string]any{"name": "Anchor", "notes": "gone"}); f.Redirect == "" {
		t.Fatalf("second save: %.600s", f.Raw)
	}
	if _, err := state.Uploads().Get(ctx, key); err == nil {
		t.Fatal("ReleaseRemoved kept the removed upload in the ledger")
	}
	if _, err := files.Stat(ctx, key); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("ReleaseRemoved left the removed object: %v", err)
	}
}

func TestWidgetUploadRefusesOtherFieldsTokens(t *testing.T) {
	w := padWorld(t, pad{uploads: true}, sight.WithStorage(storage.Memory()))
	l := w.c.As("ada").Live("/admin/widgets/1/edit")
	res, _ := widgetReply(t, l.Push("widget.call", map[string]any{"field": "notes", "op": "begin", "data": map[string]any{"type": "image/png", "size": 10}}))
	var tk sight.UploadTicket
	_ = json.Unmarshal(res, &tk)
	if f := l.Push("upload.done", map[string]any{"field": "notes", "token": tk.Token}); f.Err == nil {
		t.Fatalf("upload.done took a widget token for a field that is not a file field: %s", f.Raw)
	}
	if _, msg := widgetReply(t, l.Push("widget.call", map[string]any{"field": "notes", "op": "begin", "data": map[string]any{"type": "image/svg+xml", "size": 10}})); !strings.Contains(msg, "must be one of") {
		t.Fatalf("an SVG upload was not refused: %q", msg)
	}
}
