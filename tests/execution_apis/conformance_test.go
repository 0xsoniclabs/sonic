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
	"bytes"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xsoniclabs/sonic/api/ethapi"
	"github.com/0xsoniclabs/sonic/gossip"
	"github.com/0xsoniclabs/sonic/gossip/filters"
	"github.com/Fantom-foundation/lachesis-base/utils/cachescale"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
	_ "github.com/ethereum/go-ethereum/eth/tracers/native" // as in sonicd
	"github.com/ethereum/go-ethereum/node"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
)

// executionAPIsDir is the checkout of github.com/ethereum/execution-apis the
// suite runs against, with its openrpc.json built. `make execution-apis-test`
// prepares the pinned version (see EXECUTION_APIS_REF) and sets it. Without
// it, the suite is skipped.
var executionAPIsDir = flag.String(
	"execution.apis",
	os.Getenv("EXECUTION_APIS_DIR"),
	"Path to a checkout of github.com/ethereum/execution-apis with openrpc.json built. "+
		"Defaults to $EXECUTION_APIS_DIR. If empty, the conformance tests are skipped.",
)

// acceptedDivergences returns the options the suite compares the responses with.
//
// The IgnoredValues table lists fields whose values are known, accepted
// permanent divergences: the field must be present in Sonic's response so
// clients can parse it, but its value is Sonic's own and is not compared.
// The eth_config entries exist because Sonic's EIP-7910 response reports
// Sonic's upgrade configuration, not Ethereum's fork configuration.
func acceptedDivergences() CompareOptions {
	return CompareOptions{
		IgnoredValues: map[string]string{
			".result.current.forkId":          "Sonic derives forkId with its own formula, not geth's EIP-7910 CRC",
			".result.current.blobSchedule":    "Sonic has no blobs; the schedule reports zero capacity",
			".result.current.systemContracts": "Sonic reports Sonic system contracts, not Ethereum mainnet ones",
			".result.current.activationTime":  "Sonic has no blob parameter forks, so it reports the time of the last upgrade instead of the last such fork",
			".result.last":                    "Sonic reports the previous upgrade config where the spec expects null",
		},
		// Block header model. Each of these is a permanent property of Sonic's
		// own blocks, not a value it could report differently without changing
		// what a Sonic block is; the field must still be present so that a
		// client can parse the block.
		IgnoredBlockValues: map[string]string{
			"extraData":       "Sonic packs the block time and duration into extraData, which the Ethereum block leaves free",
			"size":            "the size follows from Sonic's own block encoding, extraData included",
			"blobGasUsed":     "Sonic carries no blobs; the field is present and zero",
			"withdrawalsRoot": "Sonic commits to the empty withdrawals root on every block",
			"withdrawals":     "Sonic blocks carry no consensus layer withdrawals; the list is present and empty",
		},
		SpecExtensions: map[string]string{
			".result.current.blockHeight": "Sonic activates an upgrade with a transaction, so the block carrying it identifies the fork; EIP-7910 describes time-activated forks and has no field for it",
			".result.last.blockHeight":    "as above, for the previous upgrade",
		},
	}
}

func TestConformance(t *testing.T) {
	if *executionAPIsDir == "" {
		t.Skip("Skipping conformance tests: -execution.apis flag not set")
	}
	testsDir := filepath.Join(*executionAPIsDir, "tests")

	var genesis core.Genesis
	require.NoError(t, common.LoadJSON(filepath.Join(testsDir, "genesis.json"), &genesis))
	rawBlocks := loadChain(t, filepath.Join(testsDir, "chain.rlp"))

	server := rpc.NewServer()
	t.Cleanup(server.Stop)
	backend := newReplayBackend(t, &genesis, rawBlocks)
	require.NoError(t, node.RegisterApis(buildAPIs(t, backend), nil, server))

	// Receipts of pre-Byzantium blocks of the recorded chain carry "root"
	// instead of "status"; see CompareOptions.ByzantiumBlock.
	compareOptions := acceptedDivergences()
	compareOptions.ByzantiumBlock = genesis.Config.ByzantiumBlock

	vectors, err := DiscoverTestVectors(testsDir)
	require.NoError(t, err)
	for _, key := range unusedExceptions(vectors) {
		t.Errorf("the exception %q applies to no test vector: remove it from exceptions.go", key)
	}

	// Every response is validated against the OpenRPC document, and compared
	// against the recorded values unless the vector is marked speconly. See
	// CheckResponse.
	schemas, err := LoadResultSchemas(filepath.Join(*executionAPIsDir, "openrpc.json"))
	require.NoError(t, err)

	// Run tests grouped by method
	for method, testVectors := range vectors {

		t.Run(method, func(t *testing.T) {
			if e, ok := exceptions[method]; ok {
				require.Equal(t, skipped, e.kind, "known failures have to be listed per vector")
				t.Skipf("skipped: %s", e.describe())
			}

			for _, tv := range testVectors {
				testName := tv.Name()

				t.Run(testName, func(t *testing.T) {
					exc, hasException := exceptions[method+"/"+testName]
					if hasException && exc.kind == skipped {
						t.Skipf("skipped: %s", exc.describe())
					}

					// Execute
					actual := call(t, server, tv.Request)

					// Validate against the specification, and compare against the
					// recorded values unless the specification leaves them free.
					err := CheckResponse(schemas, tv, actual, compareOptions)
					if hasException && exc.kind == knownFailure {
						if err == nil {
							t.Errorf("listed as a known failure, but passes now: "+
								"remove %s/%s from exceptions.go (%s)", method, testName, exc.describe())
							return
						}
						if other := CheckKnownFailure(schemas, tv, actual, compareOptions, exc.diff); other != nil {
							t.Errorf("listed as a known failure (%s), but the response differs in another way than "+
								"exceptions.go names for %s/%s: %v\n  Full diff: %v",
								exc.describe(), method, testName, other, err)
							return
						}
						t.Skipf("known failure: %s\n  Diff: %v", exc.describe(), err)
					}
					if err != nil {
						t.Errorf("Response mismatch:\n"+
							"  Request:  %s\n"+
							"  Expected: %s\n"+
							"  Actual:   %s\n"+
							"  Diff:     %v",
							string(tv.Request),
							string(tv.Response),
							string(actual),
							err,
						)
					}
				})
			}
		})
	}
}

// loadChain reads the blocks of a chain.rlp file, a stream of RLP-encoded
// go-ethereum blocks (header + txs + uncles).
func loadChain(t *testing.T, path string) []*types.Block {
	f, err := os.Open(path)
	require.NoError(t, err)
	defer func() { _ = f.Close() }()

	stream := rlp.NewStream(f, 0)
	var blocks []*types.Block
	for {
		block := new(types.Block)
		err := stream.Decode(block)
		if err == io.EOF {
			require.NotEmpty(t, blocks, "%s holds no blocks", path)
			return blocks
		}
		require.NoError(t, err, "decoding block at index %d", len(blocks))
		blocks = append(blocks, block)
	}
}

// call sends a raw JSON-RPC request through the server's HTTP handler, as a node
// serves it, and returns the raw response.
func call(t *testing.T, server *rpc.Server, request json.RawMessage) json.RawMessage {
	httpRequest := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", bytes.NewReader(request))
	httpRequest.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httpRequest)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body)
	return recorder.Body.Bytes()
}

// buildAPIs creates the production RPC API handlers over the replayed chain.
func buildAPIs(t *testing.T, backend *replayBackend) []rpc.API {
	filterAPI := filters.NewPublicFilterAPI(backend, filters.DefaultConfig())
	t.Cleanup(func() { filters.StopPublicFilterAPI(filterAPI) })

	// The debug API's response limits are taken from the production defaults.
	gossipConfig := gossip.DefaultConfig(cachescale.Identity)

	nonceLock := new(ethapi.AddrLocker)
	return []rpc.API{
		{Namespace: "eth", Service: ethapi.NewPublicEthereumAPI(backend)},
		{Namespace: "eth", Service: ethapi.NewPublicBlockChainAPI(backend)},
		{Namespace: "net", Service: ethapi.NewPublicNetAPI(nil, backend.ChainID().Uint64())},
		{Namespace: "eth", Service: ethapi.NewPublicTransactionPoolAPI(backend, nonceLock)},
		{Namespace: "eth", Service: filterAPI},
		{
			Namespace: "debug",
			Service: ethapi.NewPublicDebugAPI(
				backend,
				gossipConfig.MaxResponseSize,
				gossipConfig.StructLogLimit,
				false, // JS tracers are not part of the spec
			),
		},
		{Namespace: "txpool", Service: ethapi.NewPublicTxPoolAPI(backend)},
	}
}
