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

// difference describes how the response to a vector listed as a known failure
// differs from the recorded one. Exactly one of its fields is set.
type difference struct {
	// missing lists the paths of the keys the response lacks, rooted at the
	// response (".result.blockTimestamp"). A "*" segment stands for every
	// element of an array (".result.transactions.*.blockTimestamp").
	missing []string
	// result is the string reported as the result instead of the recorded one.
	result string
	// err is the message of the error reported instead of the recorded result.
	err string
}

// CheckKnownFailure checks that a response differs from the recorded one in the
// given difference and in nothing else. It returns nil if so, or an error
// describing what else differs.
//
// Missing keys are filled in with their recorded values, and the response has to
// pass CheckResponse then. The rest of the response is therefore held to the
// specification and to the recorded values like any other.
func CheckKnownFailure(
	schemas ResultSchemas,
	vector TestVector,
	actual json.RawMessage,
	opts CompareOptions,
	diff difference,
) error {
	if len(diff.missing) > 0 {
		filled, err := fillMissingKeys(vector.Response, actual, diff.missing)
		if err != nil {
			return err
		}
		return CheckResponse(schemas, vector, filled, opts)
	}

	var reported struct {
		Result any `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(actual, &reported); err != nil {
		return fmt.Errorf("parsing the actual response: %w", err)
	}
	switch {
	case diff.err != "":
		if reported.Error == nil {
			return fmt.Errorf("expected the error %q, got the result %v", diff.err, reported.Result)
		}
		if reported.Error.Message != diff.err {
			return fmt.Errorf("expected the error %q, got %q", diff.err, reported.Error.Message)
		}
		return nil
	case diff.result != "":
		if reported.Error != nil {
			return fmt.Errorf("expected the result %s, got the error %q", diff.result, reported.Error.Message)
		}
		if reported.Result != diff.result {
			return fmt.Errorf("expected the result %s, got %v", diff.result, reported.Result)
		}
		return nil
	}
	return errors.New("the known failure names no difference")
}

// fillMissingKeys returns the actual response with the keys at the given paths
// added, taking their values from the expected response. It is an error if a path
// names a key that is reported, or no key at all: the known failure is then fixed
// at least in part, and its entry has to be updated.
func fillMissingKeys(expected, actual json.RawMessage, paths []string) (json.RawMessage, error) {
	var exp, act any
	if err := json.Unmarshal(expected, &exp); err != nil {
		return nil, fmt.Errorf("parsing the expected response: %w", err)
	}
	if err := json.Unmarshal(actual, &act); err != nil {
		return nil, fmt.Errorf("parsing the actual response: %w", err)
	}
	for _, path := range paths {
		segments := strings.Split(strings.TrimPrefix(path, "."), ".")
		filled, reported := fillAtPath(exp, act, segments)
		if reported > 0 {
			return nil, fmt.Errorf("%s is listed as missing, but is reported in %d place(s)", path, reported)
		}
		if filled == 0 {
			return nil, fmt.Errorf("%s is listed as missing, but names no recorded key", path)
		}
	}
	return json.Marshal(act)
}

// fillAtPath adds the key the segments name to the decoded actual value wherever
// the expected value has it. It returns the number of places it was added to, and
// the number of places that had it already. Differing structures are left to the
// comparison that follows.
func fillAtPath(expected, actual any, segments []string) (filled, reported int) {
	if segments[0] == "*" {
		exp, _ := expected.([]any)
		act, _ := actual.([]any)
		for i := range min(len(exp), len(act)) {
			f, r := fillAtPath(exp[i], act[i], segments[1:])
			filled += f
			reported += r
		}
		return filled, reported
	}

	exp, _ := expected.(map[string]any)
	act, _ := actual.(map[string]any)
	value, recorded := exp[segments[0]]
	if !recorded || act == nil {
		return 0, 0
	}
	present, exists := act[segments[0]]
	if len(segments) > 1 {
		return fillAtPath(value, present, segments[1:])
	}
	if exists {
		return 0, 1
	}
	act[segments[0]] = value
	return 1, 0
}
