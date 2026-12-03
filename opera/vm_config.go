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

package opera

import (
	"github.com/0xsoniclabs/sonic/opera/contracts/evmwriter"
	"github.com/0xsoniclabs/tosca/go/geth_adapter"
	"github.com/0xsoniclabs/tosca/go/interpreter/sfvm"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"
)

const (
	SonicBrioMaxCodeSize             = 1<<15 + 1<<14            // 48 KiB
	SonicBrioMaxInitCodeSize         = SonicBrioMaxCodeSize * 2 // 96 KiB
	SonicBrioVMCreateMaxInitCodeSize = 1<<15 + 1<<14            // 48 KiB
)

// sonicVmConfig is the initial Ethereum VM configuration used for processing
// transactions on a Sonic chain using the Sonic hard-fork.
var sonicVmConfig = func() vm.Config {

	// For transaction processing, Tosca's SFVM is used.
	interpreter, err := sfvm.NewInterpreter(sfvm.Config{
		WithShaCache:      true,
		WithAnalysisCache: true,
		AnalysisCacheSize: 1 << 28, // 256 MiB
		MaxCachedCodeSize: SonicBrioMaxCodeSize,
	})
	if err != nil {
		panic(err)
	}
	sfvmFactory := geth_adapter.NewGethInterpreterFactory(interpreter)

	// For tracing, Geth's EVM is used.
	gethFactory := func(evm *vm.EVM) vm.Interpreter {
		return vm.NewEvmInterpreter(evm)
	}

	return vm.Config{
		StatePrecompiles: map[common.Address]vm.PrecompiledStateContract{
			evmwriter.ContractAddress: &evmwriter.PreCompiledContract{},
		},
		Interpreter:           sfvmFactory,
		InterpreterForTracing: gethFactory,

		// Fantom/Sonic modifications
		ChargeExcessGas:                 true,
		IgnoreGasFeeCap:                 true,
		InsufficientBalanceIsNotAnError: true,
		SkipTipPaymentToCoinbase:        true,
	}
}()

// GetEthereumVmConfig returns a VM configuration that follows the Ethereum
// reference semantics rather than Sonic's: without the excess-gas charge, the
// ignored gas fee cap, the tolerated insufficient balance and the skipped tip
// payment to the coinbase, and with the reference interpreter. It exists to
// replay chains Sonic did not produce, and must not be used to process blocks
// of a Sonic chain.
func GetEthereumVmConfig() vm.Config {
	interpreter := func(evm *vm.EVM) vm.Interpreter { return vm.NewEvmInterpreter(evm) }
	return vm.Config{
		Interpreter:           interpreter,
		InterpreterForTracing: interpreter,
	}
}

// GetVmConfig returns the VM configuration to be used for processing
// transactions under the given network rules.
func GetVmConfig(rules Rules) vm.Config {
	res := sonicVmConfig

	// don't charge excess gas in single proposer mode
	if rules.Upgrades.SingleProposerBlockFormation {
		res.ChargeExcessGas = false
	}

	if rules.Upgrades.Brio {
		// make a copy of the rules value to avoid changing the original
		rulesMaxTxGas := rules.Economy.Gas.MaxEventGas
		res.MaxTxGas = &rulesMaxTxGas

		// Starting from Brio, sonic enforces its own code size limits.
		maxCodeSize := SonicBrioMaxCodeSize
		maxInitCodeSize := SonicBrioMaxInitCodeSize
		vmCreateMaxInitCodeSize := SonicBrioVMCreateMaxInitCodeSize
		res.MaxCodeSize = &maxCodeSize
		res.MaxInitCodeSize = &maxInitCodeSize
		res.MaxInitCodeSizeVMCreate = &vmCreateMaxInitCodeSize
	}

	// Starting from Canto, transactions whose sender cannot cover the
	// transferred value are skipped instead of being charged as failed.
	if rules.Upgrades.Canto {
		res.InsufficientBalanceIsNotAnError = false
	}

	return res
}
