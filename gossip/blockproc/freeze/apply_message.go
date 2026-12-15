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

package freeze

import (
	"errors"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

// ErrFrozenAccount is returned, wrapped with the sender's address, if a message
// is sent by an account listed as frozen in the freeze registry.
var ErrFrozenAccount = errors.New("account is frozen")

// frozenRevertData is the revert data of transactions failed by the freeze, the
// encoding of Error("account is frozen: <move>").
func frozenRevertData(move string) []byte {
	stringType, err := abi.NewType("string", "", nil)
	if err != nil {
		panic(err)
	}
	reason, err := abi.Arguments{{Type: stringType}}.Pack(fmt.Sprintf("%v: %s", ErrFrozenAccount, move))
	if err != nil {
		panic(err)
	}
	return append(crypto.Keccak256([]byte("Error(string)"))[:4], reason...)
}

// errFrozenRevert is the exit error of the freeze's revert for tracers. It reads
// as vm.ErrExecutionReverted and also matches ErrFrozenAccount, which contract
// reverts cannot.
var errFrozenRevert error = frozenRevertError{}

type frozenRevertError struct{}

func (frozenRevertError) Error() string {
	return vm.ErrExecutionReverted.Error()
}

func (frozenRevertError) Is(target error) bool {
	return target == vm.ErrExecutionReverted || target == ErrFrozenAccount
}

// IsFrozenRevert reports whether result is the freeze's revert. A contract
// reverting with a reason starting with "account is frozen" matches too.
func IsFrozenRevert(result *core.ExecutionResult) bool {
	if result == nil || result.Err != vm.ErrExecutionReverted {
		return false
	}
	reason, err := abi.UnpackRevert(result.ReturnData)
	return err == nil && strings.HasPrefix(reason, ErrFrozenAccount.Error())
}

// ApplyMessage runs msg like core.ApplyMessage. If checker is enabled, a frozen
// sender fails with ErrFrozenAccount, and a message moving frozen funds is fully
// rolled back, EIP-7702 authorizations included, and reverts, keeping only its
// nonce use and gas fee. That fee keeps the gas refund and pays no tip, so evm
// must set SkipTipPaymentToCoinbase. Its result reverts with Error("account is
// frozen: <move>"), naming the first frozen move, see IsFrozenRevert.
func ApplyMessage(evm *vm.EVM, msg *core.Message, gp *core.GasPool, checker Checker) (*core.ExecutionResult, error) {
	// before the upgrade, run msg exactly as go-ethereum does
	if !checker.IsEnabled() {
		return core.ApplyMessage(evm, msg, gp)
	}
	checker.Load(evm.StateDB)

	// the sender is frozen, so fail immediately
	if checker.IsFrozen(msg.From) {
		return nil, fmt.Errorf("%w: %v cannot send transactions", ErrFrozenAccount, msg.From)
	}

	// while msg runs, the EVM's state tracks frozen moves and its tracer sees
	// the freeze's revert
	db, tracer := evm.StateDB, evm.Config.Tracer
	defer func() { evm.StateDB, evm.Config.Tracer = db, tracer }()
	state := Wrap(evm.StateDB, checker)
	evm.StateDB = state
	evm.Config.Tracer = withFreezeRevert(tracer, state, msg.From)

	snapshot := state.Snapshot()
	nonce := state.GetNonce(msg.From)
	result, err := core.ApplyMessage(evm, msg, gp)

	// the tx failed or did not touch frozen funds, so nothing to do
	if err != nil || !violatesFreeze(state, msg.From) {
		return result, err
	}

	// the tx succeeded but must fail because it moves frozen funds
	// revert all its effects, bump the nonce and charge the gas
	revertData := frozenRevertData(state.frozenMove)
	state.RevertToSnapshot(snapshot)
	reason := tracing.NonceChangeEoACall
	if msg.To == nil {
		reason = tracing.NonceChangeContractCreator
	}
	state.SetNonce(msg.From, nonce+1, reason)
	// charge the gas used, keeping the refund a real revert would drop
	fee := new(uint256.Int).Mul(uint256.NewInt(result.UsedGas), msg.GasPrice)
	state.SubBalance(msg.From, fee, tracing.BalanceDecreaseGasBuy)
	return &core.ExecutionResult{
		UsedGas:    result.UsedGas,
		MaxUsedGas: result.MaxUsedGas,
		Err:        vm.ErrExecutionReverted,
		ReturnData: revertData,
	}, nil
}

// withFreezeRevert returns tracer with exit hooks that report the outermost call
// of sender's message as reverted with Error("account is frozen: <move>") and
// errFrozenRevert once state has recorded a frozen move. Other hooks still see
// the effects ApplyMessage rolls back.
func withFreezeRevert(tracer *tracing.Hooks, state *StateDB, sender common.Address) *tracing.Hooks {
	if tracer == nil || (tracer.OnExit == nil && tracer.OnExitV2 == nil) {
		return tracer
	}
	exit := func(depth int, output []byte, reverted bool, err error) ([]byte, bool, error) {
		if depth == 0 && violatesFreeze(state, sender) {
			return frozenRevertData(state.frozenMove), true, vm.VMErrorFromErr(errFrozenRevert)
		}
		return output, reverted, err
	}
	hooks := *tracer
	if tracer.OnExit != nil {
		hooks.OnExit = func(depth int, output []byte, gasUsed uint64, err error, reverted bool) {
			output, reverted, err = exit(depth, output, reverted, err)
			tracer.OnExit(depth, output, gasUsed, err, reverted)
		}
	}
	if tracer.OnExitV2 != nil {
		hooks.OnExitV2 = func(depth int, output []byte, gasLeft tracing.Gas, err error, reverted bool) {
			output, reverted, err = exit(depth, output, reverted, err)
			tracer.OnExitV2(depth, output, gasLeft, err, reverted)
		}
	}
	return &hooks
}

// violatesFreeze reports whether sender's transaction moved frozen funds,
// exempting internal transactions and system calls.
func violatesFreeze(state *StateDB, sender common.Address) bool {
	return state.frozenMove != "" &&
		sender != (common.Address{}) &&
		sender != params.SystemAddress
}
