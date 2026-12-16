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

package releaser

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vitessio/vitess-releaser/go/releaser/git"
	"github.com/vitessio/vitess-releaser/go/releaser/utils"
)

const (
	versionGoFile = "./go/vt/servenv/version.go"
	javaPomFile   = "./java/pom.xml"
	versionGo     = `/*
Copyright %d The Vitess Authors.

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

package servenv

// DO NOT EDIT
// THIS FILE IS AUTO-GENERATED DURING NEW RELEASES BY THE VITESS-RELEASER

const versionName = "%s"
`
)

var (
	branchVersionRE = regexp.MustCompile(`const branchVersion = "([0-9]+)\.[0-9]+"`)
	versionNameRE   = regexp.MustCompile(`const versionName = "`)
	javaRevisionRE  = regexp.MustCompile(`<revision>[^<]*</revision>`)
	releaseRE       = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
)

// VersionsFromTags reports whether the branch of vitessio/vitess that is checked
// out takes the version of its builds from the release tags
// (vitessio/vitess#22481): its version.go holds branchVersion, the major and
// minor version of the branch, instead of versionName. A release then changes no
// version in the code: the release tags are the version.
// It stops if version.go holds both or neither, rather than take a branch it
// cannot tell for one of the other kind.
func VersionsFromTags() bool {
	content, err := os.ReadFile(versionGoFile)
	if err != nil {
		utils.BailOut(err, "failed to read %s", versionGoFile)
	}

	fromTags, fromVersionName := branchVersionRE.Match(content), versionNameRE.Match(content)
	if fromTags == fromVersionName {
		utils.BailOut(nil, "%s should hold either branchVersion (`const branchVersion = \"25.0\"`) or versionName (`const versionName = \"24.0.8-SNAPSHOT\"`), found both or neither", versionGoFile)
	}

	return fromTags
}

// FindNextRelease finds the next release that needs to be released for the given
// major release increment. And also tell whether this release is going to be the
// latest release of Vitess or not.
//
// First, it tries to figure out if the major release we want to use is on main, if
// it is, it returns the SNAPSHOT version of the main branch.
//
// Secondly, if the release we want to use is not on the main branch, it checks out
// to a release branch matching the given major release number. The SNAPSHOT version
// on that release branch is then returned.
func FindNextRelease(remote, majorRelease string, isVtOp bool, rc int) (currentRelease, releaseBranchName string, isLatestRelease, isFromMain, ga bool) {
	fnGetCurrentRelease := func() string { return getCurrentReleaseVitess(remote) }
	fnReleaseToMajor := releaseToMajorVitess
	releaseBranchName = fmt.Sprintf("release-%s.0", majorRelease)

	if isVtOp {
		fnGetCurrentRelease = getCurrentReleaseVtOp
		fnReleaseToMajor = releaseToMajorVtOp
		releaseBranchName = fmt.Sprintf("release-%s", majorRelease)
	}

	git.Checkout("main")
	git.ResetHard(remote, "main")

	currentRelease = fnGetCurrentRelease()
	mainMajor := fnReleaseToMajor(currentRelease)

	if isVtOp {
		mainMajorParts := strings.Split(mainMajor, ".")
		majorParts := strings.Split(majorRelease, ".")

		if len(mainMajorParts) == 2 && len(majorParts) == 2 {
			mainMajorNb, err := strconv.Atoi(mainMajorParts[1])
			if err != nil {
				utils.BailOut(err, "failed to convert main minor release increment to an int (%s)", mainMajorParts[1])
			}

			majorNb, err := strconv.Atoi(majorParts[1])
			if err != nil {
				utils.BailOut(err, "failed to convert CLI release argument's minor release increment to an int (%s)", majorParts[1])
			}

			if rc > 0 && mainMajorNb == majorNb || mainMajorNb+1 == majorNb {
				return fmt.Sprintf("%s.%d.0", mainMajorParts[0], majorNb), releaseBranchName, true, true, ga
			}
		}
	} else if mainMajor == majorRelease {
		return currentRelease, releaseBranchName, true, true, ga
	}

	// main branch does not match, let's try release branches
	git.Checkout(releaseBranchName)
	git.ResetHard(remote, releaseBranchName)

	currentRelease = fnGetCurrentRelease()
	major := fnReleaseToMajor(currentRelease)

	// if the current release and the wanted release are different, it means there is an
	// error, we were not able to find the proper branch / corresponding release
	if major != majorRelease {
		utils.BailOut(nil, "on branch '%s', could not find the corresponding major release '%s'", releaseBranchName, majorRelease)
	}

	mainMajorNb, err := strconv.ParseFloat(mainMajor, 64)
	if err != nil {
		utils.BailOut(err, "could not parse main branch major release number as a float (%s)", mainMajor)
	}

	majorNb, err := strconv.ParseFloat(major, 64)
	if err != nil {
		utils.BailOut(err, "could not parse CLI major release argument as a float (%s)", major)
	}

	releaseParts := strings.Split(currentRelease, ".")
	if len(releaseParts) != 3 {
		utils.BailOut(nil, "could not parse the found release: %s", currentRelease)
	}

	isLatest := mainMajorNb-1 == majorNb
	ga = IsGARelease(currentRelease, rc)

	if isVtOp {
		isLatest = mainMajorNb == majorNb
		ga = rc == 0 && releaseParts[2] == "0"
	}

	return currentRelease, releaseBranchName, isLatest, false, ga
}

// IsGARelease reports whether release, X.Y.Z with an optional -RCN, is the GA
// release of a major version: X.0.0 and not a release candidate.
func IsGARelease(release string, rc int) bool {
	parts := strings.Split(RemoveRCFromReleaseTitle(release), ".")

	return rc == 0 && len(parts) == 3 && parts[1] == "0" && parts[2] == "0"
}

func FindPreviousRelease(remote, currentMajor string) string {
	majorNb, err := strconv.Atoi(currentMajor)
	if err != nil {
		utils.BailOut(err, "failed to convert the CLI major release argument to an int (%s)", currentMajor)
	}

	previousMajor := majorNb - 1
	previousReleaseBranch := fmt.Sprintf("release-%d.0", previousMajor)
	git.Checkout(previousReleaseBranch)
	git.ResetHard(remote, previousReleaseBranch)

	currentRelease := getCurrentReleaseVitess(remote)
	currentReleaseSlice := strings.Split(currentRelease, ".")

	if len(currentReleaseSlice) != 3 {
		utils.BailOut(nil, "could not parse the version.go in vitessio/vitess, output: %s", currentRelease)
	}

	patchRelease, err := strconv.Atoi(currentReleaseSlice[2])
	if err != nil {
		utils.BailOut(err, "could not parse the version.go in vitessio/vitess, output: %s", currentRelease)
	}

	return fmt.Sprintf("%s.%s.%d", currentReleaseSlice[0], currentReleaseSlice[1], patchRelease-1)
}

func FindNextMajorRelease(currentMajor string) string {
	majorNb, err := strconv.Atoi(currentMajor)
	if err != nil {
		utils.BailOut(err, "failed to convert the CLI major release argument to an int (%s)", currentMajor)
	}

	return fmt.Sprintf("%d.0.0", majorNb+1)
}

// getCurrentReleaseVitess returns the release the branch that is checked out
// works towards, X.Y.Z. A branch that takes its versions from the release tags
// finds it from the tags on remote, with tools/version.sh; an older branch
// holds it in versionName, as X.Y.Z-SNAPSHOT.
func getCurrentReleaseVitess(remote string) string {
	if VersionsFromTags() {
		// Only the standard output is the release: git may warn on the standard error.
		cmd := exec.Command("./tools/version.sh", "next-release", remote)
		var stderr strings.Builder
		cmd.Stderr = &stderr

		out, err := cmd.Output()
		if err != nil {
			utils.BailOut(err, "failed to find the next release with %s, got: %s", cmd.String(), stderr.String())
		}

		release := strings.TrimSpace(string(out))
		if !releaseRE.MatchString(release) {
			utils.BailOut(nil, "%s printed %q, not a release such as 25.0.3", cmd.String(), release)
		}

		return release
	}

	// Execute the following command to find the version from the `version.go` file:
	// sed -n 's/.*versionName.*\"\([[:digit:]\.]*\).*\"/\1/p' ./go/vt/servenv/version.go
	out := utils.Exec("sed", "-n", "s/.*versionName.*\"\\([[:digit:]\\.]*\\).*\"/\\1/p", "./go/vt/servenv/version.go")
	return strings.ReplaceAll(out, "\n", "")
}

func getCurrentReleaseVtOp() string {
	// Execute the following command to find the version from the `version.go` file:
	// sed -n 's/.*Version.*\"\([[:digit:]\.]*\).*\"/\1/p' ./version/version.go
	out := utils.Exec("sed", "-n", "s/.*Version =.*\"\\([[:digit:]\\.]*\\).*\"/\\1/p", "./version/version.go")
	return strings.ReplaceAll(out, "\n", "")
}

func releaseToMajorVitess(release string) string {
	return release[:strings.Index(release, ".")]
}

func releaseToMajorVtOp(release string) string {
	parts := strings.Split(release, ".")
	if len(parts) != 3 {
		utils.BailOut(nil, "expected the vtop version to have format x.x.x but was %s", release)
	}

	return fmt.Sprintf("%s.%s", parts[0], parts[1])
}

// UpdateBranchVersion sets branchVersion in version.go to major.0, on a branch
// that takes its versions from the release tags: on main, when a release branch
// is cut from it. It only moves branchVersion forward, to the next major version.
func UpdateBranchVersion(major string) {
	content, err := os.ReadFile(versionGoFile)
	if err != nil {
		utils.BailOut(err, "failed to read %s", versionGoFile)
	}

	m := branchVersionRE.FindSubmatch(content)
	if m == nil {
		utils.BailOut(nil, "found no branchVersion in %s", versionGoFile)
	}

	current, _ := strconv.Atoi(string(m[1]))
	next, err := strconv.Atoi(major)
	if err != nil || next != current+1 {
		utils.BailOut(err, "branchVersion in %s is %s.0: it moves to the next major version, %d.0, not %s.0", versionGoFile, m[1], current+1, major)
	}

	replaceOnce(versionGoFile, branchVersionRE, fmt.Sprintf(`const branchVersion = "%s.0"`, major))
}

// UpdateJavaDefaultRevision sets the default version of the Java artifacts in
// java/pom.xml, the one builds without the release tags use, to
// major.0.0-SNAPSHOT, on a branch that takes its versions from the release tags.
// It changes together with branchVersion.
func UpdateJavaDefaultRevision(major string) {
	replaceOnce(javaPomFile, javaRevisionRE, fmt.Sprintf("<revision>%s.0.0-SNAPSHOT</revision>", major))
}

// replaceOnce replaces the one match of re in the file at path with
// replacement, and fails if there is not exactly one.
func replaceOnce(path string, re *regexp.Regexp, replacement string) {
	content, err := os.ReadFile(path)
	if err != nil {
		utils.BailOut(err, "failed to read %s", path)
	}

	if n := len(re.FindAllIndex(content, -1)); n != 1 {
		utils.BailOut(nil, "expected one match of %s in %s, found %d", re, path, n)
	}

	err = os.WriteFile(path, re.ReplaceAllLiteral(content, []byte(replacement)), 0o644)
	if err != nil {
		utils.BailOut(err, "failed to write to file %s", path)
	}
}

func UpdateVersionGoFile(newVersion string) {
	err := os.WriteFile(versionGoFile, []byte(fmt.Sprintf(versionGo, time.Now().Year(), newVersion)), os.ModePerm)
	if err != nil {
		utils.BailOut(err, "failed to write to file %s", versionGoFile)
	}
}

func UpdateJavaDir(newVersion string) {
	//  cd $ROOT/java || exit 1
	//  mvn versions:set -DnewVersion=$1
	cmd := exec.Command("mvn", "versions:set", fmt.Sprintf("-DnewVersion=%s", newVersion))

	pwd, err := os.Getwd()
	if err != nil {
		utils.BailOut(err, "failed to get current working directory")
	}

	cmd.Dir = path.Join(pwd, "/java")
	out, err := cmd.CombinedOutput()
	if err != nil {
		utils.BailOut(err, "failed to execute: %s, got: %s", cmd.String(), string(out))
	}
}
