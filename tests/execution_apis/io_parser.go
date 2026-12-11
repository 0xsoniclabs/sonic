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

// jsonRPCRequest is used to extract the method name from a request.
type jsonRPCRequest struct {
	Method string `json:"method"`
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
		requests []json.RawMessage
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
			requests = append(requests, json.RawMessage(payload))
		} else if strings.HasPrefix(line, "<<") {
			payload := strings.TrimSpace(strings.TrimPrefix(line, "<<"))
			if len(requests) == 0 {
				return nil, fmt.Errorf("response without preceding request in %s", path)
			}
			req := requests[len(requests)-1]
			requests = requests[:len(requests)-1]

			var rpcReq jsonRPCRequest
			if err := json.Unmarshal(req, &rpcReq); err != nil {
				return nil, fmt.Errorf("parsing request JSON in %s: %w", path, err)
			}

			vectors = append(vectors, TestVector{
				Request:  req,
				Response: json.RawMessage(payload),
				Method:   rpcReq.Method,
				File:     path,
				Index:    len(vectors),
			})
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scanning .io file: %w", err)
	}

	if len(requests) > 0 {
		return nil, fmt.Errorf("unpaired request(s) in %s", path)
	}

	// The marker is file-level and may be read after the first pair was parsed.
	for i := range vectors {
		vectors[i].SpecOnly = specOnly
	}

	return vectors, nil
}

// DiscoverTestVectors walks the tests directory and returns all test vectors
// grouped by method name (directory name).
func DiscoverTestVectors(testsDir string) (map[string][]TestVector, error) {
	result := make(map[string][]TestVector)

	entries, err := os.ReadDir(testsDir)
	if err != nil {
		return nil, fmt.Errorf("reading tests directory: %w", err)
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		methodDir := filepath.Join(testsDir, entry.Name())
		ioFiles, err := filepath.Glob(filepath.Join(methodDir, "*.io"))
		if err != nil {
			return nil, fmt.Errorf("globbing .io files in %s: %w", methodDir, err)
		}

		for _, ioFile := range ioFiles {
			vectors, err := ParseIOFile(ioFile)
			if err != nil {
				return nil, err
			}
			result[entry.Name()] = append(result[entry.Name()], vectors...)
		}
	}

	if len(result) == 0 {
		return nil, fmt.Errorf("no test vectors found in %s", testsDir)
	}
	return result, nil
}
