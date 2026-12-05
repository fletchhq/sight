# Rich Text and Field Widgets

Rich text editing and rendering live in two optional packages alongside Sight, built on core Sight's `Widget` extension seam:

- `github.com/fletchhq/sight/richtext` parses, sanitizes, and renders Markdown or semantic HTML. It contains zero JavaScript and does not import `sight`, so public Crest views can import it directly without pulling in the admin panel.
- `github.com/fletchhq/sight/richtext/editor` provides the WYSIWYG editor widget for Sight string fields. Its script, stylesheet, and SVG icon sprite are prebuilt and embedded, so apps compile with `CGO_ENABLED=0` and zero Node tooling.
- Root `github.com/fletchhq/sight` imports neither package.

## Storage modes

A `*richtext.Renderer` operates in one of two modes:

- `richtext.Markdown` stores GitHub Flavored Markdown (GFM). Editing in the visual editor canonicalizes modified content; untouched text stays byte-for-byte intact, and edits made in the Source tab are stored verbatim (after line-ending and invalid-UTF-8 normalization and a renderability check). `richtext.Underline` is rejected in `Markdown` mode because Markdown has no underline syntax; use `richtext.HTML` if you need underline.
- `richtext.HTML` stores canonical, classless, sanitized semantic HTML.

In both modes, content is stored without display classes. Classes and display attributes are added when rendering.

## Configuring a renderer

Define one `*richtext.Renderer` per content shape and reuse it across the admin widget and public views. `richtext.New` collects all configuration errors into a single returned error; `richtext.MustNew` panics on error.

```go
package content

import "github.com/fletchhq/sight/richtext"

var PostBody = richtext.MustNew(richtext.Markdown,
	richtext.WithClasses(richtext.Classes{
		richtext.H2:         "mt-8 text-2xl font-semibold tracking-tight",
		richtext.H3:         "mt-6 text-xl font-semibold",
		richtext.P:          "my-4 leading-7 md:text-[1.1rem]",
		richtext.A:          "underline decoration-neutral-400 underline-offset-4",
		richtext.UL:         "my-4 list-disc pl-6",
		richtext.OL:         "my-4 list-decimal pl-6",
		richtext.Blockquote: "my-6 border-l-2 pl-4 italic",
		richtext.Pre:        "my-6 overflow-x-auto rounded-lg p-4",
		richtext.PreCode:    "font-mono text-sm",
		richtext.Code:       "rounded px-1.5 py-0.5 font-mono text-sm",
		richtext.Img:        "my-6 rounded-lg",
	}),
	richtext.WithAlign(richtext.Align{
		Left:   "text-left",
		Center: "text-center",
		Right:  "text-right",
	}),
	richtext.WithHeadings(2, 3, 4),
	richtext.WithHeadingIDs("sec-"),
	richtext.WithLinks(richtext.Links{
		SiteHosts: []string{"example.com", "www.example.com"},
		External:  richtext.ExternalLinks{Target: "_blank"},
	}),
	richtext.WithImages(richtext.Images{
		Hosts: []string{"cdn.example.com"},
		Lazy:  true,
	}),
)
```

### Unified classes and alignment

`richtext.Classes` (`map[richtext.Element]string`) and `richtext.Align` (`Left`, `Center`, `Right`) drive three targets from one Go definition:

1. The live editor DOM (via `ClientConfig()`, embedded in `data-config`).
2. HTML rendering (`richtext.HTML`).
3. Markdown rendering (`richtext.Markdown`).

Class tokens accept any printable non-space character except quotes, `<`, `>`, and backticks, so Tailwind utilities and arbitrary values like `md:text-[1.1rem]` work directly. `WithAlign` translates GFM table column alignment (`left`, `center`, `right`) into classes and removes the `align` attribute so neither `align` nor `style` reaches rendered output.

| Group | `Element` constants |
| --- | --- |
| Headings | `H1`, `H2`, `H3`, `H4`, `H5`, `H6` |
| Blocks | `P`, `UL`, `OL`, `LI`, `Blockquote`, `HR`, `Pre`, `PreCode` (`pre>code`), `Code` (inline `code`) |
| Links and media | `A`, `Img` |
| Tables | `Table`, `THead`, `TBody`, `TR`, `TH`, `TD` |
| Inline marks | `Strong`, `Em`, `Del`, `U` |
| GFM task lists | `TaskList` (`ul.task`), `TaskItem` (`li.task`), `TaskCheckbox` (`input.task`) |

`TaskList` and `TaskItem` classes are added alongside any `UL` and `LI` classes.

### Renderer options

| Option | Behavior |
| --- | --- |
| `WithClasses(Classes)` | Space-separated classes added to each element on render and in the editor. |
| `WithAlign(Align)` | Classes for `Left`, `Center`, and `Right` table cells. |
| `WithLinks(Links)` | `Schemes` (defaults to `http`, `https`, `mailto`, `tel`; relative URLs are always allowed), `SiteHosts` (hosts treated as internal), and `External` (`ExternalLinks{Target, Rel}`). `Target` is `""` or `"_blank"`; `Rel` defaults to `"noopener noreferrer nofollow"`, and `"noopener"` is always added when `Target == "_blank"`. |
| `WithImages(Images)` | `Hosts` lists allowed absolute hosts in `img src` (relative paths are always allowed; unlisted absolute or protocol-relative hosts drop the image). `Lazy` adds `loading="lazy"` and `decoding="async"`. `Lazy` defaults to `true` when `WithImages` is omitted; passing `WithImages` uses its `Lazy` field as given. |
| `WithFeatures(fs ...Feature)` | Restricts enabled markup. Defaults to every feature valid for the mode. Disabled features are stripped on save and render while preserving their text. |
| `WithHeadings(levels ...int)` | Allowed heading levels from 1 to 6 (default `1..6`). Disallowed levels map to the nearest deeper allowed level, or the deepest allowed level. |
| `WithHeadingIDs(prefix)` | Generates heading `id` attributes from heading text, prefixed with `prefix` (`[A-Za-z][A-Za-z0-9_-]*`) so author headings cannot collide with page IDs. |
| `WithRawHTML()` | Allows raw HTML inside Markdown, passed through the same sanitizer. Valid in `Markdown` mode only. |
| `WithMaxBytes(n)` | Input size limit in bytes. Defaults to `DefaultMaxBytes` (1 MiB). |
| `WithTransform(fn)` | Trusted `func(root *html.Node) error` hook run on the sanitized document tree before classes are added. Output still passes the final invariant check. |

Available `Feature` constants: `Bold`, `Italic`, `Underline`, `Strike`, `InlineCode`, `Link`, `Image`, `Heading`, `BulletList`, `OrderedList`, `Tasks`, `Quote`, `CodeBlock`, `HorizontalRule`, `Tables`, and `HardBreak`.

### Renderer methods and errors

| Method | Behavior |
| --- | --- |
| `Render(ctx, src) (crest.Component, error)` | Sanitizes, runs transforms, injects classes and link/image attributes, verifies display invariants, and returns a `crest.Component`. Its signature also matches `sight.WithMarkdown`. |
| `RenderString(src) (string, error)` | Same as `Render`, returning a `string`. |
| `Clean(src) (string, error)` | Save path. Returns canonical classless sanitized HTML in `HTML` mode, or normalized-newline valid-UTF-8 Markdown verified renderable in `Markdown` mode. |
| `Text(src) string` | Visible plain text with block boundaries as newlines and collapsed whitespace. Returns `""` if input fails to render. Suitable for excerpts, search, `Required`, and `MaxLen`. |
| `Mode() Mode` | Returns `Markdown` or `HTML`. |
| `ClientConfig() []byte` | Returns the JSON configuration read by the editor from `data-config`. |

Sentinel errors returned by `Render`, `RenderString`, and `Clean`:

- `richtext.ErrTooLarge`: input exceeds the configured byte limit.
- `richtext.ErrTooDeep`: HTML nests deeper than the parser limit.
- `richtext.ErrTooComplex`: Markdown structure exceeds safe parsing complexity bounds.

## Security and strict CSP

Every render and HTML save passes through a multi-stage pipeline:

1. Input size and (in `Markdown` mode) Goldmark GFM complexity checks.
2. HTML fragment parsing with depth limits and a pre-pass that drops dangerous elements (`script`, `style`, `svg`, `math`, `iframe`, `form`, `object`, `embed`, and similar) along with their content and normalizes legacy tags (`b` to `strong`, `i` to `em`, `s`/`strike` to `del`).
3. `bluemonday` allowlist filtering restricted to the enabled features and allowed URL schemes.
4. `golang.org/x/net/html` normalization, trusted `WithTransform` hooks (on render), and class, `rel`/`target`, `loading`/`decoding`, heading `id`, and table `align`-to-class injection.
5. A final invariant check rejecting scripts, event handler attributes, inline `style` attributes, and unsafe URLs.

The output never injects `<style>` tags or inline `style="..."` attributes, so it works under `StrictCSP()` (`style-src 'self'`) and `@alpinejs/csp`.

## Editor widget (`sight/richtext/editor`)

Attach `editor.New(r, opts...)` to any string field with `.Widget(...)`:

```go
sight.Markdown("body", sight.Get(func(p *Post) string { return p.Body })).
	Widget(editor.New(content.PostBody,
		editor.Full,
		editor.Height(editor.Large),
		editor.InlineImages(sight.Upload{
			Prefix:   "posts/images",
			MaxBytes: 5 << 20,
		}, "https://cdn.example.com/"),
	))
```

`editor.New` returns `*editor.Editor` directly and reports any configuration errors through `Err() error` when the resource is registered on a panel.

### Editor options

| Option | Behavior |
| --- | --- |
| `editor.Full` | All toolbar groups plus `Undo`/`Redo` and the Rich \| Source toggle. |
| `editor.Standard` | Default preset: headings, bold, italic, strike, inline code, bullet and ordered lists, blockquote, link, undo/redo. |
| `editor.Compact` | Bold, italic, link, and bullet/ordered lists in compact chrome for short text. |
| `editor.Toolbar(groups...)` | Custom toolbar groups built with `editor.G(tools...)`. Accepts any `richtext.Feature` plus `editor.Undo` and `editor.Redo`. |
| `editor.WithSource()` | Adds the Rich \| Source toggle to any preset or custom toolbar. |
| `editor.WithoutBaseStyles()` | Omits the editor's default content styles when your own stylesheet styles the configured classes. |
| `editor.Height(size)` | Editing area height: `editor.Small`, `editor.Medium` (default), `editor.Large`, or `editor.Auto` (grows with content). |
| `editor.InlineImages(u, mediaBase)` | Enables inline image uploads under `u` (`sight.Upload`), building image `src` values as `mediaBase + key`. |
| `editor.DeleteRemovedImages()` | Deletes previously committed inline images when a save removes them from the field. |

Every toolbar preset and custom group is filtered against the renderer's enabled features; groups that lose all tools are omitted.

```go
editor.New(r,
	editor.Toolbar(
		editor.G(richtext.Heading),
		editor.G(richtext.Bold, richtext.Italic, richtext.Link),
		editor.G(richtext.BulletList, richtext.OrderedList),
		editor.G(editor.Undo, editor.Redo),
	),
	editor.WithSource(),
)
```

### Inline image uploads

`editor.InlineImages(u, mediaBase)` reuses Sight's signed-token upload flow, magic-byte sniffing, and atomic save-transaction ledger commit (`admin_uploads`).

- Accepted formats are JPEG, PNG, WebP, and GIF only. SVG is always rejected.
- `mediaBase` is the URL prefix your app serves stored objects from, ending in `/` (for example `"/media/"` or `"https://cdn.example.com/"`). An absolute `mediaBase` host must appear in the renderer's `Images.Hosts`; relative paths are always allowed.
- When `mediaBase` is absolute, the editor reports its origin via `WidgetCSP` so `sight.CSPSources(...)` includes it under `img-src`.
- Uncommitted uploads abandoned in the editor are cleaned up by `SweepUploads`.
- Removed images stay in storage by default so revisions, other records, and caches do not break. Pass `editor.DeleteRemovedImages()` to delete committed uploads when a save drops them from the field.

## Rendering on public pages

Share the same `*richtext.Renderer` between the Sight resource and public handlers. Public code imports `github.com/fletchhq/sight/richtext` only:

```go
func (h *Handler) ShowPost(w http.ResponseWriter, r *http.Request) error {
	post, err := h.posts.BySlug(r.Context(), r.PathValue("slug"))
	if err != nil {
		return err
	}
	body, err := content.PostBody.Render(r.Context(), post.Body)
	if err != nil {
		return err
	}
	return views.PostPage(views.PostProps{
		Title: post.Title,
		Body:  body, // crest.Component
	}).Render(r.Context(), w)
}
```

Render the returned `crest.Component` directly in the Crest template:

```html
<article>
	<h1>{props.Title}</h1>
	<div>{props.Body}</div>
</article>
```

## Custom widgets (`sight.Widget`)

Attach any custom `sight.Widget` to a string field with `Field.Widget(w)`. Field values stay plain strings: the widget renders the form control, cleans submitted input before validation, renders the stored value on detail pages, and extracts plain text for index cells, `Required`, and `MaxLen`.

```go
type Widget interface {
	WidgetKind() string                                           // [a-z][a-z0-9-]*
	Assets() []Asset                                              // content-hashed panel assets
	Input(ctx context.Context, in WidgetInput) crest.Component    // form control
	Clean(ctx context.Context, raw string) (string, error)        // save-time cleanup before validation
	Display(ctx context.Context, v string) (crest.Component, error)
	Text(v string) string                                         // visible text for index, Required, MaxLen
}
```

A widget that also defines `Err() error` reports configuration errors through `panel.Register(...)`.

### Assets and form input

The panel serves each `sight.Asset` under a content-hashed path (`Base.<hash>.Ext`) and deduplicates identical assets across fields:

```go
type Asset struct {
	Base, Ext, ContentType string
	Body                   []byte
	Kind                   AssetKind // AssetScript, AssetStyle, or AssetSprite
}
```

- `AssetScript` loads after the panel script.
- `AssetStyle` loads after the panel stylesheet.
- `AssetSprite` appends SVG `<symbol>` elements to the panel icon sprite.

`Input` receives a `sight.WidgetInput` carrying `Name`, `ID`, `Value`, `Placeholder`, `LabelID`, `DescribedBy`, `ReadOnly`, `Required`, `Invalid`, `MaxLen`, and `Rows` so custom controls wire labels, help text, and validation state cleanly.

### Optional widget interfaces

Widgets can implement any combination of three optional interfaces in `sight`:

- `sight.WidgetEvents`:
  ```go
  Event(ctx context.Context, h WidgetHost, op string, data json.RawMessage) (any, error)
  ```
  Handles browser form events sent as `widget.call` with `{field, op, seq, data}`. Sight runs `Event` only if the current subject can edit that field on the form. `WidgetHost` provides `BeginUpload(ctx, contentType, size) (UploadTicket, error)` and `FinishUpload(ctx, token) (key string, err error)`.
- `sight.WidgetUploads`:
  ```go
  WidgetUpload() (u Upload, ok bool)
  UploadKeys(v string) []string
  ReleaseRemoved() bool
  ```
  Participates in the upload ledger: a save commits keys newly referenced by the field value and, when `ReleaseRemoved()` is true, releases committed keys dropped from the value.
- `sight.WidgetCSP`:
  ```go
  CSPSources() map[string][]string
  ```
  Contributes directive origins (such as `img-src`) merged into `sight.CSPSources(...)`.
