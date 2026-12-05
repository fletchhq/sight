// Package editor is the WYSIWYG rich text widget for Sight string fields.
// Attach it with Field.Widget:
//
//	sight.Markdown("body", sight.Get(func(p *Post) string { return p.Body })).
//		Widget(editor.New(prose, editor.Full, editor.WithSource()))
//
// The value stays what the renderer stores: GFM text in Markdown mode, or
// sanitized semantic HTML in HTML mode. The widget's script, stylesheet,
// and icons are embedded; apps never run Node.
package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"slices"
	"strings"

	"github.com/fletchhq/fletch/crest"
	"github.com/fletchhq/fletch/storage"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/richtext"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Undo and Redo are toolbar tools that are not renderer features.
const (
	Undo richtext.Feature = "undo"
	Redo richtext.Feature = "redo"
)

// Size is the height of the editing area.
type Size uint8

// The sizes. Medium is the default; Auto grows with the content.
const (
	Medium Size = iota
	Small
	Large
	Auto
)

// Group is one group of toolbar tools, split from its neighbours by a
// hairline.
type Group struct{ tools []richtext.Feature }

// G groups tools for Toolbar.
func G(tools ...richtext.Feature) Group { return Group{tools: tools} }

// Option configures an Editor.
type Option func(*Editor)

// The toolbar presets. Each shows only the tools the renderer enables.
var (
	// Full is every tool, the Source toggle included.
	Full Option = func(e *Editor) {
		e.groups = []Group{
			G(richtext.Heading),
			G(richtext.Bold, richtext.Italic, richtext.Underline, richtext.Strike, richtext.InlineCode),
			G(richtext.BulletList, richtext.OrderedList, richtext.Tasks),
			G(richtext.Quote, richtext.CodeBlock),
			G(richtext.Link, richtext.Image, richtext.Tables, richtext.HorizontalRule),
			G(Undo, Redo),
		}
		e.source = true
	}
	// Standard is headings, the common marks, links, lists, quotes, and
	// history. It is the default.
	Standard Option = func(e *Editor) {
		e.groups = []Group{
			G(richtext.Heading),
			G(richtext.Bold, richtext.Italic, richtext.Strike, richtext.InlineCode),
			G(richtext.BulletList, richtext.OrderedList),
			G(richtext.Quote),
			G(richtext.Link),
			G(Undo, Redo),
		}
	}
	// Compact is bold, italic, links, and lists, for short text.
	Compact Option = func(e *Editor) {
		e.groups = []Group{
			G(richtext.Bold, richtext.Italic),
			G(richtext.Link),
			G(richtext.BulletList, richtext.OrderedList),
		}
		e.compact = true
	}
)

// Toolbar sets the toolbar's groups, such as
// Toolbar(G(richtext.Bold, richtext.Italic), G(richtext.Link)).
func Toolbar(groups ...Group) Option {
	return func(e *Editor) {
		e.groups = groups
		e.custom = true
	}
}

// WithSource adds the Rich | Source toggle.
func WithSource() Option { return func(e *Editor) { e.source = true } }

// WithoutBaseStyles drops the editor's element styles for the content,
// for apps whose own stylesheet styles the configured classes.
func WithoutBaseStyles() Option { return func(e *Editor) { e.bare = true } }

// Height sets the height of the editing area.
func Height(h Size) Option { return func(e *Editor) { e.height = h } }

// InlineImages lets authors upload images into the content under u, a
// File field's upload configuration; Accept defaults to JPEG, PNG, WebP,
// and GIF, and SVG is refused. mediaBase is the URL the app serves stored
// objects from, ending in "/", such as "/media/" or
// "https://cdn.example.com/": an image's src is mediaBase plus its key.
// An absolute mediaBase's host must be among the renderer's Images.Hosts.
func InlineImages(u sight.Upload, mediaBase string) Option {
	return func(e *Editor) {
		e.upload, e.mediaBase = &u, mediaBase
	}
}

// DeleteRemovedImages deletes uploaded images a save removes from the
// content. Off by default: revisions, other records, or caches may still
// show them, and SweepUploads only reclaims images never saved.
func DeleteRemovedImages() Option { return func(e *Editor) { e.release = true } }

// Editor is the rich text widget. Build one with New; it is safe for
// concurrent use.
type Editor struct {
	r          *richtext.Renderer
	groups     []Group
	custom     bool
	compact    bool
	source     bool
	bare       bool
	height     Size
	upload     *sight.Upload
	mediaBase  string
	release    bool
	config     string
	errs       []error
	imageTypes []string
}

var (
	_ sight.Widget        = (*Editor)(nil)
	_ sight.WidgetEvents  = (*Editor)(nil)
	_ sight.WidgetUploads = (*Editor)(nil)
	_ sight.WidgetCSP     = (*Editor)(nil)
)

var imageTypes = []string{"image/jpeg", "image/png", "image/webp", "image/gif"}

var knownTools = map[richtext.Feature]bool{Undo: true, Redo: true}

func init() {
	for _, f := range []richtext.Feature{
		richtext.Bold, richtext.Italic, richtext.Underline, richtext.Strike, richtext.InlineCode, richtext.Link,
		richtext.Image, richtext.Heading, richtext.BulletList, richtext.OrderedList, richtext.Tasks, richtext.Quote,
		richtext.CodeBlock, richtext.HorizontalRule, richtext.Tables,
	} {
		knownTools[f] = true
	}
}

// New returns an editor over r with the Standard toolbar unless an option
// sets another. Configuration errors surface when the field is registered.
func New(r *richtext.Renderer, opts ...Option) *Editor {
	e := &Editor{r: r}
	Standard(e)
	for _, o := range opts {
		o(e)
	}
	if r == nil {
		e.errs = append(e.errs, errors.New("editor: nil renderer"))
		return e
	}
	if e.custom {
		for _, g := range e.groups {
			for _, t := range g.tools {
				if !knownTools[t] {
					e.errs = append(e.errs, fmt.Errorf("editor: unknown toolbar tool %q", t))
				}
			}
		}
	}
	if e.upload != nil {
		e.checkUploads()
	}
	e.config = e.clientConfig()
	return e
}

func (e *Editor) checkUploads() {
	if !e.r.Has(richtext.Image) {
		e.errs = append(e.errs, errors.New("editor: InlineImages needs a renderer with the image feature"))
	}
	if len(e.upload.Accept) == 0 {
		e.upload.Accept = imageTypes
	}
	for _, t := range e.upload.Accept {
		if mt, _, _ := mime.ParseMediaType(t); !slices.Contains(imageTypes, mt) {
			e.errs = append(e.errs, fmt.Errorf("editor: InlineImages accepts %q; only JPEG, PNG, WebP, and GIF are allowed", t))
		}
	}
	e.imageTypes = e.upload.Accept
	if !strings.HasSuffix(e.mediaBase, "/") {
		e.errs = append(e.errs, fmt.Errorf("editor: media base %q must end in /", e.mediaBase))
		return
	}
	u, err := url.Parse(e.mediaBase)
	switch {
	case err != nil || u.RawQuery != "" || u.Fragment != "":
		e.errs = append(e.errs, fmt.Errorf("editor: media base %q is not a URL prefix", e.mediaBase))
	case u.Host == "" && u.Scheme == "" && strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(e.mediaBase, "//"):
	case (u.Scheme == "https" || u.Scheme == "http") && u.Host != "":
		if !slices.Contains(e.r.Images().Hosts, strings.ToLower(u.Hostname())) {
			e.errs = append(e.errs, fmt.Errorf("editor: media base host %q is not in the renderer's Images.Hosts, so its images would be removed", u.Hostname()))
		}
	default:
		e.errs = append(e.errs, fmt.Errorf("editor: media base %q must be a path such as /media/ or an http(s) URL", e.mediaBase))
	}
}

// Err reports the editor's configuration errors; Sight returns them from
// Register.
func (e *Editor) Err() error { return errors.Join(e.errs...) }

// WidgetKind implements sight.Widget.
func (e *Editor) WidgetKind() string { return "richtext" }

// Assets implements sight.Widget.
func (e *Editor) Assets() []sight.Asset {
	return []sight.Asset{
		{Base: "sight-richtext", Ext: "js", ContentType: "text/javascript; charset=utf-8", Body: scriptJS, Kind: sight.AssetScript},
		{Base: "sight-richtext", Ext: "css", ContentType: "text/css; charset=utf-8", Body: styleCSS, Kind: sight.AssetStyle},
		{Base: "sight-richtext-icons", Ext: "svg", ContentType: "image/svg+xml", Body: iconSymbols, Kind: sight.AssetSprite},
	}
}

// Clean implements sight.Widget: the renderer's save path.
func (e *Editor) Clean(_ context.Context, raw string) (string, error) {
	out, err := e.r.Clean(raw)
	switch {
	case err == nil:
		return out, nil
	case errors.Is(err, richtext.ErrTooLarge):
		return "", fmt.Errorf("is too large to save (%d bytes, limit %d)", len(raw), e.r.MaxBytes())
	case errors.Is(err, richtext.ErrTooDeep):
		return "", errors.New("nests too deeply to save")
	case errors.Is(err, richtext.ErrTooComplex):
		return "", errors.New("has too much emphasis markup in one block")
	}
	return "", errors.New("could not be read; check it in Source")
}

// Display implements sight.Widget.
func (e *Editor) Display(ctx context.Context, v string) (crest.Component, error) {
	return e.r.Render(ctx, v)
}

// Text implements sight.Widget.
func (e *Editor) Text(v string) string { return e.r.Text(v) }

// WidgetUpload implements sight.WidgetUploads.
func (e *Editor) WidgetUpload() (sight.Upload, bool) {
	if e.upload == nil {
		return sight.Upload{}, false
	}
	return *e.upload, true
}

// ReleaseRemoved implements sight.WidgetUploads.
func (e *Editor) ReleaseRemoved() bool { return e.release && e.upload != nil }

// UploadKeys implements sight.WidgetUploads: the keys of the images in v
// whose src is under the media base and the upload prefix.
func (e *Editor) UploadKeys(v string) []string {
	if e.upload == nil {
		return nil
	}
	out, err := e.r.RenderString(v)
	if err != nil {
		return nil
	}
	nodes, err := html.ParseFragment(strings.NewReader(out), &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body})
	if err != nil {
		return nil
	}
	prefix := strings.Trim(e.upload.Prefix, "/")
	if prefix != "" {
		prefix += "/"
	}
	var keys []string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "img" {
			for _, a := range n.Attr {
				if a.Key != "src" {
					continue
				}
				key, ok := strings.CutPrefix(a.Val, e.mediaBase)
				if !ok || !strings.HasPrefix(key, prefix) || slices.Contains(keys, key) {
					continue
				}
				if _, err := storage.ValidateKey(key); err == nil {
					keys = append(keys, key)
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	for _, n := range nodes {
		walk(n)
	}
	return keys
}

// CSPSources implements sight.WidgetCSP: an absolute media base's origin
// under img-src.
func (e *Editor) CSPSources() map[string][]string {
	if e.upload == nil {
		return nil
	}
	u, err := url.Parse(e.mediaBase)
	if err != nil || u.Host == "" {
		return nil
	}
	return map[string][]string{"img-src": {u.Scheme + "://" + u.Host}}
}

// Event implements sight.WidgetEvents: image.begin starts an upload and
// image.done finishes it, answering the image's src.
func (e *Editor) Event(ctx context.Context, h sight.WidgetHost, op string, data json.RawMessage) (any, error) {
	if e.upload == nil {
		return nil, errors.New("editor: this field takes no images")
	}
	var in struct {
		Type, Token string
		Size        int64
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return nil, errors.New("editor: bad event data")
	}
	switch op {
	case "image.begin":
		mt, _, _ := mime.ParseMediaType(in.Type)
		if !slices.Contains(e.imageTypes, mt) {
			return nil, sight.FieldError("image", "Upload a "+typeNames(e.imageTypes)+" image.")
		}
		return h.BeginUpload(ctx, mt, in.Size)
	case "image.done":
		key, err := h.FinishUpload(ctx, in.Token)
		if err != nil {
			return nil, err
		}
		return map[string]string{"src": e.mediaBase + key}, nil
	}
	return nil, fmt.Errorf("editor: unknown event %q", op)
}

func typeLabels(types []string) []string {
	names := make([]string, len(types))
	for i, t := range types {
		_, sub, _ := strings.Cut(t, "/")
		names[i] = map[string]string{"jpeg": "JPEG", "png": "PNG", "webp": "WebP", "gif": "GIF"}[sub]
	}
	return names
}

func typeNames(types []string) string {
	names := typeLabels(types)
	switch len(names) {
	case 1:
		return names[0]
	case 2:
		return names[0] + " or " + names[1]
	}
	return strings.Join(names[:len(names)-1], ", ") + ", or " + names[len(names)-1]
}

// tools is the toolbar after the renderer's features: groups that lose
// every tool are dropped.
func (e *Editor) tools() [][]richtext.Feature {
	var out [][]richtext.Feature
	for _, g := range e.groups {
		var keep []richtext.Feature
		for _, t := range g.tools {
			if e.shows(t) && !slices.Contains(keep, t) {
				keep = append(keep, t)
			}
		}
		if len(keep) > 0 {
			out = append(out, keep)
		}
	}
	return out
}

func (e *Editor) shows(t richtext.Feature) bool {
	switch t {
	case Undo, Redo:
		return true
	case richtext.Image:
		return e.r.Has(t) && (e.upload != nil || len(e.r.Images().Hosts) > 0)
	}
	return e.r.Has(t)
}

func (e *Editor) clientConfig() string {
	var cfg map[string]any
	if err := json.Unmarshal(e.r.ClientConfig(), &cfg); err != nil {
		cfg = map[string]any{}
	}
	ed := map[string]any{"source": e.source, "uploads": e.upload != nil, "urls": len(e.r.Images().Hosts) > 0}
	if e.upload != nil {
		ed["accept"] = e.imageTypes
		ed["maxBytes"] = e.upload.MaxBytes
	}
	cfg["editor"] = ed
	b, _ := json.Marshal(cfg)
	return string(b)
}
