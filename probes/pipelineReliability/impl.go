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
	"embed"
	"fmt"
	"sort"
	"time"

	"github.com/ossf/scorecard/v5/checker"
	"github.com/ossf/scorecard/v5/clients"
	"github.com/ossf/scorecard/v5/finding"
	"github.com/ossf/scorecard/v5/internal/checknames"
	"github.com/ossf/scorecard/v5/internal/probes"
	"github.com/ossf/scorecard/v5/probes/internal/utils/uerror"
)

func init() { probes.MustRegister(Probe, Run, []checknames.CheckName{checknames.CITests}) }

//go:embed *.yml
var fs embed.FS

const (
	Probe = "pipelineReliability"

	// windowSize is the number of most-recent relevant (non-skipped/neutral)
	// runs over which the success ratio is computed.
	windowSize = 30

	// reliabilityThreshold is the minimum ratio of successful default-branch
	// runs required for the pipeline to be considered reliable (80%).
	reliabilityThreshold = 0.80

	// consecutiveFailureLimit is the number of most-recent consecutive
	// non-successful runs that, on its own, marks the pipeline unreliable.
	consecutiveFailureLimit = 5

	// completedStatus is the workflow run status indicating the run finished.
	completedStatus = "completed"

	// Workflow run conclusions.
	conclusionSuccess   = "success"
	conclusionFailure   = "failure"
	conclusionSkipped   = "skipped"
	conclusionNeutral   = "neutral"
	conclusionTimedOut  = "timed_out"
	conclusionCancelled = "cancelled"
)

func Run(raw *checker.RawResults) ([]finding.Finding, string, error) {
	if raw == nil {
		return nil, "", fmt.Errorf("%w: raw", uerror.ErrNil)
	}

	runs := raw.CITestResults.DefaultBranchRuns

	// Step 1: Filter — keep only completed runs with a known meaningful
	// conclusion (success, failure, timed_out, cancelled).
	// Skipped, neutral, unknown conclusions, and incomplete runs are excluded.
	relevant := filterRelevantRuns(runs)

	if len(relevant) == 0 {
		f, err := finding.NewWith(fs, Probe,
			"no completed default-branch workflow runs found", nil,
			finding.OutcomeNotApplicable)
		if err != nil {
			return nil, Probe, fmt.Errorf("create finding: %w", err)
		}
		return []finding.Finding{*f}, Probe, nil
	}

	// Step 2: Sort newest-first so the cap and streak check are well-defined.
	sort.SliceStable(relevant, func(i, j int) bool {
		return runCreatedAt(relevant[i]).After(runCreatedAt(relevant[j]))
	})

	// Step 3: Cap at windowSize to form the working set.
	// Denominator = min(windowSize, len(relevant)).
	working := relevant
	if len(relevant) > windowSize {
		working = relevant[:windowSize]
	}

	total := len(working)
	succeeded := 0
	for i := range working {
		if isSuccess(working[i]) {
			succeeded++
		}
	}

	ratio := float64(succeeded) / float64(total)

	// Criterion 1: the most recent consecutiveFailureLimit runs (from the
	// working set) are all non-successful.
	brokenStreak := hasConsecutiveFailureStreak(working, consecutiveFailureLimit)

	// Criterion 2: overall success ratio below threshold.
	belowRatio := ratio < reliabilityThreshold

	outcome := finding.OutcomeTrue
	var msg string
	switch {
	case brokenStreak:
		outcome = finding.OutcomeFalse
		msg = fmt.Sprintf(
			"default-branch pipeline appears broken: the %d most recent runs all failed "+
				"(overall %d/%d succeeded, %.0f%%)",
			consecutiveFailureLimit, succeeded, total, ratio*100,
		)
	case belowRatio:
		outcome = finding.OutcomeFalse
		msg = fmt.Sprintf(
			"%d out of %d recent default-branch runs succeeded (%.0f%%, below threshold %.0f%%)",
			succeeded, total, ratio*100, reliabilityThreshold*100,
		)
	default:
		msg = fmt.Sprintf(
			"%d out of %d recent default-branch runs succeeded (%.0f%%, threshold %.0f%%)",
			succeeded, total, ratio*100, reliabilityThreshold*100,
		)
	}

	f, err := finding.NewWith(fs, Probe, msg, nil, outcome)
	if err != nil {
		return nil, Probe, fmt.Errorf("create finding: %w", err)
	}

	return []finding.Finding{*f}, Probe, nil
}

// filterRelevantRuns returns only completed runs whose conclusion is one of
// the four known meaningful conclusions: success, failure, timed_out, cancelled.
// This is a conservative whitelist: skipped, neutral, unknown conclusions, and
// incomplete runs are all excluded.
func filterRelevantRuns(runs []clients.WorkflowRun) []clients.WorkflowRun {
	relevant := make([]clients.WorkflowRun, 0, len(runs))
	for i := range runs {
		r := runs[i]
		if r.Status == nil || *r.Status != completedStatus {
			continue
		}
		if r.Conclusion == nil {
			continue
		}
		switch *r.Conclusion {
		case conclusionSuccess, conclusionFailure, conclusionTimedOut, conclusionCancelled:
			relevant = append(relevant, r)
			// skipped, neutral, and any unknown conclusions are excluded by default
		}
	}
	return relevant
}

// isSuccess reports whether a run's conclusion is a success. Timeouts and
// cancellations are treated as failures (unreliable signals).
func isSuccess(r clients.WorkflowRun) bool {
	return r.Conclusion != nil && *r.Conclusion == conclusionSuccess
}

// hasConsecutiveFailureStreak reports whether the first `limit` runs
// (assumed sorted newest-first) are all non-successful. Returns false if
// there are fewer than `limit` runs.
func hasConsecutiveFailureStreak(sortedNewestFirst []clients.WorkflowRun, limit int) bool {
	if len(sortedNewestFirst) < limit {
		return false
	}
	for i := 0; i < limit; i++ {
		if isSuccess(sortedNewestFirst[i]) {
			return false
		}
	}
	return true
}

// runCreatedAt safely returns a run's creation time (zero time if nil).
func runCreatedAt(r clients.WorkflowRun) time.Time {
	if r.CreatedAt == nil {
		return time.Time{}
	}
	return *r.CreatedAt
}
