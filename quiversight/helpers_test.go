package quiversight_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fletchhq/fletch/audit"
	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/quiversight"
	"github.com/fletchhq/sight/sighttest"
)

type mailJob struct {
	To   string `json:"to"`
	Body string `json:"body"`
}

func (mailJob) Kind() string { return "mail.send" }

type reportJob struct{ Name string }

func (reportJob) Kind() string { return "report.build" }

type syncJob struct{ Account int }

func (syncJob) Kind() string { return "invoice.sync" }

type hookJob struct{ URL string }

func (hookJob) Kind() string { return "webhook.deliver" }

const hookError = `POST https://hooks.example.com: 502 <img src=x onerror=alert(1)>`

// seeded names the job in each state the seed stored.
type seeded struct {
	pending, running, completed, failed, cancelled string
}

// seed stores one job in every state, on queues mail, default, and
// billing, with no worker, so the states stay put.
func seed(t *testing.T) (quiver.Queue, seeded) {
	t.Helper()
	ctx := context.Background()
	d := quiver.NewMemoryDriver()
	q := quiver.New(d)
	m := q.(quiver.Manager)
	enqueue := func(item quiver.EnqueueItem) string {
		ids, err := q.EnqueueRaw(ctx, item)
		if err != nil {
			t.Fatal(err)
		}
		return ids[0]
	}
	claim := func(kind string) *quiver.RawJob {
		now := time.Now()
		j, err := d.Claim(ctx, quiver.ClaimRequest{Kinds: []string{kind}, Now: now, LeaseUntil: now.Add(24 * time.Hour)})
		if err != nil || j == nil {
			t.Fatalf("claim %s: %v %v", kind, j, err)
		}
		return j
	}
	var s seeded
	s.pending = enqueue(quiver.NewEnqueueItem(mailJob{To: "ada@example.com", Body: "</pre><script>alert(1)</script>"},
		quiver.OnQueue("mail"), quiver.Tags("welcome"), quiver.Meta("tenant", "acme")))
	s.running = enqueue(quiver.NewEnqueueItem(reportJob{Name: "monthly"}))
	claim("report.build")
	s.completed = enqueue(quiver.NewEnqueueItem(syncJob{Account: 7}, quiver.OnQueue("billing")))
	if err := d.Ack(ctx, claim("invoice.sync"), time.Now()); err != nil {
		t.Fatal(err)
	}
	s.failed = enqueue(quiver.NewEnqueueItem(hookJob{URL: "https://hooks.example.com"}, quiver.OnQueue("billing"), quiver.MaxAttempts(3)))
	if err := d.Bury(ctx, claim("webhook.deliver"), time.Now(), hookError); err != nil {
		t.Fatal(err)
	}
	s.cancelled = enqueue(quiver.NewEnqueueItem(mailJob{To: "bob@example.com"}, quiver.OnQueue("mail")))
	if err := m.Cancel(ctx, s.cancelled); err != nil {
		t.Fatal(err)
	}
	if err := quiver.Schedule(q, "nightly-digest", quiver.Interval(24*time.Hour), func() mailJob { return mailJob{To: "team@example.com"} }); err != nil {
		t.Fatal(err)
	}
	return q, s
}

var roles = []rbac.Role{
	{Name: "admin", Permissions: []rbac.Permission{"*"}},
	{Name: "operator", Permissions: []rbac.Permission{"admin:access", quiversight.DefaultViewPermission, quiversight.DefaultManagePermission}},
	{Name: "watcher", Permissions: []rbac.Permission{"admin:access", quiversight.DefaultViewPermission}},
	{Name: "clerk", Permissions: []rbac.Permission{"admin:access"}},
}

// people resolves subjects from a table a test may change, so a role
// change applies to the next Live event.
type people struct {
	mu    sync.Mutex
	roles map[string]string
}

func (p *people) set(user, role string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.roles[user] = role
}

func (p *people) subject(_ context.Context, user string) (rbac.Subject, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r, ok := p.roles[user]; ok {
		return rbac.Subject{ID: user, Roles: []string{r}}, nil
	}
	return rbac.Subject{ID: user}, nil
}

type env struct {
	c      *sighttest.Client
	rec    *audit.MemoryRecorder
	people *people
}

// newPanel serves a panel with the plugin. The panel records to its own
// audit trail unless the plugin has WithAudit.
func newPanel(t *testing.T, plugin sight.Plugin, panelAudit bool) env {
	t.Helper()
	pol, err := rbac.NewPolicy(roles...)
	if err != nil {
		t.Fatal(err)
	}
	ppl := &people{roles: map[string]string{"ada": "admin", "otto": "operator", "wes": "watcher", "clara": "clerk"}}
	rec := &audit.MemoryRecorder{}
	opts := []sight.PanelOption{
		sight.WithAuth(sighttest.Auth()),
		sight.WithSubject(ppl.subject),
		sight.WithSubjectTTL(0),
		sight.WithPolicy(pol),
		sight.WithCSRFSecret([]byte("quiver-test-csrf-secret-0123456789abcdef")),
		sight.WithPlugins(plugin),
	}
	if panelAudit {
		opts = append(opts, sight.WithAudit(rec))
	}
	panel := sight.New("admin", opts...)
	mux := http.NewServeMux()
	if err := sight.Mount(mux, panel); err != nil {
		t.Fatal(err)
	}
	mux.Handle(quiversight.StylesheetPath, quiversight.StylesheetHandler())
	return env{c: sighttest.New(t, mux), rec: rec, people: ppl}
}

func wantStatus(t *testing.T, res *sighttest.Response, code int) {
	t.Helper()
	if res.Status != code {
		t.Fatalf("status %d, want %d\n%s", res.Status, code, res.Body)
	}
}

// button returns the Live click handler of the button with data-op op
// whose data-<attr> is val ("" matches a button with no such attribute).
func button(t *testing.T, html, op, attr, val string) string {
	t.Helper()
	pat := `data-op="` + regexp.QuoteMeta(op) + `"`
	if attr != "" {
		pat += `[^>]*data-` + attr + `="` + regexp.QuoteMeta(val) + `"`
	}
	m := regexp.MustCompile(pat + `[^>]*data-f-click="([^"]+)"`).FindStringSubmatch(html)
	if m == nil {
		t.Fatalf("no %s button for %s=%q", op, attr, val)
	}
	return m[1]
}

func hasButton(html, op string) bool { return strings.Contains(html, `data-op="`+op+`"`) }

func toastOf(f sighttest.Frame) string { return string(f.Events["admin:toast"]) }

func job(t *testing.T, q quiver.Queue, id string) *quiver.RawJob {
	t.Helper()
	j, err := q.(quiver.Manager).Job(context.Background(), id)
	if err != nil {
		t.Fatalf("job %s: %v", id, err)
	}
	return j
}

// lastEvent returns the last recorded event with action.
func lastEvent(t *testing.T, rec *audit.MemoryRecorder, action string) audit.Event {
	t.Helper()
	evs := rec.Events()
	for i := len(evs) - 1; i >= 0; i-- {
		if evs[i].Action == action {
			return evs[i]
		}
	}
	t.Fatalf("no %s event in %+v", action, evs)
	return audit.Event{}
}
