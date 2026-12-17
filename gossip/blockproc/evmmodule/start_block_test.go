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
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
)

func TestEVMModule_StartBlock_MakesOneSystemCallPerBlock(t *testing.T) {
	tests := map[string]*params.ChainConfig{
		"before Prague": {},
		"with Prague":   {LondonBlock: big.NewInt(0), PragueTime: new(uint64)},
	}

	for name, evmCfg := range tests {
		t.Run(name, func(t *testing.T) {
			any := gomock.Any()
			stateDb := state.NewMockStateDB(gomock.NewController(t))
			stateDb.EXPECT().BeginBlock(any)
			if evmCfg.PragueTime != nil {
				expectParentHashSystemCall(stateDb, nil)
			}

			processor := New().StartBlock(0, 0, 0, stateDb, nil, nil, opera.Rules{}, evmCfg, common.Hash{}, nil)
			processor.Execute(nil, 0, 0)
			processor.Execute(nil, 0, 0)
		})
	}
}

func TestEVMModule_StartBlock_UsesGivenInterpreterFactoryForSystemCall(t *testing.T) {
	stateDb := state.NewMockStateDB(gomock.NewController(t))
	stateDb.EXPECT().BeginBlock(gomock.Any())
	stateDb.EXPECT().GetCodeHash(gomock.Any()).AnyTimes()
	stateDb.EXPECT().RevertToSnapshot(gomock.Any()).AnyTimes()
	expectParentHashSystemCall(stateDb, params.HistoryStorageCode)

	used := false
	module := NewForReplay(func(evm *vm.EVM) vm.Interpreter {
		used = true
		return vm.NewEvmInterpreter(evm)
	})
	stateDb.EXPECT().GetStateAndCommittedState(gomock.Any(), gomock.Any()).AnyTimes()
	stateDb.EXPECT().SlotInAccessList(gomock.Any(), gomock.Any()).AnyTimes()
	stateDb.EXPECT().AddSlotToAccessList(gomock.Any(), gomock.Any()).AnyTimes()
	stateDb.EXPECT().SetState(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	evmCfg := &params.ChainConfig{LondonBlock: big.NewInt(0), PragueTime: new(uint64)}
	module.StartBlock(0, 0, 0, stateDb, nil, nil, opera.Rules{}, evmCfg, common.Hash{}, nil)
	require.True(t, used)
}

func expectParentHashSystemCall(stateDb *state.MockStateDB, code []byte) {
	any := gomock.Any()
	gomock.InOrder(
		stateDb.EXPECT().AddAddressToAccessList(params.HistoryStorageAddress),
		stateDb.EXPECT().Snapshot(),
		stateDb.EXPECT().Exist(params.HistoryStorageAddress).Return(true),
		stateDb.EXPECT().GetCode(any).Return(code).AnyTimes(),
		stateDb.EXPECT().Finalise(any),
		stateDb.EXPECT().EndTransaction(),
	)
}
