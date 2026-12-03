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
	"context"
	"math/big"

	"github.com/0xsoniclabs/sonic/api/ethapi"
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/topicsdb"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	notify "github.com/ethereum/go-ethereum/event"
	"github.com/ethereum/go-ethereum/rpc"
)

// filtersBackend serves the log-filter API (eth_getLogs and the filter methods)
// over a replayed chain, from the same production data structures the live node
// serves it from: the receipts, the transaction positions and the topics index
// the replay committed to the EVM store. The queries reaching them take the same
// route as in gossip.EthAPIBackend, which cannot be used directly here because it
// is built by, and reads through, a full gossip.Service, and because it reports
// the blocks Sonic assembles rather than the recorded ones the replay must serve.
//
// The block-level lookups (the headers and the block bodies) are delegated to the
// RPC backend of the replay, which serves the recorded headers.
//
// The subscription feeds stay empty: a replayed chain has no head to follow, so
// the streaming filter methods report nothing.
type filtersBackend struct {
	ethapi.Backend

	evmStore *evmstore.Store

	blockFeed notify.Feed
	txsFeed   notify.Feed
	logsFeed  notify.Feed
}

// newFiltersBackend combines the RPC backend of a replay with the EVM store the
// replay committed its receipts, transaction positions and logs to.
func newFiltersBackend(backend ethapi.Backend, evmStore *evmstore.Store) *filtersBackend {
	return &filtersBackend{Backend: backend, evmStore: evmStore}
}

// GetReceipts returns the receipts of the block with the given hash, read from
// the store and completed with the fields derived from the block, as the live
// node does.
func (b *filtersBackend) GetReceipts(ctx context.Context, blockHash common.Hash) (types.Receipts, error) {
	block, err := b.BlockByHash(ctx, blockHash)
	if err != nil || block == nil {
		return nil, err
	}
	return b.FetchReceiptsForBlock(block), nil
}

// GetReceiptsByNumber returns the receipts of the block with the given number.
func (b *filtersBackend) GetReceiptsByNumber(ctx context.Context, number rpc.BlockNumber) (types.Receipts, error) {
	block, err := b.BlockByNumber(ctx, number)
	if err != nil || block == nil {
		return nil, err
	}
	return b.FetchReceiptsForBlock(block), nil
}

// FetchReceiptsForBlock returns the receipts of the given block, read from the
// store's receipt table.
func (b *filtersBackend) FetchReceiptsForBlock(block *evmcore.EvmBlock) types.Receipts {
	blockNumber := idx.Block(block.NumberU64())
	return b.evmStore.GetReceipts(
		blockNumber,
		b.ChainConfig(blockNumber),
		block.Hash,
		uint64(block.Time.Unix()),
		block.BaseFee,
		new(big.Int), // blob gas price, as in gossip.EthAPIBackend
		block.Transactions,
	)
}

// GetLogs returns the logs of the block with the given hash, grouped by the
// transaction that produced them.
func (b *filtersBackend) GetLogs(ctx context.Context, blockHash common.Hash) ([][]*types.Log, error) {
	receipts, err := b.GetReceipts(ctx, blockHash)
	if receipts == nil || err != nil {
		return nil, err
	}
	logs := make([][]*types.Log, receipts.Len())
	for i, receipt := range receipts {
		logs[i] = receipt.Logs
	}
	return logs, nil
}

// GetTxPosition reports the block and the in-block index of the given
// transaction, as recorded in the store's transaction-position index.
func (b *filtersBackend) GetTxPosition(txHash common.Hash) *evmstore.TxPosition {
	return b.evmStore.GetTxPosition(txHash)
}

// EvmLogIndex returns the store's topics index, which the replay filled through
// the production log-indexing path.
func (b *filtersBackend) EvmLogIndex() topicsdb.Index {
	return b.evmStore.EvmLogs
}

func (b *filtersBackend) SubscribeNewBlockNotify(ch chan<- evmcore.ChainHeadNotify) notify.Subscription {
	return b.blockFeed.Subscribe(ch)
}

func (b *filtersBackend) SubscribeNewTxsNotify(ch chan<- evmcore.NewTxsNotify) notify.Subscription {
	return b.txsFeed.Subscribe(ch)
}

func (b *filtersBackend) SubscribeLogsNotify(ch chan<- []*types.Log) notify.Subscription {
	return b.logsFeed.Subscribe(ch)
}
