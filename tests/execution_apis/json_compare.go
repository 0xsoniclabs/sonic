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
	"fmt"
	"math/big"
	"reflect"
	"sort"
	"strings"

	"github.com/ethereum/go-ethereum/common/hexutil"
)

// CompareOptions tunes the comparison for known, accepted divergences between
// Sonic and the Ethereum specification.
type CompareOptions struct {
	// ByzantiumBlock is the block at which EIP-658 activates on the chain the
	// test vectors were recorded from. Receipts of blocks below it carry the
	// intermediate state root in the "root" field instead of "status". Sonic
	// executes every block with Byzantium rules and therefore never produces
	// such receipts, so a missing "root" is tolerated below this block - and
	// only there. Nil disables the tolerance entirely.
	ByzantiumBlock *big.Int

	// IgnoredValues maps a JSON path (e.g. ".result.current.forkId") to the
	// reason its value is a known, accepted permanent divergence between Sonic
	// and the specification. The key must still be present in the actual
	// response so that clients can parse it - only its value (including its
	// type, so a null stands for "not set") is exempt from comparison. A
	// missing key still fails.
	IgnoredValues map[string]string

	// IgnoredBlockValues is like IgnoredValues, but maps a key of a block or a
	// header (e.g. "size"), wherever in the response the block is.
	IgnoredBlockValues map[string]string

	// SpecExtensions maps a JSON path (e.g. ".result.current.blockHeight") to
	// the reason Sonic reports a field the specification does not describe. The
	// comparison tolerates extra keys already; this table exists for the
	// validation, which does not: the OpenRPC document declares many of its
	// objects additionalProperties: false, so an extension makes the whole
	// response invalid. A listed path is removed from the response before it is
	// validated, and everything else about the response is still held to the
	// specification. See CheckResponse.
	SpecExtensions map[string]string
}

// CompareJSON compares an actual JSON-RPC response against the expected one,
// with the accepted-divergence rules of the given options applied.
// It returns nil if they match, or an error describing the difference.
//
// Comparison rules:
//   - Objects: all keys in expected must be present in actual with matching values.
//     Extra keys in actual are tolerated (Sonic may add fields not in spec).
//   - Arrays: must have same length and elements must match positionally.
//   - Scalars: must be equal.
//   - null in expected must match null in actual.
func CompareJSON(expected, actual json.RawMessage, opts CompareOptions) error {
	var exp, act interface{}

	if err := json.Unmarshal(expected, &exp); err != nil {
		return fmt.Errorf("unmarshaling expected: %w", err)
	}
	if err := json.Unmarshal(actual, &act); err != nil {
		return fmt.Errorf("unmarshaling actual: %w", err)
	}

	c := comparator{opts: opts}
	return c.compareValues("", exp, act)
}

// comparator carries the comparison options down the recursion.
type comparator struct {
	opts CompareOptions
}

func (c comparator) compareValues(path string, expected, actual interface{}) error {
	// Known, accepted divergences: the key's presence is checked by the caller
	// (compareObjects), the value is deliberately not compared.
	if _, ignored := c.opts.IgnoredValues[path]; ignored {
		return nil
	}
	if expected == nil && actual == nil {
		return nil
	}
	if expected == nil && actual != nil {
		return fmt.Errorf("at %s: expected null, got %v", pathOrRoot(path), actual)
	}
	if expected != nil && actual == nil {
		return fmt.Errorf("at %s: expected %v, got null", pathOrRoot(path), expected)
	}

	switch exp := expected.(type) {
	case map[string]interface{}:
		act, ok := actual.(map[string]interface{})
		if !ok {
			return fmt.Errorf("at %s: expected object, got %T", pathOrRoot(path), actual)
		}
		return c.compareObjects(path, exp, act)

	case []interface{}:
		act, ok := actual.([]interface{})
		if !ok {
			return fmt.Errorf("at %s: expected array, got %T", pathOrRoot(path), actual)
		}
		return c.compareArrays(path, exp, act)

	default:
		// Scalar comparison (strings, numbers, bools)
		if !reflect.DeepEqual(expected, actual) {
			return fmt.Errorf("at %s: expected %v, got %v", pathOrRoot(path), expected, actual)
		}
		return nil
	}
}

func (c comparator) compareObjects(path string, expected, actual map[string]interface{}) error {
	var errs []string

	// Check all expected keys are present and match
	for key, expVal := range expected {
		childPath := path + "." + key
		actVal, exists := actual[key]
		if !exists {
			if c.isAcceptedPreByzantiumRoot(key, expected, actual) {
				continue
			}
			if c.isAcceptedMissingHeaderField(key, expected) {
				continue
			}
			errs = append(errs, fmt.Sprintf("at %s: missing key %q", pathOrRoot(path), key))
			continue
		}
		if c.isIgnoredBlockValue(key, expected) {
			continue
		}
		if c.isAcceptedPreByzantiumReceiptsRoot(key, expected) {
			continue
		}
		if c.isAcceptedPoWDifficulty(key, expected, actual) {
			continue
		}
		if err := c.compareValues(childPath, expVal, actVal); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if len(errs) > 0 {
		sort.Strings(errs)
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

// isIgnoredBlockValue reports whether a key is one of the IgnoredBlockValues of a
// block. The same key of any other object, like the "blobGasUsed" of a receipt, is
// still compared.
func (c comparator) isIgnoredBlockValue(key string, expected map[string]interface{}) bool {
	_, ignored := c.opts.IgnoredBlockValues[key]
	return ignored && isBlockObject(expected)
}

// isAcceptedPreByzantiumRoot reports whether a "root" key missing from a
// receipt is the known, accepted EIP-658 divergence rather than a defect.
//
// It only holds when all of the following are true, so that any other shape of
// missing "root" - including one on a Byzantium or later block, or one where
// Sonic starts producing pre-Byzantium receipts with a different value - is
// still reported as a failure:
//
//   - a Byzantium block is configured,
//   - the missing key is "root",
//   - the surrounding expected object is a receipt of a pre-Byzantium block,
//   - the actual receipt carries "status" in its place.
func (c comparator) isAcceptedPreByzantiumRoot(key string, expected, actual map[string]interface{}) bool {
	if key != "root" {
		return false
	}
	if _, hasStatus := actual["status"]; !hasStatus {
		return false
	}
	return c.isPreByzantium(expected["blockNumber"])
}

// isAcceptedPreByzantiumReceiptsRoot reports whether a differing "receiptsRoot"
// is the structural consequence of the accepted EIP-658 divergence rather than
// a defect.
//
// The receipts trie commits the intermediate state root before Byzantium and
// the status byte from Byzantium on. Sonic executes every block with Byzantium
// rules, so the receipts of a pre-Byzantium block - whose absent "root" is
// already tolerated by isAcceptedPreByzantiumRoot - necessarily hash to a
// different root. The tolerance holds only where that reasoning does:
//
//   - a Byzantium block is configured,
//   - the key is "receiptsRoot",
//   - the surrounding expected object is a block below that block.
//
// A receipts root differing at a Byzantium or later block is still a failure.
func (c comparator) isAcceptedPreByzantiumReceiptsRoot(key string, expected map[string]interface{}) bool {
	return key == "receiptsRoot" && c.isPreByzantium(expected["number"])
}

// isPreByzantium reports whether a decoded JSON value is the number of a block
// below the configured Byzantium block.
func (c comparator) isPreByzantium(blockNumber any) bool {
	encoded, _ := blockNumber.(string)
	number, err := hexutil.DecodeBig(encoded)
	return err == nil && c.opts.ByzantiumBlock != nil && number.Cmp(c.opts.ByzantiumBlock) < 0
}

// isAcceptedPoWDifficulty reports whether a differing "difficulty" is the
// known, accepted consequence of Sonic having no proof of work rather than a
// defect. Sonic reports a difficulty of 0 for every block, while the blocks
// mined with proof of work on the chain the test vectors were recorded from
// carry their own difficulty. The tolerance holds only where that reasoning
// does:
//
//   - the key is "difficulty",
//   - the surrounding expected object is a block,
//   - the expected difficulty is not zero, so the block was mined,
//   - the actual difficulty is "0x0".
//
// A post-merge block, whose expected difficulty is zero, must still match, and
// any other reported difficulty is still a failure.
func (c comparator) isAcceptedPoWDifficulty(key string, expected, actual map[string]interface{}) bool {
	if key != "difficulty" || !isBlockObject(expected) {
		return false
	}
	if actual[key] != "0x0" {
		return false
	}
	want, _ := expected[key].(string)
	difficulty, err := hexutil.DecodeBig(want)
	return err == nil && difficulty.Sign() != 0
}

// isAcceptedMissingHeaderField reports whether a key missing from a block is a
// header field Sonic does not report by design rather than a defect.
//
// "parentBeaconBlockRoot" (Cancun) and "requestsHash" (Prague) are not part of
// Sonic's canonical header. Reporting them would make a client that recomputes
// the block hash from the JSON get a hash other than the block's. The
// tolerance covers only a missing key in a block: a reported value is still
// compared, and the keys are still required in any other object.
func (c comparator) isAcceptedMissingHeaderField(key string, expected map[string]interface{}) bool {
	if key != "parentBeaconBlockRoot" && key != "requestsHash" {
		return false
	}
	return isBlockObject(expected)
}

// isBlockObject reports whether an expected object is a block or a header,
// identified by its "number" and "parentHash" keys.
func isBlockObject(obj map[string]interface{}) bool {
	_, hasNumber := obj["number"]
	_, hasParentHash := obj["parentHash"]
	return hasNumber && hasParentHash
}

func (c comparator) compareArrays(path string, expected, actual []interface{}) error {
	if len(expected) != len(actual) {
		return fmt.Errorf("at %s: array length mismatch: expected %d, got %d",
			pathOrRoot(path), len(expected), len(actual))
	}

	var errs []string
	for i := range expected {
		childPath := fmt.Sprintf("%s[%d]", path, i)
		if err := c.compareValues(childPath, expected[i], actual[i]); err != nil {
			errs = append(errs, err.Error())
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

func pathOrRoot(path string) string {
	if path == "" {
		return "$"
	}
	return path
}
