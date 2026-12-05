package kitchensink_test

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/fletchhq/sight/sighttest"
)

var liveMarker = regexp.MustCompile(`<!--/?f\w*-->`)

func plain(s string) string { return liveMarker.ReplaceAllString(s, "") }

// fieldOf is the markup of the form or detail field named name.
func fieldOf(body, name string) string {
	i := strings.Index(body, `data-field="`+name+`"`)
	if i < 0 {
		return ""
	}
	j := strings.Index(body[i:], `<div data-fa="0:class 1:data-field`)
	if j < 0 {
		return body[i:]
	}
	return body[i : i+j]
}

func TestSectionsAndAsideShowcase(t *testing.T) {
	c := sighttest.New(t, newEnv(t).h).As("olive")
	for _, p := range []string{"/admin/kitchen_sink/1", "/admin/kitchen_sink/1/edit"} {
		body := plain(c.Get(p).Body)
		for _, want := range []string{"form-layout", "has-aside", `<aside class="form-aside">`, ">Basics</h2>", ">Stock and price</h2>", ">Content</h2>", ">Files</h2>", ">Record</h2>"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s has no %s", p, want)
			}
		}
	}
	// The aside holds only read-only values, which a create form leaves out.
	if body := plain(c.Get("/admin/kitchen_sink/new").Body); strings.Contains(body, "form-aside") || !strings.Contains(body, ">Files</h2>") {
		t.Error("the create form is not sectioned without its read-only aside")
	}
	full := plain(c.Get("/admin/kitchen_sink/1").Body)
	empty := plain(c.Get("/admin/kitchen_sink/2").Body)
	for _, name := range []string{"site", "spec"} {
		if !strings.Contains(full, `id="d-`+name+`-label"`) {
			t.Errorf("item 1's aside has no %s row", name)
		}
		if strings.Contains(empty, `id="d-`+name+`-label"`) {
			t.Errorf("item 2's aside shows %s, which is HideWhenEmpty and empty", name)
		}
	}
	if !regexp.MustCompile(`id="d-contact-label">Contact</dt><dd [^>]*class="is-empty"><span class="null">—</span>`).MatchString(empty) {
		t.Error("item 2's empty contact is not a muted dash")
	}
	if q := fieldOf(full, "quantity"); !strings.Contains(q, `class="field-action"`) || !strings.Contains(q, `data-key="restock"`) {
		t.Errorf("Restock… is not beside the quantity:\n%s", q)
	}
	if strings.Contains(full, `data-field="change_note"`) {
		t.Error("the detail page shows the write-only change note")
	}
}

func TestUploadsShowThePickerOrTheFiles(t *testing.T) {
	c := sighttest.New(t, newEnv(t).h).As("olive")
	full := plain(c.Get("/admin/kitchen_sink/1/edit").Body)
	empty := plain(c.Get("/admin/kitchen_sink/2/edit").Body)
	for _, name := range []string{"attachment", "cover"} {
		f, e := fieldOf(full, name), fieldOf(empty, name)
		if !strings.Contains(f, `class="dz-current"`) || strings.Contains(f, `class="dz-input"`) {
			t.Errorf("item 1's %s shows the picker beside its file:\n%s", name, f)
		}
		if !strings.Contains(e, `class="dz-input"`) || strings.Contains(e, `class="dz-current"`) {
			t.Errorf("item 2's empty %s has no picker:\n%s", name, e)
		}
	}
	g := fieldOf(full, "gallery")
	if n := strings.Count(g, `<li class="dz-item"`); n != 2 || !strings.Contains(g, `class="dz-add-slot"`) || !strings.Contains(g, "2 of 6") {
		t.Errorf("item 1's gallery has %d tiles, want 2 inside the zone with an add slot:\n%s", n, g)
	}
	for _, p := range []string{"/admin/kitchen_sink/1/files/attachment", "/admin/kitchen_sink/1/files/cover", "/admin/kitchen_sink/1/files/gallery/1"} {
		if res := c.Get(p); res.Status != http.StatusOK || res.Body == "" {
			t.Errorf("GET %s = %d", p, res.Status)
		}
	}
}

func TestWriteOnlyChangeNoteIsSavedNotShown(t *testing.T) {
	e := newEnv(t)
	c := sighttest.New(t, e.h).As("olive")
	l := c.Live("/admin/kitchen_sink/2/edit")
	if !regexp.MustCompile(`id="f-change_note" name="change_note" value=""`).MatchString(plain(l.HTML)) {
		t.Fatal("the edit form has no empty change note")
	}
	if f := l.Push("form.save", map[string]any{"change_note": "Recounted"}); f.Err != nil {
		t.Fatalf("save: %+v", f.Err)
	}
	var note string
	if err := e.db.StdDB().QueryRow(`SELECT change_note FROM sink_items WHERE id = 2`).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if note != "Recounted" {
		t.Fatalf("change_note = %q, want Recounted", note)
	}
	if body := plain(c.Get("/admin/kitchen_sink/2/edit").Body); !strings.Contains(body, `name="change_note" value=""`) || strings.Contains(body, "Recounted") {
		t.Error("the edit form reads the write-only change note back")
	}
}
