// Package order sorts sessions for the inbox: those waiting on the user first,
// then finished (idle), then those waiting on background tasks, then busy; within a group by priority, then by the
// longest time in that state.
package order

import (
	"sort"

	"cc-cockpit/internal/session"
)

// Group ranks a state; lower comes first.
func Group(status string) int {
	switch status {
	case session.Waiting:
		return 0
	case session.Idle:
		return 1
	case session.Background:
		return 2
	case session.Busy:
		return 3
	default:
		return 4
	}
}

// Sort orders sessions in place. prio returns a session's priority (1 = high).
func Sort(s []session.Session, prio func(id string) int) {
	sort.SliceStable(s, func(i, j int) bool {
		a, b := s[i], s[j]
		if ga, gb := Group(a.Status), Group(b.Status); ga != gb {
			return ga < gb
		}
		if pa, pb := prio(a.ID), prio(b.ID); pa != pb {
			return pa < pb
		}
		if !a.Since.Equal(b.Since) {
			return a.Since.Before(b.Since) // longer in this state first
		}
		return a.ID < b.ID
	})
}
