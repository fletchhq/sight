package editor_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/storage"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/richtext"
	"github.com/fletchhq/sight/richtext/editor"
	"github.com/fletchhq/sight/sighttest"
)

type post struct {
	ID               int64
	Title, Body, Raw string
}

// posts is an in-memory repository of one post.
type posts struct {
	mu   sync.Mutex
	rows map[int64]post
}

func (r *posts) List(_ context.Context, q sight.ListQuery) (sight.Page[post], error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []post
	for _, p := range r.rows {
		out = append(out, p)
	}
	return sight.NewPage(out, q, int64(len(out))), nil
}

func (r *posts) Find(_ context.Context, id int64) (post, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.rows[id]
	if !ok {
		return post{}, sight.ErrNotFound
	}
	return p, nil
}

func (r *posts) Create(context.Context, sight.Changes) (int64, error) { return 0, sight.ErrNotFound }
func (r *posts) Delete(context.Context, int64) error                  { return sight.ErrNotFound }

func (r *posts) Update(_ context.Context, id int64, ch sight.Changes) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.rows[id]
	if v, ok, _ := sight.Change[string](ch, "body"); ok {
		p.Body = v
	}
	if v, ok, _ := sight.Change[string](ch, "raw"); ok {
		p.Raw = v
	}
	r.rows[id] = p
	return nil
}

func (r *posts) get(id int64) post {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rows[id]
}

var uploadKey = []byte("0123456789abcdef0123456789abcdef")

type env struct {
	c     *sighttest.Client
	repo  *posts
	files storage.Store
}

// newEnv serves a posts resource: body is a Markdown editor with inline
// images, raw an HTML editor with images on a second prefix, and title a
// read-only Markdown editor. "editor" may edit everything; "author" may
// not edit raw.
func newEnv(t *testing.T) *env {
	t.Helper()
	pol, err := rbac.NewPolicy(
		rbac.Role{Name: "editor", Permissions: []rbac.Permission{"*"}},
		rbac.Role{Name: "author", Permissions: []rbac.Permission{"admin:access", "post:list", "post:view", "post:update"}},
	)
	if err != nil {
		t.Fatal(err)
	}
	md := richtext.MustNew(richtext.Markdown)
	html := richtext.MustNew(richtext.HTML)
	e := &env{repo: &posts{rows: map[int64]post{1: {ID: 1, Title: "**Hello**", Body: "First"}}}, files: storage.Memory()}
	p := sight.New("admin",
		sight.WithAuth(sighttest.Auth()),
		sight.WithSubject(sighttest.Subjects(map[string]rbac.Subject{"ed": {Roles: []string{"editor"}}, "au": {Roles: []string{"author"}}})),
		sight.WithSubjectTTL(0),
		sight.WithPolicy(pol),
		sight.WithCSRFSecret([]byte("editor-test-csrf-secret-0123456789abcdef")),
		sight.WithStorage(e.files),
		sight.WithUploadKey(uploadKey),
	)
	err = p.Register(sight.NewResource("posts", e.repo, sight.Labels("Post", "Posts")).
		Key(func(p *post) int64 { return p.ID }).
		Title(func(p *post) string { return "Post" }).
		Fields(
			sight.Markdown("title", sight.Get(func(p *post) string { return p.Title })).ReadOnly().Widget(editor.New(md)),
			sight.Markdown("body", sight.Get(func(p *post) string { return p.Body })).Required().
				Widget(editor.New(md, editor.Full, editor.InlineImages(sight.Upload{Prefix: "posts", MaxBytes: 4096}, "/media/"))),
			sight.Textarea("raw", sight.Get(func(p *post) string { return p.Raw })).CanEdit("post:raw").
				Widget(editor.New(html, editor.Full, editor.InlineImages(sight.Upload{Prefix: "raw", MaxBytes: 4096}, "/media/"))),
		))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, rt := range p.Routes() {
		mux.Handle(rt.Prefix, rt.Handler)
	}
	e.c = sighttest.New(t, mux)
	return e
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type reply struct {
	Result json.RawMessage
	Error  string
}

// call sends widget.call and returns the admin:widget reply; refused is
// true when the event failed instead.
func call(t *testing.T, l *sighttest.Live, field, op string, data any) (r reply, refused bool) {
	t.Helper()
	f := l.Push("widget.call", map[string]any{"field": field, "op": op, "seq": 1, "data": data})
	if f.Err != nil {
		return r, true
	}
	if err := json.Unmarshal(f.Events["admin:widget"], &r); err != nil {
		t.Fatalf("no admin:widget reply: %s", f.Raw)
	}
	return r, false
}

func begin(t *testing.T, l *sighttest.Live, field, typ string, size int) sight.UploadTicket {
	t.Helper()
	r, refused := call(t, l, field, "image.begin", map[string]any{"type": typ, "size": size})
	var tk sight.UploadTicket
	if refused || r.Error != "" || json.Unmarshal(r.Result, &tk) != nil {
		t.Fatalf("image.begin %s: refused=%v %+v", typ, refused, r)
	}
	return tk
}

func TestImageUploadRoundTrip(t *testing.T) {
	e := newEnv(t)
	l := e.c.As("ed").Live("/admin/posts/1/edit")
	img := pngBytes(t)
	tk := begin(t, l, "body", "image/png", len(img))
	if res := l.Put(tk.URL, "image/png", img); res.Status != http.StatusNoContent {
		t.Fatalf("PUT = %d", res.Status)
	}
	r, _ := call(t, l, "body", "image.done", map[string]string{"token": tk.Token})
	var out struct{ Src string }
	if r.Error != "" || json.Unmarshal(r.Result, &out) != nil || !strings.HasPrefix(out.Src, "/media/posts/") {
		t.Fatalf("image.done = %+v", r)
	}
	if f := l.Push("form.save", map[string]any{"body": "Pic ![dock](" + out.Src + ")"}); f.Redirect == "" {
		t.Fatalf("save: %.500s", f.Raw)
	}
	if got := e.repo.get(1).Body; got != "Pic ![dock]("+out.Src+")" {
		t.Fatalf("stored body = %q", got)
	}
	detail := e.c.As("ed").Get("/admin/posts/1").Body
	if !strings.Contains(detail, `<img alt="dock" src="`+out.Src+`" loading="lazy" decoding="async"/>`) {
		t.Fatalf("the detail page does not render the image:\n%.3000s", detail)
	}
}

func TestMaliciousHTMLIsStoredAsCleanIR(t *testing.T) {
	e := newEnv(t)
	l := e.c.As("ed").Live("/admin/posts/1/edit")
	payload := `<h2 onmouseover="steal()">T</h2><p style="x" class="y">a<a href="javascript:alert(1)">b</a><svg><script>alert(1)</script></svg><iframe src="https://evil.example"></iframe></p>`
	if f := l.Push("form.save", map[string]any{"body": "x", "raw": payload}); f.Redirect == "" {
		t.Fatalf("save: %.500s", f.Raw)
	}
	if got := e.repo.get(1).Raw; got != `<h2>T</h2><p>ab</p>` {
		t.Fatalf("stored raw = %q", got)
	}
}

// TestUploadNegatives covers RFC 5.4 #8: every refusal of an inline image.
func TestUploadNegatives(t *testing.T) {
	e := newEnv(t)
	ed := e.c.As("ed").Live("/admin/posts/1/edit")
	img := pngBytes(t)

	for _, tc := range []struct {
		name, typ string
		size      int
		want      string
	}{
		{"wrong type", "text/plain", 10, "Upload a JPEG, PNG, WebP, or GIF image."},
		{"svg", "image/svg+xml", 10, "Upload a JPEG, PNG, WebP, or GIF image."},
		{"oversize", "image/png", 4097, "must be at most 4 KB"},
	} {
		if r, refused := call(t, ed, "body", "image.begin", map[string]any{"type": tc.typ, "size": tc.size}); refused || r.Error != tc.want {
			t.Errorf("%s: refused=%v error=%q, want %q", tc.name, refused, r.Error, tc.want)
		}
	}

	t.Run("mismatched sniff", func(t *testing.T) {
		tk := begin(t, ed, "body", "image/png", 11)
		if res := ed.Put(tk.URL, "image/png", []byte("hello world")); res.Status != http.StatusUnsupportedMediaType {
			t.Fatalf("PUT of text as PNG = %d, want 415", res.Status)
		}
		tk = begin(t, ed, "body", "image/png", 11)
		key := claims(t, tk.Token)["k"].(string)
		if err := e.files.Put(context.Background(), key, strings.NewReader("hello world")); err != nil {
			t.Fatal(err)
		}
		if r, _ := call(t, ed, "body", "image.done", map[string]string{"token": tk.Token}); !strings.Contains(r.Error, "do not match") {
			t.Fatalf("image.done of a mismatched object = %+v", r)
		}
		if _, err := e.files.Stat(context.Background(), key); err == nil {
			t.Fatal("the mismatched object was not deleted")
		}
	})

	tk := begin(t, ed, "body", "image/png", len(img))
	if res := ed.Put(tk.URL, "image/png", img); res.Status != http.StatusNoContent {
		t.Fatalf("PUT = %d", res.Status)
	}
	au := e.c.As("au").Live("/admin/posts/1/edit")
	t.Run("another subject's token", func(t *testing.T) {
		if r, refused := call(t, au, "body", "image.done", map[string]string{"token": tk.Token}); !refused && r.Error == "" {
			t.Fatalf("another subject finished ed's upload: %+v", r)
		}
	})
	t.Run("token for another field", func(t *testing.T) {
		if r, refused := call(t, ed, "raw", "image.done", map[string]string{"token": tk.Token}); !refused && r.Error == "" {
			t.Fatalf("a body token finished on raw: %+v", r)
		}
	})
	t.Run("expired token", func(t *testing.T) {
		c := claims(t, tk.Token)
		c["e"] = time.Now().Add(-time.Minute).Unix()
		if r, refused := call(t, ed, "body", "image.done", map[string]string{"token": sign(t, c)}); !refused && r.Error == "" {
			t.Fatalf("an expired token finished: %+v", r)
		}
		c["e"] = time.Now().Add(time.Minute).Unix()
		if r, _ := call(t, ed, "body", "image.done", map[string]string{"token": sign(t, c)}); r.Error != "" {
			t.Fatalf("the forged control token was refused, so the expiry test proves nothing: %+v", r)
		}
	})
	t.Run("read-only field", func(t *testing.T) {
		if _, refused := call(t, ed, "title", "image.begin", map[string]any{"type": "image/png", "size": 10}); !refused {
			t.Fatal("widget.call on a read-only field was not refused")
		}
		if _, refused := call(t, au, "raw", "image.begin", map[string]any{"type": "image/png", "size": 10}); !refused {
			t.Fatal("widget.call on a field the subject may not edit was not refused")
		}
	})
	t.Run("foreign src host", func(t *testing.T) {
		if f := ed.Push("form.save", map[string]any{"body": "x ![a](https://evil.example/media/posts/2026/12/aa.png)"}); f.Redirect == "" {
			t.Fatalf("save: %.300s", f.Raw)
		}
		if detail := e.c.As("ed").Get("/admin/posts/1").Body; strings.Contains(detail, "evil.example") {
			t.Fatal("an image from a foreign host was rendered")
		}
	})
}

func claims(t *testing.T, tok string) map[string]any {
	t.Helper()
	payload, _, _ := strings.Cut(tok, ".")
	b, err := base64.RawURLEncoding.DecodeString(payload)
	var c map[string]any
	if err != nil || json.Unmarshal(b, &c) != nil {
		t.Fatalf("token payload: %v", err)
	}
	return c
}

// sign signs claims as the panel does with uploadKey.
func sign(t *testing.T, c map[string]any) string {
	t.Helper()
	b, _ := json.Marshal(c)
	payload := base64.RawURLEncoding.EncodeToString(b)
	mac := hmac.New(sha256.New, uploadKey)
	mac.Write([]byte(payload))
	return payload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func TestEditPageLoadsTheWidget(t *testing.T) {
	e := newEnv(t)
	page := e.c.As("ed").Get("/admin/posts/1/edit").Body
	for _, want := range []string{"/admin/_assets/sight-richtext.", `id="i-rt-bold"`, `x-data="sightRichText" data-field="body"`, `rte rte-h-md rte-ro`} {
		if !strings.Contains(page, want) {
			t.Errorf("the edit page lacks %s", want)
		}
	}
	if n := strings.Count(page, `<script src="/admin/_assets/sight-richtext.`); n != 1 {
		t.Errorf("the editor script is loaded %d times, want 1", n)
	}
}
