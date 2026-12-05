package quiversight

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fletchhq/fletch/quiver"
	"github.com/fletchhq/sight"
)

// maxPayload is how much of a job's payload the detail view shows.
const maxPayload = 64 << 10

// JobAction names the job a row or detail button acts on.
type JobAction struct {
	ID string
	p  *plugin
	op string
}

// Authorize needs the manage permission; a refusal is audited.
func (in *JobAction) Authorize(ctx context.Context) error {
	return in.p.authorize(ctx, in.op, jobResource+in.ID, map[string]any{"job_id": in.ID})
}

// stateTone is the badge tone of each state.
func stateTone(s quiver.JobState) string {
	switch s {
	case quiver.JobRunning:
		return "info"
	case quiver.JobCompleted:
		return "success"
	case quiver.JobFailed:
		return "danger"
	case quiver.JobCancelled:
		return "warning"
	}
	return "neutral"
}

func stateLabel(s quiver.JobState) string {
	if s == "" {
		return "All"
	}
	return strings.ToUpper(string(s[:1])) + string(s[1:])
}

func parseState(s string) quiver.JobState {
	for _, st := range quiver.JobStates {
		if string(st) == s {
			return st
		}
	}
	return ""
}

// JobRow is one job as the jobs table shows it.
type JobRow struct {
	ID        string
	Short     string
	Href      string
	Kind      string
	Queue     string
	State     string
	Tone      string
	Attempts  string
	Priority  string
	Enqueued  Stamp
	Started   Stamp
	Finished  Stamp
	Duration  string
	Error     string
	FullError string
	CanRetry  bool
	CanCancel bool
}

// Stamp is a time shown relative to now, with the absolute time as its
// title.
type Stamp struct {
	Text  string
	Title string
}

func stamp(t, now time.Time) Stamp {
	if t.IsZero() {
		return Stamp{Text: "—"}
	}
	return Stamp{Text: ago(t, now), Title: t.UTC().Format("Jan 2, 2006 15:04:05 UTC")}
}

func ago(t, now time.Time) string {
	d := now.Sub(t)
	if d < 0 {
		return "in " + span(-d)
	}
	if d < 5*time.Second {
		return "just now"
	}
	return span(d) + " ago"
}

func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d/time.Second)) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + "d"
}

// duration shows d with three significant figures in the unit that suits
// it: "640µs", "18.2ms", "1.24s", "2m05s".
func duration(d time.Duration) string {
	switch {
	case d <= 0:
		return "0ms"
	case d < time.Millisecond:
		return strconv.FormatInt(d.Microseconds(), 10) + "µs"
	case d < time.Second:
		return sig3(float64(d)/float64(time.Millisecond)) + "ms"
	case d < time.Minute:
		return sig3(d.Seconds()) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m" + pad2(int(d%time.Minute/time.Second)) + "s"
	}
	return strconv.Itoa(int(d/time.Hour)) + "h" + pad2(int(d%time.Hour/time.Minute)) + "m"
}

func sig3(f float64) string {
	switch {
	case f >= 100:
		return strconv.FormatFloat(f, 'f', 0, 64)
	case f >= 10:
		return strconv.FormatFloat(f, 'f', 1, 64)
	}
	return strconv.FormatFloat(f, 'f', 2, 64)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func cut(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

func shortID(id string) string {
	if len(id) <= 10 {
		return id
	}
	return id[:8] + "…"
}

func jobHref(base, id string) string { return base + slugJob + "?id=" + url.QueryEscape(id) }

func jobRow(j *quiver.RawJob, base string, now time.Time) JobRow {
	r := JobRow{
		ID: j.ID, Short: shortID(j.ID), Href: jobHref(base, j.ID), Kind: j.Kind, Queue: j.Queue,
		State: stateLabel(j.State), Tone: stateTone(j.State),
		Attempts: strconv.Itoa(j.Attempt) + "/" + strconv.Itoa(j.MaxAttempts), Priority: strconv.Itoa(j.Priority),
		Enqueued: stamp(j.EnqueuedAt, now), Started: stamp(j.StartedAt, now), Finished: Stamp{Text: "—"},
		Error: cut(j.Error, 72), FullError: j.Error,
		CanRetry:  j.State == quiver.JobFailed || j.State == quiver.JobCancelled,
		CanCancel: j.State == quiver.JobPending || j.State == quiver.JobRunning,
	}
	if j.State.Finished() {
		r.Finished = stamp(j.CompletedAt, now)
	}
	switch {
	case j.State.Finished() && !j.StartedAt.IsZero() && !j.CompletedAt.IsZero():
		r.Duration = duration(j.CompletedAt.Sub(j.StartedAt))
	case j.State == quiver.JobRunning && !j.StartedAt.IsZero():
		r.Duration = "running " + duration(now.Sub(j.StartedAt))
	case j.State == quiver.JobPending && j.ScheduledAt.After(now):
		r.Duration = "due " + ago(j.ScheduledAt, now)
	}
	return r
}

// KV is one row of a key-value list.
type KV struct {
	Label string
	Value string
	Mono  bool
}

// JobDetail is one job as the detail view shows it.
type JobDetail struct {
	Row         JobRow
	Fields      []KV
	Times       []KV
	Tags        []string
	Meta        []KV
	Payload     string
	PayloadNote string
}

func jobDetail(j *quiver.RawJob, base string, now time.Time) JobDetail {
	d := JobDetail{Row: jobRow(j, base, now), Tags: j.Tags}
	opt := func(v string) string {
		if v == "" {
			return "—"
		}
		return v
	}
	d.Fields = []KV{
		{Label: "ID", Value: j.ID, Mono: true},
		{Label: "Kind", Value: j.Kind, Mono: true},
		{Label: "Queue", Value: j.Queue, Mono: true},
		{Label: "State", Value: d.Row.State},
		{Label: "Priority", Value: d.Row.Priority + " (1 is the most urgent)"},
		{Label: "Attempts", Value: d.Row.Attempts, Mono: true},
		{Label: "Schedule", Value: opt(j.Schedule()), Mono: true},
		{Label: "Unique key", Value: opt(j.UniqueKey), Mono: true},
		{Label: "Timeout", Value: durationOr(j.Timeout, "Kind default"), Mono: true},
		{Label: "Trace", Value: opt(j.Trace), Mono: true},
	}
	if j.UniqueFor > 0 {
		d.Fields = append(d.Fields, KV{Label: "Unique for", Value: duration(j.UniqueFor), Mono: true})
	}
	at := func(label string, t time.Time) {
		s := stamp(t, now)
		v := s.Text
		if s.Title != "" {
			v = s.Title + " (" + s.Text + ")"
		}
		d.Times = append(d.Times, KV{Label: label, Value: v, Mono: true})
	}
	at("Enqueued", j.EnqueuedAt)
	at("Scheduled", j.ScheduledAt)
	at("Started", j.StartedAt)
	at("Finished", j.CompletedAt)
	if d.Row.Duration != "" {
		d.Times = append(d.Times, KV{Label: "Duration", Value: d.Row.Duration, Mono: true})
	}
	if !j.UniqueUntil.IsZero() {
		at("Unique until", j.UniqueUntil)
	}
	for _, k := range slices.Sorted(maps.Keys(j.Meta)) {
		d.Meta = append(d.Meta, KV{Label: k, Value: j.Meta[k], Mono: true})
	}
	d.Payload, d.PayloadNote = payload(j.Payload)
	return d
}

func durationOr(d time.Duration, zero string) string {
	if d <= 0 {
		return zero
	}
	return duration(d)
}

// payload pretty-prints raw JSON, cut to maxPayload bytes on a rune
// boundary. Crest escapes it when it renders.
func payload(raw json.RawMessage) (text, note string) {
	if len(raw) == 0 {
		return "", "This job has no payload."
	}
	var b bytes.Buffer
	out := []byte(raw)
	if err := json.Indent(&b, raw, "", "  "); err != nil {
		note = "The payload is not valid JSON; it is shown as stored."
	} else {
		out = unescapeHTML(b.Bytes())
	}
	if len(out) <= maxPayload {
		return string(out), note
	}
	cut := maxPayload
	for cut > 0 && !utf8.RuneStart(out[cut]) {
		cut--
	}
	return string(out[:cut]), "Showing the first " + sight.FormatCount(maxPayload>>10) + " KB of " + sight.FormatCount(int64(len(out)+1023)>>10) + " KB."
}

// unescapeHTML turns the \u003c, \u003e, and \u0026 escapes encoding/json
// writes for <, >, and & back into those characters, so the payload reads
// as it was sent. An escaped backslash before "u003c" is left alone.
func unescapeHTML(b []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' || i+1 >= len(b) {
			out = append(out, b[i])
			continue
		}
		if b[i+1] == 'u' && i+6 <= len(b) {
			switch string(b[i+2 : i+6]) {
			case "003c":
				out = append(out, '<')
				i += 5
				continue
			case "003e":
				out = append(out, '>')
				i += 5
				continue
			case "0026":
				out = append(out, '&')
				i += 5
				continue
			}
		}
		out = append(out, b[i], b[i+1])
		i++
	}
	return out
}
