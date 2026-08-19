// Copyright 2022 OpenSSF Scorecard Authors
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
package evaluation

import (
	"testing"

	"github.com/ossf/scorecard/v5/checker"
	"github.com/ossf/scorecard/v5/finding"
	scut "github.com/ossf/scorecard/v5/utests"
)

// Tip: If you add new findings to this test, also
// add a unit test to the probes with the same findings.
func TestCITests(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		findings []finding.Finding
		result   scut.TestReturn
	}{
		// ── A=No, B=NotApplicable → 0 ─────────────────────────────────────────────
		{
			name: "No PRs, no pipeline data → score 0",
			findings: []finding.Finding{
				{
					Probe:   "testsRunInCI",
					Outcome: finding.OutcomeNotApplicable,
					Message: "no pull requests found",
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeNotApplicable,
					Message: "no pipeline data",
				},
			},
			result: scut.TestReturn{
				Score: 0,
			},
		},
		// ── A=No, B=False → 0 ────────────────────────────────────────────────────
		{
			name: "No PRs, pipeline unreliable → score 0",
			findings: []finding.Finding{
				{
					Probe:   "testsRunInCI",
					Outcome: finding.OutcomeNotApplicable,
					Message: "no pull requests found",
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeFalse,
					Message: "pipeline unreliable",
				},
			},
			result: scut.TestReturn{
				Score:        0,
				NumberOfWarn: 1, // pipeline warn
			},
		},
		// ── A=No, B=True → 5 ─────────────────────────────────────────────────────
		{
			name: "No PRs, pipeline reliable → score 5",
			findings: []finding.Finding{
				{
					Probe:   "testsRunInCI",
					Outcome: finding.OutcomeNotApplicable,
					Message: "no pull requests found",
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeTrue,
					Message: "pipeline reliable",
				},
			},
			result: scut.TestReturn{
				Score:         5,
				NumberOfDebug: 1, // pipeline debug
			},
		},
		// ── A=Yes, B=True → always 10 regardless of PR ratio ─────────────────────
		{
			name: "Has CI tests. 1 tested out of 1 merged, pipeline reliable → 10",
			findings: []finding.Finding{
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 1, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeTrue,
					Message: "pipeline reliable",
				},
			},
			result: scut.TestReturn{
				Score:         10,
				NumberOfDebug: 2, // 1 PR True debug + 1 pipeline debug
			},
		},
		{
			name: "Has CI tests. 3 tested out of 4 merged, pipeline reliable → 10",
			findings: []finding.Finding{
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 1, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 2, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 3, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeFalse,
					Message:  "merged PR 4 without CI test at HEAD",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeTrue,
					Message: "pipeline reliable",
				},
			},
			result: scut.TestReturn{
				Score:         10, // pipeline=True overrides proportional
				NumberOfDebug: 4,  // 3 PR True debug + 1 pipeline debug
				NumberOfWarn:  1,  // 1 PR False warn
			},
		},
		// ── A=Yes, B=False → proportional ────────────────────────────────────────
		{
			name: "Has CI tests. 3 tested out of 4 merged, pipeline unreliable → proportional 7",
			findings: []finding.Finding{
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 1, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 2, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 3, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeFalse,
					Message:  "merged PR 4 without CI test at HEAD",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeFalse,
					Message: "pipeline unreliable",
				},
			},
			result: scut.TestReturn{
				Score:         7,
				NumberOfDebug: 3, // 3 PR True debug
				NumberOfWarn:  2, // 1 PR False warn + 1 pipeline warn
			},
		},
		{
			name: "No CI tests on merged PRs, pipeline unreliable → score 0",
			findings: []finding.Finding{
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeFalse,
					Message:  "merged PR 1 without CI test at HEAD: 1",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeFalse,
					Message:  "merged PR 2 without CI test at HEAD: 1",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeFalse,
					Message:  "merged PR 3 without CI test at HEAD: 1",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeFalse,
					Message: "pipeline unreliable",
				},
			},
			result: scut.TestReturn{
				Score:        0,
				NumberOfWarn: 4, // 3 PR False warn + 1 pipeline warn
			},
		},
		// ── A=Yes, B=NotApplicable → proportional ────────────────────────────────
		{
			name: "Has CI tests. 1 tested out of 1 merged, no pipeline data → proportional 10",
			findings: []finding.Finding{
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 1, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeNotApplicable,
					Message: "no pipeline data",
				},
			},
			result: scut.TestReturn{
				Score:         10,
				NumberOfDebug: 1, // 1 PR True debug; pipeline NA logs nothing
			},
		},
		{
			name: "Has CI tests. 3 tested out of 4 merged, no pipeline data → proportional 7",
			findings: []finding.Finding{
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 1, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 2, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeTrue,
					Message:  "CI test found: pr: 3, context: e2e",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeFalse,
					Message:  "merged PR 4 without CI test at HEAD",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeNotApplicable,
					Message: "no pipeline data",
				},
			},
			result: scut.TestReturn{
				Score:         7,
				NumberOfDebug: 3, // 3 PR True debug
				NumberOfWarn:  1, // 1 PR False warn; pipeline NA logs nothing
			},
		},
		{
			name: "No CI tests on merged PRs, no pipeline data → score 0",
			findings: []finding.Finding{
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeFalse,
					Message:  "merged PR 1 without CI test at HEAD: 1",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeFalse,
					Message:  "merged PR 2 without CI test at HEAD: 1",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:    "testsRunInCI",
					Outcome:  finding.OutcomeFalse,
					Message:  "merged PR 3 without CI test at HEAD: 1",
					Location: &finding.Location{Type: 4},
				},
				{
					Probe:   "pipelineReliability",
					Outcome: finding.OutcomeNotApplicable,
					Message: "no pipeline data",
				},
			},
			result: scut.TestReturn{
				Score:        0,
				NumberOfWarn: 3, // 3 PR False warn; pipeline NA logs nothing
			},
		},
		// ── Invalid probe set → runtime error ────────────────────────────────────
		{
			name: "invalid probe set → runtime error",
			findings: []finding.Finding{
				{
					Probe:   "unknownProbe",
					Outcome: finding.OutcomeTrue,
				},
			},
			result: scut.TestReturn{
				Error: errInvalidProbeResults,
				Score: checker.InconclusiveResultScore,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dl := scut.TestDetailLogger{}
			got := CITests(tt.name, tt.findings, &dl)
			scut.ValidateTestReturn(t, tt.name, &tt.result, &got, &dl)
		})
	}
}
