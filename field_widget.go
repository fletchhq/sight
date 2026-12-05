package sight

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/fletchhq/fletch/crest"
	"github.com/fletchhq/sight/internal/assets"
)

// Widget replaces the input and the display of a string field, such as a
// rich text editor. Attach one with Field.Widget. Values stay plain strings:
// the widget cleans what the form submits and renders what the row holds.
//
// A widget may also implement WidgetEvents, WidgetUploads, and WidgetCSP.
// One with an Err() error method reports its own definition errors through
// it, and Register returns them.
type Widget interface {
	// WidgetKind names the widget, matching [a-z][a-z0-9-]*.
	WidgetKind() string
	// Assets are served by the panel under content-hashed names: scripts
	// load after the admin script, styles after the admin stylesheet, and
	// sprite symbols join the icon sprite.
	Assets() []Asset
	// Input renders the form control.
	Input(ctx context.Context, in WidgetInput) crest.Component
	// Clean runs on save before validation and returns the value to store.
	// An error becomes the field's error.
	Clean(ctx context.Context, raw string) (string, error)
	// Display renders a stored value on the detail page.
	Display(ctx context.Context, v string) (crest.Component, error)
	// Text is the visible text of v: index cells, Required, and MaxLen
	// use it.
	Text(v string) string
}

// AssetKind is how the panel loads an Asset.
type AssetKind uint8

// The kinds of widget asset.
const (
	AssetScript AssetKind = iota + 1
	AssetStyle
	// AssetSprite is SVG <symbol> elements added to the icon sprite.
	AssetSprite
)

// Asset is one file a widget needs on every admin page. The panel serves it
// as Base.<hash>.Ext; identical assets of several fields are served once.
type Asset struct {
	Base, Ext, ContentType string
	Body                   []byte
	Kind                   AssetKind
}

// WidgetInput is what a widget renders a form control from. LabelID names
// the field's label and DescribedBy its help and error, for aria attributes.
type WidgetInput struct {
	Name, ID, Value, Placeholder, LabelID, DescribedBy string
	ReadOnly, Required, Invalid                        bool
	MaxLen, Rows                                       int
}

// WidgetEvents is a widget that answers its own browser events, sent as the
// form event widget.call with {field, op, seq, data}. The panel runs Event
// only while the subject may edit the field on that form. The result, or
// the message of a FieldErrors error, returns to the browser as the
// admin:widget client event; any other error fails the event.
type WidgetEvents interface {
	Event(ctx context.Context, h WidgetHost, op string, data json.RawMessage) (any, error)
}

// WidgetHost is what a widget event may do: upload files under the widget's
// own Upload, for the current subject, field, and form.
type WidgetHost interface {
	BeginUpload(ctx context.Context, contentType string, size int64) (UploadTicket, error)
	// FinishUpload checks the uploaded object as File fields do and
	// returns its storage key.
	FinishUpload(ctx context.Context, token string) (key string, err error)
}

// UploadTicket tells the browser where to send a file and the token that
// finishes the upload.
type UploadTicket struct {
	Token   string            `json:"token"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

// WidgetUploads is a widget whose values reference uploaded files. A save
// commits the uploads a value newly references, as it does for File
// fields; SweepUploads deletes the rest.
type WidgetUploads interface {
	// WidgetUpload is the configuration of the widget's uploads; ok false
	// means it takes none.
	WidgetUpload() (u Upload, ok bool)
	// UploadKeys lists the storage keys v references.
	UploadKeys(v string) []string
	// ReleaseRemoved reports whether a save deletes the uploads of this
	// field the new value no longer references.
	ReleaseRemoved() bool
}

// WidgetCSP is a widget that needs sources beyond 'self', by CSP directive.
// CSPSources and a standalone panel's own policy include them.
type WidgetCSP interface {
	CSPSources() map[string][]string
}

var widgetKindRE = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Widget replaces the field's input and display with w. Only string fields
// take one.
func (f *Field[T, V]) Widget(w Widget) *Field[T, V] {
	var zero V
	if _, ok := any(zero).(string); !ok {
		f.errs = append(f.errs, fmt.Errorf("field %q: Widget needs a string field, not %s", f.name, f.valueType))
		return f
	}
	if w == nil {
		f.errs = append(f.errs, fmt.Errorf("field %q: nil Widget", f.name))
		return f
	}
	if !widgetKindRE.MatchString(w.WidgetKind()) {
		f.errs = append(f.errs, fmt.Errorf("field %q: widget kind %q must match [a-z][a-z0-9-]*", f.name, w.WidgetKind()))
		return f
	}
	if v, ok := w.(interface{ Err() error }); ok {
		if err := v.Err(); err != nil {
			f.errs = append(f.errs, fmt.Errorf("field %q: %w", f.name, err))
			return f
		}
	}
	if wu, ok := w.(WidgetUploads); ok {
		if u, on := wu.WidgetUpload(); on {
			if len(u.Accept) == 0 {
				u.Accept = defaultImageTypes
			}
			var errs []error
			f.widgetUpload, errs = checkUpload(kindImage, f.name, u)
			f.errs = append(f.errs, errs...)
		}
	}
	f.widget = w
	f.widgetMaxLen = func() int { return f.maxLen }
	f.c.length = func(v V) int { return utf8.RuneCountInString(w.Text(any(v).(string))) }
	return f
}

// uploadConf is the Upload of a file field, or of the field's widget.
func (m *fieldMeta) uploadConf() *Upload {
	if m.upload != nil {
		return m.upload
	}
	return m.widgetUpload
}

// widgetAssets is the files the widgets of every registered field need, in
// field order, with duplicates removed.
func (p *Panel) widgetAssets() (files []assets.File, scripts, styles []string, sprite string, err error) {
	seen := map[string]bool{}
	var sb strings.Builder
	for _, rt := range p.resources {
		for _, w := range rt.widgets() {
			for _, a := range w.Assets() {
				sum := sha256.Sum256(a.Body)
				id := hex.EncodeToString(sum[:])
				if seen[id] {
					continue
				}
				seen[id] = true
				switch a.Kind {
				case AssetScript, AssetStyle:
					if !validName(strings.ReplaceAll(a.Base, "-", "_")) || !validName(a.Ext) || a.ContentType == "" {
						return nil, nil, nil, "", fmt.Errorf("widget %s: asset %q.%q needs a lower-case base, extension, and content type", w.WidgetKind(), a.Base, a.Ext)
					}
					f := assets.Hashed(a.Base, a.Ext, a.ContentType, a.Body)
					files = append(files, f)
					if a.Kind == AssetScript {
						scripts = append(scripts, p.prefix+"/_assets/"+f.Name)
					} else {
						styles = append(styles, p.prefix+"/_assets/"+f.Name)
					}
				case AssetSprite:
					s := string(a.Body)
					low := strings.ToLower(s)
					if !strings.Contains(s, "<symbol") || strings.Contains(low, "<script") || strings.Contains(low, " on") {
						return nil, nil, nil, "", fmt.Errorf("widget %s: sprite %q must hold only <symbol> elements", w.WidgetKind(), a.Base)
					}
					sb.WriteString(s)
				default:
					return nil, nil, nil, "", fmt.Errorf("widget %s: asset %q has no kind", w.WidgetKind(), a.Base)
				}
			}
		}
	}
	return files, scripts, styles, sb.String(), nil
}

// widgetCSP merges the CSP sources of every registered field's widget.
func (p *Panel) widgetCSP(add func(dir, src string)) {
	for _, rt := range p.resources {
		for _, w := range rt.widgets() {
			wc, ok := w.(WidgetCSP)
			if !ok {
				continue
			}
			srcs := wc.CSPSources()
			dirs := make([]string, 0, len(srcs))
			for d := range srcs {
				dirs = append(dirs, d)
			}
			slices.Sort(dirs)
			for _, d := range dirs {
				for _, s := range srcs[d] {
					add(d, s)
				}
			}
		}
	}
}

func (rt *resRT[T, ID]) widgets() []Widget {
	var out []Widget
	for _, f := range rt.r.fields {
		if w := f.meta().widget; w != nil {
			out = append(out, w)
		}
	}
	return out
}

// widgetHost runs a widget's uploads as its field on one form.
type widgetHost[T any, ID comparable] struct {
	st   *formState[T, ID]
	name string
}

func (h widgetHost[T, ID]) BeginUpload(ctx context.Context, contentType string, size int64) (UploadTicket, error) {
	f, ok := h.st.editable(ctx, h.name)
	if !ok || f.meta().widgetUpload == nil {
		return UploadTicket{}, errRejectedField
	}
	s, err := h.st.rt.p.beginUpload(ctx, h.st.rt.m.slug, f.meta(), h.name, contentType, size)
	if err != nil {
		return UploadTicket{}, err
	}
	return UploadTicket{Token: s.Token, Method: s.Method, URL: s.URL, Headers: s.Headers}, nil
}

func (h widgetHost[T, ID]) FinishUpload(ctx context.Context, token string) (string, error) {
	f, ok := h.st.editable(ctx, h.name)
	if !ok || f.meta().widgetUpload == nil {
		return "", errRejectedField
	}
	key, err := h.st.rt.p.finishUpload(ctx, h.st.rt.m.slug, f.meta(), token)
	if err != nil {
		return "", err
	}
	h.st.tokens[key] = token
	return key, nil
}

// widgetCall runs a widget event for field, refused unless the subject may
// edit the field on this form now.
func (st *formState[T, ID]) widgetCall(ctx context.Context, field, op string, data json.RawMessage) (any, error) {
	f, ok := st.editable(ctx, field)
	if !ok || f.meta().widget == nil {
		return nil, errRejectedField
	}
	we, ok := f.meta().widget.(WidgetEvents)
	if !ok {
		return nil, errRejectedField
	}
	return we.Event(ctx, widgetHost[T, ID]{st: st, name: field}, op, data)
}

// cleanWidget runs the field's widget Clean on a decoded value.
func cleanWidget(ctx context.Context, fm *fieldMeta, v any, null bool) (any, error) {
	if fm.widget == nil || null {
		return v, nil
	}
	s, _ := v.(string)
	out, err := fm.widget.Clean(ctx, s)
	if err != nil {
		return nil, err
	}
	return out, nil
}

// widgetUploadChanges lists the uploads of widget fields a save newly
// references and may commit: ones finished on this form, for this field.
// With ReleaseRemoved it also lists this field's saved uploads the value
// dropped.
func (st *formState[T, ID]) widgetUploadChanges(ctx context.Context, ch Changes) (kept []uploadRef, replaced []string, err error) {
	led := st.rt.p.stateStore().Uploads()
	owned := func(rec UploadRecord, name string) bool {
		return rec.Panel == st.rt.p.id && rec.Resource == st.rt.m.slug && rec.Field == name
	}
	for _, name := range ch.Names() {
		fm := st.rt.byName[name].meta()
		wu, ok := fm.widget.(WidgetUploads)
		if !ok || fm.widgetUpload == nil {
			continue
		}
		var next, prev []string
		if cv := ch.vals[name]; !cv.null {
			s, _ := cv.v.(string)
			next = wu.UploadKeys(s)
		}
		if st.row != nil {
			if ov, ok := st.rt.byName[name].rowValue(st.row); ok {
				s, _ := ov.(string)
				prev = wu.UploadKeys(s)
			}
		}
		for _, k := range next {
			if _, mine := st.tokens[k]; !mine || slices.Contains(prev, k) {
				continue
			}
			rec, gerr := led.Get(ctx, k)
			switch {
			case isNotFound(gerr):
				continue
			case gerr != nil:
				return nil, nil, gerr
			}
			if !rec.Committed && rec.Subject == Actor(ctx) && owned(rec, name) {
				kept = append(kept, uploadRef{field: name, key: k})
			}
		}
		if !wu.ReleaseRemoved() {
			continue
		}
		for _, k := range prev {
			if slices.Contains(next, k) {
				continue
			}
			rec, gerr := led.Get(ctx, k)
			if gerr != nil {
				if isNotFound(gerr) {
					continue
				}
				return nil, nil, gerr
			}
			if rec.Committed && owned(rec, name) {
				replaced = append(replaced, k)
			}
		}
	}
	return kept, replaced, nil
}
