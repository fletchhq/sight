package richtext

import (
	"golang.org/x/net/html"
)

// Mode is the storage format of a field.
type Mode uint8

const (
	// Markdown stores GFM text.
	Markdown Mode = iota + 1
	// HTML stores canonical, classless, sanitized semantic HTML.
	HTML
)

func (m Mode) String() string {
	switch m {
	case Markdown:
		return "markdown"
	case HTML:
		return "html"
	}
	return "invalid"
}

// Element names a content element for class mapping.
type Element string

// The elements content may hold. PreCode is the code element of a fenced
// block and Code is inline code. TaskList, TaskItem, and TaskCheckbox are
// the ul, li, and input of a GFM task list; their classes are added to the
// UL, LI, and checkbox classes.
const (
	H1           Element = "h1"
	H2           Element = "h2"
	H3           Element = "h3"
	H4           Element = "h4"
	H5           Element = "h5"
	H6           Element = "h6"
	P            Element = "p"
	UL           Element = "ul"
	OL           Element = "ol"
	LI           Element = "li"
	Blockquote   Element = "blockquote"
	HR           Element = "hr"
	Pre          Element = "pre"
	PreCode      Element = "pre>code"
	Code         Element = "code"
	A            Element = "a"
	Img          Element = "img"
	Table        Element = "table"
	THead        Element = "thead"
	TBody        Element = "tbody"
	TR           Element = "tr"
	TH           Element = "th"
	TD           Element = "td"
	Strong       Element = "strong"
	Em           Element = "em"
	Del          Element = "del"
	U            Element = "u"
	TaskList     Element = "ul.task"
	TaskItem     Element = "li.task"
	TaskCheckbox Element = "input.task"
)

var elements = []Element{
	H1, H2, H3, H4, H5, H6, P, UL, OL, LI, Blockquote, HR, Pre, PreCode, Code, A, Img,
	Table, THead, TBody, TR, TH, TD, Strong, Em, Del, U, TaskList, TaskItem, TaskCheckbox,
}

// Classes maps elements to space-separated class names. A token may hold
// any printable non-space character except quotes, <, >, and backtick, so
// Tailwind tokens such as md:text-[1.1rem] work. Content never stores these
// classes: Render adds them.
type Classes map[Element]string

// Align maps GFM column alignment to classes. No style or align attribute
// reaches rendered output.
type Align struct{ Left, Center, Right string }

// Links configures link URLs and the attributes of external links.
type Links struct {
	// Schemes lists the allowed URL schemes. Default: http, https, mailto,
	// tel. Relative URLs are always allowed.
	Schemes []string
	// SiteHosts lists hosts treated as internal, besides relative URLs.
	SiteHosts []string
	// External sets the attributes of links to other hosts.
	External ExternalLinks
}

// ExternalLinks holds the attributes Render adds to external links.
type ExternalLinks struct {
	// Target is "" or "_blank".
	Target string
	// Rel defaults to "noopener noreferrer nofollow". With Target "_blank",
	// noopener is always added.
	Rel string
}

// Images configures image URLs.
type Images struct {
	// Hosts lists the absolute hosts allowed in src. Relative paths are
	// always allowed; an absolute or protocol-relative src on another host
	// removes the image.
	Hosts []string
	// Lazy adds loading="lazy" decoding="async". It is on when WithImages
	// is not used; a value passed to WithImages is taken as given.
	Lazy bool
}

// Feature names an editing feature. A disabled feature's markup is dropped
// on save and render, keeping its text.
type Feature string

// The features. Their values are the names the editor's JSON config uses.
const (
	Bold           Feature = "bold"
	Italic         Feature = "italic"
	Underline      Feature = "underline"
	Strike         Feature = "strike"
	InlineCode     Feature = "code"
	Link           Feature = "link"
	Image          Feature = "image"
	Heading        Feature = "heading"
	BulletList     Feature = "bulletList"
	OrderedList    Feature = "orderedList"
	Tasks          Feature = "taskList"
	Quote          Feature = "blockquote"
	CodeBlock      Feature = "codeBlock"
	HorizontalRule Feature = "hr"
	Tables         Feature = "table"
	HardBreak      Feature = "hardBreak"
)

var allFeatures = []Feature{
	Bold, Italic, Underline, Strike, InlineCode, Link, Image, Heading,
	BulletList, OrderedList, Tasks, Quote, CodeBlock, HorizontalRule, Tables, HardBreak,
}

// DefaultMaxBytes is the default input size limit.
const DefaultMaxBytes = 1 << 20

// Option configures a Renderer.
type Option func(*settings)

type settings struct {
	classes      Classes
	align        Align
	links        Links
	images       Images
	imagesSet    bool
	features     []Feature
	featuresSet  bool
	headings     []int
	headingsSet  bool
	headingIDs   string
	headingIDSet bool
	rawHTML      bool
	maxBytes     int
	transforms   []func(*html.Node) error
}

// WithClasses sets the classes Render adds to each element.
func WithClasses(c Classes) Option {
	return func(s *settings) {
		s.classes = make(Classes, len(c))
		for k, v := range c {
			s.classes[k] = v
		}
	}
}

// WithAlign sets the classes for left, center, and right table columns.
func WithAlign(a Align) Option { return func(s *settings) { s.align = a } }

// WithLinks configures link schemes, internal hosts, and external links.
func WithLinks(l Links) Option {
	return func(s *settings) {
		s.links = Links{
			Schemes:   append([]string(nil), l.Schemes...),
			SiteHosts: append([]string(nil), l.SiteHosts...),
			External:  l.External,
		}
	}
}

// WithImages configures image hosts and lazy loading.
func WithImages(i Images) Option {
	return func(s *settings) {
		s.images = Images{Hosts: append([]string(nil), i.Hosts...), Lazy: i.Lazy}
		s.imagesSet = true
	}
}

// WithFeatures limits the features. The default is every feature valid for
// the mode.
func WithFeatures(fs ...Feature) Option {
	return func(s *settings) {
		s.features = append([]Feature(nil), fs...)
		s.featuresSet = true
	}
}

// WithHeadings limits heading levels; the default is 1 to 6. Other levels
// become the nearest deeper allowed level, or the deepest allowed one.
func WithHeadings(levels ...int) Option {
	return func(s *settings) {
		s.headings = append([]int(nil), levels...)
		s.headingsSet = true
	}
}

// WithHeadingIDs makes Render give headings ids built from their text.
// Every id starts with prefix, so content cannot clobber page globals.
func WithHeadingIDs(prefix string) Option {
	return func(s *settings) {
		s.headingIDs = prefix
		s.headingIDSet = true
	}
}

// WithRawHTML lets Markdown carry raw HTML. It then goes through the same
// sanitizer as everything else. Markdown mode only.
func WithRawHTML() Option { return func(s *settings) { s.rawHTML = true } }

// WithMaxBytes sets the input size limit; the default is DefaultMaxBytes.
func WithMaxBytes(n int) Option { return func(s *settings) { s.maxBytes = n } }

// WithTransform adds a trusted hook that Render runs on the sanitized tree,
// before classes are added. root is a document node whose children are the
// content. A hook may add elements; the final check still rejects scripts,
// event handlers, inline styles, and unsafe URLs.
func WithTransform(fn func(root *html.Node) error) Option {
	return func(s *settings) { s.transforms = append(s.transforms, fn) }
}
