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

// jsonRPCResponse is the part of a JSON-RPC response this suite inspects.
type jsonRPCResponse struct {
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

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
	var expected jsonRPCResponse
	if err := json.Unmarshal(vector.Response, &expected); err != nil {
		return fmt.Errorf("parsing the expected response: %w", err)
	}
	if expected.Error != nil {
		return CompareJSONWithOptions(vector.Response, actual, opts)
	}

	var reported jsonRPCResponse
	if err := json.Unmarshal(actual, &reported); err != nil {
		return fmt.Errorf("parsing the actual response: %w", err)
	}
	if reported.Result == nil {
		if reported.Error != nil {
			return fmt.Errorf("expected a result, got error %s", reported.Error)
		}
		return errors.New("the response carries neither a result nor an error")
	}

	// The specification is applied to the response without the fields Sonic
	// documents as extensions, which the document's additionalProperties: false
	// objects would otherwise reject outright - taking the rest of the response
	// with them.
	validated, err := withoutSpecExtensions(reported.Result, opts.SpecExtensions)
	if err != nil {
		return fmt.Errorf("removing the specification extensions: %w", err)
	}

	// Both checks run, so that a response which is invalid *and* reports the
	// wrong values says so once rather than over two runs.
	var errs []error
	if err := schemas.Validate(vector.Method, validated); err != nil {
		errs = append(errs, err)
	}
	if !vector.SpecOnly {
		if err := CompareJSONWithOptions(vector.Response, actual, opts); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// withoutSpecExtensions returns the result with the given paths removed, so
// that fields Sonic adds beyond the specification do not fail an
// additionalProperties: false object of the OpenRPC document.
//
// Paths are the ones CompareOptions uses, rooted at the response
// (".result.current.blockHeight"), so that one path names the same field for
// both the comparison and the validation. A path that names nothing in this
// response is not an error: the same table serves every method, and a field
// Sonic omits is the validation's business, not this function's.
func withoutSpecExtensions(result json.RawMessage, extensions map[string]string) (json.RawMessage, error) {
	if len(extensions) == 0 {
		return result, nil
	}
	var value any
	if err := json.Unmarshal(result, &value); err != nil {
		return nil, fmt.Errorf("parsing the result: %w", err)
	}
	removed := false
	for path := range extensions {
		segments, ok := strings.CutPrefix(path, ".result.")
		if !ok {
			return nil, fmt.Errorf("the extension path %q does not name a field of a result", path)
		}
		if removeAtPath(value, strings.Split(segments, ".")) {
			removed = true
		}
	}
	if !removed {
		return result, nil
	}
	stripped, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("re-encoding the result: %w", err)
	}
	return stripped, nil
}

// removeAtPath deletes the field the segments name from the decoded JSON value
// and reports whether it removed anything. Only object segments are followed:
// no extension is inside an array today, and silently walking one would hide a
// path that stopped matching.
func removeAtPath(value any, segments []string) bool {
	object, ok := value.(map[string]any)
	if !ok || len(segments) == 0 {
		return false
	}
	if len(segments) == 1 {
		if _, found := object[segments[0]]; !found {
			return false
		}
		delete(object, segments[0])
		return true
	}
	return removeAtPath(object[segments[0]], segments[1:])
}
