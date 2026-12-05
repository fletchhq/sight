package quiversight

import (
	"context"
	"time"

	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight"
)

// unavailable is the value a count widget reports when the queue cannot
// count its jobs; formatCount shows it as a dash.
const unavailable = -1

func formatCount(n int64) string {
	if n < 0 {
		return "—"
	}
	return sight.FormatCount(n)
}

// widgets are the job counts the plugin places on the panel's dashboard.
func (p *plugin) widgets() []*sight.Metric {
	jobs := p.panelPath + "/pages/" + slugJobs
	count := func(key, label string, st quiver.JobState) *sight.Metric {
		m := sight.ValueMetric(key, label, func(ctx context.Context, _ sight.Range) (sight.ValueResult, error) {
			mgr, err := p.manager()
			if err != nil {
				return sight.ValueResult{Current: unavailable}, nil
			}
			counts, err := mgr.JobCounts(ctx)
			if unmanaged(err) {
				return sight.ValueResult{Current: unavailable}, nil
			}
			return sight.ValueResult{Current: int64(counts[st])}, err
		}).Snapshot().Format(formatCount).Refresh(15*time.Second).Link(jobs+"?state="+string(st), "View")
		if st == quiver.JobFailed {
			m.LowerIsBetter()
		}
		if p.view != "" {
			m.Can(p.view)
		}
		return m
	}
	return []*sight.Metric{
		count("quiver-running", "Running jobs", quiver.JobRunning),
		count("quiver-pending", "Pending jobs", quiver.JobPending),
		count("quiver-failed", "Failed jobs", quiver.JobFailed),
		count("quiver-completed", "Completed jobs", quiver.JobCompleted),
	}
}
