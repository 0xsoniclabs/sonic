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

// TestReplay_BlocksKeepTheirRecordedIdentity checks that the blocks the harness
// serves after the replay are identified by the hashes of the recorded chain:
// a block looked up by number reports the recorded hash, and the same block
// looked up by that hash reports the recorded number. Without this, every test
// vector that addresses a block by hash tests the wrong block, and the
// conformance results cannot be trusted.
func TestReplay_BlocksKeepTheirRecordedIdentity(t *testing.T) {
	chain := newReplayedChain(t)

	for _, block := range chain.allBlocks() {
		t.Run(fmt.Sprintf("block_%d", block.NumberU64()), func(t *testing.T) {
			byNumber := getBlockByNumber(t, chain, block.NumberU64())
			require.Equal(t, block.Hash(), byNumber.Hash, "block hash reported by eth_getBlockByNumber")
			require.Equal(t, block.ParentHash(), byNumber.ParentHash, "parent hash")
			require.Equal(t, block.TxHash(), byNumber.TransactionsRoot, "transactions root")
			require.Equal(t, transactionHashes(block), byNumber.Transactions, "transaction hashes of the block")

			byHash := getBlockByHash(t, chain, block.Hash())
			require.Equal(t, block.Hash(), byHash.Hash, "block hash reported by eth_getBlockByHash")
			require.Equal(t, block.NumberU64(), uint64(byHash.Number), "block number")
		})
	}
}

// TestReplay_BlockTransactionsKeepTheirRecordedHashes checks that the
// transactions of the replayed blocks are reported with the hashes and in the
// order of the recorded chain. The replay hands the whole block to the ledger as
// one batch precisely so that the recorded order -- and thus every transaction
// index -- is preserved, and this is what verifies it.
func TestReplay_BlockTransactionsKeepTheirRecordedHashes(t *testing.T) {
	chain := newReplayedChain(t)

	for _, block := range chain.allBlocks() {
		if len(block.Transactions()) == 0 {
			continue
		}
		t.Run(fmt.Sprintf("block_%d", block.NumberU64()), func(t *testing.T) {
			served := getBlockWithTransactions(t, chain, block.NumberU64())
			require.Len(t, served.Transactions, len(block.Transactions()),
				"number of transactions in block %d", block.NumberU64())

			for index, tx := range block.Transactions() {
				served := served.Transactions[index]
				require.Equal(t, tx.Hash(), served.Hash,
					"hash of transaction %d of block %d", index, block.NumberU64())
				require.Equal(t, block.Hash(), served.BlockHash, "block hash of the transaction")
				require.Equal(t, block.NumberU64(), uint64(served.BlockNumber), "block number of the transaction")
				require.Equal(t, uint64(index), uint64(served.TransactionIndex), "index of the transaction")
			}
		})
	}
}

// TestReplay_TransactionsAreIndexedUnderTheirRecordedHashes checks that the
// transaction index the replay committed to the EVM store resolves every
// recorded transaction hash back to the position the transaction has in the
// recorded chain, and that its receipt is filed under the same hashes. This
// covers the production index path rather than the block history the backend
// reports.
func TestReplay_TransactionsAreIndexedUnderTheirRecordedHashes(t *testing.T) {
	chain := newReplayedChain(t)

	for _, block := range chain.allBlocks() {
		if len(block.Transactions()) == 0 {
			continue
		}
		t.Run(fmt.Sprintf("block_%d", block.NumberU64()), func(t *testing.T) {
			for index, tx := range block.Transactions() {
				var served rpcTransaction
				callRPC(t, chain, "eth_getTransactionByHash", &served, tx.Hash())
				require.Equal(t, tx.Hash(), served.Hash, "hash of the transaction")
				require.Equal(t, block.Hash(), served.BlockHash, "block hash of the transaction")
				require.Equal(t, block.NumberU64(), uint64(served.BlockNumber), "block number of the transaction")
				require.Equal(t, uint64(index), uint64(served.TransactionIndex), "index of the transaction")

				var receipt rpcReceipt
				callRPC(t, chain, "eth_getTransactionReceipt", &receipt, tx.Hash())
				require.Equal(t, tx.Hash(), receipt.TransactionHash, "transaction hash of the receipt")
				require.Equal(t, block.Hash(), receipt.BlockHash, "block hash of the receipt")
				require.Equal(t, block.NumberU64(), uint64(receipt.BlockNumber), "block number of the receipt")
				require.Equal(t, uint64(index), uint64(receipt.TransactionIndex), "transaction index of the receipt")
			}
		})
	}
}

// rpcBlock is the part of an eth_getBlockBy* result the hash checks look at.
// Its transactions are the hashes a lookup with fullTx = false reports.
type rpcBlock struct {
	Hash             common.Hash    `json:"hash"`
	Number           hexutil.Uint64 `json:"number"`
	ParentHash       common.Hash    `json:"parentHash"`
	TransactionsRoot common.Hash    `json:"transactionsRoot"`
	Transactions     []common.Hash  `json:"transactions"`
}

// rpcBlockWithTransactions is a block whose transactions a lookup with
// fullTx = true reported in full.
type rpcBlockWithTransactions struct {
	Hash         common.Hash      `json:"hash"`
	Number       hexutil.Uint64   `json:"number"`
	Transactions []rpcTransaction `json:"transactions"`
}

// rpcTransaction is the part of a transaction result the hash checks look at.
type rpcTransaction struct {
	Hash             common.Hash    `json:"hash"`
	BlockHash        common.Hash    `json:"blockHash"`
	BlockNumber      hexutil.Uint64 `json:"blockNumber"`
	TransactionIndex hexutil.Uint64 `json:"transactionIndex"`
}

// rpcReceipt is the part of an eth_getTransactionReceipt result the hash checks
// look at.
type rpcReceipt struct {
	TransactionHash  common.Hash    `json:"transactionHash"`
	BlockHash        common.Hash    `json:"blockHash"`
	BlockNumber      hexutil.Uint64 `json:"blockNumber"`
	TransactionIndex hexutil.Uint64 `json:"transactionIndex"`
}

// getBlockByNumber requests a block by number, reporting its transactions as
// hashes.
func getBlockByNumber(t *testing.T, chain *replayedChain, number uint64) rpcBlock {
	t.Helper()
	var block rpcBlock
	callRPC(t, chain, "eth_getBlockByNumber", &block, hexutil.Uint64(number), false)
	return block
}

// getBlockByHash requests a block by hash, reporting its transactions as hashes.
func getBlockByHash(t *testing.T, chain *replayedChain, hash common.Hash) rpcBlock {
	t.Helper()
	var block rpcBlock
	callRPC(t, chain, "eth_getBlockByHash", &block, hash, false)
	return block
}

// getBlockWithTransactions requests a block by number, reporting its
// transactions in full.
func getBlockWithTransactions(t *testing.T, chain *replayedChain, number uint64) rpcBlockWithTransactions {
	t.Helper()
	var block rpcBlockWithTransactions
	callRPC(t, chain, "eth_getBlockByNumber", &block, hexutil.Uint64(number), true)
	return block
}

// callRPC performs a JSON-RPC call through the chain's dispatcher and decodes
// the result into out. A transport failure, an RPC error or a null result fails
// the test.
func callRPC(t *testing.T, chain *replayedChain, method string, out any, params ...any) {
	t.Helper()

	request, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  method,
		"params":  params,
	})
	require.NoError(t, err, "failed to encode the %s request", method)

	raw, err := chain.dispatcher.Call(t.Context(), request)
	require.NoError(t, err, "%s call failed", method)

	var response struct {
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &response), "failed to decode the %s response", method)
	require.Nil(t, response.Error, "%s reported an error: %s", method, string(response.Error))
	require.NotEqual(t, "null", string(response.Result), "%s reported no result", method)

	require.NoError(t, json.Unmarshal(response.Result, out), "failed to decode the %s result", method)
}

// allBlocks returns the recorded chain, starting at the genesis block.
func (c *replayedChain) allBlocks() []*types.Block {
	return append([]*types.Block{c.genesis.ToBlock()}, c.rawBlocks...)
}

// transactionHashes returns the hashes of the block's transactions in their
// recorded order. An empty block has an empty, non-nil list, which is what a
// block without transactions is reported with.
func transactionHashes(block *types.Block) []common.Hash {
	hashes := make([]common.Hash, 0, len(block.Transactions()))
	for _, tx := range block.Transactions() {
		hashes = append(hashes, tx.Hash())
	}
	return hashes
}
