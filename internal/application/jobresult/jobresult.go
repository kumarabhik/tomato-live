// Package jobresult defines how a use case run from a durable job reports a
// non-success outcome to whatever runs the job. It lets application services
// ask for "retry later" or "never retry" without importing the queue adapter
// (infrastructure/jobs aliases these types).
package jobresult

import "time"

// PermanentError marks a job that can never succeed (poison/malformed).
type PermanentError struct{ Err error }

func (e *PermanentError) Error() string { return "permanent: " + e.Err.Error() }
func (e *PermanentError) Unwrap() error { return e.Err }

// DeferError asks the runner to run the job again after Delay without
// counting a failure (normal backlog, early timer).
type DeferError struct {
	Delay  time.Duration
	Reason string
}

func (e *DeferError) Error() string { return "deferred: " + e.Reason }
