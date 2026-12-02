/*
Copyright 2024 The Vitess Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package release

import (
	"fmt"
	"strings"

	"github.com/vitessio/vitess-releaser/go/releaser"
)

func VtopManualUpdateMessage(state *releaser.State) []string {
	vtopHeadReleaseBranch := state.Issue.VtopBackToDevMode.URL

	// The steps in the 'release' section are sequential, it is therefor not possible to not have a back to dev mode PR.
	// Unless, there was a bug/issue or the release team manually modified the release issue.
	// In which case we default to the release branch:
	if state.Issue.VtopBackToDevMode.URL == "" {
		vtopHeadReleaseBranch = state.VtOpRelease.ReleaseBranch
	}

	msg := []string{
		fmt.Sprintf("The release Pull Request already updated the vitess-operator test code on '%s'.", state.VtOpRelease.ReleaseBranch),
	}

	if !state.VtOpRelease.IsLatestRelease {
		return append(msg, "There is nothing to update by hand for this release.")
	}

	nextVitessMajorRelease := releaser.FindNextMajorRelease(state.VitessRelease.MajorRelease)

	return append(msg, []string{
		"",
		"We need to make manual changes to the vitess-operator code on 'main' to use the newest releases.",
		"",
		"Add the following changes to 'main' by creating a new PR:",
		fmt.Sprintf("\t- In the file './test/endtoend/operator/101_initial_cluster.yaml', we must use 'vitess/lite:v%s', keeping each image's MySQL flavor (as in 'vitess/lite:v%s-mysql80').", strings.ToLower(state.VitessRelease.Release), strings.ToLower(state.VitessRelease.Release)),
		fmt.Sprintf("\t- Copy the 'operator-latest.yaml' file from the HEAD of '%s' into main's 'operator/operator.yaml'.", vtopHeadReleaseBranch),
		"\t- Once copied, modify 'operator/operator.yaml' with the following:",
		"\t\t- Remove the change that adds 'imagePullPolicy: Never'",
		fmt.Sprintf("\t\t- Update the image 'vitess-operator-pr:latest' to use 'planetscale/vitess-operator:v%s'.", strings.ToLower(state.Issue.VtopRelease)),
		"\t- In the file './test/endtoend/upgrade_test.sh' there are two 'verifyVtGateVersion' calls:",
		fmt.Sprintf("\t\t- The first one must use '%s'.", strings.ToLower(state.VitessRelease.Release)),
		fmt.Sprintf("\t\t- The second one must use '%s'.", nextVitessMajorRelease),
		fmt.Sprintf("\t- Every other 'verifyVtGateVersion' call in the './test/endtoend/*.sh' scripts must use '%s'.", nextVitessMajorRelease),
	}...)
}
