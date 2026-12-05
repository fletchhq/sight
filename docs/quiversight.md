# Quiver jobs in Sight (`sight/quiversight`)

`quiversight` manages a [Quiver](https://github.com/fletchhq/fletch) queue from a Sight panel. It is a plugin with ID `quiver`, in its own package: panels that do not install it do not link it.

```go
q := quiver.New(driver)
panel := sight.New("admin", ...,
	sight.WithPlugins(quiversight.Plugin(q.(quiver.Manager))),
)
mux.Handle(quiversight.StylesheetPath, quiversight.StylesheetHandler())
```

## What it adds

| Where | What |
|---|---|
| Dashboard | Running, pending, failed, and completed job counts (`.Snapshot()` value metrics, linked to the jobs page). |
| `pages/quiver-jobs` | Stored jobs, newest first: state lenses with counts, queue and kind filters, ID, kind, queue, state, attempts, priority, enqueued, started, finished with duration, and the error. Retry (failed, cancelled), Cancel (pending, running), Delete, and Purge of the current filter. |
| `pages/quiver-job?id=` | One job: fields, timeline, tags, meta, the pretty-printed payload (capped at 64 KB), and the full error. |
| `pages/quiver-queues` | Each queue's counts by state with Pause and Resume, and the process's schedules with their next run and Run now. |

Purge never deletes running jobs: the running lens offers no Purge, and the server refuses a running purge before the queue sees it.

## Options

| Option | Default |
|---|---|
| `WithGroup(label)` | `"Jobs"` |
| `WithViewPermission(p)` | `quiver:view` (`DefaultViewPermission`); `""` lets anyone with panel access view |
| `WithManagePermission(p)` | `quiver:manage` (`DefaultManagePermission`); `""` lets viewers change too |
| `WithLimit(n)` | 100 jobs per list |
| `WithStylesheetPath(path)` | `StylesheetPath`, `/_quiver/quiversight.css` |
| `WithPanelPath(path)` | `/admin`, the prefix dashboard widgets link under |
| `WithoutDashboard()` | widgets on |
| `WithAudit(rec)` | the panel's audit trail |

## Access and audit

Pages and widgets need the view permission. Every change needs the manage permission, checked when the button renders and again when its event arrives; buttons are Live events, so the panel's CSRF check covers them. Each change is audited with the acting user, the target, and the outcome (`success`, `failure` with the error, or `denied` with the permission):

| Change | Action | Resource |
|---|---|---|
| Retry, Cancel, Delete | `quiver.job.retry`, `quiver.job.cancel`, `quiver.job.delete` | `quiver/job/<id>` (meta: `job_id`, `kind`, `queue`, `state`) |
| Purge | `quiver.jobs.purge` | `quiver/jobs` (meta: `state`, `queue`, `kind`, `deleted`) |
| Pause, Resume | `quiver.queue.pause`, `quiver.queue.resume` | `quiver/queue/<name>` |
| Run now | `quiver.schedule.run` | `quiver/schedule/<name>` |

Without `WithAudit`, events go to the panel's trail through `sight.AuditEvent`, so a panel with only `WithTxAudit(sight.SQLAudit)` writes them to `fletch_audit_log`.

## Queues that cannot list jobs

A driver that is not a `quiver.AdminDriver`, such as `quiver/sqs`, makes the job methods return `quiver.ErrNotManaged`. The pages then show a notice instead of jobs, the widgets show a dash, and changes fail with that notice and a `failure` audit event. `Plugin(nil)` works the same way, with a notice that no queue is configured.
