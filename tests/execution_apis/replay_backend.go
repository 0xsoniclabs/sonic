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
	"errors"
	"math/big"
	"time"

	"github.com/0xsoniclabs/sonic/api/ethapi"
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/topicsdb"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	notify "github.com/ethereum/go-ethereum/event"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rpc"
)

// replayBackend serves a replayed chain to all RPC APIs. The transactions, their
// positions, the receipts and the log index are read from the EVM store the
// replay committed them to, the way gossip.EthAPIBackend reads them. That one
// cannot be used here: it needs a full gossip.Service, and it reports the blocks
// Sonic assembles rather than the recorded ones.
type replayBackend struct {
	ethapi.Backend // nil: no vector that is run needs the methods not defined below
	store          *recordedChainStore
	chainConfig    *params.ChainConfig
	upgrades       []opera.UpgradeHeight
}

func (b *replayBackend) ChainID() *big.Int                                 { return b.chainConfig.ChainID }
func (b *replayBackend) ChainConfig(idx.Block) *params.ChainConfig         { return b.chainConfig }
func (b *replayBackend) GetUpgradeHeights() []opera.UpgradeHeight          { return b.upgrades }
func (b *replayBackend) GetGenesisID() common.Hash                         { return common.Hash{} }
func (b *replayBackend) HistoryPruningCutoff() uint64                      { return 0 }
func (b *replayBackend) RPCGasCap() uint64                                 { return 50_000_000 }
func (b *replayBackend) RPCEVMTimeout() time.Duration                      { return 5 * time.Second }
func (b *replayBackend) SuggestGasTipCap(context.Context, uint64) *big.Int { return new(big.Int) }
func (b *replayBackend) MinGasPrice() *big.Int                             { return b.CurrentBlock().BaseFee }
func (b *replayBackend) GetPoolTransaction(common.Hash) *types.Transaction { return nil }

func (b *replayBackend) Progress() ethapi.PeerProgress {
	return ethapi.PeerProgress{CurrentBlockTime: inter.Timestamp(time.Now().UnixNano())}
}

func (b *replayBackend) MaxGasLimit() uint64 {
	return opera.FakeNetRules(b.upgrades[0].Upgrades).Economy.Gas.MaxEventGas
}

func (b *replayBackend) GetNetworkRules(_ context.Context, height idx.Block) (*opera.Rules, error) {
	var rules opera.Rules
	for _, upgrade := range b.upgrades {
		if upgrade.Height <= height {
			rules = opera.FakeNetRules(upgrade.Upgrades)
		}
	}
	return &rules, nil
}

func (b *replayBackend) CurrentBlock() *evmcore.EvmBlock {
	return b.block(uint64(b.store.latest))
}

func (b *replayBackend) block(number uint64) *evmcore.EvmBlock {
	block, found := b.store.recorded[number]
	if !found {
		return nil
	}
	header := toEvmHeader(block)
	// Sonic reports the empty withdrawals root on every block.
	header.WithdrawalsHash = &types.EmptyWithdrawalsHash
	return &evmcore.EvmBlock{EvmHeader: *header, Transactions: block.Transactions()}
}

func (b *replayBackend) BlockByNumber(_ context.Context, number rpc.BlockNumber) (*evmcore.EvmBlock, error) {
	switch {
	case number == rpc.EarliestBlockNumber:
		number = 0
	case number < 0:
		return b.CurrentBlock(), nil
	}
	return b.block(uint64(number)), nil
}

func (b *replayBackend) BlockByHash(_ context.Context, hash common.Hash) (*evmcore.EvmBlock, error) {
	for number, block := range b.store.recorded {
		if block.Hash() == hash {
			return b.block(number), nil
		}
	}
	return nil, nil
}

func (b *replayBackend) HeaderByNumber(ctx context.Context, number rpc.BlockNumber) (*evmcore.EvmHeader, error) {
	block, err := b.BlockByNumber(ctx, number)
	if block == nil || err != nil {
		return nil, err
	}
	return &block.EvmHeader, nil
}

func (b *replayBackend) HeaderByHash(ctx context.Context, hash common.Hash) (*evmcore.EvmHeader, error) {
	block, err := b.BlockByHash(ctx, hash)
	if block == nil || err != nil {
		return nil, err
	}
	return &block.EvmHeader, nil
}

func (b *replayBackend) blockByNumberOrHash(ctx context.Context, id rpc.BlockNumberOrHash) (block *evmcore.EvmBlock, err error) {
	if hash, ok := id.Hash(); ok {
		block, err = b.BlockByHash(ctx, hash)
	} else if number, ok := id.Number(); ok {
		block, err = b.BlockByNumber(ctx, number)
	}
	if block == nil && err == nil {
		err = errors.New("header not found")
	}
	return block, err
}

func (b *replayBackend) ResolveRpcBlockNumberOrHash(ctx context.Context, id rpc.BlockNumberOrHash) (idx.Block, error) {
	block, err := b.blockByNumberOrHash(ctx, id)
	if err != nil {
		return 0, err
	}
	return idx.Block(block.NumberU64()), nil
}

// StateAndBlockByNumberOrHash serves the state from the archive the replay
// committed, under Sonic's state root rather than the recorded one.
func (b *replayBackend) StateAndBlockByNumberOrHash(ctx context.Context, id rpc.BlockNumberOrHash) (state.StateDB, *evmcore.EvmBlock, error) {
	block, err := b.blockByNumberOrHash(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	db, err := b.store.GetBlockStateDb(block.Number, b.store.GetBlock(idx.Block(block.NumberU64())).StateRoot)
	return db, block, err
}

func (b *replayBackend) GetPoolNonce(ctx context.Context, addr common.Address) (uint64, error) {
	db, _, err := b.StateAndBlockByNumberOrHash(ctx, rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber))
	if err != nil {
		return 0, err
	}
	defer db.Release()
	return db.GetNonce(addr), nil
}

// GetEVM runs messages with Ethereum's VM semantics, as the replay did.
func (b *replayBackend) GetEVM(
	ctx context.Context,
	db vm.StateDB,
	header *evmcore.EvmHeader,
	vmConfig *vm.Config,
	blockContext *vm.BlockContext,
) (*vm.EVM, func() error, error) {
	if blockContext == nil {
		created := ethapi.GetBlockContext(ctx, b, header)
		blockContext = &created
	}
	res := *blockContext
	// The RPC layer takes a zero prevRandao for a pre-merge block, which would
	// disable Shanghai and all later forks. Simulated blocks follow the head.
	recorded := b.store.recorded[min(header.Number.Uint64(), uint64(b.store.latest))]
	if res.Random == nil && recorded.Difficulty().Sign() == 0 {
		res.Random = &header.PrevRandao
		res.Difficulty = new(big.Int)
	}
	config := ethereumVmConfig()
	config.Tracer = vmConfig.Tracer
	config.NoBaseFee = vmConfig.NoBaseFee
	config.EnablePreimageRecording = vmConfig.EnablePreimageRecording
	return vm.NewEVM(res, db, b.chainConfig, config), func() error { return nil }, nil
}

func (b *replayBackend) GetTransaction(_ context.Context, txHash common.Hash) (*types.Transaction, uint64, uint64, error) {
	position := b.GetTxPosition(txHash)
	if position == nil {
		return nil, 0, 0, nil
	}
	return b.store.GetTx(txHash), uint64(position.Block), uint64(position.BlockOffset), nil
}

func (b *replayBackend) GetTxPosition(txHash common.Hash) *evmstore.TxPosition {
	return b.store.GetTxPosition(txHash)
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
	return b.store.GetReceipts(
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
	return b.store.EvmLogs
}

// The subscriptions report nothing: a replayed chain has no head to follow.

func (b *replayBackend) SubscribeNewBlockNotify(ch chan<- evmcore.ChainHeadNotify) notify.Subscription {
	return new(notify.Feed).Subscribe(ch)
}

func (b *replayBackend) SubscribeNewTxsNotify(ch chan<- evmcore.NewTxsNotify) notify.Subscription {
	return new(notify.Feed).Subscribe(ch)
}

func (b *replayBackend) SubscribeLogsNotify(ch chan<- []*types.Log) notify.Subscription {
	return new(notify.Feed).Subscribe(ch)
}
