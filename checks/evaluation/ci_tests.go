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

package evaluation

import (
	"fmt"

	"github.com/ossf/scorecard/v5/checker"
	sce "github.com/ossf/scorecard/v5/errors"
	"github.com/ossf/scorecard/v5/finding"
	"github.com/ossf/scorecard/v5/probes/pipelineReliability"
	"github.com/ossf/scorecard/v5/probes/testsRunInCI"
)

// CITests applies the CI-Tests check policy and returns a CheckResult.
//
// Scoring table:
//
//	CIs exist | pipelineReliability | Score
//	----------+---------------------+--------------------------------
//	Yes       | True                | 10
//	Yes       | False               | proportional from testsRunInCI
//	Yes       | NotApplicable       | proportional from testsRunInCI
//	No        | True                | 5
//	No        | False               | 0
//	No        | NotApplicable       | 0

var errInvalidProbeResults = sce.WithMessage(sce.ErrScorecardInternal, "invalid probe results")

func CITests(name string, findings []finding.Finding, dl checker.DetailLogger) checker.CheckResult {
	expectedProbes := []string{
		pipelineReliability.Probe,
		testsRunInCI.Probe,
	}
	if !finding.UniqueProbesEqual(findings, expectedProbes) {
		return checker.CreateRuntimeErrorResult(name, errInvalidProbeResults)
	}

	// Partition findings by probe.
	var prFindings []finding.Finding
	pipelineOutcome := finding.OutcomeNotApplicable
	var pipelineMsg string

	for _, f := range findings {
		switch f.Probe {
		case testsRunInCI.Probe:
			prFindings = append(prFindings, f)
		case pipelineReliability.Probe:
			pipelineOutcome = f.Outcome
			pipelineMsg = f.Message
		}
	}

	if hasPRs(prFindings) {
		return scoreWithPRs(name, prFindings, pipelineOutcome, pipelineMsg, dl)
	}
	return scoreWithoutPRs(name, pipelineOutcome, pipelineMsg, dl)
}

// scoreWithPRs handles the case where testsRunInCI found at least one merged PR.
//
//	pipelineReliability=True  → 10  (strongest signal: gate confirmed + pipeline healthy)
//	pipelineReliability=False → proportional (pipeline broken; rely solely on PR ratio)
//	pipelineReliability=N/A   → proportional (no pipeline data; rely solely on PR ratio)
func scoreWithPRs(
	name string,
	prFindings []finding.Finding,
	pipelineOutcome finding.Outcome,
	pipelineMsg string,
	dl checker.DetailLogger,
) checker.CheckResult {
	logPRFindings(prFindings, dl)

	if pipelineOutcome == finding.OutcomeTrue {
		dl.Debug(&checker.LogMessage{
			Text: "default-branch pipeline is reliable: " + pipelineMsg,
		})
		return checker.CreateMaxScoreResult(name,
			"CI tests run on all merged PRs and the default-branch pipeline is reliable")
	}

	if pipelineOutcome == finding.OutcomeFalse {
		dl.Warn(&checker.LogMessage{
			Text: "default-branch pipeline is unreliable: " + pipelineMsg,
		})
	}

	score, tested, total := proportionalScore(prFindings)
	reason := fmt.Sprintf("%d out of %d merged PRs checked by a CI test", tested, total)
	return checker.CreateResultWithScore(name, reason, score)
}

// scoreWithoutPRs handles the case where no merged PRs were found.
//
//	pipelineReliability=True  → 5  (partial signal: pipeline healthy but no PR gate data)
//	pipelineReliability=False → 0
//	pipelineReliability=N/A   → 0  (no signal at all)
func scoreWithoutPRs(
	name string,
	pipelineOutcome finding.Outcome,
	pipelineMsg string,
	dl checker.DetailLogger,
) checker.CheckResult {
	switch pipelineOutcome {
	case finding.OutcomeTrue:
		dl.Debug(&checker.LogMessage{
			Text: "default-branch pipeline is reliable: " + pipelineMsg,
		})
		return checker.CreateResultWithScore(name,
			"no pull requests found; default-branch pipeline is reliable",
			checker.MaxResultScore/2) // 5

	case finding.OutcomeFalse:
		dl.Warn(&checker.LogMessage{
			Text: "default-branch pipeline is unreliable: " + pipelineMsg,
		})
		return checker.CreateMinScoreResult(name,
			"no pull requests found; default-branch pipeline is unreliable")

	default: // OutcomeNotApplicable
		return checker.CreateMinScoreResult(name,
			"no pull requests or default-branch workflow runs found")
	}
}

// hasPRs returns true when testsRunInCI found at least one merged PR.
// A single OutcomeNotApplicable finding is the probe's signal for "no PRs found".
func hasPRs(prFindings []finding.Finding) bool {
	if len(prFindings) == 0 {
		return false
	}
	if len(prFindings) == 1 && prFindings[0].Outcome == finding.OutcomeNotApplicable {
		return false
	}
	return true
}

// proportionalScore computes a 0–10 score from the testsRunInCI per-PR findings.
// score = floor(OutcomeTrue count / total * MaxResultScore)
func proportionalScore(prFindings []finding.Finding) (score, tested, total int) {
	total = len(prFindings)
	if total == 0 {
		return 0, 0, 0
	}
	for _, f := range prFindings {
		if f.Outcome == finding.OutcomeTrue {
			tested++
		}
	}
	score = (tested * checker.MaxResultScore) / total
	return score, tested, total
}

// logPRFindings logs each per-PR finding at the appropriate severity.
func logPRFindings(prFindings []finding.Finding, dl checker.DetailLogger) {
	for _, f := range prFindings {
		if f.Outcome == finding.OutcomeFalse {
			dl.Warn(&checker.LogMessage{Text: f.Message})
		} else {
			dl.Debug(&checker.LogMessage{Text: f.Message})
		}
	}
}
