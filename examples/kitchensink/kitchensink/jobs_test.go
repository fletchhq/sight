package kitchensink_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight/examples/kitchensink/kitchensink"
	"github.com/fletchhq/sight/sighttest"
)

var jobLinkRE = regexp.MustCompile(`/admin/pages/quiver-job\?id=([0-9a-f]+)`)

func TestDemoJobsCoverEveryState(t *testing.T) {
	q, err := kitchensink.DemoJobs(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	m := q.(quiver.Manager)
	counts, err := m.JobCounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range quiver.JobStates {
		if counts[st] == 0 {
			t.Errorf("the demo queue has no %s job: %v", st, counts)
		}
	}
	stats, _ := m.QueueStats(context.Background())
	paused := false
	for _, s := range stats {
		paused = paused || s.Paused
	}
	if !paused {
		t.Error("the demo queue has no paused queue")
	}
	if ss, _ := m.ScheduleStates(context.Background()); len(ss) < 2 {
		t.Errorf("the demo queue has %d schedules", len(ss))
	}
}

func TestJobsPages(t *testing.T) {
	e := newEnv(t)
	owner := sighttest.New(t, e.h).As("olive")
	jobs := owner.Get("/admin/pages/quiver-jobs")
	if jobs.Status != http.StatusOK {
		t.Fatalf("jobs page = %d", jobs.Status)
	}
	paths := []string{"/admin", "/admin/pages/quiver-queues", "/admin/pages/quiver-jobs?state=running", "/admin/pages/quiver-jobs?state=failed&queue=billing"}
	for _, m := range jobLinkRE.FindAllStringSubmatch(jobs.Body, -1) {
		paths = append(paths, m[0])
	}
	for _, p := range paths {
		res := owner.Get(p)
		if res.Status != http.StatusOK {
			t.Errorf("GET %s = %d", p, res.Status)
			continue
		}
		for _, bad := range []string{"style=", "could not load", "unsafe-eval", "cannot list"} {
			if strings.Contains(res.Body, bad) {
				t.Errorf("GET %s has %q", p, bad)
			}
		}
	}
	for _, want := range []string{"report.monthly", "webhook.deliver", "502 Bad Gateway", `data-op="retry"`, `data-op="purge"`} {
		if !strings.Contains(jobs.Body, want) {
			t.Errorf("the jobs page lacks %q", want)
		}
	}
	queues := owner.Get("/admin/pages/quiver-queues").Body
	for _, want := range []string{"Paused", "nightly-digest", "hourly-invoice-sync", `data-op="resume"`, `data-op="run"`} {
		if !strings.Contains(queues, want) {
			t.Errorf("the queues page lacks %q", want)
		}
	}

	viewer := sighttest.New(t, e.h).As("vic")
	for _, p := range []string{"/admin/pages/quiver-jobs", "/admin/pages/quiver-queues"} {
		res := viewer.Get(p)
		if res.Status != http.StatusOK {
			t.Fatalf("a viewer got %d on %s", res.Status, p)
		}
		if strings.Contains(res.Body, `data-op="retry"`) || strings.Contains(res.Body, `data-op="pause"`) || strings.Contains(res.Body, `data-op="purge"`) {
			t.Errorf("a viewer is offered job changes on %s", p)
		}
	}
}

func TestJobRetryIsAuditedInTheActivityLog(t *testing.T) {
	e := newEnv(t)
	c := sighttest.New(t, e.h).As("olive")
	l := c.Live("/admin/pages/quiver-jobs?state=failed&queue=billing")
	m := regexp.MustCompile(`data-op="retry" [^>]*data-job="([0-9a-f]+)"[^>]*data-f-click="([^"]+)"`).FindStringSubmatch(l.HTML)
	if m == nil {
		t.Fatal("the failed billing job has no Retry button")
	}
	if f := l.Click(m[2]); f.Err != nil || !strings.Contains(string(f.Events["admin:toast"]), "pending again") {
		t.Fatalf("retry: %v %s", f.Err, f.Events["admin:toast"])
	}
	var actor, outcome, resource string
	if err := e.db.StdDB().QueryRow(`SELECT actor, outcome, resource FROM fletch_audit_log WHERE action = 'quiver.job.retry'`).Scan(&actor, &outcome, &resource); err != nil {
		t.Fatal(err)
	}
	if actor != "olive" || outcome != "success" || resource != "quiver/job/"+m[1] {
		t.Errorf("retry audit = %s %s %s", actor, outcome, resource)
	}
}
