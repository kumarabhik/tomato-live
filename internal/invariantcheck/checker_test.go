package invariantcheck

import "testing"

func TestReportViolationAndPendingSemantics(t *testing.T) {
	r := Report{Results: []Result{{Status: Pass}, {Status: Pending}, {Status: Violation}}}
	if !r.HasViolations() {
		t.Fatal("violation was not surfaced")
	}
	r.Results[2].Status = Pass
	if r.HasViolations() {
		t.Fatal("pass-only report has violations")
	}
}
