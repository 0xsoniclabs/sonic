// Copyright 2026 Sonic Operations Ltd
// This file is part of the Sonic Client
//
// Sonic is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// Sonic is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with Sonic. If not, see <http://www.gnu.org/licenses/>.

package version

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStringWithCommit_ReturnsAvailableInfo(t *testing.T) {
	version, commit, date, dirty := _version, gitCommit, gitDate, gitDirty
	t.Cleanup(func() { _version, gitCommit, gitDate, gitDirty = version, commit, date, dirty })

	release := Version{Major: 1, Minor: 2, Patch: 3}
	candidate := Version{Major: 1, Minor: 2, Patch: 3, ReleaseCandidate: 4}
	development := Version{Major: 1, Minor: 2, IsDevelopment: true}

	tests := map[string]struct {
		version      Version
		commit, date string
		dirty        bool
		expected     string
	}{
		"no git info": {
			version:  release,
			expected: "1.2.3",
		},
		"no git info with release candidate": {
			version:  candidate,
			expected: "1.2.3-rc.4",
		},
		"no git info with dev version": {
			version:  development,
			expected: "1.2.0-dev",
		},
		"commit": {
			version: release, commit: "0123456789abcdef",
			expected: "1.2.3-01234567",
		},
		"too short commit": {
			version: release, commit: "0123456",
			expected: "1.2.3",
		},
		"date": {
			version: release, date: "1700000000",
			expected: "1.2.3-1700000000",
		},
		"dirty": {
			version: release, dirty: true,
			expected: "1.2.3-dirty",
		},
		"release": {
			version: release, commit: "0123456789abcdef", date: "1700000000",
			expected: "1.2.3-01234567-1700000000",
		},
		"release with local changes": {
			version: release, commit: "0123456789abcdef", date: "1700000000", dirty: true,
			expected: "1.2.3-01234567-1700000000-dirty",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_version, gitCommit, gitDate, gitDirty = test.version, test.commit, test.date, test.dirty
			require.Equal(t, test.expected, StringWithCommit())
		})
	}
}

func TestMakeVersion_AcceptValidVersionNumber(t *testing.T) {
	tests := map[string]struct {
		major, minor, patch int
		preRelease          string
	}{
		"1.2.3":        {major: 1, minor: 2, patch: 3},
		"1.2.0-dev":    {major: 1, minor: 2, preRelease: "dev"},
		"1.2.3-rc.4":   {major: 1, minor: 2, patch: 3, preRelease: "rc.4"},
		"1.2.3-rc.255": {major: 1, minor: 2, patch: 3, preRelease: "rc.255"},
	}

	for want, test := range tests {
		version, err := makeVersion(test.major, test.minor, test.patch, test.preRelease)
		if err != nil {
			t.Errorf("version %s returned an error: %v", want, err)
		}
		if got := version.String(); got != want {
			t.Errorf("version %s produces wrong result, got %q", want, got)
		}
	}
}

func TestMakeVersion_DetectsInvalidVersionNumber(t *testing.T) {
	tests := map[string]struct {
		major, minor, patch int
		preRelease          string
	}{
		"invalid pre-release format":        {major: 1, minor: 2, patch: 3, preRelease: "xy"},
		"invalid release candidate":         {major: 1, minor: 2, patch: 3, preRelease: "rc"},
		"missing dot in release candidate":  {major: 1, minor: 2, patch: 3, preRelease: "rc1"},
		"non-numeric release candidate":     {major: 1, minor: 2, patch: 3, preRelease: "rc.X"},
		"negative release candidate":        {major: 1, minor: 2, patch: 3, preRelease: "rc.-1"},
		"release candidate 0":               {major: 1, minor: 2, patch: 3, preRelease: "rc.0"},
		"release candidate exceeding 8-bit": {major: 1, minor: 2, patch: 3, preRelease: "rc.256"},
		"patch version in development":      {major: 1, minor: 2, patch: 3, preRelease: "dev"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := makeVersion(test.major, test.minor, test.patch, test.preRelease)
			if err == nil {
				t.Errorf("expected an error, got nil")
			}
		})
	}
}

func TestParseBuildInfo_ExtractsGitInfoOfSonic(t *testing.T) {
	const sonic = "github.com/0xsoniclabs/sonic"
	tests := map[string]struct {
		module                string
		revision, time, dirty string
		wantCommit, wantDate  string
		wantDirty             bool
	}{
		"empty revision": {
			module: sonic, revision: "",
			wantCommit: "",
		},
		"revision": {
			module: sonic, revision: "abc",
			wantCommit: "abc",
		},
		"dirty": {
			module: sonic, dirty: "true",
			wantDirty: true,
		},
		"not dirty": {
			module: sonic, dirty: "false",
			wantDirty: false,
		},
		"invalid dirty": {
			module: sonic, dirty: "maybe",
			wantDirty: false,
		},
		"valid time": {
			module: sonic, time: "2023-11-14T22:13:20Z",
			wantDate: "1700000000",
		},
		"invalid time": {
			module: sonic, time: "yesterday",
			wantDate: "",
		},
		"all set": {
			module: sonic, revision: "abc", time: "2023-11-14T22:13:20Z", dirty: "true",
			wantCommit: "abc", wantDate: "1700000000", wantDirty: true,
		},
		"other module": {
			module: "example.com/other", revision: "abc", time: "2023-11-14T22:13:20Z", dirty: "true",
			wantCommit: "", wantDate: "", wantDirty: false,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			commit, date, dirty := parseBuildInfo(&debug.BuildInfo{
				Main: debug.Module{Path: test.module},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: test.revision},
					{Key: "vcs.time", Value: test.time},
					{Key: "vcs.modified", Value: test.dirty},
				},
			})
			require.Equal(t, test.wantCommit, commit)
			require.Equal(t, test.wantDate, date)
			require.Equal(t, test.wantDirty, dirty)
		})
	}
}

func TestGitInfo_IsEmbeddedByGoBuild(t *testing.T) {
	if _, err := os.Stat("../.git"); os.IsNotExist(err) {
		t.Skip("not a git checkout")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}

	head, err := exec.Command("git", "-c", "log.showSignature=false", "log", "-1", "--format=%H %ct").Output()
	require.NoError(t, err)
	commit, date, _ := strings.Cut(strings.TrimSpace(string(head)), " ")

	binary := filepath.Join(t.TempDir(), "sonictool")
	build := exec.Command("go", "build", "-o", binary, "../cmd/sonictool")
	build.Stderr = os.Stderr
	require.NoError(t, build.Run())
	output, err := exec.Command(binary, "--version").Output()
	require.NoError(t, err)
	require.Contains(t, string(output), String()+"-"+commit[:8]+"-"+date)
}
