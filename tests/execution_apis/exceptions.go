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
	"path"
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
//   - knownFailure: the vector is run. If it fails, the test is reported as
//     skipped with the reason, so the periodic job stays green. If it passes,
//     the test fails and asks for the entry to be removed, so a fix is never
//     masked by a stale entry.
//
// An entry matches a method ("eth_getProof") or one vector of a method
// ("eth_getLogs/filter-error-future-block-range.io"). A vector key may use
// path.Match patterns ("eth_getTransactionByBlockHashAndIndex/*.io"); prefer
// exact keys for known failures, so that each fixed vector is reported.
//
// Updating the execution-apis version: run the suite, then
//   - add a knownFailure for every new failure that is a Sonic bug (with an
//     issue), or a skipped entry if it is an accepted difference,
//   - delete every entry the run reports as passing.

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
		kind: skipped, reason: "Sonic does not accept blob transactions",
	},

	// --- Not supported by the test setup yet ---
	"eth_sendRawTransaction":                  {kind: skipped, reason: "needs a live transaction pool in the fake backend"},
	"eth_feeHistory":                          {kind: skipped, reason: "needs fee history in the fake backend (fixed by #1167, re-check)"},
	"eth_simulateV1":                          {kind: skipped, reason: "not wired in the test dispatcher yet (#1168, #1379, re-check)"},
	"eth_getStorageAt":                        {kind: skipped, reason: "re-check after #1392"},
	"eth_getTransactionCount":                 {kind: skipped, reason: "not wired in the fake backend yet"},
	"eth_getTransactionByBlockNumberAndIndex": {kind: skipped, reason: "not wired in the fake backend yet"},

	// --- Known Sonic bugs, tracked ---
	"eth_getLogs/filter-error-future-block-range.io": {
		kind: knownFailure, reason: "block range errors are not reported as invalid params",
		tracking: "https://github.com/0xsoniclabs/sonic/pull/1166",
	},
	"eth_getLogs/filter-error-reversed-block-range.io": {
		kind: knownFailure, reason: "block range errors are not reported as invalid params",
		tracking: "https://github.com/0xsoniclabs/sonic/pull/1166",
	},
	"eth_getBlockByNumber/get-block-london-fork.io": {
		kind: knownFailure, reason: "header fields (difficulty, withdrawals, ...) are not reported",
		tracking: "https://github.com/0xsoniclabs/sonic/pull/1184",
	},
	"eth_getBlockByNumber/get-block-shanghai-fork.io": {
		kind: knownFailure, reason: "header fields (difficulty, withdrawals, ...) are not reported",
		tracking: "https://github.com/0xsoniclabs/sonic/pull/1184",
	},
	"eth_getBlockByNumber/get-block-cancun-fork.io": {
		kind: knownFailure, reason: "header fields (difficulty, withdrawals, ...) are not reported",
		tracking: "https://github.com/0xsoniclabs/sonic/pull/1184",
	},
	"eth_getBlockByNumber/get-block-prague-fork.io": {
		kind: knownFailure, reason: "header fields (difficulty, withdrawals, ...) are not reported",
		tracking: "https://github.com/0xsoniclabs/sonic/pull/1184",
	},
	"eth_getBlockByNumber/get-genesis.io": {
		kind: knownFailure, reason: "difficulty is reported as constant 0",
		tracking: "https://github.com/0xsoniclabs/sonic/pull/1184",
	},
	"eth_call/call-callenv*.io": {
		kind: knownFailure, reason: "DIFFICULTY in the RPC block context is not the header's",
		tracking: "https://github.com/0xsoniclabs/sonic/pull/1184",
	},
	"eth_getTransactionByHash/get-access-list.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getTransactionByHash/get-blob-tx.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getTransactionByHash/get-dynamic-fee.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getTransactionByHash/get-legacy-create.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getTransactionByHash/get-legacy-input.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getTransactionByHash/get-legacy-tx.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getTransactionByHash/get-setcode-tx.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getTransactionByBlockHashAndIndex/*.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getBlockByHash/get-block-by-hash.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getBlockByNumber/get-latest.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getBlockByNumber/get-safe.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getBlockByNumber/get-finalized.io": {
		kind: knownFailure, reason: "transactions miss the blockTimestamp field",
		tracking: "TODO: open issue",
	},
	"eth_getTransactionReceipt/get-blob-tx.io": {
		kind: knownFailure, reason: "receipts miss blobGasUsed and blobGasPrice",
		tracking: "TODO: open issue",
	},
	"eth_call/call-eip7702-delegation.io": {
		kind: knownFailure, reason: "eth_call does not follow an EIP-7702 delegation",
		tracking: "TODO: open issue",
	},
	"eth_estimateGas/estimate-with-eip7702.io[1]": {
		kind: knownFailure, reason: "gas estimation rejects set-code transactions",
		tracking: "TODO: open issue",
	},
	"eth_createAccessList/create-al-abi-revert.io": {
		kind: knownFailure, reason: "a call from the zero address without funds fails instead of reverting",
		tracking: "TODO: open issue",
	},
}

// methodException returns the exception that applies to a whole method.
func methodException(method string) (exception, bool) {
	e, ok := exceptions[method]
	return e, ok
}

// vectorException returns the exception that applies to one vector of a
// method, matching exact keys first and patterns after.
func vectorException(method, vector string) (exception, bool) {
	key := method + "/" + vector
	if e, ok := exceptions[key]; ok {
		return e, true
	}
	for pattern, e := range exceptions {
		if !strings.HasPrefix(pattern, method+"/") {
			continue
		}
		if ok, _ := path.Match(pattern, key); ok {
			return e, true
		}
	}
	return exception{}, false
}

func (e exception) describe() string {
	if e.tracking == "" {
		return e.reason
	}
	return e.reason + " (" + e.tracking + ")"
}
