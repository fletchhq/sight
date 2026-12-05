package quiversight

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/fletchhq/fletch/audit"
	"github.com/fletchhq/fletch/quiver"
)

type job struct{ N int }

func (job) Kind() string { return "k" }

func TestUnescapeHTML(t *testing.T) {
	esc := func(s string) string { return strings.ReplaceAll(s, "~", "\\") }
	for in, want := range map[string]string{
		esc(`"~u003cb~u003e ~u0026"`): `"<b> &"`,
		esc(`"~~u003c"`):              esc(`"~~u003c"`),
		esc(`"~u00e9~n"`):             esc(`"~u00e9~n"`),
		esc(`"tail~`):                 esc(`"tail~`),
	} {
		if got := string(unescapeHTML([]byte(in))); got != want {
			t.Errorf("unescapeHTML(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestPayloadNotes(t *testing.T) {
	if text, note := payload(nil); text != "" || !strings.Contains(note, "no payload") {
		t.Errorf("empty payload = %q %q", text, note)
	}
	if text, note := payload([]byte("{not json")); text != "{not json" || !strings.Contains(note, "not valid JSON") {
		t.Errorf("invalid payload = %q %q", text, note)
	}
	text, note := payload([]byte(`{"a":[1,2]}`))
	if text != "{\n  \"a\": [\n    1,\n    2\n  ]\n}" || note != "" {
		t.Errorf("pretty payload = %q %q", text, note)
	}
}

// The jobs page never offers a running purge; the server refuses one
// anyway, before the queue sees it.
func TestPurgeRefusesRunningServerSide(t *testing.T) {
	ctx := context.Background()
	d := quiver.NewMemoryDriver()
	q := quiver.New(d)
	if _, err := q.EnqueueRaw(ctx, quiver.NewEnqueueItem(job{1})); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if j, err := d.Claim(ctx, quiver.ClaimRequest{Kinds: []string{"k"}, Now: now, LeaseUntil: now.Add(time.Hour)}); err != nil || j == nil {
		t.Fatal(j, err)
	}
	rec := &audit.MemoryRecorder{}
	p := Plugin(q.(quiver.Manager), WithAudit(rec)).(*plugin)
	p.purge(ctx, &PurgeAction{State: quiver.JobRunning, p: p})
	p.purge(ctx, &PurgeAction{State: "stuck", p: p})
	if c, _ := q.(quiver.Manager).JobCounts(ctx); c[quiver.JobRunning] != 1 {
		t.Fatalf("a running purge deleted jobs: %v", c)
	}
	evs := rec.Events()
	if len(evs) != 2 || evs[0].Outcome != audit.Failure || evs[0].Metadata["error"] != errPurgeRunning.Error() ||
		evs[1].Outcome != audit.Failure || !strings.Contains(evs[1].Metadata["error"].(string), "unknown job state") {
		t.Errorf("refused purges audit = %+v", evs)
	}
}

type plainDriver struct{ quiver.Driver }

// Every change on a queue that cannot manage jobs, or on no queue, fails
// cleanly and is audited as a failure.
func TestChangesOnUnmanagedQueuesFail(t *testing.T) {
	ctx := context.Background()
	for _, m := range []quiver.Manager{quiver.New(plainDriver{quiver.NewMemoryDriver()}).(quiver.Manager), nil} {
		rec := &audit.MemoryRecorder{}
		p := Plugin(m, WithAudit(rec)).(*plugin)
		if p.retry(ctx, "j") || p.cancel(ctx, "j") || p.delete(ctx, "j") {
			t.Error("a job change succeeded on an unmanaged queue")
		}
		p.purge(ctx, &PurgeAction{State: quiver.JobFailed, p: p})
		p.setPaused(ctx, "mail", true)
		p.setPaused(ctx, "mail", false)
		p.runNow(ctx, "nightly")
		evs := rec.Events()
		want := []string{ActionRetry, ActionCancel, ActionDelete, ActionPurge, ActionPause, ActionResume, ActionRunNow}
		if len(evs) != len(want) {
			t.Fatalf("audited %d events, want %d: %+v", len(evs), len(want), evs)
		}
		for i, ev := range evs {
			if ev.Action != want[i] || ev.Outcome != audit.Failure || ev.Metadata["error"] == "" {
				t.Errorf("event %d = %+v", i, ev)
			}
		}
		if msg := p.failure(ctx, "x", errNoQueue); !strings.Contains(msg, "No job queue") {
			t.Errorf("nil queue failure = %q", msg)
		}
	}
}
