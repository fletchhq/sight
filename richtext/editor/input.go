package editor

import (
	"context"
	"html"
	"strconv"
	"strings"

	"github.com/fletchhq/fletch/crest"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/richtext"
)

// tool is how a toolbar button looks: its label, icon, and shortcut as
// aria-keyshortcuts writes it (the script swaps Control for Meta on Apple
// platforms).
type tool struct{ label, icon, keys string }

var toolInfo = map[richtext.Feature]tool{
	richtext.Bold:           {"Bold", "bold", "Control+B"},
	richtext.Italic:         {"Italic", "italic", "Control+I"},
	richtext.Underline:      {"Underline", "underline", "Control+U"},
	richtext.Strike:         {"Strikethrough", "strike", "Control+Shift+S"},
	richtext.InlineCode:     {"Inline code", "code", "Control+E"},
	richtext.BulletList:     {"Bulleted list", "bullet-list", "Control+Shift+8"},
	richtext.OrderedList:    {"Numbered list", "ordered-list", "Control+Shift+9"},
	richtext.Tasks:          {"Task list", "task-list", ""},
	richtext.Quote:          {"Quote", "quote", "Control+Shift+B"},
	richtext.CodeBlock:      {"Code block", "code-block", ""},
	richtext.Link:           {"Link", "link", "Control+K"},
	richtext.Image:          {"Image", "image", ""},
	richtext.Tables:         {"Table", "table", ""},
	richtext.HorizontalRule: {"Divider", "hr", ""},
	Undo:                    {"Undo", "undo", "Control+Z"},
	Redo:                    {"Redo", "redo", "Control+Shift+Z"},
}

// toggles are the tools whose button shows on or off with aria-pressed.
var toggles = map[richtext.Feature]bool{
	richtext.Bold: true, richtext.Italic: true, richtext.Underline: true, richtext.Strike: true, richtext.InlineCode: true,
	richtext.BulletList: true, richtext.OrderedList: true, richtext.Tasks: true, richtext.Quote: true, richtext.CodeBlock: true,
	richtext.Link: true,
}

type markup struct{ strings.Builder }

func (b *markup) raw(s ...string) {
	for _, x := range s {
		b.WriteString(x)
	}
}

// attr writes ` name="value"` with value escaped.
func (b *markup) attr(name, value string) { b.raw(" ", name, `="`, html.EscapeString(value), `"`) }

func icon(name string) string {
	return `<svg class="icon" aria-hidden="true"><use href="#i-rt-` + name + `"></use></svg>`
}

// Input implements sight.Widget. The toolbar, popovers, and table bar are
// rendered here; the script only wires them up.
func (e *Editor) Input(_ context.Context, in sight.WidgetInput) crest.Component {
	var b markup
	cls := "rte rte-h-" + [...]string{"md", "sm", "lg", "auto"}[min(int(e.height), 3)]
	if in.ReadOnly {
		cls += " rte-ro"
	}
	if e.bare {
		cls += " rte-bare"
	}
	if e.compact {
		cls += " rte-compact"
	}
	if in.Invalid {
		cls += " is-invalid"
	}
	b.raw(`<div`)
	b.attr("class", cls)
	b.attr("id", in.ID)
	b.raw(` data-f-ignore x-data="sightRichText"`)
	b.attr("data-field", in.Name)
	b.attr("data-config", e.config)
	b.attr("data-value", in.Value)
	b.attr("data-placeholder", in.Placeholder)
	b.attr("data-labelledby", in.LabelID)
	b.attr("data-describedby", in.DescribedBy)
	if in.ReadOnly {
		b.raw(` data-readonly`)
	}
	if in.Invalid {
		b.raw(` data-invalid`)
	}
	if in.MaxLen > 0 {
		b.attr("data-max", strconv.Itoa(in.MaxLen))
	}
	b.raw(`>`)
	if !in.ReadOnly {
		e.toolbar(&b, in)
		b.raw(`<p class="rte-notice" role="status" hidden>Contains Markdown the rich editor can't show; edit in Source.</p>`)
	}
	b.raw(`<div class="rte-body"></div>`)
	if !in.ReadOnly {
		if e.source {
			b.raw(`<textarea class="rte-src mono" spellcheck="false" hidden`)
			b.attr("aria-labelledby", in.LabelID)
			b.attr("aria-describedby", in.DescribedBy)
			b.raw(`></textarea>`)
		}
		b.raw(`<textarea class="rte-value" hidden tabindex="-1" aria-hidden="true"`)
		b.attr("name", in.Name)
		b.raw(`></textarea>`)
	}
	if !in.ReadOnly && (!e.compact || in.MaxLen > 0) {
		b.raw(`<div class="rte-foot"><span class="rte-mode">`)
		if !e.compact {
			b.raw(`Output: `, map[richtext.Mode]string{richtext.Markdown: "Markdown (GFM)", richtext.HTML: "HTML"}[e.r.Mode()])
		}
		b.raw(`</span>`)
		if in.MaxLen > 0 {
			b.raw(`<span class="rte-count mono" aria-live="polite"><span class="rte-n">0</span> / `, groupDigits(in.MaxLen), `</span>`)
		}
		b.raw(`</div>`)
	}
	if !in.ReadOnly {
		e.popovers(&b, in)
	}
	b.raw(`</div>`)
	return crest.RawString(b.String())
}

func groupDigits(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func (e *Editor) toolbar(b *markup, in sight.WidgetInput) {
	b.raw(`<div class="rte-bar" role="toolbar" aria-label="Formatting"`)
	b.attr("aria-controls", in.ID+"-body")
	b.raw(`>`)
	for _, g := range e.tools() {
		pinned := g[0] == Undo || g[0] == Redo
		if pinned {
			b.raw(`<span class="rte-fill"></span>`)
		}
		b.raw(`<div class="rte-grp" role="group"`)
		if pinned {
			b.raw(` data-pin`)
		}
		b.raw(`>`)
		for _, t := range g {
			if t == richtext.Heading {
				e.blockSelect(b)
				continue
			}
			ti := toolInfo[t]
			title := ti.label
			b.raw(`<button type="button" class="rte-btn" tabindex="-1"`)
			b.attr("data-cmd", string(t))
			if toggles[t] {
				b.raw(` aria-pressed="false"`)
			}
			if t == richtext.Link || t == richtext.Image {
				b.raw(` aria-haspopup="dialog"`)
			}
			if ti.keys != "" {
				b.attr("aria-keyshortcuts", ti.keys)
				title += " (" + strings.ReplaceAll(ti.keys, "Control", "Ctrl") + ")"
			}
			b.attr("aria-label", ti.label)
			b.attr("title", title)
			b.raw(`>`, icon(ti.icon), `</button>`)
		}
		b.raw(`</div>`)
	}
	b.raw(`<button type="button" class="rte-btn rte-more" data-cmd="more" tabindex="-1" aria-label="More formatting" title="More formatting" aria-haspopup="true" aria-expanded="false" hidden>`, icon("more"), `</button>`)
	if e.source {
		b.raw(`<div class="rte-seg" role="group" aria-label="View"><button type="button" class="rte-seg-btn" data-view="rich" aria-pressed="true" tabindex="-1">Rich</button><button type="button" class="rte-seg-btn" data-view="source" aria-pressed="false" tabindex="-1">`, icon("source"), `Source</button></div>`)
	}
	b.raw(`</div><div class="rte-overflow" role="group" aria-label="More formatting" hidden></div>`)
}

func (e *Editor) blockSelect(b *markup) {
	b.raw(`<span class="rte-block-wrap"><select class="rte-block" data-cmd="block" tabindex="-1" aria-label="Text style" title="Text style"><option value="p">Paragraph</option>`)
	for _, l := range e.r.Headings() {
		n := strconv.Itoa(l)
		b.raw(`<option value="`, n, `">Heading `, n, `</option>`)
	}
	b.raw(`</select>`, strings.Replace(icon("chevron-down"), `class="icon"`, `class="icon rte-block-ind"`, 1), `</span>`)
}

func (e *Editor) popovers(b *markup, in sight.WidgetInput) {
	id := html.EscapeString(in.ID)
	if e.r.Has(richtext.Link) {
		b.raw(`<div class="rte-pop rte-link-pop" role="dialog" aria-label="Link" hidden><div class="rte-pop-body">`,
			`<label class="rte-pop-label" for="`, id, `-href">URL</label>`,
			`<input type="text" class="rte-href mono" id="`, id, `-href" inputmode="url" autocomplete="off" spellcheck="false" placeholder="https://" aria-describedby="`, id, `-href-err">`,
			`<p class="rte-pop-err" id="`, id, `-href-err" hidden></p>`,
			`<label class="rte-pop-label" for="`, id, `-ltext">Display text</label>`,
			`<input type="text" class="rte-ltext" id="`, id, `-ltext" autocomplete="off">`,
			`</div><div class="rte-pop-foot"><button type="button" class="rte-pop-remove" data-act="unlink">`, icon("unlink"), `Remove</button><span class="rte-fill"></span>`,
			`<button type="button" class="btn btn-sm" data-act="close">Cancel</button><button type="button" class="btn btn-sm btn-primary" data-act="link">Apply</button></div></div>`)
	}
	if e.shows(richtext.Image) {
		up, urls := e.upload != nil, len(e.r.Images().Hosts) > 0
		b.raw(`<div class="rte-pop rte-img-pop" role="dialog" aria-label="Insert image" hidden>`)
		if up && urls {
			b.raw(`<div class="rte-pop-tabs" role="tablist"><button type="button" class="rte-tab" role="tab" data-tab="upload" aria-selected="true">`, icon("upload"), `Upload</button>`,
				`<button type="button" class="rte-tab" role="tab" data-tab="url" aria-selected="false">`, icon("link"), `From URL</button></div>`)
		}
		b.raw(`<div class="rte-pop-body">`)
		if up {
			hint := strings.Join(typeLabels(e.imageTypes), " · ")
			b.raw(`<div class="rte-pane" data-pane="upload"><label class="dz-target rte-dz">`,
				`<input type="file" class="dz-input rte-file"`)
			b.attr("accept", strings.Join(e.imageTypes, ","))
			b.raw(`>`, icon("upload"), `<span class="dz-text">Drop an image, or <span class="dz-browse">browse</span></span>`,
				`<span class="dz-hint mono">`, html.EscapeString(hint), ` · up to `, byteSize(e.upload.MaxBytes), `</span></label>`,
				`<div class="rte-prog" hidden><span class="rte-prog-name"></span><span class="rte-prog-pct mono"></span><progress class="rte-prog-bar" max="100" value="0"></progress></div>`,
				`<p class="rte-pop-err rte-up-err" role="alert" hidden></p></div>`)
		}
		if urls {
			b.raw(`<div class="rte-pane" data-pane="url"`)
			if up {
				b.raw(` hidden`)
			}
			b.raw(`><label class="rte-pop-label" for="`, id, `-isrc">Image URL</label>`,
				`<input type="text" class="rte-isrc mono" id="`, id, `-isrc" inputmode="url" autocomplete="off" spellcheck="false" placeholder="https://"></div>`)
		}
		b.raw(`<label class="rte-pop-label" for="`, id, `-alt">Alt text<span class="req" aria-hidden="true">*</span></label>`,
			`<input type="text" class="rte-alt" id="`, id, `-alt" required autocomplete="off" placeholder="Describe the image for screen readers" aria-describedby="`, id, `-alt-err">`,
			`<p class="rte-pop-err" id="`, id, `-alt-err" hidden>Alt text is required.</p>`,
			`</div><div class="rte-pop-foot"><span class="rte-pop-note">`)
		if up {
			b.raw(`Stored with the record's uploads`)
		}
		b.raw(`</span><button type="button" class="btn btn-sm" data-act="close">Cancel</button><button type="button" class="btn btn-sm btn-primary" data-act="image" disabled>Insert</button></div></div>`)
	}
	if e.r.Has(richtext.Tables) {
		btn := func(cmd, label, ic string, extra string) {
			b.raw(`<button type="button" class="rte-btn" tabindex="-1" data-cmd="`, cmd, `"`, extra, ` aria-label="`, label, `" title="`, label, `">`, icon(ic), `</button>`)
		}
		b.raw(`<div class="rte-tbar" role="toolbar" aria-label="Table" hidden><div class="rte-grp">`)
		btn("addRowBefore", "Insert row above", "row-before", "")
		btn("addRowAfter", "Insert row below", "row-after", "")
		btn("addColumnBefore", "Insert column left", "col-before", "")
		btn("addColumnAfter", "Insert column right", "col-after", "")
		b.raw(`</div><div class="rte-grp">`)
		btn("deleteRow", "Delete row", "row-delete", "")
		btn("deleteColumn", "Delete column", "col-delete", "")
		b.raw(`</div><div class="rte-grp">`)
		btn("toggleHeaderRow", "Header row", "header-row", ` aria-pressed="false"`)
		btn("alignLeft", "Align left", "align-left", ` aria-pressed="false"`)
		btn("alignCenter", "Align center", "align-center", ` aria-pressed="false"`)
		btn("alignRight", "Align right", "align-right", ` aria-pressed="false"`)
		b.raw(`</div><div class="rte-grp"><button type="button" class="rte-btn rte-danger" tabindex="-1" data-cmd="deleteTable">`, icon("trash"), `Delete table</button></div></div>`)
	}
}

func byteSize(n int64) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return strconv.FormatInt(n>>20, 10) + " MB"
	case n >= 1<<10 && n%(1<<10) == 0:
		return strconv.FormatInt(n>>10, 10) + " KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}
