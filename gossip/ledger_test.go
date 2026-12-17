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

package gossip

import (
	"errors"
	"math"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/log"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/trie"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/gossip/blockproc"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/evmmodule"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/integration/makefakegenesis"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/logger"
	"github.com/0xsoniclabs/sonic/opera"
)

func TestLedger_Head_ReturnsHandleToBlockAtHeadPointer(t *testing.T) {
	block := inter.NewBlockBuilder().WithNumber(5).Build()
	store := NewMockLedgerStore(gomock.NewController(t))
	store.EXPECT().GetLatestBlockIndex().Return(idx.Block(5))
	store.EXPECT().GetBlock(idx.Block(5)).Return(block)

	head, err := NewLedger(store, nil, nil, false).Head()
	require.NoError(t, err)
	require.Same(t, block, head.Block())
}

func TestLedger_Head_HeadBlockMissingFromStore_ReportsError(t *testing.T) {
	store := NewMockLedgerStore(gomock.NewController(t))
	store.EXPECT().GetLatestBlockIndex().Return(idx.Block(5))
	store.EXPECT().GetBlock(idx.Block(5))

	head, err := NewLedger(store, nil, nil, false).Head()
	require.ErrorContains(t, err, "head block 5 not found in store")
	require.Nil(t, head)
}

func TestHead_BeginBlock_OpensLiveStateAtHeadStateRoot(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetSonicUpgrades(), 1, 2)
	head, err := NewLedger(store, evmmodule.New(), nil, false).Head()
	require.NoError(t, err)

	blockParams := BlockParams{Time: head.Block().Time + 1}
	executing, err := head.BeginBlock(blockParams, nil)
	require.NoError(t, err)
	require.Equal(t, head.Block().StateRoot, executing.stateDB().GetStateHash())
}

func TestHead_BeginBlock_SecondCallOnSameHead_Panics(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetSonicUpgrades(), 1, 2)
	head, err := NewLedger(store, evmmodule.New(), nil, false).Head()
	require.NoError(t, err)
	blockParams := BlockParams{Time: head.Block().Time + 1}
	_, err = head.BeginBlock(blockParams, nil)
	require.NoError(t, err)

	require.PanicsWithValue(t, "head already consumed", func() { _, _ = head.BeginBlock(blockParams, nil) })
}

func TestHead_BeginBlock_WhileBlockIsInProgress_Panics(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetSonicUpgrades(), 1, 2)
	l := NewLedger(store, evmmodule.New(), nil, false)
	first, err := l.Head()
	require.NoError(t, err)
	blockParams := BlockParams{Time: first.Block().Time + 1}
	_, err = first.BeginBlock(blockParams, nil)
	require.NoError(t, err)

	second, err := l.Head()
	require.NoError(t, err)
	require.PanicsWithValue(t, "another block is in progress", func() { _, _ = second.BeginBlock(blockParams, nil) })
}

func TestHead_BeginBlock_StartsEvmAndBlockBuilderFromParamsAndHead(t *testing.T) {
	ctrl := gomock.NewController(t)

	store := newInMemoryStoreWithGenesisData(t, opera.GetSonicUpgrades(), 1, 2)
	evm := blockproc.NewMockEVM(ctrl)
	head, err := NewLedger(store, evm, nil, false).Head()
	require.NoError(t, err)

	parent := head.Block()
	blockParams := BlockParams{
		Time:                     parent.Time + 3,
		Epoch:                    4,
		PrevRandao:               common.Hash{5},
		GasLimit:                 6,
		UserTransactionsGasLimit: 7,
		Rules:                    opera.FakeNetRules(opera.GetSonicUpgrades()),
	}
	evmCfg := opera.CreateTransientEvmChainConfig(
		blockParams.Rules.NetworkID, store.GetUpgradeHeights(), idx.Block(parent.Number+1),
	)
	newLog := &core_types.Log{}
	var gotLog *core_types.Log
	var startedOn state.StateDB

	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	evm.EXPECT().StartBlock(
		idx.Block(parent.Number+1), blockParams.Time, blockParams.Epoch, gomock.Any(), store,
		gomock.Any(), blockParams.Rules, evmCfg, blockParams.PrevRandao, sonicFeaturesMetrics,
	).DoAndReturn(func(
		_ idx.Block, _ inter.Timestamp, _ idx.Epoch, statedb state.StateDB, _ evmcore.DummyChain,
		onNewLog func(*core_types.Log), _ opera.Rules, _ *params.ChainConfig, _ common.Hash,
		_ evmcore.BlockExecutionMetrics,
	) blockproc.EVMProcessor {
		startedOn = statedb
		onNewLog(newLog)
		return evmProcessor
	})

	before := time.Now()
	executing, err := head.BeginBlock(blockParams, func(log *core_types.Log) { gotLog = log })
	require.NoError(t, err)
	require.Same(t, newLog, gotLog)

	eb := executing.(*executingBlock)
	require.Same(t, startedOn, eb.stateDB())
	require.Same(t, evmProcessor, eb.evmProcessor)
	require.Equal(t, blockParams, eb.params)
	require.WithinRange(t, eb.start, before, time.Now())

	block := eb.blockBuilder.Build()
	require.Equal(t, parent.Number+1, block.Number)
	require.Equal(t, parent.Hash(), block.ParentHash)
	require.Equal(t, blockParams.Time, block.Time)
	require.Equal(t, uint64(3), block.Duration)
	require.Equal(t, blockParams.Epoch, block.Epoch)
	require.Equal(t, blockParams.PrevRandao, block.PrevRandao)
	require.Equal(t, blockParams.GasLimit, block.GasLimit)
}

func TestHead_BeginBlock_StoresParentBlockHashBeforeAnyTransaction(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetCantoUpgrades(), 1, 2)
	head, err := NewLedger(store, evmmodule.New(), nil, false).Head()
	require.NoError(t, err)
	parent := head.Block()

	executing, err := head.BeginBlock(BlockParams{
		Time:       parent.Time + 1,
		PrevRandao: common.Hash{1}, // Prague is not active without it
		Rules:      store.GetRules(),
	}, nil)
	require.NoError(t, err)

	const historyServeWindow = 8191 // EIP-2935
	slot := common.BigToHash(new(big.Int).SetUint64(parent.Number % historyServeWindow))
	require.Equal(t, parent.Hash(), executing.stateDB().GetState(params.HistoryStorageAddress, slot))
}

// TestExecutingBlock_Finalize_MatchesStoringParentHashPerBatch checks that the
// ledger produces the same block as a processor storing the parent hash again
// in each batch, also for transactions reading that hash and emitting logs.
func TestExecutingBlock_Finalize_MatchesStoringParentHashPerBatch(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetCantoUpgrades(), 1, 2)
	head, err := NewLedger(store, evmmodule.New(), nil, false).Head()
	require.NoError(t, err)
	parent := head.Block()
	rules := store.GetRules()
	blockParams := BlockParams{
		Time:                     parent.Time + 1,
		Epoch:                    2,
		PrevRandao:               common.Hash{1}, // Prague is not active without it
		GasLimit:                 rules.Blocks.MaxBlockGas,
		UserTransactionsGasLimit: rules.Blocks.MaxBlockGas,
		Rules:                    rules,
	}
	key := makefakegenesis.FakeKey(1)
	signer := types.LatestSignerForChainID(new(big.Int).SetUint64(rules.NetworkID))
	txs := types.Transactions{
		types.MustSignNewTx(key, signer, &types.LegacyTx{
			To:       &params.HistoryStorageAddress,
			Gas:      100_000,
			GasPrice: big.NewInt(1e12),
			Data:     common.BigToHash(new(big.Int).SetUint64(parent.Number)).Bytes(),
		}),
		types.MustSignNewTx(key, signer, &types.LegacyTx{
			Nonce:    1,
			Gas:      100_000,
			GasPrice: big.NewInt(1e12),
			Data:     []byte{byte(vm.PUSH1), 0, byte(vm.PUSH1), 0, byte(vm.LOG0)}, // emits an empty log
		}),
	}

	var gotLogs, wantLogs []*core_types.Log
	executing, err := head.BeginBlock(blockParams, func(l *core_types.Log) { gotLogs = append(gotLogs, l) })
	require.NoError(t, err)
	executing.runInternal(nil)
	executing.runInternal(nil)
	executing.Run(txs)
	finalized, err := executing.Finalize()
	require.NoError(t, err)
	got := finalized.Candidate()

	reference := newInMemoryStoreWithGenesisData(t, opera.GetCantoUpgrades(), 1, 2)
	require.Equal(t, parent.Hash(), reference.GetLatestBlock().Hash())
	statedb, err := reference.GetLiveStateDb(hash.Hash(parent.StateRoot))
	require.NoError(t, err)
	number := idx.Block(parent.Number + 1)
	evmCfg := opera.CreateTransientEvmChainConfig(rules.NetworkID, reference.GetUpgradeHeights(), number)
	processor := evmmodule.New().Start(
		number, blockParams.Time, blockParams.Epoch, statedb, reference,
		func(l *core_types.Log) { wantLogs = append(wantLogs, l) },
		rules, evmCfg, blockParams.PrevRandao, nil,
	)
	for _, batch := range []types.Transactions{nil, nil, txs} {
		processor.Execute(batch, blockParams.GasLimit, math.MaxUint64)
	}
	want, _, receipts, err := processor.Finalize()
	require.NoError(t, err)

	require.Len(t, receipts, 2)
	require.Equal(t, types.ReceiptStatusSuccessful, receipts[0].Status)
	require.Len(t, wantLogs, 1)
	require.Equal(t, wantLogs, gotLogs)
	require.Equal(t, want.Root, got.Block.StateRoot)
	require.Equal(t, want.GasUsed, got.Block.GasUsed)
	require.Equal(t,
		types.DeriveSha(receipts, trie.NewStackTrie(nil)),
		types.DeriveSha(got.Receipts, trie.NewStackTrie(nil)),
	)
}

func TestHead_BeginBlock_FailedPrecondition_ReportsErrorWithoutConsumingHead(t *testing.T) {
	block := inter.NewBlockBuilder().WithNumber(5).WithTime(10).WithStateRoot(common.Hash{1}).Build()

	tests := map[string]struct {
		setup   func(store *MockLedgerStoreMockRecorder, blockParams *BlockParams)
		wantErr string
	}{
		"block time not after head": {
			setup: func(_ *MockLedgerStoreMockRecorder, blockParams *BlockParams) {
				blockParams.Time = block.Time
			},
			wantErr: "is not after head time",
		},
		"head block replaced": {
			setup: func(store *MockLedgerStoreMockRecorder, _ *BlockParams) {
				store.GetLatestBlock().Return(inter.NewBlockBuilder().WithNumber(5).Build())
			},
			wantErr: "is no longer the ledger's head",
		},
		"no latest block": {
			setup: func(store *MockLedgerStoreMockRecorder, _ *BlockParams) {
				store.GetLatestBlock()
			},
			wantErr: "is no longer the ledger's head",
		},
		"live state cannot be opened": {
			setup: func(store *MockLedgerStoreMockRecorder, _ *BlockParams) {
				store.GetLatestBlock().Return(block)
				store.GetLiveStateDb(hash.Hash(block.StateRoot)).Return(nil, errors.New("injected"))
			},
			wantErr: "injected",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			store := NewMockLedgerStore(ctrl)
			store.EXPECT().GetLatestBlockIndex().Return(idx.Block(5))
			store.EXPECT().GetBlock(idx.Block(5)).Return(block)
			evm := blockproc.NewMockEVM(ctrl)
			head, err := NewLedger(store, evm, nil, false).Head()
			require.NoError(t, err)

			blockParams := BlockParams{Time: block.Time + 1}
			test.setup(store.EXPECT(), &blockParams)
			executing, err := head.BeginBlock(blockParams, nil)
			require.ErrorContains(t, err, test.wantErr)
			require.Nil(t, executing)

			store.EXPECT().GetLatestBlock().Return(block)
			store.EXPECT().GetLiveStateDb(hash.Hash(block.StateRoot))
			store.EXPECT().GetUpgradeHeights()
			evm.EXPECT().StartBlock(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(),
				gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any())
			_, err = head.BeginBlock(BlockParams{Time: block.Time + 1}, nil)
			require.NoError(t, err)
		})
	}
}

func TestExecutingBlock_Run_ExecutesWithinRemainingUserGasAndBlockSize(t *testing.T) {
	maxSize := uint64(params.MaxBlockSize - rlpEncodedMaxHeaderSizeInBytes)
	recordedTx := types.NewTx(&types.LegacyTx{Data: make([]byte, 1000)})
	encodingSize := types.NewTx(&types.LegacyTx{Data: make([]byte, maxSize)}).Size() - maxSize
	fullTx := types.NewTx(&types.LegacyTx{Data: make([]byte, maxSize-encodingSize)})
	overfullTx := types.NewTx(&types.LegacyTx{Data: make([]byte, maxSize-encodingSize+1)})
	halves := types.Transactions{
		types.NewTx(&types.LegacyTx{Nonce: 1, Data: make([]byte, params.MaxBlockSize/2)}),
		types.NewTx(&types.LegacyTx{Nonce: 2, Data: make([]byte, params.MaxBlockSize/2)}),
	}
	tx0 := types.NewTx(&types.LegacyTx{Nonce: 10})
	tx1 := types.NewTx(&types.LegacyTx{Nonce: 11})
	addedTx := types.NewTx(&types.LegacyTx{Nonce: 12})

	tests := map[string]struct {
		brio        bool
		recorded    types.Transactions
		userGasUsed uint64
		txs         types.Transactions
		processed   types.Transactions
		skipped     types.Transactions
		wantSize    uint64
		want        types.Transactions
	}{
		"before Brio, size is unlimited": {
			txs:      types.Transactions{tx0, tx1},
			wantSize: math.MaxUint64,
			want:     types.Transactions{tx0, tx1},
		},
		"with Brio, size is limited": {
			brio:     true,
			txs:      types.Transactions{tx0, tx1},
			wantSize: maxSize,
			want:     types.Transactions{tx0, tx1},
		},
		"before Brio, recorded transactions do not reduce the size": {
			recorded: types.Transactions{recordedTx},
			txs:      types.Transactions{tx0, tx1},
			wantSize: math.MaxUint64,
			want:     types.Transactions{recordedTx, tx0, tx1},
		},
		"with Brio, recorded transactions reduce the size": {
			brio:     true,
			recorded: types.Transactions{recordedTx},
			txs:      types.Transactions{tx0, tx1},
			wantSize: maxSize - recordedTx.Size(),
			want:     types.Transactions{recordedTx, tx0, tx1},
		},
		"recorded transaction filling the block leaves no size": {
			brio:     true,
			recorded: types.Transactions{fullTx},
			txs:      types.Transactions{tx0, tx1},
			skipped:  types.Transactions{tx0, tx1},
			wantSize: 0,
			want:     types.Transactions{fullTx},
		},
		"recorded transaction exceeding the block leaves no size": {
			brio:     true,
			recorded: types.Transactions{overfullTx},
			txs:      types.Transactions{tx0, tx1},
			skipped:  types.Transactions{tx0, tx1},
			wantSize: 0,
			want:     types.Transactions{overfullTx},
		},
		"recorded transactions exceeding the block together leave no size": {
			brio:     true,
			recorded: halves,
			txs:      types.Transactions{tx0, tx1},
			skipped:  types.Transactions{tx0, tx1},
			wantSize: 0,
			want:     halves,
		},
		"before Brio, skipped transactions are not included": {
			txs:      types.Transactions{tx0, tx1},
			skipped:  types.Transactions{tx0},
			wantSize: math.MaxUint64,
			want:     types.Transactions{tx1},
		},
		"with Brio, skipped transactions are not included": {
			brio:     true,
			txs:      types.Transactions{tx0, tx1},
			skipped:  types.Transactions{tx0},
			wantSize: maxSize,
			want:     types.Transactions{tx1},
		},
		"before Brio, transactions added by the processor are included": {
			txs:       types.Transactions{tx0, tx1},
			processed: types.Transactions{tx0, tx1, addedTx},
			wantSize:  math.MaxUint64,
			want:      types.Transactions{tx0, tx1, addedTx},
		},
		"with Brio, transactions added by the processor are included": {
			brio:      true,
			txs:       types.Transactions{tx0, tx1},
			processed: types.Transactions{tx0, tx1, addedTx},
			wantSize:  maxSize,
			want:      types.Transactions{tx0, tx1, addedTx},
		},
		"before Brio, transactions added by the processor in-between keep their position": {
			txs:       types.Transactions{tx0, tx1},
			processed: types.Transactions{tx0, addedTx, tx1},
			wantSize:  math.MaxUint64,
			want:      types.Transactions{tx0, addedTx, tx1},
		},
		"with Brio, transactions added by the processor in-between keep their position": {
			brio:      true,
			txs:       types.Transactions{tx0, tx1},
			processed: types.Transactions{tx0, addedTx, tx1},
			wantSize:  maxSize,
			want:      types.Transactions{tx0, addedTx, tx1},
		},
		"user gas used by earlier batches reduces the user gas limit": {
			userGasUsed: 4_000,
			txs:         types.Transactions{tx0, tx1},
			wantSize:    math.MaxUint64,
			want:        types.Transactions{tx0, tx1},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			summary := evmcore.ProcessSummary{CausedBy: map[common.Hash]common.Hash{}}
			wantUserGasUsed := test.userGasUsed
			if test.processed == nil {
				test.processed = test.txs
			}
			var cause common.Hash
			for _, tx := range test.processed {
				if slices.Contains(test.txs, tx) {
					cause = tx.Hash()
				}
				processed := evmcore.ProcessedTransaction{Transaction: tx}
				if !slices.Contains(test.skipped, tx) {
					processed.Receipt = &types.Receipt{GasUsed: 100}
					summary.CausedBy[tx.Hash()] = cause
					wantUserGasUsed += 100
				}
				summary.ProcessedTransactions = append(summary.ProcessedTransactions, processed)
			}
			evmProcessor := blockproc.NewMockEVMProcessor(gomock.NewController(t))
			evmProcessor.EXPECT().Execute(test.txs, 10_000-test.userGasUsed, test.wantSize).Return(summary)

			executing := &executingBlock{
				ledger:                  &ledger{log: log.Root()},
				evmProcessor:            evmProcessor,
				blockBuilder:            inter.NewBlockBuilder(),
				params:                  BlockParams{UserTransactionsGasLimit: 10_000, Rules: opera.Rules{Upgrades: opera.Upgrades{Brio: test.brio}}},
				userTransactionsGasUsed: test.userGasUsed,
			}
			for _, tx := range test.recorded {
				executing.blockBuilder.AddTransaction(tx, &types.Receipt{})
			}
			got := executing.Run(test.txs)
			require.Equal(t, summary, got)
			require.Equal(t, test.want, executing.blockBuilder.GetTransactions())
			require.Equal(t, wantUserGasUsed, executing.userTransactionsGasUsed)
		})
	}
}

func TestExecutingBlock_runInternal_ExecutesWithinBlockGasLimitAndUnlimitedSize(t *testing.T) {
	accepted := types.NewTx(&types.LegacyTx{Nonce: 1})
	skipped := types.NewTx(&types.LegacyTx{Nonce: 2})
	txs := types.Transactions{accepted, skipped}
	summary := evmcore.ProcessSummary{ProcessedTransactions: []evmcore.ProcessedTransaction{
		{Transaction: accepted, Receipt: &types.Receipt{}},
		{Transaction: skipped},
	}}

	blockParams := BlockParams{
		GasLimit:                 4,
		UserTransactionsGasLimit: 3,
		// Brio enables the size limit for user batches, so this checks that internal batches ignore it.
		Rules: opera.Rules{Upgrades: opera.Upgrades{Brio: true}},
	}

	evmProcessor := blockproc.NewMockEVMProcessor(gomock.NewController(t))
	evmProcessor.EXPECT().Execute(txs, blockParams.GasLimit, uint64(math.MaxUint64)).Return(summary)

	executing := &executingBlock{
		evmProcessor: evmProcessor,
		blockBuilder: inter.NewBlockBuilder(),
		params:       blockParams,
	}

	require.Equal(t, summary, executing.runInternal(txs))
	require.Equal(t, types.Transactions{accepted}, executing.blockBuilder.GetTransactions())
}

func TestExecutingBlock_runInternal_DoesNotUseUserGas(t *testing.T) {
	tx := types.NewTx(&types.LegacyTx{Nonce: 1})
	evmProcessor := blockproc.NewMockEVMProcessor(gomock.NewController(t))
	evmProcessor.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any()).Return(evmcore.ProcessSummary{
		ProcessedTransactions: []evmcore.ProcessedTransaction{{Transaction: tx, Receipt: &types.Receipt{GasUsed: 3_000}}},
	})

	executing := &executingBlock{
		evmProcessor:            evmProcessor,
		blockBuilder:            inter.NewBlockBuilder(),
		userTransactionsGasUsed: 4_000,
	}
	executing.runInternal(types.Transactions{tx})
	require.Equal(t, uint64(4_000), executing.userTransactionsGasUsed)
}

func TestExecutingBlock_Finalize_AppliesSonicMainnetGasLimitException(t *testing.T) {
	const announcedGasLimit = uint64(123)

	tests := map[string]struct {
		networkID uint64
		number    uint64
		want      uint64
	}{
		"Sonic mainnet block 8054923 uses the hard-coded exception": {
			networkID: 146,
			number:    8054923,
			want:      0x12a05f200, // header gas limit of that block on Sonic mainnet
		},
		"different block on Sonic mainnet keeps the announced limit": {
			networkID: 146,
			number:    8054924,
			want:      announcedGasLimit,
		},
		"same block number on a different network keeps the announced limit": {
			networkID: 250,
			number:    8054923,
			want:      announcedGasLimit,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)

			evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
			evmProcessor.EXPECT().Finalize().Return(&evmcore.EvmBlock{
				EvmHeader: evmcore.EvmHeader{BaseFee: big.NewInt(0)},
			}, 0, types.Receipts{}, nil)

			executing := &executingBlock{
				number:       test.number,
				evmProcessor: evmProcessor,
				blockBuilder: inter.NewBlockBuilder().
					WithNumber(test.number).
					WithGasLimit(announcedGasLimit),
				params: BlockParams{
					Rules: opera.Rules{
						NetworkID: test.networkID,
						// Differs from the hard-coded limit, so the exception can't come from the rules.
						Blocks: opera.BlocksRules{MaxBlockGas: 456},
					},
				},
			}

			finalized, err := executing.Finalize()
			require.NoError(t, err)
			candidate := finalized.Candidate()
			require.Equal(t, test.want, candidate.Block.GasLimit)
		})
	}
}

func TestExecutingBlock_Finalize_AssemblesBlockFromExecutionResults(t *testing.T) {
	receipts := types.Receipts{{Logs: []*types.Log{{}, {}}}}

	evmProcessor := blockproc.NewMockEVMProcessor(gomock.NewController(t))
	evmProcessor.EXPECT().Finalize().Return(&evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{
		Root:    common.Hash{1},
		GasUsed: 2,
		BaseFee: big.NewInt(3),
	}}, 4, receipts, nil)

	executing := &executingBlock{
		evmProcessor: evmProcessor,
		blockBuilder: inter.NewBlockBuilder().WithTime(inter.Timestamp(5 * time.Second)).WithDuration(6),
	}

	finalized, err := executing.Finalize()
	require.NoError(t, err)
	candidate := finalized.Candidate()
	block := candidate.Block
	require.Equal(t, common.Hash{1}, block.StateRoot)
	require.Equal(t, uint64(2), block.GasUsed)
	require.Equal(t, big.NewInt(3), block.BaseFee)
	require.Equal(t, block.Hash(), candidate.EvmBlock.Hash)
	require.Equal(t, time.Duration(6), candidate.EvmBlock.Duration)
	require.Equal(t, 4, candidate.NumSkipped)
	require.Equal(t, receipts, candidate.Receipts)
	for _, receipt := range candidate.Receipts {
		require.Equal(t, block.Hash(), receipt.BlockHash)
		for _, log := range receipt.Logs {
			require.Equal(t, block.Hash(), log.BlockHash)
			require.Equal(t, uint64(5), log.BlockTimestamp)
		}
	}
}

func TestExecutingBlock_Finalize_ForwardsErrorOfEvmProcessorAndKeepsBlockInProgress(t *testing.T) {
	injectedErr := errors.New("injected error")
	evmProcessor := blockproc.NewMockEVMProcessor(gomock.NewController(t))
	evmProcessor.EXPECT().Finalize().Return(nil, 0, nil, injectedErr)
	l := &ledger{}
	l.blockInProgress.Store(true)
	executing := &executingBlock{ledger: l, evmProcessor: evmProcessor, blockBuilder: inter.NewBlockBuilder()}

	finalized, err := executing.Finalize()
	require.ErrorIs(t, err, injectedErr)
	require.Nil(t, finalized)
	require.True(t, l.blockInProgress.Load())
}

func TestExecutingBlock_AfterFinalize_Panics(t *testing.T) {
	tests := map[string]func(ExecutingBlock){
		"stateDB":     func(executing ExecutingBlock) { executing.stateDB() },
		"Run":         func(executing ExecutingBlock) { executing.Run(nil) },
		"runInternal": func(executing ExecutingBlock) { executing.runInternal(nil) },
		"Finalize":    func(executing ExecutingBlock) { _, _ = executing.Finalize() },
	}

	for name, call := range tests {
		t.Run(name, func(t *testing.T) {
			evmProcessor := blockproc.NewMockEVMProcessor(gomock.NewController(t))
			evmProcessor.EXPECT().Finalize().Return(&evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{BaseFee: big.NewInt(0)}}, 0, nil, nil)
			executing := &executingBlock{evmProcessor: evmProcessor, blockBuilder: inter.NewBlockBuilder()}
			_, err := executing.Finalize()
			require.NoError(t, err)

			require.PanicsWithValue(t, "executing block already consumed", func() { call(executing) })
		})
	}
}

func TestExecutingBlock_FinalizeAndCommit_KeepTheStartTime(t *testing.T) {
	store, err := NewMemStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	evmProcessor := blockproc.NewMockEVMProcessor(gomock.NewController(t))
	evmProcessor.EXPECT().Finalize().Return(&evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{TxHash: common.Hash{1}, BaseFee: big.NewInt(0)}}, 0, nil, nil)
	start := time.Unix(1, 0)
	executing := &executingBlock{ledger: &ledger{store: store}, evmProcessor: evmProcessor, blockBuilder: inter.NewBlockBuilder(), start: start}

	finalized, err := executing.Finalize()
	require.NoError(t, err)
	committed := finalized.Commit()

	require.Equal(t, start, committed.(*committedBlock).start)
}

func TestFinalizedBlock_Commit_PersistsBlockAndIndexesTransactionsWhenEnabled(t *testing.T) {
	const number = 5
	txs := types.Transactions{types.NewTx(&types.LegacyTx{Nonce: 0}), types.NewTx(&types.LegacyTx{Nonce: 1})}
	log := &types.Log{BlockNumber: number, Topics: []common.Hash{{1}}, Data: []byte{}, TxHash: txs[1].Hash()}
	receipts := types.Receipts{{TxHash: txs[0].Hash()}, {TxHash: txs[1].Hash(), Logs: []*types.Log{log}}}

	tests := map[string]struct {
		indexTransactions bool
		wantReceipts      int
		wantLogs          []*types.Log
		wantPositions     []*evmstore.TxPosition
	}{
		"with transaction indexing": {
			indexTransactions: true,
			wantReceipts:      2,
			wantLogs:          []*types.Log{log},
			wantPositions: []*evmstore.TxPosition{
				{Block: number, BlockOffset: 0},
				{Block: number, BlockOffset: 1},
			},
		},
		"without transaction indexing": {
			indexTransactions: false,
			wantPositions: []*evmstore.TxPosition{
				nil,
				nil,
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			store, err := NewMemStore(t)
			require.NoError(err)
			t.Cleanup(func() { require.NoError(store.Close()) })

			builder := inter.NewBlockBuilder().WithNumber(number)
			for i, tx := range txs {
				builder.AddTransaction(tx, receipts[i])
			}
			block := builder.Build()
			evmBlock := &evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{Number: big.NewInt(number), TxHash: common.Hash{1}}, Transactions: txs}

			finalized := &finalizedBlock{
				ledger:    &ledger{store: store, indexTransactions: test.indexTransactions},
				candidate: &BlockCandidate{Block: block, EvmBlock: evmBlock, Receipts: receipts},
			}
			finalized.Commit()

			require.Equal(block.Hash(), store.GetBlock(number).Hash())
			require.Equal(idx.Block(number), *store.GetBlockIndex(hash.Event(block.Hash())))
			require.Same(evmBlock, store.EvmStore().GetCachedEvmBlock(number))
			for i, tx := range txs {
				require.Equal(tx.Hash(), store.evm.GetTx(tx.Hash()).Hash())
				require.Equal(test.wantPositions[i], store.evm.GetTxPosition(tx.Hash()))
			}

			storedReceipts, _ := store.evm.GetRawReceipts(number)
			require.Len(storedReceipts, test.wantReceipts)
			logs, err := store.evm.EvmLogs.FindInBlocks(t.Context(), number, number, [][]common.Hash{nil, {{1}}}, 0)
			require.NoError(err)
			require.Equal(test.wantLogs, logs)
		})
	}
}

func TestFinalizedBlock_Commit_StoresDataBeforeTheIndexesLeadingToIt(t *testing.T) {
	const number = 5
	txs := types.Transactions{types.NewTx(&types.LegacyTx{Nonce: 0}), types.NewTx(&types.LegacyTx{Nonce: 1})}
	logs := []*types.Log{{TxHash: txs[0].Hash()}, {TxHash: txs[1].Hash()}}
	receipts := types.Receipts{{Logs: logs[:1]}, {Logs: logs[1:]}}
	block := inter.NewBlockBuilder().WithNumber(number).Build()
	evmBlock := &evmcore.EvmBlock{Transactions: txs}

	store := NewMockLedgerStore(gomock.NewController(t))
	gomock.InOrder(
		store.EXPECT().SetTx(txs[0].Hash(), txs[0]),
		store.EXPECT().SetTx(txs[1].Hash(), txs[1]),
		store.EXPECT().SetReceipts(idx.Block(number), receipts),
		store.EXPECT().IndexLogs(logs[0]),
		store.EXPECT().IndexLogs(logs[1]),
		store.EXPECT().SetBlock(idx.Block(number), block),
		store.EXPECT().SetCachedEvmBlock(idx.Block(number), evmBlock),
		store.EXPECT().SetBlockIndex(block.Hash(), idx.Block(number)),
		store.EXPECT().SetTxPosition(txs[0].Hash(), evmstore.TxPosition{Block: number, BlockOffset: 0}),
		store.EXPECT().SetTxPosition(txs[1].Hash(), evmstore.TxPosition{Block: number, BlockOffset: 1}),
	)

	finalized := &finalizedBlock{
		ledger:    &ledger{store: store, indexTransactions: true},
		candidate: &BlockCandidate{Block: block, EvmBlock: evmBlock, Receipts: receipts},
	}
	finalized.Commit()
}

func TestFinalizedBlock_Commit_SecondCall_Panics(t *testing.T) {
	store, err := NewMemStore(t)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	finalized := &finalizedBlock{
		ledger: &ledger{store: store},
		candidate: &BlockCandidate{
			Block:    inter.NewBlockBuilder().Build(),
			EvmBlock: &evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{TxHash: common.Hash{1}}},
		},
	}

	finalized.Commit()
	require.PanicsWithValue(t, "block already committed", func() { finalized.Commit() })
}

func TestCommittedBlock_Publish_NotifiesFeedLogsAndReleasesLedger(t *testing.T) {
	tests := map[string]bool{
		"with feed":    true,
		"without feed": false,
	}
	for name, withFeed := range tests {
		t.Run(name, func(t *testing.T) {
			store := newInMemoryStoreWithGenesisData(t, opera.GetSonicUpgrades(), 1, 2)
			block := inter.NewBlockBuilder().
				WithNumber(uint64(store.GetLatestBlockIndex()) + 1).
				WithDuration(2 * time.Second).
				Build()
			store.SetBlock(idx.Block(block.Number), block)
			bs := store.GetBlockState()
			bs.LastBlock.Idx++
			store.SetBlockEpochState(bs, store.GetEpochState())

			logs := []*types.Log{{Index: 0}, {Index: 1}, {Index: 2}}
			evmBlock := &evmcore.EvmBlock{
				EvmHeader:    evmcore.EvmHeader{GasUsed: 4, BaseFee: big.NewInt(3), Epoch: 6},
				Transactions: types.Transactions{types.NewTx(&types.LegacyTx{})},
			}
			mockLog := logger.NewMockLogger(gomock.NewController(t))
			mockLog.EXPECT().Info("New block",
				"index", block.Number,
				"id", block.Hash(),
				"gas_used", uint64(4),
				"gas_rate", float64(2),
				"base_fee", "3",
				"txs", "1/5",
				"age", gomock.Any(),
				"t", gomock.Any(),
				"epoch", idx.Epoch(6),
			)
			l := &ledger{store: store, log: mockLog}
			updates := make(chan feedUpdate, 1)
			if withFeed {
				l.feed = &ServiceFeed{incomingUpdates: updates}
			}
			l.blockInProgress.Store(true)
			committed := &committedBlock{
				ledger: l,
				candidate: &BlockCandidate{
					Block:      block,
					EvmBlock:   evmBlock,
					Receipts:   types.Receipts{{Logs: logs[:2]}, {}, {Logs: logs[2:]}},
					NumSkipped: 5,
				},
			}

			committed.Publish()

			require.False(t, l.blockInProgress.Load())
			if !withFeed {
				return
			}
			require.Len(t, updates, 1)
			update := <-updates
			require.Same(t, evmBlock, update.block)
			require.Equal(t, logs, update.logs)
		})
	}
}

func TestCommittedBlock_Publish_Twice_Panics(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetSonicUpgrades(), 1, 2)
	committed := &committedBlock{
		ledger: &ledger{store: store, log: log.Root()},
		candidate: &BlockCandidate{
			Block:    store.GetLatestBlock(),
			EvmBlock: &evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{BaseFee: big.NewInt(0)}},
		},
	}

	committed.Publish()
	require.PanicsWithValue(t, "block already published", committed.Publish)
}

func TestCommittedBlock_Publish_BlockIsNotTheLatest_PanicsWithoutConsumingIt(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetSonicUpgrades(), 1, 2)
	block := inter.NewBlockBuilder().WithNumber(uint64(store.GetLatestBlockIndex()) + 1).Build()
	committed := &committedBlock{
		ledger: &ledger{store: store, log: log.Root()},
		candidate: &BlockCandidate{
			Block:    block,
			EvmBlock: &evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{BaseFee: big.NewInt(0)}},
		},
	}

	require.PanicsWithValue(t, "block was not made the latest block before publishing", committed.Publish)

	store.SetBlock(idx.Block(block.Number), block)
	bs := store.GetBlockState()
	bs.LastBlock.Idx++
	store.SetBlockEpochState(bs, store.GetEpochState())
	require.NotPanics(t, committed.Publish)
}
