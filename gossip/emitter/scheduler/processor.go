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

package scheduler

import (
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/ethereum/go-ethereum/core/types"
)

//go:generate go tool mockgen -source=processor.go -destination=processor_mock.go -package=scheduler

// processorFactory is an internal interface for a component that creates a
// transaction processor capable of test-running transactions in a block to
// be scheduled.
type processorFactory interface {
	beginBlock(*evmcore.EvmBlock) processor
}

// processor is an internal interface for a component that can process
// individual transactions to be scheduled in a block.
type processor interface {
	// run runs the given transaction in the context of the current block
	// and returns the result of the execution.
	run(tx *types.Transaction) (success bool, gasUsed uint64)

	// release releases the resources used by the processor. In particular, it
	// allows implementations to release temporary database state.
	release()
}

// ------ Adapters for the EVM ------

// Chain provides access to the chain state retained by the client required for
// test-running transactions.
type Chain interface {
	evmcore.ChainState

	// StateDB returns a context for running transactions on the head state of
	// the chain. A non-committable state-DB instance is sufficient.
	StateDB() state.StateDB
}

// evmProcessorFactory is an implementation of the processorFactory that wraps
// the EVM state processor implementation provided by the evmcore package.
type evmProcessorFactory struct {
	// chain provides access to the chain state retained by the client,
	// including the current chain configuration and the state database.
	chain Chain

	// freezeChecker keeps the registry's sets across trial runs.
	freezeChecker *freeze.CachedRegistryChecker
}

func (p *evmProcessorFactory) beginBlock(
	block *evmcore.EvmBlock,
) processor {
	state := p.chain.StateDB()
	return &evmProcessor{
		processor: evmcore.NewTransactionProcessorForBlock(p.chain, state, block, p.freezeChecker),
		stateDb:   state,
	}
}

// evmProcessor is the implementation of the processor interface produced by the
// evmProcessorFactory. It retains an instance of the evmcore's
// TransactionProcessor, abstracted through the evmProcessorRunner interface, and
// the stateDb instance holding the temporary state of the EVM accumulating
// changes during the transaction execution. These changes are discarded when
// the processor is released.
type evmProcessor struct {
	processor evmProcessorRunner
	stateDb   state.StateDB
}

func (p *evmProcessor) run(tx *types.Transaction) (bool, uint64) {
	snapshot := p.stateDb.InterTxSnapshot()

	// Note: the index can be set to 0 since code running inside the EVM can not
	// obtain the position of a transaction in the block. It has thus no effect
	// on the scheduling of the transactions.
	summary := p.processor.Run(0, tx)

	gasUsed := uint64(0)
	for _, processedTx := range summary.ProcessedTransactions {
		if processedTx.Receipt != nil {
			gasUsed += processedTx.Receipt.GasUsed
		}
	}

	if summary.ExecutionCost == 0 ||
		float64(gasUsed)/float64(summary.ExecutionCost) < evmcore.MinBundleEfficiency {
		p.stateDb.RevertToInterTxSnapshot(snapshot)
		return false, 0
	}

	return true, gasUsed
}

func (p *evmProcessor) release() {
	p.processor.Release()
	p.stateDb.Release()
}

// evmProcessorRunner is an interface implemented by the evmcore's
// TransactionProcessor. The interface is defined instead of a direct dependency
// to avoid unnecessary dependencies and to facilitate mocking of the evmcore.
type evmProcessorRunner interface {
	// Run runs the given transaction in the context of the current block
	// where the index is the position of the transaction in the block.
	Run(index int, tx *types.Transaction) evmcore.ProcessSummary

	// Release frees the resources of the runner, which must not be used
	// afterwards.
	Release()
}
