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
	"math/big"
	"slices"
	"testing"

	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	gasLimit = 100_000
	gasPrice = 2
)

var sender = common.Address{0x9}

// newEVMWithFrozenAccounts returns a Prague EVM configured like Sonic's, on a
// fresh state where `frozen` and `frozenAccount` are frozen and sender can pay
// for gasLimit gas.
func newEVMWithFrozenAccounts(t *testing.T, frozen ...common.Address) (*vm.EVM, *state.StateDB) {
	t.Helper()
	statedb, err := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	require.NoError(t, err)
	for _, account := range append(frozen, frozenAccount) {
		statedb.SetState(registry.GetAddress(), registry.GetFrozenPositionSlot(account), common.Hash{31: 1})
	}
	statedb.AddBalance(sender, uint256.NewInt(gasLimit*gasPrice+10), tracing.BalanceChangeUnspecified)
	statedb.Finalise(params.Rules{})
	evm := vm.NewEVM(vm.BlockContext{
		CanTransfer: core.CanTransfer,
		Transfer:    core.Transfer,
		BlockNumber: big.NewInt(1),
		BaseFee:     big.NewInt(0),
		Random:      &common.Hash{}, // enables Prague
	}, statedb, params.MergedTestChainConfig, vm.Config{SkipTipPaymentToCoinbase: true, ChargeExcessGas: true})
	return evm, statedb
}

// apply runs a transaction of `from` to the address `to`, or a creation if `to`
// is nil, through ApplyMessage.
func apply(t *testing.T, evm *vm.EVM, from common.Address, to *common.Address, value uint64, accountFreeze bool) *core.ExecutionResult {
	t.Helper()
	msg := &core.Message{
		From:      from,
		To:        to,
		Nonce:     evm.StateDB.GetNonce(from),
		Value:     uint256.NewInt(value),
		GasLimit:  gasLimit,
		GasPrice:  uint256.NewInt(gasPrice),
		GasFeeCap: uint256.NewInt(gasPrice),
		GasTipCap: uint256.NewInt(gasPrice),
	}
	evm.SetTxContext(vm.TxContext{Origin: from, GasPrice: uint256.NewInt(gasPrice)})
	result, err := ApplyMessage(evm, msg, core.NewGasPool(gasLimit), NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: accountFreeze}, evm.StateDB))
	require.NoError(t, err)
	return result
}

// payCode is a contract that calls `to` with 1 wei, ignores whether the call
// succeeded, and then stores 1 in slot 0.
func payCode(to common.Address) []byte {
	return append(callCode(to, 1), 0x60, 0x01, 0x60, 0x00, 0x55, 0x00)
}

// revertCode is like payCode but reverts instead of storing.
func revertCode(to common.Address) []byte {
	return append(callCode(to, 1), 0x60, 0x00, 0x60, 0x00, 0xfd)
}

// revertWithCode reverts with data, which must be shorter than 256 bytes.
func revertWithCode(data []byte) []byte {
	var code []byte
	for offset := 0; offset < len(data); offset += 32 {
		word := make([]byte, 32)
		copy(word, data[offset:])
		code = append(append(append(code, 0x7f), word...), 0x60, byte(offset), 0x52) // PUSH32 word PUSH1 offset MSTORE
	}
	return append(code, 0x60, byte(len(data)), 0x60, 0x00, 0xfd) // PUSH1 len PUSH1 0 REVERT
}

// callCode calls `to` with value wei with all gas and ignores whether the call
// succeeded.
func callCode(to common.Address, value byte) []byte {
	code := slices.Concat(common.FromHex("0x600060006000600060"), []byte{value, 0x73}, to.Bytes())
	return append(code, 0x5a, 0xf1, 0x50) // GAS CALL POP
}

// selfdestructCode selfdestructs, paying its balance to beneficiary.
func selfdestructCode(beneficiary common.Address) []byte {
	return append(append([]byte{0x73}, beneficiary.Bytes()...), 0xff) // PUSH20 SELFDESTRUCT
}

// transferLogCode emits an ERC-20 Transfer event from `from` to `to`:
// LOG3(0, 0, Transfer, from, to) STOP.
func transferLogCode(from, to common.Address) []byte {
	return slices.Concat([]byte{0x73}, to.Bytes(), []byte{0x73}, from.Bytes(), []byte{0x7f}, transferTopic.Bytes(), []byte{0x60, 0x00, 0x60, 0x00, 0xa3, 0x00})
}

func TestApplyMessage_LoadsTheCheckerBeforeTheSenderCheck(t *testing.T) {
	evm, statedb := newEVMWithFrozenAccounts(t)
	checker := NewMockChecker(gomock.NewController(t))
	gomock.InOrder(
		checker.EXPECT().IsEnabled().Return(true),
		checker.EXPECT().Load(statedb),
		checker.EXPECT().IsFrozen(sender).Return(true),
	)
	_, err := ApplyMessage(evm, &core.Message{From: sender}, core.NewGasPool(gasLimit), checker)
	require.ErrorIs(t, err, ErrFrozenAccount)
}

func TestApplyMessage_RejectsFrozenSenders(t *testing.T) {
	var (
		frozenSender   = common.Address{0x1}
		unfrozenSender = common.Address{0x2}
		zeroAddress    = common.Address{}
	)
	tests := map[string]struct {
		from      common.Address
		enabled   bool
		expectErr error
	}{
		"freeze enabled frozen sender returns error": {frozenSender, true, ErrFrozenAccount},
		"freeze enabled unfrozen sender runs":        {unfrozenSender, true, nil},
		"freeze enabled frozen zero address runs":    {zeroAddress, true, nil},
		"freeze disabled frozen sender runs":         {frozenSender, false, nil},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			evm, statedb := newEVMWithFrozenAccounts(t, frozenSender, zeroAddress)
			zero := new(uint256.Int)
			_, err := ApplyMessage(evm, &core.Message{
				From: test.from, To: &common.Address{0x3}, Value: zero, GasLimit: 21_000,
				GasPrice: zero, GasFeeCap: zero, GasTipCap: zero,
			}, core.NewGasPool(21_000), NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: test.enabled}, statedb))
			require.ErrorIs(t, err, test.expectErr)
			nonce := uint64(0)
			if test.expectErr == nil {
				nonce = 1
			} else {
				require.EqualError(t, err, "account is frozen: "+test.from.Hex()+" cannot send transactions")
			}
			require.Equal(t, nonce, statedb.GetNonce(test.from))
		})
	}
}

func TestApplyMessage_RestoresTheStateDBAndTracerOfTheEVM(t *testing.T) {
	payer := common.Address{0x2}
	tests := map[string]struct {
		accountFreeze          bool
		to                     common.Address
		nonce                  uint64
		withoutOnExit          bool
		expectErr, expectVMErr error
	}{
		"disabled":                      {accountFreeze: false, to: payer},
		"enabled non-frozen":            {accountFreeze: true, to: common.Address{0x3}},
		"enabled frozen":                {accountFreeze: true, to: payer, expectVMErr: vm.ErrExecutionReverted},
		"enabled frozen without OnExit": {accountFreeze: true, to: payer, withoutOnExit: true, expectVMErr: vm.ErrExecutionReverted},
		"invalid message":               {accountFreeze: true, to: payer, nonce: 1, expectErr: core.ErrNonceTooHigh},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			evm, statedb := newEVMWithFrozenAccounts(t)
			hooks := &tracing.Hooks{OnExit: func(int, []byte, uint64, error, bool) {}}
			if test.withoutOnExit {
				hooks.OnExit = nil
			}
			evm.Config.Tracer = hooks
			statedb.AddBalance(payer, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
			statedb.SetCode(payer, payCode(frozenAccount), tracing.CodeChangeUnspecified)

			zero := new(uint256.Int)
			result, err := ApplyMessage(evm, &core.Message{
				From: sender, To: &test.to, Nonce: test.nonce, Value: zero, GasLimit: gasLimit,
				GasPrice: zero, GasFeeCap: zero, GasTipCap: zero,
			}, core.NewGasPool(gasLimit), NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: test.accountFreeze}, statedb))
			require.ErrorIs(t, err, test.expectErr)
			if err == nil {
				require.ErrorIs(t, result.Err, test.expectVMErr)
			}
			require.Same(t, statedb, evm.StateDB)
			require.Same(t, hooks, evm.Config.Tracer)
		})
	}
}

func TestApplyMessage_FailsTheWholeTransactionNotJustTheCall(t *testing.T) {
	other, caller, callee := common.Address{0x2}, common.Address{0x3}, common.Address{0x4}
	created := crypto.CreateAddress(caller, 0)
	createWithValue := []byte{0x60, 0x00, 0x60, 0x00, 0x60, 0x01, 0xf0, 0x50} // CREATE(1, 0, 0) POP
	tests := map[string]struct {
		call       []byte // the caller's code before it stores 1 in slot 0
		calleeCode []byte
		frozen     []common.Address // in addition to frozenAccount
	}{
		"value to a frozen contract":         {call: callCode(callee, 1), calleeCode: []byte{0x00}, frozen: []common.Address{callee}},
		"value from a frozen contract":       {call: callCode(callee, 0), calleeCode: callCode(other, 1), frozen: []common.Address{callee}},
		"payment to a frozen account":        {call: callCode(callee, 0), calleeCode: callCode(frozenAccount, 1)},
		"selfdestruct to a frozen account":   {call: callCode(callee, 0), calleeCode: selfdestructCode(frozenAccount)},
		"token transfer to a frozen account": {call: callCode(callee, 0), calleeCode: transferLogCode(callee, frozenAccount)},
		"creation at a frozen address":       {call: createWithValue, frozen: []common.Address{created}},
	}
	modes := map[string]struct {
		accountFreeze bool
		expectErr     error
		expectStored  common.Hash // what the caller stored after the call
	}{
		"without the freeze": {expectStored: common.Hash{31: 1}},
		"with the freeze":    {accountFreeze: true, expectErr: vm.ErrExecutionReverted},
	}
	for name, test := range tests {
		for modeName, mode := range modes {
			t.Run(name+"/"+modeName, func(t *testing.T) {
				evm, statedb := newEVMWithFrozenAccounts(t, test.frozen...)
				statedb.AddBalance(caller, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				statedb.SetCode(caller, slices.Concat(test.call, []byte{0x60, 0x01, 0x60, 0x00, 0x55}), tracing.CodeChangeUnspecified)
				statedb.AddBalance(callee, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
				statedb.SetCode(callee, test.calleeCode, tracing.CodeChangeUnspecified)

				result := apply(t, evm, sender, &caller, 0, mode.accountFreeze)
				require.Equal(t, mode.expectErr, result.Err)
				require.Equal(t, mode.accountFreeze, IsFrozenRevert(result))
				require.Equal(t, mode.expectStored, statedb.GetState(caller, common.Hash{}))
			})
		}
	}
}

func TestApplyMessage_SettlesFrozenMovesAsRevertedTransactions(t *testing.T) {
	other, created := common.Address{0x2}, crypto.CreateAddress(sender, 0)
	// SSTORE(1, 1) SSTORE(1, 0), then the payment
	refundThenPay := append([]byte{0x60, 0x01, 0x60, 0x01, 0x55, 0x60, 0x00, 0x60, 0x01, 0x55}, payCode(frozenAccount)...)
	tests := map[string]struct {
		to           *common.Address
		value        uint64
		code         []byte
		expectReason tracing.NonceChangeReason
		expectMove   string
	}{
		"value to frozen":               {to: &frozenAccount, value: 1, expectReason: tracing.NonceChangeEoACall, expectMove: moveS},
		"value from frozen":             {to: &frozenAccount, code: payCode(other), expectReason: tracing.NonceChangeEoACall, expectMove: moveS},
		"creation at frozen":            {to: nil, value: 1, expectReason: tracing.NonceChangeContractCreator, expectMove: created.Hex() + " cannot move S"},
		"selfdestruct to frozen":        {to: &other, code: selfdestructCode(frozenAccount), expectReason: tracing.NonceChangeEoACall, expectMove: moveS},
		"selfdestruct from frozen":      {to: &frozenAccount, code: selfdestructCode(other), expectReason: tracing.NonceChangeEoACall, expectMove: moveS},
		"contract ignoring the failure": {to: &other, code: payCode(frozenAccount), expectReason: tracing.NonceChangeEoACall, expectMove: moveS},
		"token transfer to frozen":      {to: &other, code: transferLogCode(other, frozenAccount), expectReason: tracing.NonceChangeEoACall, expectMove: frozenAccount.Hex() + " cannot move token " + other.Hex()},
		"token transfer from frozen":    {to: &other, code: transferLogCode(frozenAccount, other), expectReason: tracing.NonceChangeEoACall, expectMove: frozenAccount.Hex() + " cannot move token " + other.Hex()},
		"refund before the move":        {to: &other, code: refundThenPay, expectReason: tracing.NonceChangeEoACall, expectMove: moveS},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			setup := func() (*vm.EVM, *state.StateDB) {
				evm, statedb := newEVMWithFrozenAccounts(t, created)
				if test.to != nil {
					statedb.AddBalance(*test.to, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
					statedb.SetCode(*test.to, test.code, tracing.CodeChangeUnspecified)
				}
				return evm, statedb
			}
			executedEVM, _ := setup()
			executed := apply(t, executedEVM, sender, test.to, test.value, false)
			require.NoError(t, executed.Err)

			evm, statedb := setup()
			var reason tracing.NonceChangeReason
			evm.StateDB = state.NewHookedState(statedb, &tracing.Hooks{
				OnNonceChangeV2: func(_ common.Address, _, _ uint64, r tracing.NonceChangeReason) { reason = r },
			})
			balances := func() []uint64 {
				return []uint64{statedb.GetBalance(frozenAccount).Uint64(), statedb.GetBalance(other).Uint64(), statedb.GetBalance(created).Uint64()}
			}
			before, balance := balances(), statedb.GetBalance(sender).Uint64()

			result := apply(t, evm, sender, test.to, test.value, true)
			require.Equal(t, vm.ErrExecutionReverted, result.Err, "ExecutionResult.Revert needs the plain error")
			require.True(t, IsFrozenRevert(result))
			revertReason, err := abi.UnpackRevert(result.ReturnData)
			require.NoError(t, err)
			require.Equal(t, "account is frozen: "+test.expectMove, revertReason)
			require.Equal(t, before, balances())
			require.Equal(t, common.Hash{}, statedb.GetState(other, common.Hash{}))
			require.Empty(t, statedb.Logs())

			require.Equal(t, uint64(1), statedb.GetNonce(sender))
			require.Equal(t, test.expectReason, reason)
			require.Equal(t, balance-result.UsedGas*gasPrice, statedb.GetBalance(sender).Uint64())
			require.Equal(t, []uint64{executed.UsedGas, executed.MaxUsedGas}, []uint64{result.UsedGas, result.MaxUsedGas})
		})
	}
}

func TestApplyMessage_ReportsTheFreezeRevertToTracers(t *testing.T) {
	type exit struct {
		depth    int
		reason   string
		err      error
		reverted bool
	}
	var exits []exit
	record := func(depth int, output []byte, err error, reverted bool) {
		reason, _ := abi.UnpackRevert(output)
		exits = append(exits, exit{depth, reason, err, reverted})
		clear(output)
	}
	tests := map[string]*tracing.Hooks{
		"OnExit": {OnExit: func(depth int, output []byte, _ uint64, err error, reverted bool) {
			record(depth, output, err, reverted)
		}},
		"OnExitV2": {OnExitV2: func(depth int, output []byte, _ tracing.Gas, err error, reverted bool) {
			record(depth, output, err, reverted)
		}},
	}
	for name, hooks := range tests {
		t.Run(name, func(t *testing.T) {
			exits = nil
			payer := common.Address{0x2}
			evm, statedb := newEVMWithFrozenAccounts(t)
			statedb.AddBalance(payer, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
			statedb.SetCode(payer, payCode(frozenAccount), tracing.CodeChangeUnspecified)
			evm.Config.Tracer = hooks

			result := apply(t, evm, sender, &payer, 0, true)
			require.Equal(t, []exit{
				{depth: 1},
				{depth: 0, reason: "account is frozen: " + moveS, err: vm.VMErrorFromErr(errFrozenRevert), reverted: true},
			}, exits)
			require.ErrorIs(t, exits[1].err, ErrFrozenAccount)
			require.ErrorIs(t, exits[1].err, vm.ErrExecutionReverted)
			require.EqualError(t, exits[1].err, vm.ErrExecutionReverted.Error())
			reason, err := abi.UnpackRevert(result.ReturnData)
			require.NoError(t, err)
			require.Equal(t, "account is frozen: "+moveS, reason)
		})
	}
}

func TestApplyMessage_ReportsAContractRevertingLikeTheFreezeAsAPlainRevert(t *testing.T) {
	target := common.Address{0x2}
	evm, statedb := newEVMWithFrozenAccounts(t)
	statedb.SetCode(target, revertWithCode(frozenRevertData(moveS)), tracing.CodeChangeUnspecified)
	var exitErr error
	evm.Config.Tracer = &tracing.Hooks{OnExit: func(depth int, _ []byte, _ uint64, err error, _ bool) {
		if depth == 0 {
			exitErr = err
		}
	}}

	result := apply(t, evm, sender, &target, 0, true)
	require.ErrorIs(t, exitErr, vm.ErrExecutionReverted)
	require.NotErrorIs(t, exitErr, ErrFrozenAccount)
	require.True(t, IsFrozenRevert(result), "the revert data of the contract equals that of the freeze")
}

func TestWithFreezeRevert_KeepsTracersWithoutExitHooks(t *testing.T) {
	state := Wrap(nil, nil)
	require.Nil(t, withFreezeRevert(nil, state, sender))
	hooks := &tracing.Hooks{OnEnter: func(int, byte, common.Address, common.Address, []byte, uint64, *big.Int) {}}
	require.Same(t, hooks, withFreezeRevert(hooks, state, sender))
}

func TestErrFrozenRevert_ReadsAsARevertOfTheFreeze(t *testing.T) {
	require.ErrorIs(t, errFrozenRevert, vm.ErrExecutionReverted)
	require.ErrorIs(t, errFrozenRevert, ErrFrozenAccount)
	require.NotErrorIs(t, errFrozenRevert, vm.ErrOutOfGas)
	require.EqualError(t, errFrozenRevert, vm.ErrExecutionReverted.Error())
	require.NotErrorIs(t, vm.ErrExecutionReverted, ErrFrozenAccount)
}

func TestIsFrozenRevert_RecognizesTheResultOfTheFreeze(t *testing.T) {
	frozen := frozenRevertData(moveS)
	otherReason := frozenRevertData(moveS)
	otherReason[4+64] ^= 1 // first letter of the reason
	stringType, err := abi.NewType("string", "", nil)
	require.NoError(t, err)
	bareReason, err := abi.Arguments{{Type: stringType}}.Pack("account is frozen")
	require.NoError(t, err)
	bare := append(crypto.Keccak256([]byte("Error(string)"))[:4], bareReason...)
	tests := map[string]struct {
		result *core.ExecutionResult
		want   bool
	}{
		"no result":      {result: nil},
		"success":        {result: &core.ExecutionResult{ReturnData: frozen}},
		"other error":    {result: &core.ExecutionResult{Err: vm.ErrOutOfGas, ReturnData: frozen}},
		"other reason":   {result: &core.ExecutionResult{Err: vm.ErrExecutionReverted, ReturnData: otherReason}},
		"no revert data": {result: &core.ExecutionResult{Err: vm.ErrExecutionReverted}},
		"freeze revert":  {result: &core.ExecutionResult{Err: vm.ErrExecutionReverted, ReturnData: frozen}, want: true},
		"bare reason":    {result: &core.ExecutionResult{Err: vm.ErrExecutionReverted, ReturnData: bare}, want: true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, IsFrozenRevert(test.result))
		})
	}
}

func TestApplyMessage_IgnoresMovesThatDoNotViolateTheFreeze(t *testing.T) {
	payer, outer, inner := common.Address{0x2}, common.Address{0x3}, common.Address{0x4}
	tests := map[string]struct {
		disabled                  bool
		from                      common.Address
		to                        common.Address
		expectFailed, expectMoved bool
	}{
		"freeze disabled":         {disabled: true, from: sender, to: payer, expectFailed: false, expectMoved: true},
		"internal sender":         {from: common.Address{}, to: payer, expectFailed: false, expectMoved: true},
		"system sender":           {from: params.SystemAddress, to: payer, expectFailed: false, expectMoved: true},
		"regular sender":          {from: sender, to: payer, expectFailed: true, expectMoved: false},
		"move undone by a revert": {from: sender, to: outer, expectFailed: false, expectMoved: false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			evm, statedb := newEVMWithFrozenAccounts(t)
			statedb.AddBalance(test.from, uint256.NewInt(gasLimit*gasPrice), tracing.BalanceChangeUnspecified)
			statedb.AddBalance(payer, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
			statedb.SetCode(payer, payCode(frozenAccount), tracing.CodeChangeUnspecified)
			statedb.AddBalance(outer, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
			statedb.SetCode(outer, payCode(inner), tracing.CodeChangeUnspecified)
			statedb.SetCode(inner, revertCode(frozenAccount), tracing.CodeChangeUnspecified)
			var outermostReverted bool
			evm.Config.Tracer = &tracing.Hooks{OnExit: func(depth int, _ []byte, _ uint64, _ error, reverted bool) {
				if depth == 0 {
					outermostReverted = reverted
				}
			}}

			result := apply(t, evm, test.from, &test.to, 0, !test.disabled)
			require.Equal(t, test.expectFailed, result.Err != nil)
			require.Equal(t, test.expectFailed, outermostReverted)
			require.Equal(t, test.expectMoved, !statedb.GetBalance(frozenAccount).IsZero())
		})
	}
}

func TestApplyMessage_FrozenMoveUndoesItsAuthorizations(t *testing.T) {
	payer, delegate := common.Address{0x2}, common.Address{0x7}
	tests := map[string]struct {
		accountFreeze bool
		expectVMErr   error
		expectNonce   uint64
		expectCode    []byte
	}{
		"freeze disabled": {accountFreeze: false, expectNonce: 1, expectCode: types.AddressToDelegation(delegate)},
		"freeze enabled":  {accountFreeze: true, expectVMErr: vm.ErrExecutionReverted},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			evm, statedb := newEVMWithFrozenAccounts(t)
			statedb.AddBalance(payer, uint256.NewInt(1), tracing.BalanceChangeUnspecified)
			statedb.SetCode(payer, payCode(frozenAccount), tracing.CodeChangeUnspecified)
			key, err := crypto.GenerateKey()
			require.NoError(t, err)
			auth, err := types.SignSetCode(key, types.SetCodeAuthorization{
				ChainID: *uint256.MustFromBig(params.MergedTestChainConfig.ChainID),
				Address: delegate,
			})
			require.NoError(t, err)

			zero := new(uint256.Int)
			result, err := ApplyMessage(evm, &core.Message{
				From: sender, To: &payer, Value: zero, GasLimit: 1_000_000,
				GasPrice: zero, GasFeeCap: zero, GasTipCap: zero,
				SetCodeAuthorizations: []types.SetCodeAuthorization{auth},
			}, core.NewGasPool(1_000_000), NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: test.accountFreeze}, statedb))
			require.NoError(t, err)
			require.ErrorIs(t, result.Err, test.expectVMErr)

			authority := crypto.PubkeyToAddress(key.PublicKey)
			require.Equal(t, test.expectNonce, statedb.GetNonce(authority))
			require.Equal(t, test.expectCode, statedb.GetCode(authority))
		})
	}
}
