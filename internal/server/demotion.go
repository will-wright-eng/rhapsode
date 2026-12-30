package server

import "time"

type demotion struct {
	to    string
	after time.Duration
}

var demotions = map[string]demotion{
	"active":  {"paused", 14 * day},
	"blocked": {"paused", 30 * day},
	"paused":  {"abandoned", 60 * day},
}

func demote(status string, reported, lastCheckpoint, now time.Time) (string, time.Time) {
	since, idle := reported, lastCheckpoint
	for {
		next, ok := demotions[status]
		if !ok || now.Sub(idle) < next.after {
			return status, since
		}
		idle = idle.Add(next.after)
		status, since = next.to, idle
	}
}
