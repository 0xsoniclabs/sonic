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

package execution_apis

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// specOnlyMarker is the comment the execution-apis test generator writes into
// an .io file whose recorded response values are not part of the specification
// (tools/cmd/rpctestgen/generate.go, from the test's SpecOnly flag). The
// upstream runner validates such a response against the OpenRPC schema only.
// The marker applies to the whole file, not to a single request/response pair.
const specOnlyMarker = "speconly:"

// TestVector represents a single JSON-RPC request/response pair from an .io file.
type TestVector struct {
	Request  json.RawMessage
	Response json.RawMessage
	Method   string // extracted from request for routing
	File     string // source .io file path
	Index    int    // pair index within the file (0-based)

	// SpecOnly reports that the source file carries the speconly marker, so the
	// recorded response documents one client's answer rather than a required
	// one. Only its shape may be compared, not its values.
	SpecOnly bool
}

// Name returns the name of the vector within its method: the name of its file,
// followed by the index of the pair for all but the first pair of the file.
func (v TestVector) Name() string {
	name := filepath.Base(v.File)
	if v.Index > 0 {
		name = fmt.Sprintf("%s[%d]", name, v.Index)
	}
	return name
}

// ParseIOFile parses a single .io file into a slice of TestVector.
// Format: lines starting with ">>" are requests, lines starting with "<<" are responses.
// Lines starting with "//" are comments; they carry no data except the
// file-level speconly marker, which is reported on every vector of the file.
func ParseIOFile(path string) ([]TestVector, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening .io file: %w", err)
	}
	defer func() { _ = f.Close() }()

	var (
		vectors  []TestVector
		request  json.RawMessage // the request awaiting its response
		specOnly bool
		scanner  = bufio.NewScanner(f)
	)

	// Increase scanner buffer for long lines. Some responses are very large
	// (eth_getLogs/no-topics.io holds a single line of ~21 MB).
	scanner.Buffer(make([]byte, 0, 1024*1024), 64*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())

		if line == "" {
			continue
		}

		if comment, isComment := strings.CutPrefix(line, "//"); isComment {
			if strings.Contains(comment, specOnlyMarker) {
				specOnly = true
			}
			continue
		}

		if strings.HasPrefix(line, ">>") {
			payload := strings.TrimSpace(strings.TrimPrefix(line, ">>"))
			if request != nil {
				return nil, fmt.Errorf("request without response in %s", path)
			}
			request = json.RawMessage(payload)
		} else if strings.HasPrefix(line, "<<") {
			payload := strings.TrimSpace(strings.TrimPrefix(line, "<<"))
			if request == nil {
				return nil, fmt.Errorf("response without preceding request in %s", path)
			}

			var rpcReq struct{ Method string }
			if err := json.Unmarshal(request, &rpcReq); err != nil {
				return nil, fmt.Errorf("parsing request JSON in %s: %w", path, err)
			}

			vectors = append(vectors, TestVector{
				Request:  request,
				Response: json.RawMessage(payload),
				Method:   rpcReq.Method,
				File:     path,
				Index:    len(vectors),
			})
			request = nil
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scanning .io file: %w", err)
	}

	if request != nil {
		return nil, fmt.Errorf("request without response in %s", path)
	}

	// The marker is file-level and may be read after the first pair was parsed.
	for i := range vectors {
		vectors[i].SpecOnly = specOnly
	}

	return vectors, nil
}

// DiscoverTestVectors returns all test vectors of the tests directory, grouped by
// method name (directory name).
func DiscoverTestVectors(testsDir string) (map[string][]TestVector, error) {
	ioFiles, err := filepath.Glob(filepath.Join(testsDir, "*", "*.io"))
	if err != nil {
		return nil, fmt.Errorf("globbing .io files in %s: %w", testsDir, err)
	}
	result := make(map[string][]TestVector)
	for _, ioFile := range ioFiles {
		vectors, err := ParseIOFile(ioFile)
		if err != nil {
			return nil, err
		}
		method := filepath.Base(filepath.Dir(ioFile))
		result[method] = append(result[method], vectors...)
	}
	return result, nil
}
