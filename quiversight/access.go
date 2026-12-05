package quiversight

import (
	"context"
	"errors"
	"log/slog"

	"github.com/fletchhq/fletch/audit"
	"github.com/fletchhq/fletch/auth/rbac"
	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight"
)

// The audit actions of the plugin's changes.
const (
	ActionRetry      = "quiver.job.retry"
	ActionCancel     = "quiver.job.cancel"
	ActionDelete     = "quiver.job.delete"
	ActionPurge      = "quiver.jobs.purge"
	ActionPause      = "quiver.queue.pause"
	ActionResume     = "quiver.queue.resume"
	ActionRunNow     = "quiver.schedule.run"
	purgeResource    = "quiver/jobs"
	jobResource      = "quiver/job/"
	queueResource    = "quiver/queue/"
	scheduleResource = "quiver/schedule/"
)

var errNoQueue = errors.New("quiversight: no job queue is configured")

func (p *plugin) canManage(ctx context.Context) bool {
	return p.manage == "" || sight.Require(ctx, p.manage) == nil
}

// authorize is the Authorize step of every change: it needs the manage
// permission, and a refusal is audited as denied.
func (p *plugin) authorize(ctx context.Context, action, resource string, meta map[string]any) error {
	if p.canManage(ctx) {
		return nil
	}
	meta = withMeta(meta, "permission", string(p.manage))
	p.record(ctx, audit.Event{Action: action, Resource: resource, Outcome: audit.Denied, Metadata: meta})
	return rbac.ErrForbidden
}

// done audits a change that ran, with its outcome.
func (p *plugin) done(ctx context.Context, action, resource string, meta map[string]any, err error) {
	ev := audit.Event{Action: action, Resource: resource, Outcome: audit.Success, Metadata: meta}
	if err != nil {
		ev.Outcome = audit.Failure
		ev.Metadata = withMeta(meta, "error", err.Error())
	}
	p.record(ctx, ev)
}

func (p *plugin) record(ctx context.Context, ev audit.Event) {
	var err error
	if p.rec != nil {
		ev.Actor = sight.Actor(ctx)
		err = audit.Record(audit.WithRecorder(ctx, p.rec), ev)
	} else {
		err = sight.AuditEvent(ctx, ev)
	}
	if err != nil && !errors.Is(err, audit.ErrNoRecorder) {
		slog.ErrorContext(ctx, "quiversight: audit record failed", "action", ev.Action, "resource", ev.Resource, "err", err)
	}
}

func withMeta(meta map[string]any, k string, v any) map[string]any {
	out := make(map[string]any, len(meta)+1)
	for mk, mv := range meta {
		out[mk] = mv
	}
	out[k] = v
	return out
}

// manager returns the queue's Manager, or errNoQueue.
func (p *plugin) manager() (quiver.Manager, error) {
	if p.m == nil {
		return nil, errNoQueue
	}
	return p.m, nil
}

func unmanaged(err error) bool {
	return errors.Is(err, quiver.ErrNotManaged) || errors.Is(err, errNoQueue)
}

// notice explains why there are no jobs to show.
func (p *plugin) notice(err error) string {
	if errors.Is(err, errNoQueue) {
		return "No job queue is configured for this panel."
	}
	provider := "This queue's driver"
	if d, ok := p.m.(interface{ Describe() quiver.Description }); ok && d.Describe().Provider != "" {
		provider = "The " + d.Describe().Provider + " driver"
	}
	return provider + " cannot list or change stored jobs. Inspect them in the provider's own console."
}

// failure is what an operator is told when a change fails.
func (p *plugin) failure(ctx context.Context, what string, err error) string {
	switch {
	case unmanaged(err):
		return p.notice(err)
	case errors.Is(err, quiver.ErrJobNotFound):
		return "The job is gone or no longer in a state that allows this."
	case errors.Is(err, quiver.ErrUnknownSchedule):
		return "This process has no schedule by that name."
	}
	slog.ErrorContext(ctx, "quiversight: change failed", "change", what, "err", err)
	return "Could not " + what + ". The error is in the server log."
}

func toast(ctx context.Context, tone sight.Tone, msg string) {
	if c, ok := ctx.(*live.Ctx); ok {
		if err := sight.Notify(c, tone, msg); err != nil {
			slog.WarnContext(ctx, "quiversight: toast failed", "err", err)
		}
	}
}
