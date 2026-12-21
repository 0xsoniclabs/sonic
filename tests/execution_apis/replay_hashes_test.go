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
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

// TestReplay_BlocksAndTransactionsKeepTheirRecordedIdentity checks that the
// replayed blocks, transactions and receipts are served under the hashes and at
// the positions of the recorded chain. Without this, every vector addressing a
// block or a transaction by hash would test the wrong one.
func TestReplay_BlocksAndTransactionsKeepTheirRecordedIdentity(t *testing.T) {
	chain := newReplayedChain(t)

	for _, block := range append([]*types.Block{chain.genesis.ToBlock()}, chain.rawBlocks...) {
		t.Run(fmt.Sprintf("block_%d", block.NumberU64()), func(t *testing.T) {
			number := hexutil.Uint64(block.NumberU64())
			hashes := make([]common.Hash, 0, len(block.Transactions()))
			transactions := make([]rpcTransaction, 0, len(block.Transactions()))
			for index, tx := range block.Transactions() {
				hashes = append(hashes, tx.Hash())
				transactions = append(transactions, rpcTransaction{
					rpcPosition: rpcPosition{block.Hash(), number, hexutil.Uint64(index)},
					Hash:        tx.Hash(),
				})
			}
			want := rpcBlock[common.Hash]{
				Hash:             block.Hash(),
				Number:           number,
				ParentHash:       block.ParentHash(),
				TransactionsRoot: block.TxHash(),
				Transactions:     hashes,
			}
			require.Equal(t, want, callRPC[rpcBlock[common.Hash]](t, chain, "eth_getBlockByNumber", number, false))
			require.Equal(t, want, callRPC[rpcBlock[common.Hash]](t, chain, "eth_getBlockByHash", block.Hash(), false))

			full := callRPC[rpcBlock[rpcTransaction]](t, chain, "eth_getBlockByNumber", number, true)
			require.Equal(t, transactions, full.Transactions)
			for _, tx := range transactions {
				require.Equal(t, tx, callRPC[rpcTransaction](t, chain, "eth_getTransactionByHash", tx.Hash))
				receipt := callRPC[rpcReceipt](t, chain, "eth_getTransactionReceipt", tx.Hash)
				require.Equal(t, rpcReceipt{tx.rpcPosition, tx.Hash}, receipt)
			}
		})
	}
}

// The types below are the parts of the RPC results the test looks at. The
// transactions of a block are either hashes or full transactions.

type rpcBlock[Transaction any] struct {
	Hash             common.Hash    `json:"hash"`
	Number           hexutil.Uint64 `json:"number"`
	ParentHash       common.Hash    `json:"parentHash"`
	TransactionsRoot common.Hash    `json:"transactionsRoot"`
	Transactions     []Transaction  `json:"transactions"`
}

type rpcPosition struct {
	BlockHash        common.Hash    `json:"blockHash"`
	BlockNumber      hexutil.Uint64 `json:"blockNumber"`
	TransactionIndex hexutil.Uint64 `json:"transactionIndex"`
}

type rpcTransaction struct {
	rpcPosition
	Hash common.Hash `json:"hash"`
}

type rpcReceipt struct {
	rpcPosition
	TransactionHash common.Hash `json:"transactionHash"`
}

// callRPC performs a JSON-RPC call through the chain's dispatcher and decodes the
// result. An error or a null result fails the test.
func callRPC[Result any](t *testing.T, chain *replayedChain, method string, params ...any) Result {
	t.Helper()
	request, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(t, err)
	raw, err := chain.dispatcher.Call(t.Context(), request)
	require.NoError(t, err)

	var response struct {
		Result *Result         `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &response))
	require.Empty(t, response.Error, method)
	require.NotNil(t, response.Result, "%s reported no result", method)
	return *response.Result
}
