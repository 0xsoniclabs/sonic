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
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
)

// ErrFrozenAccount is returned, wrapped with the sender's address, if a message
// is sent by an account listed as frozen in the freeze registry.
var ErrFrozenAccount = errors.New("account is frozen")

// frozenRevertData is the revert data of calls and transactions failed by the
// freeze, the encoding of Error("account is frozen: <move>").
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
// sender fails with ErrFrozenAccount, and every call that moves frozen funds
// reverts with Error("account is frozen: <move>"), naming its first frozen move,
// so that its caller can catch the failure, see IsFrozenRevert.
// Messages of the zero address and the system address may move frozen funds.
func ApplyMessage(evm *vm.EVM, msg *core.Message, gp *core.GasPool, checker Checker) (*core.ExecutionResult, error) {
	// before the upgrade, and for internal transactions and system calls, which
	// are exempt from the freeze, run msg exactly as go-ethereum does
	if !checker.IsEnabled() || msg.From == (common.Address{}) || msg.From == params.SystemAddress {
		return core.ApplyMessage(evm, msg, gp)
	}
	checker.Load(evm.StateDB)

	// the sender is frozen, so fail immediately
	if checker.IsFrozen(msg.From) {
		return nil, fmt.Errorf("%w: %v cannot send transactions", ErrFrozenAccount, msg.From)
	}

	// while msg runs, the EVM's state tracks frozen moves and fails the calls
	// making them
	db, checkCall := evm.StateDB, evm.Config.CheckCall
	defer func() { evm.StateDB, evm.Config.CheckCall = db, checkCall }()
	state := Wrap(evm.StateDB, checker)
	evm.StateDB, evm.Config.CheckCall = state, state.CheckCall

	return core.ApplyMessage(evm, msg, gp)
}
