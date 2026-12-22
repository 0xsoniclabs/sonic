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
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// CheckResponse checks the response a vector produced.
//
// Every response is validated against the OpenRPC document, and a response
// whose recorded values the specification requires is compared against them as
// well. The two checks answer different questions and neither implies the
// other:
//
//   - The comparison asks whether Sonic reports the same values another client
//     reported. It is the stronger check where it applies, but it is blind by
//     construction where the suite accepts a divergence: an IgnoredValues path
//     is not compared at all, not even its type, and a key Sonic adds beyond
//     the recorded response is tolerated.
//   - The validation asks whether the response is a valid answer at all. It
//     covers exactly those blind spots, so an accepted divergence stops the
//     comparison without also disabling the format check.
//
// A vector marked speconly is validated only: the specification does not
// require its recorded values, which is what the marker records (see
// TestVector.SpecOnly).
//
// Error responses are compared rather than validated. The specification does
// not describe them - the execution-apis checker skips them for that reason
// (tools/cmd/speccheck/check.go, "skip validation of errors, they haven't been
// standardized") - so the recorded error is the only available expectation.
func CheckResponse(
	schemas ResultSchemas,
	vector TestVector,
	actual json.RawMessage,
	opts CompareOptions,
) error {
	var expected, reported map[string]any
	if err := json.Unmarshal(vector.Response, &expected); err != nil {
		return fmt.Errorf("parsing the expected response: %w", err)
	}
	if _, failed := expected["error"]; failed {
		return CompareJSON(vector.Response, actual, opts)
	}
	if err := json.Unmarshal(actual, &reported); err != nil {
		return fmt.Errorf("parsing the actual response: %w", err)
	}
	result, found := reported["result"]
	if !found {
		return fmt.Errorf("expected a result, got %s", actual)
	}

	// The specification is applied to the response without the fields Sonic
	// documents as extensions, which the document's additionalProperties: false
	// objects would otherwise reject outright - taking the rest of the response
	// with them. The comparison below still sees them.
	for path := range opts.SpecExtensions {
		segments, ok := strings.CutPrefix(path, ".result.")
		if !ok {
			return fmt.Errorf("the extension path %q does not name a field of a result", path)
		}
		removeAtPath(result, strings.Split(segments, "."))
	}

	// Both checks run, so that a response which is invalid *and* reports the
	// wrong values says so once rather than over two runs.
	err := schemas.Validate(vector.Method, result)
	if !vector.SpecOnly {
		err = errors.Join(err, CompareJSON(vector.Response, actual, opts))
	}
	return err
}

// removeAtPath deletes the field the segments name, if present, from the decoded
// JSON value. Only object segments are followed: no extension is inside an array
// today.
func removeAtPath(value any, segments []string) {
	object, _ := value.(map[string]any)
	if len(segments) == 1 {
		delete(object, segments[0])
		return
	}
	removeAtPath(object[segments[0]], segments[1:])
}
