package richtext

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The save and render pipelines (RFC D4):
//
//	save:   parse → pre-pass → bluemonday → parse → normalize → checkIR
//	render: IR → … same … → transforms → decorate → checkDisplay
//
// bluemonday is the allowlist boundary. The x/net/html passes add what it
// cannot express: element renames, structure rules, host rules, display
// attributes, and a final independent check.

const maxDepth = 64

var (
	languageRe = regexp.MustCompile(`^language-[A-Za-z0-9_+#.-]{1,32}$`)
	alignRe    = regexp.MustCompile(`^(?i:left|center|right)$`)
	digitsRe   = regexp.MustCompile(`^[0-9]{1,9}$`)
	sizeRe     = regexp.MustCompile(`^[0-9]{1,5}$`)
	checkboxRe = regexp.MustCompile(`^(?i:checkbox)$`)
	schemePfx  = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*):`)
)

// dangerous elements are dropped with their content in the pre-pass.
var dangerous = map[string]bool{
	"script": true, "style": true, "template": true, "svg": true, "math": true,
	"iframe": true, "frame": true, "frameset": true, "object": true, "embed": true,
	"applet": true, "noscript": true, "noembed": true, "noframes": true, "textarea": true,
	"title": true, "select": true, "option": true, "xmp": true, "plaintext": true,
	"head": true, "base": true, "meta": true, "link": true, "form": true, "button": true,
	"audio": true, "video": true, "canvas": true, "portal": true, "dialog": true,
}

var renames = map[string]string{"b": "strong", "i": "em", "s": "del", "strike": "del"}

// allowedElements lists the IR elements the enabled features produce.
func (r *Renderer) allowedElements() map[string]bool {
	el := map[string]bool{"p": true}
	set := func(on bool, names ...string) {
		if on {
			for _, n := range names {
				el[n] = true
			}
		}
	}
	f := r.features
	set(f[HardBreak], "br")
	set(f[Bold], "strong")
	set(f[Italic], "em")
	set(f[Underline], "u")
	set(f[Strike], "del")
	set(f[InlineCode] || f[CodeBlock], "code")
	set(f[CodeBlock], "pre")
	set(f[Link], "a")
	set(f[Image], "img")
	set(f[Quote], "blockquote")
	set(f[HorizontalRule], "hr")
	set(f[BulletList] || f[Tasks], "ul", "li")
	set(f[OrderedList], "ol", "li")
	set(f[Tasks], "input")
	set(f[Tables], "table", "thead", "tbody", "tr", "th", "td")
	if f[Heading] {
		for _, l := range r.headings {
			el["h"+strconv.Itoa(l)] = true
		}
	}
	return el
}

func (r *Renderer) newPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.RequireParseableURLs(true)
	p.AllowRelativeURLs(true)
	p.AllowURLSchemes(r.links.Schemes...)
	p.SkipElementsContent(keys(dangerous)...)
	p.AddSpaceWhenStrippingTag(false)

	allowed := r.allowedElements()
	p.AllowElements(keys(allowed)...)
	if allowed["a"] {
		p.AllowAttrs("href", "title").OnElements("a")
	}
	if allowed["img"] {
		p.AllowAttrs("src", "alt", "title").OnElements("img")
		p.AllowAttrs("width", "height").Matching(sizeRe).OnElements("img")
	}
	if allowed["pre"] {
		p.AllowAttrs("class").Matching(languageRe).OnElements("code")
	}
	if allowed["th"] {
		p.AllowAttrs("align").Matching(alignRe).OnElements("th", "td")
	}
	if allowed["ol"] {
		p.AllowAttrs("start").Matching(digitsRe).OnElements("ol")
	}
	if allowed["input"] {
		p.AllowAttrs("type").Matching(checkboxRe).OnElements("input")
		p.AllowAttrs("checked", "disabled").OnElements("input")
	}
	return p
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

var bodyContext = &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}

func parseFragment(src string) ([]*html.Node, error) {
	nodes, err := html.ParseFragment(strings.NewReader(src), bodyContext)
	if err != nil {
		// Reading a string cannot fail; the parser's only other error is its
		// open-element limit.
		return nil, fmt.Errorf("%w: %v", ErrTooDeep, err)
	}
	return nodes, nil
}

func fragmentRoot(nodes []*html.Node) *html.Node {
	root := &html.Node{Type: html.DocumentNode}
	for _, n := range nodes {
		root.AppendChild(n)
	}
	return root
}

// sanitize returns the IR tree for untrusted HTML.
func (r *Renderer) sanitize(src string) ([]*html.Node, error) {
	nodes, err := parseFragment(src)
	if err != nil {
		return nil, err
	}
	root := fragmentRoot(nodes)
	r.prepass(root, 0)
	pre, err := renderChildren(root)
	if err != nil {
		return nil, err
	}
	nodes, err = parseFragment(r.policy.Sanitize(pre))
	if err != nil {
		return nil, err
	}
	root = fragmentRoot(nodes)
	r.normalize(root, false)
	if err := r.checkIR(root); err != nil {
		return nil, err
	}
	var out []*html.Node
	for c := root.FirstChild; c != nil; {
		next := c.NextSibling
		root.RemoveChild(c)
		out = append(out, c)
		c = next
	}
	return out, nil
}

// prepass drops dangerous subtrees, renames legacy and disabled elements,
// clamps heading levels, and flattens nesting beyond maxDepth.
func (r *Renderer) prepass(n *html.Node, depth int) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		switch c.Type {
		case html.CommentNode, html.DoctypeNode, html.RawNode:
			n.RemoveChild(c)
		case html.ElementNode:
			if c.Namespace != "" || dangerous[c.Data] {
				n.RemoveChild(c)
				break
			}
			if depth >= maxDepth {
				n.InsertBefore(&html.Node{Type: html.TextNode, Data: textContent(c)}, c)
				n.RemoveChild(c)
				break
			}
			r.rename(c)
			r.prepass(c, depth+1)
		}
		c = next
	}
}

func (r *Renderer) rename(c *html.Node) {
	if to, ok := renames[c.Data]; ok {
		setTag(c, to)
	}
	if lvl := headingLevel(c.Data); lvl > 0 {
		if !r.features[Heading] {
			setTag(c, "p")
		} else {
			setTag(c, "h"+strconv.Itoa(r.clampHeading(lvl)))
		}
	}
	bullet := r.features[BulletList] || r.features[Tasks]
	switch {
	case c.Data == "ol" && !r.features[OrderedList] && bullet:
		setTag(c, "ul")
	case c.Data == "ul" && !bullet && r.features[OrderedList]:
		setTag(c, "ol")
	}
}

func (r *Renderer) clampHeading(level int) int {
	for _, l := range r.headings {
		if l >= level {
			return l
		}
	}
	return r.headings[len(r.headings)-1]
}

func headingLevel(tag string) int {
	if len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6' {
		return int(tag[1] - '0')
	}
	return 0
}

func setTag(n *html.Node, tag string) {
	n.Data = tag
	n.DataAtom = atom.Lookup([]byte(tag))
}

func textContent(n *html.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == html.TextNode {
			b.WriteString(d.Data)
		}
	}
	return b.String()
}

func getAttr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

func setAttr(n *html.Node, key, val string) {
	for i, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			n.Attr[i].Val = val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: val})
}

func delAttr(n *html.Node, key string) {
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

func unwrap(n *html.Node) {
	p := n.Parent
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		n.RemoveChild(c)
		p.InsertBefore(c, n)
		c = next
	}
	p.RemoveChild(n)
}

// irAttrs lists the attributes each IR element may carry.
var irAttrs = map[string][]string{
	"a":     {"href", "title"},
	"img":   {"alt", "height", "src", "title", "width"},
	"code":  {"class"},
	"th":    {"align"},
	"td":    {"align"},
	"ol":    {"start"},
	"input": {"checked", "disabled", "type"},
}

// normalize enforces the IR structure on a bluemonday-cleaned tree.
func (r *Renderer) normalize(n *html.Node, inLink bool) {
	for c := n.FirstChild; c != nil; {
		next := c.NextSibling
		if c.Type != html.ElementNode {
			if c.Type != html.TextNode {
				n.RemoveChild(c)
			}
			c = next
			continue
		}
		allowed := irAttrs[c.Data]
		c.Attr = slices.DeleteFunc(c.Attr, func(a html.Attribute) bool {
			return a.Namespace != "" || !slices.Contains(allowed, a.Key)
		})
		switch c.Data {
		case "a":
			href, ok := getAttr(c, "href")
			if inLink || !ok || !urlAllowed(href, r.links.Schemes) {
				// The children take the link's place; walk them next.
				if c.FirstChild != nil {
					next = c.FirstChild
				}
				unwrap(c)
				c = next
				continue
			}
		case "img":
			src, ok := getAttr(c, "src")
			if !ok || !r.imageAllowed(src) {
				n.RemoveChild(c)
				c = next
				continue
			}
		case "input":
			if !taskCheckboxPlace(c) {
				n.RemoveChild(c)
				c = next
				continue
			}
			_, checked := getAttr(c, "checked")
			c.Attr = []html.Attribute{{Key: "disabled"}, {Key: "type", Val: "checkbox"}}
			if checked {
				c.Attr = append([]html.Attribute{{Key: "checked"}}, c.Attr...)
			}
		case "pre":
			normalizePre(c)
		case "code":
			if c.Parent == nil || c.Parent.Data != "pre" {
				delAttr(c, "class")
			}
		case "th", "td":
			if v, ok := getAttr(c, "align"); ok {
				setAttr(c, "align", strings.ToLower(v))
			}
		}
		slices.SortFunc(c.Attr, func(a, b html.Attribute) int { return strings.Compare(a.Key, b.Key) })
		r.normalize(c, inLink || c.Data == "a")
		c = next
	}
}

// taskCheckboxPlace reports whether an input sits where a GFM task list
// checkbox goes: first in an li, or first in the li's leading paragraph.
func taskCheckboxPlace(in *html.Node) bool {
	p := in.Parent
	if p == nil || firstContent(p) != in {
		return false
	}
	if p.Data == "li" {
		return true
	}
	return p.Data == "p" && p.Parent != nil && p.Parent.Data == "li" && firstContent(p.Parent) == p
}

// firstContent is the first child that is an element or non-blank text.
func firstContent(n *html.Node) *html.Node {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode || (c.Type == html.TextNode && strings.TrimSpace(c.Data) != "") {
			return c
		}
	}
	return nil
}

// normalizePre gives a pre exactly one code child holding only text.
func normalizePre(pre *html.Node) {
	var class string
	if c := pre.FirstChild; c != nil && c.Type == html.ElementNode && c.Data == "code" && c.NextSibling == nil {
		class, _ = getAttr(c, "class")
	}
	text := textContent(pre)
	for c := pre.FirstChild; c != nil; c = pre.FirstChild {
		pre.RemoveChild(c)
	}
	code := &html.Node{Type: html.ElementNode, Data: "code", DataAtom: atom.Code}
	if languageRe.MatchString(class) {
		code.Attr = []html.Attribute{{Key: "class", Val: class}}
	}
	if text != "" {
		code.AppendChild(&html.Node{Type: html.TextNode, Data: text})
	}
	pre.AppendChild(code)
}

// cleanURL strips what browsers ignore in a URL attribute: surrounding C0
// controls and spaces, and tabs and newlines anywhere.
func cleanURL(raw string) string {
	raw = strings.TrimFunc(raw, func(r rune) bool { return r <= ' ' })
	return strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(raw)
}

func urlAllowed(raw string, schemes []string) bool {
	u := cleanURL(raw)
	m := schemePfx.FindStringSubmatch(u)
	if m == nil {
		return !strings.ContainsAny(u, "\x00")
	}
	return slices.Contains(schemes, strings.ToLower(m[1]))
}

// imageAllowed allows relative paths and http(s) URLs on Images.Hosts.
// Protocol-relative URLs count as absolute; backslashes count as slashes,
// as browsers treat them.
func (r *Renderer) imageAllowed(raw string) bool {
	s := strings.ReplaceAll(cleanURL(raw), `\`, "/")
	if s == "" {
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "":
		if u.Host == "" && !strings.HasPrefix(s, "//") {
			return u.Opaque == ""
		}
	case "http", "https":
	default:
		return false
	}
	host := strings.ToLower(u.Host)
	return host != "" && (slices.Contains(r.images.Hosts, host) || slices.Contains(r.images.Hosts, strings.ToLower(u.Hostname())))
}

var errInvariant = errors.New("richtext: sanitizer invariant violated")

// checkIR verifies the IR independently of the passes that built it.
func (r *Renderer) checkIR(root *html.Node) error {
	allowed := r.allowedElements()
	for n := range root.Descendants() {
		switch n.Type {
		case html.TextNode:
			continue
		case html.ElementNode:
		default:
			return fmt.Errorf("%w: node type %d", errInvariant, n.Type)
		}
		if !allowed[n.Data] || n.Namespace != "" {
			return fmt.Errorf("%w: element <%s>", errInvariant, n.Data)
		}
		for _, a := range n.Attr {
			if !slices.Contains(irAttrs[n.Data], a.Key) {
				return fmt.Errorf("%w: attribute %s on <%s>", errInvariant, a.Key, n.Data)
			}
			switch a.Key {
			case "href":
				if !urlAllowed(a.Val, r.links.Schemes) {
					return fmt.Errorf("%w: href %q", errInvariant, a.Val)
				}
			case "src":
				if !r.imageAllowed(a.Val) {
					return fmt.Errorf("%w: src %q", errInvariant, a.Val)
				}
			case "class":
				if n.Parent == nil || n.Parent.Data != "pre" || !languageRe.MatchString(a.Val) {
					return fmt.Errorf("%w: class %q", errInvariant, a.Val)
				}
			}
		}
	}
	return nil
}

// displayElements are the elements rendered output may hold: the IR plus
// structural elements a trusted transform may add.
var displayElements = map[string]bool{
	"p": true, "br": true, "strong": true, "em": true, "u": true, "del": true, "code": true,
	"pre": true, "a": true, "img": true, "blockquote": true, "hr": true, "ul": true, "ol": true,
	"li": true, "input": true, "table": true, "thead": true, "tbody": true, "tfoot": true,
	"tr": true, "th": true, "td": true, "caption": true, "colgroup": true, "col": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"div": true, "span": true, "section": true, "aside": true, "figure": true, "figcaption": true,
	"header": true, "footer": true, "sup": true, "sub": true, "small": true, "mark": true,
	"abbr": true, "kbd": true, "samp": true, "var": true, "dl": true, "dt": true, "dd": true,
	"details": true, "summary": true, "time": true, "s": true, "b": true, "i": true,
}

var urlAttrs = map[string]bool{
	"href": true, "src": true, "cite": true, "action": true, "formaction": true,
	"poster": true, "background": true, "longdesc": true, "usemap": true, "data": true,
	"ping": true, "manifest": true,
}

// checkDisplay is the last check on rendered output.
func checkDisplay(root *html.Node, schemes []string) error {
	for n := range root.Descendants() {
		switch n.Type {
		case html.TextNode:
			continue
		case html.ElementNode:
		default:
			return fmt.Errorf("%w: node type %d in output", errInvariant, n.Type)
		}
		if !displayElements[n.Data] || n.Namespace != "" {
			return fmt.Errorf("%w: element <%s> in output", errInvariant, n.Data)
		}
		if n.Data == "input" {
			if t, _ := getAttr(n, "type"); t != "checkbox" {
				return fmt.Errorf("%w: input type %q in output", errInvariant, t)
			}
			if _, ok := getAttr(n, "disabled"); !ok {
				return fmt.Errorf("%w: enabled input in output", errInvariant)
			}
		}
		for _, a := range n.Attr {
			k := strings.ToLower(a.Key)
			switch {
			case a.Namespace != "", strings.HasPrefix(k, "on"), k == "style", k == "srcdoc", k == "srcset":
				return fmt.Errorf("%w: attribute %s in output", errInvariant, a.Key)
			case urlAttrs[k] && !urlAllowed(a.Val, schemes):
				return fmt.Errorf("%w: %s %q in output", errInvariant, a.Key, a.Val)
			}
		}
	}
	return nil
}

// decorate adds the display attributes: classes, alignment classes, link
// rel and target, image loading hints, and heading ids.
func (r *Renderer) decorate(root *html.Node) {
	ids := map[string]int{}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		var add []string
		switch n.Data {
		case "code":
			if n.Parent != nil && n.Parent.Data == "pre" {
				add = append(add, r.classes[PreCode])
			} else {
				add = append(add, r.classes[Code])
			}
		case "input":
			add = append(add, r.classes[TaskCheckbox])
		case "li":
			add = append(add, r.classes[LI])
			if isTaskItem(n) {
				add = append(add, r.classes[TaskItem])
			}
		case "ul":
			add = append(add, r.classes[UL])
			for c := range n.ChildNodes() {
				if c.Type == html.ElementNode && c.Data == "li" && isTaskItem(c) {
					add = append(add, r.classes[TaskList])
					break
				}
			}
		case "th", "td":
			add = append(add, r.classes[Element(n.Data)])
			if v, ok := getAttr(n, "align"); ok {
				switch v {
				case "left":
					add = append(add, r.align.Left)
				case "center":
					add = append(add, r.align.Center)
				case "right":
					add = append(add, r.align.Right)
				}
				delAttr(n, "align")
			}
		case "a":
			add = append(add, r.classes[A])
			if href, _ := getAttr(n, "href"); r.external(href) {
				if r.links.External.Target != "" {
					setAttr(n, "target", r.links.External.Target)
				}
				setAttr(n, "rel", r.links.External.Rel)
			}
		case "img":
			add = append(add, r.classes[Img])
			if r.images.Lazy {
				setAttr(n, "loading", "lazy")
				setAttr(n, "decoding", "async")
			}
		default:
			if el := Element(n.Data); slices.Contains(elements, el) {
				add = append(add, r.classes[el])
			}
			if headingLevel(n.Data) > 0 && r.headingIDs != "" {
				setAttr(n, "id", headingID(r.headingIDs, textContent(n), ids))
			}
		}
		addClasses(n, add)
	}
}

func isTaskItem(li *html.Node) bool {
	f := firstContent(li)
	if f != nil && f.Type == html.ElementNode && f.Data == "p" {
		f = firstContent(f)
	}
	return f != nil && f.Type == html.ElementNode && f.Data == "input"
}

func addClasses(n *html.Node, add []string) {
	have, _ := getAttr(n, "class")
	tokens := strings.Fields(have)
	for _, a := range add {
		for _, t := range strings.Fields(a) {
			if !slices.Contains(tokens, t) {
				tokens = append(tokens, t)
			}
		}
	}
	if len(tokens) > 0 {
		setAttr(n, "class", strings.Join(tokens, " "))
	}
}

// external reports whether href points at an absolute http(s) host that is
// not one of the site's hosts.
func (r *Renderer) external(href string) bool {
	u, err := url.Parse(strings.ReplaceAll(cleanURL(href), `\`, "/"))
	if err != nil || u.Host == "" {
		return false
	}
	if s := strings.ToLower(u.Scheme); s != "" && s != "http" && s != "https" {
		return false
	}
	host := strings.ToLower(u.Host)
	return !slices.Contains(r.links.SiteHosts, host) && !slices.Contains(r.links.SiteHosts, strings.ToLower(u.Hostname()))
}

func headingID(prefix, text string, seen map[string]int) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(c) || unicode.IsDigit(c):
			b.WriteRune(c)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	slug := strings.TrimSuffix(b.String(), "-")
	if slug == "" {
		slug = "section"
	}
	id := prefix + slug
	if n := seen[id]; n > 0 {
		seen[id] = n + 1
		return id + "-" + strconv.Itoa(n)
	}
	seen[id] = 1
	return id
}

var blockText = map[string]bool{
	"p": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	"li": true, "blockquote": true, "pre": true, "tr": true, "table": true, "ul": true,
	"ol": true, "hr": true, "thead": true, "tbody": true,
}

var spaceRun = regexp.MustCompile(`\s+`)

func visibleText(nodes []*html.Node) string {
	var b strings.Builder
	var walk func(n *html.Node, pre bool)
	walk = func(n *html.Node, pre bool) {
		switch n.Type {
		case html.TextNode:
			if pre {
				b.WriteString(n.Data)
			} else {
				b.WriteString(spaceRun.ReplaceAllString(n.Data, " "))
			}
		case html.ElementNode:
			block := blockText[n.Data]
			if block {
				b.WriteByte('\n')
			}
			switch n.Data {
			case "br":
				b.WriteByte('\n')
			case "th", "td":
				b.WriteByte(' ')
			}
			for c := range n.ChildNodes() {
				walk(c, pre || n.Data == "pre")
			}
			if block {
				b.WriteByte('\n')
			}
		}
	}
	for _, n := range nodes {
		walk(n, false)
	}
	var lines []string
	for _, l := range strings.Split(b.String(), "\n") {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}
