package timer

import "time"

type Phase int

const (
	PhaseFocus Phase = iota
	PhaseBreak
	PhasePaused
)

func (p Phase) String() string {
	switch p {
	case PhaseFocus:
		return "Focus"
	case PhaseBreak:
		return "Break"
	case PhasePaused:
		return "Paused"
	default:
		return ""
	}
}

type State struct {
	Phase       Phase
	Remaining   time.Duration
	LastPhase   Phase
	ActiveEndAt time.Time
	IsRunning   bool
}
