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

// bailOutCase is a call that has to stop vitess-releaser with utils.BailOut,
// with a message that holds want.
type bailOutCase struct {
	run  func(t *testing.T)
	want string
}

const bailOutCaseEnv = "VITESS_RELEASER_BAIL_OUT_CASE"

// testBailOuts runs each case in a child process that runs only the calling
// test, since utils.BailOut stops the process with os.Exit, and checks that the
// child stopped with the case's message.
func testBailOuts(t *testing.T, cases map[string]bailOutCase) {
	t.Helper()

	if name, ok := os.LookupEnv(bailOutCaseEnv); ok {
		c, found := cases[name]
		if !found {
			t.Fatalf("no case %q", name)
		}

		c.run(t)
		t.Fatalf("case %q went on", name)
	}

	test := t.Name()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^"+test+"$")
			cmd.Env = append(os.Environ(), bailOutCaseEnv+"="+name)

			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), c.want) {
				t.Errorf("vitess-releaser did not stop with %q (%v):\n%s", c.want, err, out)
			}
		})
	}
}

// TestGetCurrentReleaseVitessFails checks that vitess-releaser stops when
// tools/version.sh fails or prints something that is not a release.
func TestGetCurrentReleaseVitessFails(t *testing.T) {
	withVersionSh := func(script string) func(t *testing.T) {
		return func(t *testing.T) {
			vitessCheckout(t, map[string]string{versionGoFile: versionGoFromTags, "tools/version.sh": script})
			getCurrentReleaseVitess("upstream")
		}
	}

	testBailOuts(t, map[string]bailOutCase{
		"fails": {
			run: withVersionSh(`#!/bin/sh
echo 25.0.3
echo "could not list the tags of upstream" >&2
exit 1
`),
			want: "could not list the tags of upstream",
		},
		"not a release": {
			run: withVersionSh(`#!/bin/sh
echo 25.0
`),
			want: `printed "25.0"`,
		},
	})
}

// TestVersionsFromTagsFails checks that vitess-releaser stops on a version.go
// that holds both branchVersion and versionName, or neither.
func TestVersionsFromTagsFails(t *testing.T) {
	withVersionGo := func(content string) func(t *testing.T) {
		return func(t *testing.T) {
			vitessCheckout(t, map[string]string{versionGoFile: content})
			VersionsFromTags()
		}
	}

	testBailOuts(t, map[string]bailOutCase{
		"both":    {run: withVersionGo(versionGoFromTags + versionGoSnapshot), want: "found both or neither"},
		"neither": {run: withVersionGo("package servenv\n\nvar branchVersion = \"25.0\"\n"), want: "found both or neither"},
	})
}

// TestUpdateBranchVersionFails checks that branchVersion only moves to the next
// major version, and that a file to update has exactly one place to change.
func TestUpdateBranchVersionFails(t *testing.T) {
	update := func(major string) func(t *testing.T) {
		return func(t *testing.T) {
			vitessCheckout(t, map[string]string{versionGoFile: versionGoFromTags})
			UpdateBranchVersion(major)
		}
	}
	updateJava := func(pom string) func(t *testing.T) {
		return func(t *testing.T) {
			vitessCheckout(t, map[string]string{javaPomFile: pom})
			UpdateJavaDefaultRevision("26")
		}
	}

	testBailOuts(t, map[string]bailOutCase{
		"backwards":     {run: update("24"), want: "not 24.0"},
		"unchanged":     {run: update("25"), want: "not 25.0"},
		"past the next": {run: update("27"), want: "not 27.0"},
		"no revision":   {run: updateJava("<project/>\n"), want: "found 0"},
		"two revisions": {run: updateJava(javaPom + javaPom), want: "found 2"},
	})
}
