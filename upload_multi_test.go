package sight_test

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/fletchhq/fletch/storage"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/sighttest"
)

// galleryRepo is widgetRepo that also saves the gallery and doc fields,
// kept in Tags and Extra.
type galleryRepo struct{ widgetRepo }

func (r galleryRepo) Update(ctx context.Context, id int64, ch sight.Changes) error {
	if err := r.widgetRepo.Update(ctx, id, ch); err != nil {
		return err
	}
	tx := sight.CurrentTx(ctx).(*memTx)
	w := tx.widgets[id]
	if v, ok, _ := sight.Change[[]string](ch, "gallery"); ok {
		w.Tags = v
	}
	if v, ok, null := sight.Change[string](ch, "doc"); ok {
		w.Extra = v
		if null {
			w.Extra = ""
		}
	}
	tx.widgets[id] = w
	return nil
}

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func uploadWorld(t *testing.T, files storage.Store) *world {
	t.Helper()
	return newWorldWith(t, func(_ *orderRepo, s *store) []sight.Registrable {
		return []sight.Registrable{sight.NewResource("widgets", galleryRepo{widgetRepo{s}}, sight.Labels("Widget", "Widgets")).
			Key(func(w *widget) int64 { return w.ID }).
			Title(func(w *widget) string { return w.Name }).
			Fields(
				sight.Text("name", sight.Get(func(w *widget) string { return w.Name })).Required(),
				sight.Images("gallery", sight.Get(func(w *widget) []string { return w.Tags }), sight.Upload{Prefix: "g", MaxBytes: 1 << 20, MaxFiles: 3}),
				sight.File("doc", sight.Get(func(w *widget) string { return w.Extra }), sight.Upload{Prefix: "d", MaxBytes: 1 << 20, Accept: []string{"text/plain"}}),
			)}
	}, sight.WithStorage(files))
}

func uploadImage(t *testing.T, l *sighttest.Live, field string, body []byte) {
	t.Helper()
	f := l.Push("upload.begin", map[string]any{"field": field, "type": "image/png", "size": len(body)})
	var st struct{ URL, Token string }
	if err := json.Unmarshal(f.Events["admin:upload"], &st); err != nil {
		t.Fatalf("upload.begin gave no upload: %s", f.Raw)
	}
	if res := l.Put(st.URL, "image/png", body); res.Status != http.StatusNoContent {
		t.Fatalf("PUT upload = %d %s", res.Status, res.Body)
	}
	if f := l.Push("upload.done", map[string]any{"field": field, "token": st.Token}); f.Err != nil {
		t.Fatalf("upload.done: %+v", f.Err)
	}
}

// galleryKeyRE matches the keys the panel mints for the gallery field.
var galleryKeyRE = regexp.MustCompile(`g/\d{4}/\d{2}/[0-9a-f]{32}\.png`)

// framedKeys lists the gallery keys the session's frames have shown, in
// order.
func framedKeys(l *sighttest.Live) []string {
	var out []string
	for _, f := range l.Frames {
		for _, k := range galleryKeyRE.FindAllString(f, -1) {
			if !slices.Contains(out, k) {
				out = append(out, k)
			}
		}
	}
	return out
}

func TestImagesFieldTakesSeveralFiles(t *testing.T) {
	w := uploadWorld(t, storage.Memory())
	w.store.mu.Lock()
	wd := w.store.widgets[1]
	wd.Tags = nil
	w.store.widgets[1] = wd
	w.store.mu.Unlock()
	ada := w.c.As("ada")
	form := plain(ada.Get("/admin/widgets/1/edit").Body)
	if tag := regexp.MustCompile(`<input class="dz-input"[^>]*id="f-gallery"[^>]*>`).FindString(form); !strings.Contains(tag, " multiple") {
		t.Fatalf("an empty Images field does not take several files:\n%.4000s", form)
	}
	l := ada.Live("/admin/widgets/1/edit")
	img := tinyPNG(t)
	for range 3 {
		uploadImage(t, l, "gallery", img)
	}
	keys := framedKeys(l)
	if len(keys) != 3 {
		t.Fatalf("the form showed %d uploaded files, want 3: %q", len(keys), keys)
	}
	if f := l.Push("upload.begin", map[string]any{"field": "gallery", "type": "image/png", "size": len(img)}); !strings.Contains(f.Raw, "at most 3 files") {
		t.Fatalf("a fourth file was not refused: %s", f.Raw)
	}
	if f := l.Push("upload.clear", map[string]any{"field": "gallery", "key": keys[0]}); f.Err != nil {
		t.Fatalf("upload.clear: %+v", f.Err)
	}
	if f := l.Push("form.save", map[string]any{"name": "Anchor"}); f.Err != nil {
		t.Fatalf("save: %+v", f.Err)
	}
	if got := w.widget(1).Tags; !slices.Equal(got, keys[1:]) {
		t.Fatalf("saved gallery = %q, want %q", got, keys[1:])
	}
	detail := plain(ada.Get("/admin/widgets/1").Body)
	for _, href := range []string{`href="/admin/widgets/1/files/gallery/0"`, `href="/admin/widgets/1/files/gallery/1"`} {
		if !strings.Contains(detail, href) {
			t.Errorf("the detail page has no %s", href)
		}
	}
	if !strings.Contains(detail, `<ul class="dz-items">`) {
		t.Error("the detail page does not show the images as tiles")
	}
	if res := ada.Get("/admin/widgets/1/files/gallery/1"); res.Status != http.StatusOK || res.Body != string(img) {
		t.Errorf("GET files/gallery/1 = %d", res.Status)
	}
	for _, path := range []string{"/admin/widgets/1/files/gallery", "/admin/widgets/1/files/gallery/2", "/admin/widgets/1/files/gallery/01", "/admin/widgets/1/files/doc/0"} {
		if res := ada.Get(path); res.Status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, res.Status)
		}
	}
	if idx := plain(ada.Get("/admin/widgets").Body); !strings.Contains(idx, "2 images") {
		t.Error("the index does not count the images")
	}
}

func TestFileFieldShowsThePickerOrTheFile(t *testing.T) {
	files := storage.Memory()
	if err := files.Put(context.Background(), "d/notes.txt", strings.NewReader("hello")); err != nil {
		t.Fatal(err)
	}
	w := uploadWorld(t, files)
	ada := w.c.As("ada")
	empty := plain(ada.Get("/admin/widgets/1/edit").Body)
	if !regexp.MustCompile(`<label class="dz-target"[^>]* for="f-doc"`).MatchString(empty) {
		t.Fatal("an empty File field does not show the picker")
	}
	w.store.mu.Lock()
	wd := w.store.widgets[1]
	wd.Extra = "d/notes.txt"
	w.store.widgets[1] = wd
	w.store.mu.Unlock()
	form := plain(ada.Get("/admin/widgets/1/edit").Body)
	doc := form[strings.Index(form, `data-field="doc"`):]
	doc = doc[:strings.Index(doc, `<p class="error" role="alert"`)]
	if strings.Contains(doc, "dz-target") || strings.Contains(doc, `type="file"`) {
		t.Fatalf("a File field with a file still shows the picker:\n%s", doc)
	}
	if !strings.Contains(doc, "notes.txt") || !strings.Contains(doc, `class="btn btn-sm dz-remove"`) || !strings.Contains(doc, ">Open</a>") {
		t.Fatalf("a File field with a file does not show it with Open and Remove:\n%s", doc)
	}
	detail := plain(ada.Get("/admin/widgets/1").Body)
	card := detail[strings.Index(detail, `data-field="doc"`):]
	card = card[:strings.Index(card, "</section>")]
	if !strings.Contains(card, `class="dz-current"`) || !strings.Contains(card, ">Open</a>") || strings.Contains(card, "Remove") {
		t.Fatalf("the detail page does not show the file with Open only:\n%s", card)
	}
	l := ada.Live("/admin/widgets/1/edit")
	if f := l.Push("upload.clear", map[string]any{"field": "doc"}); f.Err != nil {
		t.Fatalf("upload.clear: %+v", f.Err)
	}
	if f := l.Push("form.save", map[string]any{"name": "Anchor"}); f.Err != nil {
		t.Fatalf("save: %+v", f.Err)
	}
	if got := w.widget(1).Extra; got != "" {
		t.Fatalf("Remove then save kept %q", got)
	}
}
