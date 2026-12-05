package quiversight

import (
	"context"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight"
)

// QueueAction names the queue a pause or resume button acts on.
type QueueAction struct {
	Name  string
	Pause bool
	p     *plugin
}

func (in *QueueAction) action() string {
	if in.Pause {
		return ActionPause
	}
	return ActionResume
}

// Authorize needs the manage permission; a refusal is audited.
func (in *QueueAction) Authorize(ctx context.Context) error {
	return in.p.authorize(ctx, in.action(), queueResource+in.Name, map[string]any{"queue": in.Name})
}

// ScheduleAction names the schedule a run now button acts on.
type ScheduleAction struct {
	Name string
	p    *plugin
}

// Authorize needs the manage permission; a refusal is audited.
func (in *ScheduleAction) Authorize(ctx context.Context) error {
	return in.p.authorize(ctx, ActionRunNow, scheduleResource+in.Name, map[string]any{"schedule": in.Name})
}

// CountCell is one state count of a queue, linked to its jobs.
type CountCell struct {
	State string
	Count string
	Href  string
	Tone  string
}

// QueueRow is one queue as the queues table shows it.
type QueueRow struct {
	Name   string
	Href   string
	Paused bool
	Status string
	Tone   string
	Counts []CountCell
}

// ScheduleRow is one schedule as the schedules table shows it.
type ScheduleRow struct {
	Name string
	Spec string
	Kind string
	Next Stamp
}

// QueuesPage lists the queues with their counts and pause state, and the
// schedules of this process with their next run.
type QueuesPage struct {
	p *plugin

	Base           string
	Manage         bool
	Notice         string
	Error          string
	Queues         []QueueRow
	ScheduleNotice string
	Schedules      []ScheduleRow
}

// Mount loads the queues and schedules.
func (v *QueuesPage) Mount(c *live.Ctx) error {
	v.Base = strings.TrimSuffix(c.Request().URL.Path, slugQueues)
	v.Manage = v.p.canManage(c)
	v.load(c)
	return nil
}

func (v *QueuesPage) jobsHref() string { return v.Base + slugJobs }

func (v *QueuesPage) stateHeads() []string {
	out := make([]string, len(quiver.JobStates))
	for i, s := range quiver.JobStates {
		out[i] = stateLabel(s)
	}
	return out
}

func (v *QueuesPage) load(ctx context.Context) {
	v.Notice, v.Error, v.ScheduleNotice, v.Queues, v.Schedules = "", "", "", nil, nil
	m, err := v.p.manager()
	if err != nil {
		v.Notice = v.p.notice(err)
		return
	}
	stats, err := m.QueueStats(ctx)
	switch {
	case unmanaged(err):
		v.Notice = v.p.notice(err)
	case err != nil:
		slog.ErrorContext(ctx, "quiversight: queues failed to load", "err", err)
		v.Error = "The queues could not be read. The error is in the server log."
	}
	for _, s := range stats {
		row := QueueRow{Name: s.Name, Href: v.Base + slugJobs + "?queue=" + url.QueryEscape(s.Name), Paused: s.Paused, Status: "Active", Tone: "success"}
		if s.Paused {
			row.Status, row.Tone = "Paused", "warning"
		}
		for _, st := range quiver.JobStates {
			n := s.Counts[st]
			c := CountCell{State: stateLabel(st), Count: sight.FormatCount(int64(n)),
				Href: v.Base + slugJobs + "?" + url.Values{"queue": {s.Name}, "state": {string(st)}}.Encode()}
			if n > 0 && st == quiver.JobFailed {
				c.Tone = "danger"
			}
			row.Counts = append(row.Counts, c)
		}
		v.Queues = append(v.Queues, row)
	}
	states, err := m.ScheduleStates(ctx)
	if err != nil {
		slog.ErrorContext(ctx, "quiversight: schedules failed to load", "err", err)
		v.ScheduleNotice = "The schedules could not be read. The error is in the server log."
		return
	}
	now := time.Now()
	for _, s := range states {
		v.Schedules = append(v.Schedules, ScheduleRow{Name: s.Name, Spec: s.Spec, Kind: s.Kind, Next: stamp(s.Next, now)})
	}
}

// Refresh reloads the queues and schedules.
func (v *QueuesPage) Refresh(ctx context.Context) error {
	v.load(ctx)
	return nil
}

// SetPaused pauses or resumes a queue.
func (v *QueuesPage) SetPaused(ctx context.Context, in *QueueAction) error {
	v.p.setPaused(ctx, in.Name, in.Pause)
	return v.Refresh(ctx)
}

// RunNow enqueues one occurrence of a schedule now.
func (v *QueuesPage) RunNow(ctx context.Context, in *ScheduleAction) error {
	v.p.runNow(ctx, in.Name)
	return v.Refresh(ctx)
}

func (p *plugin) setPaused(ctx context.Context, name string, pause bool) {
	action, verb, done := ActionResume, "resume the queue", "Queue "+name+" resumed."
	if pause {
		action, verb, done = ActionPause, "pause the queue", "Queue "+name+" paused."
	}
	m, err := p.manager()
	if err == nil {
		if pause {
			err = m.PauseQueue(ctx, name)
		} else {
			err = m.ResumeQueue(ctx, name)
		}
	}
	p.done(ctx, action, queueResource+name, map[string]any{"queue": name}, err)
	if err != nil {
		toast(ctx, sight.Danger, p.failure(ctx, verb, err))
		return
	}
	toast(ctx, sight.Success, done)
}

func (p *plugin) runNow(ctx context.Context, name string) {
	meta := map[string]any{"schedule": name}
	m, err := p.manager()
	if err == nil {
		err = m.RunScheduleNow(ctx, name)
	}
	p.done(ctx, ActionRunNow, scheduleResource+name, meta, err)
	if err != nil {
		toast(ctx, sight.Danger, p.failure(ctx, "run the schedule", err))
		return
	}
	toast(ctx, sight.Success, "Schedule "+name+" enqueued a job.")
}
