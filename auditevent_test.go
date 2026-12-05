package sight_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/fletchhq/fletch/audit"
	"github.com/fletchhq/fletch/live"
	"github.com/fletchhq/sight"
)

// auditPage records a failed export with AuditEvent on "fail".
type auditPage struct{ reportPage }

func (v *auditPage) HandleEvent(c *live.Ctx, name string, _ json.RawMessage) error {
	return sight.AuditEvent(c, audit.Event{Action: "report.export", Resource: "report/weekly", Outcome: audit.Failure, Metadata: map[string]any{"error": "disk full"}})
}

func auditWorld(t *testing.T, opts ...sight.PanelOption) *world {
	t.Helper()
	return newWorldWith(t, func(*orderRepo, *store) []sight.Registrable {
		return []sight.Registrable{sight.CustomPage("report", "Report", func() live.Component { return &auditPage{} })}
	}, opts...)
}

func TestAuditEventKeepsItsOutcome(t *testing.T) {
	w := auditWorld(t)
	if f := w.c.As("ada").Live("/admin/pages/report").Push("fail", nil); f.Err != nil {
		t.Fatal(f.Err)
	}
	var got []audit.Event
	for _, e := range w.rec.Events() {
		if e.Action == "report.export" {
			got = append(got, e)
		}
	}
	if len(got) != 1 || got[0].Outcome != audit.Failure || got[0].Actor != "ada" || got[0].Resource != "report/weekly" || got[0].Metadata["error"] != "disk full" {
		t.Fatalf("AuditEvent recorded %+v", got)
	}
}

// With only WithTxAudit, AuditEvent outside a write records in a
// transaction of its own instead of failing for want of a recorder.
func TestAuditEventWithOnlyTxAudit(t *testing.T) {
	w := auditWorld(t, sight.WithAudit(nil))
	if f := w.c.As("ada").Live("/admin/pages/report").Push("fail", nil); f.Err != nil {
		t.Fatal(f.Err)
	}
	evs := w.store.Events()
	if len(evs) != 1 || evs[0].Action != "report.export" || evs[0].Outcome != audit.Failure {
		t.Fatalf("the transaction recorded %+v", evs)
	}
	if err := sight.AuditEvent(context.Background(), audit.Event{Action: "x"}); err == nil {
		t.Error("AuditEvent outside a panel request did not fail")
	}
}

func TestSnapshotMetricShowsNoComparison(t *testing.T) {
	now := func(ctx context.Context, _ sight.Range) (sight.ValueResult, error) {
		return sight.ValueResult{Current: 7, Previous: 3}, nil
	}
	w := newWorld(t, sight.WithDashboard(
		sight.ValueMetric("queued", "Queued now", now).Snapshot(),
		sight.ValueMetric("sold", "Sold", now),
	))
	home := w.c.As("ada").Get("/admin")
	if home.Status != http.StatusOK {
		t.Fatalf("dashboard = %d", home.Status)
	}
	card := func(key string) string {
		i := strings.Index(home.Body, `id="w-`+key+`-title"`)
		if i < 0 {
			t.Fatalf("no %s widget", key)
		}
		return home.Body[i : i+strings.Index(home.Body[i:], "</article>")]
	}
	if c := card("queued"); strings.Contains(c, "vs. ") || strings.Contains(c, "widget-delta") {
		t.Errorf("the snapshot widget shows a comparison: %s", c)
	}
	if c := card("sold"); !strings.Contains(c, "vs. ") {
		t.Errorf("a range widget lost its comparison: %s", c)
	}
}
