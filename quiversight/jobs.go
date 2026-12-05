package quiversight

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight"
)

// Lens is one state tab of the jobs page.
type Lens struct {
	Label  string
	Href   string
	Count  string
	Active bool
}

func (l Lens) aria() string {
	if l.Active {
		return "page"
	}
	return "false"
}

// Choice is one option of a filter select.
type Choice struct {
	Value    string
	Label    string
	Selected bool
}

// PurgeAction deletes the jobs that match a filter, never running ones.
type PurgeAction struct {
	State quiver.JobState
	Queue string
	Kind  string
	p     *plugin
}

// Authorize needs the manage permission; a refusal is audited.
func (in *PurgeAction) Authorize(ctx context.Context) error {
	return in.p.authorize(ctx, ActionPurge, purgeResource, in.meta())
}

func (in *PurgeAction) meta() map[string]any {
	return map[string]any{"state": string(in.State), "queue": in.Queue, "kind": in.Kind}
}

// JobsPage lists stored jobs by state, queue, and kind.
type JobsPage struct {
	p *plugin

	Base     string
	State    quiver.JobState
	Queue    string
	Kind     string
	Manage   bool
	Notice   string
	Error    string
	Lenses   []Lens
	Queues   []Choice
	Kinds    []Choice
	Jobs     []JobRow
	Shown    string
	Filtered bool
	PurgeBox PurgeView
}

// PurgeView is the purge control of the jobs page.
type PurgeView struct {
	Show     bool
	Label    string
	Question string
}

// Mount reads the state, queue, and kind filters from the query string and
// loads the jobs.
func (v *JobsPage) Mount(c *live.Ctx) error {
	r := c.Request()
	q := r.URL.Query()
	v.Base = strings.TrimSuffix(r.URL.Path, slugJobs)
	v.State, v.Queue, v.Kind = parseState(q.Get("state")), q.Get("queue"), q.Get("kind")
	v.Filtered = v.Queue != "" || v.Kind != ""
	v.Manage = v.p.canManage(c)
	v.load(c)
	return nil
}

func (v *JobsPage) href(state quiver.JobState, queue, kind string) string {
	q := url.Values{}
	if state != "" {
		q.Set("state", string(state))
	}
	if queue != "" {
		q.Set("queue", queue)
	}
	if kind != "" {
		q.Set("kind", kind)
	}
	if len(q) == 0 {
		return v.Base + slugJobs
	}
	return v.Base + slugJobs + "?" + q.Encode()
}

func (v *JobsPage) action() string { return v.Base + slugJobs }

func (v *JobsPage) clearHref() string { return v.href(v.State, "", "") }

func (v *JobsPage) reset() {
	v.Notice, v.Error, v.Shown = "", "", ""
	v.Jobs, v.Lenses, v.Queues, v.Kinds, v.PurgeBox = nil, nil, nil, nil, PurgeView{}
}

func (v *JobsPage) load(ctx context.Context) {
	v.reset()
	m, err := v.p.manager()
	if err == nil {
		err = v.read(ctx, m)
	}
	if err == nil {
		return
	}
	v.reset()
	if unmanaged(err) {
		v.Notice = v.p.notice(err)
		return
	}
	slog.ErrorContext(ctx, "quiversight: jobs failed to load", "err", err)
	v.Error = "The job queue could not be read. The error is in the server log."
}

func (v *JobsPage) read(ctx context.Context, m quiver.Manager) error {
	counts, err := m.JobCounts(ctx)
	if err != nil {
		return err
	}
	stats, err := m.QueueStats(ctx)
	if err != nil {
		return err
	}
	if v.Queue != "" {
		counts = map[quiver.JobState]int{}
		for _, s := range stats {
			if s.Name == v.Queue {
				counts = s.Counts
			}
		}
	}
	showCounts := v.Kind == ""
	total := 0
	for _, n := range counts {
		total += n
	}
	for _, st := range append([]quiver.JobState{""}, quiver.JobStates...) {
		l := Lens{Label: stateLabel(st), Href: v.href(st, v.Queue, v.Kind), Active: st == v.State}
		if showCounts {
			n := total
			if st != "" {
				n = counts[st]
			}
			l.Count = sight.FormatCount(int64(n))
		}
		v.Lenses = append(v.Lenses, l)
	}

	queues := map[string]bool{}
	for _, s := range stats {
		queues[s.Name] = true
	}
	jobs, err := m.Jobs(ctx, quiver.JobFilter{State: v.State, Queue: v.Queue, Kind: v.Kind, Limit: v.p.limit})
	if err != nil {
		return err
	}
	kinds := map[string]bool{}
	if in, ok := v.p.m.(quiver.Inspector); ok {
		for _, k := range in.Kinds() {
			kinds[k] = true
		}
	}
	now := time.Now()
	for _, j := range jobs {
		kinds[j.Kind], queues[j.Queue] = true, true
		v.Jobs = append(v.Jobs, jobRow(j, v.Base, now))
	}
	if v.Queue != "" {
		queues[v.Queue] = true
	}
	if v.Kind != "" {
		kinds[v.Kind] = true
	}
	v.Queues = choices(queues, v.Queue, "All queues")
	v.Kinds = choices(kinds, v.Kind, "All kinds")

	switch {
	case len(jobs) >= v.p.limit:
		v.Shown = "Showing the newest " + sight.FormatCount(int64(len(jobs))) + "."
	case len(jobs) > 0:
		v.Shown = sight.FormatCount(int64(len(jobs))) + " listed."
	}
	v.PurgeBox = v.purgeView(len(jobs))
	return nil
}

func choices(set map[string]bool, selected, all string) []Choice {
	out := []Choice{{Value: "", Label: all, Selected: selected == ""}}
	for _, k := range slices.Sorted(maps.Keys(set)) {
		if k != "" {
			out = append(out, Choice{Value: k, Label: k, Selected: k == selected})
		}
	}
	return out
}

func (v *JobsPage) purgeView(listed int) PurgeView {
	if !v.Manage || v.State == quiver.JobRunning || listed == 0 {
		return PurgeView{}
	}
	what := "every job"
	if v.State != "" {
		what = "every " + string(v.State) + " job"
	}
	if v.Queue != "" {
		what += " in queue " + v.Queue
	}
	if v.Kind != "" {
		what += " of kind " + v.Kind
	}
	label := "Purge"
	if v.State != "" {
		label = "Purge " + string(v.State)
	}
	return PurgeView{Show: true, Label: label, Question: "Delete " + what + "? Running jobs are kept."}
}

// Refresh reloads the counts and the list.
func (v *JobsPage) Refresh(ctx context.Context) error {
	v.load(ctx)
	return nil
}

// Retry makes a failed or cancelled job pending again.
func (v *JobsPage) Retry(ctx context.Context, in *JobAction) error {
	v.p.retry(ctx, in.ID)
	return v.Refresh(ctx)
}

// Cancel stops a pending or running job.
func (v *JobsPage) Cancel(ctx context.Context, in *JobAction) error {
	v.p.cancel(ctx, in.ID)
	return v.Refresh(ctx)
}

// Delete removes a job in any state.
func (v *JobsPage) Delete(ctx context.Context, in *JobAction) error {
	v.p.delete(ctx, in.ID)
	return v.Refresh(ctx)
}

// Purge deletes the jobs that match the page's filter, except running
// ones.
func (v *JobsPage) Purge(ctx context.Context, in *PurgeAction) error {
	v.p.purge(ctx, in)
	return v.Refresh(ctx)
}

func (p *plugin) jobChange(ctx context.Context, action, what, done string, id string, fn func(quiver.Manager) error) bool {
	meta := map[string]any{"job_id": id}
	m, err := p.manager()
	if err == nil {
		if j, gerr := m.Job(ctx, id); gerr == nil {
			meta["kind"], meta["queue"], meta["state"] = j.Kind, j.Queue, string(j.State)
		}
		err = fn(m)
	}
	p.done(ctx, action, jobResource+id, meta, err)
	if err != nil {
		toast(ctx, sight.Danger, p.failure(ctx, what, err))
		return false
	}
	toast(ctx, sight.Success, done)
	return true
}

func (p *plugin) retry(ctx context.Context, id string) bool {
	return p.jobChange(ctx, ActionRetry, "retry the job", "Job "+shortID(id)+" is pending again.", id,
		func(m quiver.Manager) error { return m.Retry(ctx, id) })
}

func (p *plugin) cancel(ctx context.Context, id string) bool {
	return p.jobChange(ctx, ActionCancel, "cancel the job", "Job "+shortID(id)+" was cancelled.", id,
		func(m quiver.Manager) error { return m.Cancel(ctx, id) })
}

func (p *plugin) delete(ctx context.Context, id string) bool {
	return p.jobChange(ctx, ActionDelete, "delete the job", "Job "+shortID(id)+" was deleted.", id,
		func(m quiver.Manager) error { return m.Delete(ctx, id) })
}

var errPurgeRunning = errors.New("quiversight: running jobs cannot be purged")

func (p *plugin) purge(ctx context.Context, in *PurgeAction) {
	meta := in.meta()
	m, err := p.manager()
	n := 0
	switch {
	case err != nil:
	case in.State == quiver.JobRunning:
		err = errPurgeRunning
	case in.State != "" && parseState(string(in.State)) == "":
		err = errors.New("quiversight: unknown job state " + string(in.State))
	default:
		n, err = m.Purge(ctx, quiver.JobFilter{State: in.State, Queue: in.Queue, Kind: in.Kind})
	}
	if err == nil {
		meta["deleted"] = n
	}
	p.done(ctx, ActionPurge, purgeResource, meta, err)
	switch {
	case errors.Is(err, errPurgeRunning):
		toast(ctx, sight.Danger, "Running jobs cannot be purged. Cancel them first.")
	case err != nil:
		toast(ctx, sight.Danger, p.failure(ctx, "purge the jobs", err))
	default:
		toast(ctx, sight.Success, "Purged "+sight.FormatCount(int64(n))+" jobs.")
	}
}
