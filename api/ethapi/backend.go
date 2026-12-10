// Copyright 2015 The go-ethereum Authors
// This file is part of the go-ethereum library.
//
// The go-ethereum library is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// The go-ethereum library is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with the go-ethereum library. If not, see <http://www.gnu.org/licenses/>.

// Package ethapi implements the general Ethereum API functions.
package ethapi

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/accounts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	notify "github.com/ethereum/go-ethereum/event"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rpc"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/iblockproc"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
)

// PeerProgress is synchronization status of a peer
type PeerProgress struct {
	CurrentEpoch     idx.Epoch
	CurrentBlock     idx.Block
	CurrentBlockHash hash.Event
	CurrentBlockTime inter.Timestamp
	HighestBlock     idx.Block
	HighestEpoch     idx.Epoch
}

// Backend interface provides the common API services (that are provided by
// both full and light clients) with access to necessary functions.
//
//go:generate go tool mockgen -source=backend.go -destination=backend_mock.go -package=ethapi
type Backend interface {
	// General Ethereum API
	Progress() PeerProgress
	SuggestGasTipCap(ctx context.Context, certainty uint64) *big.Int
	AccountManager() *accounts.Manager
	ExtRPCEnabled() bool
	RPCGasCap() uint64            // global gas cap for eth_call over rpc: DoS protection
	RPCEVMTimeout() time.Duration // global timeout for eth_call over rpc: DoS protection
	RPCTxFeeCap() float64         // global tx fee cap for all transaction related APIs
	UnprotectedAllowed() bool     // allows only for EIP155 transactions.
	CalcBlockExtApi() bool
	HistoryPruningCutoff() uint64 // block height at which pruning was done
	RPCTxSyncDefaultTimeout() time.Duration
	RPCTxSyncMaxTimeout() time.Duration

	// Blockchain API
	HeaderByNumber(ctx context.Context, number rpc.BlockNumber) (*evmcore.EvmHeader, error)
	HeaderByHash(ctx context.Context, hash common.Hash) (*evmcore.EvmHeader, error)
	BlockByNumber(ctx context.Context, number rpc.BlockNumber) (*evmcore.EvmBlock, error)
	StateAndBlockByNumberOrHash(ctx context.Context, blockNrOrHash rpc.BlockNumberOrHash) (state.StateDB, *evmcore.EvmBlock, error)
	ResolveRpcBlockNumberOrHash(ctx context.Context, blockNrOrHash rpc.BlockNumberOrHash) (idx.Block, error)
	BlockByHash(ctx context.Context, hash common.Hash) (*evmcore.EvmBlock, error)
	GetReceiptsByNumber(ctx context.Context, number rpc.BlockNumber) (types.Receipts, error)
	FetchReceiptsForBlock(block *evmcore.EvmBlock) types.Receipts
	GetEVM(ctx context.Context, state vm.StateDB, header *evmcore.EvmHeader, vmConfig *vm.Config, blockContext *vm.BlockContext) (*vm.EVM, func() error, error)
	MinGasPrice() *big.Int
	MaxGasLimit() uint64

	// Transaction pool API
	SendTx(ctx context.Context, signedTx *types.Transaction) error
	GetTransaction(ctx context.Context, txHash common.Hash) (*types.Transaction, uint64, uint64, error)
	GetPoolTransactions() (types.Transactions, error)
	GetPoolTransaction(txHash common.Hash) *types.Transaction
	GetPoolNonce(ctx context.Context, addr common.Address) (uint64, error)
	Stats() (pending int, queued int)
	TxPoolContent() (map[common.Address]types.Transactions, map[common.Address]types.Transactions)
	TxPoolContentFrom(addr common.Address) (types.Transactions, types.Transactions)
	SubscribeNewTxsNotify(chan<- evmcore.NewTxsNotify) notify.Subscription

	ChainConfig(blockHeight idx.Block) *params.ChainConfig
	ChainID() *big.Int
	CurrentBlock() *evmcore.EvmBlock
	GetUpgradeHeights() []opera.UpgradeHeight
	GetGenesisID() common.Hash

	GetNetworkRules(ctx context.Context, blockHeight idx.Block) (*opera.Rules, error)

	// Lachesis DAG API
	GetEventPayload(ctx context.Context, shortEventID string) (*inter.EventPayload, error)
	GetEvent(ctx context.Context, shortEventID string) (*inter.Event, error)
	GetHeads(ctx context.Context, epoch rpc.BlockNumber) (hash.Events, error)
	CurrentEpoch(ctx context.Context) idx.Epoch
	SealedEpochTiming(ctx context.Context) (start inter.Timestamp, end inter.Timestamp)

	// Lachesis aBFT API
	GetEpochBlockState(ctx context.Context, epoch rpc.BlockNumber) (*iblockproc.BlockState, *iblockproc.EpochState, error)
	GetDowntime(ctx context.Context, vid idx.ValidatorID) (idx.Block, inter.Timestamp, error)
	GetUptime(ctx context.Context, vid idx.ValidatorID) (*big.Int, error)
	GetOriginatedFee(ctx context.Context, vid idx.ValidatorID) (*big.Int, error)
}

// GetVmConfig is a utility function resolving the VM configuration for a block
// height based on the network rules.
func GetVmConfig(
	ctx context.Context,
	backend Backend,
	blockHeight idx.Block,
) (vm.Config, error) {
	rules, err := getExecutionRules(ctx, backend, blockHeight)
	return rules.vmConfig, err
}

// executionRules are the rules block processing runs the messages of a block
// with. RPC paths running messages use them, so that their results match the
// receipts of block processing: they run messages with vmConfig, through
// freeze.ApplyMessage or evmcore.ApplyTransactionWithEVM with freezeChecker.
// Calls with block overrides, and all blocks of eth_simulateV1, keep the rules
// of their base block, also if the next block starts a new epoch.
type executionRules struct {
	vmConfig vm.Config
	upgrades opera.Upgrades
}

// getExecutionRules resolves the execution rules for a block height based on
// the network rules.
func getExecutionRules(
	ctx context.Context,
	backend Backend,
	blockHeight idx.Block,
) (executionRules, error) {
	rules, err := getNetworkRules(ctx, backend, blockHeight)
	if err != nil {
		return executionRules{}, err
	}
	return executionRules{
		vmConfig: opera.GetVmConfig(*rules),
		upgrades: rules.Upgrades,
	}, nil
}

// freezeChecker returns the checker of the account freeze for the messages of
// a block. It reads the freeze registry from the committed state of state, so
// a state override of the registry changes the freeze status in a call. That
// must stay the state the block starts from while the messages run: the state
// a single message runs on, or a copy taken before the first of several.
func (r executionRules) freezeChecker(state freeze.StateReader) freeze.Checker {
	return freeze.NewUncachedRegistryChecker(r.upgrades, state)
}

// getNetworkRules resolves the network rules for a block height, failing if the
// backend knows none for it.
func getNetworkRules(
	ctx context.Context,
	backend Backend,
	blockHeight idx.Block,
) (*opera.Rules, error) {
	rules, err := backend.GetNetworkRules(ctx, blockHeight)
	if err != nil {
		return nil, err
	}
	if rules == nil {
		return nil, fmt.Errorf("no network rules found for block height %d", blockHeight)
	}
	return rules, nil
}
