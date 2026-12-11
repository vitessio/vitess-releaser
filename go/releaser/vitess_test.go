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

package releaser

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	versionGoFromTags = `package servenv

// branchVersion is the release this branch builds, major and minor.
const branchVersion = "25.0"
`
	versionGoSnapshot = `package servenv

// DO NOT EDIT
// THIS FILE IS AUTO-GENERATED DURING NEW RELEASES BY THE VITESS-RELEASER

const versionName = "24.0.8-SNAPSHOT"
`
	javaPom = `<project>
  <version>${revision}</version>
  <properties>
    <revision>25.0.0-SNAPSHOT</revision>
  </properties>
</project>
`
)

// vitessCheckout makes a working directory laid out like a checkout of
// vitessio/vitess, with the given files, and changes into it.
func vitessCheckout(t *testing.T, files map[string]string) {
	t.Helper()

	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Chdir(dir)
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

func TestVersionsFromTags(t *testing.T) {
	vitessCheckout(t, map[string]string{versionGoFile: versionGoFromTags})

	if !VersionsFromTags() {
		t.Error("a version.go with branchVersion takes its versions from the tags")
	}

	vitessCheckout(t, map[string]string{versionGoFile: versionGoSnapshot})

	if VersionsFromTags() {
		t.Error("a version.go with versionName does not take its versions from the tags")
	}
}

func TestGetCurrentReleaseVitess(t *testing.T) {
	// The release comes from tools/version.sh in the checkout, which reads the
	// tags of the remote.
	vitessCheckout(t, map[string]string{
		versionGoFile: versionGoFromTags,
		"tools/version.sh": `#!/bin/sh
if [ "$1 $2" = "next-release upstream" ]; then echo 25.0.3; else exit 1; fi
`,
	})

	if got := getCurrentReleaseVitess("upstream"); got != "25.0.3" {
		t.Errorf("from the tags: got %q, want 25.0.3", got)
	}

	// git may warn on the standard error: that is not part of the release.
	vitessCheckout(t, map[string]string{
		versionGoFile: versionGoFromTags,
		"tools/version.sh": `#!/bin/sh
echo "warning: redirecting to https://github.com/vitessio/vitess.git/" >&2
echo 25.0.3
`,
	})

	if got := getCurrentReleaseVitess("upstream"); got != "25.0.3" {
		t.Errorf("with a warning: got %q, want 25.0.3", got)
	}

	vitessCheckout(t, map[string]string{versionGoFile: versionGoSnapshot})

	if got := getCurrentReleaseVitess("upstream"); got != "24.0.8" {
		t.Errorf("from versionName: got %q, want 24.0.8", got)
	}
}

func TestUpdateBranchVersion(t *testing.T) {
	vitessCheckout(t, map[string]string{versionGoFile: versionGoFromTags, javaPomFile: javaPom})

	UpdateBranchVersion("26")
	UpdateJavaDefaultRevision("26")

	if got, want := readFile(t, versionGoFile), `const branchVersion = "26.0"`; !strings.Contains(got, want) {
		t.Errorf("version.go does not hold %s:\n%s", want, got)
	}

	if got, want := readFile(t, javaPomFile), "<revision>26.0.0-SNAPSHOT</revision>"; !strings.Contains(got, want) {
		t.Errorf("java/pom.xml does not hold %s:\n%s", want, got)
	}

	if got := readFile(t, javaPomFile); !strings.Contains(got, "<version>${revision}</version>") {
		t.Errorf("java/pom.xml no longer takes its version from the revision:\n%s", got)
	}
}

func TestIsGARelease(t *testing.T) {
	for _, tc := range []struct {
		release string
		rc      int
		want    bool
	}{
		{"25.0.0", 0, true},
		{"25.0.0-RC1", 1, false},
		{"25.0.0-RC2", 2, false},
		{"25.0.1", 0, false},
		{"25.1.0", 0, false},
		{"", 0, false},
	} {
		if got := IsGARelease(tc.release, tc.rc); got != tc.want {
			t.Errorf("IsGARelease(%q, %d) = %v, want %v", tc.release, tc.rc, got, tc.want)
		}
	}
}

// TestGetCurrentReleaseVitessFails checks that vitess-releaser stops when
// tools/version.sh fails or prints something that is not a release. It bails out
// with os.Exit, so each case runs in a child process.
func TestGetCurrentReleaseVitessFails(t *testing.T) {
	scripts := map[string]string{
		"fails": `#!/bin/sh
echo "could not list the tags of upstream" >&2
exit 1
`,
		"not a release": `#!/bin/sh
echo 25.0
`,
	}

	if name := os.Getenv("VERSION_SH_CASE"); name != "" {
		vitessCheckout(t, map[string]string{versionGoFile: versionGoFromTags, "tools/version.sh": scripts[name]})
		getCurrentReleaseVitess("upstream")

		return
	}

	for name := range scripts {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestGetCurrentReleaseVitessFails$")
			cmd.Env = append(os.Environ(), "VERSION_SH_CASE="+name)

			if out, err := cmd.CombinedOutput(); err == nil {
				t.Errorf("vitess-releaser went on:\n%s", out)
			}
		})
	}
}
