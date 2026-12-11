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

package ethapi

import (
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	reflect "reflect"
	"strings"
	"testing"
	"time"

	cc "github.com/0xsoniclabs/carmen/go/common"
	"github.com/0xsoniclabs/carmen/go/common/amount"
	"github.com/0xsoniclabs/carmen/go/common/immutable"
	"github.com/0xsoniclabs/carmen/go/common/witness"
	freeze_registry "github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	"github.com/0xsoniclabs/sonic/gossip/gasprice"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common/hexutil"
	geth_math "github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/consensus"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/eth/tracers"
	// Register the native and built-in JS tracers into tracers.DefaultDirectory,
	// mirroring the blank imports in cmd/sonicd/app/launcher.go. The production
	// binary registers them there; the test binary must do so itself.
	_ "github.com/ethereum/go-ethereum/eth/tracers/js"
	_ "github.com/ethereum/go-ethereum/eth/tracers/native"

	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/core/vm/program"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rpc"
)

func TestGetBlockReceipts(t *testing.T) {

	tests := []struct {
		name  string
		block rpc.BlockNumberOrHash
	}{
		{
			name:  "number",
			block: rpc.BlockNumberOrHashWithNumber(rpc.BlockNumber(42)),
		},
		{
			name:  "earliest",
			block: rpc.BlockNumberOrHashWithNumber(rpc.EarliestBlockNumber),
		},
		{
			name:  "latest",
			block: rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber),
		},
		{
			name:  "pending",
			block: rpc.BlockNumberOrHashWithNumber(rpc.PendingBlockNumber),
		},
		{
			name:  "hash",
			block: rpc.BlockNumberOrHashWithHash(common.Hash{42}, false),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			receipts, err := testGetBlockReceipts(t, tt.block)
			if err != nil {
				t.Fatal(err)
			}

			if len(receipts) != 1 {
				t.Fatalf("expected 1 receipt, got %d", len(receipts))
			}
		})
	}
}

func TestAPI_GetProof(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	// Input address and keys for witness proof
	addr := cc.Address{1}
	keys := []string{"0x1"}
	hexKeys := []common.Hash{common.HexToHash("0x1")}

	// Return data
	codeHash := cc.Hash{2}
	storageHash := cc.Hash{3}
	balance := amount.New(4)
	nonce := cc.ToNonce(5)
	headerRoot := common.Hash{6}
	storageElements := []immutable.Bytes{immutable.NewBytes([]byte("stElement"))}
	value := cc.Value{7}
	storageProof := StorageResult{
		Key:   hexKeys[0].Hex(),
		Value: (*hexutil.Big)(new(big.Int).SetBytes(value[:])),
		Proof: toHexSlice(storageElements),
	}
	accountElements := []immutable.Bytes{immutable.NewBytes([]byte("accElement"))}

	// Mocks
	mockBackend := NewMockBackend(ctrl)
	mockState := state.NewMockStateDB(ctrl)
	mockProof := witness.NewMockProof(ctrl)
	mockHeader := &evmcore.EvmHeader{Root: headerRoot}
	mockBlock := &evmcore.EvmBlock{EvmHeader: *mockHeader}

	blkNr := rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber)

	mockBackend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), blkNr).Return(mockState, mockBlock, nil)
	mockState.EXPECT().GetProof(common.Address(addr), hexKeys).Return(mockProof, nil)
	mockProof.EXPECT().GetState(cc.Hash(headerRoot), addr, cc.Key(hexKeys[0])).Return(value, true, nil)
	mockProof.EXPECT().GetStorageElements(cc.Hash(headerRoot), addr, cc.Key(hexKeys[0])).Return(storageElements, true)
	mockProof.EXPECT().GetAccountElements(cc.Hash(headerRoot), addr).Return(accountElements, storageHash, true)
	mockProof.EXPECT().GetCodeHash(cc.Hash(headerRoot), addr).Return(codeHash, true, nil)
	mockProof.EXPECT().GetBalance(cc.Hash(headerRoot), addr).Return(balance, true, nil)
	mockProof.EXPECT().GetNonce(cc.Hash(headerRoot), addr).Return(nonce, true, nil)
	mockState.EXPECT().Error().Return(nil)
	mockState.EXPECT().Release()

	api := NewPublicBlockChainAPI(mockBackend)

	accountProof, err := api.GetProof(context.Background(), common.Address(addr), keys, nil)
	require.NoError(t, err, "failed to get account")

	u256Balance := balance.Uint256()
	require.Equal(t, common.Address(addr), accountProof.Address)
	require.Equal(t, toHexSlice(accountElements), accountProof.AccountProof)
	require.Equal(t, (*hexutil.U256)(&u256Balance), accountProof.Balance)
	require.Equal(t, common.Hash(codeHash), accountProof.CodeHash)
	require.Equal(t, hexutil.Uint64(nonce.ToUint64()), accountProof.Nonce)
	require.Equal(t, common.Hash(storageHash), accountProof.StorageHash)
	require.Equal(t, []StorageResult{storageProof}, accountProof.StorageProof)
}

func TestAPI_GetProof_RejectsTooManyKeys(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	// No expectations on the backend: the request must be rejected before
	// any state is accessed.
	mockBackend := NewMockBackend(ctrl)
	api := NewPublicBlockChainAPI(mockBackend)

	keys := make([]string, maxGetProofKeys+1)
	for i := range keys {
		keys[i] = "0x1"
	}
	blkNr := rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber)

	_, err := api.GetProof(context.Background(), common.Address{1}, keys, &blkNr)
	require.Error(t, err)
	var rpcErr rpc.Error
	require.ErrorAs(t, err, &rpcErr)
	require.Equal(t, errCodeInvalidParams, rpcErr.ErrorCode())
	require.Contains(t, err.Error(), "too many storage keys")
}

func TestAPI_GetProof_RejectsInvalidKeys(t *testing.T) {
	tests := map[string]string{
		"invalid hex":     "0xzz",
		"too long":        "0x" + strings.Repeat("00", common.HashLength+1),
		"non-hex garbage": "hello",
		"embedded 0x":     "0x00x1",
		"whitespace":      "0x 1",
	}
	for name, key := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			defer ctrl.Finish()

			// No expectations on the backend: the request must be rejected
			// before any state is accessed.
			mockBackend := NewMockBackend(ctrl)
			api := NewPublicBlockChainAPI(mockBackend)
			blkNr := rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber)

			_, err := api.GetProof(context.Background(), common.Address{1}, []string{key}, &blkNr)
			require.Error(t, err)
			var rpcErr rpc.Error
			require.ErrorAs(t, err, &rpcErr)
			require.Equal(t, errCodeInvalidParams, rpcErr.ErrorCode())
		})
	}
}

func TestAPI_GetStorageAt_RejectsInvalidKeys(t *testing.T) {
	tests := map[string]struct {
		key     string
		wantMsg string
	}{
		"block tag as key": {
			key:     "latest",
			wantMsg: `invalid hex in storage key: "latest"`,
		},
		"invalid hex": {
			key:     "0xzz",
			wantMsg: `invalid hex in storage key: "0xzz"`,
		},
		"non-hex string": {
			key:     "string",
			wantMsg: `invalid hex in storage key: "string"`,
		},
		"too long": {
			key:     "0x" + strings.Repeat("00", common.HashLength+1),
			wantMsg: "storage key too long",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)

			// No expectations on the backend: the request must be rejected
			// before any state is accessed.
			mockBackend := NewMockBackend(ctrl)
			api := NewPublicBlockChainAPI(mockBackend)

			_, err := api.GetStorageAt(context.Background(), common.Address{1}, test.key, nil)
			require.ErrorContains(t, err, test.wantMsg)
			var rpcErr rpc.Error
			require.ErrorAs(t, err, &rpcErr)
			require.Equal(t, errCodeInvalidParams, rpcErr.ErrorCode())
		})
	}
}

func TestAPI_GetStorageAt_AcceptsValidKeys(t *testing.T) {
	tests := map[string]struct {
		key  string
		want common.Hash
	}{
		"short key": {
			key:  "0x0",
			want: common.Hash{},
		},
		"odd length without prefix": {
			key:  "100", // hex, not decimal: 0x100 = 256
			want: common.BigToHash(big.NewInt(256)),
		},
		"full length key": {
			key:  "0x" + strings.Repeat("ab", common.HashLength),
			want: common.HexToHash(strings.Repeat("ab", common.HashLength)),
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockBackend := NewMockBackend(ctrl)
			mockState := state.NewMockStateDB(ctrl)
			addr := common.Address{1}
			latest := rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber)

			mockBackend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), latest).Return(mockState, nil, nil)
			mockState.EXPECT().GetState(addr, test.want).Return(common.Hash{2})
			mockState.EXPECT().Error().Return(nil)
			mockState.EXPECT().Release()

			api := NewPublicBlockChainAPI(mockBackend)
			got, err := api.GetStorageAt(context.Background(), addr, test.key, nil)
			require.NoError(t, err)
			require.Equal(t, common.Hash{2}.Bytes(), []byte(got))
		})
	}
}

func TestDecodeStorageKey(t *testing.T) {
	full := "0x" + strings.Repeat("ab", common.HashLength)
	valid := map[string]struct {
		input string
		want  common.Hash
	}{
		"empty":           {"", common.Hash{}},
		"prefix only":     {"0x", common.Hash{}},
		"short odd":       {"0x1", common.HexToHash("0x1")},
		"short even":      {"0x01", common.HexToHash("0x1")},
		"no prefix":       {"1", common.HexToHash("0x1")},
		"upper prefix":    {"0X1", common.HexToHash("0x1")},
		"upper hex":       {"0xAB", common.HexToHash("0xab")},
		"full length":     {full, common.HexToHash(full)},
		"full length odd": {full[:len(full)-1], common.HexToHash(full[:len(full)-1])},
	}
	for name, tc := range valid {
		t.Run(name, func(t *testing.T) {
			got, err := decodeStorageKey(tc.input)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}

	invalid := map[string]string{
		"too long":      full + "00",
		"too long odd":  full + "0",
		"invalid hex":   "0xzz",
		"double prefix": "0x0x1",
		"negative":      "-0x1",
		"whitespace":    "0x 1",
	}
	for name, input := range invalid {
		t.Run(name, func(t *testing.T) {
			_, err := decodeStorageKey(input)
			require.Error(t, err)
		})
	}
}

func TestAPI_GetAccount(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	addr := cc.Address{1}
	codeHash := cc.Hash{2}
	storageRoot := cc.Hash{3}
	balance := amount.New(4)
	nonce := cc.ToNonce(5)
	headerRoot := common.Hash{123}

	mockBackend := NewMockBackend(ctrl)
	mockState := state.NewMockStateDB(ctrl)
	mockProof := witness.NewMockProof(ctrl)
	mockHeader := &evmcore.EvmHeader{Root: headerRoot}
	mockBlock := &evmcore.EvmBlock{EvmHeader: *mockHeader}

	blkNr := rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber)

	mockBackend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), blkNr).Return(mockState, mockBlock, nil)
	mockState.EXPECT().GetProof(common.Address(addr), nil).Return(mockProof, nil)
	mockProof.EXPECT().GetCodeHash(cc.Hash(headerRoot), addr).Return(codeHash, true, nil)
	mockProof.EXPECT().GetAccountElements(cc.Hash(headerRoot), addr).Return(nil, storageRoot, true)
	mockProof.EXPECT().GetBalance(cc.Hash(headerRoot), addr).Return(balance, true, nil)
	mockProof.EXPECT().GetNonce(cc.Hash(headerRoot), addr).Return(nonce, true, nil)
	mockState.EXPECT().Error().Return(nil)
	mockState.EXPECT().Release()

	api := NewPublicBlockChainAPI(mockBackend)

	account, err := api.GetAccount(context.Background(), common.Address(addr), &blkNr)
	require.NoError(t, err, "failed to get account")

	u256Balance := balance.Uint256()
	require.Equal(t, common.Hash(codeHash), account.CodeHash)
	require.Equal(t, common.Hash(storageRoot), account.StorageRoot)
	require.Equal(t, (*hexutil.U256)(&u256Balance), account.Balance)
	require.Equal(t, hexutil.Uint64(nonce.ToUint64()), account.Nonce)
}

func testGetBlockReceipts(t *testing.T, blockParam rpc.BlockNumberOrHash) ([]map[string]interface{}, error) {

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	mockObj := NewMockBackend(ctrl)
	mockObj.EXPECT().ChainID()

	header, transaction, receipts, err := getTestData()
	if err != nil {
		return nil, err
	}

	if blockParam.BlockNumber != nil {
		mockObj.EXPECT().HeaderByNumber(gomock.Any(), *blockParam.BlockNumber).Return(header, nil)
	}

	if blockParam.BlockHash != nil {
		mockObj.EXPECT().HeaderByHash(gomock.Any(), *blockParam.BlockHash).Return(header, nil)
	}

	mockObj.EXPECT().GetReceiptsByNumber(gomock.Any(), gomock.Any()).Return(receipts, nil)
	mockObj.EXPECT().GetTransaction(gomock.Any(), transaction.Hash()).Return(transaction, uint64(0), uint64(0), nil)
	mockObj.EXPECT().ChainConfig(gomock.Any()).Return(&params.ChainConfig{}).AnyTimes()

	api := NewPublicTransactionPoolAPI(
		mockObj,
		&AddrLocker{},
	)

	receiptsRes, err := api.GetBlockReceipts(context.Background(), blockParam)
	if err != nil {
		return nil, err
	}

	return receiptsRes, nil
}

func getTestData() (*evmcore.EvmHeader, *types.Transaction, types.Receipts, error) {

	key, err := crypto.GenerateKey()
	if err != nil {
		return nil, nil, nil, err
	}

	address := crypto.PubkeyToAddress(key.PublicKey)
	chainId := big.NewInt(1)

	transaction, err := types.SignTx(types.NewTx(&types.AccessListTx{
		ChainID:  chainId,
		Gas:      21000,
		GasPrice: big.NewInt(1),
		To:       &address,
		Nonce:    0,
	}), types.NewLondonSigner(chainId), key)
	if err != nil {
		return nil, nil, nil, err
	}

	header := &evmcore.EvmHeader{
		Number: big.NewInt(1),
	}

	receipt := types.Receipt{
		Status:  1,
		TxHash:  transaction.Hash(),
		GasUsed: 0,
	}

	receipts := types.Receipts{
		&receipt,
	}
	return header, transaction, receipts, nil
}

func TestEstimateGas(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	headerRoot := common.Hash{123}

	mockBackend := NewMockBackend(ctrl)
	mockState := state.NewMockStateDB(ctrl)
	mockHeader := &evmcore.EvmHeader{
		Number: big.NewInt(1),
		Root:   headerRoot,
	}
	mockBlock := &evmcore.EvmBlock{EvmHeader: *mockHeader}

	blkNr := rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber)

	any := gomock.Any()
	mockBackend.EXPECT().GetNetworkRules(any, idx.Block(1)).Return(&opera.Rules{}, nil).AnyTimes()
	mockBackend.EXPECT().StateAndBlockByNumberOrHash(any, blkNr).Return(mockState, mockBlock, nil).AnyTimes()
	mockBackend.EXPECT().RPCGasCap().Return(uint64(10000000))
	mockBackend.EXPECT().MaxGasLimit().Return(uint64(10000000))
	mockBackend.EXPECT().HeaderByNumber(any, any).Return(mockHeader, nil)
	mockBackend.EXPECT().ChainConfig(gomock.Any()).Return(&params.ChainConfig{})
	mockBackend.EXPECT().GetEVM(any, any, any, any, any).DoAndReturn(getEvmFunc(mockState)).AnyTimes()
	setExpectedStateCalls(mockState)

	api := NewPublicBlockChainAPI(mockBackend)

	gas, err := api.EstimateGas(context.Background(), getTxArgs(t), &blkNr, nil, nil)
	require.NoError(t, err, "failed to estimate gas")
	require.Greater(t, gas, uint64(0))
}

func TestReplayTransactionOnEmptyBlock(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockBackend := NewMockBackend(ctrl)
	mockState := state.NewMockStateDB(ctrl)

	block := &evmcore.EvmBlock{}
	block.Number = big.NewInt(5)
	any := gomock.Any()
	mockBackend.EXPECT().GetNetworkRules(any, any).Return(&opera.Rules{}, nil).AnyTimes()
	mockBackend.EXPECT().BlockByNumber(any, any).Return(block, nil)
	mockBackend.EXPECT().StateAndBlockByNumberOrHash(any, any).Return(mockState, nil, nil).AnyTimes()
	mockBackend.EXPECT().RPCGasCap().Return(uint64(10000000)).AnyTimes()
	mockBackend.EXPECT().GetEVM(any, any, any, any, any).DoAndReturn(getEvmFunc(mockState)).AnyTimes()
	mockBackend.EXPECT().ChainConfig(gomock.Any()).Return(&params.ChainConfig{}).AnyTimes()
	setExpectedStateCalls(mockState)

	api := NewPublicDebugAPI(mockBackend, 10000, 10000, false)

	// The transaction index makes the call replay the block on its parent state.
	txIndex := hexutil.Uint(0)
	_, err := api.TraceCall(context.Background(), getTxArgs(t), rpc.BlockNumberOrHashWithNumber(5), &TraceCallConfig{TxIndex: &txIndex})
	require.NoError(t, err, "must be possible to replay tx on empty block")
}

func TestTraceCall_RestrictsTracersToWhitelist(t *testing.T) {
	const customJS = "{step:function(){},result:function(){return 0}}"
	whitelisted := "callTracer"

	newAPI := func(t *testing.T, allowJSTracers bool) *PublicDebugAPI {
		ctrl := gomock.NewController(t)
		t.Cleanup(ctrl.Finish)

		mockBackend := NewMockBackend(ctrl)
		mockState := state.NewMockStateDB(ctrl)

		block := &evmcore.EvmBlock{}
		block.Number = big.NewInt(5)
		any := gomock.Any()
		mockBackend.EXPECT().GetNetworkRules(any, any).Return(&opera.Rules{}, nil).AnyTimes()
		mockBackend.EXPECT().StateAndBlockByNumberOrHash(any, any).Return(mockState, block, nil).AnyTimes()
		mockBackend.EXPECT().RPCGasCap().Return(uint64(10000000)).AnyTimes()
		mockBackend.EXPECT().GetEVM(any, any, any, any, any).DoAndReturn(getEvmFunc(mockState)).AnyTimes()
		mockBackend.EXPECT().ChainConfig(gomock.Any()).Return(&params.ChainConfig{}).AnyTimes()
		setExpectedStateCalls(mockState)

		return NewPublicDebugAPI(mockBackend, 10000, 10000, allowJSTracers)
	}

	trace := func(t *testing.T, api *PublicDebugAPI, tracer string) error {
		cfg := &TraceCallConfig{}
		cfg.Tracer = &tracer
		_, err := api.TraceCall(context.Background(), getTxArgs(t), rpc.BlockNumberOrHashWithNumber(5), cfg)
		return err
	}

	t.Run("whitelisted tracer passes the whitelist check by default", func(t *testing.T) {
		// It gets past the whitelist and into the tracer; any error here comes
		// from the mocked EVM, not from the whitelist rejection.
		err := trace(t, newAPI(t, false), whitelisted)
		if err != nil {
			require.NotContains(t, err.Error(), "not permitted")
		}
	})
	t.Run("custom JS tracer is rejected by default", func(t *testing.T) {
		err := trace(t, newAPI(t, false), customJS)
		require.ErrorContains(t, err, "not permitted")
	})
	t.Run("muxTracer is rejected by default", func(t *testing.T) {
		err := trace(t, newAPI(t, false), "muxTracer")
		require.ErrorContains(t, err, "not permitted")
	})
	t.Run("custom JS tracer is accepted with flag", func(t *testing.T) {
		// Does not return the whitelist error; it proceeds into the tracer.
		err := trace(t, newAPI(t, true), customJS)
		if err != nil {
			require.NotContains(t, err.Error(), "not permitted")
		}
	})
}

type noBaseFeeMatcher struct {
	expected bool
}

func (m noBaseFeeMatcher) String() string {
	return fmt.Sprintf("Expected NoBaseFee in vm config for replaying transaction is %v", m.expected)
}

func (m noBaseFeeMatcher) Matches(x interface{}) bool {
	obj, ok := x.(*vm.Config)
	if !ok {
		return false
	}
	return obj.NoBaseFee == m.expected
}

func TestReplayInternalTransaction(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockBackend := NewMockBackend(ctrl)
	mockState := state.NewMockStateDB(ctrl)

	// internal transaction with gas price 0
	internalTx := &types.LegacyTx{
		Nonce:    0,
		GasPrice: big.NewInt(0),
		Value:    big.NewInt(1),
		Gas:      21000,
		To:       &common.Address{0x1},
	}

	block := &evmcore.EvmBlock{}
	block.Number = big.NewInt(5)

	// Put transactions in the block
	block.Transactions = append(block.Transactions, types.NewTx(internalTx))
	block.Transactions = append(block.Transactions, types.NewTx(internalTx))

	// transaction index is 1 for obtaining state after transaction 0
	txIndex := uint64(1)

	chainConfig := &params.ChainConfig{
		ChainID:     big.NewInt(1),
		LondonBlock: big.NewInt(0),
	}

	blockCtx := vm.BlockContext{
		BlockNumber: block.Number,
		BaseFee:     big.NewInt(1_000_000_000),
		Transfer:    vm.TransferFunc(func(sd vm.StateDB, a1, a2 common.Address, i *uint256.Int, _ *params.Rules) {}),
		CanTransfer: vm.CanTransferFunc(func(sd vm.StateDB, a1 common.Address, i *uint256.Int) bool { return true }),
	}

	vmConfig := opera.GetVmConfig(opera.Rules{})
	vmConfig.NoBaseFee = true

	any := gomock.Any()
	mockBackend.EXPECT().BlockByNumber(any, any).Return(block, nil)
	mockBackend.EXPECT().GetNetworkRules(any, any).Return(&opera.Rules{}, nil).AnyTimes()
	mockBackend.EXPECT().StateAndBlockByNumberOrHash(any, any).Return(mockState, nil, nil).AnyTimes()
	mockBackend.EXPECT().RPCGasCap().Return(uint64(10000000)).AnyTimes()
	mockBackend.EXPECT().GetTransaction(any, any).Return(types.NewTx(internalTx), block.NumberU64(), txIndex, nil).AnyTimes()
	mockBackend.EXPECT().GetEVM(any, any, any, noBaseFeeMatcher{expected: true}, any).DoAndReturn(getEvmFuncWithParameters(mockState, chainConfig, &blockCtx, vmConfig)).AnyTimes()
	mockBackend.EXPECT().ChainConfig(gomock.Any()).Return(chainConfig).AnyTimes()
	setExpectedStateCalls(mockState)

	// Replay transaction
	api := NewPublicDebugAPI(mockBackend, 10000, 10000, false)
	_, err := api.TraceTransaction(context.Background(), common.Hash{}, &tracers.TraceConfig{})
	require.NoError(t, err, "must be possible to trace internal transaction on index 0 and 1 with zero gas price")
}

func TestBlockStateOverrides(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockBackend := NewMockBackend(ctrl)
	mockState := state.NewMockStateDB(ctrl)

	blockNr := 10
	block := &evmcore.EvmBlock{}
	block.Number = big.NewInt(int64(blockNr))

	any := gomock.Any()
	mockBackend.EXPECT().BlockByNumber(any, any).Return(block, nil).AnyTimes()
	mockBackend.EXPECT().GetNetworkRules(any, any).Return(&opera.Rules{}, nil).AnyTimes()
	mockBackend.EXPECT().StateAndBlockByNumberOrHash(any, any).Return(mockState, block, nil).AnyTimes()
	mockBackend.EXPECT().RPCGasCap().Return(uint64(10000000)).AnyTimes()
	mockBackend.EXPECT().ChainConfig(gomock.Any()).Return(&params.ChainConfig{}).AnyTimes()
	mockBackend.EXPECT().RPCEVMTimeout().Return(time.Duration(0)).AnyTimes()
	mockBackend.EXPECT().MaxGasLimit().Return(uint64(10000000)).AnyTimes()
	mockBackend.EXPECT().HeaderByNumber(any, any).Return(&block.EvmHeader, nil)
	mockState.EXPECT().SetBalance(common.Address{1}, uint256.NewInt(123)).AnyTimes() // state override
	setExpectedStateCalls(mockState)

	expectedBlockCtx := &vm.BlockContext{
		BlockNumber: big.NewInt(5),
		Time:        0,
		Difficulty:  big.NewInt(1),
		BaseFee:     big.NewInt(1234),
		BlobBaseFee: big.NewInt(1),
	}

	// Check that the correct block context is used when creating EVM instance
	mockBackend.EXPECT().GetEVM(any, any, any, any, BlockContextMatcher{expectedBlockCtx}).DoAndReturn(getEvmFunc(mockState)).AnyTimes()

	blockOverrides := &BlockOverrides{
		Number:  (*hexutil.Big)(big.NewInt(5)),
		BaseFee: (*hexutil.Big)(big.NewInt(1234)),
	}

	overwrittenBalance := (*hexutil.U256)(uint256.NewInt(123))
	stateOverrides := &StateOverride{
		common.Address{1}: OverrideAccount{
			Balance: &overwrittenBalance,
		},
	}

	// Check block overrides on debug api with debug_traceCall rpc function
	apiDebug := NewPublicDebugAPI(mockBackend, 10000, 10000, false)
	traceConfig := &TraceCallConfig{
		BlockOverrides: blockOverrides,
		StateOverrides: stateOverrides,
	}

	rpcBlkNr := rpc.BlockNumberOrHashWithNumber(rpc.BlockNumber(blockNr))

	_, err := apiDebug.TraceCall(context.Background(), getTxArgs(t), rpcBlkNr, traceConfig)
	require.NoError(t, err, "debug api must be able to override block number and base fee")

	// Check block overrides on eth api with eth_call and eth_estimateGas rpc function
	apiEth := NewPublicBlockChainAPI(mockBackend)

	_, err = apiEth.Call(context.Background(), getTxArgs(t), &rpcBlkNr, stateOverrides, blockOverrides)
	require.NoError(t, err, "debug api must be able to override block number and base fee")

	_, err = apiEth.EstimateGas(context.Background(), getTxArgs(t), &rpcBlkNr, stateOverrides, blockOverrides)
	require.NoError(t, err, "estimate gas must be able to override block number and base fee")
}

type stateOverrideEstimateGasTest struct {
	name          string
	stateOverride *StateOverride
	expectedGas   hexutil.Uint64
	err           bool
}

func TestEstimateGasStateOverride(t *testing.T) {

	address := common.Address{1}
	balance := (*hexutil.U256)(uint256.NewInt(123456789))
	// Estimated gas
	gas := 21272

	tests := []stateOverrideEstimateGasTest{
		{
			name:          "no state override",
			stateOverride: nil,
			expectedGas:   hexutil.Uint64(gas),
			err:           false,
		},
		{
			name: "state override with state",
			stateOverride: &StateOverride{
				address: OverrideAccount{
					Nonce:   new(hexutil.Uint64),
					Code:    (*hexutil.Bytes)(new([]byte)),
					Balance: &balance,
					State: &map[common.Hash]common.Hash{
						common.HexToHash("0x00"): common.HexToHash("0x01"),
					},
				},
			},
			expectedGas: hexutil.Uint64(gas),
			err:         false,
		},
		{
			name: "state override with state diff",
			stateOverride: &StateOverride{
				address: OverrideAccount{
					Nonce:   (*hexutil.Uint64)(new(uint64)),
					Code:    (*hexutil.Bytes)(new([]byte)),
					Balance: &balance,
					StateDiff: &map[common.Hash]common.Hash{
						common.HexToHash("0x02"): common.HexToHash("0x03"),
					},
				},
			},
			expectedGas: hexutil.Uint64(gas),
			err:         false,
		},
		{
			name: "state override with state and state diff",
			stateOverride: &StateOverride{
				address: OverrideAccount{
					Nonce:   new(hexutil.Uint64),
					Code:    (*hexutil.Bytes)(new([]byte)),
					Balance: &balance,
					State: &map[common.Hash]common.Hash{
						common.HexToHash("0x00"): common.HexToHash("0x01"),
					},
					StateDiff: &map[common.Hash]common.Hash{
						common.HexToHash("0x02"): common.HexToHash("0x03"),
					},
				},
			},
			expectedGas: hexutil.Uint64(0),
			err:         true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			runEstimateGasOverrideTest(t, test)
		})
	}
}

func runEstimateGasOverrideTest(t *testing.T, test stateOverrideEstimateGasTest) {

	// Setup backend and state mocks
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockBackend := NewMockBackend(ctrl)
	mockState := state.NewMockStateDB(ctrl)

	blockNr := 10
	block := &evmcore.EvmBlock{}
	block.Number = big.NewInt(int64(blockNr))
	rpcBlkNr := rpc.BlockNumberOrHashWithNumber(rpc.BlockNumber(blockNr))

	any := gomock.Any()
	mockBackend.EXPECT().BlockByNumber(any, any).Return(block, nil).AnyTimes()
	mockBackend.EXPECT().HeaderByNumber(any, any).Return(&block.EvmHeader, nil).Times(2)
	mockBackend.EXPECT().GetNetworkRules(any, any).Return(&opera.Rules{}, nil).AnyTimes()
	mockBackend.EXPECT().StateAndBlockByNumberOrHash(any, any).Return(mockState, block, nil).AnyTimes()
	mockBackend.EXPECT().RPCGasCap().Return(uint64(10000000)).AnyTimes()
	mockBackend.EXPECT().ChainConfig(any).Return(&params.ChainConfig{}).AnyTimes()
	mockBackend.EXPECT().RPCEVMTimeout().Return(time.Duration(0)).AnyTimes()
	mockBackend.EXPECT().MaxGasLimit().Return(uint64(10000000)).AnyTimes()
	mockBackend.EXPECT().GetEVM(any, any, any, any, any).DoAndReturn(getEvmFunc(mockState)).AnyTimes()
	mockBackend.EXPECT().CurrentBlock().Return(block).AnyTimes()
	mockBackend.EXPECT().SuggestGasTipCap(any, any).Return(big.NewInt(1)).AnyTimes()
	mockBackend.EXPECT().MinGasPrice().Return(big.NewInt(0)).AnyTimes()
	mockBackend.EXPECT().GetPoolNonce(any, any).Return(uint64(0), nil).AnyTimes()

	mockState.EXPECT().GetBalance(any).Return(uint256.NewInt(12345678901234567890)).AnyTimes()
	mockState.EXPECT().SetCode(any, any, any).AnyTimes()
	mockState.EXPECT().SetBalance(any, any).AnyTimes()
	mockState.EXPECT().SetStorage(any, any).AnyTimes()
	mockState.EXPECT().SetState(any, any, any).AnyTimes()
	setExpectedStateCalls(mockState)

	mockBackend.EXPECT().ChainID().Return(big.NewInt(1)).AnyTimes()

	txArgs := getTxArgs(t)
	err := txArgs.setDefaults(t.Context(), mockBackend)
	require.NoError(t, err)

	// Run estimation test
	apiEth := NewPublicBlockChainAPI(mockBackend)
	gas, err := apiEth.EstimateGas(context.Background(), txArgs, &rpcBlkNr, test.stateOverride, nil)
	if test.err {
		require.Error(t, err)
	} else {
		require.NoError(t, err)
	}
	require.Equal(t, test.expectedGas, gas)
}

func TestGetTransactionReceiptReturnsNilNotError(t *testing.T) {

	txHash := common.Hash{1}

	ctrl := gomock.NewController(t)
	mockBackend := NewMockBackend(ctrl)
	mockBackend.EXPECT().GetTransaction(gomock.Any(), txHash).Return(&types.Transaction{}, uint64(0), uint64(0), nil)
	mockBackend.EXPECT().BlockByNumber(gomock.Any(), gomock.Any()).Return(nil, nil)
	mockBackend.EXPECT().ChainConfig(gomock.Any()).Return(&params.ChainConfig{}).AnyTimes()
	mockBackend.EXPECT().ChainID()

	api := NewPublicTransactionPoolAPI(
		mockBackend,
		&AddrLocker{},
	)
	receiptsRes, err := api.GetTransactionReceipt(context.Background(), txHash)
	require.NoError(t, err)
	require.Nil(t, receiptsRes)
}

// Custom matcher to compare vm.BlockContext values
type BlockContextMatcher struct {
	expected *vm.BlockContext
}

func (m BlockContextMatcher) Matches(x interface{}) bool {
	if bc, ok := x.(*vm.BlockContext); ok {
		if bc == nil {
			return true
		}
		bcCopy := *bc
		bcCopy.Transfer = nil
		bcCopy.CanTransfer = nil
		bcCopy.GetHash = nil
		return reflect.DeepEqual(bcCopy, *m.expected)
	}
	return false
}

func (m BlockContextMatcher) String() string {
	return fmt.Sprintf("%v", m.expected)
}

func getTxArgs(t *testing.T) TransactionArgs {
	dataBytes, err := hexutil.Decode("0xe9ae5c53")
	require.NoError(t, err)

	addr := common.Address{1}

	data := hexutil.Bytes(dataBytes)
	return TransactionArgs{
		From: &addr,
		To:   &addr,
		Data: &data,
	}
}

func getEvmFunc(mockState *state.MockStateDB) func(any, any, any, any, any) (*vm.EVM, func() error, error) {
	return func(any, any, any, any, any) (*vm.EVM, func() error, error) {
		blockCtx := vm.BlockContext{
			Transfer: vm.TransferFunc(func(sd vm.StateDB, a1, a2 common.Address, i *uint256.Int, _ *params.Rules) {}),
		}
		config := opera.CreateTransientEvmChainConfig(1, nil, 0)
		vmConfig := opera.GetVmConfig(opera.Rules{})
		return vm.NewEVM(blockCtx, mockState, config, vmConfig),
			func() error { return nil }, nil
	}
}

func getEvmFuncWithParameters(mockState *state.MockStateDB, chainConfig *params.ChainConfig, blockContext *vm.BlockContext, vmConfig vm.Config) func(any, any, any, any, any) (*vm.EVM, func() error, error) {
	return func(any, any, any, any, any) (*vm.EVM, func() error, error) {
		return vm.NewEVM(*blockContext, mockState, chainConfig, vmConfig), func() error { return nil }, nil
	}
}

func setExpectedStateCalls(mockState *state.MockStateDB) {
	any := gomock.Any()
	mockState.EXPECT().GetBalance(any).Return(uint256.NewInt(0)).AnyTimes()
	mockState.EXPECT().SubBalance(any, any, any).AnyTimes()
	mockState.EXPECT().AddBalance(any, any, any).AnyTimes()
	mockState.EXPECT().Prepare(any, any, any, any, any, any).AnyTimes()
	mockState.EXPECT().GetNonce(any).Return(uint64(0)).AnyTimes()
	mockState.EXPECT().SetNonce(any, any, any).AnyTimes()
	mockState.EXPECT().Snapshot().AnyTimes()
	mockState.EXPECT().Exist(any).Return(true).AnyTimes()
	mockState.EXPECT().SetTxContext(any, any, any).AnyTimes()
	mockState.EXPECT().Copy().Return(mockState).AnyTimes()
	mockState.EXPECT().Release().AnyTimes()
	mockState.EXPECT().GetCode(any).Return(nil).AnyTimes()
	mockState.EXPECT().Witness().AnyTimes()
	mockState.EXPECT().GetRefund().AnyTimes()
	mockState.EXPECT().EndTransaction().AnyTimes()
	mockState.EXPECT().GetLogs(any, any).AnyTimes()
	mockState.EXPECT().TxIndex().AnyTimes()
}

func TestTransactionJSONSerialization(t *testing.T) {

	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	chainId := big.NewInt(17)

	authorization := types.SetCodeAuthorization{
		ChainID: *uint256.MustFromBig(chainId),
		Address: common.Address{42},
		Nonce:   5,
		V:       1,
		R:       *uint256.NewInt(2),
		S:       *uint256.NewInt(3),
	}

	tests := map[string]types.TxData{
		"legacy": &types.LegacyTx{
			Nonce:    0,
			To:       &common.Address{1},
			Gas:      1e6,
			GasPrice: big.NewInt(500e9),
		},
		"accessList empty list": &types.AccessListTx{
			ChainID:  chainId,
			Nonce:    1,
			To:       &common.Address{1},
			Gas:      1e6,
			GasPrice: big.NewInt(500e9),
		},
		"accessList": &types.AccessListTx{
			ChainID:  chainId,
			Nonce:    1,
			To:       &common.Address{1},
			Gas:      1e6,
			GasPrice: big.NewInt(500e9),
			AccessList: types.AccessList{
				{Address: common.Address{1}, StorageKeys: []common.Hash{{0x01}}},
			},
		},
		"dynamicFee": &types.DynamicFeeTx{
			ChainID:   chainId,
			Nonce:     2,
			To:        &common.Address{1},
			Gas:       1e6,
			GasFeeCap: big.NewInt(500e9),
			GasTipCap: big.NewInt(500e9),
		},
		"blob empty list": &types.BlobTx{
			ChainID:    uint256.MustFromBig(chainId),
			Nonce:      3,
			Gas:        1e6,
			GasFeeCap:  uint256.NewInt(500e9),
			BlobFeeCap: uint256.NewInt(500e9),
		},
		"blob": &types.BlobTx{
			ChainID:    uint256.MustFromBig(chainId),
			Nonce:      3,
			Gas:        1e6,
			GasFeeCap:  uint256.NewInt(500e9),
			BlobFeeCap: uint256.NewInt(500e9),
			BlobHashes: []common.Hash{{0x01}},
		},
		"setCode empty list": &types.SetCodeTx{
			ChainID: uint256.MustFromBig(chainId),
			Nonce:   4,
			To:      common.Address{42},
			Gas:     1e6,
		},
		"setCode": &types.SetCodeTx{
			ChainID: uint256.MustFromBig(chainId),
			Nonce:   4,
			To:      common.Address{42},
			Gas:     1e6,
			AuthList: []types.SetCodeAuthorization{
				authorization,
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			signed := signTransaction(t, chainId, test, key)

			blockHash := common.Hash{1, 2, 3, 4}
			blockNumber := uint64(4321)
			index := uint64(0)
			baseFee := big.NewInt(1234)

			rpcTx := newRPCTransaction(signed, blockHash, blockNumber, index, baseFee, chainId)
			require.Equal(t, signed.Hash(), rpcTransactionToTransaction(t, rpcTx).Hash())

			encoded, err := json.Marshal(rpcTx)
			require.NoError(t, err)

			decoded := new(RPCTransaction)
			err = json.Unmarshal(encoded, decoded)
			require.NoError(t, err)
			require.Equal(t, blockHash, *decoded.BlockHash)
			require.Equal(t, int64(blockNumber), decoded.BlockNumber.ToInt().Int64())
			require.Equal(t, index, uint64(*decoded.TransactionIndex))
			require.Equal(t, signed.Hash(), rpcTransactionToTransaction(t, decoded).Hash())
			require.Equal(t, chainId.Int64(), decoded.ChainID.ToInt().Int64())

		})
	}
}

func TestNewRPCTransaction_AllTxSignatureAndHashCanBeVerified(t *testing.T) {
	chainId := big.NewInt(17)

	tests := map[string]types.TxData{
		"legacy": &types.LegacyTx{
			Nonce:    0,
			To:       &common.Address{1},
			Gas:      1e6,
			GasPrice: big.NewInt(500e9),
		},
		"accessList": &types.AccessListTx{
			ChainID:  chainId,
			Nonce:    0,
			To:       &common.Address{1},
			Gas:      1e6,
			GasPrice: big.NewInt(500e9),
			AccessList: types.AccessList{
				{Address: common.Address{1}, StorageKeys: []common.Hash{{0x01}}},
			},
		},
		"dynamicFee": &types.DynamicFeeTx{
			ChainID:   chainId,
			Nonce:     0,
			To:        &common.Address{1},
			Gas:       1e6,
			GasFeeCap: big.NewInt(500e9),
			GasTipCap: big.NewInt(500e9),
		},
		"blob": &types.BlobTx{
			ChainID:    uint256.MustFromBig(chainId),
			Nonce:      0,
			Gas:        1e6,
			GasFeeCap:  uint256.NewInt(500e9),
			BlobFeeCap: uint256.NewInt(500e9),
			BlobHashes: []common.Hash{{0x01}},
		},
		"setCode": &types.SetCodeTx{
			ChainID:  uint256.MustFromBig(chainId),
			Nonce:    0,
			To:       common.Address{42},
			Gas:      1e6,
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}

	for name, tx := range tests {
		t.Run(name, func(t *testing.T) {

			key, err := crypto.GenerateKey()
			require.NoError(t, err)
			signed := signTransaction(t, chainId, tx, key)

			rpcTx := newRPCTransaction(signed, common.Hash{}, 0, 0, big.NewInt(0), chainId)
			require.Equal(t, signed.Hash(), rpcTx.Hash)
			require.Equal(t, chainId.Int64(), rpcTx.ChainID.ToInt().Int64())

			// convert RPCTransaction back to Transaction and verify hash
			decoded := rpcTransactionToTransaction(t, rpcTx)
			require.Equal(t, decoded.Hash(), signed.Hash(),
				"converted transaction hash does not match original")

			// verify sender can be retrieved
			sender, err := types.Sender(types.LatestSignerForChainID(rpcTx.ChainID.ToInt()), decoded)
			require.NoError(t, err)
			require.Equal(t, crypto.PubkeyToAddress(key.PublicKey), sender)
		})
	}
}

func TestNewRPCTransaction_LegacyTxSignedWithHomesteadCanBeReproducedAndVerified(t *testing.T) {

	tx := &types.LegacyTx{
		Nonce:    0,
		To:       &common.Address{1},
		Gas:      1e6,
		GasPrice: big.NewInt(500e9),
	}

	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	signed, err := types.SignTx(types.NewTx(tx), types.HomesteadSigner{}, key)
	require.NoError(t, err, "failed to sign transaction with Homestead signer")
	// legacy transactions signed with Homestead signer must have chain ID 0
	require.Equal(t, int64(0), signed.ChainId().Int64())

	// convert to RPCTransaction
	rpcTx := newRPCTransaction(signed, common.Hash{}, 0, 0, big.NewInt(0), signed.ChainId())
	require.Equal(t, signed.Hash(), rpcTx.Hash)
	require.Equal(t, int64(0), rpcTx.ChainID.ToInt().Int64())

	// convert back to Transaction and verify hash
	decoded := rpcTransactionToTransaction(t, rpcTx)
	require.Equal(t, signed.Hash(), decoded.Hash())
	require.Equal(t, int64(0), decoded.ChainId().Int64())

	// verify sender can be retrieved
	sender, err := types.Sender(types.HomesteadSigner{}, decoded)
	require.NoError(t, err)
	require.Equal(t, crypto.PubkeyToAddress(key.PublicKey), sender)
	sender, err = types.Sender(types.LatestSignerForChainID(big.NewInt(42)), decoded)
	require.NoError(t, err)
	require.Equal(t, crypto.PubkeyToAddress(key.PublicKey), sender)
}

func TestAPI_EIP2935_InvokesHistoryStorageContract(t *testing.T) {

	senderKey, err := crypto.GenerateKey()
	require.NoError(t, err)

	sender := crypto.PubkeyToAddress(senderKey.PublicKey)
	recipient := common.Address{0x2}

	executeDoCall := func(t *testing.T, backend Backend, txArgs TransactionArgs, blockNrOrHash rpc.BlockNumberOrHash) {
		t.Helper()
		var stateOverrides *StateOverride
		var blockOverrides *BlockOverrides
		timeout := time.Duration(time.Second)
		gasCap := uint64(10000000)

		result, err := DoCall(t.Context(), backend, txArgs, blockNrOrHash, stateOverrides, blockOverrides, timeout, gasCap, nil)
		require.NoError(t, err)
		require.False(t, result.Failed())
	}

	executeStateAtTransaction := func(t *testing.T, backend Backend, txArgs TransactionArgs, blockNrOrHash rpc.BlockNumberOrHash) {
		block := backend.CurrentBlock()

		// modify block for test: add historical transactions
		block.Transactions = []*types.Transaction{

			// first transaction will be replayed
			signTransaction(t,
				big.NewInt(250),
				&types.LegacyTx{
					To:       &recipient,
					Gas:      150_000,
					GasPrice: big.NewInt(10000000),
				},
				senderKey),

			// second transaction does not matter, we are querying state before
			// it being executed
			types.NewTx(&types.LegacyTx{}),
		}

		// querying state at tx 1 requires executing tx 0
		_, _, _, err := stateAtTransaction(t.Context(), block, 1, backend)
		require.NoError(t, err)
	}

	executeTraceReplayBlock := func(t *testing.T, backend Backend, txArgs TransactionArgs, blockOrHash rpc.BlockNumberOrHash) {
		api := PublicTxTraceAPI{b: backend}
		block := backend.CurrentBlock()

		tx1 := signTransaction(t,
			big.NewInt(250),
			&types.LegacyTx{
				To:       &recipient,
				Gas:      150_000,
				GasPrice: big.NewInt(10000000),
				Nonce:    0,
			},
			senderKey)

		tx2 := signTransaction(t,
			big.NewInt(250),
			&types.LegacyTx{
				To:       &recipient,
				Gas:      150_000,
				GasPrice: big.NewInt(10000000),
				Nonce:    1,
			},
			senderKey)

		block.Transactions = []*types.Transaction{tx1, tx2}
		txHash := tx2.Hash()
		_, err := api.replayBlock(t.Context(), block, &txHash, &[]hexutil.Uint{hexutil.Uint(0)})
		require.NoError(t, err)
	}

	expectedCallsFromTxCall := func(mockState *state.MockStateDB) {
		mockState.EXPECT().Prepare(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any())
		mockState.EXPECT().Release().AnyTimes()
		mockState.EXPECT().Snapshot()
		mockState.EXPECT().GetBalance(sender).Return(uint256.NewInt(1e18))
		mockState.EXPECT().GetNonce(sender).Return(uint64(0))
		mockState.EXPECT().SetNonce(sender, uint64(1), gomock.Any())
		mockState.EXPECT().Exist(recipient).Return(true)
		mockState.EXPECT().GetCode(recipient).Return([]byte{}).Times(2)
		mockState.EXPECT().AddBalance(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()
		mockState.EXPECT().SubBalance(sender, gomock.Any(), gomock.Any()).Times(2)
		mockState.EXPECT().GetRefund().Return(uint64(0)).Times(2)
	}

	expectedCallsFromHistoryStorageContract := func(mockState *state.MockStateDB) {
		mockState.EXPECT().Snapshot()
		mockState.EXPECT().AddAddressToAccessList(params.HistoryStorageAddress)
		mockState.EXPECT().GetCode(params.HistoryStorageAddress).Return(params.HistoryStorageCode).Times(2)
		mockState.EXPECT().GetCodeHash(params.HistoryStorageAddress).Return(common.Hash{})
		mockState.EXPECT().AddRefund(gomock.Any()).Times(2)
		mockState.EXPECT().SlotInAccessList(params.HistoryStorageAddress, gomock.Any())
		mockState.EXPECT().AddSlotToAccessList(params.HistoryStorageAddress, gomock.Any())
		mockState.EXPECT().GetStateAndCommittedState(params.HistoryStorageAddress, gomock.Any())
		mockState.EXPECT().SubRefund(gomock.Any())
		mockState.EXPECT().Exist(params.HistoryStorageAddress).Return(true)
		mockState.EXPECT().GetRefund().Return(uint64(0))
		mockState.EXPECT().Finalise(gomock.Any())
		mockState.EXPECT().EndTransaction()
	}

	expectedTraceReplayBlock := func(mockState *state.MockStateDB) {
		mockState.EXPECT().Copy().Return(mockState)
		mockState.EXPECT().SetTxContext(gomock.Any(), gomock.Any(), gomock.Any())
		mockState.EXPECT().GetCode(sender).Return([]byte{})
		mockState.EXPECT().GetNonce(sender).Return(uint64(0))
		mockState.EXPECT().EndTransaction()

		mockState.EXPECT().SetTxContext(gomock.Any(), gomock.Any(), gomock.Any())
		mockState.EXPECT().GetNonce(sender).Return(uint64(1)).Times(2)
		mockState.EXPECT().GetCode(sender).Return([]byte{})
		mockState.EXPECT().GetBalance(sender).Return(uint256.NewInt(1e18))
		mockState.EXPECT().SubBalance(sender, gomock.Any(), gomock.Any())

		mockState.EXPECT().Prepare(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any())
		mockState.EXPECT().SetNonce(sender, uint64(2), gomock.Any())
		mockState.EXPECT().GetCode(recipient).Return([]byte{})
		mockState.EXPECT().Snapshot()
		mockState.EXPECT().Exist(recipient)
		mockState.EXPECT().GetRefund().Times(2)
		mockState.EXPECT().EndTransaction()
		mockState.EXPECT().TxIndex()
	}

	tests := map[string]struct {
		upgrades          opera.Upgrades
		extraSetupBackend func(*MockBackend)
		setupStateDb      func(*state.MockStateDB)
		call              func(*testing.T, Backend, TransactionArgs, rpc.BlockNumberOrHash)
	}{
		"DoCall sonic": {
			upgrades:     opera.GetSonicUpgrades(),
			setupStateDb: expectedCallsFromTxCall,
			call:         executeDoCall,
		},
		"DoCall allegro does not invoke history storage": {
			upgrades:     opera.GetAllegroUpgrades(),
			setupStateDb: expectedCallsFromTxCall,
			call:         executeDoCall,
		},
		"StateAtTransaction sonic": {
			upgrades: opera.GetSonicUpgrades(),
			setupStateDb: func(mockState *state.MockStateDB) {
				mockState.EXPECT().Copy().Return(mockState)
				mockState.EXPECT().SetTxContext(gomock.Any(), gomock.Any(), gomock.Any())
				mockState.EXPECT().GetCode(sender).Return([]byte{})
				mockState.EXPECT().GetNonce(sender).Return(uint64(0))
				mockState.EXPECT().EndTransaction()

				expectedCallsFromTxCall(mockState)
			},
			call: executeStateAtTransaction,
		},
		"StateAtTransaction allegro": {
			upgrades: opera.GetAllegroUpgrades(),
			setupStateDb: func(mockState *state.MockStateDB) {
				mockState.EXPECT().Copy().Return(mockState)
				mockState.EXPECT().SetTxContext(gomock.Any(), gomock.Any(), gomock.Any())
				mockState.EXPECT().GetCode(sender).Return([]byte{})
				mockState.EXPECT().GetNonce(sender).Return(uint64(0))
				mockState.EXPECT().EndTransaction()

				expectedCallsFromHistoryStorageContract(mockState)
				expectedCallsFromTxCall(mockState)
			},
			call: executeStateAtTransaction,
		},
		"trace_replayBlock sonic": {
			upgrades: opera.GetSonicUpgrades(),
			extraSetupBackend: func(mockBackend *MockBackend) {
				mockBackend.EXPECT().GetReceiptsByNumber(gomock.Any(), gomock.Any()).
					Return(types.Receipts{
						{Status: types.ReceiptStatusSuccessful},
						{Status: types.ReceiptStatusSuccessful},
					}, nil)
				mockBackend.EXPECT().RPCEVMTimeout()
			},
			setupStateDb: func(mockState *state.MockStateDB) {
				expectedCallsFromTxCall(mockState)

				expectedTraceReplayBlock(mockState)
			},
			call: executeTraceReplayBlock,
		},
		"trace_replayBlock allegro": {
			upgrades: opera.GetAllegroUpgrades(),
			extraSetupBackend: func(mockBackend *MockBackend) {
				mockBackend.EXPECT().GetReceiptsByNumber(gomock.Any(), gomock.Any()).
					Return(types.Receipts{
						{Status: types.ReceiptStatusSuccessful},
						{Status: types.ReceiptStatusSuccessful},
					}, nil)
				mockBackend.EXPECT().RPCEVMTimeout()
			},
			setupStateDb: func(mockState *state.MockStateDB) {
				expectedCallsFromHistoryStorageContract(mockState)
				expectedCallsFromTxCall(mockState)
				expectedTraceReplayBlock(mockState)
			},
			call: executeTraceReplayBlock,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			ctrl := gomock.NewController(t)

			blockOrHash := rpc.BlockNumberOrHashWithNumber(1)

			header := evmcore.EvmHeader{
				// return any block but 0, 0 is genesis and has special semantics
				Number:  big.NewInt(1),
				BaseFee: big.NewInt(10000000),
			}
			block := &evmcore.EvmBlock{EvmHeader: header}

			mockState := state.NewMockStateDB(ctrl)
			require.NotNil(t, test.setupStateDb, "setupStateDb must be defined")
			test.setupStateDb(mockState)

			backend := NewMockBackend(ctrl)
			backend.EXPECT().GetNetworkRules(gomock.Any(), gomock.Any()).
				Return(&opera.Rules{}, nil).AnyTimes()
			backend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), blockOrHash).
				Return(mockState, block, nil).AnyTimes()
			backend.EXPECT().GetEVM(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
				DoAndReturn(makeTestEVM(test.upgrades)).AnyTimes()
			backend.EXPECT().CurrentBlock().AnyTimes().Return(block)
			backend.EXPECT().ChainConfig(gomock.Any()).AnyTimes().Return(makeChainConfig(test.upgrades))
			backend.EXPECT().SuggestGasTipCap(gomock.Any(), gomock.Any()).AnyTimes().Return(big.NewInt(1))
			backend.EXPECT().MinGasPrice().AnyTimes().Return(big.NewInt(1))
			backend.EXPECT().RPCGasCap().AnyTimes().Return(uint64(10000000))
			backend.EXPECT().MaxGasLimit().AnyTimes().Return(uint64(10000000))
			backend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), gomock.Any()).
				Return(mockState, block, nil).AnyTimes()
			if test.extraSetupBackend != nil {
				test.extraSetupBackend(backend)
			}

			// every test uses the same transaction
			nonce := hexutil.Uint64(0)
			gas := hexutil.Uint64(150_000)
			gasFeeCap := hexutil.Big(*big.NewInt(10000000))
			txArgs := TransactionArgs{
				From:         &sender,
				To:           &recipient,
				Nonce:        &nonce,
				Gas:          &gas,
				MaxFeePerGas: &gasFeeCap,
			}

			test.call(t, backend, txArgs, blockOrHash)
		})
	}
}

func TestStateAtTransaction_ReleasesStateOnTxAsMessageError(t *testing.T) {
	ctrl := gomock.NewController(t)

	header := evmcore.EvmHeader{
		Number:     big.NewInt(1),
		BaseFee:    big.NewInt(10000000),
		ParentHash: common.Hash{0x1},
	}
	txWithUnrecoverableSender := types.NewTx(&types.LegacyTx{
		Gas:      21000,
		GasPrice: big.NewInt(10000000),
		V:        big.NewInt(0),
		R:        big.NewInt(1),
		S:        big.NewInt(1),
	})
	block := &evmcore.EvmBlock{
		EvmHeader:    header,
		Transactions: types.Transactions{txWithUnrecoverableSender, types.NewTx(&types.LegacyTx{})},
	}

	mockState := state.NewMockStateDB(ctrl)
	mockState.EXPECT().Release()
	freezeState := state.NewMockStateDB(ctrl)
	freezeState.EXPECT().Release()
	mockState.EXPECT().Copy().Return(freezeState)

	backend := NewMockBackend(ctrl)
	backend.EXPECT().GetNetworkRules(gomock.Any(), gomock.Any()).
		Return(&opera.Rules{}, nil).AnyTimes()
	backend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), rpc.BlockNumberOrHashWithHash(header.ParentHash, false)).
		Return(mockState, block, nil)
	backend.EXPECT().GetEVM(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(makeTestEVM(opera.GetSonicUpgrades())).AnyTimes()
	backend.EXPECT().ChainConfig(gomock.Any()).AnyTimes().Return(makeChainConfig(opera.GetSonicUpgrades()))

	msg, statedb, _, err := stateAtTransaction(t.Context(), block, 1, backend)
	require.Error(t, err)
	require.Nil(t, msg)
	require.Nil(t, statedb)
}

func TestApplyPreBlockSystemCalls(t *testing.T) {
	errNetworkRules := errors.New("network rules error")
	errGetEVM := errors.New("get evm error")

	tests := map[string]struct {
		rulesErr error
		evmErr   error
		wantErr  string
	}{
		"success": {},
		"vm config error": {
			rulesErr: errNetworkRules,
			wantErr:  "failed to get vm config: network rules error",
		},
		"get evm error": {
			evmErr:  errGetEVM,
			wantErr: errGetEVM.Error(),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			any := gomock.Any()

			backend := NewMockBackend(ctrl)
			rules := &opera.Rules{Upgrades: opera.Upgrades{AccountFreeze: true}}
			if test.rulesErr != nil {
				backend.EXPECT().GetNetworkRules(any, any).Return(nil, test.rulesErr)
			} else {
				backend.EXPECT().GetNetworkRules(any, any).Return(rules, nil)
			}
			if test.evmErr != nil {
				backend.EXPECT().GetEVM(any, any, any, any, any).Return(nil, nil, test.evmErr)
			} else if test.rulesErr == nil {
				backend.EXPECT().GetEVM(any, any, any, any, any).
					DoAndReturn(makeTestEVM(opera.GetSonicUpgrades()))
			}

			block := newTracingTestBlock()
			vmenv, blockRules, err := applyPreBlockSystemCalls(t.Context(), backend, block, state.NewMockStateDB(ctrl))
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
				require.Nil(t, vmenv)
				return
			}
			require.NoError(t, err)
			require.NotNil(t, vmenv)
			require.Equal(t, rules.Upgrades, blockRules.upgrades)
		})
	}
}

func TestStateAtTransaction_ReleasesStateOnPreBlockSystemCallsError(t *testing.T) {
	block := newTracingTestBlock(types.NewTx(&types.LegacyTx{}), types.NewTx(&types.LegacyTx{}))
	backend, _ := newTracingTestBackend(t, block, errors.New("network rules error"))

	msg, statedb, _, err := stateAtTransaction(t.Context(), block, 1, backend)
	require.ErrorContains(t, err, "network rules error")
	require.Nil(t, msg)
	require.Nil(t, statedb)
	// gomock verifies on cleanup that the state was released exactly once
}

func TestStateAtTransaction_IndexBehindLastTransaction_ReturnsStateAfterBlock(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	// A blob transaction with blob data is skipped when the block is replayed,
	// so the block can be replayed without any state access.
	skippedTx := types.MustSignNewTx(key, types.LatestSignerForChainID(big.NewInt(250)), &types.BlobTx{
		ChainID:    uint256.NewInt(250),
		Gas:        21_000,
		BlobHashes: []common.Hash{{0x1}},
	})
	block := newTracingTestBlock(skippedTx)
	backend, mockState := newTracingTestBackend(t, block, nil)

	msg, statedb, freezeState, err := stateAtTransaction(t.Context(), block, len(block.Transactions), backend)
	require.NoError(t, err)
	require.Nil(t, msg)
	require.Same(t, mockState, statedb)
	statedb.Release()
	freezeState.Release()
}

func TestStateAtTransaction_IndexOutOfRange_IsRejected(t *testing.T) {
	block := newTracingTestBlock(types.NewTx(&types.LegacyTx{}))
	backend := NewMockBackend(gomock.NewController(t))

	for _, index := range []int{-1, len(block.Transactions) + 1} {
		_, _, _, err := stateAtTransaction(t.Context(), block, index, backend)
		require.ErrorContains(t, err, "out of range", "index %d", index)
	}
}

func TestTraceCallConfig_TxIndexAndFirstTxPosition(t *testing.T) {
	index := hexutil.Uint(3)
	tests := map[string]struct {
		config       *TraceCallConfig
		wantIndex    *hexutil.Uint
		wantPosition uint64
	}{
		"nil config":     {config: nil, wantIndex: nil, wantPosition: 0},
		"index not set":  {config: &TraceCallConfig{}, wantIndex: nil, wantPosition: 0},
		"index set to 3": {config: &TraceCallConfig{TxIndex: &index}, wantIndex: &index, wantPosition: 3},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.wantIndex, test.config.txIndex())
			require.Equal(t, test.wantPosition, test.config.firstTxPosition())
		})
	}
}

func TestStateForTraceCall_WithoutTxIndex_UsesStateAfterBlock(t *testing.T) {
	selectors := map[string]rpc.BlockNumberOrHash{
		"latest": rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber),
		"number": rpc.BlockNumberOrHashWithNumber(5),
		"hash":   rpc.BlockNumberOrHashWithHash(common.Hash{0x5}, false),
	}
	for name, selector := range selectors {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockState := state.NewMockStateDB(ctrl)
			freezeState := state.NewMockStateDB(ctrl)
			mockState.EXPECT().Copy().Return(freezeState)
			block := newTracingTestBlock()
			// The block and its state are resolved together, as for eth_call.
			// No other block lookup may happen, in particular not of the head
			// block, which may not have archive state yet.
			backend := NewMockBackend(ctrl)
			backend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), selector).Return(mockState, block, nil)

			statedb, gotBlock, gotFreezeState, err := stateForTraceCall(t.Context(), backend, selector, nil)
			require.NoError(t, err)
			require.Same(t, mockState, statedb)
			require.Same(t, block, gotBlock)
			require.Same(t, freezeState, gotFreezeState)
		})
	}
}

func TestStateForTraceCall_WithoutTxIndex_ReportsLookupErrors(t *testing.T) {
	selector := rpc.BlockNumberOrHashWithNumber(5)

	t.Run("backend error", func(t *testing.T) {
		injected := errors.New("injected")
		backend := NewMockBackend(gomock.NewController(t))
		backend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), selector).Return(nil, nil, injected)

		_, _, _, err := stateForTraceCall(t.Context(), backend, selector, nil)
		require.ErrorIs(t, err, injected)
	})

	t.Run("missing block releases the state", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockState := state.NewMockStateDB(ctrl)
		mockState.EXPECT().Release()
		backend := NewMockBackend(ctrl)
		backend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), selector).Return(mockState, nil, nil)

		_, _, _, err := stateForTraceCall(t.Context(), backend, selector, nil)
		require.ErrorContains(t, err, "header not found")
	})

	t.Run("missing state", func(t *testing.T) {
		backend := NewMockBackend(gomock.NewController(t))
		backend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), selector).Return(nil, newTracingTestBlock(), nil)

		_, _, _, err := stateForTraceCall(t.Context(), backend, selector, nil)
		require.ErrorContains(t, err, "header not found")
	})
}

func TestStateForTraceCall_WithTxIndex_ReplaysBlockOnParentState(t *testing.T) {
	ctrl := gomock.NewController(t)
	any := gomock.Any()
	block := newTracingTestBlock()
	mockState := state.NewMockStateDB(ctrl)
	freezeState := state.NewMockStateDB(ctrl)
	mockState.EXPECT().Copy().Return(freezeState)

	backend := NewMockBackend(ctrl)
	backend.EXPECT().GetNetworkRules(any, any).Return(&opera.Rules{}, nil).AnyTimes()
	backend.EXPECT().GetEVM(any, any, any, any, any).
		DoAndReturn(makeTestEVM(opera.GetSonicUpgrades())).AnyTimes()
	backend.EXPECT().ChainConfig(any).Return(makeChainConfig(opera.GetSonicUpgrades())).AnyTimes()
	backend.EXPECT().BlockByNumber(any, rpc.BlockNumber(block.NumberU64())).Return(block, nil)
	backend.EXPECT().StateAndBlockByNumberOrHash(any, rpc.BlockNumberOrHashWithHash(block.ParentHash, false)).
		Return(mockState, nil, nil)

	txIndex := hexutil.Uint(0)
	statedb, gotBlock, gotFreezeState, err := stateForTraceCall(t.Context(), backend, rpc.BlockNumberOrHashWithNumber(5), &txIndex)
	require.NoError(t, err)
	require.Same(t, mockState, statedb)
	require.Same(t, block, gotBlock)
	require.Same(t, freezeState, gotFreezeState)
}

func TestStateForTraceCall_WithTxIndex_ReportsErrors(t *testing.T) {
	t.Run("missing block", func(t *testing.T) {
		backend := NewMockBackend(gomock.NewController(t))
		backend.EXPECT().BlockByNumber(gomock.Any(), rpc.BlockNumber(5)).Return(nil, nil)

		txIndex := hexutil.Uint(0)
		_, _, _, err := stateForTraceCall(t.Context(), backend, rpc.BlockNumberOrHashWithNumber(5), &txIndex)
		require.ErrorContains(t, err, "header not found")
	})

	for _, index := range []uint64{1, math.MaxInt64 + 1, math.MaxUint64} {
		t.Run(fmt.Sprintf("index %d out of range", index), func(t *testing.T) {
			// Indices that do not fit into an int must not wrap around to
			// negative values.
			block := newTracingTestBlock()
			backend := NewMockBackend(gomock.NewController(t))
			backend.EXPECT().BlockByNumber(gomock.Any(), rpc.BlockNumber(5)).Return(block, nil)

			txIndex := hexutil.Uint(index)
			_, _, _, err := stateForTraceCall(t.Context(), backend, rpc.BlockNumberOrHashWithNumber(5), &txIndex)
			require.ErrorContains(t, err, "out of range")
		})
	}
}

func TestStateAtTransaction_RejectsEarlierTransactionsOfFrozenSenders(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	frozen := crypto.PubkeyToAddress(key.PublicKey)
	tx := types.MustSignNewTx(key, types.LatestSignerForChainID(big.NewInt(250)), &types.LegacyTx{To: &common.Address{0x3}, Gas: 21_000})
	ctrl := gomock.NewController(t)
	stateDb, blockStart := state.NewMockStateDB(ctrl), state.NewMockStateDB(ctrl)
	blockStart.EXPECT().GetStateAndCommittedState(freeze_registry.GetAddress(), freeze_registry.GetFrozenPositionSlot(frozen)).Return(common.Hash{31: 1}, common.Hash{31: 1})
	blockStart.EXPECT().Release()
	stateDb.EXPECT().Copy().Return(blockStart)
	backend := newCallTestBackend(t, stateDb, big.NewInt(0), gasPriceTestContract, nil)

	_, _, _, err = stateAtTransaction(t.Context(), newTracingTestBlock(tx, tx), 1, backend)
	require.ErrorContains(t, err, "account is frozen: "+frozen.Hex()+" cannot send transactions")
}

func TestTraceBlock_Errors(t *testing.T) {
	errNetworkRules := errors.New("network rules error")

	tests := map[string]struct {
		tx       *types.Transaction
		rulesErr error
		wantErr  string
	}{
		"pre-block system calls error": {
			tx:       types.NewTx(&types.LegacyTx{}),
			rulesErr: errNetworkRules,
			wantErr:  errNetworkRules.Error(),
		},
		"transaction cannot be converted to a message": {
			tx:      newTxWithInvalidSignature(),
			wantErr: "cannot get message from transaction",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			block := newTracingTestBlock(test.tx)
			backend, _ := newTracingTestBackend(t, block, test.rulesErr)

			api := NewPublicDebugAPI(backend, 10000, 10000, false)
			_, err := api.TraceBlockByNumber(t.Context(), rpc.BlockNumber(block.NumberU64()), &tracers.TraceConfig{})
			require.ErrorContains(t, err, test.wantErr)
		})
	}
}

func TestTraceBlock_RejectsTransactionsOfSendersFrozenAtTheBlockStart(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	frozen := crypto.PubkeyToAddress(key.PublicKey)
	tx := types.MustSignNewTx(key, types.LatestSignerForChainID(big.NewInt(250)), &types.LegacyTx{To: &common.Address{0x3}, Gas: 21_000})
	ctrl := gomock.NewController(t)
	stateDb, blockStart := state.NewMockStateDB(ctrl), state.NewMockStateDB(ctrl)
	blockStart.EXPECT().GetStateAndCommittedState(freeze_registry.GetAddress(), freeze_registry.GetFrozenPositionSlot(frozen)).Return(common.Hash{31: 1}, common.Hash{31: 1})
	blockStart.EXPECT().Release()
	stateDb.EXPECT().Copy().Return(blockStart)
	backend := newCallTestBackend(t, stateDb, big.NewInt(0), gasPriceTestContract, nil)

	_, err = NewPublicDebugAPI(backend, 10000, 10000, false).traceBlock(t.Context(), newTracingTestBlock(tx), &tracers.TraceConfig{})
	require.ErrorContains(t, err, "account is frozen: "+frozen.Hex()+" cannot send transactions")
}

func TestReplayBlock_PreBlockSystemCallsError(t *testing.T) {
	block := newTracingTestBlock(types.NewTx(&types.LegacyTx{}))
	backend, _ := newTracingTestBackend(t, block, errors.New("network rules error"))

	api := PublicTxTraceAPI{b: backend}
	_, err := api.replayBlock(t.Context(), block, nil, nil)
	require.ErrorContains(t, err, "cannot apply pre-block system calls for block 5")
}

func TestReplayBlock_ReplaysTransactionsOfFrozenSendersAsFailed(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	frozen := crypto.PubkeyToAddress(key.PublicKey)
	signer := types.LatestSignerForChainID(big.NewInt(250))
	block := newTracingTestBlock(
		types.MustSignNewTx(key, signer, &types.LegacyTx{Nonce: 0, To: &common.Address{0x3}, Gas: 21_000}),
		types.MustSignNewTx(key, signer, &types.LegacyTx{Nonce: 1, To: &common.Address{0x3}, Gas: 21_000}),
	)
	ctrl := gomock.NewController(t)
	stateDb, blockStart := state.NewMockStateDB(ctrl), state.NewMockStateDB(ctrl)
	blockStart.EXPECT().GetStateAndCommittedState(freeze_registry.GetAddress(), freeze_registry.GetFrozenPositionSlot(frozen)).Return(common.Hash{31: 1}, common.Hash{31: 1}).Times(2)
	blockStart.EXPECT().Release()
	stateDb.EXPECT().Copy().Return(blockStart)
	backend := newCallTestBackend(t, stateDb, big.NewInt(0), gasPriceTestContract, nil)
	backend.EXPECT().GetReceiptsByNumber(gomock.Any(), rpc.BlockNumber(5)).Return(types.Receipts{{}, {TransactionIndex: 1}}, nil)

	// the earlier transaction is replayed without tracing, the later one traced
	txHash := block.Transactions[1].Hash()
	traces, err := NewPublicTxTraceAPI(backend, 10000, 10000).replayBlock(t.Context(), block, &txHash, nil)
	require.NoError(t, err)
	require.Len(t, *traces, 1)
	require.Equal(t, "account is frozen: "+frozen.Hex()+" cannot send transactions", (*traces)[0].Error)
}

// newTracingTestBlock creates a block at height 5 holding the given transactions.
func newTracingTestBlock(txs ...*types.Transaction) *evmcore.EvmBlock {
	return &evmcore.EvmBlock{
		EvmHeader: evmcore.EvmHeader{
			Number:     big.NewInt(5),
			BaseFee:    big.NewInt(10000000),
			ParentHash: common.Hash{0x1},
		},
		Transactions: txs,
	}
}

// newTxWithInvalidSignature creates a transaction which cannot be converted into
// a message, since recovering its sender fails.
func newTxWithInvalidSignature() *types.Transaction {
	return types.NewTx(&types.LegacyTx{
		Gas:      21000,
		GasPrice: big.NewInt(10000000),
		V:        big.NewInt(0),
		R:        big.NewInt(1),
		S:        big.NewInt(1),
	})
}

// newTracingTestBackend creates a backend serving the given block with a working
// EVM. If rulesErr is not nil, GetNetworkRules fails with it, which makes the
// preparation of the pre-block system calls fail. The returned state expects to be
// released exactly once.
func newTracingTestBackend(
	t *testing.T,
	block *evmcore.EvmBlock,
	rulesErr error,
) (*MockBackend, *state.MockStateDB) {
	t.Helper()
	ctrl := gomock.NewController(t)
	any := gomock.Any()

	mockState := state.NewMockStateDB(ctrl)
	mockState.EXPECT().Release().Times(1)
	freezeState := state.NewMockStateDB(ctrl)
	freezeState.EXPECT().Release()
	mockState.EXPECT().Copy().Return(freezeState)

	backend := NewMockBackend(ctrl)
	if rulesErr != nil {
		backend.EXPECT().GetNetworkRules(any, any).Return(nil, rulesErr).AnyTimes()
	} else {
		backend.EXPECT().GetNetworkRules(any, any).Return(&opera.Rules{}, nil).AnyTimes()
	}
	backend.EXPECT().GetEVM(any, any, any, any, any).
		DoAndReturn(makeTestEVM(opera.GetSonicUpgrades())).AnyTimes()
	backend.EXPECT().ChainConfig(any).Return(makeChainConfig(opera.GetSonicUpgrades())).AnyTimes()
	backend.EXPECT().BlockByNumber(any, rpc.BlockNumber(block.NumberU64())).Return(block, nil).AnyTimes()
	backend.EXPECT().StateAndBlockByNumberOrHash(any, any).Return(mockState, block, nil).AnyTimes()
	return backend, mockState
}

// makeChainConfig allows to create a chain config with a given set of features
func makeChainConfig(upgrades opera.Upgrades) *params.ChainConfig {
	return opera.CreateTransientEvmChainConfig(
		250,
		[]opera.UpgradeHeight{{Upgrades: upgrades, Height: 0}},
		0,
	)
}

// makeTestEVM allows to create an evm instance to use in tests with a given set of features
func makeTestEVM(features opera.Upgrades) func(
	ctx context.Context,
	statedb vm.StateDB,
	header *evmcore.EvmHeader,
	vmConfig *vm.Config,
	blockContext *vm.BlockContext,
) (*vm.EVM, func() error, error) {

	return func(ctx context.Context, statedb vm.StateDB, header *evmcore.EvmHeader, vmConfig *vm.Config, blockContext *vm.BlockContext) (*vm.EVM, func() error, error) {

		chainConfig := makeChainConfig(features)

		if blockContext == nil {
			ethHeader := header.EthHeader()
			chainContext := &FakeChainContext{
				header:      ethHeader,
				chainConfig: chainConfig,
			}
			author := common.Address{}
			tmp := core.NewEVMBlockContext(ethHeader, chainContext, &author)
			blockContext = &tmp
		}

		evm := vm.NewEVM(*blockContext, statedb, chainConfig, *vmConfig)
		return evm, func() error { return nil }, nil
	}
}

func signTransaction(
	t *testing.T,
	chainId *big.Int,
	payload types.TxData,
	key *ecdsa.PrivateKey,
) *types.Transaction {
	t.Helper()
	res, err := types.SignTx(
		types.NewTx(payload),
		types.NewPragueSigner(chainId),
		key)
	require.NoError(t, err)
	return res
}

func rpcTransactionToTransaction(t *testing.T, tx *RPCTransaction) *types.Transaction {
	t.Helper()

	switch tx.Type {
	case types.LegacyTxType:
		return types.NewTx(&types.LegacyTx{
			Nonce:    uint64(tx.Nonce),
			Gas:      uint64(tx.Gas),
			GasPrice: tx.GasPrice.ToInt(),
			To:       tx.To,
			Value:    tx.Value.ToInt(),
			Data:     tx.Input,
			V:        tx.V.ToInt(),
			R:        tx.R.ToInt(),
			S:        tx.S.ToInt(),
		})
	case types.AccessListTxType:
		return types.NewTx(&types.AccessListTx{
			ChainID:    tx.ChainID.ToInt(),
			Nonce:      uint64(tx.Nonce),
			Gas:        uint64(tx.Gas),
			GasPrice:   tx.GasPrice.ToInt(),
			To:         tx.To,
			Value:      tx.Value.ToInt(),
			Data:       tx.Input,
			AccessList: *tx.Accesses,
			V:          tx.V.ToInt(),
			R:          tx.R.ToInt(),
			S:          tx.S.ToInt(),
		})
	case types.DynamicFeeTxType:
		return types.NewTx(&types.DynamicFeeTx{
			ChainID:    tx.ChainID.ToInt(),
			Nonce:      uint64(tx.Nonce),
			Gas:        uint64(tx.Gas),
			GasFeeCap:  tx.GasFeeCap.ToInt(),
			GasTipCap:  tx.GasTipCap.ToInt(),
			To:         tx.To,
			Value:      tx.Value.ToInt(),
			Data:       tx.Input,
			AccessList: *tx.Accesses,
			V:          tx.V.ToInt(),
			R:          tx.R.ToInt(),
			S:          tx.S.ToInt(),
		})
	case types.BlobTxType:
		return types.NewTx(&types.BlobTx{
			ChainID:    uint256.MustFromBig(tx.ChainID.ToInt()),
			Nonce:      uint64(tx.Nonce),
			Gas:        uint64(tx.Gas),
			GasFeeCap:  uint256.MustFromBig(tx.GasFeeCap.ToInt()),
			GasTipCap:  uint256.MustFromBig(tx.GasTipCap.ToInt()),
			To:         *tx.To,
			Value:      uint256.MustFromBig(tx.Value.ToInt()),
			Data:       tx.Input,
			AccessList: *tx.Accesses,
			BlobFeeCap: uint256.MustFromBig(tx.MaxFeePerBlobGas.ToInt()),
			BlobHashes: tx.BlobVersionedHashes,
			V:          uint256.MustFromBig(tx.V.ToInt()),
			R:          uint256.MustFromBig(tx.R.ToInt()),
			S:          uint256.MustFromBig(tx.S.ToInt()),
		})

	case types.SetCodeTxType:
		return types.NewTx(&types.SetCodeTx{
			ChainID:    uint256.MustFromBig(tx.ChainID.ToInt()),
			Nonce:      uint64(tx.Nonce),
			Gas:        uint64(tx.Gas),
			GasFeeCap:  uint256.MustFromBig(tx.GasFeeCap.ToInt()),
			GasTipCap:  uint256.MustFromBig(tx.GasTipCap.ToInt()),
			To:         *tx.To,
			Value:      uint256.MustFromBig(tx.Value.ToInt()),
			Data:       tx.Input,
			AccessList: *tx.Accesses,
			AuthList:   tx.AuthorizationList,
			V:          uint256.MustFromBig(tx.V.ToInt()),
			R:          uint256.MustFromBig(tx.R.ToInt()),
			S:          uint256.MustFromBig(tx.S.ToInt()),
		})
	default:
		t.Error("unsupported transaction type ", tx.Type)
		return nil
	}
}

// fakeChainContext is a fake implementation of evm.ChainContext
// to use in tests
type FakeChainContext struct {
	header      *types.Header
	chainConfig *params.ChainConfig
}

func (fcc *FakeChainContext) Engine() consensus.Engine {
	// currently not used in tests, if needed: engine will have to be faked
	return nil
}

func (fcc *FakeChainContext) CurrentHeader() *types.Header {
	return fcc.header
}

func (fcc *FakeChainContext) GetHeader(common.Hash, uint64) *types.Header {
	return fcc.header
}

func (fcc *FakeChainContext) GetHeaderByNumber(uint64) *types.Header {
	return fcc.header
}

func (fcc *FakeChainContext) GetHeaderByHash(common.Hash) *types.Header {
	return fcc.header
}

func (fcc *FakeChainContext) Config() *params.ChainConfig {
	return fcc.chainConfig
}

func TestTraceTransaction_ReportsUnknownTransactionAsNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockBackend := NewMockBackend(ctrl)
	mockBackend.EXPECT().GetTransaction(gomock.Any(), common.Hash{0x42}).Return(nil, uint64(0), uint64(0), nil)

	api := NewPublicDebugAPI(mockBackend, 10000, 10000, false)
	_, err := api.TraceTransaction(context.Background(), common.Hash{0x42}, &tracers.TraceConfig{})
	// The exact message is matched by the execution-apis conformance tests.
	require.EqualError(t, err, "transaction not found")
}

func TestDebugTraceWithBlobTx(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	chainId := big.NewInt(1)
	prepareMockBackend := func(tx *types.Transaction) *MockBackend {
		key, err := crypto.GenerateKey()
		if err != nil {
			t.Fatal(err)
		}
		signedTx, err := types.SignTx(tx, types.NewCancunSigner(chainId), key)
		if err != nil {
			t.Fatal(err)
		}

		block := &evmcore.EvmBlock{
			EvmHeader: evmcore.EvmHeader{
				Number: big.NewInt(5),
			},
			Transactions: types.Transactions{
				signedTx,
				signedTx,
			},
		}

		zero := uint64(0)
		chainConfig := &params.ChainConfig{
			ChainID:     chainId,
			BerlinBlock: big.NewInt(0),
			LondonBlock: big.NewInt(0),
			CancunTime:  &zero,
		}
		blockCtx := vm.BlockContext{
			BlockNumber: block.Number,
			BaseFee:     big.NewInt(1_000),
			BlobBaseFee: big.NewInt(1_000),
			Random:      &common.Hash{},
			Transfer:    vm.TransferFunc(func(sd vm.StateDB, a1, a2 common.Address, i *uint256.Int, _ *params.Rules) {}),
			CanTransfer: vm.CanTransferFunc(func(sd vm.StateDB, a1 common.Address, i *uint256.Int) bool { return true }),
		}

		vmConfig := opera.GetVmConfig(opera.Rules{})
		vmConfig.NoBaseFee = true

		// transaction index is 1 for obtaining state after transaction 0
		txIndex := uint64(1)

		mockBackend := NewMockBackend(ctrl)
		mockState := state.NewMockStateDB(ctrl)
		any := gomock.Any()
		mockBackend.EXPECT().GetTransaction(any, any).Return(block.Transactions[txIndex], block.NumberU64(), txIndex, nil)
		mockBackend.EXPECT().BlockByNumber(any, any).Return(block, nil).AnyTimes()
		mockBackend.EXPECT().StateAndBlockByNumberOrHash(any, any).Return(mockState, nil, nil).AnyTimes()
		mockBackend.EXPECT().GetNetworkRules(any, any).Return(&opera.Rules{}, nil).AnyTimes()
		mockBackend.EXPECT().ChainConfig(gomock.Any()).Return(chainConfig).AnyTimes()
		mockBackend.EXPECT().GetEVM(any, any, any, noBaseFeeMatcher{expected: true}, any).DoAndReturn(getEvmFuncWithParameters(mockState, chainConfig, &blockCtx, vmConfig)).AnyTimes()
		mockState.EXPECT().GetBalance(any).Return(uint256.NewInt(21_000_000_000_000_000)).AnyTimes()
		setExpectedStateCalls(mockState)
		return mockBackend
	}

	t.Run("succeed with empty BlockHashes", func(t *testing.T) {
		mockBackend := prepareMockBackend(types.NewTx(&types.BlobTx{
			Gas:        21000,
			GasFeeCap:  uint256.NewInt(1_000_000_000_000),
			GasTipCap:  uint256.NewInt(1),
			To:         common.Address{0x1},
			Nonce:      0,
			BlobHashes: []common.Hash{},
		}))
		api := NewPublicDebugAPI(mockBackend, 10000, 10000, false)

		// replay tx
		_, err := api.TraceTransaction(context.Background(), common.Hash{}, &tracers.TraceConfig{})
		require.NoError(t, err, "must be possible to trace the blob transaction")

		// replay complete block
		res, err := api.TraceBlockByNumber(context.Background(), rpc.BlockNumber(5), &tracers.TraceConfig{})
		require.NoError(t, err, "trace block must succeed")
		require.Empty(t, res[0].Error, "tx must succeed")
		require.Empty(t, res[1].Error, "tx must succeed")
	})

	t.Run("succeed with non-empty BlockHashes", func(t *testing.T) {
		mockBackend := prepareMockBackend(types.NewTx(&types.BlobTx{
			Gas:        21000,
			GasFeeCap:  uint256.NewInt(1_000_000_000_000),
			GasTipCap:  uint256.NewInt(1),
			To:         common.Address{0x1},
			Nonce:      0,
			BlobHashes: []common.Hash{{0x01}},
		}))
		api := NewPublicDebugAPI(mockBackend, 10000, 10000, false)

		// replay tx
		_, err := api.TraceTransaction(context.Background(), common.Hash{}, &tracers.TraceConfig{})
		require.NoError(t, err, "must be possible to trace the blob transaction")

		// replay complete block
		res, err := api.TraceBlockByNumber(context.Background(), rpc.BlockNumber(5), &tracers.TraceConfig{})
		require.NoError(t, err, "trace block must succeed")
		require.Empty(t, res[0].Error, "tx must succeed")
		require.Empty(t, res[1].Error, "tx must succeed")
	})
}

func TestFeeHistory_BlockNotFound(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	mockBackend := NewMockBackend(ctrl)

	requestedBlock := rpc.BlockNumber(100)

	currentBlock := evmcore.NewEvmBlock(
		&evmcore.EvmHeader{
			Number: big.NewInt(requestedBlock.Int64() - 1),
		}, nil)

	mockBackend.EXPECT().
		ResolveRpcBlockNumberOrHash(gomock.Any(), rpc.BlockNumberOrHash{BlockNumber: &requestedBlock}).
		Return(idx.Block(uint64(requestedBlock)), nil).
		AnyTimes()
	mockBackend.EXPECT().CurrentBlock().Return(currentBlock).AnyTimes()

	ethAPI := NewPublicEthereumAPI(mockBackend)
	_, err := ethAPI.FeeHistory(context.Background(), geth_math.HexOrDecimal64(5), requestedBlock, nil)
	require.Error(t, err, "expected error when block is not found")
}

func TestFeeHistory_RejectsInvalidInput(t *testing.T) {
	tests := map[string]struct {
		blockCount  geth_math.HexOrDecimal64
		percentiles []float64
		wantErr     string
	}{
		"percentile above 100": {
			blockCount:  1,
			percentiles: []float64{50, 101},
			wantErr:     "invalid reward percentile: 101",
		},
		"negative percentile": {
			blockCount:  1,
			percentiles: []float64{-1},
			wantErr:     "invalid reward percentile: -1",
		},
		"non-monotonic percentiles": {
			blockCount:  1,
			percentiles: []float64{50, 25},
			wantErr:     "invalid reward percentile: #0:50",
		},
		"one percentile over the limit": {
			blockCount:  1,
			percentiles: make([]float64, maxRewardPercentiles+1),
			wantErr:     "over the query limit 100",
		},
		"huge block count with too many percentiles": {
			blockCount:  geth_math.HexOrDecimal64(math.MaxUint64),
			percentiles: make([]float64, maxRewardPercentiles+1),
			wantErr:     "over the query limit 100",
		},
		"huge block count with invalid percentile": {
			blockCount:  geth_math.HexOrDecimal64(math.MaxUint64),
			percentiles: []float64{200},
			wantErr:     "invalid reward percentile: 200",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			// No expectations: any backend call fails the test, proving the
			// input is validated before any block is resolved.
			mockBackend := NewMockBackend(ctrl)
			ethAPI := NewPublicEthereumAPI(mockBackend)

			res, err := ethAPI.FeeHistory(context.Background(), test.blockCount, rpc.LatestBlockNumber, test.percentiles)
			require.ErrorIs(t, err, errInvalidPercentile)
			require.ErrorContains(t, err, test.wantErr)
			require.Nil(t, res)
		})
	}
}

func TestFeeHistory_ZeroBlockCount_ReturnsEmptyResult(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockBackend := NewMockBackend(ctrl)
	ethAPI := NewPublicEthereumAPI(mockBackend)

	// Percentiles are irrelevant when nothing is requested, as in go-ethereum.
	res, err := ethAPI.FeeHistory(context.Background(), 0, rpc.LatestBlockNumber, []float64{200})
	require.NoError(t, err)
	require.NotNil(t, res)
	require.Empty(t, res.Reward)
	require.Empty(t, res.BaseFee)
	require.Empty(t, res.GasUsedRatio)
	require.Empty(t, res.BlobBaseFee)
	require.Empty(t, res.BlobGasUsedRatio)
	require.NotNil(t, res.OldestBlock)
	require.Zero(t, res.OldestBlock.ToInt().Sign())

	encoded, err := json.Marshal(res)
	require.NoError(t, err)
	require.JSONEq(t, `{"oldestBlock":"0x0","gasUsedRatio":null}`, string(encoded))
}

func TestFeeHistory_ReturnsRequestedBlockRange(t *testing.T) {
	const (
		latestBlock = idx.Block(2000)
		baseFee     = 7
	)

	tests := map[string]struct {
		blockCount  geth_math.HexOrDecimal64
		lastBlock   rpc.BlockNumber
		percentiles []float64
		wantOldest  uint64
		wantLen     int
	}{
		"single block": {
			blockCount: 1,
			lastBlock:  10,
			wantOldest: 10,
			wantLen:    1,
		},
		"range ending at last block": {
			blockCount: 5,
			lastBlock:  10,
			wantOldest: 6,
			wantLen:    5,
		},
		"range starting right after genesis": {
			blockCount: 5,
			lastBlock:  5,
			wantOldest: 1,
			wantLen:    5,
		},
		"range including genesis": {
			blockCount: 5,
			lastBlock:  4,
			wantOldest: 0,
			wantLen:    5,
		},
		"range longer than chain is cut at genesis": {
			blockCount: 100,
			lastBlock:  10,
			wantOldest: 0,
			wantLen:    11,
		},
		"genesis only": {
			blockCount: 1,
			lastBlock:  0,
			wantOldest: 0,
			wantLen:    1,
		},
		"block count clamped to 1024": {
			blockCount: 5000,
			lastBlock:  rpc.BlockNumber(latestBlock),
			wantOldest: uint64(latestBlock) - 1023,
			wantLen:    1024,
		},
		"huge block count clamped to 1024": {
			blockCount: geth_math.HexOrDecimal64(math.MaxUint64),
			lastBlock:  rpc.BlockNumber(latestBlock),
			wantOldest: uint64(latestBlock) - 1023,
			wantLen:    1024,
		},
		"no percentiles": {
			blockCount:  2,
			lastBlock:   10,
			percentiles: nil,
			wantOldest:  9,
			wantLen:     2,
		},
		"with percentiles": {
			blockCount:  2,
			lastBlock:   10,
			percentiles: []float64{0, 25, 50, 100},
			wantOldest:  9,
			wantLen:     2,
		},
		"maximum number of percentiles": {
			blockCount:  2,
			lastBlock:   10,
			percentiles: make([]float64, maxRewardPercentiles),
			wantOldest:  9,
			wantLen:     2,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockBackend := NewMockBackend(ctrl)

			currentBlock := evmcore.NewEvmBlock(
				&evmcore.EvmHeader{Number: new(big.Int).SetUint64(uint64(latestBlock))}, nil)
			lastBlock := test.lastBlock
			mockBackend.EXPECT().
				ResolveRpcBlockNumberOrHash(gomock.Any(), rpc.BlockNumberOrHash{BlockNumber: &lastBlock}).
				Return(idx.Block(uint64(lastBlock)), nil)
			mockBackend.EXPECT().CurrentBlock().Return(currentBlock)
			mockBackend.EXPECT().MinGasPrice().Return(big.NewInt(baseFee))
			// Each percentile is mapped to a certainty and queried exactly once,
			// regardless of the number of blocks.
			for _, p := range test.percentiles {
				certainty := uint64(gasprice.DecimalUnit * p / 100.0)
				mockBackend.EXPECT().
					SuggestGasTipCap(gomock.Any(), certainty).
					Return(new(big.Int).SetUint64(certainty))
			}

			ethAPI := NewPublicEthereumAPI(mockBackend)
			res, err := ethAPI.FeeHistory(context.Background(), test.blockCount, lastBlock, test.percentiles)
			require.NoError(t, err)
			require.NotNil(t, res)

			require.Equal(t, test.wantOldest, res.OldestBlock.ToInt().Uint64())
			require.Len(t, res.Reward, test.wantLen)
			require.Len(t, res.GasUsedRatio, test.wantLen)
			require.Len(t, res.BlobGasUsedRatio, test.wantLen)
			// Base fee arrays carry one extra entry for the next block.
			require.Len(t, res.BaseFee, test.wantLen+1)
			require.Len(t, res.BlobBaseFee, test.wantLen+1)
			for i := range test.wantLen {
				require.Len(t, res.Reward[i], len(test.percentiles))
				for j, p := range test.percentiles {
					certainty := uint64(gasprice.DecimalUnit * p / 100.0)
					require.Equal(t, certainty, res.Reward[i][j].ToInt().Uint64())
				}
				require.Equal(t, 0.99, res.GasUsedRatio[i])
				require.Equal(t, float64(0), res.BlobGasUsedRatio[i])
			}
			for i := range test.wantLen + 1 {
				require.Equal(t, int64(baseFee), res.BaseFee[i].ToInt().Int64())
				require.Equal(t, int64(params.BlobTxMinBlobGasprice), res.BlobBaseFee[i].ToInt().Int64())
			}
		})
	}
}

func TestFeeHistory_ForwardsBlockResolutionError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockBackend := NewMockBackend(ctrl)

	lastBlock := rpc.BlockNumber(10)
	injected := fmt.Errorf("injected error")
	mockBackend.EXPECT().
		ResolveRpcBlockNumberOrHash(gomock.Any(), rpc.BlockNumberOrHash{BlockNumber: &lastBlock}).
		Return(idx.Block(0), injected)

	ethAPI := NewPublicEthereumAPI(mockBackend)
	res, err := ethAPI.FeeHistory(context.Background(), 1, lastBlock, nil)
	require.ErrorIs(t, err, injected)
	require.Nil(t, res)
}

func TestGetNumberAndTime_ReportsErrors(t *testing.T) {

	tests := map[string]struct {
		blockNumberOrHash rpc.BlockNumberOrHash
		setupBackend      func(*MockBackend)
		expectedError     string
	}{
		"block not found": {
			blockNumberOrHash: rpc.BlockNumberOrHashWithNumber(42),
			setupBackend: func(mockBackend *MockBackend) {
				mockBackend.EXPECT().HeaderByNumber(gomock.Any(), rpc.BlockNumber(42)).Return(nil, errors.New("block not found"))
			},
			expectedError: "block not found",
		},
		"header retrieval error": {
			blockNumberOrHash: rpc.BlockNumberOrHashWithHash(common.Hash{1, 2, 3}, false),
			setupBackend: func(mockBackend *MockBackend) {
				mockBackend.EXPECT().HeaderByHash(gomock.Any(), common.Hash{1, 2, 3}).Return(nil, errors.New("header retrieval error"))
			},
			expectedError: "header retrieval error",
		},
		"invalid block number or hash": {
			blockNumberOrHash: rpc.BlockNumberOrHash{},
			setupBackend:      func(mockBackend *MockBackend) {},
			expectedError:     "invalid block number or hash",
		},
		"nil header returned from number": {
			blockNumberOrHash: rpc.BlockNumberOrHashWithNumber(100),
			setupBackend: func(mockBackend *MockBackend) {
				mockBackend.EXPECT().HeaderByNumber(gomock.Any(), rpc.BlockNumber(100)).Return(nil, nil)
			},
			expectedError: "block does not exists",
		},
		"nil header returned from hash`": {
			blockNumberOrHash: rpc.BlockNumberOrHashWithHash(common.Hash{1, 2, 3}, false),
			setupBackend: func(mockBackend *MockBackend) {
				mockBackend.EXPECT().HeaderByHash(gomock.Any(), common.Hash{1, 2, 3}).Return(nil, nil)
			},
			expectedError: "block does not exists",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)

			mockBackend := NewMockBackend(ctrl)
			test.setupBackend(mockBackend)

			_, _, err := getNumberAndTime(context.Background(), mockBackend, test.blockNumberOrHash)
			require.Error(t, err)
			require.Contains(t, err.Error(), test.expectedError)
		})
	}
}

func TestGetNumberAndTime_ReturnsBlockNumberAndTimestamp_ForExistingBlock(t *testing.T) {

	expectedHeader := &evmcore.EvmHeader{
		Number: big.NewInt(42),
		Time:   inter.Timestamp(time.Second * 42),
	}

	tests := map[string]struct {
		blockNumberOrHash rpc.BlockNumberOrHash
		backendSetup      func(*MockBackend)
	}{
		"by number": {
			blockNumberOrHash: rpc.BlockNumberOrHashWithNumber(42),
			backendSetup: func(mockBackend *MockBackend) {
				mockBackend.EXPECT().HeaderByNumber(gomock.Any(), rpc.BlockNumber(42)).Return(expectedHeader, nil)
			},
		},
		"by hash": {
			blockNumberOrHash: rpc.BlockNumberOrHashWithHash(common.HexToHash("0xabcdef"), false),
			backendSetup: func(mockBackend *MockBackend) {
				mockBackend.EXPECT().HeaderByHash(gomock.Any(), common.HexToHash("0xabcdef")).Return(expectedHeader, nil)
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			ctrl := gomock.NewController(t)

			mockBackend := NewMockBackend(ctrl)
			test.backendSetup(mockBackend)

			number, timestamp, err := getNumberAndTime(context.Background(), mockBackend, test.blockNumberOrHash)
			require.NoError(t, err)
			require.Equal(t, uint64(42), number)
			require.Equal(t, uint64(42), timestamp)
		})
	}
}

func TestIsOsaka_ForwardsErrors(t *testing.T) {

	ctrl := gomock.NewController(t)
	mockBackend := NewMockBackend(ctrl)

	want := errors.New("max gas limit retrieval error")

	any := gomock.Any()
	mockBackend.EXPECT().HeaderByNumber(any, rpc.BlockNumber(1)).Return(nil, want)

	_, err := isOsaka(
		t.Context(),
		mockBackend,
		rpc.BlockNumberOrHashWithNumber(1),
		nil,
	)

	require.ErrorIs(t, err, want, "expected error to be forwarded")
}

func TestIsOsaka_OverridesAreUsedForDeterminingWhetherOsakaIsEnabled(t *testing.T) {
	ctrl := gomock.NewController(t)

	osakaTime := uint64(2000)
	beforeOsakaTime := osakaTime - 1
	afterOsakaTime := osakaTime + 1

	tests := map[string]struct {
		override BlockOverrides
		want     bool
	}{
		"time before Osaka": {
			override: BlockOverrides{
				Time: (*hexutil.Uint64)(&beforeOsakaTime),
			},
			want: false,
		},
		"time after Osaka": {
			override: BlockOverrides{
				Time: (*hexutil.Uint64)(&afterOsakaTime),
			},
			want: true,
		},
	}

	config := params.ChainConfig{
		LondonBlock: big.NewInt(0), // < precondition for Osaka
		OsakaTime:   &osakaTime,
	}
	nr := rpc.BlockNumberOrHashWithNumber(1)

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			header := &evmcore.EvmHeader{Number: big.NewInt(1)}
			backend := NewMockBackend(ctrl)

			backend.EXPECT().HeaderByNumber(gomock.Any(), gomock.Any()).Return(header, nil)
			backend.EXPECT().ChainConfig(gomock.Any()).Return(&config)

			got, err := isOsaka(t.Context(), backend, nr, &test.override)
			require.NoError(t, err)
			require.Equal(t, test.want, got)
		})
	}
}

func TestCapMaxGas_IsUpgradesAware(t *testing.T) {

	txGas := uint64(2_000_000)
	maxGas := uint64(500_000)

	tests := map[string]struct {
		upgrades       opera.Upgrades
		wantEstimation hexutil.Uint64
	}{
		"max gas ignored before brio": {
			upgrades:       opera.GetSonicUpgrades(),
			wantEstimation: hexutil.Uint64(txGas),
		},
		"max gas enforced for brio": {
			upgrades:       opera.GetBrioUpgrades(),
			wantEstimation: hexutil.Uint64(maxGas),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			header := evmcore.EvmHeader{
				Number:  big.NewInt(1),
				Time:    1234,
				BaseFee: big.NewInt(2),
			}
			blockIndex := idx.Block(header.Number.Uint64())

			// use test upgrades to create vm and chain configs
			rules := opera.Rules{
				Upgrades: test.upgrades,
				Economy: opera.EconomyRules{
					// always set max event gas
					Gas: opera.GasRules{MaxEventGas: maxGas},
				},
			}
			chainConfig := makeChainConfig(test.upgrades)

			ctrl := gomock.NewController(t)
			mockBackend := NewMockBackend(ctrl)
			any := gomock.Any()
			mockBackend.EXPECT().MaxGasLimit().Return(maxGas).AnyTimes()
			mockBackend.EXPECT().HeaderByNumber(any, rpc.BlockNumber(1)).Return(&header, nil).AnyTimes()
			mockBackend.EXPECT().ChainConfig(blockIndex).Return(chainConfig).AnyTimes()
			mockBackend.EXPECT().GetNetworkRules(any, blockIndex).Return(&rules, nil).AnyTimes()

			got, err := capMaxGas(
				t.Context(),
				mockBackend,
				rpc.BlockNumberOrHashWithNumber(1),
				nil,
				txGas)

			require.NoError(t, err, "unexpected error")
			require.Equal(t, uint64(test.wantEstimation), got)
		})
	}
}

func TestDoCall_SkipsPreArgsOfFrozenSenders(t *testing.T) {
	frozen := common.Address{0x2}
	ctrl := gomock.NewController(t)
	stateDb, blockStart := state.NewMockStateDB(ctrl), state.NewMockStateDB(ctrl)
	blockStart.EXPECT().GetStateAndCommittedState(freeze_registry.GetAddress(), freeze_registry.GetFrozenPositionSlot(frozen)).Return(common.Hash{31: 1}, common.Hash{31: 1})
	blockStart.EXPECT().GetStateAndCommittedState(freeze_registry.GetAddress(), gomock.Any()).AnyTimes()
	blockStart.EXPECT().Release()
	stateDb.EXPECT().Copy().Return(blockStart)
	charged := false
	stateDb.EXPECT().SubBalance(frozen, gomock.Any(), gomock.Any()).Do(func(common.Address, *uint256.Int, tracing.BalanceChangeReason) { charged = true }).AnyTimes()
	test := gasPriceTestCases["no overrides"]
	backend := newCallTestBackend(t, stateDb, test.headerBaseFee, gasPriceTestContract, gasPriceAndBaseFeeCode)

	_, err := DoCall(t.Context(), backend, test.args(gasPriceTestSender, gasPriceTestContract),
		rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber),
		nil, nil, time.Second, 10_000_000, []TransactionArgs{test.args(frozen, gasPriceTestContract)})
	require.NoError(t, err)
	require.False(t, charged)
}

func TestCalls_RejectFrozenSenders(t *testing.T) {
	frozen := common.Address{0x2}
	args := gasPriceTestCases["no overrides"].args(frozen, gasPriceTestContract)
	block := rpc.BlockNumberOrHashWithNumber(1)
	calls := map[string]func(*MockBackend) error{
		"eth_call": func(b *MockBackend) error {
			_, err := DoCall(t.Context(), b, args, block, nil, nil, time.Second, 10_000_000, nil)
			return err
		},
		"eth_createAccessList": func(b *MockBackend) error {
			b.EXPECT().CurrentBlock().Return(&evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{Number: big.NewInt(1)}})
			b.EXPECT().ChainID().Return(big.NewInt(1))
			args := args
			args.Nonce = new(hexutil.Uint64)
			_, _, _, err := AccessList(t.Context(), b, block, args)
			return err
		},
		"debug_traceCall": func(b *MockBackend) error {
			_, err := NewPublicDebugAPI(b, 10000, 10000, false).TraceCall(t.Context(), args, block, nil)
			return err
		},
		"trace_call": func(b *MockBackend) error {
			_, err := NewPublicTxTraceAPI(b, 10000, 10000).Call(t.Context(), args, []string{TraceTypeTrace}, block, nil)
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			stateDb := state.NewMockStateDB(gomock.NewController(t))
			stateDb.EXPECT().GetStateAndCommittedState(freeze_registry.GetAddress(), freeze_registry.GetFrozenPositionSlot(frozen)).Return(common.Hash{31: 1}, common.Hash{31: 1}).AnyTimes()
			stateDb.EXPECT().Copy().Return(stateDb).AnyTimes()
			backend := newCallTestBackend(t, stateDb, big.NewInt(0), gasPriceTestContract, gasPriceAndBaseFeeCode)

			require.ErrorContains(t, call(backend), "account is frozen: "+frozen.Hex()+" cannot send transactions")
		})
	}
}

func TestTraceCalls_ApplyStateOverridesToTheBlockStartTheFreezeChecksRead(t *testing.T) {
	frozen := common.Address{0x2}
	args := gasPriceTestCases["no overrides"].args(frozen, gasPriceTestContract)
	block := rpc.BlockNumberOrHashWithNumber(1)
	slot, value := freeze_registry.GetFrozenPositionSlot(frozen), common.Hash{31: 1}
	config := &TraceCallConfig{StateOverrides: &StateOverride{
		freeze_registry.GetAddress(): OverrideAccount{StateDiff: &map[common.Hash]common.Hash{slot: value}},
	}}
	calls := map[string]func(*MockBackend) error{
		"debug_traceCall": func(b *MockBackend) error {
			_, err := NewPublicDebugAPI(b, 10000, 10000, false).TraceCall(t.Context(), args, block, config)
			return err
		},
		"trace_call": func(b *MockBackend) error {
			_, err := NewPublicTxTraceAPI(b, 10000, 10000).Call(t.Context(), args, []string{TraceTypeTrace}, block, config)
			return err
		},
		"trace_callMany": func(b *MockBackend) error {
			_, err := NewPublicTxTraceAPI(b, 10000, 10000).CallMany(t.Context(), []CallRequest{{Args: args, TraceTypes: []string{TraceTypeTrace}}}, block, config)
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			stateDb, blockStart := state.NewMockStateDB(ctrl), state.NewMockStateDB(ctrl)
			gomock.InOrder(
				blockStart.EXPECT().SetState(freeze_registry.GetAddress(), slot, value),
				blockStart.EXPECT().EndTransaction(),
				blockStart.EXPECT().GetStateAndCommittedState(freeze_registry.GetAddress(), slot).Return(value, value),
			)
			blockStart.EXPECT().Release()
			stateDb.EXPECT().Copy().Return(blockStart)
			stateDb.EXPECT().SetState(freeze_registry.GetAddress(), slot, value)
			backend := newCallTestBackend(t, stateDb, big.NewInt(0), gasPriceTestContract, gasPriceAndBaseFeeCode)

			require.ErrorContains(t, call(backend), "account is frozen: "+frozen.Hex()+" cannot send transactions")
		})
	}
}

func TestAccessList_StopsWhenContextIsCancelled(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockBackend := NewMockBackend(ctrl)
	mockState := state.NewMockStateDB(ctrl)

	block := &evmcore.EvmBlock{}
	block.Number = big.NewInt(1)
	sender := common.Address{1}
	contract := common.Address{2}
	infiniteLoop := []byte{byte(vm.JUMPDEST), byte(vm.PUSH1), 0, byte(vm.JUMP)}
	gasCap := uint64(math.MaxInt64)

	chainConfig := &params.ChainConfig{ChainID: big.NewInt(1), BerlinBlock: big.NewInt(0), LondonBlock: big.NewInt(0)}
	blockCtx := vm.BlockContext{
		BlockNumber: block.Number,
		BaseFee:     big.NewInt(0),
		Transfer:    vm.TransferFunc(func(sd vm.StateDB, a1, a2 common.Address, i *uint256.Int, _ *params.Rules) {}),
		CanTransfer: vm.CanTransferFunc(func(sd vm.StateDB, a1 common.Address, i *uint256.Int) bool { return true }),
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	any := gomock.Any()
	mockBackend.EXPECT().StateAndBlockByNumberOrHash(any, any).Return(mockState, block, nil)
	mockBackend.EXPECT().ChainConfig(any).Return(chainConfig).AnyTimes()
	mockBackend.EXPECT().GetNetworkRules(any, any).Return(&opera.Rules{}, nil).AnyTimes()
	mockBackend.EXPECT().RPCGasCap().Return(gasCap).AnyTimes()
	mockBackend.EXPECT().MaxGasLimit().Return(gasCap).AnyTimes()
	mockBackend.EXPECT().ChainID().Return(big.NewInt(1)).AnyTimes()
	mockBackend.EXPECT().CurrentBlock().Return(block).AnyTimes()
	mockBackend.EXPECT().GetEVM(any, any, any, any, any).DoAndReturn(
		func(_ context.Context, _ state.StateDB, _ *evmcore.EvmHeader, vmConfig *vm.Config, _ *vm.BlockContext) (*vm.EVM, func() error, error) {
			return vm.NewEVM(blockCtx, mockState, chainConfig, *vmConfig), func() error { return nil }, nil
		}).AnyTimes()

	mockState.EXPECT().Copy().Return(mockState).AnyTimes()
	mockState.EXPECT().GetCode(contract).DoAndReturn(func(common.Address) []byte {
		cancel()
		return infiniteLoop
	}).AnyTimes()
	mockState.EXPECT().GetCodeHash(contract).Return(crypto.Keccak256Hash(infiniteLoop)).AnyTimes()
	setExpectedStateCalls(mockState)

	nonce := hexutil.Uint64(0)
	gas := hexutil.Uint64(gasCap)
	args := TransactionArgs{
		From:     &sender,
		To:       &contract,
		Nonce:    &nonce,
		Gas:      &gas,
		GasPrice: (*hexutil.Big)(big.NewInt(0)),
	}

	done := make(chan error, 1)
	go func() {
		_, _, _, err := AccessList(ctx, mockBackend, rpc.BlockNumberOrHashWithNumber(1), args)
		done <- err
	}()

	select {
	case err := <-done:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(10 * time.Second):
		t.Fatal("AccessList did not stop after context cancellation")
	}
}

func TestAccessList_FailingNetworkRules_ReleasesAllStateCopies(t *testing.T) {
	ctrl := gomock.NewController(t)
	mockBackend := NewMockBackend(ctrl)
	mockState := state.NewMockStateDB(ctrl)
	stateCopy := state.NewMockStateDB(ctrl)

	block := &evmcore.EvmBlock{}
	block.Number = big.NewInt(1)
	chainConfig := &params.ChainConfig{ChainID: big.NewInt(1)}
	injectedErr := errors.New("injected error")

	any := gomock.Any()
	mockBackend.EXPECT().StateAndBlockByNumberOrHash(any, any).Return(mockState, block, nil)
	mockBackend.EXPECT().ChainConfig(any).Return(chainConfig).AnyTimes()
	mockBackend.EXPECT().CurrentBlock().Return(block).AnyTimes()
	mockBackend.EXPECT().ChainID().Return(big.NewInt(1)).AnyTimes()
	mockBackend.EXPECT().RPCGasCap().Return(uint64(10_000_000)).AnyTimes()
	mockBackend.EXPECT().GetNetworkRules(any, any).Return(nil, injectedErr)

	unreleased := 0
	mockState.EXPECT().Copy().DoAndReturn(func() state.StateDB {
		unreleased++
		return stateCopy
	}).AnyTimes()
	stateCopy.EXPECT().Release().Do(func() { unreleased-- }).AnyTimes()
	mockState.EXPECT().Release()

	nonce := hexutil.Uint64(0)
	gas := hexutil.Uint64(21_000)
	args := TransactionArgs{
		From:     &common.Address{1},
		To:       &common.Address{2},
		Nonce:    &nonce,
		Gas:      &gas,
		GasPrice: (*hexutil.Big)(big.NewInt(0)),
	}

	_, _, _, err := AccessList(t.Context(), mockBackend, rpc.BlockNumberOrHashWithNumber(1), args)
	require.ErrorIs(t, err, injectedErr)
	require.Zero(t, unreleased, "state copies were not released")
}

func TestAccessList_ReportsOnlyTheRevertReasonOfTheFreeze(t *testing.T) {
	stringType, err := abi.NewType("string", "", nil)
	require.NoError(t, err)
	revertWith := func(reason string) []byte {
		data, err := abi.Arguments{{Type: stringType}}.Pack(reason)
		require.NoError(t, err)
		return append(crypto.Keccak256([]byte("Error(string)"))[:4], data...)
	}
	frozenMove := "account is frozen: " + common.Address{3}.Hex() + " cannot move S"
	frozen := revertWith(frozenMove)
	bare := revertWith("account is frozen")
	other := revertWith("boom")
	tests := map[string]struct {
		revertData []byte
		wantErr    error
	}{
		"freeze revert":                      {revertData: frozen, wantErr: &revertError{error: errors.New("execution reverted: " + frozenMove), reason: hexutil.Encode(frozen)}},
		"contract reverting like the freeze": {revertData: bare, wantErr: &revertError{error: errors.New("execution reverted: account is frozen"), reason: hexutil.Encode(bare)}},
		"other revert":                       {revertData: other, wantErr: vm.ErrExecutionReverted},
		"without revert data":                {revertData: nil, wantErr: vm.ErrExecutionReverted},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			sender, contract := common.Address{1}, common.Address{2}
			code := program.New().Mstore(test.revertData, 0).Push(len(test.revertData)).Push(0).Op(vm.REVERT).Bytes()
			stateDb := state.NewMockStateDB(gomock.NewController(t))
			stateDb.EXPECT().Copy().Return(stateDb)
			backend := newCallTestBackend(t, stateDb, big.NewInt(0), contract, code)
			backend.EXPECT().CurrentBlock().Return(&evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{Number: big.NewInt(1)}})
			backend.EXPECT().ChainID().Return(big.NewInt(1))
			nonce, gas := hexutil.Uint64(0), hexutil.Uint64(100_000)

			_, _, vmErr, err := AccessList(t.Context(), backend, rpc.BlockNumberOrHashWithNumber(1),
				TransactionArgs{From: &sender, To: &contract, Nonce: &nonce, Gas: &gas, GasPrice: (*hexutil.Big)(big.NewInt(0))})
			require.NoError(t, err)
			require.Equal(t, test.wantErr, vmErr)
		})
	}
}

func TestBlockNrOrHashOrLatest_DefaultsOmittedParameterToLatest(t *testing.T) {
	latest := rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber)
	pending := rpc.BlockNumberOrHashWithNumber(rpc.PendingBlockNumber)
	number := rpc.BlockNumberOrHashWithNumber(42)
	hash := rpc.BlockNumberOrHashWithHash(common.Hash{7}, true)

	tests := map[string]struct {
		given *rpc.BlockNumberOrHash
		want  rpc.BlockNumberOrHash
	}{
		"omitted defaults to latest": {given: nil, want: latest},
		"latest is kept":             {given: &latest, want: latest},
		"pending is kept":            {given: &pending, want: pending},
		"number is kept":             {given: &number, want: number},
		"hash is kept":               {given: &hash, want: hash},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, blockNrOrHashOrLatest(test.given))
		})
	}
}

func TestAPI_OmittedBlockParameterResolvesLatestBlock(t *testing.T) {
	addr := common.Address{1}
	latest := rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber)

	tests := map[string]struct {
		expectState func(*state.MockStateDB)
		call        func(*PublicBlockChainAPI, *PublicTransactionPoolAPI) error
	}{
		"eth_getBalance": {
			expectState: func(s *state.MockStateDB) {
				s.EXPECT().GetBalance(addr).Return(uint256.NewInt(1))
			},
			call: func(api *PublicBlockChainAPI, _ *PublicTransactionPoolAPI) error {
				_, err := api.GetBalance(context.Background(), addr, nil)
				return err
			},
		},
		"eth_getCode": {
			expectState: func(s *state.MockStateDB) {
				s.EXPECT().GetCode(addr).Return([]byte{1})
			},
			call: func(api *PublicBlockChainAPI, _ *PublicTransactionPoolAPI) error {
				_, err := api.GetCode(context.Background(), addr, nil)
				return err
			},
		},
		"eth_getStorageAt": {
			expectState: func(s *state.MockStateDB) {
				s.EXPECT().GetState(addr, common.Hash{}).Return(common.Hash{1})
			},
			call: func(api *PublicBlockChainAPI, _ *PublicTransactionPoolAPI) error {
				_, err := api.GetStorageAt(context.Background(), addr, "0x0", nil)
				return err
			},
		},
		"eth_getTransactionCount": {
			expectState: func(s *state.MockStateDB) {
				s.EXPECT().GetNonce(addr).Return(uint64(1))
			},
			call: func(_ *PublicBlockChainAPI, api *PublicTransactionPoolAPI) error {
				_, err := api.GetTransactionCount(context.Background(), addr, nil)
				return err
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockBackend := NewMockBackend(ctrl)
			mockState := state.NewMockStateDB(ctrl)
			mockBackend.EXPECT().ChainID().Return(big.NewInt(1)).AnyTimes()

			// The backend must be asked for the latest block, not for a zero value.
			mockBackend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), latest).Return(mockState, nil, nil)
			test.expectState(mockState)
			mockState.EXPECT().Error().Return(nil).AnyTimes()
			mockState.EXPECT().Release()

			err := test.call(NewPublicBlockChainAPI(mockBackend), NewPublicTransactionPoolAPI(mockBackend, nil))
			require.NoError(t, err)
		})
	}
}

func TestAPI_OmittedBlockParameterOverJsonRpcResolvesLatestBlock(t *testing.T) {
	addr := common.Address{1}
	latest := rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber)
	errBackend := errors.New("backend reached")

	tests := map[string][]any{
		"eth_getBalance":          {addr},
		"eth_getAccount":          {addr},
		"eth_getProof":            {addr, []string{}},
		"eth_getCode":             {addr},
		"eth_getStorageAt":        {addr, "0x0"},
		"eth_call":                {TransactionArgs{}},
		"eth_getTransactionCount": {addr},
	}

	for method, params := range tests {
		t.Run(method, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			mockBackend := NewMockBackend(ctrl)
			mockBackend.EXPECT().ChainID().Return(big.NewInt(1)).AnyTimes()
			mockBackend.EXPECT().RPCEVMTimeout().Return(time.Duration(0)).AnyTimes()
			mockBackend.EXPECT().RPCGasCap().Return(uint64(0)).AnyTimes()
			mockBackend.EXPECT().StateAndBlockByNumberOrHash(gomock.Any(), latest).Return(nil, nil, errBackend)

			server := rpc.NewServer()
			defer server.Stop()
			require.NoError(t, server.RegisterName("eth", NewPublicBlockChainAPI(mockBackend)))
			require.NoError(t, server.RegisterName("eth", NewPublicTransactionPoolAPI(mockBackend, nil)))
			client := rpc.DialInProc(server)
			defer client.Close()

			var result any
			err := client.Call(&result, method, params...)
			require.ErrorContains(t, err, errBackend.Error())
		})
	}
}

func TestLimitStructLogs_ReportsAtMostLimitOpcodes(t *testing.T) {
	tests := map[string]struct {
		limit int
		calls int
		want  int
	}{
		"zero limit is unlimited":       {limit: 0, calls: 10, want: 10},
		"negative limit reports none":   {limit: -1, calls: 10, want: 0},
		"limit above the call count":    {limit: 10, calls: 3, want: 3},
		"limit below the call count":    {limit: 3, calls: 10, want: 3},
		"limit equal to the call count": {limit: 5, calls: 5, want: 5},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			reported := 0
			hook := limitStructLogs(func(uint64, byte, uint64, uint64, tracing.OpContext, []byte, int, error) {
				reported++
			}, test.limit)

			for i := 0; i < test.calls; i++ {
				hook(uint64(i), 0, 0, 0, nil, nil, 0, nil)
			}

			require.Equal(t, test.want, reported)
		})
	}
}

func TestLimitStructLogs_KeepsTheOpcodeArguments(t *testing.T) {
	var got struct {
		pc        uint64
		op        byte
		gas, cost uint64
		rData     []byte
		depth     int
		err       error
	}
	wantErr := errors.New("some error")
	hook := limitStructLogs(func(pc uint64, op byte, gas, cost uint64, _ tracing.OpContext, rData []byte, depth int, err error) {
		got.pc, got.op, got.gas, got.cost, got.rData, got.depth, got.err = pc, op, gas, cost, rData, depth, err
	}, 1)

	hook(1, 2, 3, 4, nil, []byte{5}, 6, wantErr)

	require.Equal(t, uint64(1), got.pc)
	require.Equal(t, byte(2), got.op)
	require.Equal(t, uint64(3), got.gas)
	require.Equal(t, uint64(4), got.cost)
	require.Equal(t, []byte{5}, got.rData)
	require.Equal(t, 6, got.depth)
	require.Equal(t, wantErr, got.err)
}

func TestLimitStructLogs_KeepsANilHookNil(t *testing.T) {
	require.Nil(t, limitStructLogs(nil, 100))
}
