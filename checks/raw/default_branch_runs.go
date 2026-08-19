// Copyright 2024 OpenSSF Scorecard Authors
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

package raw

import (
	"errors"
	"fmt"

	"github.com/ossf/scorecard/v5/clients"
)

const defaultBranchRunsLimit = 30

func GetDefaultBranchRuns(c clients.RepoClient) ([]clients.WorkflowRun, error) {
	runs, err := c.ListDefaultBranchWorkflowRuns(defaultBranchRunsLimit)
	if err != nil {
		// Platform not supported, return empty result and do not fail the entire check.
		if errors.Is(err, clients.ErrUnsupportedFeature) {
			return []clients.WorkflowRun{}, nil
		}
		return nil, fmt.Errorf("ListDefaultBranchWorkflowRuns: %w", err)
	}
	return runs, nil
}
