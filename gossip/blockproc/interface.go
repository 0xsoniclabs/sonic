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

package blockproc

import (
	"math/big"

	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/iblockproc"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
)

//go:generate go tool mockgen -source=interface.go -package=blockproc -destination=interface_mock.go

// NonceSource exposes the nonce of the zero address, which is all state
// information internal-transaction builders read.
type NonceSource interface {
	// ZeroAddressNonce returns the current nonce of the zero address.
	ZeroAddressNonce() uint64
}

type TxListener interface {
	OnNewLog(*core_types.Log)
	OnNewReceipt(tx *types.Transaction, r *types.Receipt, originator idx.ValidatorID, baseFee *big.Int, blobBaseFee *big.Int)
	Finalize() iblockproc.BlockState
	Update(bs iblockproc.BlockState, es iblockproc.EpochState)
}

type TxListenerModule interface {
	Start(block iblockproc.BlockCtx, bs iblockproc.BlockState, es iblockproc.EpochState) TxListener
}

type TxTransactor interface {
	PopInternalTxs(block iblockproc.BlockCtx, bs iblockproc.BlockState, es iblockproc.EpochState, sealing bool, nonces NonceSource) types.Transactions
}

type SealerProcessor interface {
	EpochSealing() bool
	SealEpoch(
		lastBlockHash hash.Hash,
		lastExecPlanChainHash hash.Hash,
		sealingTxs []*types.Transaction,
	) (iblockproc.BlockState, iblockproc.EpochState)
	Update(bs iblockproc.BlockState, es iblockproc.EpochState)
}

type SealerModule interface {
	Start(block iblockproc.BlockCtx, bs iblockproc.BlockState, es iblockproc.EpochState) SealerProcessor
}

type ConfirmedEventsProcessor interface {
	ProcessConfirmedEvent(inter.EventI)
	Finalize(block iblockproc.BlockCtx, blockSkipped bool) iblockproc.BlockState
}

type ConfirmedEventsModule interface {
	Start(bs iblockproc.BlockState, es iblockproc.EpochState) ConfirmedEventsProcessor
}

type EVMProcessor interface {
	Execute(txs types.Transactions, gasLimit uint64, sizeLimit uint64) evmcore.ProcessSummary
	Finalize() (evmBlock *evmcore.EvmBlock, numSkipped int, receipts types.Receipts, err error)
}

type EVM interface {
	Start(
		blockNumber idx.Block,
		blockTime inter.Timestamp,
		epoch idx.Epoch,
		statedb state.StateDB,
		reader evmcore.DummyChain,
		onNewLog func(*core_types.Log),
		net opera.Rules,
		evmCfg *params.ChainConfig,
		prevrandao common.Hash,
		metrics evmcore.BlockExecutionMetrics,
	) EVMProcessor

	// StartBlock is the same as Start, but stores the parent block hash
	// (EIP-2935) once, right away, instead of in every Execute call.
	StartBlock(
		blockNumber idx.Block,
		blockTime inter.Timestamp,
		epoch idx.Epoch,
		statedb state.StateDB,
		reader evmcore.DummyChain,
		onNewLog func(*core_types.Log),
		net opera.Rules,
		evmCfg *params.ChainConfig,
		prevrandao common.Hash,
		metrics evmcore.BlockExecutionMetrics,
	) EVMProcessor
}
