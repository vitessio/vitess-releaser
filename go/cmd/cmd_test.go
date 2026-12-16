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

package cmd

import "testing"

func TestReleaseBeingMade(t *testing.T) {
	for _, tc := range []struct {
		name             string
		nextRelease      string
		nextIsGA         bool
		releaseFromIssue string
		rc               int
		wantRelease      string
		wantGA           bool
	}{
		{"no issue, a GA release", "25.0.0", true, "", 0, "25.0.0", true},
		{"no issue, a release candidate", "25.0.0", false, "", 1, "25.0.0-RC1", false},
		{"no issue, a patch release", "24.0.8", false, "", 0, "24.0.8", false},
		// A restart after v25.0.0 was tagged: the tags already give 25.0.1.
		{"the issue's GA release, after its tag", "25.0.1", false, "25.0.0", 0, "25.0.0", true},
		{"the issue's release candidate", "25.0.0", false, "25.0.0-RC2", 2, "25.0.0-RC2", false},
		{"the issue's patch release, after its tag", "24.0.9", false, "24.0.8", 0, "24.0.8", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release, ga := releaseBeingMade(tc.nextRelease, tc.nextIsGA, tc.releaseFromIssue, tc.rc)
			if release != tc.wantRelease || ga != tc.wantGA {
				t.Errorf("got %q, GA %v; want %q, GA %v", release, ga, tc.wantRelease, tc.wantGA)
			}
		})
	}
}
