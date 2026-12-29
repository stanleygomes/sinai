// Package core holds what the use cases share: who is calling and what goes
// into the audit log. It imports no database, disk or interface; what it
// needs from them it declares as an interface, where it is used.
package core

import "time"

// Caller is who asks, as the kernel tells.
type Caller struct {
	UID  uint32 `json:"uid"`
	User string `json:"user"`
	// Login is who opened the session, even behind sudo.
	Login   string `json:"login,omitempty"`
	PID     int32  `json:"pid,omitempty"`
	Program string `json:"program,omitempty"`
	// Via is the interface: cli or mcp. The client says it, so it informs
	// and never decides.
	Via string `json:"via,omitempty"`
}

// Event is one line of the audit log.
type Event struct {
	Time time.Time `json:"time"`
	Caller
	Action      string `json:"action"`
	Connection  string `json:"connection,omitempty"`
	Environment string `json:"environment,omitempty"`
	Statement   string `json:"statement,omitempty"`
	Class       string `json:"class,omitempty"`
	// Outcome is started, done, pending, denied or failed.
	Outcome string `json:"outcome"`
	Request int    `json:"request,omitempty"`
	Rows    *int64 `json:"rows,omitempty"`
	Millis  int64  `json:"ms,omitempty"`
	Error   string `json:"error,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// The outcomes.
const (
	Started = "started"
	Done    = "done"
	Pending = "pending"
	Denied  = "denied"
	Failed  = "failed"
)

// Auditor keeps the log. When it fails, nothing else goes on.
type Auditor interface {
	Record(e Event) error
}
