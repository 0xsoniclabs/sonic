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
	"fmt"
	"testing"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/emitter"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/iblockproc"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/utils/concurrent"
	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestEthApiBackend_GetNetworkRules_LoadsRulesFromEpoch(t *testing.T) {
	require := require.New(t)

	blockNumber := idx.Block(12)
	epoch := idx.Epoch(3)

	store, err := NewMemStore(t)
	require.NoError(err)

	store.SetBlock(
		blockNumber,
		inter.NewBlockBuilder().
			WithNumber(uint64(blockNumber)).
			WithEpoch(epoch).
			Build(),
	)
	require.True(store.HasBlock(blockNumber))
	setLatestBlockIndex(store, blockNumber)

	rules := opera.FakeNetRules(opera.Upgrades{})
	rules.Name = "test-rules"

	store.SetHistoryBlockEpochState(
		epoch,
		iblockproc.BlockState{},
		iblockproc.EpochState{
			Epoch: epoch,
			Rules: rules,
		},
	)

	backend := &EthAPIBackend{
		svc: &Service{
			store: store,
		},
		state: &EvmStateReader{
			store: store,
		},
	}

	got, err := backend.GetNetworkRules(t.Context(), blockNumber)
	require.NoError(err)

	// Rules contain functions that cannot be compared directly,
	// so we compare their string representations.
	want := fmt.Sprintf("%+v", rules)
	have := fmt.Sprintf("%+v", got)
	require.Equal(want, have, "Network rules do not match")
}

func TestEthApiBackend_GetNetworkRules_MissingBlockReturnsNilRules(t *testing.T) {
	require := require.New(t)

	blockNumber := idx.Block(12)

	store, err := NewMemStore(t)
	require.NoError(err)
	require.False(store.HasBlock(blockNumber))
	setLatestBlockIndex(store, blockNumber)

	backend := &EthAPIBackend{
		state: &EvmStateReader{
			store: store,
		},
	}

	rules, err := backend.GetNetworkRules(t.Context(), blockNumber)
	require.NoError(err)
	require.Nil(rules)
}

func TestEthApiBackend_GetTransaction_ReturnsTransactionAtItsPosition(t *testing.T) {
	require := require.New(t)

	store, err := NewMemStore(t)
	require.NoError(err)

	tx := types.NewTx(&types.LegacyTx{Nonce: 1})
	store.evm.SetTx(tx.Hash(), tx)
	store.evm.SetTxPosition(tx.Hash(), evmstore.TxPosition{Block: 42, BlockOffset: 7})
	setLatestBlockIndex(store, 42)

	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{TxIndex: true},
			store:  store,
		},
	}

	got, block, offset, err := backend.GetTransaction(t.Context(), tx.Hash())
	require.NoError(err)
	require.Equal(tx.Hash(), got.Hash())
	require.Equal(uint64(42), block)
	require.Equal(uint64(7), offset)
}

// TestEthApiBackend_GetTransaction_IsNotReportedBeforeItsBlockIsPublished
// checks that a transaction is reported as unknown while the latest block index
// does not cover the block it was included in. The transaction index is written
// before that index is advanced; reporting the transaction in between would let
// a client obtain its receipt while queries resolving "latest" still answer from
// the preceding block.
func TestEthApiBackend_GetTransaction_IsNotReportedBeforeItsBlockIsPublished(t *testing.T) {
	require := require.New(t)

	const blockNumber = idx.Block(42)

	store, err := NewMemStore(t)
	require.NoError(err)

	tx := types.NewTx(&types.LegacyTx{Nonce: 1})
	store.evm.SetTx(tx.Hash(), tx)
	store.evm.SetTxPosition(tx.Hash(), evmstore.TxPosition{Block: blockNumber, BlockOffset: 7})

	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{TxIndex: true},
			store:  store,
		},
	}

	setLatestBlockIndex(store, blockNumber-1)
	require.Nil(backend.GetTxPosition(tx.Hash()),
		"a transaction of an unpublished block must not be reported")
	got, _, _, err := backend.GetTransaction(t.Context(), tx.Hash())
	require.NoError(err)
	require.Nil(got, "a transaction of an unpublished block must not be reported")

	setLatestBlockIndex(store, blockNumber)
	got, block, offset, err := backend.GetTransaction(t.Context(), tx.Hash())
	require.NoError(err)
	require.Equal(tx.Hash(), got.Hash())
	require.Equal(uint64(blockNumber), block)
	require.Equal(uint64(7), offset)
}

func TestEthApiBackend_GetTransaction_ReportsCorruptedIndexIfBodyIsMissing(t *testing.T) {
	require := require.New(t)

	store, err := NewMemStore(t)
	require.NoError(err)

	txHash := common.Hash{1}
	store.evm.SetTxPosition(txHash, evmstore.TxPosition{Block: 42, BlockOffset: 7})
	setLatestBlockIndex(store, 42)

	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{TxIndex: true},
			store:  store,
		},
	}

	_, _, _, err = backend.GetTransaction(t.Context(), txHash)
	require.ErrorContains(err, "index is corrupted")
}

func TestEthApiBackend_IsTestOnlyApiEnabled_ReturnsConfigFlagValue(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("enabled=%v", enabled), func(t *testing.T) {
			require := require.New(t)

			backend := &EthAPIBackend{
				svc: &Service{
					config: Config{
						EnableTestOnlyApi: enabled,
					},
				},
			}

			result := backend.IsTestOnlyApiEnabled()
			require.Equal(enabled, result)
		})
	}
}

func TestEthApiBackend_ProposeTransactions_ReturnsErrorWhenTestOnlyApiDisabled(t *testing.T) {
	require := require.New(t)

	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{
				EnableTestOnlyApi: false,
			},
		},
	}

	err := backend.ProposeTransactions(nil)
	require.Error(err)
	require.Contains(err.Error(), "disabled")
}

func TestEthApiBackend_ProposeTransactions_ReturnsErrorWhenNoEmitters(t *testing.T) {
	require := require.New(t)

	backend := &EthAPIBackend{
		svc: &Service{
			config:   Config{EnableTestOnlyApi: true},
			emitters: []*emitter.Emitter{}, // No emitters available
		},
	}

	err := backend.ProposeTransactions(nil)
	require.Error(err)
	require.Contains(err.Error(), "no emitters")
}

func TestEthApiBackend_proposeTransactionsInternal_ForwardsRequestToEmitter(t *testing.T) {
	ctrl := gomock.NewController(t)
	emitter := NewMockforceableEmitter(ctrl)

	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{EnableTestOnlyApi: true},
		},
	}

	txs := []*types.Transaction{
		types.NewTx(&types.LegacyTx{Nonce: 1}),
		types.NewTx(&types.LegacyTx{Nonce: 2}),
	}

	emitter.EXPECT().ForceEventEmissionForTesting(txs).Return(nil)
	require.NoError(t, backend.proposeTransactionsInternal(txs, emitter))
}

func TestEthApiBackend_proposeTransactionsInternal_ReturnsEmissionIssue(t *testing.T) {
	ctrl := gomock.NewController(t)
	emitter := NewMockforceableEmitter(ctrl)

	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{EnableTestOnlyApi: true},
		},
	}

	issue := fmt.Errorf("injected test issue")

	emitter.EXPECT().ForceEventEmissionForTesting(nil).Return(issue)
	require.ErrorIs(t, backend.proposeTransactionsInternal(nil, emitter), issue)
}

func TestEthApiBackend_AddTransactions_ReturnsErrorWhenTestOnlyApiDisabled(t *testing.T) {
	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{EnableTestOnlyApi: false},
		},
	}

	err := backend.AddTransactions(nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "disabled")
}

func TestEthApiBackend_AddTransactions_ReturnsErrorWhenTxPoolMissing(t *testing.T) {
	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{EnableTestOnlyApi: true},
		},
	}

	err := backend.AddTransactions(nil)
	require.Error(t, err)
	require.Contains(t, err.Error(), "no transaction pool")
}

func TestEthApiBackend_AddTransactions_ForwardsTransactionsToPool(t *testing.T) {
	ctrl := gomock.NewController(t)
	pool := NewMockTxPool(ctrl)

	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{EnableTestOnlyApi: true},
			txpool: pool,
		},
	}

	txs := []*types.Transaction{
		types.NewTx(&types.LegacyTx{Nonce: 1}),
		types.NewTx(&types.LegacyTx{Nonce: 2}),
	}

	pool.EXPECT().AddLocals(types.Transactions(txs)).Return([]error{nil, nil})
	require.NoError(t, backend.AddTransactions(txs))
}

func TestEthApiBackend_AddTransactions_ReturnsPoolRejections(t *testing.T) {
	ctrl := gomock.NewController(t)
	pool := NewMockTxPool(ctrl)

	backend := &EthAPIBackend{
		svc: &Service{
			config: Config{EnableTestOnlyApi: true},
			txpool: pool,
		},
	}

	issue := fmt.Errorf("injected test issue")

	pool.EXPECT().AddLocals(gomock.Any()).Return([]error{nil, issue})
	require.ErrorIs(t, backend.AddTransactions(nil), issue)
}

func TestEthApiBackend_epochWithDefault_RejectsEpochsAboveUint32Max(t *testing.T) {
	const currentEpoch = idx.Epoch(1000)

	store, err := NewMemStore(t)
	require.NoError(t, err)
	store.SetBlockEpochState(iblockproc.BlockState{}, iblockproc.EpochState{Epoch: currentEpoch})
	backend := &EthAPIBackend{
		svc: &Service{
			store: store,
		},
	}

	// 2^32 + currentEpoch truncates to currentEpoch when cast to uint32,
	// so a naive idx.Epoch(epoch) <= current check would incorrectly accept it.
	outOfRange := rpc.BlockNumber(1<<32 + int64(currentEpoch))
	_, err = backend.epochWithDefault(t.Context(), outOfRange)
	require.Error(t, err, "epoch value above uint32 max must be rejected")
}

func newBackendAtEpoch(t *testing.T, epoch idx.Epoch) (*Store, *EthAPIBackend) {
	store, err := NewMemStore(t)
	require.NoError(t, err)
	store.SetBlockEpochState(iblockproc.BlockState{}, iblockproc.EpochState{Epoch: epoch})
	store.loadEpochStore(epoch)
	return store, &EthAPIBackend{svc: &Service{store: store}}
}

func TestEthApiBackend_GetHeads_ReturnsHeadsOfOpenEpoch(t *testing.T) {
	const epoch = idx.Epoch(3)
	store, backend := newBackendAtEpoch(t, epoch)

	want := hash.Events{hash.BytesToEvent([]byte{1}), hash.BytesToEvent([]byte{2})}
	store.SetHeads(epoch, concurrent.WrapEventsSet(want.Set()))

	for _, selector := range []rpc.BlockNumber{rpc.BlockNumber(epoch), rpc.PendingBlockNumber} {
		got, err := backend.GetHeads(t.Context(), selector)
		require.NoError(t, err, selector)
		require.ElementsMatch(t, want, got, selector)
	}
}

func TestEthApiBackend_GetHeads_ReportsUnavailableHeadsForSealedEpoch(t *testing.T) {
	const epoch = idx.Epoch(3)
	_, backend := newBackendAtEpoch(t, epoch)

	for _, sealed := range []rpc.BlockNumber{rpc.BlockNumber(epoch - 1), rpc.LatestBlockNumber} {
		_, err := backend.GetHeads(t.Context(), sealed)
		require.ErrorIs(t, err, errHeadsUnavailable, sealed)
	}
}

func TestEthApiBackend_GetHeads_ReportsUnavailableHeadsWhileEpochStoreLagsBehindEpochState(t *testing.T) {
	const epoch = idx.Epoch(3)
	store, backend := newBackendAtEpoch(t, epoch)

	// Sealing publishes the new epoch state before switchEpochTo swaps the
	// epoch store, so the open epoch briefly has no epoch store at all.
	store.SetBlockEpochState(iblockproc.BlockState{}, iblockproc.EpochState{Epoch: epoch + 1})

	var err error
	require.NotPanics(t, func() {
		_, err = backend.GetHeads(t.Context(), rpc.PendingBlockNumber)
	})
	require.ErrorIs(t, err, errHeadsUnavailable)
}

func TestEthApiBackend_HeaderByNumber_MatchesTheFullBlockWithoutReadingIt(t *testing.T) {
	require := require.New(t)
	store, err := NewMemStore(t)
	require.NoError(err)

	for n := idx.Block(0); n < 3; n++ {
		builder := inter.NewBlockBuilder().WithNumber(uint64(n))
		for i := range int(n) {
			tx := types.NewTx(&types.LegacyTx{Nonce: uint64(n)*10 + uint64(i)})
			store.evm.SetTx(tx.Hash(), tx)
			builder.AddTransaction(tx, &types.Receipt{})
		}
		block := builder.Build()
		store.SetBlock(n, block)
		store.SetBlockIndex(block.Hash(), n)
	}
	setLatestBlockIndex(store, 2)
	backend := &EthAPIBackend{svc: &Service{store: store}, state: &EvmStateReader{store: store}}

	numbers := []rpc.BlockNumber{0, 1, 2, rpc.LatestBlockNumber}
	headers := make([]*evmcore.EvmHeader, len(numbers))
	for i, number := range numbers {
		header, err := backend.HeaderByNumber(t.Context(), number)
		require.NoError(err)
		require.Nil(store.evm.GetCachedEvmBlock(idx.Block(header.Number.Uint64())), "block %d read with its transactions", number)
		headers[i] = header
	}
	for i, number := range numbers {
		block, err := backend.BlockByNumber(t.Context(), number)
		require.NoError(err)
		require.Equal(block.Header(), headers[i], "block %d", number)
	}

	header, err := backend.HeaderByNumber(t.Context(), 3)
	require.NoError(err)
	require.Nil(header)
}

func TestEthApiBackend_HeaderByHash_ReturnsHeaderOrNilForUnknownHash(t *testing.T) {
	require := require.New(t)
	store, err := NewMemStore(t)
	require.NoError(err)
	block := inter.NewBlockBuilder().WithNumber(1).Build()
	store.SetBlock(1, block)
	store.SetBlockIndex(block.Hash(), 1)
	setLatestBlockIndex(store, 1)
	backend := &EthAPIBackend{svc: &Service{store: store}, state: &EvmStateReader{store: store}}

	header, err := backend.HeaderByHash(t.Context(), block.Hash())
	require.NoError(err)
	require.NotNil(header)
	require.Equal(block.Hash(), header.Hash)

	header, err = backend.HeaderByHash(t.Context(), common.Hash{0xde, 0xad})
	require.NoError(err)
	require.Nil(header)
}

func TestEthApiBackend_ResolveRpcBlockNumberOrHash_ResolvesNumbersTagsAndHashes(t *testing.T) {
	store, err := NewMemStore(t)
	require.NoError(t, err)
	setLatestBlockIndex(store, 42)
	known := common.Hash{1}
	store.SetBlockIndex(known, 7)
	backend := &EthAPIBackend{svc: &Service{store: store}, state: &EvmStateReader{store: store}}

	tests := map[string]struct {
		selector rpc.BlockNumberOrHash
		want     idx.Block
	}{
		"number":    {rpc.BlockNumberOrHashWithNumber(5), 5},
		"latest":    {rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber), 42},
		"pending":   {rpc.BlockNumberOrHashWithNumber(rpc.PendingBlockNumber), 42},
		"safe":      {rpc.BlockNumberOrHashWithNumber(rpc.SafeBlockNumber), 42},
		"finalized": {rpc.BlockNumberOrHashWithNumber(rpc.FinalizedBlockNumber), 42},
		"earliest":  {rpc.BlockNumberOrHashWithNumber(rpc.EarliestBlockNumber), 0},
		"hash":      {rpc.BlockNumberOrHashWithHash(known, false), 7},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := backend.ResolveRpcBlockNumberOrHash(t.Context(), test.selector)
			require.NoError(t, err)
			require.Equal(t, test.want, got)
		})
	}

	_, err = backend.ResolveRpcBlockNumberOrHash(t.Context(), rpc.BlockNumberOrHashWithHash(common.Hash{2}, false))
	require.ErrorContains(t, err, "block not found")
	_, err = backend.ResolveRpcBlockNumberOrHash(t.Context(), rpc.BlockNumberOrHash{})
	require.ErrorContains(t, err, "unknown header selector")
}
