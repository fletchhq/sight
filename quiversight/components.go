package quiversight

import _ "github.com/fletchhq/sight/ui"

// Notice is shown in place of jobs, queues, or schedules that cannot be
// read, such as on a driver that cannot list stored jobs.
type Notice struct {
	Text string
}
