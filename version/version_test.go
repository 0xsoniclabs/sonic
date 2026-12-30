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

func TestString_ReturnsAvailableInfo(t *testing.T) {
	version, tagged, commit, dirty := _version, isTagged, gitCommit, gitDirty
	t.Cleanup(func() { _version, isTagged, gitCommit, gitDirty = version, tagged, commit, dirty })

	const hash = "0123456789abcdef"
	tests := map[string]struct {
		tags, commit   string
		dirty          bool
		want, wantFull string
	}{
		"nothing":              {want: "unknown", wantFull: "unknown"},
		"too short commit":     {commit: "0123456", want: "unknown", wantFull: "unknown"},
		"commit":               {commit: hash, want: "01234567", wantFull: "01234567"},
		"dirty commit":         {commit: hash, dirty: true, want: "01234567-dirty", wantFull: "01234567-dirty"},
		"release":              {tags: "v1.2.3", commit: hash, want: "1.2.3", wantFull: "1.2.3-01234567"},
		"dirty release":        {tags: "v1.2.3", commit: hash, dirty: true, want: "1.2.3", wantFull: "1.2.3-01234567-dirty"},
		"release candidate":    {tags: "v1.2.3-rc.4", commit: hash, want: "1.2.3-rc.4", wantFull: "1.2.3-rc.4-01234567"},
		"tag without a commit": {tags: "v1.2.3", want: "1.2.3", wantFull: "1.2.3"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			_version, isTagged = latestRelease(test.tags)
			gitCommit, gitDirty = test.commit, test.dirty
			require.Equal(t, test.want, String())
			require.Equal(t, test.wantFull, StringWithCommit())
		})
	}
}

func TestParseTag_AcceptsReleaseTags(t *testing.T) {
	tests := map[string]Version{
		"v1.2.3":             {Major: 1, Minor: 2, Patch: 3},
		"v1.2.0":             {Major: 1, Minor: 2},
		"v1.2.3-rc.4":        {Major: 1, Minor: 2, Patch: 3, ReleaseCandidate: 4},
		"v1.2.3-rc.255":      {Major: 1, Minor: 2, Patch: 3, ReleaseCandidate: 255},
		"v65535.65535.65535": {Major: 65535, Minor: 65535, Patch: 65535},
	}
	for tag, want := range tests {
		t.Run(tag, func(t *testing.T) {
			got, ok := parseTag(tag)
			require.True(t, ok)
			require.Equal(t, want, got)
			require.Equal(t, tag, "v"+got.String())
		})
	}
}

func TestParseTag_RejectsOtherTags(t *testing.T) {
	for _, tag := range []string{
		"", "1.2.3", "v1.2", "v1.2.3.4", "v01.2.3", "v65536.0.0",
		"v1.2.3-xy", "v1.2.3-dev", "v1.2.3-rc", "v1.2.3-rc1", "v1.2.3-rc.X",
		"v1.2.3-rc.-1", "v1.2.3-rc.0", "v1.2.3-rc.256",
		"v1.2.3-12-g01234567", "prototype/v1.2.3",
	} {
		t.Run(tag, func(t *testing.T) {
			_, ok := parseTag(tag)
			require.False(t, ok)
		})
	}
}

func TestLatestRelease_ReturnsHighestReleaseTag(t *testing.T) {
	tests := map[string]string{
		"v1.2.3-rc.1,v1.2.3":             "1.2.3",
		"v1.2.3,v1.2.3-rc.1":             "1.2.3",
		"v1.2.3-rc.10,v1.2.3-rc.9":       "1.2.3-rc.10",
		"v1.10.0,v1.9.0":                 "1.10.0",
		"v1.2.3,v1.2.4-rc.1":             "1.2.4-rc.1",
		"v9-test,v1.2.3,v1.2.3-1-gabcde": "1.2.3",
	}
	for tags, want := range tests {
		t.Run(tags, func(t *testing.T) {
			got, ok := latestRelease(tags)
			require.True(t, ok)
			require.Equal(t, want, got.String())
		})
	}
}

func TestParseArchiveInfo_IgnoresUnexpandedPlaceholder(t *testing.T) {
	_, _, _, ok := parseArchiveInfo("$Format:%H,%ct,%(describe:tags=true,match=v[0-9]*)$\n")
	require.False(t, ok)

	commit, date, tag, ok := parseArchiveInfo("abc,1700000000,v1.2.3\n")
	require.True(t, ok)
	require.Equal(t, []string{"abc", "1700000000", "v1.2.3"}, []string{commit, date, tag})

	_, _, tag, ok = parseArchiveInfo("abc,1700000000,\n")
	require.True(t, ok)
	require.Empty(t, tag)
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

	head, err := exec.Command("git", "-c", "log.showSignature=false", "log", "-1", "--format=%H").Output()
	require.NoError(t, err)
	commit := strings.TrimSpace(string(head))

	binary := filepath.Join(t.TempDir(), "sonictool")
	build := exec.Command("go", "build", "-o", binary, "../cmd/sonictool")
	build.Stderr = os.Stderr
	require.NoError(t, build.Run())
	output, err := exec.Command(binary, "--version").Output()
	require.NoError(t, err)
	require.Contains(t, string(output), "version "+commit[:8])
}
