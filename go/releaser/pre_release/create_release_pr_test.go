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

package pre_release

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateLiteImages(t *testing.T) {
	file := filepath.Join(t.TempDir(), "101_initial_cluster.yaml")
	before := `spec:
  images:
    vtgate: vitess/lite:latest
    mysqld:
      mysql80Compatible: vitess/lite:mysql80
    vttablet: "vitess/lite:v24.0.6-percona80"
    vtctld: vitess/lite:v25.0 # the minor version
    vtadmin: vitess/vtadmin:latest
`
	want := `spec:
  images:
    vtgate: vitess/lite:v25.0
    mysqld:
      mysql80Compatible: vitess/lite:v25.0-mysql80
    vttablet: "vitess/lite:v25.0-percona80"
    vtctld: vitess/lite:v25.0 # the minor version
    vtadmin: vitess/vtadmin:latest
`
	if err := os.WriteFile(file, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}

	updateLiteImages(file, "25.0")

	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
