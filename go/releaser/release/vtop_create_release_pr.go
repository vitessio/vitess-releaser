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
	"time"

	"github.com/vitessio/vitess-releaser/go/releaser"
	"github.com/vitessio/vitess-releaser/go/releaser/code_freeze"
	"github.com/vitessio/vitess-releaser/go/releaser/git"
	"github.com/vitessio/vitess-releaser/go/releaser/github"
	"github.com/vitessio/vitess-releaser/go/releaser/logging"
	"github.com/vitessio/vitess-releaser/go/releaser/utils"
)

func VtopCreateReleasePR(state *releaser.State) (*logging.ProgressLogging, func() string) {
	hasGoUpgradePR := strings.HasPrefix(state.Issue.VtopUpdateGolang.URL, "https://")

	pl := &logging.ProgressLogging{
		TotalSteps: 11,
	}

	if hasGoUpgradePR {
		pl.TotalSteps += 2
	}

	var done bool

	var url string

	var commitCount int

	return pl, func() string {
		defer func() {
			state.Issue.VtopCreateReleasePR.Done = done
			state.Issue.VtopCreateReleasePR.URL = url
			pl.NewStepf("Update Issue %s on GitHub", state.IssueLink)
			_, fn := state.UploadIssue()
			issueLink := fn()

			pl.NewStepf("Issue updated, see: %s", issueLink)
		}()

		state.GoToVtOp()
		defer state.GoToVitess()

		// 1. Setup of the vtop codebase
		pl.NewStepf("Fetch from git remote")
		git.CorrectCleanRepo(state.VtOpRelease.Repo)
		git.ResetHard(state.VtOpRelease.Remote, state.VtOpRelease.ReleaseBranch)

		// 2. Check Go Upgrade PR
		// We must ensure that, if any, the golang upgrade PR has been merged
		// otherwise we cannot proceed with the creation of the Release PR.
		if hasGoUpgradePR {
			prNb := github.URLToNb(state.Issue.VtopUpdateGolang.URL)
			pl.NewStepf("Checking if %s is merged. Please merge it if not already done. This step will timeout in 2 minutes.", state.Issue.VtopUpdateGolang.URL)

			timeout := time.After(2 * time.Minute)
		outer:
			for {
				select {
				case <-time.After(5 * time.Second):
					if github.IsPRMerged(state.VtOpRelease.Repo, prNb) {
						break outer
					}
				case <-timeout:
					pl.TotalSteps = 5
					pl.NewStepf("This step has timeout, please merge the Pull Request %s and try again.", state.Issue.VtopUpdateGolang.URL)
					return ""
				}
			}
			pl.NewStepf("PR has been merged")
		}

		// 3. Figuring out the name of the release PR
		releasePRName := fmt.Sprintf("[%s] Release of `v%s`", state.VtOpRelease.ReleaseBranch, state.VtOpRelease.Release)
		if state.Issue.RC > 0 {
			releasePRName = fmt.Sprintf("[%s] Release of `v%s-RC%d`", state.VtOpRelease.ReleaseBranch, state.VtOpRelease.Release, state.Issue.RC)
		}

		// 4. Look for existing PRs
		pl.NewStepf("Look for an existing Release Pull Request named '%s'", releasePRName)

		if _, url = github.FindPR(state.VtOpRelease.Repo, releasePRName); url != "" {
			pl.TotalSteps = 5
			if hasGoUpgradePR {
				pl.TotalSteps += 2
			}

			pl.NewStepf("An opened Release Pull Request was found: %s", url)

			done = true

			return url
		}

		// 5. Create temporary branch for the release
		pl.NewStepf("Create temporary branch from %s", state.VtOpRelease.ReleaseBranch)
		newBranchName := git.FindNewGeneratedBranch(state.VtOpRelease.Remote, state.VtOpRelease.ReleaseBranch, "create-release")

		// 6. Update the vitess golang dependency with the new vitess tag
		pl.NewStepf("Update the golang dependency of vitess to tag %s", strings.ToLower(state.VitessRelease.Release))
		updateVitessDeps(state)

		if !git.CommitAll(fmt.Sprintf("Set vitess golang dependencies to %s", strings.ToLower(state.VitessRelease.Release))) {
			commitCount++

			git.Push(state.VtOpRelease.Remote, newBranchName)
		}

		releaseNameWithRC := releaser.AddRCToReleaseTitle(state.VtOpRelease.Release, state.Issue.RC)
		lowerReleaseName := strings.ToLower(releaseNameWithRC)

		// 7. Update the version file of vtop
		pl.NewStepf("Update version file to %s", lowerReleaseName)
		code_freeze.UpdateVtOpVersionGoFile(lowerReleaseName)

		if !git.CommitAll(fmt.Sprintf("Update the version file to %s", lowerReleaseName)) {
			commitCount++

			git.Push(state.VtOpRelease.Remote, newBranchName)
		}

		// 8. Find out what is the previous release of vitess
		pl.NewStepf("Figuring out what the previous release of vitess is")
		state.GoToVitess()
		vitessPreviousRelease := releaser.FindPreviousRelease(state.VitessRelease.Remote, state.VitessRelease.MajorRelease)
		state.GoToVtOp()

		// 9. Update test code with proper images
		pl.NewStepf("Update vitess-operator test code to use proper images")
		if err := updateVtopTests(vitessPreviousRelease, strings.ToLower(state.VitessRelease.Release)); err != nil {
			utils.BailOut(err, "failed to update the vitess-operator test code")
		}

		if !git.CommitAll("Update test code to use proper image") {
			commitCount++

			git.Push(state.VtOpRelease.Remote, newBranchName)
		}

		if commitCount > 0 {
			// 10. Create the Pull Request
			pl.NewStepf("Create Pull Request")

			pr := github.PR{
				Title:  releasePRName,
				Body:   fmt.Sprintf("This Pull Request contains all the code for the %s release of vtop. You must must squash merge this PR as the resulting commit SHA will be used to tag the release.", lowerReleaseName),
				Branch: newBranchName,
				Base:   state.VtOpRelease.ReleaseBranch,
				Labels: []github.Label{},
			}
			_, url = pr.Create(state.IssueLink, state.VtOpRelease.Repo)
			pl.NewStepf("Pull Request created %s", url)
		} else {
			pl.TotalSteps -= 2
		}

		done = true

		return url
	}
}

func updateVitessDeps(state *releaser.State) {
	if !strings.HasPrefix(state.VitessRelease.Repo, "vitessio/vitess") {
		// bailing out here, since we are doing a release on a fork / testing the vitess releaser
		// the release we did on vitess is not on vitessio/vitess and thus updating the deps of
		// vtop to the new release of vitess will fail
		return
	}

	currentReleaseSlice := strings.Split(state.VitessRelease.Release, ".")
	if len(currentReleaseSlice) != 3 {
		utils.BailOut(nil, "could not parse the version.go in vitessio/vitess, output: %s", state.VitessRelease.Release)
	}

	utils.Exec("go", "get", "-u", fmt.Sprintf("vitess.io/vitess@v0.%s.%s", currentReleaseSlice[0], strings.ToLower(currentReleaseSlice[2])))
	utils.Exec("go", "mod", "tidy")
}
