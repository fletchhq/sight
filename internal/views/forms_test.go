package views

import (
	"regexp"
	"strings"
	"testing"
)

var liveMarkRE = regexp.MustCompile(`<!--/?f[0-9r]*-->`)

func plainRender(t *testing.T, html string) string {
	t.Helper()
	return liveMarkRE.ReplaceAllString(html, "")
}

func TestDropZoneShowsThePickerOrTheFiles(t *testing.T) {
	box := UploadBox{Accept: "image/png", Hint: "PNG · up to 2 MB", Image: true}
	multi := box
	multi.Multiple, multi.Hint, multi.Count = true, "PNG · up to 2 MB each", "2 of 3"
	multi.Items = []UploadItem{{Key: "g/a.png", Name: "a.png", Preview: "/u/a"}, {Key: "g/b.png", Name: "b.png", Preview: "/u/b"}}
	full := multi
	full.Full, full.Count = true, "3 of 3"
	for _, c := range []struct {
		name string
		f    FormField
		want []string
		not  []string
	}{
		{"empty single", FormField{Name: "cover", ID: "f-cover", Kind: "image", Upload: box},
			[]string{`<label class="dz-target"`, `class="dz-input"`, "Drop a file or"},
			[]string{"dz-current", " multiple", "dz-items"}},
		{"populated single", FormField{Name: "cover", ID: "f-cover", Kind: "image", Value: "c/x.png",
			Upload: UploadBox{Accept: "image/png", Image: true, FileName: "x.png", Preview: "/u/x"}},
			[]string{`class="dz-current"`, `<img class="dz-thumb"`, `src="/u/x"`, `>Open</a>`, `class="btn btn-sm dz-remove"`, `#i-trash-2`, "Remove</button>"},
			[]string{"dz-target", `type="file"`}},
		{"empty multiple", FormField{Name: "gallery", ID: "f-gallery", Kind: "images", Upload: UploadBox{Accept: "image/png", Image: true, Multiple: true, Hint: "h"}},
			[]string{`<label class="dz-target"`, " multiple", "Drop files or"},
			[]string{"dz-items", "dz-current"}},
		{"multiple with files", FormField{Name: "gallery", ID: "f-gallery", Kind: "images", Upload: multi},
			[]string{`class="dz-target is-multi"`, `<ul class="dz-items">`, `<img loading="lazy" src="/u/a" alt="a.png">`,
				`aria-label="Remove a.png" data-key="g/a.png"`, `<label class="dz-add" for="f-gallery">`, "2 of 3", "Drop more files here or"},
			[]string{`<label class="dz-target"`, "dz-current"}},
		{"full multiple", FormField{Name: "gallery", ID: "f-gallery", Kind: "images", Upload: full},
			[]string{"3 of 3", `data-key="g/b.png"`},
			[]string{"dz-add", "Drop more files"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			html := plainRender(t, render(t, DropZone{F: c.f}))
			for _, w := range c.want {
				if !strings.Contains(html, w) {
					t.Errorf("missing %q in:\n%s", w, html)
				}
			}
			for _, n := range c.not {
				if strings.Contains(html, n) {
					t.Errorf("has %q in:\n%s", n, html)
				}
			}
		})
	}
}

func TestBelongsOneShowsTheValueNotASearchBox(t *testing.T) {
	c := Combo{Search: "belongs.search", Pick: "belongs.pick", Field: "category", Label: "Category", Value: "tools", Text: "Tools",
		Results: []ComboItem{{ID: "nuts", Title: "Nuts"}, {ID: "tools", Title: "Tools"}}}
	html := plainRender(t, render(t, BelongsOne{C: c, ID: "f-category"}))
	for _, w := range []string{
		`<button class="belongs-one-value" type="button"`, `<span class="belongs-one-title">Tools</span>`,
		`aria-label="Clear Category"`, `class="belongs-one-sep"`, `#i-chevron-down`,
		`x-on:click.outside="close"`, `x-on:keydown.escape="close"`, `x-on:focusout="leave"`, `x-effect="float"`,
		`<li role="option" aria-selected="true">`, `<li role="option" aria-selected="false">`, "Clear selection",
	} {
		if !strings.Contains(html, w) {
			t.Errorf("missing %q in:\n%s", w, html)
		}
	}
	if strings.Contains(html, "combo-chip") || strings.Contains(html, "x-show=\"closed\"") {
		t.Errorf("the picker still renders a chip or swaps by x-show:\n%s", html)
	}
	empty := plainRender(t, render(t, BelongsOne{C: Combo{Search: "s", Pick: "p", Field: "category", Label: "Category"}, ID: "f"}))
	if !strings.Contains(empty, `<span class="belongs-one-placeholder">Choose…</span>`) || strings.Contains(empty, "belongs-one-clear") || strings.Contains(empty, "Clear selection") {
		t.Errorf("an empty picker shows Clear or no placeholder:\n%s", empty)
	}
}

func TestReadOnlyFieldIsDisplayOnly(t *testing.T) {
	html := plainRender(t, render(t, FieldInput{F: FormField{Name: "note", ID: "f-note", Label: "Note", Kind: "text", ReadOnly: true, Empty: true, Display: Cell{Kind: "null", Text: "—"}}}))
	for _, w := range []string{`<span class="label" id="f-note-label">Note</span>`, `class="readonly k-null is-empty"`, `<span class="null">—</span>`} {
		if !strings.Contains(html, w) {
			t.Errorf("missing %q in:\n%s", w, html)
		}
	}
	if strings.Contains(html, "<input") || strings.Contains(html, "<label") {
		t.Errorf("a read-only field renders a control:\n%s", html)
	}
	check := plainRender(t, render(t, FieldInput{F: FormField{Name: "ok", ID: "f-ok", Label: "Verification", Kind: "boolean", Placeholder: "Mark W-9 verified"}}))
	if !strings.Contains(check, `<label class="check-row" for="f-ok">`) || !strings.Contains(check, "<span>Mark W-9 verified</span>") || strings.Contains(check, "switch-row") {
		t.Errorf("a boolean is not a check row:\n%s", check)
	}
}
