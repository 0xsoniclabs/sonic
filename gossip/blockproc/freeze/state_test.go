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
	"github.com/0xsoniclabs/sonic/gossip/blockproc/proxy"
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

var (
	frozenAccount   = common.Address{0x1}
	unfrozenAccount = common.Address{0x2}
	token           = common.Address{0x70}
	optedOutToken   = common.Address{0x71}

	moveS = frozenAccount.Hex() + " cannot move S"
)

// newState returns a state wrapped for frozen-move tracking in which
// frozenAccount is frozen and both accounts hold 10 wei.
func newState(t *testing.T) (*StateDB, *state.StateDB) {
	inner, err := state.New(types.EmptyRootHash, state.NewDatabaseForTesting())
	require.NoError(t, err)
	inner.SetState(registry.GetAddress(), registry.GetFrozenPositionSlot(frozenAccount), common.Hash{31: 1})
	for _, account := range []common.Address{frozenAccount, unfrozenAccount} {
		inner.SetBalance(account, uint256.NewInt(10), tracing.BalanceChangeUnspecified)
	}
	inner.Finalise(params.Rules{})
	return Wrap(inner, NewUncachedRegistryChecker(opera.Upgrades{AccountFreeze: true}, inner)), inner
}

func TestStateDB_Snapshot_RecordsFrozenMove(t *testing.T) {
	tests := map[string]struct {
		move string
	}{
		"not moved": {""},
		"moved":     {moveS},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			db, _ := newState(t)
			db.frozenMove = test.move
			id := db.Snapshot()
			require.Equal(t, map[int]string{id: test.move}, db.frozenMoveAt)
		})
	}
}

func TestStateDB_RevertToSnapshot_RestoresFrozenMoveAndState(t *testing.T) {
	tests := map[string]struct {
		recorded string
	}{
		"not moved": {""},
		"moved":     {moveS},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			db, inner := newState(t)
			id := db.Snapshot()
			db.frozenMoveAt[id] = test.recorded
			db.frozenMove = "later move"
			inner.AddBalance(frozenAccount, uint256.NewInt(1), tracing.BalanceChangeUnspecified)

			db.RevertToSnapshot(id)
			require.Equal(t, test.recorded, db.frozenMove)
			require.Equal(t, uint256.NewInt(10), inner.GetBalance(frozenAccount))
		})
	}
}

func TestStateDB_CheckCall_RejectsCallsThatMovedFrozenFunds(t *testing.T) {
	tests := map[string]struct {
		before, after string
		want          []byte
	}{
		"no move":              {"", "", nil},
		"move in the call":     {"", moveS, frozenRevertData(moveS)},
		"move before the call": {moveS, moveS, nil},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			db, _ := newState(t)
			db.frozenMove = test.before
			snapshot := db.Snapshot()
			db.frozenMove = test.after
			require.Equal(t, test.want, db.CheckCall(snapshot))
		})
	}
}

func TestStateDB_AddBalance_TracksFrozenMoves(t *testing.T) {
	tests := map[string]struct {
		account    common.Address
		amount     uint64
		earlier    string
		expectMove string
	}{
		"frozen":            {frozenAccount, 1, "", moveS},
		"frozen after move": {frozenAccount, 1, "earlier move", "earlier move"},
		"zero amount":       {frozenAccount, 0, "", ""},
		"unfrozen":          {unfrozenAccount, 1, "", ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			db, inner := newState(t)
			db.frozenMove = test.earlier
			db.AddBalance(test.account, uint256.NewInt(test.amount), tracing.BalanceIncreaseGasReturn)
			require.Equal(t, test.expectMove, db.frozenMove)
			require.Equal(t, uint256.NewInt(10+test.amount), inner.GetBalance(test.account))
		})
	}
}

func TestStateDB_SubBalance_TracksFrozenMoves(t *testing.T) {
	tests := map[string]struct {
		account    common.Address
		amount     uint64
		earlier    string
		expectMove string
	}{
		"frozen":            {frozenAccount, 1, "", moveS},
		"frozen after move": {frozenAccount, 1, "earlier move", "earlier move"},
		"zero amount":       {frozenAccount, 0, "", ""},
		"unfrozen":          {unfrozenAccount, 1, "", ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			db, inner := newState(t)
			db.frozenMove = test.earlier
			db.SubBalance(test.account, uint256.NewInt(test.amount), tracing.BalanceDecreaseGasBuy)
			require.Equal(t, test.expectMove, db.frozenMove)
			require.Equal(t, uint256.NewInt(10-test.amount), inner.GetBalance(test.account))
		})
	}
}

func TestStateDB_EVM_TracksFrozenMoves(t *testing.T) {
	var (
		revert       = program.New().Op(vm.PUSH0, vm.PUSH0, vm.REVERT).Bytes()
		callFrozen   = program.New().Call(nil, frozenAccount, 1, 0, 0, 0, 0).Bytes()
		callUnfrozen = program.New().Call(nil, unfrozenAccount, 1, 0, 0, 0, 0).Bytes()
		create       = program.New().Push(0).Push(0).Push(1).Op(vm.CREATE).Bytes()
		create2      = program.New().Push(0).Push(0).Push(0).Push(1).Op(vm.CREATE2).Bytes()
		payFrozen    = program.New().Selfdestruct(frozenAccount).Bytes()
		payUnfrozen  = program.New().Selfdestruct(unfrozenAccount).Bytes()
		burn         = program.New().Op(vm.ADDRESS, vm.SELFDESTRUCT).Bytes()
		createBurner = program.New().Create2(burn, 0).Bytes()
		newFrozen    = crypto.CreateAddress2(unfrozenAccount, common.Hash{}, crypto.Keccak256(burn))
		logFrozen    = program.New().Push(unfrozenAccount).Push(frozenAccount).Push(transferTopic).Push(0).Push(0).Op(vm.LOG3).Bytes()
	)
	tests := map[string]struct {
		to                       common.Address
		value                    uint64
		frozenCode, unfrozenCode []byte
		err                      error
		expectMove               string
	}{
		"value call to frozen":                 {frozenAccount, 1, nil, nil, nil, moveS},
		"zero-value call to frozen":            {frozenAccount, 0, nil, nil, nil, ""},
		"value call to unfrozen":               {unfrozenAccount, 1, nil, nil, nil, ""},
		"value call to reverting frozen":       {frozenAccount, 1, revert, nil, vm.ErrExecutionReverted, ""},
		"inner value call to frozen":           {unfrozenAccount, 0, nil, callFrozen, nil, moveS},
		"inner value call to reverting frozen": {unfrozenAccount, 0, revert, callFrozen, nil, ""},
		"frozen calls with value":              {frozenAccount, 0, callUnfrozen, nil, nil, moveS},
		"frozen calls itself with value":       {frozenAccount, 0, callFrozen, nil, nil, moveS},
		"frozen creates with value":            {frozenAccount, 0, create, nil, nil, moveS},
		"frozen creates2 with value":           {frozenAccount, 0, create2, nil, nil, moveS},
		"frozen selfdestructs":                 {frozenAccount, 0, payUnfrozen, nil, nil, moveS},
		"frozen selfdestructs to itself":       {frozenAccount, 0, payFrozen, nil, nil, ""},
		"new frozen contract burns balance":    {unfrozenAccount, 0, nil, createBurner, nil, newFrozen.Hex() + " cannot move S"},
		"selfdestruct pays frozen":             {unfrozenAccount, 0, nil, payFrozen, nil, moveS},
		"token log names frozen":               {unfrozenAccount, 0, nil, logFrozen, nil, frozenAccount.Hex() + " cannot move token " + unfrozenAccount.Hex()},
		"reverted token log names frozen":      {unfrozenAccount, 0, nil, slices.Concat(logFrozen, revert), vm.ErrExecutionReverted, ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			db, inner := newState(t)
			caller := common.Address{0x3}
			inner.SetBalance(caller, uint256.NewInt(10), tracing.BalanceChangeUnspecified)
			inner.SetState(registry.GetAddress(), registry.GetFrozenPositionSlot(newFrozen), common.Hash{31: 1})
			inner.Finalise(params.Rules{})
			inner.SetBalance(newFrozen, uint256.NewInt(10), tracing.BalanceChangeUnspecified)
			inner.SetCode(frozenAccount, test.frozenCode, tracing.CodeChangeUnspecified)
			inner.SetCode(unfrozenAccount, test.unfrozenCode, tracing.CodeChangeUnspecified)
			evm := vm.NewEVM(vm.BlockContext{
				CanTransfer: core.CanTransfer, Transfer: core.Transfer,
				BlockNumber: big.NewInt(0), BaseFee: big.NewInt(0), Random: &common.Hash{},
			}, db, params.MergedTestChainConfig, vm.Config{})

			_, _, err := evm.Call(caller, test.to, nil, vm.NewGasBudget(100_000, 0), uint256.NewInt(test.value))
			require.ErrorIs(t, err, test.err)
			require.Equal(t, test.expectMove, db.frozenMove)
		})
	}
}

func TestStateDB_EVM_TracksFrozenProxiesButNotTheirImplementations(t *testing.T) {
	var (
		caller         = common.Address{0x3}
		proxyAccount   = common.Address{0x4}
		implementation = common.Address{0x5}
	)
	moveProxy := proxyAccount.Hex() + " cannot move S"
	freezes := map[string]struct {
		proxyFrozen, implementationFrozen bool
		expectMove                        string
	}{
		"neither frozen":        {false, false, ""},
		"proxy frozen":          {true, false, moveProxy},
		"implementation frozen": {false, true, ""},
		"both frozen":           {true, true, moveProxy},
	}
	calls := map[string]struct {
		value uint64
		code  []byte
	}{
		"value call":                   {1, nil},
		"implementation pays caller":   {0, program.New().Call(nil, caller, 1, 0, 0, 0, 0).Bytes()},
		"implementation selfdestructs": {0, program.New().Selfdestruct(caller).Bytes()},
	}
	for freezeName, freeze := range freezes {
		t.Run(freezeName, func(t *testing.T) {
			for callName, call := range calls {
				t.Run(callName, func(t *testing.T) {
					db, inner := newState(t)
					if freeze.proxyFrozen {
						inner.SetState(registry.GetAddress(), registry.GetFrozenPositionSlot(proxyAccount), common.Hash{31: 1})
					}
					if freeze.implementationFrozen {
						inner.SetState(registry.GetAddress(), registry.GetFrozenPositionSlot(implementation), common.Hash{31: 1})
					}
					inner.Finalise(params.Rules{})
					inner.SetBalance(caller, uint256.NewInt(10), tracing.BalanceChangeUnspecified)
					inner.SetBalance(proxyAccount, uint256.NewInt(10), tracing.BalanceChangeUnspecified)
					inner.SetCode(proxyAccount, proxy.GetCode(), tracing.CodeChangeUnspecified)
					inner.SetState(proxyAccount, proxy.GetSlotForImplementation(), common.BytesToHash(implementation.Bytes()))
					inner.SetCode(implementation, call.code, tracing.CodeChangeUnspecified)
					evm := vm.NewEVM(vm.BlockContext{
						CanTransfer: core.CanTransfer, Transfer: core.Transfer,
						BlockNumber: big.NewInt(0), BaseFee: big.NewInt(0), Random: &common.Hash{},
					}, db, params.MergedTestChainConfig, vm.Config{})

					_, _, err := evm.Call(caller, proxyAccount, nil, vm.NewGasBudget(100_000, 0), uint256.NewInt(call.value))
					require.NoError(t, err)
					require.Equal(t, freeze.expectMove, db.frozenMove)
				})
			}
		})
	}
}

func TestStateDB_AddLog_TracksFrozenTokenMoves(t *testing.T) {
	topic := func(a common.Address) common.Hash { return common.BytesToHash(a.Bytes()) }
	tests := map[string]struct {
		from       common.Address
		earlier    string
		expectMove string
	}{
		"transfer from frozen":            {frozenAccount, "", frozenAccount.Hex() + " cannot move token " + token.Hex()},
		"transfer from frozen after move": {frozenAccount, "earlier move", "earlier move"},
		"transfer from unfrozen":          {unfrozenAccount, "", ""},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			db, inner := newState(t)
			db.frozenMove = test.earlier
			log := &types.Log{Address: token, Topics: []common.Hash{transferTopic, topic(test.from), topic(unfrozenAccount)}}

			db.AddLog(log)
			require.Equal(t, test.expectMove, db.frozenMove)
			require.Equal(t, []*types.Log{log}, inner.Logs())
		})
	}
}

func TestFrozenTokenMove_DescribesTokenEventsNamingFrozenAccounts(t *testing.T) {
	db, inner := newState(t)
	otherFrozen := common.Address{0x3}
	inner.SetState(registry.GetAddress(), registry.GetOptedOutPositionSlot(optedOutToken), common.Hash{31: 1})
	inner.SetState(registry.GetAddress(), registry.GetFrozenPositionSlot(otherFrozen), common.Hash{31: 1})
	inner.Finalise(params.Rules{})
	topic := func(a common.Address) common.Hash { return common.BytesToHash(a.Bytes()) }
	moveToken := frozenAccount.Hex() + " cannot move token " + token.Hex()

	tests := map[string]struct {
		log        types.Log
		expectMove string
	}{
		"transfer from frozen": {
			types.Log{Address: token, Topics: []common.Hash{transferTopic, topic(frozenAccount), topic(unfrozenAccount)}},
			moveToken,
		},
		"transfer to frozen": {
			types.Log{Address: token, Topics: []common.Hash{transferTopic, topic(unfrozenAccount), topic(frozenAccount)}},
			moveToken,
		},
		"transfer from frozen to frozen": {
			types.Log{Address: token, Topics: []common.Hash{transferTopic, topic(frozenAccount), topic(otherFrozen)}},
			moveToken,
		},
		"transfer between others": {
			types.Log{Address: token, Topics: []common.Hash{transferTopic, topic(unfrozenAccount), topic(unfrozenAccount)}},
			"",
		},
		"erc-721 transfer from frozen": {
			types.Log{Address: token, Topics: []common.Hash{transferTopic, topic(frozenAccount), topic(unfrozenAccount), {}}},
			moveToken,
		},
		"erc-721 transfer to frozen": {
			types.Log{Address: token, Topics: []common.Hash{transferTopic, topic(unfrozenAccount), topic(frozenAccount), {}}},
			moveToken,
		},
		"erc-721 token id is no address": {
			types.Log{Address: token, Topics: []common.Hash{transferTopic, topic(unfrozenAccount), topic(unfrozenAccount), topic(frozenAccount)}},
			"",
		},
		"erc-1155 transfer by frozen operator": {
			types.Log{Address: token, Topics: []common.Hash{transferSingleTopic, topic(frozenAccount), topic(unfrozenAccount), topic(unfrozenAccount)}},
			"",
		},
		"erc-1155 transfer from frozen": {
			types.Log{Address: token, Topics: []common.Hash{transferSingleTopic, topic(unfrozenAccount), topic(frozenAccount), topic(unfrozenAccount)}},
			moveToken,
		},
		"erc-1155 batch transfer to frozen": {
			types.Log{Address: token, Topics: []common.Hash{transferBatchTopic, topic(unfrozenAccount), topic(unfrozenAccount), topic(frozenAccount)}},
			moveToken,
		},
		"erc-1155 transfer between others": {
			types.Log{Address: token, Topics: []common.Hash{transferSingleTopic, topic(unfrozenAccount), topic(unfrozenAccount), topic(unfrozenAccount)}},
			"",
		},
		"erc-6909 transfer from frozen": {
			types.Log{Address: token, Topics: []common.Hash{erc6909TransferTopic, topic(frozenAccount), topic(unfrozenAccount), {}}},
			moveToken,
		},
		"erc-6909 transfer to frozen": {
			types.Log{Address: token, Topics: []common.Hash{erc6909TransferTopic, topic(unfrozenAccount), topic(frozenAccount), {}}},
			moveToken,
		},
		"erc-6909 token id is no address": {
			types.Log{Address: token, Topics: []common.Hash{erc6909TransferTopic, topic(unfrozenAccount), topic(unfrozenAccount), topic(frozenAccount)}},
			"",
		},
		"erc-6909 transfer without token id": {
			types.Log{Address: token, Topics: []common.Hash{erc6909TransferTopic, topic(frozenAccount), topic(unfrozenAccount)}},
			"",
		},
		"opted-out token": {
			types.Log{Address: optedOutToken, Topics: []common.Hash{transferTopic, topic(frozenAccount), topic(unfrozenAccount)}},
			"",
		},
		"other event": {
			types.Log{Address: token, Topics: []common.Hash{{0x1}, topic(frozenAccount), topic(unfrozenAccount)}},
			"",
		},
		"no topics": {
			types.Log{Address: token},
			"",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.expectMove, frozenTokenMove(db.checker, &test.log))
		})
	}
}
