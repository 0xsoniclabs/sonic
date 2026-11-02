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
	"fmt"
	"math"
	"math/big"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	carmen_state "github.com/0xsoniclabs/carmen/go/state"
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/common"
	tracing "github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	uint256 "github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

//go:generate go tool mockgen -source=evm_test.go -destination=evm_test_mock.go -package=evmmodule

func TestEvm_IgnoresGasPriceOfInternalTransactions(t *testing.T) {
	ctrl := gomock.NewController(t)
	stateDb := state.NewMockStateDB(ctrl)

	zero := uint256.NewInt(0)
	zeroAddress := common.Address{}
	targetAddress := common.Address{0x01}
	any := gomock.Any()

	stateDb.EXPECT().BeginBlock(any)
	stateDb.EXPECT().SetTxContext(any, any, any)
	stateDb.EXPECT().GetBalance(zeroAddress).Return(zero)
	stateDb.EXPECT().SubBalance(zeroAddress, zero, tracing.BalanceDecreaseGasBuy)
	stateDb.EXPECT().Prepare(any, any, any, any, any, any).AnyTimes()
	stateDb.EXPECT().GetNonce(zeroAddress).Return(uint64(14))
	stateDb.EXPECT().SetNonce(zeroAddress, uint64(15), any)
	stateDb.EXPECT().Snapshot().Return(1)
	stateDb.EXPECT().Exist(targetAddress).Return(true)
	stateDb.EXPECT().SubBalance(zeroAddress, zero, tracing.BalanceChangeTransfer)
	stateDb.EXPECT().AddBalance(targetAddress, zero, tracing.BalanceChangeTransfer)
	stateDb.EXPECT().GetCode(targetAddress).MinTimes(1)
	stateDb.EXPECT().GetRefund().AnyTimes().Return(uint64(0))
	stateDb.EXPECT().AddBalance(zeroAddress, zero, tracing.BalanceIncreaseGasReturn)
	stateDb.EXPECT().GetLogs(any, any)
	stateDb.EXPECT().EndTransaction(gomock.Any())
	stateDb.EXPECT().TxIndex()

	evmModule := New()
	processor := evmModule.Start(
		0,
		0,
		0,
		stateDb,
		nil,
		nil,
		opera.Rules{
			Economy: opera.EconomyRules{
				MinGasPrice: big.NewInt(12), // > than 0 offered by the internal transactions
			},
			Upgrades: opera.Upgrades{
				London: true,
			},
			Blocks: opera.BlocksRules{
				MaxBlockGas: 1e12,
			},
		},
		&params.ChainConfig{
			ChainID:     big.NewInt(1),
			LondonBlock: big.NewInt(0),
		},
		common.Hash{},
		nil,
	)

	// This inner transaction has a gas price of 0, which is less than the MinGasPrice
	// on the chain. However, since it is an internal transaction, the lower gas price
	// boundary should be ignored.
	nonce := uint64(15)
	inner := types.NewTransaction(nonce, targetAddress, common.Big0, 1e10, common.Big0, nil)

	summary := processor.Execute([]*types.Transaction{inner}, math.MaxUint64, math.MaxUint64)
	processed := summary.ProcessedTransactions

	if len(processed) != 1 {
		t.Fatalf("Expected 1 processed transaction, got %d", len(processed))
	}
	if processed[0].Receipt == nil {
		t.Fatalf("Transaction was skipped")
	}
	if want, got := types.ReceiptStatusSuccessful, processed[0].Receipt.Status; want != got {
		t.Errorf("Expected status %v, got %v", want, got)
	}
}

func TestEVMModule_New_And_NewForReplay_ConfigureReplayFlag(t *testing.T) {
	require.False(t, New().forReplay)
	require.True(t, NewForReplay(nil).forReplay)
}

func TestEVMModule_Start_HandsReplayModeAndInterpreterFactoryToProcessor(t *testing.T) {
	interpreterFactory := func(*vm.EVM) vm.Interpreter { return nil }
	tests := map[string]struct {
		module                 *EVMModule
		wantForReplay          bool
		wantInterpreterFactory bool
	}{
		"head-state module":                      {module: New(), wantForReplay: false},
		"replay module":                          {module: NewForReplay(nil), wantForReplay: true},
		"replay module with interpreter factory": {module: NewForReplay(interpreterFactory), wantForReplay: true, wantInterpreterFactory: true},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			stateDb := state.NewMockStateDB(gomock.NewController(t))
			stateDb.EXPECT().BeginBlock(uint64(0))

			processor := test.module.Start(0, 0, 0, stateDb, nil, nil, opera.Rules{}, nil, common.Hash{}, nil).(*OperaEVMProcessor)
			require.Equal(t, test.wantForReplay, processor.forReplay)
			require.Equal(t, test.wantInterpreterFactory, processor.overrideInterpreter != nil)
		})
	}
}

func TestEVMModule_Start_GatesFreezeCheckerOnAccountFreeze(t *testing.T) {
	tests := map[string]struct {
		accountFreeze bool
	}{
		"disabled": {accountFreeze: false},
		"enabled":  {accountFreeze: true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			stateDb := state.NewMockStateDB(gomock.NewController(t))
			stateDb.EXPECT().BeginBlock(gomock.Any())
			rules := opera.Rules{Upgrades: opera.Upgrades{GasSubsidies: true, AccountFreeze: test.accountFreeze}}
			processor := New().Start(0, 0, 0, stateDb, nil, nil, rules, &params.ChainConfig{}, common.Hash{}, nil).(*OperaEVMProcessor)
			require.Equal(t, test.accountFreeze, processor.freezeChecker.IsEnabled())
		})
	}
}

func TestEVMModule_Start_SetsTheBlocksUpgradesOnTheFreezeChecker(t *testing.T) {
	stateDb := state.NewMockStateDB(gomock.NewController(t))
	stateDb.EXPECT().BeginBlock(gomock.Any())
	module := New()
	module.freezeChecker.SetUpgrades(opera.Upgrades{Brio: true})
	rules := opera.Rules{Upgrades: opera.Upgrades{GasSubsidies: true, AccountFreeze: true}}

	module.Start(0, 0, 0, stateDb, nil, nil, rules, &params.ChainConfig{}, common.Hash{}, nil)

	want := new(freeze.CachedRegistryChecker)
	want.SetUpgrades(rules.Upgrades)
	require.Equal(t, want, &module.freezeChecker)
}

func TestEVMModule_Start_KeepsTheFreezeSetsLoadedAcrossBlocks(t *testing.T) {
	stateDb := state.NewMockStateDB(gomock.NewController(t))
	stateDb.EXPECT().BeginBlock(gomock.Any()).Times(2)
	// each block's transaction reads the revision once, the sets are loaded
	// only once and checks read nothing
	stateDb.EXPECT().GetStateAndCommittedState(registry.GetAddress(), registry.GetRevisionSlot()).Times(2)
	stateDb.EXPECT().GetStateAndCommittedState(registry.GetAddress(), registry.GetFrozenListLengthSlot())
	stateDb.EXPECT().GetStateAndCommittedState(registry.GetAddress(), registry.GetOptedOutListLengthSlot())

	module := New()
	rules := opera.Rules{Upgrades: opera.Upgrades{AccountFreeze: true}}
	for range 2 {
		processor := module.Start(0, 0, 0, stateDb, nil, nil, rules, &params.ChainConfig{}, common.Hash{}, nil).(*OperaEVMProcessor)
		processor.freezeChecker.Load(stateDb)
		for range 3 {
			require.False(t, processor.freezeChecker.IsFrozen(common.Address{0xa}))
		}
	}
}

func TestOperaEVMProcessor_Execute_SelectsStateProcessorByReplayMode(t *testing.T) {
	evmCfg := &params.ChainConfig{}
	upgrades := opera.Upgrades{Brio: true}

	tests := map[string]struct {
		forReplay bool
		expect    func(*Mock_stateProcessorFactory, evmcore.DummyChain, evmcore.BlockExecutionMetrics, _stateProcessor)
	}{
		"head state": {
			forReplay: false,
			expect: func(factory *Mock_stateProcessorFactory, reader evmcore.DummyChain, metrics evmcore.BlockExecutionMetrics, processor _stateProcessor) {
				factory.EXPECT().NewStateProcessorForHeadState(evmCfg, reader, upgrades, metrics).Return(processor)
			},
		},
		"replay": {
			forReplay: true,
			expect: func(factory *Mock_stateProcessorFactory, reader evmcore.DummyChain, _ evmcore.BlockExecutionMetrics, processor _stateProcessor) {
				factory.EXPECT().NewStateProcessorForReplay(evmCfg, reader, upgrades).Return(processor)
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			factory := NewMock_stateProcessorFactory(ctrl)
			stateProcessor := NewMock_stateProcessor(ctrl)
			reader := evmcore.NewMockDummyChain(ctrl)
			metrics := evmcore.NewMockBlockExecutionMetrics(ctrl)

			test.expect(factory, reader, metrics, stateProcessor)
			any := gomock.Any()
			stateProcessor.EXPECT().Process(any, any, any, any, any, any, any, any, any)

			processor := &OperaEVMProcessor{
				reader:           reader,
				rules:            opera.Rules{Upgrades: upgrades},
				evmCfg:           evmCfg,
				processorFactory: factory,
				metrics:          metrics,
				forReplay:        test.forReplay,
			}
			processor.Execute(nil, 0, 0)
		})
	}
}

func TestOperaEVMProcessor_Execute_UsesGivenInterpreterFactoryOrDefault(t *testing.T) {
	given := func(*vm.EVM) vm.Interpreter { return nil }
	tests := map[string]struct {
		interpreterFactory vm.InterpreterFactory
		want               vm.InterpreterFactory
	}{
		"given interpreter factory": {interpreterFactory: given, want: given},
		"no interpreter factory":    {interpreterFactory: nil, want: opera.GetVmConfig(opera.Rules{}).Interpreter},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			factory := NewMock_stateProcessorFactory(ctrl)
			stateProcessor := NewMock_stateProcessor(ctrl)
			any := gomock.Any()
			sameFactory := gomock.Cond(func(cfg vm.Config) bool {
				return reflect.ValueOf(test.want).Pointer() == reflect.ValueOf(cfg.Interpreter).Pointer()
			})
			factory.EXPECT().NewStateProcessorForReplay(any, any, any).Return(stateProcessor)
			stateProcessor.EXPECT().Process(any, any, any, sameFactory, any, any, any, any, any)

			processor := &OperaEVMProcessor{processorFactory: factory, forReplay: true, overrideInterpreter: test.interpreterFactory}
			processor.Execute(nil, 0, 0)
		})
	}
}

func TestOperaEVMProcessor_Execute_ProducesContinuousTxIndexesInReceipts(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	stateDb := state.NewMockStateDB(ctrl)
	logConsumer := NewMock_onNewLog(ctrl)

	any := gomock.Any()
	stateDb.EXPECT().BeginBlock(any).AnyTimes()
	stateDb.EXPECT().GetNonce(any).AnyTimes().Return(uint64(0))
	stateDb.EXPECT().GetCode(any).AnyTimes().Return(nil)
	stateDb.EXPECT().GetBalance(any).AnyTimes().Return(uint256.NewInt(1e18))
	stateDb.EXPECT().SubBalance(any, any, any).AnyTimes()
	stateDb.EXPECT().Prepare(any, any, any, any, any, any).AnyTimes()
	stateDb.EXPECT().SetNonce(any, any, any).AnyTimes()
	stateDb.EXPECT().Snapshot().AnyTimes().Return(1)
	stateDb.EXPECT().Exist(any).AnyTimes().Return(true)
	stateDb.EXPECT().AddBalance(any, any, any).AnyTimes()
	stateDb.EXPECT().GetRefund().AnyTimes().Return(uint64(0))
	stateDb.EXPECT().EndTransaction(gomock.Any()).AnyTimes()

	// track the Tx index set in the state db
	currentTxIndex := 0
	stateDb.EXPECT().SetTxContext(any, any, any).AnyTimes().Do(
		func(_ common.Hash, txIndex int, _ uint32) {
			currentTxIndex = txIndex
		},
	)
	stateDb.EXPECT().TxIndex().AnyTimes().DoAndReturn(
		func() int {
			return currentTxIndex
		},
	)
	stateDb.EXPECT().GetLogs(any, any).AnyTimes().Return([]*types.Log{{}})

	// Logs should be reported in consecutive order, one per transaction.
	const N = 5
	logConsumer.EXPECT().OnNewLog(gomock.Any()).Times(N * 3)

	evmModule := New()
	processor := evmModule.Start(
		0, 0, 0, stateDb, nil, logConsumer.OnNewLog,
		opera.Rules{}, &params.ChainConfig{}, common.Hash{}, nil,
	)

	key, err := crypto.GenerateKey()
	require.NoError(err)

	signer := types.LatestSignerForChainID(nil)
	tx := types.MustSignNewTx(key, signer, &types.LegacyTx{
		To: &common.Address{}, Nonce: 0, Gas: 21_0000,
	})

	// Make sure that the transaction index in the receipts is continuous
	// across multiple Execute calls, even when some calls have multiple
	// transactions and some have just one.
	txIndex := uint(0)
	for range N {
		summary := processor.Execute([]*types.Transaction{tx, tx}, math.MaxUint64, math.MaxUint64)
		processed := summary.ProcessedTransactions
		require.Len(processed, 2)
		require.NotNil(processed[0].Receipt)
		require.NotNil(processed[1].Receipt)
		require.Equal(txIndex, processed[0].Receipt.TransactionIndex)
		txIndex++
		require.Equal(txIndex, processed[1].Receipt.TransactionIndex)
		txIndex++

		summary = processor.Execute([]*types.Transaction{tx}, math.MaxUint64, math.MaxUint64)
		processed = summary.ProcessedTransactions
		require.Len(processed, 1)
		require.NotNil(processed[0].Receipt)
		require.Equal(txIndex, processed[0].Receipt.TransactionIndex)
		txIndex++
	}
}

func TestOperaEVMProcessor_Execute_StateProcessorIntroducesTransactions_ProducesContinuousTxIndexes(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	factory := NewMock_stateProcessorFactory(ctrl)
	stateProcessor := NewMock_stateProcessor(ctrl)

	any := gomock.Any()
	factory.EXPECT().NewStateProcessorForHeadState(any, any, any, any).Return(stateProcessor).AnyTimes()

	summary1 := evmcore.ProcessSummary{
		ProcessedTransactions: []evmcore.ProcessedTransaction{
			{Receipt: &types.Receipt{TransactionIndex: 0}},
			{Receipt: &types.Receipt{TransactionIndex: 1}},
			{Receipt: &types.Receipt{TransactionIndex: 2}},
			{Receipt: &types.Receipt{TransactionIndex: 3}},
			{Receipt: &types.Receipt{TransactionIndex: 4}},
		},
	}

	summary2 := evmcore.ProcessSummary{
		ProcessedTransactions: []evmcore.ProcessedTransaction{
			{Receipt: &types.Receipt{TransactionIndex: 5}},
			{Receipt: &types.Receipt{TransactionIndex: 6}},
			{Receipt: &types.Receipt{TransactionIndex: 7}},
		},
	}

	stateProcessor.EXPECT().Process(
		any, any, any, any, any, any, 0, any, any,
	).Return(summary1)

	stateProcessor.EXPECT().Process(
		any, any, any, any, any, any, 5, any, any,
	).Return(summary2)

	processor := &OperaEVMProcessor{
		processorFactory: factory,
	}

	tx := types.NewTx(&types.LegacyTx{
		To: &common.Address{}, Nonce: 0, Gas: 21_0000,
	})

	// The first patch should index transactions as they are executed.
	result := processor.Execute([]*types.Transaction{tx}, math.MaxUint64, math.MaxUint64)
	require.Equal(summary1, result)
	for i, p := range result.ProcessedTransactions {
		require.Equal(uint(i), p.Receipt.TransactionIndex)
	}

	// the next batch should be offset by the first patch
	result = processor.Execute([]*types.Transaction{tx}, math.MaxUint64, math.MaxUint64)
	require.Equal(summary2, result)
	for i, p := range result.ProcessedTransactions {
		require.Equal(uint(i+len(summary1.ProcessedTransactions)), p.Receipt.TransactionIndex)
	}
}

func TestOperaEVMProcessor_Execute_StateProcessorProducesTransactionsAndBundles_ReturnsFullProcessSummary(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	factory := NewMock_stateProcessorFactory(ctrl)
	stateProcessor := NewMock_stateProcessor(ctrl)

	any := gomock.Any()
	factory.EXPECT().NewStateProcessorForHeadState(any, any, any, any).Return(stateProcessor).AnyTimes()

	summary := evmcore.ProcessSummary{
		ProcessedTransactions: []evmcore.ProcessedTransaction{
			{Receipt: &types.Receipt{GasUsed: 1}},
			{Receipt: &types.Receipt{GasUsed: 2}},
		},
	}

	stateProcessor.EXPECT().Process(any, any, any, any, any, any, any, any, any).Return(summary)
	processor := &OperaEVMProcessor{
		processorFactory: factory,
	}

	tx := types.NewTx(&types.LegacyTx{})

	// The result of the processor should be returned without modifications.
	result := processor.Execute([]*types.Transaction{tx}, math.MaxUint64, math.MaxUint64)
	require.Equal(summary, result)
}

func TestOperaEVMProcessor_GasUsed_IsReceiptSumBeforeCantoAndBlockGasFromCantoOn(t *testing.T) {
	tests := map[string]struct {
		upgrades opera.Upgrades
		want     uint64
	}{
		"Brio": {
			upgrades: opera.GetBrioUpgrades(),
			want:     100 + 50,
		},
		"Canto": {
			upgrades: opera.GetCantoUpgrades(),
			want:     max(150+30, 40+200),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			factory := NewMock_stateProcessorFactory(ctrl)
			stateProcessor := NewMock_stateProcessor(ctrl)

			any := gomock.Any()
			factory.EXPECT().NewStateProcessorForHeadState(any, any, any, any).Return(stateProcessor).AnyTimes()
			reportGas := func(receiptGas uint64, blockGas evmcore.BlockGas) func(
				*evmcore.EvmBlock, state.StateDB, freeze.Checker, vm.Config, uint64, *uint64, int, func(*core_types.Log), uint64,
			) evmcore.ProcessSummary {
				return func(_ *evmcore.EvmBlock, _ state.StateDB, _ freeze.Checker, _ vm.Config, _ uint64, gasUsed *uint64, _ int, _ func(*core_types.Log), _ uint64) evmcore.ProcessSummary {
					*gasUsed += receiptGas
					return evmcore.ProcessSummary{BlockGas: blockGas}
				}
			}
			gomock.InOrder(
				stateProcessor.EXPECT().Process(any, any, any, any, any, any, any, any, any).
					DoAndReturn(reportGas(100, evmcore.BlockGas{Execution: 150, State: 40})),
				stateProcessor.EXPECT().Process(any, any, any, any, any, any, any, any, any).
					DoAndReturn(reportGas(50, evmcore.BlockGas{Execution: 30, State: 200})),
			)

			processor := &OperaEVMProcessor{
				rules:            opera.Rules{Upgrades: test.upgrades},
				processorFactory: factory,
			}
			processor.Execute(nil, math.MaxUint64, math.MaxUint64)
			processor.Execute(nil, math.MaxUint64, math.MaxUint64)

			require.Equal(t, test.want, processor.evmBlockWith(nil).GasUsed)
		})
	}
}

func TestOperaEVMProcessor_Execute_UsesNumberOfAcceptedTransactionsAsTransactionIndexOffsetInProcessorCall(t *testing.T) {
	tests := map[string][]evmcore.ProcessedTransaction{
		"nil":   nil,
		"empty": {},
		"one with receipt": {
			{Transaction: &types.Transaction{}, Receipt: &types.Receipt{}},
		},
		"one without receipt": {
			{Transaction: &types.Transaction{}},
		},
		"mix with and without receipts": {
			{Transaction: &types.Transaction{}, Receipt: &types.Receipt{}},
			{Transaction: &types.Transaction{}},
			{Transaction: &types.Transaction{}},
			{Transaction: &types.Transaction{}, Receipt: &types.Receipt{}},
		},
	}

	for name, processedTransactions := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			factory := NewMock_stateProcessorFactory(ctrl)
			stateProcessor := NewMock_stateProcessor(ctrl)

			any := gomock.Any()
			factory.EXPECT().NewStateProcessorForHeadState(any, any, any, any).Return(stateProcessor)

			numPreAccepted := 0
			for _, cur := range processedTransactions {
				if cur.Receipt != nil {
					numPreAccepted++
				}
			}

			stateProcessor.EXPECT().
				Process(any, any, any, any, any, any, numPreAccepted, any, any).
				Return(evmcore.ProcessSummary{
					ProcessedTransactions: []evmcore.ProcessedTransaction{
						{Receipt: &types.Receipt{TransactionIndex: uint(numPreAccepted)}},
						{Receipt: &types.Receipt{TransactionIndex: uint(numPreAccepted) + 1}},
					},
				})

			processor := &OperaEVMProcessor{
				processorFactory: factory,
				processedTxs:     processedTransactions,
			}

			summary := processor.Execute(nil, 0, 0)

			require.Len(t, summary.ProcessedTransactions, 2)
			for i, cur := range summary.ProcessedTransactions {
				got := cur.Receipt.TransactionIndex
				want := numPreAccepted + i
				require.EqualValues(t, want, got)
			}
		})
	}
}

func TestOperaEVMProcessor_Execute_UsesNumberOfTransactionsWithReceiptsAsTransactionOffsetInEvmProcessor(t *testing.T) {
	tests := map[string][]evmcore.ProcessedTransaction{
		"nil":   nil,
		"empty": {},
		"one with receipt": {
			{Transaction: &types.Transaction{}, Receipt: &types.Receipt{}},
		},
		"one without receipt": {
			{Transaction: &types.Transaction{}},
		},
		"mix with and without receipts": {
			{Transaction: &types.Transaction{}, Receipt: &types.Receipt{}},
			{Transaction: &types.Transaction{}},
			{Transaction: &types.Transaction{}},
			{Transaction: &types.Transaction{}, Receipt: &types.Receipt{}},
		},
	}

	for name, processedTransactions := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			factory := NewMock_stateProcessorFactory(ctrl)
			stateProcessor := NewMock_stateProcessor(ctrl)

			any := gomock.Any()
			factory.EXPECT().NewStateProcessorForHeadState(any, any, any, any).Return(stateProcessor)

			wantedOffset := 0
			for _, cur := range processedTransactions {
				if cur.Receipt != nil {
					wantedOffset++
				}
			}
			stateProcessor.EXPECT().Process(any, any, any, any, any, any, wantedOffset, any, any)

			processor := &OperaEVMProcessor{
				processorFactory: factory,
				processedTxs:     processedTransactions,
			}

			processor.Execute(nil, 0, 0)
		})
	}
}

func TestOperaEVMProcessor_Execute_ForwardsGasLimitRegardlessOfGasUsedInBlock(t *testing.T) {
	ctrl := gomock.NewController(t)
	factory := NewMock_stateProcessorFactory(ctrl)
	stateProcessor := NewMock_stateProcessor(ctrl)

	any := gomock.Any()
	factory.EXPECT().NewStateProcessorForHeadState(any, any, any, any).Return(stateProcessor)
	stateProcessor.EXPECT().Process(any, any, any, any, uint64(30_000), any, any, any, any)

	processor := &OperaEVMProcessor{
		processorFactory: factory,
		gasUsed:          21_000,
	}

	processor.Execute(nil, 30_000, math.MaxUint64)
}

func TestOperaEVMProcessor_Execute_ForwardsMetricsFromStartToStateProcessor(t *testing.T) {
	ctrl := gomock.NewController(t)
	stateDb := state.NewMockStateDB(ctrl)
	metrics := evmcore.NewMockBlockExecutionMetrics(ctrl)
	factory := NewMock_stateProcessorFactory(ctrl)
	stateProcessor := NewMock_stateProcessor(ctrl)

	any := gomock.Any()
	stateDb.EXPECT().BeginBlock(any)
	factory.EXPECT().NewStateProcessorForHeadState(any, any, any, metrics).Return(stateProcessor)
	stateProcessor.EXPECT().Process(any, any, any, any, any, any, any, any, any)

	processor := New().Start(
		0, 0, 0,
		stateDb, nil, nil, opera.Rules{}, &params.ChainConfig{}, common.Hash{},
		metrics,
	).(*OperaEVMProcessor)
	processor.processorFactory = factory

	processor.Execute(nil, 0, 0)
}

func TestOperaEVMProcessor_Execute_ForwardsOneFreezeCheckerOfStartToAllCalls(t *testing.T) {
	ctrl := gomock.NewController(t)
	stateDb := state.NewMockStateDB(ctrl)
	factory := NewMock_stateProcessorFactory(ctrl)
	stateProcessor := NewMock_stateProcessor(ctrl)

	any := gomock.Any()
	stateDb.EXPECT().BeginBlock(any)
	processor := New().Start(0, 0, 0, stateDb, nil, nil, opera.Rules{}, &params.ChainConfig{}, common.Hash{}, nil).(*OperaEVMProcessor)
	processor.processorFactory = factory
	checker := processor.freezeChecker

	same := gomock.Cond(func(c freeze.Checker) bool { return c == checker })
	factory.EXPECT().NewStateProcessorForHeadState(any, any, any, any).Return(stateProcessor).Times(2)
	stateProcessor.EXPECT().Process(any, stateDb, same, any, any, any, any, any, any).Times(2)

	processor.Execute(nil, 0, 0)
	processor.Execute(nil, 0, 0)
}

func TestOperaEVMProcessor_Finalize_ReportsAggregatedNumberOfSkippedTransactions(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	stateDb := state.NewMockStateDB(ctrl)
	logConsumer := NewMock_onNewLog(ctrl)

	// Create a state DB mock that allows to run transactions but does not keep
	// any state. Thus, the same valid transaction can be executed multiple times,
	// but any transaction with a nonce > 0 will always be skipped.
	any := gomock.Any()
	stateDb.EXPECT().BeginBlock(any).AnyTimes()
	stateDb.EXPECT().GetNonce(any).AnyTimes().Return(uint64(0))
	stateDb.EXPECT().GetCode(any).AnyTimes().Return(nil)
	stateDb.EXPECT().GetBalance(any).AnyTimes().Return(uint256.NewInt(1e18))
	stateDb.EXPECT().SubBalance(any, any, any).AnyTimes()
	stateDb.EXPECT().Prepare(any, any, any, any, any, any).AnyTimes()
	stateDb.EXPECT().SetNonce(any, any, any).AnyTimes()
	stateDb.EXPECT().Snapshot().AnyTimes().Return(1)
	stateDb.EXPECT().Exist(any).AnyTimes().Return(true)
	stateDb.EXPECT().AddBalance(any, any, any).AnyTimes()
	stateDb.EXPECT().GetRefund().AnyTimes().Return(uint64(0))
	stateDb.EXPECT().EndTransaction(gomock.Any()).AnyTimes()
	stateDb.EXPECT().SetTxContext(any, any, any).AnyTimes()
	stateDb.EXPECT().TxIndex().AnyTimes()
	stateDb.EXPECT().GetLogs(any, any).AnyTimes()
	stagedBlock := carmen_state.NewMockStagedBlock(ctrl)
	stagedBlock.EXPECT().Commit().Return(carmen_state.NewWaitHandle(nil), nil).AnyTimes()
	stateDb.EXPECT().EndBlock(any).Return(stagedBlock, nil).AnyTimes()
	stateDb.EXPECT().GetStateHash().AnyTimes()

	evmModule := New()
	processor := evmModule.Start(
		0, 0, 0, stateDb, nil, logConsumer.OnNewLog,
		opera.Rules{}, &params.ChainConfig{}, common.Hash{}, nil,
	)

	key, err := crypto.GenerateKey()
	require.NoError(err)

	signer := types.LatestSignerForChainID(nil)

	// A valid transaction with a nonce of 0; since the state DB is stateless,
	// this transaction can be executed multiple times and will not be skipped.
	validTx := types.MustSignNewTx(key, signer, &types.LegacyTx{
		To: &common.Address{}, Nonce: 0, Gas: 21_0000,
	})

	// A transaction that will be skipped because of a nonce gap.
	// This transaction has a nonce of 1, but the state DB always returns
	// a nonce of 0, so this transaction will always be skipped.
	skippedTx := types.MustSignNewTx(key, signer, &types.LegacyTx{
		To: &common.Address{}, Nonce: 1, Gas: 21_0000,
	})

	processed := processor.Execute(types.Transactions{validTx}, math.MaxUint64, math.MaxUint64).ProcessedTransactions
	require.Len(processed, 1)
	require.Equal(validTx, processed[0].Transaction)
	require.NotNil(processed[0].Receipt)

	_, numSkipped, _, err := processor.Finalize()
	require.NoError(err)
	require.Equal(0, numSkipped)

	processed = processor.Execute(types.Transactions{skippedTx}, math.MaxUint64, math.MaxUint64).ProcessedTransactions
	require.Len(processed, 1)
	require.Equal(skippedTx, processed[0].Transaction)
	require.Nil(processed[0].Receipt)

	_, numSkipped, _, err = processor.Finalize()
	require.NoError(err)
	require.Equal(1, numSkipped)

	processed = processor.Execute(types.Transactions{skippedTx, validTx, skippedTx}, math.MaxUint64, math.MaxUint64).ProcessedTransactions
	require.Len(processed, 3)
	require.Equal(skippedTx, processed[0].Transaction)
	require.Nil(processed[0].Receipt)
	require.Equal(validTx, processed[1].Transaction)
	require.NotNil(processed[1].Receipt)
	require.Equal(skippedTx, processed[2].Transaction)
	require.Nil(processed[2].Receipt)

	_, numSkipped, _, err = processor.Finalize()
	require.NoError(err)
	require.Equal(3, numSkipped)
}

func TestOperaEVMProcessor_Finalize_DoesNotBlockOnSyncChannel_WhenBlockIsOlderThanOneHour(t *testing.T) {
	ctrl := gomock.NewController(t)
	stateDb := state.NewMockStateDB(ctrl)
	stagedBlock := carmen_state.NewMockStagedBlock(ctrl)
	waitCalled := false
	waitHandle := carmen_state.NewWaitHandle(nil).Then(func(err error) error {
		waitCalled = true
		return nil
	})
	stagedBlock.EXPECT().Commit().Return(waitHandle, nil)
	stateDb.EXPECT().BeginBlock(gomock.Any())
	stateDb.EXPECT().GetStateHash()
	stateDb.EXPECT().EndBlock(gomock.Any()).Return(stagedBlock, nil)

	evmModule := New()
	blockTime := time.Now().Add(-1*time.Hour - time.Second)
	processor := evmModule.Start(
		0, inter.FromUnix(blockTime.Unix()), 0,
		stateDb, nil, nil, opera.Rules{}, &params.ChainConfig{}, common.Hash{},
		nil,
	)

	_, _, _, err := processor.Finalize()
	require.NoError(t, err)
	require.False(t, waitCalled)
}

func TestOperaEVMProcessor_Finalize_DoesNotBlockOnSyncChannel_WhenWaitHandleIsNil(t *testing.T) {
	ctrl := gomock.NewController(t)
	stateDb := state.NewMockStateDB(ctrl)
	stagedBlock := carmen_state.NewMockStagedBlock(ctrl)
	stagedBlock.EXPECT().Commit().Return(nil, nil)
	stateDb.EXPECT().BeginBlock(gomock.Any())
	stateDb.EXPECT().GetStateHash()
	stateDb.EXPECT().EndBlock(gomock.Any()).Return(stagedBlock, nil)

	evmModule := New()
	blockTime := time.Now().Add(-1*time.Hour + time.Second)
	processor := evmModule.Start(
		0, inter.FromUnix(blockTime.Unix()), 0,
		stateDb, nil, nil, opera.Rules{}, &params.ChainConfig{}, common.Hash{},
		nil,
	)

	// A wait on a nil handle would panic
	require.NotPanics(t, func() {
		_, _, _, err := processor.Finalize()
		require.NoError(t, err)
	})
}

func TestOperaEVMProcessor_Finalize_BlockOnSyncChannel_WhenBlockIsYoungerThanOneHour(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {

		ctrl := gomock.NewController(t)
		stateDb := state.NewMockStateDB(ctrl)

		stateDb.EXPECT().BeginBlock(gomock.Any())
		stateDb.EXPECT().GetStateHash()
		stagedBlock := carmen_state.NewMockStagedBlock(ctrl)
		syncChannel := make(chan error)
		waitHandle := carmen_state.NewWaitHandle(syncChannel)
		stagedBlock.EXPECT().Commit().Return(waitHandle, nil)
		stateDb.EXPECT().EndBlock(gomock.Any()).Return(stagedBlock, nil)

		evmModule := New()
		blockTime := time.Now().Add(-1*time.Hour + time.Second)
		processor := evmModule.Start(
			0, inter.FromUnix(blockTime.Unix()), 0,
			stateDb, nil, nil, opera.Rules{}, &params.ChainConfig{}, common.Hash{},
			nil,
		)

		finalizeDone := false
		go func() {
			_, _, _, _ = processor.Finalize()
			finalizeDone = true
		}()

		synctest.Wait()
		require.False(t, finalizeDone, "Finalize finished before sync channel was closed")

		close(syncChannel)

		synctest.Wait()
		require.True(t, finalizeDone, "Finalize did not finish after sync channel was closed")
	})
}

func TestOperaEVMProcessor_Finalize_ReturnsError_OnFailures(t *testing.T) {
	injectedErr := fmt.Errorf("injected error")
	tests := map[string]struct {
		setup   func(stateDb *state.MockStateDB, stagedBlock *carmen_state.MockStagedBlock)
		wantErr string
	}{
		"EndBlockFails": {
			setup: func(stateDb *state.MockStateDB, _ *carmen_state.MockStagedBlock) {
				stateDb.EXPECT().EndBlock(gomock.Any()).Return(nil, injectedErr)
			},
			wantErr: "failed to end block 0: injected error",
		},
		"NilStagedBlock": {
			setup: func(stateDb *state.MockStateDB, _ *carmen_state.MockStagedBlock) {
				stateDb.EXPECT().EndBlock(gomock.Any()).Return(nil, nil)
			},
			wantErr: "staged block 0 is nil",
		},
		"CommitFails": {
			setup: func(stateDb *state.MockStateDB, stagedBlock *carmen_state.MockStagedBlock) {
				stateDb.EXPECT().EndBlock(gomock.Any()).Return(stagedBlock, nil)
				stagedBlock.EXPECT().Commit().Return(nil, injectedErr)
			},
			wantErr: "failed to commit block 0: injected error",
		},
		"WaitFails": {
			setup: func(stateDb *state.MockStateDB, stagedBlock *carmen_state.MockStagedBlock) {
				stateDb.EXPECT().EndBlock(gomock.Any()).Return(stagedBlock, nil)
				done := make(chan error, 1)
				done <- injectedErr
				stagedBlock.EXPECT().Commit().Return(carmen_state.NewWaitHandle(done), nil)
			},
			wantErr: "failed to finalize block 0 on archive: injected error",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			stateDb := state.NewMockStateDB(ctrl)
			stagedBlock := carmen_state.NewMockStagedBlock(ctrl)
			stateDb.EXPECT().BeginBlock(gomock.Any())
			test.setup(stateDb, stagedBlock)

			processor := New().Start(
				0, inter.FromUnix(time.Now().Unix()), 0,
				stateDb, nil, nil, opera.Rules{}, &params.ChainConfig{}, common.Hash{},
				nil,
			)
			_, _, _, err := processor.Finalize()
			require.EqualError(t, err, test.wantErr)
		})
	}
}

// onNewLog is a helper interface to allow mocking the onNewLog function
// passed to the EVM processor.
type _onNewLog interface {
	OnNewLog(*core_types.Log)
}

// Added to avoid unused warning of onNewLog interface which is only used for
// generating the mock.
var _ _onNewLog = (*Mock_onNewLog)(nil)
