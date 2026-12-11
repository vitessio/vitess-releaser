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

package pre_release

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/vitessio/vitess-releaser/go/releaser"
	"github.com/vitessio/vitess-releaser/go/releaser/code_freeze"
	"github.com/vitessio/vitess-releaser/go/releaser/git"
	"github.com/vitessio/vitess-releaser/go/releaser/github"
	"github.com/vitessio/vitess-releaser/go/releaser/logging"
	"github.com/vitessio/vitess-releaser/go/releaser/utils"
)

const (
	examplesOperator = "./examples/operator"
	//examplesCompose  = "./examples/compose/"
)

func CreateReleasePR(state *releaser.State) (*logging.ProgressLogging, func() string) {
	pl := &logging.ProgressLogging{
		TotalSteps: 13,
	}

	// If we are doing a patch release or doing a GA we have two more steps to take: unfreeze the branch and commit
	// RFC https://github.com/vitessio/vitess/issues/15586 defines this new process.
	unfreezeBranch := state.Issue.RC == 0
	if unfreezeBranch {
		pl.TotalSteps += 2
	}

	var done bool

	var url string

	var commitCount int

	return pl, func() string {
		defer func() {
			state.Issue.CreateReleasePR.Done = done
			state.Issue.CreateReleasePR.URL = url
			pl.NewStepf("Update Issue %s on GitHub", state.IssueLink)
			_, fn := state.UploadIssue()
			issueLink := fn()

			pl.NewStepf("Issue updated, see: %s", issueLink)
		}()

		// setup
		pl.NewStepf("Fetch from git remote")
		git.CorrectCleanRepo(state.VitessRelease.Repo)
		git.ResetHard(state.VitessRelease.Remote, state.VitessRelease.ReleaseBranch)

		releasePRName := fmt.Sprintf("[%s] Release of `v%s`", state.VitessRelease.ReleaseBranch, state.VitessRelease.Release)

		// look for existing PRs
		pl.NewStepf("Look for an existing Release Pull Request named '%s'", releasePRName)

		if _, url = github.FindPR(state.VitessRelease.Repo, releasePRName); url != "" {
			pl.TotalSteps = 5 // only 5 total steps in this situation
			pl.NewStepf("An opened Release Pull Request was found: %s", url)

			done = true

			return url
		}

		// find new branch to create the release
		pl.NewStepf("Create temporary branch from %s", state.VitessRelease.ReleaseBranch)
		newBranchName := git.FindNewGeneratedBranch(state.VitessRelease.Remote, state.VitessRelease.ReleaseBranch, "create-release")

		// deactivate code freeze
		if unfreezeBranch {
			pl.NewStepf("Deactivate code freeze on %s", state.VitessRelease.ReleaseBranch)
			code_freeze.DeactivateCodeFreeze()

			pl.NewStepf("Commit unfreezing the branch %s", state.VitessRelease.ReleaseBranch)

			if !git.CommitAll(fmt.Sprintf("Unfreeze branch %s", state.VitessRelease.ReleaseBranch)) {
				commitCount++

				git.Push(state.VitessRelease.Remote, newBranchName)
			}
		}

		pl.NewStepf("Generate the release notes")
		generateReleaseNotes(state, releaser.RemoveRCFromReleaseTitle(state.VitessRelease.Release))

		pl.NewStepf("Commit the release notes")

		if !git.CommitAll("Addition of release notes") {
			commitCount++

			git.Push(state.VitessRelease.Remote, newBranchName)
		}

		lowerRelease := strings.ToLower(state.VitessRelease.Release)
		vtopRelease := strings.ToLower(releaser.AddRCToReleaseTitle(state.VtOpRelease.Release, state.Issue.RC))

		body := fmt.Sprintf("Includes the release notes and release commit for the `v%s` release. Once this PR is merged, we will be able to tag `v%s` on the merge commit.", state.VitessRelease.Release, state.VitessRelease.Release)

		if releaser.VersionsFromTags() {
			body = fmt.Sprintf("Includes the release notes for the `v%s` release. Once this PR is merged, we will be able to tag `v%s` on the merge commit: the version of every build comes from the release tags.", state.VitessRelease.Release, state.VitessRelease.Release)

			// The version of each build comes from the release tags, and the
			// latest release of each minor version is also published as vX.Y:
			// the examples use the images of the minor version, which needs
			// a change only on the first release of the branch.
			minor := releaseToMinor(lowerRelease)

			pl.NewStepf("Update the code examples to the images of v%s", minor)
			updateExamples(minor, vtopRelease)

			pl.NewStepf("The version comes from the release tags: version.go stays as it is")
			pl.NewStepf("The version comes from the release tags: the Java directory stays as it is")
		} else {
			pl.NewStepf("Update the code examples")
			updateExamples(lowerRelease, vtopRelease)

			pl.NewStepf("Update version.go")
			releaser.UpdateVersionGoFile(lowerRelease)

			pl.NewStepf("Update the Java directory")
			releaser.UpdateJavaDir(lowerRelease)
		}

		pl.NewStepf("Commit the update to the codebase for the v%s release", state.VitessRelease.Release)

		if !git.CommitAll(fmt.Sprintf("Update codebase for the v%s release", state.VitessRelease.Release)) {
			commitCount++

			git.Push(state.VitessRelease.Remote, newBranchName)
		}

		if commitCount == 0 {
			pl.TotalSteps = 14
			pl.NewStepf("Nothing was commit and pushed, seems like there is no need to create the Release Pull Request")

			done = true

			return ""
		}

		pl.NewStepf("Create Pull Request")

		pr := github.PR{
			Title:  releasePRName,
			Body:   body,
			Branch: newBranchName,
			Base:   state.VitessRelease.ReleaseBranch,
			Labels: []github.Label{{Name: "Component: General"}, {Name: "Type: Release"}, {Name: "Do Not Merge"}},
		}
		_, url = pr.Create(state.IssueLink, state.VitessRelease.Repo)
		pl.NewStepf("Pull Request created %s", url)

		done = true

		return url
	}
}

// releaseToMinor returns the minor version of a release: 25.0 for 25.0.3 or
// 25.0.0-rc1.
func releaseToMinor(release string) string {
	parts := strings.SplitN(release, ".", 3)
	if len(parts) != 3 {
		utils.BailOut(nil, "expected the release to have format x.x.x but was %s", release)
	}

	return parts[0] + "." + parts[1]
}

var (
	// liteImageRE matches a vitess/lite image and its tag: latest, mysql80,
	// v24.0.6-mysql80, v25.0, ...
	liteImageRE = regexp.MustCompile(`vitess/lite:[0-9A-Za-z._-]+`)
	// liteFlavorRE matches the MySQL flavor of a vitess/lite tag: mysql80 in
	// mysql80 (the latest image of that flavor) or in v24.0.6-mysql80.
	liteFlavorRE = regexp.MustCompile(`(?:^|-)((?:mysql|percona)[0-9]+)$`)
)

// liteImage returns the vitess/lite image of version, vX.Y.Z or vX.Y, with the
// MySQL flavor of the image it replaces: the images of each flavor are published
// as vX.Y.Z-mysql80, vX.Y-mysql80, ...
func liteImage(image, version string) string {
	tag := strings.TrimPrefix(image, "vitess/lite:")
	if m := liteFlavorRE.FindStringSubmatch(tag); m != nil {
		return fmt.Sprintf("vitess/lite:v%s-%s", version, m[1])
	}

	return fmt.Sprintf("vitess/lite:v%s", version)
}

// updateLiteImages points the vitess/lite images in file at version and keeps
// their MySQL flavor.
func updateLiteImages(file, version string) {
	content, err := os.ReadFile(file)
	if err != nil {
		utils.BailOut(err, "failed to read %s", file)
	}

	updated := liteImageRE.ReplaceAllStringFunc(string(content), func(image string) string {
		return liteImage(image, version)
	})
	if updated == string(content) {
		return
	}

	if err := os.WriteFile(file, []byte(updated), 0o644); err != nil {
		utils.BailOut(err, "failed to write %s", file)
	}
}

// findFilesRecursive will fetch the full list of files that have to be
// updated when modifying the Vitess examples, here is what it looks
// like using the sed command in bash:
//
//	compose_example_files=$(find -E ./examples/compose/* -regex ".*.(go|yml)")
//	compose_example_sub_files=$(find -E ./examples/compose/**/* -regex ".*.(go|yml)")
//	vtop_example_files=$(find -E ./examples/operator -name "*.yaml")
func findFilesRecursive() []string {
	var files []string

	dirs := []string{examplesOperator}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			if strings.HasSuffix(path, ".go") || strings.HasSuffix(path, ".yml") || strings.HasSuffix(path, ".yaml") {
				files = append(files, path)
			}

			return nil
		})
		if err != nil {
			utils.BailOut(err, "failed to find files recursively")
		}
	}

	return files
}

// updateExamples updates the Vitess examples to use the proper tag/version of
// Vitess, according to what we are releasing. Moreover, it changes the vitess-operator
// version used only if we do a new vitess-operator release.
func updateExamples(newVersion, vtopNewVersion string) {
	files := findFilesRecursive()

	for _, file := range files {
		updateLiteImages(file, newVersion)
	}

	// sed -i.bak -E "s/vitess\/vtadmin:(.*)/vitess\/vtadmin:v$1/g" $compose_example_files $compose_example_sub_files $vtop_example_files
	args := append([]string{"-i.bak", "-E", fmt.Sprintf("s/vitess\\/vtadmin:(.*)/vitess\\/vtadmin:v%s/g", newVersion)}, files...)
	utils.Exec("sed", args...)

	// modify the docker image tag used for planetscale/vitess-operator
	// only if we do a new release
	if vtopNewVersion != "" {
		// sed -i.bak -E "s/planetscale\/vitess-operator:(.*)/planetscale\/vitess-operator:v$2/g" $vtop_example_files
		args = append([]string{"-i.bak", "-E", fmt.Sprintf("s/planetscale\\/vitess-operator:(.*)/planetscale\\/vitess-operator:v%s/g", vtopNewVersion)}, files...)
		utils.Exec("sed", args...)
	}

	// remove backup files from sed
	filesBackups := make([]string, 0, len(files))
	for _, file := range files {
		filesBackups = append(filesBackups, fmt.Sprintf("%s.bak", file))
	}

	args = append([]string{"-f"}, filesBackups...)
	utils.Exec("rm", args...)
}
