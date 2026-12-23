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
	"bytes"
	"cmp"
	"crypto/ecdsa"
	"crypto/rand"
	"fmt"
	"math"
	"math/big"
	"os"
	"os/exec"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/Fantom-foundation/lachesis-base/lachesis"
	"github.com/Fantom-foundation/lachesis-base/utils/workers"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/log"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/0xsoniclabs/sonic/eventcheck/epochcheck"
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/gossip/blockproc"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/bundle"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/evmmodule"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/netrules"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/priorities/registry"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/subsidies"
	"github.com/0xsoniclabs/sonic/gossip/emitter"
	"github.com/0xsoniclabs/sonic/gossip/gasprice"
	"github.com/0xsoniclabs/sonic/gossip/randao"
	"github.com/0xsoniclabs/sonic/integration/makefakegenesis"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/iblockproc"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/inter/validatorpk"
	"github.com/0xsoniclabs/sonic/logger"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/utils"
	"github.com/0xsoniclabs/sonic/valkeystore"
	"github.com/0xsoniclabs/sonic/valkeystore/encryption"
)

func TestConsensusCallback(t *testing.T) {

	for name, feature := range opera.GetAllHardForksInOrder() {
		t.Run(name+"/single_proposer", func(t *testing.T) {
			feature.SingleProposerBlockFormation = true
			testConsensusCallback(t, feature)
		})
		t.Run(name+"/distributed_proposer", func(t *testing.T) {
			feature.SingleProposerBlockFormation = false
			testConsensusCallback(t, feature)
		})
	}
}

func testConsensusCallback(t *testing.T, upgrades opera.Upgrades) {
	logger.SetTestMode(t)
	require := require.New(t)

	const rounds = 30

	const validatorsNum = 3

	env := newTestEnvWithUpgrades(2, validatorsNum, upgrades, t)
	t.Cleanup(func() {
		err := env.Close()
		require.NoError(err)
	})

	// save start balances
	balances := make([]*uint256.Int, validatorsNum)
	for i := range balances {
		balances[i] = env.State().GetBalance(env.Address(idx.ValidatorID(i + 1)))
	}

	for n := uint64(0); n < rounds; n++ {
		// transfers
		txs := make([]*types.Transaction, validatorsNum)
		for i := idx.Validator(0); i < validatorsNum; i++ {
			from := i % validatorsNum
			to := 0
			txs[i] = env.Transfer(idx.ValidatorID(from+1), idx.ValidatorID(to+1), utils.ToFtm(100))
		}
		tm := sameEpoch
		if n%10 == 0 {
			tm = nextEpoch
		}
		rr, err := env.ApplyTxs(tm, txs...)
		require.NoError(err)
		// subtract fees
		for i, r := range rr {
			fee := uint256.NewInt(0).Mul(new(uint256.Int).SetUint64(r.GasUsed), utils.BigIntToUint256Clamped(txs[i].GasPrice()))
			balances[i] = uint256.NewInt(0).Sub(balances[i], fee)
		}
		// balance movements
		balances[0].Add(balances[0], utils.ToFtmU256(200))
		balances[1].Sub(balances[1], utils.ToFtmU256(100))
		balances[2].Sub(balances[2], utils.ToFtmU256(100))
	}

	// check balances
	for i := range balances {
		require.Equal(
			balances[i],
			env.State().GetBalance(env.Address(idx.ValidatorID(i+1))),
			fmt.Sprintf("account%d", i),
		)
	}
}

func TestConsensusCallback_SingleProposer_HandlesBlockSkippingCorrectly(t *testing.T) {
	runPreAndPostCanto(t, opera.GetAllegroUpgrades(), testConsensusCallback_SingleProposer_HandlesBlockSkippingCorrectly)
}

func testConsensusCallback_SingleProposer_HandlesBlockSkippingCorrectly(t *testing.T, upgrades opera.Upgrades) {
	MaxEmptyBlockSkipPeriod := inter.Timestamp(10_000)

	tests := map[string]struct {
		lastBlockTime inter.Timestamp
		atroposTime   inter.Timestamp
		proposal      *inter.Proposal
		proposalTime  inter.Timestamp
		producesBlock bool
		blockTime     inter.Timestamp
	}{
		"no proposal, before max empty block skip period": {
			lastBlockTime: inter.Timestamp(1000),
			atroposTime:   inter.Timestamp(2000),
			proposal:      nil,
			producesBlock: false,
		},
		"no proposal, after max empty block skip period": {
			lastBlockTime: inter.Timestamp(1000),
			atroposTime:   inter.Timestamp(1000 + MaxEmptyBlockSkipPeriod + 1),
			proposal:      nil,
			producesBlock: true,
			blockTime:     inter.Timestamp(1000 + MaxEmptyBlockSkipPeriod + 1),
		},
		"empty proposal, before max empty block skip period": {
			lastBlockTime: inter.Timestamp(1000),
			atroposTime:   inter.Timestamp(2000),
			proposal:      &inter.Proposal{},
			producesBlock: false, // empty proposals are ignored
		},
		"empty proposal, after max empty block skip period": {
			lastBlockTime: inter.Timestamp(1000),
			atroposTime:   inter.Timestamp(1000 + MaxEmptyBlockSkipPeriod + 42),
			proposal:      &inter.Proposal{},
			proposalTime:  inter.Timestamp(1000 + MaxEmptyBlockSkipPeriod + 1),
			producesBlock: true, // an empty block is created, with the proposal time
			blockTime:     inter.Timestamp(1000 + MaxEmptyBlockSkipPeriod + 1),
		},
		"non-empty proposal, before max empty block skip period": {
			lastBlockTime: inter.Timestamp(1000),
			atroposTime:   inter.Timestamp(2000),
			proposal: &inter.Proposal{
				Transactions: []*types.Transaction{types.NewTx(&types.LegacyTx{})},
			},
			proposalTime:  inter.Timestamp(1500),
			producesBlock: true,
			blockTime:     inter.Timestamp(1500),
		},
		"non-empty proposal, after max empty block skip period": {
			lastBlockTime: inter.Timestamp(1000),
			atroposTime:   inter.Timestamp(1000 + MaxEmptyBlockSkipPeriod + 42),
			proposal: &inter.Proposal{
				Transactions: []*types.Transaction{types.NewTx(&types.LegacyTx{})},
			},
			proposalTime:  inter.Timestamp(1000 + MaxEmptyBlockSkipPeriod + 1),
			producesBlock: true,
			blockTime:     inter.Timestamp(1000 + MaxEmptyBlockSkipPeriod + 1),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			// Evaluate a confirmed block with a two events, one carrying the
			// proposal given in the test, the other being the atropos.

			// Create a store with an applied genesis.
			upgrades := upgrades
			upgrades.SingleProposerBlockFormation = true
			store := newInMemoryStoreWithGenesisData(t, upgrades, 1, 2)
			offset := store.GetLatestBlock().Time - test.lastBlockTime

			// Create the event carrying the proposal, if there is one.
			var events []*inter.EventPayload
			if test.proposal != nil {
				builder := inter.MutableEventPayload{}
				builder.SetVersion(3)
				builder.SetEpoch(2)
				builder.SetMedianTime(offset + test.proposalTime)
				if test.proposal != nil {
					proposal := *test.proposal
					// Fix some required fields in any proposal.
					proposal.Number = store.GetLatestBlockIndex() + 1
					proposal.ParentHash = store.GetLatestBlock().Hash()
					builder.SetPayload(inter.Payload{
						Proposal: &proposal,
					})
				}
				events = append(events, builder.Build())
			}

			// Create the atropos event of the current block.
			builder := inter.MutableEventPayload{}
			builder.SetVersion(3)
			builder.SetEpoch(2)
			builder.SetMedianTime(offset + test.atroposTime)
			atropos := builder.Build()
			events = append(events, atropos)

			// Publish the events in the store.
			for _, event := range events {
				store.SetEvent(event)
			}

			// Update the block and epoch state to match the test conditions.
			bs := store.GetBlockState()
			es := store.GetEpochState()
			es.Rules.Blocks.MaxEmptyBlockSkipPeriod = MaxEmptyBlockSkipPeriod
			store.SetBlockEpochState(bs, es)

			// Create the environment for the consensus callback cycle.
			ctrl := gomock.NewController(t)
			_any := gomock.Any()

			confirmedEventProcessor := blockproc.NewMockConfirmedEventsProcessor(ctrl)
			confirmedEventProcessor.EXPECT().Finalize(_any, _any).Return(iblockproc.BlockState{})
			confirmedEventProcessor.EXPECT().ProcessConfirmedEvent(_any).MaxTimes(2)

			eventsModule := blockproc.NewMockConfirmedEventsModule(ctrl)
			eventsModule.EXPECT().Start(_any, _any).Return(confirmedEventProcessor)

			proc := BlockProc{
				EventsModule: eventsModule,
			}
			evmModule := blockproc.NewMockEVM(ctrl)

			// If a block is produced, mocks for the block creation process
			// need to be set up. This is implicitly checking that the
			// expectation of whether a block is produced or not is correct.
			if test.producesBlock {
				sealer := blockproc.NewMockSealerProcessor(ctrl)
				sealer.EXPECT().EpochSealing().Return(false)

				sealerModule := blockproc.NewMockSealerModule(ctrl)
				sealerModule.EXPECT().Start(_any, _any, _any).Return(sealer)

				txListener := blockproc.NewMockTxListener(ctrl)
				txListener.EXPECT().Finalize().Return(iblockproc.BlockState{}).AnyTimes()

				txListenerModule := blockproc.NewMockTxListenerModule(ctrl)
				txListenerModule.EXPECT().Start(_any, _any, _any).Return(txListener)

				evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
				evmProcessor.EXPECT().Execute(_any, _any, _any).MinTimes(1)
				evmProcessor.EXPECT().Finalize().Return(&evmcore.EvmBlock{
					EvmHeader: evmcore.EvmHeader{
						BaseFee: big.NewInt(0),
						TxHash:  common.Hash{1, 2, 3},
					},
					Transactions: types.Transactions{},
				}, 0, nil, nil)

				evmModule.EXPECT().
					Start(_any, _any, _any, _any, _any, _any, _any, _any, _any, _any).
					DoAndReturn(func(_ idx.Block, blockTime inter.Timestamp, _ idx.Epoch, _, _, _, _, _, _, _ any) blockproc.EVMProcessor {
						require.Equal(t, offset+test.blockTime, blockTime)
						return evmProcessor
					})

				txTransactor := blockproc.NewMockTxTransactor(ctrl)
				txTransactor.EXPECT().PopInternalTxs(_any, _any, _any, _any, _any).Return(types.Transactions{}).AnyTimes()

				proc = BlockProc{
					EventsModule:     eventsModule,
					SealerModule:     sealerModule,
					TxListenerModule: txListenerModule,
					EVMModule:        evmModule,
					PreTxTransactor:  txTransactor,
					PostTxTransactor: txTransactor,
				}
			}

			// Create the worker group for running the callbacks.
			stop := make(chan struct{})
			var workerWaitGroup sync.WaitGroup
			workers := workers.New(&workerWaitGroup, stop, 1)
			workers.Start(1)
			defer func() {
				close(stop)
				workerWaitGroup.Wait()
			}()

			// Prepare the callback functions.
			var callbackWaitGroup sync.WaitGroup
			bootstrapping := false
			blockBusyFlag := uint32(0)
			emitters := []*emitter.Emitter{}
			beginBlock := consensusCallbackBeginBlockFn(
				workers, &callbackWaitGroup, &blockBusyFlag, store, NewLedger(store, evmModule, nil, false), proc, false, nil, &emitters, nil, &bootstrapping,
			)

			// Run a full consensus callback cycle for this block.
			callbacks := beginBlock(&lachesis.Block{
				Atropos: atropos.ID(),
			})
			for _, event := range events {
				callbacks.ApplyEvent(event)
			}
			callbacks.EndBlock()

			callbackWaitGroup.Wait()
		})
	}
}

// TestConsensusCallback_UsesBlockStartRulesAcrossEpochSealing verifies that a
// block which seals an epoch is processed using the network rules that were in
// effect at the start of the block, even though sealing the epoch installs a
// different set of rules into the epoch state.
//
// This is a regression test for the fix that captures a copy of the rules at
// the beginning of EndBlock (thisBlocksRules) instead of reading es.Rules
// directly: after SealEpoch reassigns es, the body of the block (the blockFn
// closure) must still observe the block's original rules.
//
// The observable signal is the size limit passed to EVMProcessor.Execute for
// the user transactions: with the Brio upgrade enabled the limit is the finite
// block-size budget, while without Brio it is math.MaxUint64. The block starts
// with Brio enabled and the sealed epoch disables it; therefore observing the
// finite, Brio-derived limit proves the start rules were used.
func TestConsensusCallback_UsesBlockStartRulesAcrossEpochSealing(t *testing.T) {
	runPreAndPostCanto(t, opera.GetBrioUpgrades(), testConsensusCallback_UsesBlockStartRulesAcrossEpochSealing)
}

func testConsensusCallback_UsesBlockStartRulesAcrossEpochSealing(t *testing.T, upgrades opera.Upgrades) {
	require := require.New(t)

	const maxEmptyBlockSkipPeriod = inter.Timestamp(10_000)

	// Start the block with the Brio rules enabled, using single-proposer mode.
	upgrades.SingleProposerBlockFormation = true
	store := newInMemoryStoreWithGenesisData(t, upgrades, 1, 2)

	// Beyond the skip period so the block is produced rather than skipped.
	blockTime := store.GetLatestBlock().Time + maxEmptyBlockSkipPeriod + 1

	// Create an event carrying a (valid, empty) proposal for the next block,
	// plus the atropos event of the block.
	proposalBuilder := inter.MutableEventPayload{}
	proposalBuilder.SetVersion(3)
	proposalBuilder.SetEpoch(2)
	proposalBuilder.SetMedianTime(blockTime)
	proposalBuilder.SetPayload(inter.Payload{
		Proposal: &inter.Proposal{
			Number:     store.GetLatestBlockIndex() + 1,
			ParentHash: store.GetLatestBlock().Hash(),
		},
	})
	proposalEvent := proposalBuilder.Build()

	atroposBuilder := inter.MutableEventPayload{}
	atroposBuilder.SetVersion(3)
	atroposBuilder.SetEpoch(2)
	atroposBuilder.SetMedianTime(blockTime)
	atropos := atroposBuilder.Build()

	events := []*inter.EventPayload{proposalEvent, atropos}
	for _, event := range events {
		store.SetEvent(event)
	}

	// Update block and epoch state to match the test conditions.
	bs := store.GetBlockState()
	es := store.GetEpochState()
	es.Rules.Blocks.MaxEmptyBlockSkipPeriod = maxEmptyBlockSkipPeriod
	store.SetBlockEpochState(bs, es)

	// The epoch state installed by sealing the epoch deliberately uses a
	// different set of rules than the block started with: Brio is disabled.
	sealedEpochState := store.GetEpochState().Copy()
	sealedEpochState.Rules.Upgrades.Brio = false

	ctrl := gomock.NewController(t)
	_any := gomock.Any()

	confirmedEventProcessor := blockproc.NewMockConfirmedEventsProcessor(ctrl)
	confirmedEventProcessor.EXPECT().Finalize(_any, _any).Return(iblockproc.BlockState{})
	confirmedEventProcessor.EXPECT().ProcessConfirmedEvent(_any).AnyTimes()
	eventsModule := blockproc.NewMockConfirmedEventsModule(ctrl)
	eventsModule.EXPECT().Start(_any, _any).Return(confirmedEventProcessor)

	// Record the size limit of every EVMProcessor.Execute call.
	var mu sync.Mutex
	var executeSizeLimits []uint64
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	evmProcessor.EXPECT().Execute(_any, _any, _any).
		DoAndReturn(func(_ types.Transactions, _ uint64, sizeLimit uint64) evmcore.ProcessSummary {
			mu.Lock()
			defer mu.Unlock()
			executeSizeLimits = append(executeSizeLimits, sizeLimit)
			return evmcore.ProcessSummary{}
		}).MinTimes(1)
	evmProcessor.EXPECT().Finalize().Return(&evmcore.EvmBlock{
		EvmHeader: evmcore.EvmHeader{
			BaseFee: big.NewInt(0),
			TxHash:  common.Hash{1, 2, 3},
		},
		Transactions: types.Transactions{},
	}, 0, nil, nil)
	evmModule := blockproc.NewMockEVM(ctrl)
	evmModule.EXPECT().Start(_any, _any, _any, _any, _any, _any, _any, _any, _any, _any).Return(evmProcessor)

	// Sealer reports that this block seals the epoch and returns the sealed
	// epoch state carrying the changed rules.
	sealer := blockproc.NewMockSealerProcessor(ctrl)
	sealer.EXPECT().EpochSealing().Return(true)
	sealer.EXPECT().Update(_any, _any)
	sealer.EXPECT().SealEpoch(_any, _any, _any).
		Return(iblockproc.BlockState{}, sealedEpochState)
	sealerModule := blockproc.NewMockSealerModule(ctrl)
	sealerModule.EXPECT().Start(_any, _any, _any).Return(sealer)

	txListener := blockproc.NewMockTxListener(ctrl)
	txListener.EXPECT().Finalize().Return(iblockproc.BlockState{}).AnyTimes()
	txListener.EXPECT().Update(_any, _any).AnyTimes()
	txListener.EXPECT().OnNewReceipt(_any, _any, _any, _any, _any).AnyTimes()
	txListenerModule := blockproc.NewMockTxListenerModule(ctrl)
	txListenerModule.EXPECT().Start(_any, _any, _any).Return(txListener)

	txTransactor := blockproc.NewMockTxTransactor(ctrl)
	txTransactor.EXPECT().PopInternalTxs(_any, _any, _any, _any, _any).
		Return(types.Transactions{}).AnyTimes()

	proc := BlockProc{
		EventsModule:     eventsModule,
		SealerModule:     sealerModule,
		TxListenerModule: txListenerModule,
		EVMModule:        evmModule,
		PreTxTransactor:  txTransactor,
		PostTxTransactor: txTransactor,
	}

	// Worker group running the (possibly asynchronous) block processing.
	stop := make(chan struct{})
	var workerWaitGroup sync.WaitGroup
	workers := workers.New(&workerWaitGroup, stop, 1)
	workers.Start(1)
	defer func() {
		close(stop)
		workerWaitGroup.Wait()
	}()

	var callbackWaitGroup sync.WaitGroup
	bootstrapping := false
	blockBusyFlag := uint32(0)
	emitters := []*emitter.Emitter{}
	beginBlock := consensusCallbackBeginBlockFn(
		workers, &callbackWaitGroup, &blockBusyFlag, store, NewLedger(store, evmModule, nil, false), proc, false, nil, &emitters, nil, &bootstrapping,
	)

	callbacks := beginBlock(&lachesis.Block{Atropos: atropos.ID()})
	for _, event := range events {
		callbacks.ApplyEvent(event)
	}
	callbacks.EndBlock()
	callbackWaitGroup.Wait()

	// The user-transaction execution must use the Brio block-size limit derived
	// from the block's start rules. With the buggy (post-seal) rules Brio would
	// be disabled and every Execute call would use math.MaxUint64 instead.
	mu.Lock()
	defer mu.Unlock()
	wantBrioSizeLimit := uint64(params.MaxBlockSize - rlpEncodedMaxHeaderSizeInBytes)
	require.Contains(executeSizeLimits, wantBrioSizeLimit,
		"user transactions must be executed with the block's start rules (Brio enabled), got size limits %v", executeSizeLimits)
}

func TestConsensusCallback_UsesLedgerFromTheBlockAfterTheOneEnablingCanto(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetBrioUpgrades(), 1, 2)

	// Let the next block seal the epoch and enable Canto.
	bs, es := store.GetBlockState(), store.GetEpochState()
	rules := es.Rules.Copy()
	rules.Upgrades.Canto = true
	bs.DirtyRules = &rules
	bs.AdvanceEpochs = 1
	store.SetBlockEpochState(bs, es)

	// Any ledger call without an expectation fails the test.
	ledger := NewMockLedger(gomock.NewController(t))

	beginBlock := consensusCallbackBeginBlockFn(
		nil, new(sync.WaitGroup), new(uint32), store, ledger, DefaultBlockProc(), false, nil, &[]*emitter.Emitter{}, nil, new(bool),
	)

	// Produces an empty block, late enough not to be skipped.
	produceBlock := func() {
		number := store.GetLatestBlockIndex() + 1
		atroposBuilder := inter.MutableEventPayload{}
		atroposBuilder.SetCreator(1)
		atroposBuilder.SetMedianTime(store.GetBlockState().LastBlock.Time +
			store.GetEpochState().Rules.Blocks.MaxEmptyBlockSkipPeriod + 1)
		atropos := atroposBuilder.Build()

		callbacks := beginBlock(&lachesis.Block{Atropos: atropos.ID()})
		callbacks.ApplyEvent(atropos)
		callbacks.EndBlock()
		require.Equal(t, number, store.GetLatestBlockIndex())
	}

	produceBlock()
	require.True(t, store.GetEpochState().Rules.Upgrades.Canto)

	ledger.EXPECT().Head().DoAndReturn(NewLedger(store, evmmodule.New(), nil, false).Head)
	produceBlock()
}

func TestConsensusCallback_SealingFromCantoOn_TakesTheNextRulesFromTheContract(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetCantoUpgrades(), 1, 2)
	inContract := store.GetEpochState().Rules.Economy.BlockMissedSlack

	// Let the next block seal the epoch, with rules differing from the contract's.
	bs, es := store.GetBlockState(), store.GetEpochState()
	es.Rules.Economy.BlockMissedSlack++
	bs.AdvanceEpochs = 1
	store.SetBlockEpochState(bs, es)

	beginBlock := consensusCallbackBeginBlockFn(
		nil, new(sync.WaitGroup), new(uint32), store, NewLedger(store, evmmodule.New(), nil, false), DefaultBlockProc(), false, nil, &[]*emitter.Emitter{}, nil, new(bool),
	)
	atroposBuilder := inter.MutableEventPayload{}
	atroposBuilder.SetCreator(1)
	atroposBuilder.SetMedianTime(bs.LastBlock.Time + es.Rules.Blocks.MaxEmptyBlockSkipPeriod + 1)
	atropos := atroposBuilder.Build()
	callbacks := beginBlock(&lachesis.Block{Atropos: atropos.ID()})
	callbacks.ApplyEvent(atropos)
	callbacks.EndBlock()

	require.Equal(t, inContract, store.GetEpochState().Rules.Economy.BlockMissedSlack)
}

func TestConsensusCallback_BeginsBlockWithParamsFromConsensusAndLogsToTxListener(t *testing.T) {
	upgrades := opera.GetCantoUpgrades()
	upgrades.SingleProposerBlockFormation = true
	store := newInMemoryStoreWithGenesisData(t, upgrades, 1, 2)
	es := store.GetEpochState()
	es.Rules.Blocks.MaxEmptyBlockSkipPeriod = 0
	store.SetBlockEpochState(store.GetBlockState(), es)

	// The atropos carries an empty proposal one second after the head, so that
	// the user gas limit stays below the block gas limit.
	parent := store.GetLatestBlock()
	blockTime := parent.Time + inter.Timestamp(time.Second)
	builder := inter.MutableEventPayload{}
	builder.SetVersion(3)
	builder.SetEpoch(es.Epoch)
	builder.SetCreator(1)
	builder.SetMedianTime(blockTime)
	builder.SetPayload(inter.Payload{Proposal: &inter.Proposal{
		Number:     idx.Block(parent.Number + 1),
		ParentHash: parent.Hash(),
	}})
	atropos := builder.Build()
	store.SetEvent(atropos)

	// The proposal carries no valid randao reveal, so the event-derived one is used.
	want := BlockParams{
		Time:                     blockTime,
		Epoch:                    es.Epoch,
		PrevRandao:               computePrevRandao([]hash.Event{atropos.ID()}),
		GasLimit:                 es.Rules.Blocks.MaxBlockGas,
		UserTransactionsGasLimit: inter.GetEffectiveGasLimit(time.Second, es.Rules.Economy.ShortGasPower.AllocPerSec, es.Rules.Blocks.MaxBlockGas),
		Rules:                    es.Rules,
	}

	ctrl := gomock.NewController(t)
	realHead, err := NewLedger(store, evmmodule.New(), nil, false).Head()
	require.NoError(t, err)
	newLog := &core_types.Log{}
	head := NewMockHead(ctrl)
	head.EXPECT().Block().Return(realHead.Block())
	head.EXPECT().BeginBlock(want, gomock.Any()).DoAndReturn(
		func(params BlockParams, onNewLog func(*core_types.Log)) (ExecutingBlock, error) {
			onNewLog(newLog)
			return realHead.BeginBlock(params, onNewLog)
		})
	ledger := NewMockLedger(ctrl)
	ledger.EXPECT().Head().Return(head, nil)

	// The empty block runs no transactions, so the only log is the one emitted above.
	txListener := blockproc.NewMockTxListener(ctrl)
	txListener.EXPECT().OnNewLog(newLog)
	txListener.EXPECT().Finalize().Return(store.GetBlockState()).Times(2)
	txListenerModule := blockproc.NewMockTxListenerModule(ctrl)
	txListenerModule.EXPECT().Start(gomock.Any(), gomock.Any(), gomock.Any()).Return(txListener)
	proc := DefaultBlockProc()
	proc.TxListenerModule = txListenerModule

	// The block is finished on the worker pool because it has confirmed events.
	stop := make(chan struct{})
	defer close(stop)
	tasks := workers.New(new(sync.WaitGroup), stop, 1)
	tasks.Start(1)

	var wg sync.WaitGroup
	beginBlock := consensusCallbackBeginBlockFn(
		tasks, &wg, new(uint32), store, ledger, proc, false, nil, &[]*emitter.Emitter{}, nil, new(bool),
	)
	callbacks := beginBlock(&lachesis.Block{Atropos: atropos.ID()})
	callbacks.ApplyEvent(atropos)
	callbacks.EndBlock()
	wg.Wait()
}

// TestConsensusCallback_UsesBlockStartRulesForReceiptOriginTracking verifies
// that the receipt origin tracking performed at the end of block processing
// uses the network rules in effect at the start of the block, even though
// sealing the epoch installs a different set of rules.
//
// This is a regression test for the same fix as
// TestConsensusCallback_UsesBlockStartRulesAcrossEpochSealing, targeting the
// other rule-dependent site inside the blockFn closure: origin tracking is only
// performed when the Brio upgrade is enabled. With Brio, a receipt's transaction
// is resolved to the transaction that caused it (via the CausedBy map), and the
// originator reported to the TxListener is the creator of the event containing
// that origin transaction. Without Brio, the receipt's own transaction is used.
//
// The block starts with Brio enabled and the sealed epoch disables it. The
// origin transaction is carried by an event created by validator 1, while the
// receipt's own transaction is not part of any event. Therefore observing
// validator 1 as the reported originator proves the start rules were used; the
// buggy (post-seal) behavior would report validator 0.
func TestConsensusCallback_UsesBlockStartRulesForReceiptOriginTracking(t *testing.T) {
	runPreAndPostCanto(t, opera.GetBrioUpgrades(), testConsensusCallback_UsesBlockStartRulesForReceiptOriginTracking)
}

func testConsensusCallback_UsesBlockStartRulesForReceiptOriginTracking(t *testing.T, upgrades opera.Upgrades) {
	require := require.New(t)

	const maxEmptyBlockSkipPeriod = inter.Timestamp(10_000)

	const originCreator = idx.ValidatorID(1)

	// Start the block with the Brio rules enabled, using single-proposer mode.
	upgrades.SingleProposerBlockFormation = true
	store := newInMemoryStoreWithGenesisData(t, upgrades, 1, 2)
	blockTime := store.GetLatestBlock().Time + maxEmptyBlockSkipPeriod + 1

	// The origin transaction is carried (via the block proposal) by a confirmed
	// event created by validator 1; the receipt's own transaction is not part of
	// any event.
	originTx := types.NewTx(&types.LegacyTx{Nonce: 1})
	receiptTx := types.NewTx(&types.LegacyTx{Nonce: 2})

	// An event carrying a proposal with the origin transaction, created by
	// validator 1.
	originBuilder := inter.MutableEventPayload{}
	originBuilder.SetVersion(3)
	originBuilder.SetEpoch(2)
	originBuilder.SetMedianTime(blockTime)
	originBuilder.SetCreator(originCreator)
	originBuilder.SetPayload(inter.Payload{
		Proposal: &inter.Proposal{
			Number:       store.GetLatestBlockIndex() + 1,
			ParentHash:   store.GetLatestBlock().Hash(),
			Transactions: types.Transactions{originTx},
		},
	})
	originEvent := originBuilder.Build()

	// The atropos event of the block.
	atroposBuilder := inter.MutableEventPayload{}
	atroposBuilder.SetVersion(3)
	atroposBuilder.SetEpoch(2)
	atroposBuilder.SetMedianTime(blockTime)
	atropos := atroposBuilder.Build()

	events := []*inter.EventPayload{originEvent, atropos}
	for _, event := range events {
		store.SetEvent(event)
	}

	bs := store.GetBlockState()
	es := store.GetEpochState()
	es.Rules.Blocks.MaxEmptyBlockSkipPeriod = maxEmptyBlockSkipPeriod
	store.SetBlockEpochState(bs, es)

	// Sealing the epoch installs rules with Brio disabled.
	sealedEpochState := store.GetEpochState().Copy()
	sealedEpochState.Rules.Upgrades.Brio = false

	ctrl := gomock.NewController(t)
	_any := gomock.Any()

	confirmedEventProcessor := blockproc.NewMockConfirmedEventsProcessor(ctrl)
	confirmedEventProcessor.EXPECT().Finalize(_any, _any).Return(iblockproc.BlockState{})
	confirmedEventProcessor.EXPECT().ProcessConfirmedEvent(_any).AnyTimes()
	eventsModule := blockproc.NewMockConfirmedEventsModule(ctrl)
	eventsModule.EXPECT().Start(_any, _any).Return(confirmedEventProcessor)

	// The user-transaction execution reports that receiptTx was caused by
	// originTx. This mapping is only consulted when Brio is enabled.
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	evmProcessor.EXPECT().Execute(_any, _any, _any).
		Return(evmcore.ProcessSummary{
			CausedBy: map[common.Hash]common.Hash{
				receiptTx.Hash(): originTx.Hash(),
			},
		}).AnyTimes()
	evmProcessor.EXPECT().Finalize().Return(&evmcore.EvmBlock{
		EvmHeader: evmcore.EvmHeader{
			BaseFee: big.NewInt(0),
			TxHash:  common.Hash{1, 2, 3},
		},
		Transactions: types.Transactions{receiptTx},
	}, 0, types.Receipts{
		&types.Receipt{TxHash: receiptTx.Hash(), Status: 1},
	}, nil)
	evmModule := blockproc.NewMockEVM(ctrl)
	evmModule.EXPECT().Start(_any, _any, _any, _any, _any, _any, _any, _any, _any, _any).Return(evmProcessor)

	sealer := blockproc.NewMockSealerProcessor(ctrl)
	sealer.EXPECT().EpochSealing().Return(true)
	sealer.EXPECT().Update(_any, _any)
	sealer.EXPECT().SealEpoch(_any, _any, _any).
		Return(iblockproc.BlockState{}, sealedEpochState)
	sealerModule := blockproc.NewMockSealerModule(ctrl)
	sealerModule.EXPECT().Start(_any, _any, _any).Return(sealer)

	// Capture the originator reported to the TxListener for the single receipt.
	var mu sync.Mutex
	var reportedOriginators []idx.ValidatorID
	txListener := blockproc.NewMockTxListener(ctrl)
	txListener.EXPECT().Finalize().Return(iblockproc.BlockState{}).AnyTimes()
	txListener.EXPECT().Update(_any, _any).AnyTimes()
	txListener.EXPECT().OnNewReceipt(_any, _any, _any, _any, _any).
		Do(func(_ *types.Transaction, _ *types.Receipt, originator idx.ValidatorID, _, _ *big.Int) {
			mu.Lock()
			defer mu.Unlock()
			reportedOriginators = append(reportedOriginators, originator)
		}).AnyTimes()
	txListenerModule := blockproc.NewMockTxListenerModule(ctrl)
	txListenerModule.EXPECT().Start(_any, _any, _any).Return(txListener)

	txTransactor := blockproc.NewMockTxTransactor(ctrl)
	txTransactor.EXPECT().PopInternalTxs(_any, _any, _any, _any, _any).
		Return(types.Transactions{}).AnyTimes()

	proc := BlockProc{
		EventsModule:     eventsModule,
		SealerModule:     sealerModule,
		TxListenerModule: txListenerModule,
		EVMModule:        evmModule,
		PreTxTransactor:  txTransactor,
		PostTxTransactor: txTransactor,
	}

	stop := make(chan struct{})
	var workerWaitGroup sync.WaitGroup
	workers := workers.New(&workerWaitGroup, stop, 1)
	workers.Start(1)
	defer func() {
		close(stop)
		workerWaitGroup.Wait()
	}()

	var callbackWaitGroup sync.WaitGroup
	bootstrapping := false
	blockBusyFlag := uint32(0)
	emitters := []*emitter.Emitter{}
	beginBlock := consensusCallbackBeginBlockFn(
		workers, &callbackWaitGroup, &blockBusyFlag, store, NewLedger(store, evmModule, nil, false), proc, false, nil, &emitters, nil, &bootstrapping,
	)

	callbacks := beginBlock(&lachesis.Block{Atropos: atropos.ID()})
	for _, event := range events {
		callbacks.ApplyEvent(event)
	}
	callbacks.EndBlock()
	callbackWaitGroup.Wait()

	// With the block's start rules (Brio enabled), the receipt is attributed to
	// the origin transaction's event creator. With the buggy (post-seal) rules,
	// Brio would be disabled, origin tracking skipped, and validator 0 reported.
	mu.Lock()
	defer mu.Unlock()
	require.Equal([]idx.ValidatorID{originCreator}, reportedOriginators,
		"receipt origin must be tracked using the block's start rules (Brio enabled)")
}

// TestConsensusCallback_AppliesTransactionPriorities verifies that block
// processing runs the priority ordering step on the transactions of the block.
//
// The block is formed from a proposal listing the prioritized transaction last,
// while the priority registry deployed in the genesis state registers its sender
// with a non-zero priority level. Observing the prioritized transaction first in
// the transactions handed to the EVM processor proves the ordering step ran, and
// that its result is what gets executed.
func TestConsensusCallback_AppliesTransactionPriorities(t *testing.T) {
	runPreAndPostCanto(t, opera.GetBrioUpgrades(), testConsensusCallback_AppliesTransactionPriorities)
}

func testConsensusCallback_AppliesTransactionPriorities(t *testing.T, upgrades opera.Upgrades) {
	require := require.New(t)

	upgrades.SingleProposerBlockFormation = true
	upgrades.TransactionPriorities = true

	signer := types.LatestSignerForChainID(
		new(big.Int).SetUint64(opera.FakeNetRules(upgrades).NetworkID),
	)
	plainTx := makeSignedTx(t, signer)
	prioritizedTx := makeSignedTx(t, signer)
	prioritizedSender, err := types.Sender(signer, prioritizedTx)
	require.NoError(err)

	// Unlike the genesis of newInMemoryStoreWithGenesisData, the JSON genesis
	// lets the test add the sender's priority to the registry.
	jsonGenesis := makefakegenesis.GenerateFakeJsonGenesis(upgrades, []uint64{genesisStake})
	jsonGenesis.Accounts = append(jsonGenesis.Accounts, makefakegenesis.Account{
		Name:    "PriorityRegistryConfiguration",
		Address: registry.GetAddress(),
		Storage: map[common.Hash]common.Hash{
			senderPriorityStorageSlot(prioritizedSender): packSenderPriority(1, 0, 1),
		},
	})
	genesisStore, err := makefakegenesis.ApplyGenesisJson(jsonGenesis, t.TempDir())
	require.NoError(err)

	store, err := NewMemStore(t)
	require.NoError(err)
	t.Cleanup(func() {
		require.NoError(store.Close())
	})
	require.NoError(store.ApplyGenesis(genesisStore.Genesis()))

	// A single event serving as both the atropos and the proposal of the block.
	// The single-proposer mode places the transactions in the block as given,
	// independent of the base ordering computed by the scrambler.
	lastBlock := store.GetBlockState().LastBlock
	builder := inter.MutableEventPayload{}
	builder.SetVersion(3)
	builder.SetEpoch(store.GetEpochState().Epoch)
	builder.SetPayload(inter.Payload{
		Proposal: &inter.Proposal{
			Number:       lastBlock.Idx + 1,
			ParentHash:   store.GetBlock(lastBlock.Idx).Hash(),
			Transactions: types.Transactions{plainTx, prioritizedTx},
		},
	})
	event := builder.Build()
	store.SetEvent(event)

	ctrl := gomock.NewController(t)
	_any := gomock.Any()

	confirmedEventProcessor := blockproc.NewMockConfirmedEventsProcessor(ctrl)
	confirmedEventProcessor.EXPECT().ProcessConfirmedEvent(_any)
	confirmedEventProcessor.EXPECT().Finalize(_any, _any).Return(iblockproc.BlockState{})
	eventsModule := blockproc.NewMockConfirmedEventsModule(ctrl)
	eventsModule.EXPECT().Start(_any, _any).Return(confirmedEventProcessor)

	// Record the transactions handed to the EVM processor. The internal
	// transaction batches are empty, so this collects the user transactions.
	var executedTxs types.Transactions
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	evmProcessor.EXPECT().Execute(_any, _any, _any).
		DoAndReturn(func(txs types.Transactions, _ uint64, _ uint64) evmcore.ProcessSummary {
			executedTxs = append(executedTxs, txs...)
			return evmcore.ProcessSummary{}
		}).AnyTimes()
	evmProcessor.EXPECT().Finalize().Return(&evmcore.EvmBlock{
		EvmHeader: evmcore.EvmHeader{
			BaseFee: big.NewInt(0),
			TxHash:  common.Hash{1, 2, 3},
		},
		// A transaction list, as required for caching the block.
		Transactions: types.Transactions{},
	}, 0, nil, nil)
	evmModule := blockproc.NewMockEVM(ctrl)
	evmModule.EXPECT().Start(_any, _any, _any, _any, _any, _any, _any, _any, _any, _any).Return(evmProcessor)

	sealer := blockproc.NewMockSealerProcessor(ctrl)
	sealer.EXPECT().EpochSealing().Return(false)
	sealerModule := blockproc.NewMockSealerModule(ctrl)
	sealerModule.EXPECT().Start(_any, _any, _any).Return(sealer)

	txListener := blockproc.NewMockTxListener(ctrl)
	txListener.EXPECT().Finalize().Return(iblockproc.BlockState{}).AnyTimes()
	txListenerModule := blockproc.NewMockTxListenerModule(ctrl)
	txListenerModule.EXPECT().Start(_any, _any, _any).Return(txListener)

	txTransactor := blockproc.NewMockTxTransactor(ctrl)
	txTransactor.EXPECT().PopInternalTxs(_any, _any, _any, _any, _any).
		Return(types.Transactions{}).Times(2)

	proc := BlockProc{
		EventsModule:     eventsModule,
		SealerModule:     sealerModule,
		TxListenerModule: txListenerModule,
		EVMModule:        evmModule,
		PreTxTransactor:  txTransactor,
		PostTxTransactor: txTransactor,
	}

	// Worker group running the (possibly asynchronous) block processing.
	stop := make(chan struct{})
	var workerWaitGroup sync.WaitGroup
	workers := workers.New(&workerWaitGroup, stop, 1)
	workers.Start(1)
	defer func() {
		close(stop)
		workerWaitGroup.Wait()
	}()

	var callbackWaitGroup sync.WaitGroup
	bootstrapping := false
	blockBusyFlag := uint32(0)
	emitters := []*emitter.Emitter{}
	beginBlock := consensusCallbackBeginBlockFn(
		workers, &callbackWaitGroup, &blockBusyFlag, store, NewLedger(store, evmModule, nil, false), proc, false, nil, &emitters, nil, &bootstrapping,
	)

	callbacks := beginBlock(&lachesis.Block{Atropos: event.ID()})
	callbacks.ApplyEvent(event)
	callbacks.EndBlock()
	callbackWaitGroup.Wait()

	// The prioritized transaction is hoisted ahead of the plain one, overriding
	// the order of the proposal.
	require.Equal(types.Transactions{prioritizedTx, plainTx}, executedTxs)
}

func TestConsensusCallback_InconsistentHead_TerminatesProcess(t *testing.T) {
	const envChild = "SONIC_TEST_LEDGER_FAILURE_CHILD"
	tests := map[string]struct {
		setup            func(store *Store)
		message          string
		txListenerStarts int
	}{
		"head block missing from store": {
			setup: func(store *Store) {
				bs := store.GetBlockState()
				bs.LastBlock.Idx++
				store.SetBlockEpochState(bs, store.GetEpochState())
			},
			message: "Failed to read the ledger head",
		},
		"head does not match the block state": {
			setup: func(store *Store) {
				bs := store.GetBlockState()
				bs.LastBlock.Idx++
				store.SetBlock(bs.LastBlock.Idx, inter.NewBlockBuilder().
					WithNumber(uint64(bs.LastBlock.Idx)).
					Build())
				store.SetBlockEpochState(bs, store.GetEpochState())
			},
			message: "Ledger head does not match the block state",
		},
		"live state of the head cannot be opened": {
			setup: func(store *Store) {
				number := store.GetLatestBlockIndex()
				store.SetBlock(number, inter.NewBlockBuilder().
					WithNumber(uint64(number)).
					WithStateRoot(common.Hash{1}).
					Build())
			},
			message:          "unexpected state root",
			txListenerStarts: 1,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			if os.Getenv(envChild) == "1" {
				log.SetDefault(log.NewLogger(log.NewTerminalHandlerWithLevel(os.Stderr, log.LevelCrit, false)))
				store := newInMemoryStoreWithGenesisData(t, opera.GetCantoUpgrades(), 1, 2)
				es := store.GetEpochState()
				es.Rules.Blocks.MaxEmptyBlockSkipPeriod = 0
				store.SetBlockEpochState(store.GetBlockState(), es)

				ctrl := gomock.NewController(t)
				_any := gomock.Any()
				eventProcessor := blockproc.NewMockConfirmedEventsProcessor(ctrl)
				eventProcessor.EXPECT().ProcessConfirmedEvent(_any)
				eventProcessor.EXPECT().Finalize(_any, _any).Return(store.GetBlockState())
				eventsModule := blockproc.NewMockConfirmedEventsModule(ctrl)
				eventsModule.EXPECT().Start(_any, _any).Return(eventProcessor)
				txListenerModule := blockproc.NewMockTxListenerModule(ctrl)
				txListenerModule.EXPECT().Start(_any, _any, _any).Times(test.txListenerStarts)

				atroposBuilder := inter.MutableEventPayload{}
				atroposBuilder.SetVersion(3)
				atroposBuilder.SetEpoch(es.Epoch)
				atropos := atroposBuilder.Build()

				var wg sync.WaitGroup
				bootstrapping := false
				blockBusyFlag := uint32(0)
				emitters := []*emitter.Emitter{}
				beginBlock := consensusCallbackBeginBlockFn(
					nil, &wg, &blockBusyFlag, store, NewLedger(store, evmmodule.New(), nil, false), BlockProc{EventsModule: eventsModule, TxListenerModule: txListenerModule}, false, nil, &emitters, nil, &bootstrapping,
				)
				callbacks := beginBlock(&lachesis.Block{Atropos: atropos.ID()})
				callbacks.ApplyEvent(atropos)
				test.setup(store)
				callbacks.EndBlock()
				// reached only if log.Crit did not terminate the process
				os.Exit(2)
			}

			cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
			cmd.Env = append(os.Environ(), envChild+"=1")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			err := cmd.Run()

			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr)
			require.Equal(t, 1, exitErr.ExitCode())
			require.Contains(t, stderr.String(), test.message)
		})
	}
}

func TestConsensusCallback_FailedFinalize_TerminatesProcess(t *testing.T) {
	const envChild = "SONIC_TEST_FINALIZE_FAILURE_CHILD"
	runPreAndPostCanto(t, opera.GetBrioUpgrades(), func(t *testing.T, upgrades opera.Upgrades) {
		if os.Getenv(envChild) == "1" {
			log.SetDefault(log.NewLogger(log.NewTerminalHandlerWithLevel(os.Stderr, log.LevelCrit, false)))
			store := newInMemoryStoreWithGenesisData(t, upgrades, 1, 2)
			es := store.GetEpochState()
			es.Rules.Blocks.MaxEmptyBlockSkipPeriod = 0
			store.SetBlockEpochState(store.GetBlockState(), es)

			ctrl := gomock.NewController(t)
			_any := gomock.Any()
			eventProcessor := blockproc.NewMockConfirmedEventsProcessor(ctrl)
			eventProcessor.EXPECT().ProcessConfirmedEvent(_any)
			eventProcessor.EXPECT().Finalize(_any, _any).Return(store.GetBlockState())
			eventsModule := blockproc.NewMockConfirmedEventsModule(ctrl)
			eventsModule.EXPECT().Start(_any, _any).Return(eventProcessor)
			sealer := blockproc.NewMockSealerProcessor(ctrl)
			sealer.EXPECT().EpochSealing()
			sealerModule := blockproc.NewMockSealerModule(ctrl)
			sealerModule.EXPECT().Start(_any, _any, _any).Return(sealer)
			txListener := blockproc.NewMockTxListener(ctrl)
			txListener.EXPECT().Finalize()
			txListenerModule := blockproc.NewMockTxListenerModule(ctrl)
			txListenerModule.EXPECT().Start(_any, _any, _any).Return(txListener)
			txTransactor := blockproc.NewMockTxTransactor(ctrl)
			txTransactor.EXPECT().PopInternalTxs(_any, _any, _any, _any, _any).Times(2)
			evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
			evmProcessor.EXPECT().Execute(_any, _any, _any).Times(3)
			evmProcessor.EXPECT().Finalize().Return(nil, 0, nil, fmt.Errorf("injected error"))
			evmModule := blockproc.NewMockEVM(ctrl)
			evmModule.EXPECT().Start(_any, _any, _any, _any, _any, _any, _any, _any, _any, _any).Return(evmProcessor)
			proc := BlockProc{
				EventsModule:     eventsModule,
				SealerModule:     sealerModule,
				TxListenerModule: txListenerModule,
				EVMModule:        evmModule,
				PreTxTransactor:  txTransactor,
				PostTxTransactor: txTransactor,
			}

			atroposBuilder := inter.MutableEventPayload{}
			atroposBuilder.SetVersion(3)
			atroposBuilder.SetEpoch(es.Epoch)
			atropos := atroposBuilder.Build()

			var wg sync.WaitGroup
			bootstrapping := false
			blockBusyFlag := uint32(0)
			emitters := []*emitter.Emitter{}
			beginBlock := consensusCallbackBeginBlockFn(
				nil, &wg, &blockBusyFlag, store, NewLedger(store, evmModule, nil, false), proc, false, nil, &emitters, nil, &bootstrapping,
			)
			callbacks := beginBlock(&lachesis.Block{Atropos: atropos.ID()})
			callbacks.ApplyEvent(atropos)
			callbacks.EndBlock()
			// reached only if log.Crit did not terminate the process
			os.Exit(2)
		}

		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
		cmd.Env = append(os.Environ(), envChild+"=1")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()

		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
		require.Equal(t, 1, exitErr.ExitCode())
		require.Contains(t, stderr.String(), "Failed to finalize block")
		require.Contains(t, stderr.String(), "injected error")
	})
}

func TestConsensusCallback_SkippedBlock_OpensLiveStateOnlyBeforeCanto(t *testing.T) {
	tests := map[string]struct {
		upgrades   opera.Upgrades
		wantOpened bool
	}{
		"Brio":  {upgrades: opera.GetBrioUpgrades(), wantOpened: true},
		"Canto": {upgrades: opera.GetCantoUpgrades()},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			store := newInMemoryStoreWithGenesisData(t, test.upgrades, 1, 2)
			beginBlock := consensusCallbackBeginBlockFn(
				nil, new(sync.WaitGroup), new(uint32), store, NewLedger(store, evmmodule.New(), nil, false), DefaultBlockProc(), false, nil, &[]*emitter.Emitter{}, nil, new(bool),
			)

			// Opening the live state on a missing EVM store panics.
			evm := store.evm
			store.evm = nil
			defer func() { store.evm = evm }()

			// Without the Atropos being applied, the block is skipped.
			produceSkippedBlock := func() {
				callbacks := beginBlock(&lachesis.Block{Atropos: hash.Event{1}})
				require.Nil(t, callbacks.EndBlock())
			}
			if test.wantOpened {
				require.PanicsWithError(t, "runtime error: invalid memory address or nil pointer dereference", produceSkippedBlock)
			} else {
				require.NotPanics(t, produceSkippedBlock)
			}
		})
	}
}

func TestEventChecksAndBlockProcessing_HandlesProposalWithNonPermissibleTransaction(t *testing.T) {
	runPreAndPostCanto(t, opera.GetBrioUpgrades(), testEventChecksAndBlockProcessing_HandlesProposalWithNonPermissibleTransaction)
}

func testEventChecksAndBlockProcessing_HandlesProposalWithNonPermissibleTransaction(t *testing.T, upgrades opera.Upgrades) {
	upgrades.SingleProposerBlockFormation = true
	env := newTestEnvWithUpgrades(2, 1, upgrades, t)
	t.Cleanup(func() { require.NoError(t, env.Close()) })

	store := env.store
	rules := store.GetRules()
	signer := env.EthAPI.signer

	permissibleTx := makeSignedTx(t, signer)
	nonPermissibleTx := makeSignedSetCodeTxWithoutAuthorizations(t, signer, rules.NetworkID)
	require.NoError(t, isPermissible(permissibleTx, &rules, signer))
	require.Error(t, isPermissible(nonPermissibleTx, &rules, signer))

	// The first event of the validator whose turn it is to propose the next
	// block of the epoch, proposing the non-permissible transaction followed by
	// a permissible one.
	epoch := store.GetEpoch()
	proposer, err := inter.GetProposer(store.GetValidators(), epoch, 1)
	require.NoError(t, err)
	blockNumber := store.GetBlockState().LastBlock.Idx + 1

	builder := &inter.MutableEventPayload{}
	builder.SetVersion(3)
	builder.SetEpoch(epoch)
	builder.SetSeq(1)
	builder.SetFrame(1)
	builder.SetLamport(1)
	builder.SetCreator(proposer)
	builder.SetCreationTime(2000)
	builder.SetMedianTime(2000)
	builder.SetPayload(inter.Payload{
		ProposalSyncState: inter.ProposalSyncState{LastSeenProposalTurn: 1, LastSeenProposalFrame: 1},
		Proposal: &inter.Proposal{
			Number:       blockNumber,
			ParentHash:   store.GetLatestBlock().Hash(),
			Transactions: types.Transactions{nonPermissibleTx, permissibleTx},
		},
	})

	// Fill in the consensus-derived gas fields, then sign the event with the
	// proposer's key, yielding an event that differs from an honestly built one
	// only in the content of its proposal.
	gasUsed, err := epochcheck.CalcGasPowerUsed(builder, rules)
	require.NoError(t, err)
	builder.SetGasPowerUsed(gasUsed)
	gasPower, err := env.checkers.Gaspowercheck.CalcGasPower(builder, nil)
	require.NoError(t, err)
	for i := range gasPower.Gas {
		gasPower.Gas[i] -= gasUsed
	}
	builder.SetGasPowerLeft(gasPower)
	hashToSign := builder.HashToSign()
	signature, err := crypto.Sign(hashToSign[:], makefakegenesis.FakeKey(proposer))
	require.NoError(t, err)
	builder.SetSig(inter.BytesToSignature(signature[:inter.SigSize]))
	event := builder.Build()

	// The node's event-validation pipeline accepts the event.
	require.NoError(t, env.checkers.Validate(event, nil))

	// Processing the confirmed event as a block runs the node's real block
	// processing on the proposal.
	store.SetEvent(event)
	callbacks := env.GetConsensusCallbacks().BeginBlock(&lachesis.Block{Atropos: event.ID()})
	callbacks.ApplyEvent(event)
	callbacks.EndBlock()
	env.WaitBlockEnd()

	// The block is produced and the proposal of the cached event is unchanged.
	require.NotNil(t, store.GetBlock(blockNumber))
	require.Equal(t, []*types.Transaction{nonPermissibleTx, permissibleTx},
		store.GetEventPayload(event.ID()).Payload().Proposal.Transactions)
}

func TestConsensusCallback_CommitsThenAdvancesHeadThenPublishes(t *testing.T) {
	store := newInMemoryStoreWithGenesisData(t, opera.GetCantoUpgrades(), 1, 2)

	atropos := (&inter.MutableEventPayload{}).Build()

	// The block has no transactions; it is produced instead of skipped only
	// without an empty-block skip period.
	es := store.GetEpochState()
	es.Rules.Blocks.MaxEmptyBlockSkipPeriod = 0
	store.SetBlockEpochState(store.GetBlockState(), es)

	ctrl := gomock.NewController(t)
	_any := gomock.Any()

	head := store.GetLatestBlockIndex()
	committed := NewMockCommittedBlock(ctrl)
	finalized := NewMockFinalizedBlock(ctrl)
	finalized.EXPECT().Candidate().Return(&BlockCandidate{Block: inter.NewBlockBuilder().Build(), EvmBlock: &evmcore.EvmBlock{}})
	gomock.InOrder(
		finalized.EXPECT().Commit().DoAndReturn(func() CommittedBlock {
			// The head has not advanced yet.
			require.Equal(t, head, store.GetLatestBlockIndex())
			return committed
		}),
		committed.EXPECT().Publish().Do(func() {
			// The head has advanced to the new block.
			require.Equal(t, head+1, store.GetLatestBlockIndex())
		}),
	)
	executing := NewMockExecutingBlock(ctrl)
	executing.EXPECT().stateDB()
	executing.EXPECT().runInternal(_any).Times(2)
	executing.EXPECT().Run(_any)
	executing.EXPECT().Finalize().Return(finalized, nil)
	ledgerHead := NewMockHead(ctrl)
	ledgerHead.EXPECT().Block().Return(store.GetLatestBlock())
	ledgerHead.EXPECT().BeginBlock(_any, _any).Return(executing, nil)
	ledger := NewMockLedger(ctrl)
	ledger.EXPECT().Head().Return(ledgerHead, nil)

	// Without confirmed events carrying transactions, the block is processed
	// synchronously within EndBlock, so no workers are needed.
	var callbackWaitGroup sync.WaitGroup
	bootstrapping := false
	blockBusyFlag := uint32(0)
	emitters := []*emitter.Emitter{}
	beginBlock := consensusCallbackBeginBlockFn(
		nil, &callbackWaitGroup, &blockBusyFlag, store, ledger, DefaultBlockProc(), false, nil, &emitters, nil, &bootstrapping,
	)

	callbacks := beginBlock(&lachesis.Block{Atropos: atropos.ID()})
	callbacks.ApplyEvent(atropos)
	callbacks.EndBlock()
}

func TestExtractProposalForNextBlock_NoEvents_ReturnsNoProposal(t *testing.T) {
	last := &evmcore.EvmHeader{
		Number: big.NewInt(100),
	}
	result, proposer, time := extractProposalForNextBlock(last, nil, nil)
	require.Nil(t, result)
	require.Equal(t, idx.ValidatorID(0), proposer)
	require.Equal(t, inter.Timestamp(0), time)
}

func TestExtractProposalForNextBlock_OneMatchingProposal_ReturnsTheGivenProposal(t *testing.T) {
	ctrl := gomock.NewController(t)
	event := inter.NewMockEventPayloadI(ctrl)

	lastHash := common.Hash{1, 2, 3}
	last := &evmcore.EvmHeader{
		Number: big.NewInt(100),
		Hash:   lastHash,
	}

	proposal := inter.Proposal{
		Number:     101,
		ParentHash: lastHash,
	}

	event.EXPECT().Payload().Return(&inter.Payload{Proposal: &proposal})
	event.EXPECT().Creator().Return(idx.ValidatorID(33)).AnyTimes()
	event.EXPECT().MedianTime().Return(inter.Timestamp(1234)).AnyTimes()
	events := []inter.EventPayloadI{event}

	result, proposer, time := extractProposalForNextBlock(last, events, nil)
	require.NotNil(t, result)
	require.Equal(t, proposal, *result)
	require.Equal(t, idx.ValidatorID(33), proposer)
	require.Equal(t, inter.Timestamp(1234), time)
}

func TestExtractProposalForNextBlock_WrongProposals_ReturnsNoProposal(t *testing.T) {
	last := &evmcore.EvmHeader{
		Number: big.NewInt(100),
		Hash:   common.Hash{1, 2, 3},
	}

	tests := map[string]struct {
		proposal  inter.Proposal
		loggerMsg string
	}{
		"too high block number": {
			proposal: inter.Proposal{
				Number:     idx.Block(last.Number.Int64() + 2), // +1 is expected
				ParentHash: last.Hash,
			},
			loggerMsg: "wrong block number",
		},
		"block number matching current block": {
			proposal: inter.Proposal{
				Number:     idx.Block(last.Number.Int64()),
				ParentHash: last.Hash,
			},
			loggerMsg: "wrong block number",
		},
		"too low block number": {
			proposal: inter.Proposal{
				Number:     idx.Block(last.Number.Int64() - 1),
				ParentHash: last.Hash,
			},
			loggerMsg: "wrong block number",
		},
		"wrong parent hash": {
			proposal: inter.Proposal{
				Number:     idx.Block(last.Number.Int64() + 1),
				ParentHash: common.Hash{4, 5, 6},
			},
			loggerMsg: "wrong parent hash",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			event := inter.NewMockEventPayloadI(ctrl)
			logger := logger.NewMockLogger(ctrl)

			payload := &inter.Payload{Proposal: &test.proposal}
			event.EXPECT().Payload().Return(payload)
			creator := idx.ValidatorID(1)
			event.EXPECT().Creator().Return(creator).AnyTimes()

			events := []inter.EventPayloadI{event}

			any := gomock.Any()
			logger.EXPECT().Warn(
				gomock.Regex(test.loggerMsg),
				any, any, any, any, "creator", creator,
			)

			result, _, _ := extractProposalForNextBlock(last, events, logger)
			require.Nil(t, result)
		})
	}
}

func TestExtractProposalForNextBlock_MultipleValidProposals_EmitsWarning(t *testing.T) {
	ctrl := gomock.NewController(t)
	event1 := inter.NewMockEventPayloadI(ctrl)
	event2 := inter.NewMockEventPayloadI(ctrl)
	logger := logger.NewMockLogger(ctrl)

	last := &evmcore.EvmHeader{
		Number: big.NewInt(100),
		Hash:   common.Hash{1, 2, 3},
	}

	proposal := &inter.Proposal{
		Number:     idx.Block(last.Number.Int64() + 1),
		ParentHash: last.Hash,
	}

	payload1 := &inter.Payload{Proposal: proposal}
	payload2 := &inter.Payload{Proposal: proposal}
	event1.EXPECT().Payload().Return(payload1)
	event1.EXPECT().Creator().Return(idx.ValidatorID(1))
	event1.EXPECT().MedianTime().Return(inter.Timestamp(1))
	event2.EXPECT().Payload().Return(payload2)
	event2.EXPECT().Creator().Return(idx.ValidatorID(2))
	event2.EXPECT().MedianTime().Return(inter.Timestamp(2))

	events := []inter.EventPayloadI{event1, event2}

	logger.EXPECT().Warn(
		gomock.Regex("multiple proposals"),
		"block", proposal.Number, "proposals", len(events),
	)

	result, proposer, time := extractProposalForNextBlock(last, events, logger)
	require.NotNil(t, result)
	require.Equal(t, *proposal, *result)
	require.Equal(t, idx.ValidatorID(1), proposer)
	require.Equal(t, inter.Timestamp(1), time)
}

func TestExtractProposalForNextBlock_MultipleValidProposals_UsesTurnAndHashAsTieBreaker(t *testing.T) {
	ctrl := gomock.NewController(t)
	event1 := inter.NewMockEventPayloadI(ctrl)
	event2 := inter.NewMockEventPayloadI(ctrl)
	event3 := inter.NewMockEventPayloadI(ctrl)
	logger := logger.NewMockLogger(ctrl)

	last := &evmcore.EvmHeader{
		Number: big.NewInt(100),
		Hash:   common.Hash{1, 2, 3},
	}

	payloads := []*inter.Payload{
		{
			ProposalSyncState: inter.ProposalSyncState{
				LastSeenProposalTurn: 1,
			},
			Proposal: &inter.Proposal{
				Number:       101,
				ParentHash:   last.Hash,
				RandaoReveal: randao.RandaoReveal{1, 2, 3},
			},
		},
		{
			ProposalSyncState: inter.ProposalSyncState{
				LastSeenProposalTurn: 1,
			},
			Proposal: &inter.Proposal{
				Number:       101,
				ParentHash:   last.Hash,
				RandaoReveal: randao.RandaoReveal{4, 5, 6},
			},
		},
		{
			ProposalSyncState: inter.ProposalSyncState{
				LastSeenProposalTurn: 2,
			},
			Proposal: &inter.Proposal{
				Number:       101,
				ParentHash:   last.Hash,
				RandaoReveal: randao.RandaoReveal{7, 8, 9},
			},
		},
	}

	slices.SortFunc(payloads, func(a, b *inter.Payload) int {
		turnA := a.LastSeenProposalTurn
		turnB := b.LastSeenProposalTurn
		if res := cmp.Compare(turnA, turnB); res != 0 {
			return res
		}
		hashA := a.Proposal.Hash()
		hashB := b.Proposal.Hash()
		return bytes.Compare(hashA[:], hashB[:])
	})

	event1.EXPECT().Payload().Return(payloads[0]).AnyTimes()
	event1.EXPECT().Creator().Return(idx.ValidatorID(1)).AnyTimes()
	event1.EXPECT().MedianTime().Return(inter.Timestamp(1)).AnyTimes()
	event2.EXPECT().Payload().Return(payloads[1]).AnyTimes()
	event2.EXPECT().Creator().Return(idx.ValidatorID(2)).AnyTimes()
	event2.EXPECT().MedianTime().Return(inter.Timestamp(2)).AnyTimes()
	event3.EXPECT().Payload().Return(payloads[2]).AnyTimes()
	event3.EXPECT().Creator().Return(idx.ValidatorID(3)).AnyTimes()
	event3.EXPECT().MedianTime().Return(inter.Timestamp(3)).AnyTimes()
	events := []inter.EventPayloadI{event1, event2, event3}

	any := gomock.Any()
	logger.EXPECT().Warn(any, any, any, any, any).AnyTimes()

	for events := range utils.Permute(events) {
		proposal, proposer, time := extractProposalForNextBlock(last, events, logger)
		require.NotNil(t, proposal)
		require.Equal(t, payloads[0].Proposal, proposal,
			"should pick the best proposal based on turn and hash",
		)
		require.Equal(t, idx.ValidatorID(1), proposer)
		require.Equal(t, inter.Timestamp(1), time)
	}
}

func TestResolveRandaoMix_ComputesRandaoMixFromReveal(t *testing.T) {
	ctrl := gomock.NewController(t)
	logger := logger.NewMockLogger(ctrl)
	mockBackend := valkeystore.NewMockKeystoreI(ctrl)
	privateKey, publicKey := generateKeyPair(t)
	mockBackend.EXPECT().GetUnlocked(publicKey).Return(privateKey, nil).AnyTimes()
	signer := valkeystore.NewSignerAuthority(mockBackend, publicKey)

	lastRandao := common.Hash{}
	reveal, expectedMix, err := randao.NewRandaoMixerAdapter(signer).MixRandao(lastRandao)
	require.NoError(t, err)

	proposer := idx.ValidatorID(1)
	dagRandao := common.Hash{}
	validatorKeys := map[idx.ValidatorID]validatorpk.PubKey{
		proposer: publicKey,
	}

	mix := resolveRandaoMix(reveal, proposer, validatorKeys, lastRandao, dagRandao, logger)
	require.Equal(t, expectedMix, mix, "should compute the correct Randao mix")
}

func TestResolveRandaoMix_FallsBackToDAGRandaoWhenVerificationFails(t *testing.T) {

	ctrl := gomock.NewController(t)
	mockBackend := valkeystore.NewMockKeystoreI(ctrl)
	privateKey, publicKey := generateKeyPair(t)
	mockBackend.EXPECT().GetUnlocked(publicKey).Return(privateKey, nil).AnyTimes()
	signer := valkeystore.NewSignerAuthority(mockBackend, publicKey)

	lastRandao := common.Hash{}
	reveal, _, err := randao.NewRandaoMixerAdapter(signer).MixRandao(lastRandao)
	require.NoError(t, err)

	proposer := idx.ValidatorID(1)
	dagRandao := common.Hash{1, 2, 3}

	logger := logger.NewMockLogger(ctrl)
	logger.EXPECT().Warn("Failed to verify randao reveal, using DAG randomization", "proposer validator", proposer)

	_, wrongKey := generateKeyPair(t)
	validatorKeys := map[idx.ValidatorID]validatorpk.PubKey{
		proposer: wrongKey,
	}

	mix := resolveRandaoMix(reveal, proposer, validatorKeys, lastRandao, dagRandao, logger)
	require.Equal(t, dagRandao, mix, "should compute the correct Randao mix")
}

// generateKeyPair is a helper function that creates a new ECDSA key pair
// and packs it in the data structures used by the gossip package.
func generateKeyPair(t testing.TB) (*encryption.PrivateKey, validatorpk.PubKey) {
	privateKeyECDSA, err := ecdsa.GenerateKey(crypto.S256(), rand.Reader)
	require.NoError(t, err)

	publicKey := validatorpk.PubKey{
		Raw:  crypto.FromECDSAPub(&privateKeyECDSA.PublicKey),
		Type: validatorpk.Types.Secp256k1,
	}
	privateKey := &encryption.PrivateKey{
		Type:    validatorpk.Types.Secp256k1,
		Decoded: privateKeyECDSA,
	}

	return privateKey, publicKey
}

func TestFilterNonPermissibleTransactions_InactiveWithoutAllegro(t *testing.T) {
	require := require.New(t)

	withoutAllegro := opera.Rules{}
	withAllegro := opera.Rules{
		Upgrades: opera.Upgrades{
			Allegro: true,
		},
	}

	valid := types.NewTx(&types.LegacyTx{})
	invalid := types.NewTx(&types.SetCodeTx{})

	require.NoError(isPermissible(valid, &withAllegro, nil))
	require.Error(isPermissible(invalid, &withAllegro, nil))

	txs := []*types.Transaction{valid, invalid}

	require.Equal(txs, filterNonPermissibleTransactions(txs, &withoutAllegro, nil, nil, nil))
	require.Equal([]*types.Transaction{valid}, filterNonPermissibleTransactions(txs, &withAllegro, nil, nil, nil))
}

func TestFilterNonPermissibleTransactions_FiltersNonPermissibleTransactions(t *testing.T) {
	rules := opera.Rules{
		Upgrades: opera.Upgrades{
			Allegro: true,
		},
	}

	valid1 := types.NewTx(&types.LegacyTx{Nonce: 1})
	valid2 := types.NewTx(&types.LegacyTx{Nonce: 2})
	valid3 := types.NewTx(&types.LegacyTx{Nonce: 3})

	invalid := types.NewTx(&types.SetCodeTx{})

	txs := []*types.Transaction{invalid, valid1, invalid, valid2, invalid, invalid, valid3, invalid}
	want := []*types.Transaction{valid1, valid2, valid3}
	require.Equal(t, want, filterNonPermissibleTransactions(txs, &rules, nil, nil, nil))
}

func TestFilterNonPermissibleTransactions_LogsIssuesOfNonPermissibleTransactions(t *testing.T) {
	ctrl := gomock.NewController(t)
	log := logger.NewMockLogger(ctrl)

	rules := opera.Rules{
		Upgrades: opera.Upgrades{
			Allegro: true,
		},
	}

	invalid1 := types.NewTx(&types.SetCodeTx{})
	invalid2 := types.NewTx(&types.BlobTx{
		BlobHashes: []common.Hash{{1, 2, 3}},
	})

	log.EXPECT().Warn(
		"Non-permissible transaction in the proposal",
		"tx", gomock.Any(),
		"issue", isPermissible(invalid1, &rules, nil),
	)

	log.EXPECT().Warn(
		"Non-permissible transaction in the proposal",
		"tx", gomock.Any(),
		"issue", isPermissible(invalid2, &rules, nil),
	)

	filterNonPermissibleTransactions(
		[]*types.Transaction{invalid1, invalid2},
		&rules,
		nil,
		log,
		nil,
	)
}

func TestFilterNonPermissibleTransactions_ReportsNonPermissibleTransactionsToMonitoring(t *testing.T) {
	ctrl := gomock.NewController(t)
	counter := NewMockmetricCounter(ctrl)

	rules := opera.Rules{
		Upgrades: opera.Upgrades{
			Allegro: true,
		},
	}

	valid := types.NewTx(&types.LegacyTx{Nonce: 1})
	invalid := types.NewTx(&types.SetCodeTx{})

	// One issue reported per invalid transaction.
	counter.EXPECT().Mark(int64(1))
	counter.EXPECT().Mark(int64(1))

	filterNonPermissibleTransactions(
		[]*types.Transaction{valid, invalid, valid, invalid},
		&rules,
		nil,
		nil,
		counter,
	)
}

func TestIsPermissible_AcceptsPermissibleTransactions(t *testing.T) {
	signer := types.LatestSignerForChainID(big.NewInt(1))
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	tests := map[string]*types.Transaction{
		"legacy":      types.NewTx(&types.LegacyTx{}),
		"access list": types.NewTx(&types.AccessListTx{}),
		"dynamic fee": types.NewTx(&types.DynamicFeeTx{}),
		"blob":        types.NewTx(&types.BlobTx{}),
		"set code": types.NewTx(&types.SetCodeTx{
			AuthList: []types.SetCodeAuthorization{{}},
		}),
		"empty all-of bundle": bundle.AllOf().Build(),
		"empty one-of bundle": bundle.OneOf().Build(),
		"non-empty bundle": bundle.AllOf(
			bundle.Step(key, &types.AccessListTx{}),
			bundle.Step(key, &types.AccessListTx{}),
		).Build(),
		"composed bundle": bundle.OneOf(
			bundle.AllOf(
				bundle.Step(key, &types.AccessListTx{}),
			),
		).Build(),
		"nested bundle": bundle.AllOf(
			bundle.Step(key, bundle.AllOf(
				bundle.Step(key, &types.AccessListTx{}),
			).Build()),
		).Build(),
	}

	rules := opera.Rules{
		Upgrades: opera.Upgrades{
			Allegro:            true,
			Brio:               true,
			TransactionBundles: true,
		},
	}
	for name, tx := range tests {
		t.Run(name, func(t *testing.T) {
			require.NoError(t, isPermissible(tx, &rules, signer))
		})
	}
}

func TestIsPermissible_AcceptsSetCodeTransactionsInAllegroAndBeyond(t *testing.T) {
	tx := types.NewTx(&types.SetCodeTx{
		AuthList: []types.SetCodeAuthorization{{}},
	})

	for name, updates := range opera.GetAllHardForksInOrder() {
		t.Run(name, func(t *testing.T) {
			rules := opera.Rules{Upgrades: updates}
			if updates.Allegro {
				require.NoError(t, isPermissible(tx, &rules, nil))
			} else {
				require.ErrorContains(t,
					isPermissible(tx, &rules, nil),
					"unsupported transaction type",
				)
			}
		})
	}
}

func TestIsPermissible_WithBrio_RejectsTransactionsFailingStaticChecks(t *testing.T) {

	invalidTx := types.NewTx(&types.DynamicFeeTx{
		GasFeeCap: big.NewInt(-1), // Invalid gas price
	})

	issue := evmcore.ValidateTxStatic(invalidTx)
	require.Error(t, issue)

	// Before Brio, static checks are ignored for permissibility.
	rules := opera.Rules{Upgrades: opera.Upgrades{Brio: false}}
	require.NoError(t, isPermissible(invalidTx, &rules, nil))

	// With Brio, transactions failing static checks are not permissible.
	rules = opera.Rules{Upgrades: opera.Upgrades{Brio: true}}
	require.ErrorIs(t, isPermissible(invalidTx, &rules, nil), issue)
}

func TestIsPermissible_WithBrio_DetectsInvalidTransactionsInBundles(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	invalidInnerTx := types.NewTx(&types.DynamicFeeTx{
		GasFeeCap: new(big.Int).Lsh(big.NewInt(1), 256), // Invalid fee cap
	})
	issue := evmcore.ValidateTxStatic(invalidInnerTx)
	require.Error(t, issue)

	signer := types.LatestSignerForChainID(big.NewInt(1))

	tests := map[string]*types.Transaction{
		"invalid transaction in bundle": bundle.NewBuilder().AllOf(
			bundle.Step(key, invalidInnerTx),
		).WithSigner(signer).Build(),
		"invalid nested transaction in bundle": bundle.NewBuilder().OneOf(
			bundle.Step(key, bundle.NewBuilder().AllOf(
				bundle.Step(key, invalidInnerTx),
			).WithSigner(signer).Build()),
		).WithSigner(signer).Build(),
	}

	for name, tx := range tests {
		t.Run(name, func(t *testing.T) {
			rules := opera.Rules{Upgrades: opera.Upgrades{
				Brio:               true,
				TransactionBundles: true,
			}}
			got := isPermissible(tx, &rules, signer)
			require.ErrorIs(t, got, issue)
		})
	}
}

func TestIsPermissible_WithBrio_RejectsBundleOnlyTransactions(t *testing.T) {
	require := require.New(t)
	tx := types.NewTx(&types.AccessListTx{
		AccessList: []types.AccessTuple{{
			Address: bundle.BundleOnly,
		}},
	})

	require.True(bundle.IsBundleOnly(tx))

	// Before Brio, this transaction should be permissible.
	rules := opera.Rules{Upgrades: opera.Upgrades{Brio: false}}
	require.NoError(isPermissible(tx, &rules, nil))

	// With Brio, this transaction should not be permissible.
	rules.Upgrades.Brio = true
	require.ErrorContains(isPermissible(tx, &rules, nil), "bundle-only transactions are not supported")
}

func TestIsPermissible_WithBrio_BundlesDisabled_RejectsBundleEnvelopes(t *testing.T) {
	require := require.New(t)
	signer := types.LatestSignerForChainID(big.NewInt(1))
	tx := bundle.AllOf().Build()

	require.True(bundle.IsEnvelope(tx))

	// Before Brio, envelopes are accepted, but not interpreted as such.
	rules := opera.Rules{Upgrades: opera.Upgrades{Brio: false}}
	require.NoError(isPermissible(tx, &rules, signer))

	// With Brio, envelopes are rejected if bundles are disabled.
	rules.Upgrades.Brio = true
	rules.Upgrades.TransactionBundles = false
	require.ErrorContains(isPermissible(tx, &rules, signer), "bundle transactions are disabled")

	// If bundles are enabled, envelopes should be accepted.
	rules.Upgrades.TransactionBundles = true
	require.NoError(isPermissible(tx, &rules, signer))
}

func TestIsPermissible_NonOpenableEnvelope_IsRejectedWithBrio(t *testing.T) {
	require := require.New(t)
	tx := types.NewTx(&types.LegacyTx{
		To:   &bundle.BundleProcessor,
		Data: []byte("not a valid encoding"),
	})

	require.True(bundle.IsEnvelope(tx))

	// Before Brio, this is accepted.
	rules := opera.Rules{Upgrades: opera.Upgrades{Brio: false}}
	require.NoError(isPermissible(tx, &rules, nil))

	// With Brio, and bundles disabled, this is rejected for being an envelope.
	rules.Upgrades.Brio = true
	rules.Upgrades.TransactionBundles = false
	require.ErrorContains(isPermissible(tx, &rules, nil), "bundle transactions are disabled")

	// With Brio and bundles enabled, this should be rejected as it's an invalid envelope.
	rules.Upgrades.Brio = true
	rules.Upgrades.TransactionBundles = true
	require.ErrorContains(isPermissible(tx, &rules, nil), "invalid bundle envelope")
}

func TestIsPermissible_BundlesWithInvalidContent_Rejected(t *testing.T) {
	require := require.New(t)
	signer := types.LatestSignerForChainID(big.NewInt(1))

	key, err := crypto.GenerateKey()
	require.NoError(err)

	tx, txBundle, _ := bundle.NewBuilder().
		With(bundle.Step(key, &types.SetCodeTx{
			// Invalid, since there are no authorizations.
		})).
		BuildEnvelopeBundleAndPlan()

	rules := opera.Rules{Upgrades: opera.Upgrades{
		Allegro:            true,
		Brio:               true,
		TransactionBundles: true,
	}}

	txs := txBundle.GetTransactionsInReferencedOrder()

	// The first transaction in the bundle is not permissible.
	issue := isPermissible(txs[0], &rules, signer)
	require.Error(issue)

	// Thus, the bundle should be rejected.
	got := isPermissible(tx, &rules, signer)
	require.ErrorContains(got, "bundle contains non-permissible transaction")
	require.ErrorContains(got, issue.Error())
}

func TestIsPermissible_BundlesWithInvalidNestedContent_Rejected(t *testing.T) {
	require := require.New(t)
	signer := types.LatestSignerForChainID(big.NewInt(1))

	key, err := crypto.GenerateKey()
	require.NoError(err)

	// Issues in nested bundles are also detected.
	inner, txBundle, _ := bundle.NewBuilder().
		With(bundle.Step(key, &types.SetCodeTx{
			// Invalid, since there are no authorizations.
		})).
		BuildEnvelopeBundleAndPlan()

	outer := bundle.NewBuilder().
		With(bundle.Step(key, inner)).
		Build()

	rules := opera.Rules{Upgrades: opera.Upgrades{
		Allegro:            true,
		Brio:               true,
		TransactionBundles: true,
	}}

	txs := txBundle.GetTransactionsInReferencedOrder()

	// The first transaction in the bundle is not permissible.
	issue := isPermissible(txs[0], &rules, signer)
	require.Error(issue)

	// Thus, the bundle should be rejected.
	got := isPermissible(outer, &rules, signer)
	require.ErrorContains(got, "bundle contains non-permissible transaction")
	require.ErrorContains(got, issue.Error())
}

func TestNetworkRulesFromContract_ReturnsTheRulesOnlyIfTheContractHoldsValidRules(t *testing.T) {
	epochRules := opera.FakeNetRules(opera.GetCantoUpgrades())

	fromContract := epochRules.Copy()
	fromContract.Economy.BlockMissedSlack = 42

	beforeCanto := epochRules.Copy()
	beforeCanto.Upgrades.Canto = false
	valid, err := netrules.InitialStorage(fromContract)
	require.NoError(t, err)
	beforeCantoStorage, err := netrules.InitialStorage(beforeCanto)
	require.NoError(t, err)
	overflow, err := netrules.InitialStorage(epochRules)
	require.NoError(t, err)
	overflow[netrules.SlotFor(netrules.FieldCount-1)] = common.BigToHash(new(big.Int).Lsh(big.NewInt(1), 64))

	tests := map[string]struct {
		storage map[common.Hash]common.Hash
		want    *opera.Rules
	}{
		"valid rules":            {storage: valid, want: &fromContract},
		"hard fork before Canto": {storage: beforeCantoStorage, want: nil},
		"field overflow":         {storage: overflow, want: nil},
		"not deployed":           {storage: nil, want: nil},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			statedb := state.NewMockStateDB(gomock.NewController(t))
			statedb.EXPECT().GetState(netrules.GetAddress(), gomock.Any()).DoAndReturn(
				func(_ common.Address, slot common.Hash) common.Hash { return test.storage[slot] },
			).Times(int(netrules.FieldCount))

			require.Equal(t, test.want, networkRulesFromContract(statedb, epochRules))
		})
	}
}

func TestNetworkRulesFromContract_BeforeCanto_LeavesTheRulesUnread(t *testing.T) {
	statedb := state.NewMockStateDB(gomock.NewController(t))
	require.Nil(t, networkRulesFromContract(statedb, opera.FakeNetRules(opera.GetBrioUpgrades())))
}

func TestNetworkRulesFromContract_UnknownHardFork_TerminatesProcess(t *testing.T) {
	const envChild = "SONIC_TEST_NETWORK_RULES_CONTRACT_CHILD"
	if os.Getenv(envChild) == "1" {
		log.SetDefault(log.NewLogger(log.NewTerminalHandlerWithLevel(os.Stderr, log.LevelCrit, false)))
		statedb := state.NewMockStateDB(gomock.NewController(t))
		statedb.EXPECT().GetState(netrules.GetAddress(), netrules.SlotFor(netrules.FieldHardFork)).
			Return(common.BigToHash(big.NewInt(int64(netrules.HardForkCanto) + 1)))
		networkRulesFromContract(statedb, opera.FakeNetRules(opera.GetCantoUpgrades()))
		// reached only if log.Crit did not terminate the process
		os.Exit(2)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), envChild+"=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()

	var exitErr *exec.ExitError
	require.ErrorAs(t, err, &exitErr)
	require.Equal(t, 1, exitErr.ExitCode())
	require.Contains(t, stderr.String(), "The network rules contract requires a newer client")
}

func TestMergeCheaters_CanMergeLists(t *testing.T) {

	// This test checks the current behavior of merging cheaters lists,
	// it does not check for order or duplicates. Although the function
	// can be improved, any modification risks breaking the history replay.
	//
	// - it will copy verbatim the cheaters from the first argument list
	// and append cheaters from the second list, removing duplicates.
	// - it will not remove duplicates from the first argument list if any.
	// - it will preserve the order of both lists.
	// - it does not modify the original lists.

	tests := map[string]struct {
		a, b     lachesis.Cheaters
		expected lachesis.Cheaters
	}{
		"both empty returns nil": {},
		"a empty returns b": {
			b:        lachesis.Cheaters{1, 2, 3},
			expected: lachesis.Cheaters{1, 2, 3},
		},
		"b empty returns a": {
			a:        lachesis.Cheaters{1, 2, 3},
			expected: lachesis.Cheaters{1, 2, 3},
		},
		"merges both lists": {
			a:        lachesis.Cheaters{1, 2, 3},
			b:        lachesis.Cheaters{4, 5, 6},
			expected: lachesis.Cheaters{1, 2, 3, 4, 5, 6},
		},
		"preserves duplicates from first list": {
			a:        lachesis.Cheaters{1, 2, 3, 1, 2, 3},
			b:        lachesis.Cheaters{7},
			expected: lachesis.Cheaters{1, 2, 3, 1, 2, 3, 7},
		},
		"removes duplicates from second list": {
			a:        lachesis.Cheaters{1, 2, 3},
			b:        lachesis.Cheaters{3, 4, 2},
			expected: lachesis.Cheaters{1, 2, 3, 4},
		},
		"order is preserved": {
			a:        lachesis.Cheaters{1, 3, 5},
			b:        lachesis.Cheaters{2, 4},
			expected: lachesis.Cheaters{1, 3, 5, 2, 4},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			copyA := slices.Clone(test.a)
			copyB := slices.Clone(test.b)

			// merge cheaters
			cheaters := mergeCheaters(test.a, test.b)
			require.Equal(t, test.expected, cheaters)
			require.Equal(t, test.a, copyA, "first argument should not be modified")
			require.Equal(t, test.b, copyB, "second argument should not be modified")
		})
	}
}

func TestIsPermissible_DetectsNonPermissibleTransactions(t *testing.T) {
	tests := map[string]struct {
		transaction *types.Transaction
		issue       string
	}{
		"nil transaction": {
			transaction: nil,
			issue:       "nil transaction",
		},
		"blob with blob hashes": {
			transaction: types.NewTx(&types.BlobTx{
				BlobHashes: []common.Hash{{1, 2, 3}},
			}),
			issue: "blob transaction with blob hashes is not supported, got 1",
		},
		"set code without authorization": {
			transaction: types.NewTx(&types.SetCodeTx{}),
			issue:       "set code transaction without authorizations is not supported",
		},
	}

	rules := opera.Rules{
		Upgrades: opera.Upgrades{
			Allegro: true,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := isPermissible(test.transaction, &rules, nil)
			require.ErrorContains(t, err, test.issue)
		})
	}
}

func TestRlpEncodedMaxHeaderSizeInBytes_IsAnUpperBound(t *testing.T) {
	setToMax := func(size int) []byte {
		b := bytes.Repeat([]byte{0xFF}, size)
		return b
	}

	maxHash := common.Hash(setToMax(32))
	maxAddress := common.Address(setToMax(20))
	maxBloom := types.Bloom(setToMax(2048))
	maxBlock := types.BlockNonce(setToMax(8))
	maxUint64 := uint64(math.MaxUint64)

	// The sanity checks for the extra field inside of geth define an upper bound
	// of 100 * 1024 bytes. Sonic uses the extra field to store time and duration.
	extra := inter.EncodeExtraData(
		time.Unix(math.MaxInt64, math.MaxInt64),
		time.Duration(math.MaxInt64)*time.Nanosecond,
	)

	header := &types.Header{
		ParentHash:       maxHash,
		UncleHash:        maxHash,
		Coinbase:         maxAddress,
		Root:             maxHash,
		TxHash:           maxHash,
		ReceiptHash:      maxHash,
		Bloom:            maxBloom,
		Difficulty:       big.NewInt(math.MaxInt64),
		Number:           big.NewInt(math.MaxInt64),
		GasLimit:         math.MaxUint64,
		GasUsed:          math.MaxUint64,
		Time:             math.MaxUint64,
		Extra:            extra,
		MixDigest:        maxHash,
		Nonce:            maxBlock,
		BaseFee:          big.NewInt(math.MaxInt64),
		WithdrawalsHash:  &maxHash,
		BlobGasUsed:      &maxUint64,
		ExcessBlobGas:    &maxUint64,
		ParentBeaconRoot: &maxHash,
		RequestsHash:     &maxHash,
	}

	data, err := rlp.EncodeToBytes(header)
	require.NoError(t, err)
	require.Less(t, len(data), rlpEncodedMaxHeaderSizeInBytes, "header exceeds maximum size")
}

func TestProcessUserTransactions_ForwardsBlockGasLimitToEVMProcessor(t *testing.T) {
	ctrl := gomock.NewController(t)
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	blockBuilder := inter.NewBlockBuilder()

	// Create some dummy transactions with gas usage
	tx1 := types.NewTx(&types.LegacyTx{Nonce: 1, Gas: 1000})
	tx2 := types.NewTx(&types.LegacyTx{Nonce: 2, Gas: 1000})
	tx3 := types.NewTx(&types.LegacyTx{Nonce: 3, Gas: 1000})

	// Set up receipts for each transaction
	receipt1 := &types.Receipt{GasUsed: 1000}
	receipt2 := &types.Receipt{GasUsed: 1000}
	receipt3 := &types.Receipt{GasUsed: 1000}

	userTransactionGasLimit := uint64(3000)

	orderedTxs := []*types.Transaction{tx1, tx2, tx3}

	// Mock EVMProcessor.Execute to be called once with all txs and the full gas limit
	evmProcessor.EXPECT().
		Execute(orderedTxs, userTransactionGasLimit, gomock.Any()).
		Return(evmcore.ProcessSummary{ProcessedTransactions: []evmcore.ProcessedTransaction{
			{Transaction: tx1, Receipt: receipt1},
			{Transaction: tx2, Receipt: receipt2},
			{Transaction: tx3, Receipt: receipt3},
		}})

	upgrades := opera.Upgrades{Brio: true}
	processUserTransactions(evmProcessor, blockBuilder, orderedTxs, userTransactionGasLimit, upgrades)

	// All transactions should be included
	gotTxs := blockBuilder.GetTransactions()
	require.Equal(t, types.Transactions{tx1, tx2, tx3}, gotTxs)
}

func TestProcessUserTransactions_TransactionsWithNoReceiptAreNotIncluded(t *testing.T) {
	ctrl := gomock.NewController(t)
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	blockBuilder := inter.NewBlockBuilder()

	tx := types.NewTx(&types.LegacyTx{Nonce: 1})

	// Simulate skipped transaction (no receipt)
	evmProcessor.EXPECT().
		Execute([]*types.Transaction{tx}, gomock.Any(), gomock.Any()).
		Return(evmcore.ProcessSummary{ProcessedTransactions: []evmcore.ProcessedTransaction{{Transaction: tx, Receipt: nil}}})

	upgrades := opera.Upgrades{Brio: true}
	processUserTransactions(evmProcessor, blockBuilder, []*types.Transaction{tx}, 10000, upgrades)

	// Should not be added to blockBuilder
	gotTxs := blockBuilder.GetTransactions()
	require.Empty(t, gotTxs)
}

func TestProcessUserTransactions_DeductsInternalTxsSize(t *testing.T) {
	ctrl := gomock.NewController(t)
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	blockBuilder := inter.NewBlockBuilder()

	// Add an internal tx to blockBuilder
	internalTx := types.NewTx(&types.LegacyTx{Data: make([]byte, 1000)})
	blockBuilder.AddTransaction(internalTx, &types.Receipt{})

	// Create a user tx
	userTx := types.NewTx(&types.LegacyTx{Data: make([]byte, 1000)})

	// Ensure the evmProcessor is called with the correct remaining size after accounting for the internal transaction.
	orderedTxs := []*types.Transaction{userTx}
	evmProcessor.EXPECT().
		Execute(orderedTxs, uint64(10000), params.MaxBlockSize-rlpEncodedMaxHeaderSizeInBytes-internalTx.Size()).
		Return(evmcore.ProcessSummary{ProcessedTransactions: []evmcore.ProcessedTransaction{
			{Transaction: userTx, Receipt: &types.Receipt{}},
		}})

	upgrades := opera.Upgrades{Brio: true}
	processUserTransactions(evmProcessor, blockBuilder, orderedTxs, 10000, upgrades)

	// Ensure both internal and user transactions are included.
	gotTxs := blockBuilder.GetTransactions()
	require.Equal(t, types.Transactions{internalTx, userTx}, gotTxs)
}

func TestProcessUserTransactions_SkipsTxsExceedingSizeLimit(t *testing.T) {
	ctrl := gomock.NewController(t)
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	blockBuilder := inter.NewBlockBuilder()

	// Create a tx that exceeds the size limit
	largeTx := types.NewTx(&types.LegacyTx{Data: make([]byte, params.MaxBlockSize)})

	// Following txs are not skipped
	tx0 := types.NewTx(&types.LegacyTx{Data: []byte{0x01}})
	tx1 := types.NewTx(&types.LegacyTx{Data: []byte{0x01}})

	orderedTxs := []*types.Transaction{largeTx, tx0, tx1}

	// All txs are passed to Execute; the EVMProcessor handles size-based skipping
	evmProcessor.EXPECT().
		Execute(orderedTxs, uint64(10000), gomock.Any()).
		Return(evmcore.ProcessSummary{ProcessedTransactions: []evmcore.ProcessedTransaction{
			{Transaction: largeTx, Receipt: nil}, // skipped due to size
			{Transaction: tx0, Receipt: &types.Receipt{}},
			{Transaction: tx1, Receipt: &types.Receipt{}},
		}})

	upgrades := opera.Upgrades{Brio: true}
	processUserTransactions(evmProcessor, blockBuilder, orderedTxs, 10000, upgrades)

	// Huge transactions should not be added
	gotTxs := blockBuilder.GetTransactions()
	require.Equal(t, types.Transactions{tx0, tx1}, gotTxs)
}

func TestProcessUserTransactions_InternalTransactionsHaveNoImpactOnTheUserTransactionGas(t *testing.T) {
	ctrl := gomock.NewController(t)
	statedb := state.NewMockStateDB(ctrl)

	statedb.EXPECT().BeginBlock(gomock.Any())
	statedb.EXPECT().SetTxContext(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().GetBalance(gomock.Any()).Return(uint256.NewInt(0)).AnyTimes()
	statedb.EXPECT().SubBalance(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().Prepare(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().GetNonce(gomock.Any()).Return(uint64(0)).AnyTimes()
	statedb.EXPECT().SetNonce(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().GetCode(gomock.Any()).AnyTimes()
	statedb.EXPECT().Snapshot().AnyTimes()
	statedb.EXPECT().Exist(gomock.Any()).Return(true).AnyTimes()
	statedb.EXPECT().SubBalance(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().AddBalance(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().GetCode(gomock.Any()).AnyTimes()
	statedb.EXPECT().GetRefund().AnyTimes()
	statedb.EXPECT().GetRefund().AnyTimes()
	statedb.EXPECT().AddBalance(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().GetLogs(gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().EndTransaction().AnyTimes()
	statedb.EXPECT().TxIndex().AnyTimes()

	evmModule := evmmodule.New()
	evmProcessor := evmModule.Start(
		0,
		0,
		0,
		statedb,
		&EvmStateReader{},
		func(l *core_types.Log) {},
		opera.Rules{},
		&params.ChainConfig{},
		common.Hash{},
		nil,
	)
	blockBuilder := inter.NewBlockBuilder()

	internalTx := types.NewTx(&types.LegacyTx{To: &common.Address{0x41}, Gas: 21_000})
	internalTxGasLimit := uint64(30_000)
	internalProcessedTxs := evmProcessor.Execute([]*types.Transaction{internalTx}, internalTxGasLimit, math.MaxUint64).ProcessedTransactions
	require.Len(t, internalProcessedTxs, 1)

	userTx0 := types.NewTx(&types.LegacyTx{To: &common.Address{0x42}, Gas: 21_000})
	skippedTx := types.NewTx(&types.LegacyTx{To: &common.Address{0x44}, Gas: 21_000})

	// the user transaction only fits into the user transaction gas limit if
	// the internal transaction gas is not counted towards it
	userTransactionGasLimit := uint64(30_000)
	upgrades := opera.Upgrades{Brio: true}
	processUserTransactions(evmProcessor, blockBuilder, []*types.Transaction{userTx0, skippedTx}, userTransactionGasLimit, upgrades)

	gotTxs := blockBuilder.GetTransactions()
	require.Equal(t, types.Transactions{userTx0}, gotTxs)
}

func TestProcessUserTransactions_MetricsAreForwardedToStateProcessor(t *testing.T) {
	ctrl := gomock.NewController(t)
	statedb := state.NewMockStateDB(ctrl)
	mockMetrics := evmcore.NewMockBlockExecutionMetrics(ctrl)

	statedb.EXPECT().BeginBlock(gomock.Any())
	statedb.EXPECT().SetTxContext(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().GetBalance(gomock.Any()).Return(uint256.NewInt(0)).AnyTimes()
	statedb.EXPECT().SubBalance(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().Prepare(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().GetNonce(gomock.Any()).Return(uint64(0)).AnyTimes()
	statedb.EXPECT().SetNonce(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().GetCode(gomock.Any()).AnyTimes()
	statedb.EXPECT().Snapshot().AnyTimes()
	statedb.EXPECT().RevertToSnapshot(gomock.Any()).AnyTimes()
	statedb.EXPECT().Exist(gomock.Any()).Return(true).AnyTimes()
	statedb.EXPECT().AddBalance(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().GetRefund().AnyTimes()
	statedb.EXPECT().GetLogs(gomock.Any(), gomock.Any()).AnyTimes()
	statedb.EXPECT().EndTransaction().AnyTimes()
	statedb.EXPECT().TxIndex().AnyTimes()

	evmModule := evmmodule.New()
	evmProcessor := evmModule.Start(
		0,
		0,
		0,
		statedb,
		&EvmStateReader{},
		func(l *core_types.Log) {},
		opera.Rules{Upgrades: opera.Upgrades{Brio: true, GasSubsidies: true}},
		&params.ChainConfig{},
		common.Hash{},
		mockMetrics,
	)
	blockBuilder := inter.NewBlockBuilder()

	// A sponsored transaction (gas price 0) will be skipped because there is
	// no subsidies registry contract deployed. This should trigger the
	// SkippedSponsoredTxs counter via the metrics forwarded to the state processor.
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	signer := types.LatestSignerForChainID(nil)
	sponsoredTx := types.MustSignNewTx(key, signer, &types.LegacyTx{To: &common.Address{0x42}, Gas: 21_000})
	require.True(t, subsidies.IsSponsorshipRequest(sponsoredTx))

	mockMetrics.EXPECT().IncSkippedSponsoredTx()

	upgrades := opera.Upgrades{Brio: true, GasSubsidies: true}
	processUserTransactions(evmProcessor, blockBuilder, []*types.Transaction{sponsoredTx}, 30_000, upgrades)

	// The sponsored tx is skipped (no receipt) so it should not appear in the block.
	require.Empty(t, blockBuilder.GetTransactions())
}

func TestProcessUserTransactions_SponsoredTxSizeIsAccountedCorrectly(t *testing.T) {
	tests := map[string]struct {
		gasPrice      int64
		isSponsoredTx bool
	}{
		"normal tx": {
			gasPrice:      10,
			isSponsoredTx: false,
		},
		"sponsored tx": {
			gasPrice:      0,
			isSponsoredTx: true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
			blockBuilder := inter.NewBlockBuilder()

			tx0 := types.NewTx(&types.LegacyTx{
				Data: make([]byte, params.MaxBlockSize-5000),
			})
			tx1 := types.NewTx(&types.LegacyTx{
				To:       &common.Address{0x42},
				GasPrice: big.NewInt(test.gasPrice),
				V:        big.NewInt(1),
			})
			remainingSize := params.MaxBlockSize - tx0.Size() - tx1.Size() - rlpEncodedMaxHeaderSizeInBytes
			tx2 := types.NewTx(&types.LegacyTx{
				Data: make([]byte, remainingSize-100), // leave some room for other fields in tx
			})

			var processedTxs []evmcore.ProcessedTransaction
			var feeChargingTransaction *types.Transaction
			if test.gasPrice == 0 {
				feeChargingTransaction = subsidies.NewPostTxBuilder().BuildForTesting()
				processedTxs = []evmcore.ProcessedTransaction{
					{Transaction: tx0, Receipt: &types.Receipt{}},
					{Transaction: tx1, Receipt: &types.Receipt{}},
					{Transaction: feeChargingTransaction, Receipt: &types.Receipt{}},
					{Transaction: tx2, Receipt: nil}, // skipped due to size
				}
			} else {
				processedTxs = []evmcore.ProcessedTransaction{
					{Transaction: tx0, Receipt: &types.Receipt{}},
					{Transaction: tx1, Receipt: &types.Receipt{}},
					{Transaction: tx2, Receipt: &types.Receipt{}},
				}
			}

			orderedTxs := []*types.Transaction{tx0, tx1, tx2}
			evmProcessor.EXPECT().
				Execute(orderedTxs, uint64(10000), gomock.Any()).
				Return(evmcore.ProcessSummary{
					ProcessedTransactions: processedTxs,
				})

			upgrades := opera.Upgrades{Brio: true}
			processUserTransactions(evmProcessor, blockBuilder, orderedTxs, 10000, upgrades)

			gotTxs := blockBuilder.GetTransactions()
			require.Contains(t, gotTxs, tx0)
			require.Contains(t, gotTxs, tx1)

			if test.isSponsoredTx {
				// ensure the sponsored transaction is followed by the gas paying transaction
				require.Equal(t, tx1, gotTxs[1])
				require.Equal(t, feeChargingTransaction, gotTxs[2])

				require.NotContains(t, gotTxs, tx2)
			} else {
				require.Contains(t, gotTxs, tx2)
			}
		})
	}
}

func TestProcessUserTransactions_SkipUserTransactionIfInternalTransactionsExceedBlockSizeLimit(t *testing.T) {
	tests := map[string][]*types.Transaction{
		"single huge internal tx": {
			types.NewTx(&types.LegacyTx{Data: make([]byte, params.MaxBlockSize)}),
		},
		"multiple internal txs exceeding block size": {
			types.NewTx(&types.LegacyTx{Data: make([]byte, params.MaxBlockSize/4)}),
			types.NewTx(&types.LegacyTx{Data: make([]byte, params.MaxBlockSize/4)}),
			types.NewTx(&types.LegacyTx{Data: make([]byte, params.MaxBlockSize/4)}),
			types.NewTx(&types.LegacyTx{Data: make([]byte, params.MaxBlockSize/4)}),
		},
	}

	for name, internalTxs := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
			blockBuilder := inter.NewBlockBuilder()

			for _, internalTx := range internalTxs {
				// Add internal txs to blockBuilder
				blockBuilder.AddTransaction(internalTx, &types.Receipt{})
			}

			// Create a user tx that would only fit without the internal tx
			userTx := types.NewTx(&types.LegacyTx{})
			upgrades := opera.Upgrades{Brio: true}

			evmProcessor.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any()).Return(evmcore.ProcessSummary{})
			processUserTransactions(evmProcessor, blockBuilder, []*types.Transaction{userTx}, 10000, upgrades)

			// Only internal tx should be present
			gotTxs := blockBuilder.GetTransactions()
			require.Equal(t, types.Transactions(internalTxs), gotTxs)
		})
	}
}

func TestProcessUserTransactions_InternalTxsExceedingBlockSizePassesZeroRemainingSize(t *testing.T) {
	ctrl := gomock.NewController(t)
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	blockBuilder := inter.NewBlockBuilder()

	// Add two internal transactions: one that nearly fills the block, and one that exceeds the remaining size.
	smallTx := types.NewTx(&types.LegacyTx{Data: make([]byte, params.MaxBlockSize-rlpEncodedMaxHeaderSizeInBytes-100)})
	overflowTx := types.NewTx(&types.LegacyTx{Data: make([]byte, 200)})
	blockBuilder.AddTransaction(smallTx, &types.Receipt{})
	blockBuilder.AddTransaction(overflowTx, &types.Receipt{})

	userTx := types.NewTx(&types.LegacyTx{})
	orderedTxs := []*types.Transaction{userTx}
	upgrades := opera.Upgrades{Brio: true}

	// After the overflow is detected, remainingSize is set to 0
	evmProcessor.EXPECT().
		Execute(orderedTxs, uint64(10000), gomock.Any()).
		DoAndReturn(func(txs []*types.Transaction, gas uint64, size uint64) evmcore.ProcessSummary {
			require.Equal(t, uint64(0), size) // Ensure the user transactions are processed with zero remaining size
			return evmcore.ProcessSummary{}
		})

	processUserTransactions(evmProcessor, blockBuilder, orderedTxs, 10000, upgrades)
}

func TestProcessUserTransactions_RecordsOriginTransactionForAcceptedProcessedTransactions(t *testing.T) {
	ctrl := gomock.NewController(t)
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)

	transactions := []*types.Transaction{
		types.NewTx(&types.LegacyTx{Nonce: 0}),
		types.NewTx(&types.LegacyTx{Nonce: 1}),
		types.NewTx(&types.LegacyTx{Nonce: 2}),
	}

	extras := []*types.Transaction{
		types.NewTx(&types.LegacyTx{Nonce: 11}),
		types.NewTx(&types.LegacyTx{Nonce: 21}),
		types.NewTx(&types.LegacyTx{Nonce: 22}),
		types.NewTx(&types.LegacyTx{Nonce: 23}),
	}

	wantCausedBy := map[common.Hash]common.Hash{
		transactions[0].Hash(): transactions[0].Hash(),
		transactions[1].Hash(): transactions[1].Hash(),
		extras[0].Hash():       transactions[1].Hash(),
		extras[1].Hash():       transactions[2].Hash(),
		extras[2].Hash():       transactions[2].Hash(),
		// no entry for extras[3] since it has no receipt
	}

	evmProcessor.EXPECT().
		Execute(transactions, gomock.Any(), gomock.Any()).
		Return(evmcore.ProcessSummary{
			ProcessedTransactions: []evmcore.ProcessedTransaction{
				{Transaction: transactions[0], Receipt: &types.Receipt{}},
				{Transaction: transactions[1], Receipt: &types.Receipt{}},
				{Transaction: extras[0], Receipt: &types.Receipt{}},
				{Transaction: extras[1], Receipt: &types.Receipt{}},
				{Transaction: extras[2], Receipt: &types.Receipt{}},
				{Transaction: extras[3], Receipt: nil},
			},
			CausedBy: wantCausedBy,
		})

	gotCausedBy := processUserTransactions(
		evmProcessor,
		inter.NewBlockBuilder(),
		transactions,
		math.MaxUint64,
		opera.Upgrades{Brio: true},
	)
	require.Equal(t, wantCausedBy, gotCausedBy)
}

func TestProcessUserTransactions_BlockSizeLimitIsEnforcedStartingFromBrio(t *testing.T) {
	tests := map[string]struct {
		upgrades          opera.Upgrades
		expectedSizeLimit uint64
	}{
		"before Brio, no size limit is enforced": {
			upgrades:          opera.Upgrades{Brio: false},
			expectedSizeLimit: math.MaxUint64,
		},
		"with Brio, block size limit is enforced": {
			upgrades:          opera.Upgrades{Brio: true},
			expectedSizeLimit: uint64(params.MaxBlockSize - rlpEncodedMaxHeaderSizeInBytes),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
			blockBuilder := inter.NewBlockBuilder()

			// Ensure the evmProcessor is called with the expected size limit
			evmProcessor.EXPECT().Execute(gomock.Any(), gomock.Any(), test.expectedSizeLimit)

			processUserTransactions(
				evmProcessor, blockBuilder, []*types.Transaction{}, math.MaxUint64, test.upgrades)
		})
	}
}

func TestSpillBlockEvents(t *testing.T) {

	makeEventPayload :=
		func(gasUsed uint64, sig inter.Signature) fakePayload {
			return fakePayload{gasUsed: gasUsed, signature: sig}
		}

	tests := map[string]struct {
		maxBlockGas uint64
		events      map[hash.Event]fakePayload
		// The test uses mocks for payloads, use the signatures to uniquely identify
		// events in the result.
		expectedSignatures []inter.Signature
	}{
		"empty input returns empty set": {
			expectedSignatures: []inter.Signature{},
		},
		"single event with gas usage below limit is included": {
			maxBlockGas: 10,
			events: map[hash.Event]fakePayload{
				{0x42}: makeEventPayload(5, inter.Signature{0x42}),
			},
			expectedSignatures: []inter.Signature{{0x42}},
		},
		"single event with gas usage exceeding limit is spilled": {
			maxBlockGas: 10,
			events: map[hash.Event]fakePayload{
				{0x42}: makeEventPayload(11, inter.Signature{0x42}),
			},
			expectedSignatures: []inter.Signature{},
		},
		"multiple events with gas usage below limit are included": {
			maxBlockGas: 30,
			events: map[hash.Event]fakePayload{
				{0x42}: makeEventPayload(10, inter.Signature{0x42}),
				{0x43}: makeEventPayload(10, inter.Signature{0x43}),
				{0x44}: makeEventPayload(10, inter.Signature{0x44}),
			},
			expectedSignatures: []inter.Signature{{0x42}, {0x43}, {0x44}},
		},
		"multiple events with last gas usage exceeding limit are spilled": {
			maxBlockGas: 20,
			events: map[hash.Event]fakePayload{
				{0x42}: makeEventPayload(1, inter.Signature{0x42}),
				{0x43}: makeEventPayload(1, inter.Signature{0x43}),
				{0x44}: makeEventPayload(21, inter.Signature{0x44}), // last event checked first
			},
			expectedSignatures: []inter.Signature{},
		},
		"multiple events are included until gas limit is reached, rest is spilled": {
			maxBlockGas: 20,
			events: map[hash.Event]fakePayload{
				{0x42}: makeEventPayload(1, inter.Signature{0x42}),
				{0x43}: makeEventPayload(10, inter.Signature{0x43}),
				{0x44}: makeEventPayload(10, inter.Signature{0x44}),
				{0x45}: makeEventPayload(10, inter.Signature{0x45}), // last event checked first
			},
			expectedSignatures: []inter.Signature{{0x44}, {0x45}},
		},
		"multiple events are included until gas limit is exceeded, rest is spilled even if they would fit independently": {
			maxBlockGas: 20,
			events: map[hash.Event]fakePayload{
				{0x42}: makeEventPayload(1, inter.Signature{0x42}),
				{0x43}: makeEventPayload(11, inter.Signature{0x43}),
				{0x44}: makeEventPayload(10, inter.Signature{0x44}),
			},
			expectedSignatures: []inter.Signature{{0x44}},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			events := make([]hash.Event, 0, len(test.events))
			for e := range test.events {
				events = append(events, e)
			}
			// tests are order-dependent, so sort inputs
			slices.SortFunc(events, func(a, b hash.Event) int {
				return bytes.Compare(a[:], b[:])
			})

			getEventPayload := func(id hash.Event) inter.EventPayloadI {
				if payload, ok := test.events[id]; ok {
					return &payload
				}
				return nil
			}

			computed := spillBlockEvents(events, test.maxBlockGas, getEventPayload)
			foundSignatures := make([]inter.Signature, 0, len(computed))
			for _, event := range computed {
				foundSignatures = append(foundSignatures, event.Sig())
			}
			require.Equal(t, test.expectedSignatures, foundSignatures)
		})
	}
}

func TestConsensusCallback_TxCausedBy_UsesOriginTxForCreatorLookupFromBrio(t *testing.T) {
	tests := map[string]struct {
		upgrades             opera.Upgrades
		wantDerivedTxCreator idx.ValidatorID
	}{
		"with Brio, derived tx uses origin tx's event creator": {
			upgrades:             opera.GetBrioUpgrades(),
			wantDerivedTxCreator: idx.ValidatorID(1),
		},
		"with Canto, derived tx uses origin tx's event creator": {
			upgrades:             opera.GetCantoUpgrades(),
			wantDerivedTxCreator: idx.ValidatorID(1),
		},
		"without Brio, derived tx uses its own txPosition (zero, not in any event)": {
			upgrades:             opera.GetAllegroUpgrades(),
			wantDerivedTxCreator: idx.ValidatorID(0),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			// Store has 1 validator (ValidatorID 1).
			store := newInMemoryStoreWithGenesisData(t, test.upgrades, 1, 2)

			// originTx is the sponsored transaction included in validator 1's event.
			// derivedTx (payment tx) only appears in the EVM execution output, not in any event.
			originTx := types.NewTx(&types.LegacyTx{Nonce: 1})
			derivedTx := types.NewTx(&types.LegacyTx{Nonce: 2})

			originReceipt := &types.Receipt{TxHash: originTx.Hash()}
			derivedReceipt := &types.Receipt{TxHash: derivedTx.Hash()}

			causedBy := map[common.Hash]common.Hash{
				originTx.Hash():  originTx.Hash(),
				derivedTx.Hash(): originTx.Hash(),
			}

			// Create a version-1 event from validator 1 containing originTx.
			// Version-3 events cannot carry transactions directly (they use proposals),
			// so version 1 is used here. The payload hash must be set explicitly.
			var txEventBuilder inter.MutableEventPayload
			txEventBuilder.SetVersion(1)
			txEventBuilder.SetEpoch(2)
			txEventBuilder.SetCreator(idx.ValidatorID(1))
			txEventBuilder.SetMedianTime(store.GetLatestBlock().Time + 500)
			txEventBuilder.SetTxs(types.Transactions{originTx})
			txEventBuilder.SetPayloadHash(inter.CalcPayloadHash(&txEventBuilder))
			txEvent := txEventBuilder.Build()

			// Create the atropos event.
			var atroposBuilder inter.MutableEventPayload
			atroposBuilder.SetVersion(3)
			atroposBuilder.SetEpoch(2)
			atroposBuilder.SetMedianTime(store.GetLatestBlock().Time + 1000)
			atropos := atroposBuilder.Build()

			// Publish events in the store.
			store.SetEvent(txEvent)
			store.SetEvent(atropos)

			ctrl := gomock.NewController(t)
			_any := gomock.Any()

			confirmedEventProcessor := blockproc.NewMockConfirmedEventsProcessor(ctrl)
			confirmedEventProcessor.EXPECT().Finalize(_any, _any).Return(iblockproc.BlockState{})
			confirmedEventProcessor.EXPECT().ProcessConfirmedEvent(_any).AnyTimes()

			eventsModule := blockproc.NewMockConfirmedEventsModule(ctrl)
			eventsModule.EXPECT().Start(_any, _any).Return(confirmedEventProcessor)

			sealer := blockproc.NewMockSealerProcessor(ctrl)
			sealer.EXPECT().EpochSealing().Return(false)

			sealerModule := blockproc.NewMockSealerModule(ctrl)
			sealerModule.EXPECT().Start(_any, _any, _any).Return(sealer)

			// Capture the creator argument passed to OnNewReceipt for each receipt.
			capturedCreators := map[common.Hash]idx.ValidatorID{}
			txListener := blockproc.NewMockTxListener(ctrl)
			txListener.EXPECT().Finalize().Return(iblockproc.BlockState{}).AnyTimes()
			txListener.EXPECT().OnNewReceipt(_any, _any, _any, _any, _any).
				DoAndReturn(func(_ *types.Transaction, r *types.Receipt, creator idx.ValidatorID, _, _ *big.Int) {
					capturedCreators[r.TxHash] = creator
				}).Times(2)

			txListenerModule := blockproc.NewMockTxListenerModule(ctrl)
			txListenerModule.EXPECT().Start(_any, _any, _any).Return(txListener)

			// EVM processor: 3 Execute calls in order (pre-internal, post-internal, user txs).
			evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
			userSummary := evmcore.ProcessSummary{
				ProcessedTransactions: []evmcore.ProcessedTransaction{
					{Transaction: originTx, Receipt: originReceipt},
					{Transaction: derivedTx, Receipt: derivedReceipt},
				},
				CausedBy: causedBy,
			}
			preInternal := evmProcessor.EXPECT().Execute(_any, _any, _any).Return(evmcore.ProcessSummary{})
			postInternal := evmProcessor.EXPECT().Execute(_any, _any, _any).Return(evmcore.ProcessSummary{})
			userTxs := evmProcessor.EXPECT().Execute(_any, _any, _any).Return(userSummary)
			gomock.InOrder(preInternal, postInternal, userTxs)

			evmProcessor.EXPECT().Finalize().Return(&evmcore.EvmBlock{
				EvmHeader: evmcore.EvmHeader{
					BaseFee: big.NewInt(0),
					TxHash:  common.Hash{1, 2, 3},
				},
				Transactions: types.Transactions{originTx, derivedTx},
			}, 0, types.Receipts{originReceipt, derivedReceipt}, nil)

			evmModule := blockproc.NewMockEVM(ctrl)
			evmModule.EXPECT().Start(_any, _any, _any, _any, _any, _any, _any, _any, _any, _any).Return(evmProcessor)

			txTransactor := blockproc.NewMockTxTransactor(ctrl)
			txTransactor.EXPECT().PopInternalTxs(_any, _any, _any, _any, _any).Return(types.Transactions{}).AnyTimes()

			proc := BlockProc{
				EventsModule:     eventsModule,
				SealerModule:     sealerModule,
				TxListenerModule: txListenerModule,
				EVMModule:        evmModule,
				PreTxTransactor:  txTransactor,
				PostTxTransactor: txTransactor,
			}

			stop := make(chan struct{})
			var workerWaitGroup sync.WaitGroup
			workers := workers.New(&workerWaitGroup, stop, 1)
			workers.Start(1)
			defer func() {
				close(stop)
				workerWaitGroup.Wait()
			}()

			var callbackWaitGroup sync.WaitGroup
			bootstrapping := false
			blockBusyFlag := uint32(0)
			emitters := []*emitter.Emitter{}
			beginBlock := consensusCallbackBeginBlockFn(
				workers, &callbackWaitGroup, &blockBusyFlag, store, NewLedger(store, evmModule, nil, false), proc, false, nil, &emitters, nil, &bootstrapping,
			)

			callbacks := beginBlock(&lachesis.Block{Atropos: atropos.ID()})
			callbacks.ApplyEvent(txEvent)
			callbacks.ApplyEvent(atropos)
			callbacks.EndBlock()
			callbackWaitGroup.Wait()

			// The origin tx's creator is always resolved from its event.
			require.Equal(t, idx.ValidatorID(1), capturedCreators[originTx.Hash()],
				"origin tx should use its own event creator")
			// The derived tx's creator depends on whether Brio is enabled.
			require.Equal(t, test.wantDerivedTxCreator, capturedCreators[derivedTx.Hash()],
				"derived tx creator should match expected")
		})
	}
}

func TestApplyTransactionPriorities_FeatureDisabled_IsNoOp(t *testing.T) {
	txs := types.Transactions{
		types.NewTransaction(0, common.Address{0x1}, big.NewInt(0), 21000, big.NewInt(1), nil),
		types.NewTransaction(1, common.Address{0x2}, big.NewInt(0), 21000, big.NewInt(1), nil),
	}
	rules := opera.FakeNetRules(opera.GetBrioUpgrades()) // TransactionPriorities == false

	// all interfaces are nil, so if they would be called the test would panic
	got := applyTransactionPriorities(
		txs, rules,
		nil, // chainCfg
		nil, // statedb
		nil, // reader
		nil, // signer
		0, 0, common.Hash{}, nil,
		priorityFailureMeters{},
	)
	require.Equal(t, txs, got)
}

func TestApplyTransactionPriorities_EmptyInput_IsNoOp(t *testing.T) {
	upgrades := opera.GetBrioUpgrades()
	upgrades.TransactionPriorities = true
	rules := opera.FakeNetRules(upgrades)

	got := applyTransactionPriorities(
		types.Transactions{},
		rules,
		nil, // chainCfg
		nil, // statedb
		nil, // reader
		nil, // signer
		0, 0, common.Hash{}, nil,
		priorityFailureMeters{},
	)
	require.Empty(t, got)
}

func TestApplyTransactionPriorities_EveryQueryIsWrappedInAnInterTxSnapshot(t *testing.T) {
	ctrl := gomock.NewController(t)

	rules := opera.FakeNetRules(opera.GetBrioUpgrades())
	rules.Upgrades.TransactionPriorities = true
	chainCfg := opera.CreateTransientEvmChainConfig(rules.NetworkID, nil, 1)
	signer := types.LatestSigner(chainCfg)

	var snapshots, reverts []int
	statedb := newRegistryStateDB(ctrl, registry.GetCode(), emptyRegistryStorage)
	statedb.EXPECT().InterTxSnapshot().DoAndReturn(func() int {
		snapshots = append(snapshots, len(snapshots))
		return len(snapshots) - 1
	}).AnyTimes()
	statedb.EXPECT().RevertToInterTxSnapshot(gomock.Any()).Do(func(id int) {
		reverts = append(reverts, id)
	}).AnyTimes()

	txs := types.Transactions{makeSignedTx(t, signer), makeSignedTx(t, signer)}
	parent := &evmcore.EvmHeader{Hash: common.Hash{0xae}, BaseFee: big.NewInt(1), GasUsed: 10_000}

	got := applyTransactionPriorities(
		txs, rules, chainCfg, statedb, nil, signer,
		1, inter.Timestamp(1234), common.Hash{0x1}, parent,
		noPriorityFailures(ctrl),
	)

	require.Equal(t, txs, got) // empty storage => nothing prioritized

	// One isolated query for the config plus one per transaction, each reverted
	// to the snapshot it took.
	require.Equal(t, []int{0, 1, 2}, snapshots)
	require.Equal(t, []int{0, 1, 2}, reverts)
}

func TestApplyTransactionPriorities_MissingRegistry_CountsConfigAndTxFailuresSeparately(t *testing.T) {
	ctrl := gomock.NewController(t)

	rules := opera.FakeNetRules(opera.GetBrioUpgrades())
	rules.Upgrades.TransactionPriorities = true
	chainCfg := opera.CreateTransientEvmChainConfig(rules.NetworkID, nil, 1)
	signer := types.LatestSigner(chainCfg)

	// No registry code deployed, so the config query and every per-transaction
	// query fail.
	statedb := newRegistryStateDB(ctrl, nil, emptyRegistryStorage)
	statedb.EXPECT().InterTxSnapshot().Return(0).Times(3) // config plus one per tx
	statedb.EXPECT().RevertToInterTxSnapshot(gomock.Any()).Times(3)

	configFailures := NewMockmetricCounter(ctrl)
	configFailures.EXPECT().Mark(int64(1))
	txFailures := NewMockmetricCounter(ctrl)
	txFailures.EXPECT().Mark(int64(1)).Times(2)

	txs := types.Transactions{makeSignedTx(t, signer), makeSignedTx(t, signer)}
	parent := &evmcore.EvmHeader{Hash: common.Hash{0xae}, BaseFee: big.NewInt(1), GasUsed: 10_000}

	got := applyTransactionPriorities(
		txs, rules, chainCfg, statedb, nil, signer,
		1, inter.Timestamp(1234), common.Hash{0x1}, parent,
		priorityFailureMeters{config: configFailures, txs: txFailures},
	)
	require.Equal(t, txs, got)
}

func TestApplyTransactionPriorities_UsesEvmClassifier(t *testing.T) {
	ctrl := gomock.NewController(t)

	rules := opera.FakeNetRules(opera.GetBrioUpgrades())
	rules.Upgrades.TransactionPriorities = true
	chainCfg := opera.CreateTransientEvmChainConfig(rules.NetworkID, nil, 1)
	signer := types.LatestSigner(chainCfg)

	plainTx := makeSignedTx(t, signer)
	prioritizedTx := makeSignedTx(t, signer)
	prioritizedSender, err := types.Sender(signer, prioritizedTx)
	require.NoError(t, err)
	prioritizedSlot := senderPriorityStorageSlot(prioritizedSender)

	statedb := newRegistryStateDB(ctrl, registry.GetCode(),
		func(addr common.Address, slot common.Hash) common.Hash {
			if addr == registry.GetAddress() && slot == prioritizedSlot {
				return packSenderPriority(1, 0, 1)
			}
			return common.Hash{}
		},
	)
	statedb.EXPECT().InterTxSnapshot().Return(0).AnyTimes()
	statedb.EXPECT().RevertToInterTxSnapshot(gomock.Any()).AnyTimes()

	parent := &evmcore.EvmHeader{Hash: common.Hash{0xae}, BaseFee: big.NewInt(1), GasUsed: 10_000}

	got := applyTransactionPriorities(
		types.Transactions{plainTx, prioritizedTx}, rules, chainCfg, statedb, nil, signer,
		1, inter.Timestamp(1234), common.Hash{0x1}, parent,
		noPriorityFailures(ctrl),
	)
	require.Equal(t, types.Transactions{prioritizedTx, plainTx}, got)
}

func TestPriorityQueryHeader_DerivesFieldsFromConsensusInputs(t *testing.T) {
	rules := opera.FakeNetRules(opera.GetBrioUpgrades())
	parent := &evmcore.EvmHeader{
		Hash:     common.Hash{0xae},
		BaseFee:  big.NewInt(1000),
		GasUsed:  10_000,
		Duration: time.Second,
	}
	blockIdx := idx.Block(42)
	blockTime := inter.Timestamp(1234)
	randao := common.Hash{0x1}

	header := priorityQueryHeader(rules, blockIdx, blockTime, randao, parent)

	wantBaseFee := gasprice.GetBaseFeeForNextBlock(gasprice.ParentBlockInfo{
		BaseFee:  parent.BaseFee,
		Duration: parent.Duration,
		GasUsed:  parent.GasUsed,
	}, rules.Economy)

	require.Equal(t, new(big.Int).SetUint64(uint64(blockIdx)), header.Number)
	require.Equal(t, parent.Hash, header.ParentHash)
	require.Equal(t, blockTime, header.Time)
	require.Equal(t, evmcore.GetCoinbase(), header.Coinbase)
	require.Equal(t, rules.Blocks.MaxBlockGas, header.GasLimit)
	require.Equal(t, wantBaseFee, header.BaseFee)
	require.Equal(t, evmcore.GetBlobBaseFee().ToBig(), header.BlobBaseFee)
	require.Equal(t, randao, header.PrevRandao)
}

type fakePayload struct {
	inter.EventPayloadI // just here to satisfy the interface
	signature           inter.Signature
	gasUsed             uint64
}

func (p *fakePayload) Sig() inter.Signature {
	return p.signature
}
func (p *fakePayload) GasPowerUsed() uint64 {
	return p.gasUsed
}

// newRegistryStateDB returns a StateDB mock hosting the given code at the
// priority registry address and resolving all storage reads through storage.
// The intra-transaction snapshots taken by the EVM itself are stubbed out;
// callers add expectations for the inter-transaction snapshots that isolate the
// individual registry queries.
func newRegistryStateDB(
	ctrl *gomock.Controller,
	code []byte,
	storage func(common.Address, common.Hash) common.Hash,
) *state.MockStateDB {
	any := gomock.Any()
	statedb := state.NewMockStateDB(ctrl)
	statedb.EXPECT().Exist(any).Return(true).AnyTimes()
	statedb.EXPECT().GetCode(registry.GetAddress()).Return(code).AnyTimes()
	statedb.EXPECT().GetCodeHash(registry.GetAddress()).Return(crypto.Keccak256Hash(code)).AnyTimes()
	statedb.EXPECT().GetState(any, any).DoAndReturn(storage).AnyTimes()
	statedb.EXPECT().GetBalance(any).Return(uint256.NewInt(1e18)).AnyTimes()
	statedb.EXPECT().GetNonce(any).Return(uint64(0)).AnyTimes()
	statedb.EXPECT().Snapshot().Return(0).AnyTimes()
	statedb.EXPECT().RevertToSnapshot(any).AnyTimes()
	statedb.EXPECT().SubBalance(any, any, any).AnyTimes()
	statedb.EXPECT().AddBalance(any, any, any).AnyTimes()
	statedb.EXPECT().AddRefund(any).AnyTimes()
	statedb.EXPECT().SubRefund(any).AnyTimes()
	statedb.EXPECT().GetRefund().Return(uint64(0)).AnyTimes()
	statedb.EXPECT().SlotInAccessList(any, any).AnyTimes()
	statedb.EXPECT().AddSlotToAccessList(any, any).AnyTimes()
	return statedb
}

// noPriorityFailures returns failure meters that fail the test if a failure is
// reported to them.
func noPriorityFailures(ctrl *gomock.Controller) priorityFailureMeters {
	return priorityFailureMeters{
		config: NewMockmetricCounter(ctrl),
		txs:    NewMockmetricCounter(ctrl),
	}
}

// emptyRegistryStorage resolves every registry storage slot to zero, under which
// no transaction is prioritized.
func emptyRegistryStorage(common.Address, common.Hash) common.Hash {
	return common.Hash{}
}

// makeSignedTx creates a 21k-gas transaction signed by a fresh key, so that each
// call yields a distinct sender.
func makeSignedTx(t *testing.T, signer types.Signer) *types.Transaction {
	t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	to := common.Address{0xaa}
	return types.MustSignNewTx(key, signer, &types.LegacyTx{
		To:       &to,
		Gas:      21000,
		GasPrice: big.NewInt(1),
	})
}

// makeSignedSetCodeTxWithoutAuthorizations creates a set-code transaction with
// an empty authorization list, signed by a fresh key. Such a transaction is
// non-permissible.
func makeSignedSetCodeTxWithoutAuthorizations(t *testing.T, signer types.Signer, chainID uint64) *types.Transaction {
	t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	return types.MustSignNewTx(key, signer, &types.SetCodeTx{
		ChainID: uint256.NewInt(chainID),
		Gas:     21_000,
	})
}

// senderPriorityStorageSlot returns the storage slot holding the priority of the
// given sender in the priority registry (the `senderPriority` mapping at slot 0).
func senderPriorityStorageSlot(sender common.Address) common.Hash {
	return crypto.Keccak256Hash(common.LeftPadBytes(sender.Bytes(), 32), make([]byte, 32))
}

// packSenderPriority packs a registry Priority{level, weight, id} into its
// single storage word: level in bits [0,64), weight in [64,128), id in [128,256).
func packSenderPriority(level, weight, id uint64) common.Hash {
	v := uint256.NewInt(level)
	v.Or(v, new(uint256.Int).Lsh(uint256.NewInt(weight), 64))
	v.Or(v, new(uint256.Int).Lsh(uint256.NewInt(id), 128))
	return common.Hash(v.Bytes32())
}

func runPreAndPostCanto(t *testing.T, pre opera.Upgrades, test func(*testing.T, opera.Upgrades)) {
	for name, upgrades := range map[string]opera.Upgrades{
		"pre-Canto": pre,
		"Canto":     opera.GetCantoUpgrades(),
	} {
		t.Run(name, func(t *testing.T) {
			test(t, upgrades)
		})
	}
}
