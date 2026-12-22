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

// replayBackend serves a replayed chain to all RPC APIs. The transactions, their
// positions, the receipts and the log index are read from the EVM store the
// replay committed them to, the way gossip.EthAPIBackend reads them. That one
// cannot be used here: it needs a full gossip.Service, and it reports the blocks
// Sonic assembles rather than the recorded ones.
//
// Everything else, the recorded blocks in particular, is served by the embedded
// fake backend.
type replayBackend struct {
	ethapi.Backend
	evmStore *evmstore.Store
}

func (b *replayBackend) HistoryPruningCutoff() uint64 { return 0 }

func (b *replayBackend) GetTransaction(_ context.Context, txHash common.Hash) (*types.Transaction, uint64, uint64, error) {
	position := b.GetTxPosition(txHash)
	if position == nil {
		return nil, 0, 0, nil
	}
	return b.evmStore.GetTx(txHash), uint64(position.Block), uint64(position.BlockOffset), nil
}

func (b *replayBackend) GetTxPosition(txHash common.Hash) *evmstore.TxPosition {
	return b.evmStore.GetTxPosition(txHash)
}

func (b *replayBackend) GetReceipts(ctx context.Context, blockHash common.Hash) (types.Receipts, error) {
	block, err := b.BlockByHash(ctx, blockHash)
	if err != nil || block == nil {
		return nil, err
	}
	return b.FetchReceiptsForBlock(block), nil
}

func (b *replayBackend) GetReceiptsByNumber(ctx context.Context, number rpc.BlockNumber) (types.Receipts, error) {
	block, err := b.BlockByNumber(ctx, number)
	if err != nil || block == nil {
		return nil, err
	}
	return b.FetchReceiptsForBlock(block), nil
}

func (b *replayBackend) FetchReceiptsForBlock(block *evmcore.EvmBlock) types.Receipts {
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

func (b *replayBackend) GetLogs(ctx context.Context, blockHash common.Hash) ([][]*types.Log, error) {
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

func (b *replayBackend) EvmLogIndex() topicsdb.Index {
	return b.evmStore.EvmLogs
}

// The subscriptions report nothing: a replayed chain has no head to follow.

func (b *replayBackend) SubscribeNewBlockNotify(chan<- evmcore.ChainHeadNotify) notify.Subscription {
	return noEvents()
}

func (b *replayBackend) SubscribeNewTxsNotify(chan<- evmcore.NewTxsNotify) notify.Subscription {
	return noEvents()
}

func (b *replayBackend) SubscribeLogsNotify(chan<- []*types.Log) notify.Subscription {
	return noEvents()
}

func noEvents() notify.Subscription {
	return notify.NewSubscription(func(quit <-chan struct{}) error {
		<-quit
		return nil
	})
}
