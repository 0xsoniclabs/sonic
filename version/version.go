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

// This package derives Sonic's version from git; there is nothing to update by
// hand. A commit tagged vX.Y.Z or vX.Y.Z-rc.N has that release version, any other
// commit is identified by its hash.
package version

import (
	_ "embed"
	"fmt"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Get returns the release version. It returns false if the code was not built
// from a tagged commit, or if the build did not provide the tag.
func Get() (Version, bool) {
	return _version, isTagged
}

// String returns the release version, or StringWithCommit if there is none.
func String() string {
	if isTagged {
		return _version.String()
	}
	return StringWithCommit()
}

// StringWithCommit returns the release version, if any, followed by the short
// commit hash and the suffix "-dirty" if there were uncommitted changes. It
// returns "unknown" if none of this is available.
func StringWithCommit() string {
	var parts []string
	if isTagged {
		parts = append(parts, _version.String())
	}
	if len(gitCommit) >= 8 {
		parts = append(parts, gitCommit[:8])
	}
	if len(parts) == 0 {
		parts = append(parts, "unknown")
	}
	if gitDirty {
		parts = append(parts, "dirty")
	}
	return strings.Join(parts, "-")
}

// GitCommit returns the commit hash if available. If not, the empty string
// is returned.
func GitCommit() string {
	return gitCommit
}

// GitDate returns the commit date if available. If not, the empty string
// is returned.
func GitDate() string {
	return gitDate
}

// GitDirty returns true if the code was built with uncommitted changes. If
// this information is not available, false is returned.
func GitDirty() bool {
	return gitDirty
}

// Version represents a version of the code.
type Version struct {
	Major            int
	Minor            int
	Patch            int
	ReleaseCandidate uint8 // 0 for release versions, >0 for release candidates
	IsDevelopment    bool  // true for development versions
}

// IsRelease returns true if the version is a release version. It returns false
// if the version has a meta string or is dirty.
func (v Version) IsRelease() bool {
	return !v.IsDevelopment && v.ReleaseCandidate == 0
}

func (v Version) String() string {
	res := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.ReleaseCandidate > 0 {
		res += fmt.Sprintf("-rc.%d", v.ReleaseCandidate)
	}
	if v.IsDevelopment {
		res += "-dev"
	}
	return res
}

var _tagRE = regexp.MustCompile(`^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-rc\.([1-9]\d*))?$`)

// parseTag parses a release tag of the form vX.Y.Z or vX.Y.Z-rc.N. The numbers
// are limited to what fits into the network version number.
func parseTag(tag string) (Version, bool) {
	match := _tagRE.FindStringSubmatch(tag)
	if match == nil {
		return Version{}, false
	}
	var numbers [4]int
	for i, limit := range []int{16, 16, 16, 8} {
		if match[i+1] == "" {
			continue
		}
		number, err := strconv.ParseUint(match[i+1], 10, limit)
		if err != nil {
			return Version{}, false
		}
		numbers[i] = int(number)
	}
	return Version{
		Major:            numbers[0],
		Minor:            numbers[1],
		Patch:            numbers[2],
		ReleaseCandidate: uint8(numbers[3]),
	}, true
}

// latestRelease returns the highest release version in a comma-separated list
// of tags. Tags that are not release tags are ignored.
func latestRelease(tags string) (latest Version, found bool) {
	for tag := range strings.SplitSeq(tags, ",") {
		if version, ok := parseTag(tag); ok && (!found || latest.less(version)) {
			latest, found = version, true
		}
	}
	return latest, found
}

// less orders release versions; a release follows its release candidates.
func (v Version) less(other Version) bool {
	key := func(v Version) []int {
		// The wrap-around turns 0, which marks a release, into the maximum.
		return []int{v.Major, v.Minor, v.Patch, int(v.ReleaseCandidate - 1)}
	}
	return slices.Compare(key(v), key(other)) < 0
}

var (
	_version Version
	isTagged bool
)

// -- set by linker flags --------------------------------------------

// gitTags is the comma-separated list of tags of the commit, set by the
// Makefile. The Go toolchain does not embed them: it ignores tags of v2 and
// above because the module path has no major version suffix.
var gitTags = ""

// -- set by git archive ----------------------------------------------

// gitArchive holds the commit hash, date and tag in source archives, including
// those offered by GitHub. In a checkout it holds the unexpanded placeholder.
//
//go:embed git_archive.txt
var gitArchive string

// -- set from the VCS information embedded by the Go toolchain --------
//
// `go build` and `go install` embed it by default when run in a git checkout
// with git installed. `go test` and `go run` do not. Use -buildvcs=true to
// force it.

var (
	// gitCommit is the commit hash.
	gitCommit = ""

	// gitDate is the commit date as a Unix timestamp in seconds.
	gitDate = ""

	// gitDirty is true if there were uncommitted changes.
	gitDirty = false
)

func init() {
	tags := gitTags
	if commit, date, tag, ok := parseArchiveInfo(gitArchive); ok {
		gitCommit, gitDate, tags = commit, date, tag
	} else if info, ok := debug.ReadBuildInfo(); ok {
		gitCommit, gitDate, gitDirty = parseBuildInfo(info)
	}
	_version, isTagged = latestRelease(tags)
}

// parseBuildInfo extracts the VCS information from the given build info. Values
// that are not available are left empty.
func parseBuildInfo(info *debug.BuildInfo) (commit, date string, dirty bool) {
	// The VCS information describes the main module, which is not Sonic if this
	// package is used as a dependency.
	if info.Main.Path != "github.com/0xsoniclabs/sonic" {
		return "", "", false
	}
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			commit = setting.Value
		case "vcs.time":
			if t, err := time.Parse(time.RFC3339, setting.Value); err == nil {
				date = strconv.FormatInt(t.Unix(), 10)
			}
		case "vcs.modified":
			dirty = setting.Value == "true"
		}
	}
	return commit, date, dirty
}

// parseArchiveInfo extracts the commit, its date and its tag from the file
// expanded by git archive. It returns false if the file was not expanded.
func parseArchiveInfo(info string) (commit, date, tag string, ok bool) {
	fields := strings.Split(strings.TrimSuffix(info, "\n"), ",")
	if len(fields) != 3 || strings.HasPrefix(info, "$") {
		return "", "", "", false
	}
	return fields[0], fields[1], fields[2], true
}
