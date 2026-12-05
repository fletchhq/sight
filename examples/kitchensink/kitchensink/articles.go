package kitchensink

import (
	"context"
	_ "embed"
	"net/http"
	"strings"
	"time"

	"github.com/fletchhq/fletch/nock"
	"github.com/fletchhq/fletch/storage"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/richtext"
	"github.com/fletchhq/sight/richtext/editor"
)

var (
	Articles       = nock.T("articles")
	ArticleID      = nock.NewCol[int64]("articles", "id")
	ArticleTitle   = nock.NewCol[string]("articles", "title")
	ArticleBody    = nock.NewCol[string]("articles", "body")
	ArticleHTML    = nock.NewCol[string]("articles", "body_html")
	ArticleTeaser  = nock.NewCol[string]("articles", "teaser")
	ArticleLegal   = nock.NewCol[string]("articles", "legal")
	ArticleUpdated = nock.NewCol[time.Time]("articles", "updated_at")
)

// Article has the same content twice, once as Markdown and once as HTML, so
// both editor modes sit side by side.
type Article struct {
	ID        int64     `db:"id"`
	Title     string    `db:"title"`
	Body      string    `db:"body"`
	BodyHTML  string    `db:"body_html"`
	Teaser    string    `db:"teaser"`
	Legal     string    `db:"legal"`
	UpdatedAt time.Time `db:"updated_at"`
}

// MediaBase is where the app serves the articles' inline images; see
// MediaHandler.
const MediaBase = "/media/"

// articleImages is the prefix of the editor's uploads; MediaHandler serves
// only these.
const articleImages = "articles"

// ContentClasses are the classes the article renderers put on content, in
// the editor and on the detail page alike. content.css styles them.
var ContentClasses = richtext.Classes{
	richtext.H2: "ks-h2", richtext.H3: "ks-h3", richtext.H4: "ks-h4",
	richtext.P: "ks-p", richtext.A: "ks-link", richtext.Blockquote: "ks-quote",
	richtext.UL: "ks-list", richtext.OL: "ks-list ks-list-num", richtext.TaskList: "ks-tasks",
	richtext.Pre: "ks-pre", richtext.Code: "ks-code", richtext.Img: "ks-img", richtext.HR: "ks-rule",
	richtext.Table: "ks-table", richtext.TH: "ks-th", richtext.TD: "ks-td",
	richtext.Strong: "ks-strong", richtext.Em: "ks-em", richtext.Del: "ks-del", richtext.U: "ks-u",
}

var contentAlign = richtext.Align{Left: "ks-left", Center: "ks-center", Right: "ks-right"}

// MarkdownContent renders the articles' Markdown; the public site would
// render with the same value.
var MarkdownContent = richtext.MustNew(richtext.Markdown,
	richtext.WithClasses(withoutU(ContentClasses)), richtext.WithAlign(contentAlign), richtext.WithHeadings(2, 3, 4))

// HTMLContent renders the articles' HTML.
var HTMLContent = richtext.MustNew(richtext.HTML,
	richtext.WithClasses(ContentClasses), richtext.WithAlign(contentAlign), richtext.WithHeadings(2, 3, 4),
	richtext.WithFeatures(richtext.Bold, richtext.Italic, richtext.Underline, richtext.Strike, richtext.InlineCode, richtext.Link,
		richtext.Heading, richtext.BulletList, richtext.OrderedList, richtext.Quote, richtext.CodeBlock, richtext.HorizontalRule,
		richtext.Tables, richtext.HardBreak))

var shortContent = richtext.MustNew(richtext.Markdown, richtext.WithFeatures(richtext.Bold, richtext.Italic, richtext.Link, richtext.BulletList, richtext.OrderedList))

func withoutU(c richtext.Classes) richtext.Classes {
	out := richtext.Classes{}
	for k, v := range c {
		if k != richtext.U {
			out[k] = v
		}
	}
	return out
}

//go:embed content.css
var contentCSS []byte

// ContentCSSPath is where the app serves content.css; the panel loads it
// through Theme.Stylesheets.
const ContentCSSPath = "/kitchensink/content.css"

// ServeContentCSS serves content.css.
func ServeContentCSS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(contentCSS)
}

// MediaHandler serves the articles' images from store under MediaBase. A
// real app would serve them from a CDN or public bucket.
func MediaHandler(store storage.Store) http.Handler {
	return http.StripPrefix(MediaBase, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, err := storage.ValidateKey(r.URL.Path)
		if err != nil || !strings.HasPrefix(key, articleImages+"/") {
			http.NotFound(w, r)
			return
		}
		storage.ServeObject(w, r, store, key)
	}))
}

// ArticleResource is the articles, edited with the rich text editor in both
// modes.
func ArticleResource() *sight.Resource[Article, int64] {
	repo := sight.NockRepo[Article](Articles, ArticleID, sight.Unscoped(),
		sight.BeforeWrite(func(_ context.Context, _ any, _ *int64, ch *sight.Changes) error {
			ch.Assign(ArticleUpdated.Set(time.Now().UTC()))
			return nil
		}))
	images := sight.Upload{Prefix: articleImages, MaxBytes: 8 << 20}
	return sight.NewResource("articles", repo, sight.Labels("Article", "Articles"), sight.Icon("file-text"), sight.InGroup("Kitchen Sink"),
		sight.Kind("article"), sight.DefaultSort("updated_at", true)).
		Key(func(a *Article) int64 { return a.ID }).
		Title(func(a *Article) string { return a.Title }).
		Fields(
			sight.Text("title", sight.Get(func(a *Article) string { return a.Title })).Col(ArticleTitle).Required().Sortable().Searchable(),
			sight.Textarea("teaser", sight.Get(func(a *Article) string { return a.Teaser })).Col(ArticleTeaser).MaxLen(280).
				Placeholder("One or two lines for the list page…").Help("Compact toolbar; counts visible characters.").
				Widget(editor.New(shortContent, editor.Compact, editor.Height(editor.Small))),
			sight.Markdown("body", sight.Get(func(a *Article) string { return a.Body })).Col(ArticleBody).Required().MaxLen(20_000).HideFromIndex().
				Placeholder("Write the article…").Help("Markdown (GFM). Paste or drop images to upload them.").
				Widget(editor.New(MarkdownContent, editor.Full, editor.WithSource(), editor.InlineImages(images, MediaBase))),
			sight.Textarea("body_html", sight.Get(func(a *Article) string { return a.BodyHTML })).Col(ArticleHTML).Label("Body (HTML)").HideFromIndex().
				Help("Stored as sanitized HTML; underline is available here.").
				Widget(editor.New(HTMLContent, editor.Full, editor.WithSource(), editor.Height(editor.Large))),
			sight.Markdown("legal", sight.Get(func(a *Article) string { return a.Legal })).Col(ArticleLegal).ReadOnly().HideFromIndex().
				Widget(editor.New(MarkdownContent)),
			sight.DateTime("updated_at", sight.Get(func(a *Article) time.Time { return a.UpdatedAt })).Label("Updated").ExceptOnForms().Sortable(),
		)
}

const seedArticle = `## Intake and escalation

Orders placed before **2 pm** join the batch window and are picked the same day, per the [fulfilment SLA](https://example.com/sla).

- [x] Confirm the address
- [ ] Print the label
- [ ] Hand off to the courier

> Cold-chain items must leave the dock within 90 minutes of picking.

| Lane | Items | SLA |
| :-- | :-: | --: |
| A | Chilled | 90 min |
| B | Ambient | 4 h |

` + "```go\nfunc ship(o Order) error { return o.Validate() }\n```"

const seedArticleHTML = `<h2>Returns</h2><p>Returns are <u>free</u> within <strong>30 days</strong>; see the <a href="https://example.com/returns">returns page</a>.</p>` +
	`<ol><li><p>Open a ticket</p></li><li><p>Print the label</p></li></ol>` +
	`<table><thead><tr><th align="left">Region</th><th align="right">Days</th></tr></thead><tbody><tr><td align="left">EU</td><td align="right">30</td></tr></tbody></table>`

func seedArticles(exec func(nock.Query) error, now time.Time) error {
	for _, a := range []Article{
		{Title: "Fulfilment handbook", Teaser: "How orders move from the dock to the courier.", Body: seedArticle, BodyHTML: seedArticleHTML,
			Legal: "Reviewed by **legal** on 2026-11-30. Changes need sign-off."},
		{Title: "Empty draft"},
	} {
		if err := exec(nock.Insert(Articles).Values(ArticleTitle.Set(a.Title), ArticleTeaser.Set(a.Teaser), ArticleBody.Set(a.Body),
			ArticleHTML.Set(a.BodyHTML), ArticleLegal.Set(a.Legal), ArticleUpdated.Set(now))); err != nil {
			return err
		}
	}
	return nil
}
