package api

import "slices"

var Events = []string{"started", "delivered", "decided", "blocked", "paused", "shipped", "abandoned"}

// Checkpoints recorded before events existed hold a status. Only this one isn't also an event.
const LegacyActive = "active"

func ValidEvent(event string) bool { return slices.Contains(Events, event) }

// StatusAfter returns an empty string for a decision, which leaves the status as it was.
func StatusAfter(event string) string {
	switch event {
	case "started", "delivered", LegacyActive:
		return "active"
	case "decided":
		return ""
	}
	return event
}
