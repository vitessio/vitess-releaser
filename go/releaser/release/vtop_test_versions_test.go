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
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetVitessImageVersion(t *testing.T) {
	tests := []struct {
		name    string
		content string
		version string
		want    string
		wantN   int
	}{
		{
			name:    "Go string literal keeps a single closing quote",
			content: `	defaultVitessLiteImage = "vitess/lite:v24.0.3-mysql80"` + "\n",
			version: "24.0.6",
			want:    `	defaultVitessLiteImage = "vitess/lite:v24.0.6-mysql80"` + "\n",
			wantN:   1,
		},
		{
			name:    "Go string literal without a MySQL flavor",
			content: `	defaultVitessLiteImage = "vitess/lite:v24.0.3"` + "\n",
			version: "24.0.6",
			want:    `	defaultVitessLiteImage = "vitess/lite:v24.0.6"` + "\n",
			wantN:   1,
		},
		{
			name: "YAML keeps each MySQL flavor",
			content: "    vtgate: vitess/lite:v24.0.3-mysql80\n" +
				"      mysql80Compatible: vitess/lite:v24.0.3-mysql84\n" +
				"    vtadmin: vitess/vtadmin:v24.0.3\n",
			version: "24.0.6",
			want: "    vtgate: vitess/lite:v24.0.6-mysql80\n" +
				"      mysql80Compatible: vitess/lite:v24.0.6-mysql84\n" +
				"    vtadmin: vitess/vtadmin:v24.0.6\n",
			wantN: 3,
		},
		{
			name: "release candidates in and out",
			content: "    vtgate: vitess/lite:v25.0.0-rc1-mysql80\n" +
				"    vtadmin: vitess/vtadmin:v24.0.6\n",
			version: "25.0.0-rc2",
			want: "    vtgate: vitess/lite:v25.0.0-rc2-mysql80\n" +
				"    vtadmin: vitess/vtadmin:v25.0.0-rc2\n",
			wantN: 2,
		},
		{
			name:    "shell check keeps its closing quote",
			content: `checkPodSpecBySelectorWithTimeout example "planetscale.com/component=vtgate" 1 "image: vitess/lite:v24.0.3-mysql80"` + "\n",
			version: "24.0.6",
			want:    `checkPodSpecBySelectorWithTimeout example "planetscale.com/component=vtgate" 1 "image: vitess/lite:v24.0.6-mysql80"` + "\n",
			wantN:   1,
		},
		{
			name: "unversioned tags on main take the version and keep the flavor",
			content: "\tdefaultVitessLiteImage = \"vitess/lite:latest\"\n" +
				"    vtgate: vitess/lite:mysql80\n" +
				"      mysql80Compatible: vitess/lite:mysql84\n" +
				"    vtadmin: vitess/vtadmin:latest\n" +
				"    vtorc: vitess/lite:latest-mysql80\n" +
				`  checkPodSpecBySelectorWithTimeout example "planetscale.com/component=vtgate" 1 '"image":"vitess/lite:mysql80"'` + "\n",
			version: "25.0.0-rc1",
			want: "\tdefaultVitessLiteImage = \"vitess/lite:v25.0.0-rc1\"\n" +
				"    vtgate: vitess/lite:v25.0.0-rc1-mysql80\n" +
				"      mysql80Compatible: vitess/lite:v25.0.0-rc1-mysql84\n" +
				"    vtadmin: vitess/vtadmin:v25.0.0-rc1\n" +
				"    vtorc: vitess/lite:v25.0.0-rc1-mysql80\n" +
				`  checkPodSpecBySelectorWithTimeout example "planetscale.com/component=vtgate" 1 '"image":"vitess/lite:v25.0.0-rc1-mysql80"'` + "\n",
			wantN: 6,
		},
		{
			name:    "other images are left alone",
			content: "    mysqld: mysql:8.0.40\n    image: vitess/vtorc:v24.0.3\n",
			version: "24.0.6",
			want:    "    mysqld: mysql:8.0.40\n    image: vitess/vtorc:v24.0.3\n",
			wantN:   0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, n := setVitessImageVersion(tt.content, tt.version)
			if got != tt.want {
				t.Errorf("setVitessImageVersion() = %q, want %q", got, tt.want)
			}

			if n != tt.wantN {
				t.Errorf("setVitessImageVersion() changed %d images, want %d", n, tt.wantN)
			}
		})
	}
}

func TestCheckVitessImageVersion(t *testing.T) {
	ok := "    vtgate: vitess/lite:v24.0.6-mysql80\n    vtadmin: vitess/vtadmin:v24.0.6\n    mysqld: mysql:8.0.40\n" +
		"    images: [vitess/lite:v24.0.6-mysql80, vitess/lite:v24.0.6]\n"
	if err := checkVitessImageVersion(ok, "24.0.6"); err != nil {
		t.Errorf("checkVitessImageVersion() rejected images on the version: %v", err)
	}

	for _, stale := range []string{
		"    vtgate: vitess/lite:v24.0.3-mysql80\n",
		"    vtgate: vitess/lite:v24.0.6-mysql80-dev\n",
		"    vtgate: vitess/lite:nightly\n",
		"\tdefaultVitessLiteImage = \"vitess/lite:v24.0.6@sha256:0123\"\n",
	} {
		if err := checkVitessImageVersion(ok+stale, "24.0.6"); err == nil {
			t.Errorf("checkVitessImageVersion() accepted %q", stale)
		}
	}
}

func TestCheckDefaultImageFlavor(t *testing.T) {
	for _, image := range []string{"vitess/lite:mysql80", "vitess/lite:latest-mysql84", "vitess/lite:v23.0.0", "vitess/lite:v24.0.3-mysql80"} {
		if err := checkDefaultImageFlavor("\tdefaultVitessLiteImage = \"" + image + "\"\n"); err != nil {
			t.Errorf("checkDefaultImageFlavor() rejected %s: %v", image, err)
		}
	}

	if err := checkDefaultImageFlavor("\t// Never an unflavored vitess/lite:latest.\n\tdefaultVitessLiteImage = \"vitess/lite:mysql84\"\n"); err != nil {
		t.Errorf("checkDefaultImageFlavor() rejected a comment: %v", err)
	}

	if err := checkDefaultImageFlavor("\tdefaultVitessLiteImage = \"vitess/lite:latest\"\n"); err == nil {
		t.Error("checkDefaultImageFlavor() accepted vitess/lite:latest")
	}
}

func TestSetVtGateVersions(t *testing.T) {
	content := "verifyVtGateVersion \"24.0.3\"\nverifyDurabilityPolicy \"commerce\" \"semi_sync\"\n  verifyVtGateVersion \"25.0.0-rc1\"\n"
	want := "verifyVtGateVersion \"24.0.6\"\nverifyDurabilityPolicy \"commerce\" \"semi_sync\"\n  verifyVtGateVersion \"24.0.6\"\n"

	got, err := setVtGateVersions(content, func(int) string { return "24.0.6" })
	if err != nil {
		t.Fatalf("setVtGateVersions() returned an error: %v", err)
	}

	if got != want {
		t.Errorf("setVtGateVersions() = %q, want %q", got, want)
	}
}

func TestSetVtGateVersionsRejectsVariables(t *testing.T) {
	_, err := setVtGateVersions("verifyVtGateVersion \"${EXPECTED}\"\n", func(int) string { return "24.0.6" })
	if err == nil || !strings.Contains(err.Error(), "${EXPECTED}") {
		t.Errorf("setVtGateVersions() = %v, want an error naming ${EXPECTED}", err)
	}
}

func TestSetUpgradeTestVtGateVersions(t *testing.T) {
	content := `function upgradeToLatest() {
  kubectl apply -f cluster_upgrade.yaml
}

get_started "operator.yaml" "101_initial_cluster.yaml"
verifyVtGateVersion "23.0.6"
checkSemiSyncSetup
upgradeToLatest
verifyVtGateVersion "24.0.3"
verifyResourceSpec
`
	want := `function upgradeToLatest() {
  kubectl apply -f cluster_upgrade.yaml
}

get_started "operator.yaml" "101_initial_cluster.yaml"
verifyVtGateVersion "23.0.8"
checkSemiSyncSetup
upgradeToLatest
verifyVtGateVersion "24.0.6"
verifyResourceSpec
`

	got, err := setUpgradeTestVtGateVersions(content, "23.0.8", "24.0.6")
	if err != nil {
		t.Fatalf("setUpgradeTestVtGateVersions() returned an error: %v", err)
	}

	if got != want {
		t.Errorf("setUpgradeTestVtGateVersions() = %q, want %q", got, want)
	}
}

func TestSetUpgradeTestVtGateVersionsNeedsBothSides(t *testing.T) {
	for name, content := range map[string]string{
		"no upgrade":         "verifyVtGateVersion \"23.0.6\"\nverifyVtGateVersion \"24.0.3\"\n",
		"two upgrades":       "verifyVtGateVersion \"23.0.6\"\nupgradeToLatest\nupgradeToLatest\nverifyVtGateVersion \"24.0.3\"\n",
		"no check before":    "upgradeToLatest\nverifyVtGateVersion \"24.0.3\"\n",
		"no check after":     "verifyVtGateVersion \"23.0.6\"\nupgradeToLatest\n",
		"variable after":     "verifyVtGateVersion \"23.0.6\"\nupgradeToLatest\nverifyVtGateVersion \"$NEW\"\n",
		"definition only":    "function upgradeToLatest() {\n}\nverifyVtGateVersion \"23.0.6\"\nverifyVtGateVersion \"24.0.3\"\n",
		"single check total": "verifyVtGateVersion \"23.0.6\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := setUpgradeTestVtGateVersions(content, "23.0.8", "24.0.6"); err == nil {
				t.Error("setUpgradeTestVtGateVersions() accepted the script")
			}
		})
	}
}

// release217Files are a trimmed copy of the vitess-operator files that updateVtopTests edits, as
// they stood on release-2.17 before the v2.17.2 release.
func release217Files() map[string]string {
	return map[string]string{
		"pkg/apis/planetscale/v2/defaults.go": "package v2\n\nconst (\n\tdefaultVitessLiteImage = \"vitess/lite:v24.0.3-mysql80\"\n\tdefaultMySQLImage      = \"mysql:8.0.40\"\n)\n",
		"test/endtoend/operator/101_initial_cluster.yaml": "    vtgate: vitess/lite:v23.0.6-mysql80\n" +
			"      mysql80Compatible: vitess/lite:v23.0.6-mysql80\n",
		"test/endtoend/operator/cluster_upgrade.yaml": "    vtgate: vitess/lite:v24.0.3-mysql80\n",
		"test/endtoend/operator/103_initial_cluster_vtctldclient_backup_schedule.yaml": "    vtgate: vitess/lite:v24.0.3-mysql84\n" +
			"    vtadmin: vitess/vtadmin:v24.0.3\n",
		"test/endtoend/upgrade_test.sh": "  checkPodSpecBySelectorWithTimeout example \"planetscale.com/component=vtgate\" 1 \"image: vitess/lite:v24.0.3-mysql80\"\n" +
			"verifyVtGateVersion \"23.0.6\"\n" +
			"upgradeToLatest\n" +
			"verifyVtGateVersion \"24.0.3\"\n",
		"test/endtoend/hpa_test.sh":              "verifyVtGateVersion \"24.0.3\"\n",
		"test/endtoend/unmanaged_tablet_test.sh": "echo no version check\n",
	}
}

// TestUpdateVtopTests runs updateVtopTests for a patch release.
func TestUpdateVtopTests(t *testing.T) {
	want := map[string]string{
		"pkg/apis/planetscale/v2/defaults.go": "package v2\n\nconst (\n\tdefaultVitessLiteImage = \"vitess/lite:v24.0.6-mysql80\"\n\tdefaultMySQLImage      = \"mysql:8.0.40\"\n)\n",
		"test/endtoend/operator/101_initial_cluster.yaml": "    vtgate: vitess/lite:v23.0.8-mysql80\n" +
			"      mysql80Compatible: vitess/lite:v23.0.8-mysql80\n",
		"test/endtoend/operator/cluster_upgrade.yaml": "    vtgate: vitess/lite:v24.0.6-mysql80\n",
		"test/endtoend/operator/103_initial_cluster_vtctldclient_backup_schedule.yaml": "    vtgate: vitess/lite:v24.0.6-mysql84\n" +
			"    vtadmin: vitess/vtadmin:v24.0.6\n",
		"test/endtoend/upgrade_test.sh": "  checkPodSpecBySelectorWithTimeout example \"planetscale.com/component=vtgate\" 1 \"image: vitess/lite:v24.0.6-mysql80\"\n" +
			"verifyVtGateVersion \"23.0.8\"\n" +
			"upgradeToLatest\n" +
			"verifyVtGateVersion \"24.0.6\"\n",
		"test/endtoend/hpa_test.sh":              "verifyVtGateVersion \"24.0.6\"\n",
		"test/endtoend/unmanaged_tablet_test.sh": "echo no version check\n",
	}

	dir := writeFiles(t, release217Files())

	if err := updateVtopTests("23.0.8", "24.0.6"); err != nil {
		t.Fatalf("updateVtopTests() returned an error: %v", err)
	}

	assertFiles(t, dir, want)
}

// mainFiles are a trimmed copy of the vitess-operator files that updateVtopTests edits, as main has
// them, which is where the release branch of a new major release, and its first release candidate,
// start from; defaultImage is the default vitess/lite image of defaults.go.
func mainFiles(defaultImage string) map[string]string {
	return map[string]string{
		"pkg/apis/planetscale/v2/defaults.go":             "package v2\n\nconst (\n\tdefaultVitessLiteImage = \"" + defaultImage + "\"\n)\n",
		"test/endtoend/operator/101_initial_cluster.yaml": "    vtgate: vitess/lite:v24.0.0-rc1-mysql80\n",
		"test/endtoend/operator/cluster_upgrade.yaml":     "    vtgate: vitess/lite:mysql80\n",
		"test/endtoend/operator/103_initial_cluster_vtctldclient_backup_schedule.yaml": "    vtgate: vitess/lite:mysql84\n" +
			"    vtadmin: vitess/vtadmin:latest\n",
		"test/endtoend/upgrade_test.sh": `  checkPodSpecBySelectorWithTimeout example "planetscale.com/component=vtgate" 1 '"image":"vitess/lite:mysql80"'` + "\n" +
			"verifyVtGateVersion \"24.0.0-rc1\"\n" +
			"upgradeToLatest\n" +
			"verifyVtGateVersion \"25.0.0\"\n",
		"test/endtoend/hpa_test.sh": "verifyVtGateVersion \"25.0.0\"\n",
	}
}

// TestUpdateVtopTestsFirstReleaseCandidate runs updateVtopTests for the first release candidate of
// a major release.
func TestUpdateVtopTestsFirstReleaseCandidate(t *testing.T) {
	want := map[string]string{
		"pkg/apis/planetscale/v2/defaults.go":             "package v2\n\nconst (\n\tdefaultVitessLiteImage = \"vitess/lite:v25.0.0-rc1-mysql80\"\n)\n",
		"test/endtoend/operator/101_initial_cluster.yaml": "    vtgate: vitess/lite:v24.0.6-mysql80\n",
		"test/endtoend/operator/cluster_upgrade.yaml":     "    vtgate: vitess/lite:v25.0.0-rc1-mysql80\n",
		"test/endtoend/operator/103_initial_cluster_vtctldclient_backup_schedule.yaml": "    vtgate: vitess/lite:v25.0.0-rc1-mysql84\n" +
			"    vtadmin: vitess/vtadmin:v25.0.0-rc1\n",
		"test/endtoend/upgrade_test.sh": `  checkPodSpecBySelectorWithTimeout example "planetscale.com/component=vtgate" 1 '"image":"vitess/lite:v25.0.0-rc1-mysql80"'` + "\n" +
			"verifyVtGateVersion \"24.0.6\"\n" +
			"upgradeToLatest\n" +
			"verifyVtGateVersion \"25.0.0-rc1\"\n",
		"test/endtoend/hpa_test.sh": "verifyVtGateVersion \"25.0.0-rc1\"\n",
	}

	dir := writeFiles(t, mainFiles("vitess/lite:mysql80"))

	if err := updateVtopTests("24.0.6", "25.0.0-rc1"); err != nil {
		t.Fatalf("updateVtopTests() returned an error: %v", err)
	}

	assertFiles(t, dir, want)
}

// TestUpdateVtopTestsFailures checks that the step fails, naming the problem and leaving every file
// as it was, when it cannot update the files correctly.
func TestUpdateVtopTestsFailures(t *testing.T) {
	tests := []struct {
		name    string
		files   map[string]string
		change  map[string]string
		wantErr string
	}{
		{
			name:    "default image without a MySQL flavor",
			files:   mainFiles("vitess/lite:latest"),
			wantErr: "does not name a MySQL flavor",
		},
		{
			name:    "unknown image tag",
			files:   release217Files(),
			change:  map[string]string{"test/endtoend/operator/cluster_upgrade.yaml": "    vtgate: vitess/lite:nightly-mysql80\n"},
			wantErr: "vitess/lite:nightly-mysql80",
		},
		{
			name:    "default image missing",
			files:   release217Files(),
			change:  map[string]string{"pkg/apis/planetscale/v2/defaults.go": "package v2\n"},
			wantErr: "found no vitess image",
		},
		{
			name:    "initial cluster without an image",
			files:   release217Files(),
			change:  map[string]string{"test/endtoend/operator/101_initial_cluster.yaml": "    replicas: 3\n"},
			wantErr: "found no vitess image",
		},
		{
			name:    "upgrade test missing",
			files:   release217Files(),
			change:  map[string]string{"test/endtoend/upgrade_test.sh": ""},
			wantErr: "upgrade_test.sh",
		},
		{
			name:    "version check expects a variable",
			files:   release217Files(),
			change:  map[string]string{"test/endtoend/hpa_test.sh": "verifyVtGateVersion \"${EXPECTED}\"\n"},
			wantErr: "${EXPECTED}",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := tt.files
			for name, content := range tt.change {
				if content == "" {
					delete(files, name)
				} else {
					files[name] = content
				}
			}

			dir := writeFiles(t, files)

			err := updateVtopTests("23.0.8", "24.0.6")
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("updateVtopTests() = %v, want an error containing %q", err, tt.wantErr)
			}

			assertFiles(t, dir, files)
		})
	}
}

// TestPlanFileUpdateRejectsInvalidGo checks that a rewrite that breaks defaults.go fails the step
// instead of reaching the release Pull Request.
func TestPlanFileUpdateRejectsInvalidGo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "defaults.go")

	if err := os.WriteFile(path, []byte("package v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, _, err := planFileUpdate(path, func(string) (string, error) {
		return "package v2\n\nconst x = \"vitess/lite:v24.0.6-mysql80\"\"\n", nil
	})
	if err == nil {
		t.Fatal("planFileUpdate() accepted invalid Go code")
	}
}

// assertFiles checks that the files under dir have the content of want.
func assertFiles(t *testing.T, dir string, want map[string]string) {
	t.Helper()

	for name, wantContent := range want {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}

		if string(got) != wantContent {
			t.Errorf("%s = %q, want %q", name, got, wantContent)
		}
	}
}

// writeFiles writes files to a temporary directory and makes it the working directory.
func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Chdir(dir)

	return dir
}
