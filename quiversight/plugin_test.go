package quiversight_test

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/fletchhq/fletch/audit"
	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight"
	"github.com/fletchhq/sight/quiversight"
)

const (
	jobsPath   = "/admin/pages/quiver-jobs"
	queuesPath = "/admin/pages/quiver-queues"
	jobPath    = "/admin/pages/quiver-job?id="
)

func TestPluginRegistersPagesAndPermissions(t *testing.T) {
	q, _ := seed(t)
	pl := quiversight.Plugin(q.(quiver.Manager))
	if pl.PluginID() != "quiver" {
		t.Fatalf("PluginID() = %q", pl.PluginID())
	}
	panel := sight.New("admin", sight.WithPlugins(pl))
	if !slices.Equal(panel.Plugins(), []string{"quiver"}) {
		t.Fatalf("Plugins() = %v", panel.Plugins())
	}
	if !slices.Contains(panel.Permissions(), quiversight.DefaultViewPermission) {
		t.Errorf("Permissions() lacks %s", quiversight.DefaultViewPermission)
	}
}

func TestPagesRenderStrictAndEscaped(t *testing.T) {
	q, s := seed(t)
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager)), true)
	for _, tc := range []struct {
		path string
		want []string
	}{
		{"/admin", []string{"Running jobs", "Pending jobs", "Failed jobs", "Completed jobs", `href="/admin/pages/quiver-jobs?state=failed"`}},
		{jobsPath, []string{"mail.send", "report.build", "invoice.sync", "webhook.deliver", `class="lens active"`, "502 &lt;img src=x onerror=alert(1)&gt;", "1/3"}},
		{jobPath + s.pending, []string{s.pending, "&lt;/pre&gt;&lt;script&gt;alert(1)&lt;/script&gt;", "ada@example.com", "welcome", "tenant", "acme"}},
		{jobPath + s.failed, []string{"502 &lt;img src=x onerror=alert(1)&gt;", "Error"}},
		{queuesPath, []string{"mail", "billing", "default", "Active", "nightly-digest", "interval:24h0m0s", "mail.send"}},
	} {
		res := e.c.As("ada").Get(tc.path)
		wantStatus(t, res, http.StatusOK)
		for _, w := range tc.want {
			if !strings.Contains(res.Body, w) {
				t.Errorf("%s lacks %q", tc.path, w)
			}
		}
		for _, bad := range []string{` style="`, "<script>alert(1)", "<img src=x", "could not load", "unsafe-eval", " onclick="} {
			if strings.Contains(res.Body, bad) {
				t.Errorf("%s has %q", tc.path, bad)
			}
		}
		if !strings.Contains(res.Body, `href="`+quiversight.StylesheetPath+`"`) {
			t.Errorf("%s does not load the stylesheet", tc.path)
		}
		csp := res.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "style-src 'self'") || strings.Contains(csp, "unsafe-") {
			t.Errorf("%s CSP = %q", tc.path, csp)
		}
	}
	css := e.c.Get(quiversight.StylesheetPath)
	wantStatus(t, css, http.StatusOK)
	if !strings.HasPrefix(css.Header.Get("Content-Type"), "text/css") || !strings.Contains(css.Body, "var(--admin-") {
		t.Errorf("stylesheet = %q %q", css.Header.Get("Content-Type"), css.Body[:min(80, len(css.Body))])
	}
}

func TestFiltersAndCounts(t *testing.T) {
	q, s := seed(t)
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager)), true)
	c := e.c.As("wes")
	all := c.Get(jobsPath).Body
	for _, w := range []string{`>All<span class="count mono">5</span>`, `>Failed<span class="count mono">1</span>`, `>Running<span class="count mono">1</span>`} {
		if !strings.Contains(stripMarkers(all), w) {
			t.Errorf("the jobs page lacks the lens %q", w)
		}
	}
	failed := c.Get(jobsPath + "?state=failed").Body
	if !strings.Contains(failed, s.failed) || strings.Contains(failed, s.pending) {
		t.Error("the failed lens lists jobs in other states")
	}
	mail := stripMarkers(c.Get(jobsPath + "?queue=mail").Body)
	if !strings.Contains(mail, s.pending) || !strings.Contains(mail, s.cancelled) || strings.Contains(mail, s.failed) {
		t.Error("the mail queue filter lists other queues")
	}
	if !strings.Contains(mail, `>All<span class="count mono">2</span>`) {
		t.Error("the lens counts do not follow the queue filter")
	}
	kind := c.Get(jobsPath + "?" + url.Values{"kind": {"report.build"}}.Encode()).Body
	if !strings.Contains(kind, s.running) || strings.Contains(kind, s.pending) {
		t.Error("the kind filter lists other kinds")
	}
	limited := newPanel(t, quiversight.Plugin(q.(quiver.Manager), quiversight.WithLimit(2)), true).c.As("wes").Get(jobsPath).Body
	if n := strings.Count(limited, `class="quiver-id mono"`); n != 2 {
		t.Errorf("WithLimit(2) listed %d jobs", n)
	}
	if !strings.Contains(limited, "Showing the newest 2.") {
		t.Error("a capped list does not say so")
	}
}

// stripMarkers drops the comment markers Live puts around dynamic text.
func stripMarkers(html string) string {
	var b strings.Builder
	for {
		i := strings.Index(html, "<!--")
		if i < 0 {
			b.WriteString(html)
			return b.String()
		}
		b.WriteString(html[:i])
		j := strings.Index(html[i:], "-->")
		if j < 0 {
			return b.String()
		}
		html = html[i+j+3:]
	}
}

func TestViewOnlyHidesControlsAndDeniedIsForbidden(t *testing.T) {
	q, s := seed(t)
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager)), true)
	for _, p := range []string{jobsPath, jobsPath + "?state=failed", jobPath + s.failed, jobPath + s.pending, queuesPath} {
		res := e.c.As("wes").Get(p)
		wantStatus(t, res, http.StatusOK)
		for _, op := range []string{"retry", "cancel", "delete", "purge", "pause", "resume", "run"} {
			if hasButton(res.Body, op) {
				t.Errorf("a viewer is offered %s on %s", op, p)
			}
		}
		res = e.c.As("otto").Get(p)
		wantStatus(t, res, http.StatusOK)
		if !hasButton(res.Body, "delete") && !hasButton(res.Body, "pause") {
			t.Errorf("a manager is offered no change on %s", p)
		}
		wantStatus(t, e.c.As("clara").Get(p), http.StatusForbidden)
	}
	home := e.c.As("clara").Get("/admin").Body
	if strings.Contains(home, "Running jobs") || strings.Contains(home, "/admin/pages/quiver-jobs") {
		t.Error("a subject without quiver:view sees the widgets or the pages")
	}
	wantStatus(t, e.c.Get(jobsPath), http.StatusUnauthorized)
}

func TestRevokedManagerIsRefusedAndAudited(t *testing.T) {
	q, s := seed(t)
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager)), true)
	l := e.c.As("otto").Live(jobsPath)
	retry := button(t, l.HTML, "retry", "job", s.failed)
	e.people.set("otto", "watcher")
	if f := l.Click(retry); f.Err == nil {
		t.Fatalf("a watcher's retry was not refused: %s", f.Raw)
	}
	if st := job(t, q, s.failed).State; st != quiver.JobFailed {
		t.Fatalf("the refused retry changed the job to %s", st)
	}
	ev := lastEvent(t, e.rec, quiversight.ActionRetry)
	if ev.Outcome != audit.Denied || ev.Actor != "otto" || ev.Resource != "quiver/job/"+s.failed || ev.Metadata["permission"] != "quiver:manage" {
		t.Errorf("denied retry audit = %+v", ev)
	}
}

func TestEveryPostNeedsTheCSRFToken(t *testing.T) {
	q, _ := seed(t)
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager)), true)
	c := e.c.As("ada")
	for _, p := range []string{jobsPath, queuesPath, "/admin/pages/quiver-job"} {
		c.Get(p)
		wantStatus(t, c.PostRaw(p, url.Values{"event": {"x"}}), http.StatusForbidden)
		wantStatus(t, c.PostRaw(p, url.Values{"_csrf": {"forged"}}), http.StatusForbidden)
	}
	if len(e.rec.Events()) != 0 {
		t.Errorf("a refused POST ran a change: %+v", e.rec.Events())
	}
}

func TestJobChangesRunAndAreAudited(t *testing.T) {
	for _, panelAudit := range []bool{true, false} {
		name := "panel audit"
		if !panelAudit {
			name = "WithAudit"
		}
		t.Run(name, func(t *testing.T) {
			q, s := seed(t)
			own := &audit.MemoryRecorder{}
			opts := []quiversight.Option{}
			if !panelAudit {
				opts = append(opts, quiversight.WithAudit(own))
			}
			e := newPanel(t, quiversight.Plugin(q.(quiver.Manager), opts...), panelAudit)
			rec := e.rec
			if !panelAudit {
				rec = own
			}
			c := e.c.As("otto")
			act := func(path, op, attr, val string) {
				t.Helper()
				l := c.Live(path)
				f := l.Click(button(t, l.HTML, op, attr, val))
				if f.Err != nil || !strings.Contains(toastOf(f), "success") {
					t.Fatalf("%s %s: err %v, toast %s", op, val, f.Err, toastOf(f))
				}
			}
			check := func(action, resource string, meta map[string]any) {
				t.Helper()
				ev := lastEvent(t, rec, action)
				if ev.Outcome != audit.Success || ev.Actor != "otto" || ev.Resource != resource {
					t.Errorf("%s audit = %+v", action, ev)
				}
				for k, v := range meta {
					if ev.Metadata[k] != v {
						t.Errorf("%s audit %s = %v, want %v", action, k, ev.Metadata[k], v)
					}
				}
			}

			act(jobsPath, "retry", "job", s.failed)
			if j := job(t, q, s.failed); j.State != quiver.JobPending || j.Attempt != 0 {
				t.Errorf("retried job = %s attempt %d", j.State, j.Attempt)
			}
			check(quiversight.ActionRetry, "quiver/job/"+s.failed, map[string]any{"job_id": s.failed, "kind": "webhook.deliver", "queue": "billing", "state": "failed"})

			act(jobPath+s.running, "cancel", "", "")
			if st := job(t, q, s.running).State; st != quiver.JobCancelled {
				t.Errorf("cancelled job = %s", st)
			}
			check(quiversight.ActionCancel, "quiver/job/"+s.running, map[string]any{"job_id": s.running, "state": "running"})

			act(jobsPath, "delete", "job", s.completed)
			if _, err := q.(quiver.Manager).Job(context.Background(), s.completed); err == nil {
				t.Error("the deleted job is still stored")
			}
			check(quiversight.ActionDelete, "quiver/job/"+s.completed, map[string]any{"job_id": s.completed, "kind": "invoice.sync"})

			act(jobsPath+"?state=cancelled&queue=mail", "purge", "", "")
			if _, err := q.(quiver.Manager).Job(context.Background(), s.cancelled); err == nil {
				t.Error("the purged job is still stored")
			}
			if st := job(t, q, s.running).State; st != quiver.JobCancelled {
				t.Error("purging the mail queue touched another queue")
			}
			check(quiversight.ActionPurge, "quiver/jobs", map[string]any{"state": "cancelled", "queue": "mail", "kind": "", "deleted": 1})

			act(queuesPath, "pause", "queue", "mail")
			check(quiversight.ActionPause, "quiver/queue/mail", map[string]any{"queue": "mail"})
			if body := c.Get(queuesPath).Body; !strings.Contains(body, "Paused") || !hasButton(body, "resume") {
				t.Error("the paused queue shows no Paused badge or Resume button")
			}
			act(queuesPath, "resume", "queue", "mail")
			check(quiversight.ActionResume, "quiver/queue/mail", map[string]any{"queue": "mail"})

			before, _ := q.(quiver.Manager).JobCounts(context.Background())
			act(queuesPath, "run", "schedule", "nightly-digest")
			after, _ := q.(quiver.Manager).JobCounts(context.Background())
			if after[quiver.JobPending] != before[quiver.JobPending]+1 {
				t.Errorf("Run now enqueued %d jobs", after[quiver.JobPending]-before[quiver.JobPending])
			}
			check(quiversight.ActionRunNow, "quiver/schedule/nightly-digest", map[string]any{"schedule": "nightly-digest"})

			if !panelAudit && len(e.rec.Events()) != 0 {
				t.Errorf("with WithAudit the panel's trail also got %d events", len(e.rec.Events()))
			}
		})
	}
}

func TestDeleteFromDetailRedirectsAndFailuresAreAudited(t *testing.T) {
	q, s := seed(t)
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager)), true)
	c := e.c.As("ada")
	l := c.Live(jobPath + s.pending)
	f := l.Click(button(t, l.HTML, "delete", "", ""))
	if f.Redirect != jobsPath {
		t.Fatalf("delete from the detail view redirected to %q", f.Redirect)
	}
	wantStatus(t, c.Get(jobPath+s.pending), http.StatusNotFound)
	wantStatus(t, c.Get("/admin/pages/quiver-job"), http.StatusNotFound)

	l = c.Live(jobsPath)
	retry := button(t, l.HTML, "retry", "job", s.failed)
	if err := q.(quiver.Manager).Delete(context.Background(), s.failed); err != nil {
		t.Fatal(err)
	}
	f = l.Click(retry)
	if !strings.Contains(toastOf(f), "danger") || !strings.Contains(toastOf(f), "no longer") {
		t.Errorf("a retry of a gone job toasted %s", toastOf(f))
	}
	ev := lastEvent(t, e.rec, quiversight.ActionRetry)
	if ev.Outcome != audit.Failure || !strings.Contains(ev.Metadata["error"].(string), "not found") {
		t.Errorf("failed retry audit = %+v", ev)
	}
}

func TestPurgeKeepsRunningJobs(t *testing.T) {
	q, s := seed(t)
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager)), true)
	c := e.c.As("ada")
	if hasButton(c.Get(jobsPath+"?state=running").Body, "purge") {
		t.Error("the running lens offers Purge")
	}
	l := c.Live(jobsPath)
	if f := l.Click(button(t, l.HTML, "purge", "", "")); f.Err != nil {
		t.Fatal(f.Err)
	}
	counts, _ := q.(quiver.Manager).JobCounts(context.Background())
	if counts[quiver.JobRunning] != 1 || job(t, q, s.running).State != quiver.JobRunning {
		t.Errorf("purging every state left %v", counts)
	}
	if ev := lastEvent(t, e.rec, quiversight.ActionPurge); ev.Metadata["deleted"] != 4 {
		t.Errorf("purge audit = %+v", ev)
	}
}

func TestPayloadIsCappedAndEscaped(t *testing.T) {
	q := quiver.New(quiver.NewMemoryDriver())
	big := strings.Repeat("é<b>", 40<<10)
	ids, err := q.EnqueueRaw(context.Background(), quiver.NewEnqueueItem(mailJob{To: "x", Body: big}))
	if err != nil {
		t.Fatal(err)
	}
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager)), true)
	body := e.c.As("ada").Get(jobPath + ids[0]).Body
	if !strings.Contains(body, "Showing the first 64 KB of") {
		t.Error("a payload over 64 KB has no truncation notice")
	}
	if strings.Contains(body, "<b>") || !strings.Contains(body, "é&lt;b&gt;") {
		t.Error("the payload is not escaped")
	}
	if len(body) > 600<<10 {
		t.Errorf("the detail page is %d bytes; the payload was not capped", len(body))
	}
}

// plainDriver hides every optional capability of the memory driver, as a
// driver such as SQS that cannot list stored jobs.
type plainDriver struct{ quiver.Driver }

func TestUnmanagedQueueShowsANotice(t *testing.T) {
	ctx := context.Background()
	q := quiver.New(plainDriver{quiver.NewMemoryDriver()})
	ids, err := q.EnqueueRaw(ctx, quiver.NewEnqueueItem(mailJob{To: "x"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.(quiver.Manager).JobCounts(ctx); err != quiver.ErrNotManaged {
		t.Fatalf("the plain driver is managed: %v", err)
	}
	for _, m := range []quiver.Manager{q.(quiver.Manager), nil} {
		e := newPanel(t, quiversight.Plugin(m), true)
		want := "cannot list or change stored jobs"
		if m == nil {
			want = "No job queue is configured"
		}
		home := e.c.As("ada").Get("/admin")
		wantStatus(t, home, http.StatusOK)
		if !strings.Contains(home.Body, "Running jobs") || strings.Contains(home.Body, "could not load") || !strings.Contains(home.Body, "—") {
			t.Errorf("unmanaged dashboard widgets did not degrade to a dash (nil manager %v)", m == nil)
		}
		for _, p := range []string{jobsPath, jobPath + ids[0], queuesPath} {
			res := e.c.As("ada").Get(p)
			wantStatus(t, res, http.StatusOK)
			if !strings.Contains(res.Body, want) {
				t.Errorf("%s lacks the notice %q", p, want)
			}
			for _, op := range []string{"retry", "cancel", "delete", "purge", "pause"} {
				if hasButton(res.Body, op) {
					t.Errorf("%s offers %s on an unmanaged queue", p, op)
				}
			}
		}
	}
}

func TestWidgetsAndGroup(t *testing.T) {
	q, _ := seed(t)
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager), quiversight.WithoutDashboard(), quiversight.WithGroup("Background")), true)
	home := e.c.As("ada").Get("/admin").Body
	if strings.Contains(home, "Running jobs") {
		t.Error("WithoutDashboard still placed widgets")
	}
	if !strings.Contains(home, "Background") {
		t.Error("WithGroup did not name the sidebar group")
	}
	e = newPanel(t, quiversight.Plugin(q.(quiver.Manager)), true)
	home = e.c.As("wes").Get("/admin").Body
	for _, key := range []string{"quiver-running", "quiver-pending", "quiver-failed", "quiver-completed"} {
		i := strings.Index(home, `id="w-`+key+`-title"`)
		if i < 0 {
			t.Errorf("the dashboard has no %s widget", key)
			continue
		}
		card := home[i:]
		card = card[:strings.Index(card, "</article>")]
		if strings.Contains(card, "vs. ") {
			t.Errorf("the %s snapshot widget shows a comparison", key)
		}
	}
}

func TestCustomPermissions(t *testing.T) {
	q, s := seed(t)
	e := newPanel(t, quiversight.Plugin(q.(quiver.Manager), quiversight.WithViewPermission("ops:see"), quiversight.WithManagePermission("ops:fix")), true)
	wantStatus(t, e.c.As("wes").Get(jobsPath), http.StatusForbidden)
	res := e.c.As("ada").Get(jobsPath + "?state=failed")
	wantStatus(t, res, http.StatusOK)
	if !strings.Contains(res.Body, s.failed) || !hasButton(res.Body, "retry") {
		t.Error("a subject with every permission cannot manage under custom permissions")
	}
}
