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
	"crypto/mldsa"
	"fmt"
	"math/big"
	"slices"
	"testing"

	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/contracts/mldsa44"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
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

func TestGetVmConfig_Mldsa44PrecompileIsActiveStartingWithCanto(t *testing.T) {
	for name, upgrades := range opera.GetAllHardForksInOrder() {
		t.Run(name, func(t *testing.T) {
			vmConfig := opera.GetVmConfig(opera.Rules{Upgrades: upgrades})

			_, active := vmConfig.Precompiles[mldsa44.ContractAddress]
			require.Equal(t, upgrades.Canto, active)
			require.Equal(t, opera.GetPrecompiles(upgrades), vmConfig.Precompiles)
		})
	}
}

func TestPrecompiles_Mldsa44IsChargedTheSameInAllInterpreters(t *testing.T) {
	input := newMldsa44Input(t)
	gasNeeded := mldsa44.PreCompiledContract{}.RequiredGas(input)
	for name, upgrades := range opera.GetAllHardForksInOrder() {
		for _, readOnly := range []bool{false, true} {
			for _, gas := range []uint64{gasNeeded + 1000, gasNeeded, gasNeeded - 1} {
				t.Run(fmt.Sprintf("%s/readOnly=%t/gas=%d", name, readOnly, gas), func(t *testing.T) {
					vmConfig := opera.GetVmConfig(opera.Rules{Upgrades: upgrades})
					interpreters := map[string]vm.InterpreterFactory{
						"processing": vmConfig.Interpreter,
						"tracing":    vmConfig.InterpreterForTracing,
					}
					results := map[string][]byte{}
					gasLeft := map[string]uint64{}
					for interpreterName, interpreter := range interpreters {
						vmConfig.Interpreter = interpreter
						ret, left, err := callMldsa44(t, upgrades, vmConfig, readOnly, gas, input)
						require.NoError(t, err, interpreterName)
						results[interpreterName], gasLeft[interpreterName] = ret, left
					}
					require.Equal(t, results["tracing"], results["processing"])
					require.Equal(t, gasLeft["tracing"], gasLeft["processing"])

					output, success := results["processing"][:32], results["processing"][63] == 1
					switch {
					case !upgrades.Canto:
						require.True(t, success, "a call to an empty account succeeds")
						require.Equal(t, make([]byte, 32), output)
					case gas < gasNeeded:
						require.False(t, success, "the precompile must run out of gas")
					default:
						require.True(t, success)
						require.Equal(t, common.LeftPadBytes([]byte{1}, 32), output)
					}
				})
			}
		}
	}
}

// callMldsa44 runs a contract that hands its call data to the ML-DSA-44
// precompile with the given gas and returns the precompile's 32-byte result
// followed by the success flag of the call.
func callMldsa44(
	t *testing.T,
	upgrades opera.Upgrades,
	vmConfig vm.Config,
	readOnly bool,
	gas uint64,
	input []byte,
) ([]byte, uint64, error) {
	t.Helper()
	stateDB, err := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	require.NoError(t, err)

	precompile := mldsa44.ContractAddress.Bytes()[18:]
	code := []byte{
		byte(vm.CALLDATASIZE), byte(vm.PUSH1), 0, byte(vm.PUSH1), 64, byte(vm.CALLDATACOPY),
		byte(vm.PUSH1), 32, // retSize
		byte(vm.PUSH1), 0, // retOffset
		byte(vm.CALLDATASIZE), // argsSize
		byte(vm.PUSH1), 64,    // argsOffset
		byte(vm.PUSH2), precompile[0], precompile[1],
		byte(vm.PUSH3), byte(gas >> 16), byte(gas >> 8), byte(gas),
		byte(vm.STATICCALL),
		byte(vm.PUSH1), 32, byte(vm.MSTORE),
		byte(vm.PUSH1), 64, byte(vm.PUSH1), 0, byte(vm.RETURN),
	}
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
		ret, left, err := evm.StaticCall(common.Address{2}, caller, input, budget)
		return ret, left.ExecutionGas, err
	}
	ret, left, err := evm.Call(common.Address{2}, caller, input, budget, uint256.NewInt(0))
	return ret, left.ExecutionGas, err
}

func newMldsa44Input(t *testing.T) []byte {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA44())
	require.NoError(t, err)
	msg := []byte("message")
	sig, err := key.Sign(nil, msg, &mldsa.Options{})
	require.NoError(t, err)
	return slices.Concat(key.PublicKey().Bytes(), sig, msg)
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
