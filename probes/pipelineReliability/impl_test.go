// Copyright 2023 OpenSSF Scorecard Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package pipelineReliability

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ossf/scorecard/v5/checker"
	"github.com/ossf/scorecard/v5/clients"
	"github.com/ossf/scorecard/v5/finding"
	"github.com/ossf/scorecard/v5/probes/internal/utils/uerror"
)

// ── helpers ───────────────────────────────────────────────────────────────────

func strPtr(s string) *string        { return &s }
func timePtr(t time.Time) *time.Time { return &t }

// makeRun returns a completed WorkflowRun with the given conclusion and timestamp.
func makeRun(conclusion string, at time.Time) clients.WorkflowRun {
	status := completedStatus
	return clients.WorkflowRun{
		Status:     &status,
		Conclusion: strPtr(conclusion),
		CreatedAt:  timePtr(at),
	}
}

// makeIncompleteRun returns an in_progress run with no conclusion.
func makeIncompleteRun(at time.Time) clients.WorkflowRun {
	status := "in_progress"
	return clients.WorkflowRun{
		Status:    &status,
		CreatedAt: timePtr(at),
	}
}

// nSuccesses returns n success runs spaced 1 h apart, starting startOffset hours ago.
func nSuccesses(n, startOffset int) []clients.WorkflowRun {
	runs := make([]clients.WorkflowRun, n)
	for i := range runs {
		runs[i] = makeRun(conclusionSuccess,
			time.Now().Add(-time.Duration(startOffset+i)*time.Hour))
	}
	return runs
}

// nFailures returns n failure runs spaced 1 h apart, starting startOffset hours ago.
func nFailures(n, startOffset int) []clients.WorkflowRun {
	runs := make([]clients.WorkflowRun, n)
	for i := range runs {
		runs[i] = makeRun(conclusionFailure,
			time.Now().Add(-time.Duration(startOffset+i)*time.Hour))
	}
	return runs
}

// rawWith wraps a run slice in a minimal RawResults.
func rawWith(runs []clients.WorkflowRun) *checker.RawResults {
	return &checker.RawResults{
		CITestResults: checker.CITestData{DefaultBranchRuns: runs},
	}
}

// ── Test_Run ─────────────────────────────────────────────────────────────────

func Test_Run(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		raw             *checker.RawResults
		wantOutcome     finding.Outcome
		wantMsgContains string
		wantErr         bool
		wantErrIs       error
	}{
		{
			name:      "nil raw results returns error",
			raw:       nil,
			wantErr:   true,
			wantErrIs: uerror.ErrNil,
		},
		{
			name:            "no runs returns NotApplicable",
			raw:             rawWith(nil),
			wantOutcome:     finding.OutcomeNotApplicable,
			wantMsgContains: "no completed default-branch workflow runs found",
		},
		{
			name: "only skipped and neutral returns NotApplicable",
			raw: rawWith([]clients.WorkflowRun{
				makeRun(conclusionSkipped, time.Now().Add(-1*time.Hour)),
				makeRun(conclusionNeutral, time.Now().Add(-2*time.Hour)),
			}),
			wantOutcome:     finding.OutcomeNotApplicable,
			wantMsgContains: "no completed default-branch workflow runs found",
		},
		{
			name: "only in_progress runs returns NotApplicable",
			raw: rawWith([]clients.WorkflowRun{
				makeIncompleteRun(time.Now().Add(-1 * time.Hour)),
				makeIncompleteRun(time.Now().Add(-2 * time.Hour)),
			}),
			wantOutcome:     finding.OutcomeNotApplicable,
			wantMsgContains: "no completed default-branch workflow runs found",
		},
		{
			name:            "all runs succeed returns True",
			raw:             rawWith(nSuccesses(5, 1)),
			wantOutcome:     finding.OutcomeTrue,
			wantMsgContains: "5 out of 5 recent default-branch runs succeeded (100%, threshold 80%)",
		},
		{
			// 4/5 = 80.0%; ratio < 0.80 is false → OutcomeTrue.
			// Confirms the threshold is >=, not >.
			name: "success ratio exactly at threshold returns True",
			raw: rawWith([]clients.WorkflowRun{
				makeRun(conclusionSuccess, time.Now().Add(-1*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-2*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-3*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-4*time.Hour)),
				makeRun(conclusionFailure, time.Now().Add(-5*time.Hour)),
			}),
			wantOutcome:     finding.OutcomeTrue,
			wantMsgContains: "4 out of 5 recent default-branch runs succeeded (80%, threshold 80%)",
		},
		{
			// 3/5 = 60% < 80% → OutcomeFalse with ratio message.
			name: "success ratio below threshold returns False",
			raw: rawWith([]clients.WorkflowRun{
				makeRun(conclusionSuccess, time.Now().Add(-1*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-2*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-3*time.Hour)),
				makeRun(conclusionFailure, time.Now().Add(-4*time.Hour)),
				makeRun(conclusionFailure, time.Now().Add(-5*time.Hour)),
			}),
			wantOutcome:     finding.OutcomeFalse,
			wantMsgContains: "3 out of 5 recent default-branch runs succeeded (60%, below threshold 80%)",
		},
		{
			// 25 old successes + 5 very recent failures passed in oldest-first order.
			// Run() must sort internally before the streak check fires.
			// Overall 25/30 = 83% (above threshold), but streak takes priority.
			name:            "streak of 5 recent failures triggers False even above ratio threshold",
			raw:             rawWith(append(nSuccesses(25, 5), nFailures(5, 0)...)),
			wantOutcome:     finding.OutcomeFalse,
			wantMsgContains: "default-branch pipeline appears broken: the 5 most recent runs all failed (overall 25/30 succeeded, 83%)",
		},
		{
			// Only 3 runs → len < consecutiveFailureLimit → streak check returns false.
			// Ratio 0/3 = 0% triggers the below-threshold path instead.
			name:            "fewer than limit runs all failing uses ratio not streak",
			raw:             rawWith(nFailures(3, 1)),
			wantOutcome:     finding.OutcomeFalse,
			wantMsgContains: "0 out of 3 recent default-branch runs succeeded (0%, below threshold 80%)",
		},
		{
			// timed_out and cancelled pass through filterRelevantRuns (whitelist)
			// and are counted as failures by isSuccess returning false.
			// 2/5 = 40% → OutcomeFalse.
			name: "timed_out and cancelled count as failures",
			raw: rawWith([]clients.WorkflowRun{
				makeRun(conclusionSuccess, time.Now().Add(-1*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-2*time.Hour)),
				makeRun(conclusionTimedOut, time.Now().Add(-3*time.Hour)),
				makeRun(conclusionTimedOut, time.Now().Add(-4*time.Hour)),
				makeRun(conclusionCancelled, time.Now().Add(-5*time.Hour)),
			}),
			wantOutcome:     finding.OutcomeFalse,
			wantMsgContains: "2 out of 5 recent default-branch runs succeeded (40%, below threshold 80%)",
		},
		{
			// 4 successes + 1 failure = 5 relevant runs; 2 skipped + 2 neutral excluded.
			// 4/5 = 80% → OutcomeTrue. Confirms excluded runs don't inflate denominator.
			name: "skipped and neutral excluded from ratio denominator",
			raw: rawWith([]clients.WorkflowRun{
				makeRun(conclusionSuccess, time.Now().Add(-1*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-2*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-3*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-4*time.Hour)),
				makeRun(conclusionFailure, time.Now().Add(-5*time.Hour)),
				makeRun(conclusionSkipped, time.Now().Add(-6*time.Hour)),
				makeRun(conclusionSkipped, time.Now().Add(-7*time.Hour)),
				makeRun(conclusionNeutral, time.Now().Add(-8*time.Hour)),
				makeRun(conclusionNeutral, time.Now().Add(-9*time.Hour)),
			}),
			wantOutcome:     finding.OutcomeTrue,
			wantMsgContains: "4 out of 5 recent default-branch runs succeeded (80%, threshold 80%)",
		},
		{
			// 3 completed successes + 2 in_progress → only 3 relevant.
			// 3/3 = 100% → OutcomeTrue.
			name: "in_progress runs are ignored",
			raw: rawWith([]clients.WorkflowRun{
				makeRun(conclusionSuccess, time.Now().Add(-1*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-2*time.Hour)),
				makeRun(conclusionSuccess, time.Now().Add(-3*time.Hour)),
				makeIncompleteRun(time.Now().Add(-4 * time.Hour)),
				makeIncompleteRun(time.Now().Add(-5 * time.Hour)),
			}),
			wantOutcome:     finding.OutcomeTrue,
			wantMsgContains: "3 out of 3 recent default-branch runs succeeded (100%, threshold 80%)",
		},
		{
			// 25 most-recent runs are successes (hours 1–25); 10 oldest are failures
			// (hours 26–35): 35 relevant runs total.
			// After sort + cap: working set = 25 successes + 5 failures = 30 runs.
			// Without the cap: ratio = 25/35 ≈ 71% → False.
			// With the cap:    ratio = 25/30 ≈ 83% → True.
			// This test verifies that the cap is applied on the post-filter runs and
			// that the denominator is the capped working-set size (30), not total history.
			name:            "cap at 30 excludes oldest runs from ratio",
			raw:             rawWith(append(nSuccesses(25, 1), nFailures(10, 26)...)),
			wantOutcome:     finding.OutcomeTrue,
			wantMsgContains: "25 out of 30 recent default-branch runs succeeded (83%, threshold 80%)",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			findings, probeName, err := Run(tt.raw)

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				if tt.wantErrIs != nil && !errors.Is(err, tt.wantErrIs) {
					t.Errorf("error = %v; want wrapped %v", err, tt.wantErrIs)
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if probeName != Probe {
				t.Errorf("probe name = %q; want %q", probeName, Probe)
			}
			if len(findings) != 1 {
				t.Fatalf("findings count = %d; want 1", len(findings))
			}

			got := findings[0]
			if got.Outcome != tt.wantOutcome {
				t.Errorf("outcome = %v; want %v", got.Outcome, tt.wantOutcome)
			}
			if tt.wantMsgContains != "" && !strings.Contains(got.Message, tt.wantMsgContains) {
				t.Errorf("message:\n  got:  %q\n  want: %q", got.Message, tt.wantMsgContains)
			}
		})
	}
}

// ── Test_filterRelevantRuns ───────────────────────────────────────────────────

func Test_filterRelevantRuns(t *testing.T) {
	t.Parallel()

	now := time.Now()

	tests := []struct {
		name    string
		input   []clients.WorkflowRun
		wantLen int
	}{
		{
			name:    "empty input",
			input:   nil,
			wantLen: 0,
		},
		{
			name: "skipped and neutral excluded",
			input: []clients.WorkflowRun{
				makeRun(conclusionSkipped, now.Add(-1*time.Hour)),
				makeRun(conclusionNeutral, now.Add(-2*time.Hour)),
			},
			wantLen: 0,
		},
		{
			name:    "in_progress excluded",
			input:   []clients.WorkflowRun{makeIncompleteRun(now.Add(-1 * time.Hour))},
			wantLen: 0,
		},
		{
			name: "nil Status excluded",
			input: []clients.WorkflowRun{
				{Status: nil, Conclusion: strPtr(conclusionSuccess), CreatedAt: timePtr(now)},
			},
			wantLen: 0,
		},
		{
			name: "nil Conclusion excluded",
			input: []clients.WorkflowRun{
				{Status: strPtr(completedStatus), Conclusion: nil, CreatedAt: timePtr(now)},
			},
			wantLen: 0,
		},
		{
			// All four whitelisted conclusions must pass through.
			name: "success failure timed_out cancelled all kept",
			input: []clients.WorkflowRun{
				makeRun(conclusionSuccess, now.Add(-1*time.Hour)),
				makeRun(conclusionFailure, now.Add(-2*time.Hour)),
				makeRun(conclusionTimedOut, now.Add(-3*time.Hour)),
				makeRun(conclusionCancelled, now.Add(-4*time.Hour)),
			},
			wantLen: 4,
		},
		{
			// Unknown conclusions (e.g. future API additions) are excluded
			// by the conservative whitelist default case in the switch.
			name: "unknown conclusion excluded",
			input: []clients.WorkflowRun{
				makeRun("action_required", now.Add(-1*time.Hour)),
				makeRun(conclusionSuccess, now.Add(-2*time.Hour)),
			},
			wantLen: 1,
		},
		{
			// Only success and failure survive; skipped, neutral, and in_progress are stripped.
			name: "mixed input keeps only relevant runs",
			input: []clients.WorkflowRun{
				makeRun(conclusionSuccess, now.Add(-1*time.Hour)),
				makeRun(conclusionSkipped, now.Add(-2*time.Hour)),
				makeRun(conclusionFailure, now.Add(-3*time.Hour)),
				makeRun(conclusionNeutral, now.Add(-4*time.Hour)),
				makeIncompleteRun(now.Add(-5 * time.Hour)),
			},
			wantLen: 2,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := filterRelevantRuns(tt.input)
			if len(got) != tt.wantLen {
				t.Errorf("len = %d; want %d", len(got), tt.wantLen)
			}
		})
	}
}

// ── Test_isSuccess ────────────────────────────────────────────────────────────

func Test_isSuccess(t *testing.T) {
	t.Parallel()

	now := time.Now()

	tests := []struct {
		name string
		run  clients.WorkflowRun
		want bool
	}{
		{
			name: "success returns true",
			run:  makeRun(conclusionSuccess, now),
			want: true,
		},
		{
			name: "failure returns false",
			run:  makeRun(conclusionFailure, now),
			want: false,
		},
		{
			name: "timed_out returns false",
			run:  makeRun(conclusionTimedOut, now),
			want: false,
		},
		{
			name: "cancelled returns false",
			run:  makeRun(conclusionCancelled, now),
			want: false,
		},
		{
			name: "nil conclusion returns false",
			run:  clients.WorkflowRun{Status: strPtr(completedStatus), Conclusion: nil},
			want: false,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := isSuccess(tt.run); got != tt.want {
				t.Errorf("isSuccess() = %v; want %v", got, tt.want)
			}
		})
	}
}

// ── Test_hasConsecutiveFailureStreak ─────────────────────────────────────────

func Test_hasConsecutiveFailureStreak(t *testing.T) {
	t.Parallel()

	now := time.Now()

	tests := []struct {
		name              string
		sortedNewestFirst []clients.WorkflowRun
		limit             int
		want              bool
	}{
		{
			name:              "empty slice returns false",
			sortedNewestFirst: nil,
			limit:             consecutiveFailureLimit,
			want:              false,
		},
		{
			// len(3) < limit(5) → immediate false, no iteration.
			name: "fewer runs than limit returns false",
			sortedNewestFirst: []clients.WorkflowRun{
				makeRun(conclusionFailure, now.Add(-1*time.Hour)),
				makeRun(conclusionFailure, now.Add(-2*time.Hour)),
				makeRun(conclusionFailure, now.Add(-3*time.Hour)),
			},
			limit: consecutiveFailureLimit,
			want:  false,
		},
		{
			// Boundary: exactly limit failures → true.
			name: "exactly limit consecutive failures returns true",
			sortedNewestFirst: []clients.WorkflowRun{
				makeRun(conclusionFailure, now.Add(-1*time.Hour)),
				makeRun(conclusionFailure, now.Add(-2*time.Hour)),
				makeRun(conclusionFailure, now.Add(-3*time.Hour)),
				makeRun(conclusionFailure, now.Add(-4*time.Hour)),
				makeRun(conclusionFailure, now.Add(-5*time.Hour)),
			},
			limit: consecutiveFailureLimit,
			want:  true,
		},
		{
			// Success at index 0 (most recent) short-circuits immediately.
			name: "success at index 0 breaks streak",
			sortedNewestFirst: []clients.WorkflowRun{
				makeRun(conclusionSuccess, now.Add(-1*time.Hour)),
				makeRun(conclusionFailure, now.Add(-2*time.Hour)),
				makeRun(conclusionFailure, now.Add(-3*time.Hour)),
				makeRun(conclusionFailure, now.Add(-4*time.Hour)),
				makeRun(conclusionFailure, now.Add(-5*time.Hour)),
			},
			limit: consecutiveFailureLimit,
			want:  false,
		},
		{
			// Success buried at index 2 (mid-window) still breaks the streak.
			name: "success within first limit entries breaks streak",
			sortedNewestFirst: []clients.WorkflowRun{
				makeRun(conclusionFailure, now.Add(-1*time.Hour)),
				makeRun(conclusionFailure, now.Add(-2*time.Hour)),
				makeRun(conclusionSuccess, now.Add(-3*time.Hour)),
				makeRun(conclusionFailure, now.Add(-4*time.Hour)),
				makeRun(conclusionFailure, now.Add(-5*time.Hour)),
			},
			limit: consecutiveFailureLimit,
			want:  false,
		},
		{
			// 10 failures, limit 5 → only first 5 checked; all fail → true.
			// Confirms the function does not require every run to have failed.
			name: "more than limit failures triggers streak",
			sortedNewestFirst: func() []clients.WorkflowRun {
				runs := make([]clients.WorkflowRun, 10)
				for i := range runs {
					runs[i] = makeRun(conclusionFailure,
						now.Add(-time.Duration(i+1)*time.Hour))
				}
				return runs
			}(),
			limit: consecutiveFailureLimit,
			want:  true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := hasConsecutiveFailureStreak(tt.sortedNewestFirst, tt.limit)
			if got != tt.want {
				t.Errorf("hasConsecutiveFailureStreak() = %v; want %v", got, tt.want)
			}
		})
	}
}
