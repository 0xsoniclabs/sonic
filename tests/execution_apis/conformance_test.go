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
	"flag"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/0xsoniclabs/sonic/api/ethapi"
	"github.com/0xsoniclabs/sonic/gossip"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/gossip/filters"
	"github.com/Fantom-foundation/lachesis-base/utils/cachescale"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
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

func TestConformance(t *testing.T) {
	chain := newReplayedChain(t)
	dispatcher := chain.dispatcher

	// Receipts of pre-Byzantium blocks of the recorded chain carry "root"
	// instead of "status"; see CompareOptions.ByzantiumBlock.
	//
	// The IgnoredValues table lists fields whose values are known, accepted
	// permanent divergences: the field must be present in Sonic's response so
	// clients can parse it, but its value is Sonic's own and is not compared.
	// The eth_config entries exist because Sonic's EIP-7910 response reports
	// Sonic's upgrade configuration, not Ethereum's fork configuration.
	compareOptions := CompareOptions{
		IgnoredValues: map[string]string{
			".result.current.activationTime":  "Sonic reports the upgrade-height block time, not the Ethereum fork time",
			".result.current.forkId":          "Sonic derives forkId with its own formula, not geth's EIP-7910 CRC",
			".result.current.blobSchedule":    "Sonic has no blobs; the schedule reports zero capacity",
			".result.current.systemContracts": "Sonic reports Sonic system contracts, not Ethereum mainnet ones",
			".result.last":                    "Sonic reports the previous upgrade config where the spec expects null",

			// Block header model. Each of these is a permanent property of
			// Sonic's own blocks, not a value it could report differently
			// without changing what a Sonic block is; the field must still be
			// present so that a client can parse the block.
			".result.extraData":             "Sonic packs the block time and duration into extraData, which the Ethereum block leaves free",
			".result.size":                  "the size follows from Sonic's own block encoding, extraData included",
			".result.blobGasUsed":           "Sonic carries no blobs; the field is present and zero",
			".result.excessBlobGas":         "Sonic carries no blobs; the field is present and zero",
			".result.withdrawalsRoot":       "Sonic commits to the empty withdrawals root on every block",
			".result.withdrawals":           "Sonic blocks carry no consensus layer withdrawals; the list is present and empty",
			".result.parentBeaconBlockRoot": "Sonic has no beacon chain; the field is present and zero",
			".result.requestsHash":          "Sonic produces no EIP-7685 requests; the field is present and holds the empty requests hash",
		},
		SpecExtensions: map[string]string{
			".result.current.blockHeight": "Sonic activates an upgrade with a transaction, so the block carrying it identifies the fork; EIP-7910 describes time-activated forks and has no field for it",
			".result.last.blockHeight":    "as above, for the previous upgrade",
		},
	}
	if chain.genesis.Config != nil {
		compareOptions.ByzantiumBlock = chain.genesis.Config.ByzantiumBlock
	}

	// Discover test vectors
	vectors, err := DiscoverTestVectors(chain.testsDir)
	if err != nil {
		t.Fatalf("Failed to discover test vectors: %v", err)
	}

	// Every response is validated against the OpenRPC document, and compared
	// against the recorded values unless the vector is marked speconly. See
	// CheckResponse.
	schemas, err := LoadResultSchemas(chain.openRPCFile)
	if err != nil {
		t.Fatalf("Failed to load the OpenRPC result schemas: %v", err)
	}

	// Run tests grouped by method
	for method, testVectors := range vectors {

		t.Run(method, func(t *testing.T) {
			// A method-wide exception is only ever a skip: a known failure
			// is tracked per vector, so that a fix of one vector is noticed.
			if e, ok := methodException(method); ok {
				t.Skipf("skipped: %s", e.describe())
			}

			for _, tv := range testVectors {
				tv := tv
				testName := filepath.Base(tv.File)
				if tv.Index > 0 {
					testName = fmt.Sprintf("%s[%d]", testName, tv.Index)
				}

				t.Run(testName, func(t *testing.T) {
					exc, hasException := vectorException(method, testName)
					if hasException && exc.kind == skipped {
						t.Skipf("skipped: %s", exc.describe())
					}

					// Execute
					actual, err := dispatcher.Call(t.Context(), tv.Request)
					if err != nil {
						t.Fatalf("Dispatcher call failed: %v", err)
					}

					// Validate against the specification, and compare against the
					// recorded values unless the specification leaves them free.
					err = CheckResponse(schemas, tv, actual, compareOptions)
					if hasException && exc.kind == knownFailure {
						if err == nil {
							t.Errorf("listed as a known failure, but passes now: "+
								"remove %s/%s from exceptions.go (%s)", method, testName, exc.describe())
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

// replayedChain is the recorded execution-apis chain replayed on a real ledger,
// together with a dispatcher serving the RPC APIs on top of the replay.
type replayedChain struct {
	// openRPCFile is the OpenRPC document of the execution-apis repository the
	// chain was recorded from, the specification the responses are validated
	// against.
	openRPCFile string

	// testsDir is the tests directory of the execution-apis repository the chain
	// and the test vectors were loaded from.
	testsDir string
	// genesis is the genesis of the recorded chain.
	genesis *core.Genesis
	// rawBlocks are the recorded blocks after the genesis block, in order.
	rawBlocks []*types.Block
	// dispatcher serves the RPC APIs over the replay. It is closed when the test
	// ends.
	dispatcher *Dispatcher
}

// newReplayedChain loads the recorded chain, replays it on a ledger and returns
// a dispatcher serving the result. The test is skipped if the execution-apis
// repository was not provided.
func newReplayedChain(t *testing.T) *replayedChain {
	t.Helper()

	if *executionAPIsDir == "" {
		t.Skip("Skipping conformance tests: -execution.apis flag not set")
	}

	testsDir := filepath.Join(*executionAPIsDir, "tests")

	genesis, err := LoadGenesis(filepath.Join(testsDir, "genesis.json"))
	if err != nil {
		t.Fatalf("Failed to load genesis: %v", err)
	}

	rawBlocks, err := LoadChain(filepath.Join(testsDir, "chain.rlp"))
	if err != nil {
		t.Fatalf("Failed to load chain: %v", err)
	}
	if len(rawBlocks) == 0 {
		t.Fatalf("The recorded chain %s holds no blocks", testsDir)
	}

	// Build a backend serving the chain replayed on a real ledger.
	backend, evmStore, err := BuildBackendFromReplay(t, genesis, rawBlocks)
	if err != nil {
		t.Fatalf("Failed to build backend from replay: %v", err)
	}

	dispatcher, err := NewDispatcher(buildAPIs(t, backend, evmStore))
	if err != nil {
		t.Fatalf("Failed to create dispatcher: %v", err)
	}
	t.Cleanup(dispatcher.Close)

	return &replayedChain{
		testsDir:    testsDir,
		openRPCFile: filepath.Join(*executionAPIsDir, "openrpc.json"),
		genesis:     genesis,
		rawBlocks:   rawBlocks,
		dispatcher:  dispatcher,
	}
}

// buildAPIs creates the RPC API list using the ethapi handlers. The log filters
// are served from the replay's EVM store, which holds the receipts and the log
// index the replay committed.
func buildAPIs(t *testing.T, backend ethapi.Backend, evmStore *evmstore.Store) []rpc.API {
	filterAPI := filters.NewPublicFilterAPI(
		newFiltersBackend(backend, evmStore),
		filters.DefaultConfig(),
	)
	t.Cleanup(func() { filters.StopPublicFilterAPI(filterAPI) })

	// The debug API's response limits are taken from the production defaults.
	gossipConfig := gossip.DefaultConfig(cachescale.Identity)

	nonceLock := new(ethapi.AddrLocker)
	return []rpc.API{
		{
			Namespace: "eth",
			Service:   ethapi.NewPublicEthereumAPI(backend),
		},
		{
			Namespace: "eth",
			Service:   ethapi.NewPublicBlockChainAPI(backend),
		},
		{
			Namespace: "net",
			Service:   &netAPI{chainID: backend.ChainID().Uint64()},
		},
		{
			Namespace: "eth",
			Service:   ethapi.NewPublicTransactionPoolAPI(backend, nonceLock),
		},
		{
			Namespace: "eth",
			Service:   filterAPI,
		},
		{
			Namespace: "debug",
			Service: ethapi.NewPublicDebugAPI(
				backend,
				gossipConfig.MaxResponseSize,
				gossipConfig.StructLogLimit,
				false, // JS tracers are not part of the spec
			),
		},
		{
			Namespace: "txpool",
			Service:   ethapi.NewPublicTxPoolAPI(backend),
		},
	}
}

// netAPI implements the net namespace for conformance tests.
type netAPI struct {
	chainID uint64
}

// Version returns the network ID.
func (api *netAPI) Version() string {
	return new(big.Int).SetUint64(api.chainID).String()
}
