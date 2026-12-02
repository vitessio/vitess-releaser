/*
Copyright 2026 The Vitess Authors.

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
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	vtopDefaultsFile       = "./pkg/apis/planetscale/v2/defaults.go"
	vtopTestManifestsDir   = "./test/endtoend/operator/"
	vtopInitialClusterFile = "./test/endtoend/operator/101_initial_cluster.yaml"
	vtopTestScriptsDir     = "./test/endtoend/"
	vtopUpgradeTestScript  = "./test/endtoend/upgrade_test.sh"
)

var (
	// vitessImageRe matches a vitess/lite or vitess/vtadmin image whose tag names a vitess release, in
	// any of the forms the vitess-operator uses: v24.0.3, v25.0.0-rc1 or latest, each optionally
	// followed by a MySQL flavor such as -mysql80, or a bare flavor such as mysql84 (the latest build
	// of that flavor, used on main). The first group is the image name; the second and third hold the
	// flavor, if any.
	vitessImageRe = regexp.MustCompile(`\b(vitess/(?:lite|vtadmin)):(?:(?:v[0-9]+\.[0-9]+\.[0-9]+(?:-rc[0-9]+)?|latest)(?:-(mysql[0-9]+))?|(mysql[0-9]+))\b`)

	// anyVitessImageRe matches every vitess/lite or vitess/vtadmin image, whatever its tag or digest.
	anyVitessImageRe = regexp.MustCompile(`\bvitess/(?:lite|vtadmin):[A-Za-z0-9._@:-]*`)

	// verifyVtGateVersionRe matches a call to verifyVtGateVersion in the end-to-end test scripts. The
	// second group is the expected version.
	verifyVtGateVersionRe = regexp.MustCompile(`(verifyVtGateVersion[ \t]+)"([^"]*)"`)

	// vitessVersionRe matches a vitess version as verifyVtGateVersion expects it, such as 24.0.6 or
	// 25.0.0-rc1.
	vitessVersionRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-rc[0-9]+)?$`)

	// upgradeToLatestCallRe matches the line of upgrade_test.sh that upgrades the cluster.
	upgradeToLatestCallRe = regexp.MustCompile(`(?m)^[ \t]*upgradeToLatest[ \t]*$`)
)

// setVitessImageVersion points every vitess/lite and vitess/vtadmin image in content at version
// (for example "24.0.6" or "25.0.0-rc1"), keeping each image's MySQL flavor. It returns the new
// content and the number of images it changed.
func setVitessImageVersion(content, version string) (string, int) {
	n := 0
	content = vitessImageRe.ReplaceAllStringFunc(content, func(image string) string {
		n++

		m := vitessImageRe.FindStringSubmatch(image)
		tag := "v" + version

		if flavor := m[2] + m[3]; flavor != "" {
			tag += "-" + flavor
		}

		return m[1] + ":" + tag
	})

	return content, n
}

// checkVitessImageVersion returns an error naming every vitess/lite or vitess/vtadmin image in
// content that does not use version, such as a tag setVitessImageVersion did not recognize.
func checkVitessImageVersion(content, version string) error {
	want := regexp.MustCompile(`^vitess/(?:lite|vtadmin):v` + regexp.QuoteMeta(version) + `(?:-mysql[0-9]+)?$`)

	var stale []string

	for _, image := range anyVitessImageRe.FindAllString(content, -1) {
		if !want.MatchString(image) {
			stale = append(stale, image)
		}
	}

	if len(stale) > 0 {
		return fmt.Errorf("images not on v%s: %s", version, strings.Join(stale, ", "))
	}

	return nil
}

// checkDefaultImageFlavor returns an error if content has a "vitess/lite:latest" string, an image
// without a MySQL flavor. Main uses such tags, so the first release candidate of a major release
// meets them, and pinning one to the release would pick the MySQL version of the unflavored
// vitess/lite image without anyone choosing it. The default image on main must name its flavor, as
// in vitess/lite:mysql84. Only quoted images count, so that comments do not.
func checkDefaultImageFlavor(content string) error {
	if strings.Contains(content, `"vitess/lite:latest"`) {
		return fmt.Errorf("the default image vitess/lite:latest does not name a MySQL flavor: set it to vitess/lite:mysql80 or vitess/lite:mysql84 on the main branch of vitess-operator, along with the matching default mysqld image")
	}

	return nil
}

// setVtGateVersions makes every verifyVtGateVersion call in content expect the version that
// versionAt returns for the offset of the call. Every call must expect a literal version.
func setVtGateVersions(content string, versionAt func(offset int) string) (string, error) {
	var b strings.Builder

	last := 0
	for _, call := range verifyVtGateVersionRe.FindAllStringSubmatchIndex(content, -1) {
		if arg := content[call[4]:call[5]]; !vitessVersionRe.MatchString(arg) {
			return "", fmt.Errorf("verifyVtGateVersion expects %q, which is not a vitess version", arg)
		}

		// call[2]:call[3] is the "verifyVtGateVersion " prefix; keep it, replace the quoted argument.
		b.WriteString(content[last:call[3]])
		b.WriteString(`"` + versionAt(call[0]) + `"`)
		last = call[1]
	}

	b.WriteString(content[last:])

	return b.String(), nil
}

// setUpgradeTestVtGateVersions rewrites the verifyVtGateVersion calls of upgrade_test.sh: the calls
// before the line that runs upgradeToLatest check the cluster before the upgrade and must expect
// from; the calls after it must expect to. This relies on the script checking the versions at its
// top level, around a single upgradeToLatest call, as it does.
func setUpgradeTestVtGateVersions(content, from, to string) (string, error) {
	upgrades := upgradeToLatestCallRe.FindAllStringIndex(content, -1)
	if len(upgrades) != 1 {
		return "", fmt.Errorf("expected one line that runs upgradeToLatest, found %d", len(upgrades))
	}

	upgrade := upgrades[0][0]

	var before, after int

	for _, call := range verifyVtGateVersionRe.FindAllStringIndex(content, -1) {
		if call[0] < upgrade {
			before++
		} else {
			after++
		}
	}

	if before == 0 || after == 0 {
		return "", fmt.Errorf("expected verifyVtGateVersion calls before and after upgradeToLatest, found %d before and %d after", before, after)
	}

	return setVtGateVersions(content, func(offset int) string {
		if offset < upgrade {
			return from
		}

		return to
	})
}

// setImages returns a rewrite that points every vitess image at version and fails if an image is
// left on another version or, when required is set, if there is no image at all.
func setImages(version string, required bool) func(string) (string, error) {
	return func(content string) (string, error) {
		content, n := setVitessImageVersion(content, version)
		if required && n == 0 {
			return "", fmt.Errorf("found no vitess image to update")
		}

		if err := checkVitessImageVersion(content, version); err != nil {
			return "", err
		}

		return content, nil
	}
}

// fileUpdate is the new content of a file.
type fileUpdate struct {
	path    string
	mode    fs.FileMode
	content string
}

// updateVtopTests points the vitess-operator defaults and end-to-end tests at the vitess release
// being made (newVersion) and, where the tests start from an older cluster, at the previous release
// of vitess (previousVersion). It must run from the root of the vitess-operator repository. It
// checks every file before it writes any, so that a failure leaves the repository untouched.
func updateVtopTests(previousVersion, newVersion string) error {
	var updates []fileUpdate

	plan := func(path string, rewrite func(string) (string, error)) error {
		update, changed, err := planFileUpdate(path, rewrite)
		if err != nil {
			return err
		}

		if changed {
			updates = append(updates, update)
		}

		return nil
	}

	manifests, err := vtopTestManifests()
	if err != nil {
		return err
	}

	for _, file := range manifests {
		if err := plan(file, setImages(newVersion, false)); err != nil {
			return err
		}
	}

	// The upgrade test starts from the initial cluster, which runs the previous release.
	if err := plan(vtopInitialClusterFile, setImages(previousVersion, true)); err != nil {
		return err
	}

	err = plan(vtopDefaultsFile, func(content string) (string, error) {
		if err := checkDefaultImageFlavor(content); err != nil {
			return "", err
		}

		return setImages(newVersion, true)(content)
	})
	if err != nil {
		return err
	}

	// The images a script checks for are the ones of the release being made, as in the pod spec
	// checks that upgrade_test.sh runs after the upgrade.
	err = plan(vtopUpgradeTestScript, func(content string) (string, error) {
		content, err := setImages(newVersion, false)(content)
		if err != nil {
			return "", err
		}

		return setUpgradeTestVtGateVersions(content, previousVersion, newVersion)
	})
	if err != nil {
		return err
	}

	scripts, err := filepath.Glob(filepath.Join(vtopTestScriptsDir, "*.sh"))
	if err != nil {
		return fmt.Errorf("failed to list the end-to-end test scripts: %w", err)
	}

	for _, script := range scripts {
		if filepath.Clean(script) == filepath.Clean(vtopUpgradeTestScript) {
			continue
		}

		err := plan(script, func(content string) (string, error) {
			content, err := setImages(newVersion, false)(content)
			if err != nil {
				return "", err
			}

			return setVtGateVersions(content, func(int) string { return newVersion })
		})
		if err != nil {
			return err
		}
	}

	for _, update := range updates {
		if err := os.WriteFile(update.path, []byte(update.content), update.mode); err != nil {
			return fmt.Errorf("failed to write %s: %w", update.path, err)
		}
	}

	return nil
}

// vtopTestManifests returns the YAML manifests of the end-to-end tests, except the initial
// cluster of the upgrade test.
func vtopTestManifests() ([]string, error) {
	var files []string

	err := filepath.WalkDir(vtopTestManifestsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !d.IsDir() && strings.HasSuffix(path, ".yaml") && filepath.Clean(path) != filepath.Clean(vtopInitialClusterFile) {
			files = append(files, path)
		}

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to walk directory %s: %w", vtopTestManifestsDir, err)
	}

	return files, nil
}

// planFileUpdate returns the content of path after rewrite, and whether rewrite changed it.
// A Go file must still parse afterwards, so that a bad rewrite fails here rather than in the
// release PR's CI.
func planFileUpdate(path string, rewrite func(string) (string, error)) (fileUpdate, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return fileUpdate{}, false, fmt.Errorf("failed to stat %s: %w", path, err)
	}

	content, err := os.ReadFile(path)
	if err != nil {
		return fileUpdate{}, false, fmt.Errorf("failed to read %s: %w", path, err)
	}

	newContent, err := rewrite(string(content))
	if err != nil {
		return fileUpdate{}, false, fmt.Errorf("failed to update %s: %w", path, err)
	}

	if strings.HasSuffix(path, ".go") {
		if _, err := parser.ParseFile(token.NewFileSet(), path, newContent, parser.AllErrors); err != nil {
			return fileUpdate{}, false, fmt.Errorf("updating %s produced invalid Go code: %w", path, err)
		}
	}

	update := fileUpdate{path: path, mode: info.Mode().Perm(), content: newContent}

	return update, newContent != string(content), nil
}
