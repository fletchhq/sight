package kitchensink

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/fletchhq/fletch/quiver"
)

// The job kinds of the demo queue.
type (
	WelcomeMail struct {
		To       string `json:"to"`
		Template string `json:"template"`
	}
	MonthlyReport struct {
		Month string   `json:"month"`
		Teams []string `json:"teams"`
	}
	InvoiceSync struct {
		Account int64  `json:"account"`
		Since   string `json:"since"`
	}
	WebhookDelivery struct {
		URL   string         `json:"url"`
		Event string         `json:"event"`
		Data  map[string]any `json:"data"`
	}
	ImageResize struct {
		Key   string `json:"key"`
		Width int    `json:"width"`
	}
)

func (WelcomeMail) Kind() string     { return "mail.welcome" }
func (MonthlyReport) Kind() string   { return "report.monthly" }
func (InvoiceSync) Kind() string     { return "invoice.sync" }
func (WebhookDelivery) Kind() string { return "webhook.deliver" }
func (ImageResize) Kind() string     { return "image.resize" }

// DemoJobs returns an in-memory queue seeded with jobs in every state on
// four queues, a paused media queue, and two schedules, for the Jobs
// pages. No worker runs it, so its running job stays running, pending jobs
// stay pending, and nothing outlives the process.
func DemoJobs(ctx context.Context, now time.Time) (quiver.Queue, error) {
	var back atomic.Int64
	clock := func() time.Time { return time.Now().Add(-time.Duration(back.Load())) }
	d := quiver.NewMemoryDriver()
	q := quiver.New(d, quiver.WithClock(clock), quiver.WithDefaultMaxAttempts(5))
	m := q.(quiver.Manager)
	at := func(ago time.Duration) time.Time {
		back.Store(int64(ago))
		return now.Add(-ago)
	}
	enqueue := func(ago time.Duration, args quiver.JobArgs, opts ...quiver.EnqueueOption) (string, error) {
		at(ago)
		ids, err := q.EnqueueRaw(ctx, quiver.NewEnqueueItem(args, opts...))
		if err != nil {
			return "", err
		}
		return ids[0], nil
	}
	claim := func(id, kind string, ago time.Duration) (*quiver.RawJob, error) {
		t := at(ago)
		j, err := d.Claim(ctx, quiver.ClaimRequest{Kinds: []string{kind}, Now: t, LeaseUntil: now.Add(100 * 365 * 24 * time.Hour)})
		if err == nil && (j == nil || j.ID != id) {
			err = fmt.Errorf("kitchensink: seeding claimed the wrong job for %s", id)
		}
		return j, err
	}
	finish := func(args quiver.JobArgs, ago, took time.Duration, fail string, opts ...quiver.EnqueueOption) error {
		id, err := enqueue(ago+time.Minute, args, opts...)
		if err != nil {
			return err
		}
		j, err := claim(id, args.Kind(), ago)
		if err != nil {
			return err
		}
		if fail != "" {
			return d.Bury(ctx, j, at(ago-took), fail)
		}
		return d.Ack(ctx, j, at(ago-took))
	}
	steps := []func() error{
		func() error {
			return finish(InvoiceSync{Account: 1042, Since: "2026-11-01"}, 3*time.Hour, 2300*time.Millisecond, "", quiver.OnQueue("billing"), quiver.Tags("acme"))
		},
		func() error {
			return finish(WelcomeMail{To: "grace@example.com", Template: "welcome-v2"}, 2*time.Hour, 340*time.Millisecond, "", quiver.OnQueue("mail"))
		},
		func() error {
			return finish(ImageResize{Key: "products/anchor.png", Width: 640}, 95*time.Minute, 1800*time.Millisecond, "", quiver.OnQueue("media"))
		},
		func() error {
			return finish(WebhookDelivery{URL: "https://hooks.example.com/orders", Event: "order.paid", Data: map[string]any{"order": "10412", "total_cents": 4599}},
				40*time.Minute, 30*time.Second, "POST https://hooks.example.com/orders: 502 Bad Gateway",
				quiver.OnQueue("billing"), quiver.Priority(1), quiver.Meta("tenant", "acme"), quiver.Unique("hook:10412"))
		},
		func() error {
			return finish(ImageResize{Key: "uploads/broken.jpg", Width: 1280}, 25*time.Minute, 120*time.Millisecond,
				"image: decode uploads/broken.jpg: unexpected EOF\n\tat images.Resize (images/resize.go:88)\n\tat main.resizeWorker (worker.go:41)", quiver.OnQueue("media"))
		},
		func() error {
			id, err := enqueue(6*time.Minute, MonthlyReport{Month: "2026-11", Teams: []string{"sales", "support", "ops"}}, quiver.Timeout(15*time.Minute))
			if err == nil {
				_, err = claim(id, MonthlyReport{}.Kind(), 4*time.Minute)
			}
			return err
		},
		func() error {
			_, err := enqueue(3*time.Minute, WelcomeMail{To: "linus@example.com", Template: "welcome-v2"}, quiver.OnQueue("mail"), quiver.Tags("signup"))
			return err
		},
		func() error {
			_, err := enqueue(2*time.Minute, InvoiceSync{Account: 2210, Since: "2026-12-01"}, quiver.OnQueue("billing"), quiver.Priority(1), quiver.In(2*time.Hour))
			return err
		},
		func() error {
			_, err := enqueue(time.Minute, ImageResize{Key: "products/bolt.png", Width: 320}, quiver.OnQueue("media"))
			return err
		},
		func() error {
			id, err := enqueue(30*time.Minute, WelcomeMail{To: "old-signup@example.com", Template: "welcome-v1"}, quiver.OnQueue("mail"))
			if err == nil {
				at(20 * time.Minute)
				err = m.Cancel(ctx, id)
			}
			return err
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return nil, err
		}
	}
	at(0)
	if err := m.PauseQueue(ctx, "media"); err != nil {
		return nil, err
	}
	digest, err := quiver.Cron("0 6 * * *")
	if err != nil {
		return nil, err
	}
	if err := quiver.Schedule(q, "nightly-digest", digest, func() WelcomeMail { return WelcomeMail{To: "team@example.com", Template: "digest"} }, quiver.OnQueue("mail")); err != nil {
		return nil, err
	}
	if err := quiver.Schedule(q, "hourly-invoice-sync", quiver.Interval(time.Hour), func() InvoiceSync { return InvoiceSync{Account: 1042} }, quiver.OnQueue("billing")); err != nil {
		return nil, err
	}
	return q, nil
}
