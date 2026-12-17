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

package evmmodule

import (
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/gossip/blockproc"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
)

// StartBlock is the same as Start, but stores the parent block hash in the
// history storage contract (EIP-2935) once, right away, instead of in every
// Execute call of the returned processor.
func (p *EVMModule) StartBlock(
	blockNumber idx.Block,
	blockTime inter.Timestamp,
	epoch idx.Epoch,
	statedb state.StateDB,
	reader evmcore.DummyChain,
	onNewLog func(*core_types.Log),
	rules opera.Rules,
	evmCfg *params.ChainConfig,
	prevrandao common.Hash,
	metrics evmcore.BlockExecutionMetrics,
) blockproc.EVMProcessor {
	processor := p.Start(
		blockNumber, blockTime, epoch, statedb, reader, onNewLog, rules, evmCfg, prevrandao, metrics,
	).(*OperaEVMProcessor)
	processor.processorFactory = transactionsProcessorFactory{}
	processor.storeParentBlockHash()
	return processor
}

func (p *OperaEVMProcessor) storeParentBlockHash() {
	block := p.evmBlockWith(nil)
	if !p.evmCfg.IsPrague(block.Number, uint64(block.Time.Unix())) {
		return
	}
	vmConfig := opera.GetVmConfig(p.rules)
	if p.overrideInterpreter != nil {
		vmConfig.Interpreter = p.overrideInterpreter
	}
	evm := vm.NewEVM(evmcore.NewEVMBlockContext(block.Header(), p.reader, nil), p.statedb, p.evmCfg, vmConfig)
	defer evm.Release()
	evmcore.ProcessParentBlockHash(block.ParentHash, evm, p.statedb)
}

// transactionsProcessorFactory creates state processors that do not store the
// parent block hash.
type transactionsProcessorFactory struct{}

func (transactionsProcessorFactory) NewStateProcessorForHeadState(
	evmCfg *params.ChainConfig,
	reader evmcore.DummyChain,
	upgrades opera.Upgrades,
	metrics evmcore.BlockExecutionMetrics,
) _stateProcessor {
	return transactionsProcessor{evmcore.NewStateProcessorForHeadState(evmCfg, reader, upgrades, metrics)}
}

func (transactionsProcessorFactory) NewStateProcessorForReplay(
	evmCfg *params.ChainConfig,
	reader evmcore.DummyChain,
	upgrades opera.Upgrades,
) _stateProcessor {
	return transactionsProcessor{evmcore.NewStateProcessorForReplay(evmCfg, reader, upgrades)}
}

type transactionsProcessor struct {
	processor *evmcore.StateProcessor
}

func (p transactionsProcessor) Process(
	block *evmcore.EvmBlock,
	statedb state.StateDB,
	freezeChecker freeze.Checker,
	vmCfg vm.Config,
	gasLimit uint64,
	gasUsed *uint64,
	trueTxOffset int,
	onNewLog func(*core_types.Log),
	remainingSize uint64,
) evmcore.ProcessSummary {
	return p.processor.ProcessTransactions(
		block, statedb, freezeChecker, vmCfg, gasLimit, gasUsed, trueTxOffset, onNewLog, remainingSize,
	)
}
