package richtext

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/fletchhq/fletch/crest"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
)

var (
	// ErrTooLarge is returned for input over the size limit.
	ErrTooLarge = errors.New("richtext: input exceeds the size limit")
	// ErrTooDeep is returned for markup nested deeper than the HTML parser
	// accepts.
	ErrTooDeep = errors.New("richtext: content nests too deeply")
)

// Renderer renders and cleans rich text for one field configuration. It is
// immutable and safe for concurrent use.
type Renderer struct {
	mode       Mode
	classes    Classes
	align      Align
	links      Links
	images     Images
	features   map[Feature]bool
	headings   []int
	headingIDs string
	rawHTML    bool
	maxBytes   int
	transforms []func(*html.Node) error

	md     goldmark.Markdown
	policy *bluemonday.Policy
	client []byte
}

var (
	schemeRe      = regexp.MustCompile(`^[a-z][a-z0-9+.-]*$`)
	hostRe        = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)*(?::[0-9]{1,5})?$`)
	relTokenRe    = regexp.MustCompile(`^[a-z][a-z-]*$`)
	idPrefixRe    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
	unsafeSchemes = []string{"javascript", "vbscript", "data", "file"}
)

// New returns a Renderer for mode. Every configuration error is reported,
// joined into one error.
func New(mode Mode, opts ...Option) (*Renderer, error) {
	s := settings{maxBytes: DefaultMaxBytes}
	for _, o := range opts {
		o(&s)
	}
	var errs []error
	fail := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("richtext: "+format, args...))
	}

	if mode != Markdown && mode != HTML {
		fail("invalid mode %d", mode)
	}

	r := &Renderer{
		mode:       mode,
		classes:    Classes{},
		align:      s.align,
		features:   map[Feature]bool{},
		headingIDs: s.headingIDs,
		rawHTML:    s.rawHTML,
		maxBytes:   s.maxBytes,
		transforms: s.transforms,
	}

	for el, v := range s.classes {
		if !slices.Contains(elements, el) {
			fail("unknown element %q in Classes", el)
			continue
		}
		if err := validClasses(v); err != nil {
			fail("Classes[%s]: %v", el, err)
			continue
		}
		if v = strings.Join(strings.Fields(v), " "); v != "" {
			r.classes[el] = v
		}
	}

	features := s.features
	if !s.featuresSet {
		for _, f := range allFeatures {
			if mode == Markdown && f == Underline {
				continue
			}
			features = append(features, f)
		}
	}
	for _, f := range features {
		switch {
		case !slices.Contains(allFeatures, f):
			fail("unknown feature %q", f)
		case mode == Markdown && f == Underline:
			fail("underline has no Markdown syntax; use HTML mode")
		default:
			r.features[f] = true
		}
	}

	r.headings = []int{1, 2, 3, 4, 5, 6}
	if s.headingsSet {
		r.headings = nil
		for _, l := range s.headings {
			if l < 1 || l > 6 {
				fail("heading level %d is not 1 to 6", l)
				continue
			}
			if !slices.Contains(r.headings, l) {
				r.headings = append(r.headings, l)
			}
		}
		slices.Sort(r.headings)
		if len(r.headings) == 0 && len(errs) == 0 {
			fail("WithHeadings needs at least one level")
		}
	}

	if s.headingIDSet && !idPrefixRe.MatchString(s.headingIDs) {
		fail("heading id prefix %q must start with a letter and hold only letters, digits, _ and -", s.headingIDs)
	}
	if s.rawHTML && mode == HTML {
		fail("WithRawHTML applies to Markdown mode only")
	}
	if s.maxBytes <= 0 {
		fail("WithMaxBytes must be positive, got %d", s.maxBytes)
	}
	for i, fn := range s.transforms {
		if fn == nil {
			fail("WithTransform #%d is nil", i+1)
		}
	}

	for name, v := range map[string]string{"Left": s.align.Left, "Center": s.align.Center, "Right": s.align.Right} {
		if err := validClasses(v); err != nil {
			fail("Align.%s: %v", name, err)
		}
	}
	r.align = Align{
		Left:   strings.Join(strings.Fields(s.align.Left), " "),
		Center: strings.Join(strings.Fields(s.align.Center), " "),
		Right:  strings.Join(strings.Fields(s.align.Right), " "),
	}
	if set := countSet(r.align); r.features[Tables] && set > 0 && set < 3 {
		fail("Align must set Left, Center, and Right, or none of them")
	}

	r.links.Schemes = []string{"http", "https", "mailto", "tel"}
	if len(s.links.Schemes) > 0 {
		r.links.Schemes = nil
		for _, sc := range s.links.Schemes {
			sc = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(sc), ":"))
			switch {
			case slices.Contains(unsafeSchemes, sc):
				fail("link scheme %q is not allowed", sc)
			case !schemeRe.MatchString(sc):
				fail("invalid link scheme %q", sc)
			default:
				r.links.Schemes = append(r.links.Schemes, sc)
			}
		}
	}
	r.links.SiteHosts = validHosts("Links.SiteHosts", s.links.SiteHosts, fail)
	switch s.links.External.Target {
	case "", "_blank":
		r.links.External.Target = s.links.External.Target
	default:
		fail("Links.External.Target must be \"\" or \"_blank\", got %q", s.links.External.Target)
	}
	rel := strings.Fields(strings.ToLower(s.links.External.Rel))
	if len(rel) == 0 {
		rel = []string{"noopener", "noreferrer", "nofollow"}
	}
	for _, t := range rel {
		if !relTokenRe.MatchString(t) {
			fail("invalid rel token %q", t)
		}
	}
	if r.links.External.Target == "_blank" && !slices.Contains(rel, "noopener") {
		rel = append([]string{"noopener"}, rel...)
	}
	r.links.External.Rel = strings.Join(rel, " ")

	r.images = Images{Lazy: true}
	if s.imagesSet {
		r.images.Lazy = s.images.Lazy
	}
	r.images.Hosts = validHosts("Images.Hosts", s.images.Hosts, fail)

	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	r.md = r.newMarkdown()
	r.policy = r.newPolicy()
	r.client = r.clientConfig()
	return r, nil
}

// MustNew is New that panics on a configuration error, for package-level
// renderers.
func MustNew(mode Mode, opts ...Option) *Renderer {
	r, err := New(mode, opts...)
	if err != nil {
		panic(err)
	}
	return r
}

func countSet(a Align) int {
	n := 0
	for _, v := range []string{a.Left, a.Center, a.Right} {
		if v != "" {
			n++
		}
	}
	return n
}

func validClasses(v string) error {
	for _, tok := range strings.Fields(v) {
		for _, c := range tok {
			if !unicode.IsPrint(c) || unicode.IsSpace(c) || strings.ContainsRune("\"'<>`", c) {
				return fmt.Errorf("invalid class token %q", tok)
			}
		}
	}
	return nil
}

func validHosts(field string, hosts []string, fail func(string, ...any)) []string {
	var out []string
	for _, h := range hosts {
		lh := strings.ToLower(strings.TrimSpace(h))
		if !hostRe.MatchString(lh) {
			fail("%s entry %q must be a bare host such as cdn.example.com", field, h)
			continue
		}
		out = append(out, lh)
	}
	return out
}

func (r *Renderer) newMarkdown() goldmark.Markdown {
	var exts []goldmark.Extender
	if r.features[Tables] {
		exts = append(exts, extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)))
	}
	if r.features[Strike] {
		exts = append(exts, extension.Strikethrough)
	}
	if r.features[Tasks] {
		exts = append(exts, extension.TaskList)
	}
	if r.features[Link] {
		exts = append(exts, extension.Linkify)
	}
	var ropts []goldmark.Option
	ropts = append(ropts, goldmark.WithExtensions(exts...))
	if r.rawHTML {
		ropts = append(ropts, goldmark.WithRendererOptions(gmhtml.WithUnsafe()))
	}
	return goldmark.New(ropts...)
}

// Mode returns the storage mode.
func (r *Renderer) Mode() Mode { return r.mode }

// Features returns the enabled features in a stable order.
func (r *Renderer) Features() []Feature {
	var out []Feature
	for _, f := range allFeatures {
		if r.features[f] {
			out = append(out, f)
		}
	}
	return out
}

// Has reports whether f is enabled.
func (r *Renderer) Has(f Feature) bool { return r.features[f] }

// Headings returns the allowed heading levels.
func (r *Renderer) Headings() []int { return slices.Clone(r.headings) }

// MaxBytes returns the input size limit.
func (r *Renderer) MaxBytes() int { return r.maxBytes }

// Links returns the effective link configuration, defaults applied.
func (r *Renderer) Links() Links {
	l := r.links
	l.Schemes = slices.Clone(l.Schemes)
	l.SiteHosts = slices.Clone(l.SiteHosts)
	return l
}

// Images returns the effective image configuration, defaults applied.
func (r *Renderer) Images() Images {
	i := r.images
	i.Hosts = slices.Clone(i.Hosts)
	return i
}

type clientConfig struct {
	Mode     string             `json:"mode"`
	Features []Feature          `json:"features"`
	Headings []int              `json:"headings"`
	Classes  map[Element]string `json:"classes"`
	Align    map[string]string  `json:"align"`
	Links    clientLinks        `json:"links"`
	Images   clientImages       `json:"images"`
	MaxBytes int                `json:"maxBytes"`
}

type clientLinks struct {
	Schemes   []string `json:"schemes"`
	SiteHosts []string `json:"siteHosts"`
	Target    string   `json:"target"`
	Rel       string   `json:"rel"`
}

type clientImages struct {
	Hosts []string `json:"hosts"`
	Lazy  bool     `json:"lazy"`
}

func (r *Renderer) clientConfig() []byte {
	align := map[string]string{}
	for k, v := range map[string]string{"left": r.align.Left, "center": r.align.Center, "right": r.align.Right} {
		if v != "" {
			align[k] = v
		}
	}
	cfg := clientConfig{
		Mode:     r.mode.String(),
		Features: r.Features(),
		Headings: r.Headings(),
		Classes:  r.classes,
		Align:    align,
		Links: clientLinks{
			Schemes:   r.links.Schemes,
			SiteHosts: nonNil(r.links.SiteHosts),
			Target:    r.links.External.Target,
			Rel:       r.links.External.Rel,
		},
		Images:   clientImages{Hosts: nonNil(r.images.Hosts), Lazy: r.images.Lazy},
		MaxBytes: r.maxBytes,
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		panic(err) // plain strings, ints, and bools always marshal
	}
	return b
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// ClientConfig returns the JSON the editor reads from data-config.
func (r *Renderer) ClientConfig() []byte { return bytes.Clone(r.client) }

func (r *Renderer) checkSize(src string) error {
	if len(src) > r.maxBytes {
		return fmt.Errorf("%w (%d bytes, limit %d)", ErrTooLarge, len(src), r.maxBytes)
	}
	return nil
}

// toIR turns stored content into the sanitized, normalized IR tree.
func (r *Renderer) toIR(src string) ([]*html.Node, error) {
	src = strings.ToValidUTF8(src, "�")
	if r.mode == Markdown {
		if err := checkMarkdownCost(src); err != nil {
			return nil, err
		}
		var b bytes.Buffer
		if err := r.md.Convert([]byte(normalizeNewlines(src)), &b); err != nil {
			return nil, fmt.Errorf("richtext: markdown: %w", err)
		}
		src = b.String()
	}
	return r.sanitize(src)
}

// Render produces display HTML: sanitize, run transforms, add classes and
// link and image attributes. Its signature matches sight.WithMarkdown.
func (r *Renderer) Render(_ context.Context, src string) (crest.Component, error) {
	s, err := r.RenderString(src)
	if err != nil {
		return nil, err
	}
	return crest.RawString(s), nil
}

// RenderString is Render returning a string.
func (r *Renderer) RenderString(src string) (string, error) {
	if err := r.checkSize(src); err != nil {
		return "", err
	}
	nodes, err := r.toIR(src)
	if err != nil {
		return "", err
	}
	root := &html.Node{Type: html.DocumentNode}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	for _, fn := range r.transforms {
		if err := fn(root); err != nil {
			return "", fmt.Errorf("richtext: transform: %w", err)
		}
	}
	r.decorate(root)
	if err := checkDisplay(root, r.links.Schemes); err != nil {
		return "", err
	}
	return renderChildren(root)
}

// Clean is the save path. HTML mode returns canonical, classless, sanitized
// HTML. Markdown mode normalizes line endings and invalid UTF-8 and checks
// that the text renders; it is otherwise stored as written, since rendering
// sanitizes it.
func (r *Renderer) Clean(src string) (string, error) {
	if err := r.checkSize(src); err != nil {
		return "", err
	}
	if r.mode == Markdown {
		src = normalizeNewlines(strings.ToValidUTF8(src, "�"))
		if _, err := r.toIR(src); err != nil {
			return "", err
		}
		return src, nil
	}
	nodes, err := r.sanitize(src)
	if err != nil {
		return "", err
	}
	root := &html.Node{Type: html.DocumentNode}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	return renderChildren(root)
}

// Text returns the visible text: block boundaries become newlines and runs
// of spaces collapse. It suits excerpts, search, and length limits. Input
// that fails to render yields "".
func (r *Renderer) Text(src string) string {
	nodes, err := r.toIR(src)
	if err != nil {
		return ""
	}
	return visibleText(nodes)
}

func normalizeNewlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

func renderChildren(root *html.Node) (string, error) {
	var b strings.Builder
	for c := range root.ChildNodes() {
		if err := html.Render(&b, c); err != nil {
			return "", fmt.Errorf("richtext: render: %w", err)
		}
	}
	return b.String(), nil
}
