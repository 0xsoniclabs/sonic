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

package rpcs

import (
	"encoding/json"
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/tests"
	"github.com/0xsoniclabs/sonic/tests/contracts/counter"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

// TestTraceCalls_SeeTheSameStateAsEthCall checks that debug_traceCall,
// trace_call and trace_callMany simulate a call at block B on the state after
// B, as eth_call does, unless a transaction index is given. With a transaction
// index, the call is simulated on the state before that transaction of B.
func TestTraceCalls_SeeTheSameStateAsEthCall(t *testing.T) {
	net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{})

	contract, receipt, err := tests.DeployContract(net, counter.DeployCounter)
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	counterAddress := receipt.ContractAddress

	// The increment is the only change of the counter in its block, so the
	// counter is 0 before and 1 after the transaction.
	receipt, err = net.Apply(contract.IncrementCounter)
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	incrementIndex := hexutil.Uint(receipt.TransactionIndex)

	abi, err := counter.CounterMetaData.GetAbi()
	require.NoError(t, err)
	input, err := abi.Pack("getCount")
	require.NoError(t, err)
	call := map[string]any{
		"to":    counterAddress,
		"input": hexutil.Bytes(input),
	}

	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()
	rpcClient := client.Client()

	numTxs, err := client.TransactionCount(t.Context(), receipt.BlockHash)
	require.NoError(t, err)
	afterLastTx := hexutil.Uint(numTxs)

	var ethCallResult hexutil.Bytes
	require.NoError(t, rpcClient.Call(&ethCallResult, "eth_call", call, hexutil.EncodeBig(receipt.BlockNumber)))
	require.Equal(t, int64(1), new(big.Int).SetBytes(ethCallResult).Int64(),
		"eth_call must see the state after the block")

	type traceFunc func(t *testing.T, block any, config map[string]any) hexutil.Bytes
	tracers := map[string]traceFunc{
		"debug_traceCall": func(t *testing.T, block any, config map[string]any) hexutil.Bytes {
			config["tracer"] = "callTracer"
			var result struct {
				Output hexutil.Bytes `json:"output"`
			}
			require.NoError(t, rpcClient.Call(&result, "debug_traceCall", call, block, config))
			return result.Output
		},
		"trace_call": func(t *testing.T, block any, config map[string]any) hexutil.Bytes {
			var result traceCallResult
			require.NoError(t, rpcClient.Call(&result, "trace_call", call, []string{"trace"}, block, config))
			return common.FromHex(result.Output)
		},
		"trace_callMany": func(t *testing.T, block any, config map[string]any) hexutil.Bytes {
			var results []traceCallResult
			calls := []any{[]any{call, []string{"trace"}}}
			require.NoError(t, rpcClient.Call(&results, "trace_callMany", calls, block, config))
			require.Len(t, results, 1)
			return common.FromHex(results[0].Output)
		},
	}
	selectors := map[string]any{
		"number": hexutil.EncodeBig(receipt.BlockNumber),
		"hash":   receipt.BlockHash,
	}

	for name, trace := range tracers {
		for selectorName, block := range selectors {
			prefix := name + "/" + selectorName
			t.Run(prefix+"/without txIndex", func(t *testing.T) {
				output := trace(t, block, map[string]any{})
				require.Equal(t, ethCallResult, output,
					"the traced call must see the same state as eth_call")
			})
			t.Run(prefix+"/with txIndex of the increment", func(t *testing.T) {
				output := trace(t, block, map[string]any{"txIndex": incrementIndex})
				require.Equal(t, int64(0), new(big.Int).SetBytes(output).Int64(),
					"the traced call must see the state before the increment")
			})
			t.Run(prefix+"/with txIndex after the last transaction", func(t *testing.T) {
				output := trace(t, block, map[string]any{"txIndex": afterLastTx})
				require.Equal(t, ethCallResult, output,
					"the traced call must see the same state as eth_call")
			})
		}
	}
}

// TestTraceCalls_PositionsFollowTxIndex checks that trace_call and
// trace_callMany report the positions in the block following the given
// transaction index.
func TestTraceCalls_PositionsFollowTxIndex(t *testing.T) {
	net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{})

	_, receipt, err := tests.DeployContract(net, counter.DeployCounter)
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	block := hexutil.EncodeBig(receipt.BlockNumber)

	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()
	rpcClient := client.Client()

	// The index after the last transaction is at least 1, so the positions
	// differ from the call indices of trace_callMany.
	txIndex, err := client.TransactionCount(t.Context(), receipt.BlockHash)
	require.NoError(t, err)
	require.NotZero(t, txIndex)

	sender := tests.NewAccount()
	call := map[string]any{"from": sender.Address(), "to": receipt.ContractAddress}
	config := map[string]any{"txIndex": hexutil.Uint(txIndex)}

	positionsOf := func(t *testing.T, result traceCallResult) []uint64 {
		t.Helper()
		positions := []uint64{}
		for _, raw := range result.Trace {
			var trace struct {
				TransactionPosition uint64 `json:"transactionPosition"`
			}
			require.NoError(t, json.Unmarshal(raw, &trace))
			positions = append(positions, trace.TransactionPosition)
		}
		return positions
	}

	t.Run("trace_call", func(t *testing.T) {
		var result traceCallResult
		require.NoError(t, rpcClient.Call(&result, "trace_call", call, []string{"trace"}, block, config))
		require.Equal(t, []uint64{uint64(txIndex)}, positionsOf(t, result))
	})

	t.Run("trace_callMany", func(t *testing.T) {
		var results []traceCallResult
		calls := []any{
			[]any{call, []string{"trace"}},
			[]any{call, []string{"trace"}},
		}
		require.NoError(t, rpcClient.Call(&results, "trace_callMany", calls, block, config))
		require.Len(t, results, 2)
		for i, result := range results {
			require.Equal(t, []uint64{uint64(txIndex) + uint64(i)}, positionsOf(t, result), "call %d", i)
		}
	})
}
