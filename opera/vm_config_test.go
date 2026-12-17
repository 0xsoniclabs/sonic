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

// The external test package avoids an import cycle: this file needs the
// state-DB mock, and inter/state transitively depends on opera.
package opera_test

import (
	"fmt"
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/core/vm/program"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
)

func TestGetVmConfig_SingleProposerModeDisablesExcessGasCharging(t *testing.T) {
	for _, singleProposerMode := range []bool{true, false} {
		t.Run(fmt.Sprintf("SingleProposerModeEnabled=%t", singleProposerMode), func(t *testing.T) {
			require := require.New(t)
			rules := opera.Rules{
				Upgrades: opera.Upgrades{
					SingleProposerBlockFormation: singleProposerMode,
				},
			}

			vmConfig := opera.GetVmConfig(rules)

			require.NotEqual(singleProposerMode, vmConfig.ChargeExcessGas)
		})
	}
}

func TestGetVmConfig_InsufficientBalanceIsAnErrorStartingWithCanto(t *testing.T) {
	for name, upgrades := range opera.GetAllHardForksInOrder() {
		t.Run(name, func(t *testing.T) {
			rules := opera.Rules{Upgrades: upgrades}

			vmConfig := opera.GetVmConfig(rules)

			require.Equal(t, !upgrades.Canto, vmConfig.InsufficientBalanceIsNotAnError)
		})
	}
}

func TestGetVmConfig_RegistersTheSonicPrecompiles(t *testing.T) {
	for name, upgrades := range opera.GetAllHardForksInOrder() {
		t.Run(name, func(t *testing.T) {
			vmConfig := opera.GetVmConfig(opera.Rules{Upgrades: upgrades})

			require.Equal(t, opera.GetPrecompiles(upgrades), vmConfig.Precompiles)
		})
	}
}

func TestPrecompiles_AddedPrecompileIsChargedTheSameInAllInterpreters(t *testing.T) {
	address := common.HexToAddress("0x5c00")
	input := []byte("input")
	gasNeeded := testPrecompile{}.RequiredGas(input)
	for name, upgrades := range opera.GetAllHardForksInOrder() {
		for _, readOnly := range []bool{false, true} {
			for _, gas := range []uint64{gasNeeded + 1000, gasNeeded, gasNeeded - 1} {
				t.Run(fmt.Sprintf("%s/readOnly=%t/gas=%d", name, readOnly, gas), func(t *testing.T) {
					vmConfig := opera.GetVmConfig(opera.Rules{Upgrades: upgrades})
					vmConfig.Precompiles = vm.PrecompiledContracts{address: testPrecompile{}}
					interpreters := map[string]vm.InterpreterFactory{
						"processing": vmConfig.Interpreter,
						"tracing":    vmConfig.InterpreterForTracing,
					}
					results := map[string][]byte{}
					gasLeft := map[string]uint64{}
					for interpreterName, interpreter := range interpreters {
						vmConfig.Interpreter = interpreter
						ret, left, err := callPrecompile(t, upgrades, vmConfig, readOnly, gas, address, input)
						require.NoError(t, err, interpreterName)
						results[interpreterName], gasLeft[interpreterName] = ret, left
					}
					require.Equal(t, results["tracing"], results["processing"])
					require.Equal(t, gasLeft["tracing"], gasLeft["processing"])

					output, success := results["processing"][:32], results["processing"][63] == 1
					require.Equal(t, gas >= gasNeeded, success)
					if success {
						require.Equal(t, crypto.Keccak256(input), output)
					}
				})
			}
		}
	}
}

// testPrecompile returns the Keccak-256 hash of its input.
type testPrecompile struct{}

func (testPrecompile) RequiredGas(input []byte) uint64 {
	return 3000 + 10*uint64(len(input))
}

func (testPrecompile) Run(input []byte) ([]byte, error) {
	return crypto.Keccak256(input), nil
}

func (testPrecompile) Name() string {
	return "TEST"
}

// callPrecompile runs a contract that calls the precompile at address with
// the given input and gas, and returns the precompile's 32-byte result
// followed by the success flag of the call.
func callPrecompile(
	t *testing.T,
	upgrades opera.Upgrades,
	vmConfig vm.Config,
	readOnly bool,
	gas uint64,
	address common.Address,
	input []byte,
) ([]byte, uint64, error) {
	t.Helper()
	stateDB, err := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	require.NoError(t, err)

	code := program.New().
		Mstore(input, 64).
		StaticCall(uint256.NewInt(gas), address, 64, len(input), 0, 32).
		Push(32).Op(vm.MSTORE).
		Return(0, 64).
		Bytes()
	caller := common.Address{1}
	stateDB.SetCode(caller, code, tracing.CodeChangeUnspecified)

	chainConfig := opera.CreateTransientEvmChainConfig(
		opera.FakeNetworkID,
		[]opera.UpgradeHeight{opera.MakeUpgradeHeight(upgrades, 0)},
		0,
	)
	blockContext := vm.BlockContext{
		CanTransfer: core.CanTransfer,
		Transfer:    core.Transfer,
		BlockNumber: big.NewInt(0),
		Random:      &common.Hash{},
	}
	evm := vm.NewEVM(blockContext, stateDB, chainConfig, vmConfig)
	budget := vm.NewGasBudget(1_000_000, 0)
	if readOnly {
		ret, left, err := evm.StaticCall(common.Address{2}, caller, nil, budget)
		return ret, left.ExecutionGas, err
	}
	ret, left, err := evm.Call(common.Address{2}, caller, nil, budget, uint256.NewInt(0))
	return ret, left.ExecutionGas, err
}

func TestGetVmConfig_NonBrioUpgrade_DoesNotSetMaxTxGas(t *testing.T) {

	rules := opera.Rules{
		Upgrades: opera.Upgrades{
			Brio: false,
		},
	}

	vmConfig := opera.GetVmConfig(rules)

	require.Nil(t, vmConfig.MaxTxGas)
}

func TestGetVmConfig_BrioUpgrade_CopiesMaxEventGasValue(t *testing.T) {
	want := uint64(123456)
	rules := opera.Rules{
		Upgrades: opera.Upgrades{
			Brio: true,
		},
		Economy: opera.EconomyRules{
			Gas: opera.GasRules{
				MaxEventGas: want,
			},
		},
	}

	vmConfig := opera.GetVmConfig(rules)

	require.NotNil(t, vmConfig.MaxTxGas)
	require.Equal(t, want, *vmConfig.MaxTxGas)
	require.False(t, &rules.Economy.Gas.MaxEventGas == vmConfig.MaxTxGas)
}

func TestCodeSizeLimits_BrioSetsCustomCodeSizeLimits(t *testing.T) {
	tests := map[string]bool{
		"Allegro": false,
		"Brio":    true,
	}

	for name, brioEnabled := range tests {
		t.Run(name, func(t *testing.T) {
			rules := opera.Rules{
				Upgrades: opera.Upgrades{
					Sonic:   true,
					Allegro: true,
					Brio:    brioEnabled,
				},
			}

			vmConfig := opera.GetVmConfig(rules)

			if brioEnabled {
				require.NotNil(t, vmConfig.MaxCodeSize)
				require.NotNil(t, vmConfig.MaxInitCodeSize)
				require.NotNil(t, vmConfig.MaxInitCodeSizeVMCreate)
				require.Equal(t, opera.SonicBrioMaxCodeSize, *vmConfig.MaxCodeSize)
				require.Equal(t, opera.SonicBrioMaxInitCodeSize, *vmConfig.MaxInitCodeSize)
				require.Equal(t, opera.SonicBrioVMCreateMaxInitCodeSize, *vmConfig.MaxInitCodeSizeVMCreate)
			} else {
				require.Nil(t, vmConfig.MaxCodeSize)
				require.Nil(t, vmConfig.MaxInitCodeSize)
				require.Nil(t, vmConfig.MaxInitCodeSizeVMCreate)
			}
		})
	}
}

func TestCodeSizeLimits_CreateOpcodesHaveTheSameInitCodeSizeLimitInAllInterpreters(t *testing.T) {
	for name, upgrades := range opera.GetAllHardForksInOrder() {
		limit := uint64(params.MaxInitCodeSize)
		if upgrades.Brio {
			limit = opera.SonicBrioVMCreateMaxInitCodeSize
		}
		for _, op := range []vm.OpCode{vm.CREATE, vm.CREATE2} {
			for size, wantSuccess := range map[uint64]bool{limit: true, limit + 1: false} {
				t.Run(fmt.Sprintf("%s/%v/size=%d", name, op, size), func(t *testing.T) {
					vmConfig := opera.GetVmConfig(opera.Rules{Upgrades: upgrades})
					interpreters := map[string]vm.InterpreterFactory{
						"processing": vmConfig.Interpreter,
						"tracing":    vmConfig.InterpreterForTracing,
					}
					gasLeft := map[string]uint64{}
					for interpreterName, interpreter := range interpreters {
						vmConfig.Interpreter = interpreter
						created, left, err := createWithInitCodeSize(t, upgrades, vmConfig, op, size)
						gasLeft[interpreterName] = left
						if wantSuccess {
							require.NoError(t, err, interpreterName)
							require.NotZero(t, created, interpreterName)
						} else if interpreterName == "tracing" {
							require.ErrorContains(t, err, vm.ErrMaxInitCodeSizeExceeded.Error())
						} else {
							require.Error(t, err, interpreterName)
						}
					}
					require.Equal(t, gasLeft["processing"], gasLeft["tracing"])
				})
			}
		}
	}
}

// createWithInitCodeSize runs a contract that creates a contract from
// initCodeSize zero bytes with the given opcode and returns its address
// and the gas left.
func createWithInitCodeSize(
	t *testing.T,
	upgrades opera.Upgrades,
	vmConfig vm.Config,
	op vm.OpCode,
	initCodeSize uint64,
) (common.Address, uint64, error) {
	t.Helper()
	stateDB, err := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	require.NoError(t, err)

	var code []byte
	if op == vm.CREATE2 {
		code = append(code, byte(vm.PUSH1), 0) // salt
	}
	code = append(code,
		byte(vm.PUSH3), byte(initCodeSize>>16), byte(initCodeSize>>8), byte(initCodeSize),
		byte(vm.PUSH1), 0, // offset
		byte(vm.PUSH1), 0, // value
		byte(op),
		byte(vm.PUSH1), 0,
		byte(vm.MSTORE),
		byte(vm.PUSH1), 32,
		byte(vm.PUSH1), 0,
		byte(vm.RETURN),
	)
	factory := common.Address{1}
	stateDB.SetCode(factory, code, tracing.CodeChangeUnspecified)

	chainConfig := opera.CreateTransientEvmChainConfig(
		opera.FakeNetworkID,
		[]opera.UpgradeHeight{opera.MakeUpgradeHeight(upgrades, 0)},
		0,
	)
	blockContext := vm.BlockContext{
		CanTransfer: core.CanTransfer,
		Transfer:    core.Transfer,
		BlockNumber: big.NewInt(0),
		Random:      &common.Hash{},
	}
	evm := vm.NewEVM(blockContext, stateDB, chainConfig, vmConfig)
	ret, gasLeft, err := evm.Call(common.Address{2}, factory, nil, vm.NewGasBudget(10_000_000, 0), uint256.NewInt(0))
	return common.BytesToAddress(ret), gasLeft.ExecutionGas, err
}
