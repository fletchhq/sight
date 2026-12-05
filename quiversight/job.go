package quiversight

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/fletch/quiver"
)

// JobPage shows one stored job: its fields, times, tags, meta, payload,
// and error.
type JobPage struct {
	p *plugin

	Base   string
	ID     string
	Manage bool
	Notice string
	Error  string
	Gone   bool
	Job    JobDetail
}

// Mount loads the job named by the id query parameter.
func (v *JobPage) Mount(c *live.Ctx) error {
	r := c.Request()
	v.Base = strings.TrimSuffix(r.URL.Path, slugJob)
	v.ID = r.URL.Query().Get("id")
	v.Manage = v.p.canManage(c)
	if v.ID == "" {
		return &live.StatusError{Code: http.StatusNotFound}
	}
	if err := v.load(c); errors.Is(err, quiver.ErrJobNotFound) {
		return &live.StatusError{Code: http.StatusNotFound}
	}
	return nil
}

func (v *JobPage) jobsHref() string { return v.Base + slugJobs }

func (v *JobPage) load(ctx context.Context) error {
	v.Notice, v.Error = "", ""
	m, err := v.p.manager()
	var j *quiver.RawJob
	if err == nil {
		j, err = m.Job(ctx, v.ID)
	}
	switch {
	case err == nil:
		v.Job = jobDetail(j, v.Base, time.Now())
	case unmanaged(err):
		v.Notice = v.p.notice(err)
	case errors.Is(err, quiver.ErrJobNotFound):
		v.Gone = true
	default:
		slog.ErrorContext(ctx, "quiversight: job failed to load", "job", v.ID, "err", err)
		v.Error = "The job could not be read. The error is in the server log."
	}
	return err
}

// Refresh reloads the job.
func (v *JobPage) Refresh(ctx context.Context) error {
	_ = v.load(ctx)
	return nil
}

// Retry makes the job pending again.
func (v *JobPage) Retry(ctx context.Context, in *JobAction) error {
	v.p.retry(ctx, in.ID)
	return v.Refresh(ctx)
}

// Cancel stops the job.
func (v *JobPage) Cancel(ctx context.Context, in *JobAction) error {
	v.p.cancel(ctx, in.ID)
	return v.Refresh(ctx)
}

// Delete removes the job and returns to the list.
func (v *JobPage) Delete(ctx context.Context, in *JobAction) error {
	if v.p.delete(ctx, in.ID) {
		if c, ok := ctx.(*live.Ctx); ok {
			return c.Redirect(v.jobsHref())
		}
	}
	return v.Refresh(ctx)
}
