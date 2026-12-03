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
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/tests"
	"github.com/0xsoniclabs/sonic/tests/contracts/counter"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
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
	block := hexutil.EncodeBig(receipt.BlockNumber)
	txIndex := hexutil.Uint(receipt.TransactionIndex)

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

	var ethCallResult hexutil.Bytes
	require.NoError(t, rpcClient.Call(&ethCallResult, "eth_call", call, block))
	require.Equal(t, int64(1), new(big.Int).SetBytes(ethCallResult).Int64(),
		"eth_call must see the state after the block")

	tracers := map[string]func(t *testing.T, rpcClient *rpc.Client, config map[string]any) hexutil.Bytes{
		"debug_traceCall": func(t *testing.T, rpcClient *rpc.Client, config map[string]any) hexutil.Bytes {
			config["tracer"] = "callTracer"
			var result struct {
				Output hexutil.Bytes `json:"output"`
			}
			require.NoError(t, rpcClient.Call(&result, "debug_traceCall", call, block, config))
			return result.Output
		},
		"trace_call": func(t *testing.T, rpcClient *rpc.Client, config map[string]any) hexutil.Bytes {
			var result traceCallResult
			require.NoError(t, rpcClient.Call(&result, "trace_call", call, []string{"trace"}, block, config))
			return common.FromHex(result.Output)
		},
		"trace_callMany": func(t *testing.T, rpcClient *rpc.Client, config map[string]any) hexutil.Bytes {
			var results []traceCallResult
			calls := []any{[]any{call, []string{"trace"}}}
			require.NoError(t, rpcClient.Call(&results, "trace_callMany", calls, block, config))
			require.Len(t, results, 1)
			return common.FromHex(results[0].Output)
		},
	}

	for name, trace := range tracers {
		t.Run(name+"/without txIndex", func(t *testing.T) {
			output := trace(t, rpcClient, map[string]any{})
			require.Equal(t, ethCallResult, output,
				"the traced call must see the same state as eth_call")
		})
		t.Run(name+"/with txIndex of the increment", func(t *testing.T) {
			output := trace(t, rpcClient, map[string]any{"txIndex": txIndex})
			require.Equal(t, int64(0), new(big.Int).SetBytes(output).Int64(),
				"the traced call must see the state before the increment")
		})
	}
}
