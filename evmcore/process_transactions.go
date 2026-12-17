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

package evmcore

import (
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"

	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/inter/state"
)

// ProcessTransactions is the same as Process, but does not store the parent
// block hash in the history storage contract; the caller does so once per
// block. It is kept separate from Process so that blocks processed outside the
// ledger are produced as they always were.
func (p *StateProcessor) ProcessTransactions(
	block *EvmBlock, statedb state.StateDB, freezeChecker freeze.Checker, cfg vm.Config, gasLimit uint64,
	usedGas *uint64, trueTxOffset int, onNewLog func(*core_types.Log), remainingSize uint64,
) ProcessSummary {
	header := block.Header()
	vmenv := vm.NewEVM(NewEVMBlockContext(header, p.bc, nil), statedb, p.config, cfg)
	defer vmenv.Release()

	summary := runTransactions(newRunContext(
		types.LatestSignerForChainID(p.config.ChainID), header.BaseFee, statedb,
		core.NewGasPool(gasLimit), block.Number, block.Time, usedGas,
		p.upgrades, freezeChecker, &transactionRunner{evm{vmenv}}, p.forReplay, p.metrics,
	),
		block.Transactions, trueTxOffset, remainingSize)

	if onNewLog != nil {
		for _, processedTx := range summary.ProcessedTransactions {
			if processedTx.Receipt != nil {
				for _, log := range processedTx.Receipt.Logs {
					onNewLog(core_types.CoreLogFromGethLog(log))
				}
			}
		}
	}
	return summary
}
