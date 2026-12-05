package richtext_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fletchhq/sight/richtext"
	"golang.org/x/net/html"
)

func TestNewRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name string
		mode richtext.Mode
		opts []richtext.Option
		want []string
	}{
		{"zero mode", 0, nil, []string{"invalid mode"}},
		{"unknown element", richtext.HTML, []richtext.Option{richtext.WithClasses(richtext.Classes{"div": "x"})}, []string{`unknown element "div"`}},
		{"quote in class", richtext.HTML, []richtext.Option{richtext.WithClasses(richtext.Classes{richtext.P: `a"b`})}, []string{`invalid class token "a\"b"`}},
		{"angle bracket in class", richtext.HTML, []richtext.Option{richtext.WithClasses(richtext.Classes{richtext.P: "x<y"})}, []string{"invalid class token"}},
		{"backtick in class", richtext.HTML, []richtext.Option{richtext.WithClasses(richtext.Classes{richtext.P: "a`b"})}, []string{"invalid class token"}},
		{"control char in class", richtext.HTML, []richtext.Option{richtext.WithClasses(richtext.Classes{richtext.P: "a\x01"})}, []string{"invalid class token"}},
		{"underline in markdown", richtext.Markdown, []richtext.Option{richtext.WithFeatures(richtext.Bold, richtext.Underline)}, []string{"underline has no Markdown syntax"}},
		{"unknown feature", richtext.HTML, []richtext.Option{richtext.WithFeatures("blink")}, []string{`unknown feature "blink"`}},
		{"raw html in html mode", richtext.HTML, []richtext.Option{richtext.WithRawHTML()}, []string{"WithRawHTML applies to Markdown mode only"}},
		{"javascript scheme", richtext.HTML, []richtext.Option{richtext.WithLinks(richtext.Links{Schemes: []string{"https", "JavaScript"}})}, []string{`link scheme "javascript" is not allowed`}},
		{"data, vbscript, and file schemes", richtext.HTML, []richtext.Option{richtext.WithLinks(richtext.Links{Schemes: []string{"data", "vbscript", "file:"}})}, []string{`"data"`, `"vbscript"`, `"file"`}},
		{"malformed scheme", richtext.HTML, []richtext.Option{richtext.WithLinks(richtext.Links{Schemes: []string{"ht tp"}})}, []string{`invalid link scheme "ht tp"`}},
		{"image host with scheme", richtext.HTML, []richtext.Option{richtext.WithImages(richtext.Images{Hosts: []string{"https://cdn.example.com"}})}, []string{"must be a bare host"}},
		{"image host with path", richtext.HTML, []richtext.Option{richtext.WithImages(richtext.Images{Hosts: []string{"cdn.example.com/x"}})}, []string{"must be a bare host"}},
		{"site host wildcard", richtext.HTML, []richtext.Option{richtext.WithLinks(richtext.Links{SiteHosts: []string{"*.example.com"}})}, []string{"must be a bare host"}},
		{"bad target", richtext.HTML, []richtext.Option{richtext.WithLinks(richtext.Links{External: richtext.ExternalLinks{Target: "_top"}})}, []string{`Target must be "" or "_blank"`}},
		{"bad rel", richtext.HTML, []richtext.Option{richtext.WithLinks(richtext.Links{External: richtext.ExternalLinks{Rel: `x" onmouseover="y`}})}, []string{"invalid rel token"}},
		{"partial align with tables", richtext.HTML, []richtext.Option{richtext.WithAlign(richtext.Align{Left: "l"})}, []string{"Align must set Left, Center, and Right"}},
		{"heading level 0 and 7", richtext.HTML, []richtext.Option{richtext.WithHeadings(0, 2, 7)}, []string{"heading level 0", "heading level 7"}},
		{"no heading levels", richtext.HTML, []richtext.Option{richtext.WithHeadings()}, []string{"at least one level"}},
		{"bad heading id prefix", richtext.HTML, []richtext.Option{richtext.WithHeadingIDs("1x")}, []string{"heading id prefix"}},
		{"empty heading id prefix", richtext.HTML, []richtext.Option{richtext.WithHeadingIDs("")}, []string{"heading id prefix"}},
		{"zero max bytes", richtext.HTML, []richtext.Option{richtext.WithMaxBytes(0)}, []string{"WithMaxBytes must be positive"}},
		{"nil transform", richtext.HTML, []richtext.Option{richtext.WithTransform(nil)}, []string{"WithTransform #1 is nil"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := richtext.New(tt.mode, tt.opts...)
			if err == nil {
				t.Fatalf("New = %v, want error", r)
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not mention %q", err, w)
				}
			}
		})
	}
}

func TestNewJoinsAllErrors(t *testing.T) {
	_, err := richtext.New(richtext.Markdown,
		richtext.WithClasses(richtext.Classes{"div": "x", richtext.P: "a>b"}),
		richtext.WithFeatures(richtext.Underline, richtext.Tables),
		richtext.WithRawHTML(),
		richtext.WithAlign(richtext.Align{Center: "c"}),
	)
	if err == nil {
		t.Fatal("New succeeded")
	}
	for _, w := range []string{"unknown element", "invalid class token", "underline", "Align must set"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("joined error %q lacks %q", err, w)
		}
	}
}

func TestNewAcceptsValidConfig(t *testing.T) {
	r, err := richtext.New(richtext.HTML,
		richtext.WithClasses(richtext.Classes{
			richtext.H2: "  md:text-[1.1rem]   font-semibold ", richtext.P: "", richtext.TaskCheckbox: "accent-[#f0f]",
		}),
		richtext.WithAlign(richtext.Align{Left: "text-left", Center: "text-center", Right: "text-right"}),
		richtext.WithLinks(richtext.Links{Schemes: []string{"HTTPS", "mailto:"}, SiteHosts: []string{"Example.com", "localhost:8080"}}),
		richtext.WithImages(richtext.Images{Hosts: []string{"cdn.example.com"}}),
		richtext.WithHeadings(4, 2, 2),
		richtext.WithHeadingIDs("doc-"),
		richtext.WithMaxBytes(10),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Links().Schemes; strings.Join(got, ",") != "https,mailto" {
		t.Errorf("schemes = %v", got)
	}
	if got := r.Links().SiteHosts; strings.Join(got, ",") != "example.com,localhost:8080" {
		t.Errorf("site hosts = %v", got)
	}
	if got := r.Headings(); len(got) != 2 || got[0] != 2 || got[1] != 4 {
		t.Errorf("headings = %v", got)
	}
	if r.Images().Lazy {
		t.Error("WithImages with Lazy false still lazy")
	}
	if r.MaxBytes() != 10 || r.Mode() != richtext.HTML || !r.Has(richtext.Underline) {
		t.Errorf("getters: max %d mode %v underline %v", r.MaxBytes(), r.Mode(), r.Has(richtext.Underline))
	}
}

func TestMustNewPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("MustNew did not panic")
		}
	}()
	richtext.MustNew(richtext.HTML, richtext.WithRawHTML())
}

func TestDefaults(t *testing.T) {
	md := richtext.MustNew(richtext.Markdown)
	if md.Has(richtext.Underline) {
		t.Error("Markdown enables underline by default")
	}
	if !richtext.MustNew(richtext.HTML).Has(richtext.Underline) {
		t.Error("HTML lacks underline by default")
	}
	if !md.Images().Lazy {
		t.Error("images are not lazy by default")
	}
	if got := md.Links().External.Rel; got != "noopener noreferrer nofollow" {
		t.Errorf("default rel = %q", got)
	}
	if md.MaxBytes() != richtext.DefaultMaxBytes {
		t.Errorf("max bytes = %d", md.MaxBytes())
	}
}

func TestBlankTargetForcesNoopener(t *testing.T) {
	r := richtext.MustNew(richtext.HTML, richtext.WithLinks(richtext.Links{External: richtext.ExternalLinks{Target: "_blank", Rel: "nofollow"}}))
	if got := r.Links().External.Rel; got != "noopener nofollow" {
		t.Errorf("rel = %q, want noopener added", got)
	}
}

func TestClientConfig(t *testing.T) {
	r := richtext.MustNew(richtext.Markdown,
		richtext.WithClasses(richtext.Classes{richtext.H2: "post-h2", richtext.PreCode: "post-code"}),
		richtext.WithAlign(richtext.Align{Left: "ta-l", Center: "ta-c", Right: "ta-r"}),
		richtext.WithFeatures(richtext.Bold, richtext.Italic, richtext.Heading, richtext.Tables),
		richtext.WithHeadings(2, 3),
		richtext.WithLinks(richtext.Links{SiteHosts: []string{"example.com"}, External: richtext.ExternalLinks{Target: "_blank"}}),
	)
	var got map[string]any
	if err := json.Unmarshal(r.ClientConfig(), &got); err != nil {
		t.Fatal(err)
	}
	want := `{"align":{"center":"ta-c","left":"ta-l","right":"ta-r"},"classes":{"h2":"post-h2","pre\u003ecode":"post-code"},` +
		`"features":["bold","italic","heading","table"],"headings":[2,3],"images":{"hosts":[],"lazy":true},` +
		`"links":{"rel":"noopener noreferrer nofollow","schemes":["http","https","mailto","tel"],"siteHosts":["example.com"],"target":"_blank"},` +
		`"maxBytes":1048576,"mode":"markdown"}`
	b, _ := json.Marshal(got)
	if string(b) != want {
		t.Errorf("ClientConfig =\n%s\nwant\n%s", b, want)
	}
	c := r.ClientConfig()
	c[0] = 'X'
	if r.ClientConfig()[0] != '{' {
		t.Error("ClientConfig returns shared bytes")
	}
}

func TestTransformErrorStopsRender(t *testing.T) {
	r := richtext.MustNew(richtext.HTML, richtext.WithTransform(func(*html.Node) error { return errTest }))
	if _, err := r.RenderString("<p>x</p>"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

type testError string

func (e testError) Error() string { return string(e) }

const errTest = testError("boom")
