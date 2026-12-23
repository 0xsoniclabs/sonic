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
	"maps"
	"slices"
	"strings"
)

// This file is the single place where Sonic's deviations from the
// execution-apis test vectors are tracked. Every entry names a reason, and
// every entry that is expected to go away names the issue or pull request
// that removes it.
//
// There are two kinds of entries:
//
//   - skipped: the vector is not run. Use it for methods Sonic does not
//     implement and for behavior Sonic intentionally does not share with
//     Ethereum. These are permanent until Sonic decides otherwise.
//
//   - knownFailure: the vector is run. The entry names the difference it stands
//     for. If the response differs in exactly that, the test is reported as
//     skipped with the reason, so the periodic job stays green. If it differs
//     in anything else, the test fails, so another bug is never masked by the
//     known one. If it passes, the test fails and asks for the entry to be
//     removed, so a fix is never masked by a stale entry.
//
// An entry matches a method ("eth_getProof") or one vector of a method
// ("eth_getLogs/filter-error-future-block-range.io"). Known
// failures are listed per vector, so that each fixed vector is reported.
//
// Updating the execution-apis version: run the suite, then
//   - add a knownFailure for every new failure that is a Sonic bug (with an
//     issue), or a skipped entry if it is an accepted difference,
//   - delete every entry the run reports as passing or as unused.

type exceptionKind int

const (
	skipped exceptionKind = iota
	knownFailure
)

type exception struct {
	kind   exceptionKind
	reason string
	// tracking is the issue or pull request that removes the exception. It is
	// empty for permanent exceptions.
	tracking string
	// diff is how the response differs from the recorded one. It is set for
	// known failures only.
	diff difference
}

var exceptions = map[string]exception{
	// --- Methods Sonic does not implement ---
	"eth_getProof":            {kind: skipped, reason: "not implemented"},
	"eth_getStorageValues":    {kind: skipped, reason: "not implemented"},
	"eth_capabilities":        {kind: skipped, reason: "not implemented"},
	"eth_baseFee":             {kind: skipped, reason: "not implemented"},
	"debug_getRawBlock":       {kind: skipped, reason: "not implemented"},
	"debug_getRawHeader":      {kind: skipped, reason: "not implemented"},
	"debug_getRawReceipts":    {kind: skipped, reason: "not implemented"},
	"debug_getRawTransaction": {kind: skipped, reason: "Sonic serves eth_getRawTransactionByHash instead"},
	"testing_buildBlockV1":    {kind: skipped, reason: "test-only method, not part of Sonic"},

	// --- Intentional differences ---
	"txpool_content":     {kind: skipped, reason: "Sonic's pool semantics differ"},
	"txpool_contentFrom": {kind: skipped, reason: "Sonic's pool semantics differ"},
	"txpool_status":      {kind: skipped, reason: "Sonic's pool semantics differ"},
	"eth_estimateGas/estimate-with-eip4844.io": {
		kind: skipped, reason: "Sonic does not accept transactions with blobs, the Ethereum rules of the replayed chain do",
	},

	// --- Not supported by the test setup yet ---
	"eth_sendRawTransaction": {kind: skipped, reason: "needs a live transaction pool in the replay backend"},
	"eth_simulateV1":         {kind: skipped, reason: "most vectors fail, to be triaged; a common difference is baseFeePerGas"},

	// --- Known Sonic bugs, tracked ---
	"eth_call/call-callenv.io": {
		kind: knownFailure, reason: "BASEFEE is the block's in a call without a gas price, instead of zero",
		tracking: "TODO: open issue",
		diff:     difference{response: `{"result":"0x0000000000000000000000000000000000000000000000000000000000000036000000000000000000000000000000000000000000000000000c72dd9d5e883e00000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001a21397000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000"}`},
	},
	"eth_getTransactionByHash/get-access-list.io":            missingKeys(".result.blockTimestamp", ".result.yParity"),
	"eth_getTransactionByHash/get-blob-tx.io":                missingKeys(".result.blockTimestamp", ".result.yParity"),
	"eth_getTransactionByHash/get-dynamic-fee.io":            missingKeys(".result.blockTimestamp", ".result.yParity"),
	"eth_getTransactionByHash/get-legacy-create.io":          missingKeys(".result.blockTimestamp"),
	"eth_getTransactionByHash/get-legacy-input.io":           missingKeys(".result.blockTimestamp"),
	"eth_getTransactionByHash/get-legacy-tx.io":              missingKeys(".result.blockTimestamp"),
	"eth_getTransactionByHash/get-setcode-tx.io":             missingKeys(".result.blockTimestamp", ".result.yParity"),
	"eth_getTransactionByBlockHashAndIndex/get-block-n.io":   missingKeys(".result.blockTimestamp"),
	"eth_getTransactionByBlockNumberAndIndex/get-block-n.io": missingKeys(".result.blockTimestamp"),
	"eth_getBlockByHash/get-block-by-hash.io":                missingKeys(".result.transactions.*.blockTimestamp"),
	"eth_getBlockByNumber/get-latest.io":                     missingKeys(".result.transactions.*.blockTimestamp"),
	"eth_getBlockByNumber/get-safe.io":                       missingKeys(".result.transactions.*.blockTimestamp"),
	"eth_getBlockByNumber/get-finalized.io":                  missingKeys(".result.transactions.*.blockTimestamp"),
	"eth_getTransactionReceipt/get-blob-tx.io":               missingKeys(".result.blobGasPrice", ".result.blobGasUsed"),
	"eth_createAccessList/create-al-abi-revert.io": {
		kind: knownFailure, reason: "a call from the zero address without funds fails instead of reverting",
		tracking: "TODO: open issue",
		diff:     difference{response: `{"error":{"code":-32000,"message":"failed to apply transaction from sender 0x0000000000000000000000000000000000000000 and nonce 0: insufficient funds for gas * price + value: address 0x0000000000000000000000000000000000000000 have 103418778 want 2739906300000"}}`},
	},
}

// missingKeys is the known failure of a response that lacks the given keys only.
func missingKeys(paths ...string) exception {
	return exception{
		kind:     knownFailure,
		reason:   "the response misses " + strings.Join(paths, ", "),
		tracking: "TODO: open issue",
		diff:     difference{missing: paths},
	}
}

// unusedExceptions returns the keys of the exceptions that apply to none of the
// given vectors, in order. Such an entry is misspelled, or the vector it was
// added for was renamed or removed.
func unusedExceptions(vectors map[string][]TestVector) []string {
	unused := maps.Clone(exceptions)
	for method, testVectors := range vectors {
		delete(unused, method)
		for _, vector := range testVectors {
			delete(unused, method+"/"+vector.Name())
		}
	}
	return slices.Sorted(maps.Keys(unused))
}

func (e exception) describe() string {
	if e.tracking == "" {
		return e.reason
	}
	return e.reason + " (" + e.tracking + ")"
}
