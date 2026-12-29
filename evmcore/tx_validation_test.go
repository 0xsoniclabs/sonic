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

package evmcore

import (
	"bytes"
	"fmt"
	"math"
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/gossip/blockproc/bundle"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/subsidies"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/crypto/kzg4844"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

////////////////////////////////////////////////////////////////////////////////
// Static Validation

func TestValidateTxStatic_Value_RejectsTxWithNegativeValue(t *testing.T) {
	txs := []types.TxData{
		&types.LegacyTx{
			Value: big.NewInt(-1),
		},
		&types.AccessListTx{
			Value: big.NewInt(-1),
		},
		&types.DynamicFeeTx{
			Value: big.NewInt(-1),
		},
		// BlobTx value is unsigned
		// SetCodeTx value is unsigned
	}

	for _, tx := range txs {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			err := ValidateTxStatic(types.NewTx(tx))
			require.ErrorIs(t, err, ErrValueNegative)
		})
	}
}

func TestValidateTxStatic_GasPriceAndTip_RejectsTxWith(t *testing.T) {
	extremelyLargeValue := new(big.Int).Lsh(big.NewInt(1), 256)

	t.Run("gas fee larger than 256 bits", func(t *testing.T) {
		txs := []types.TxData{
			&types.LegacyTx{
				GasPrice: extremelyLargeValue,
			},
			&types.AccessListTx{
				GasPrice: extremelyLargeValue,
			},
			&types.DynamicFeeTx{
				GasFeeCap: extremelyLargeValue,
			},
			// blob GasFeeCap is uint256, cannot overflow
			// SetCodeTx GasFeeCap is uint256, cannot overflow
		}

		for _, tx := range txs {
			t.Run(transactionTypeName(tx), func(t *testing.T) {
				err := ValidateTxStatic(types.NewTx(tx))
				require.ErrorIs(t, err, ErrFeeCapTooHigh)
			})
		}
	})

	t.Run("gas tip larger than 256 bits", func(t *testing.T) {
		txs := []types.TxData{
			&types.DynamicFeeTx{
				GasTipCap: extremelyLargeValue,
			},
			// blob GasTipCap is uint256, cannot overflow
			// SetCodeTx GasTipCap is uint256, cannot overflow
		}

		for _, tx := range txs {
			t.Run(transactionTypeName(tx), func(t *testing.T) {
				err := ValidateTxStatic(types.NewTx(tx))
				require.ErrorIs(t, err, ErrTipCapTooHigh)
			})
		}
	})

	t.Run("gas fee lower than gas tip", func(t *testing.T) {
		txs := []types.TxData{
			&types.DynamicFeeTx{
				GasFeeCap: big.NewInt(1),
				GasTipCap: big.NewInt(2),
			},
			&types.BlobTx{
				GasFeeCap: uint256.NewInt(1),
				GasTipCap: uint256.NewInt(2),
			},
			&types.SetCodeTx{
				GasFeeCap: uint256.NewInt(1),
				GasTipCap: uint256.NewInt(2),
			},
		}

		for _, tx := range txs {
			t.Run(transactionTypeName(tx), func(t *testing.T) {
				err := ValidateTxStatic(types.NewTx(tx))
				require.ErrorIs(t, err, ErrTipAboveFeeCap)
			})
		}
	})
}

func TestValidateTxStatic_AuthorizationList_RejectsTxWithEmptyAuthorization(t *testing.T) {
	err := ValidateTxStatic(types.NewTx(&types.SetCodeTx{}))
	require.ErrorIs(t, err, ErrEmptyAuthorizations)
}

func TestValidateTxStatic_RejectsTx_NonceMaxUint64(t *testing.T) {
	tests := []types.TxData{
		&types.LegacyTx{Nonce: math.MaxUint64},
		&types.AccessListTx{Nonce: math.MaxUint64},
		&types.DynamicFeeTx{Nonce: math.MaxUint64},
		&types.BlobTx{Nonce: math.MaxUint64},
		&types.SetCodeTx{
			Nonce:    math.MaxUint64,
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}
	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			err := ValidateTxStatic(types.NewTx(tx))
			require.ErrorIs(t, err, ErrNonceTooHigh)
		})
	}
}

func TestValidateTxStatic_AcceptsValidTransactions(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{},
		&types.AccessListTx{},
		&types.DynamicFeeTx{},
		&types.BlobTx{},
		&types.SetCodeTx{
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}
	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			err := ValidateTxStatic(types.NewTx(tx))
			require.NoError(t, err)
		})
	}
}

func TestValidateTxStatic_DetectsValueRangeIssues(t *testing.T) {
	fakeTx := makeValidFakeTx()
	require.NoError(t, ValidateTxStatic(fakeTx))

	fakeTx.value = big.NewInt(-1)
	err := ValidateTxStatic(fakeTx)
	require.ErrorIs(t, err, ErrValueNegative)
}

func TestValidateTxStatic_IdentifiesFeeCapsHigherThanTipCaps(t *testing.T) {
	tests := map[string]struct {
		feeCap, tipCap int
		ok             bool
	}{
		"fee cap > tip cap": {feeCap: 2, tipCap: 1, ok: true},
		"fee cap = tip cap": {feeCap: 1, tipCap: 1, ok: true},
		"fee cap < tip cap": {feeCap: 1, tipCap: 2, ok: false},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			tx := makeValidFakeTx()
			tx.gasFeeCap = big.NewInt(int64(test.feeCap))
			tx.gasTipCap = big.NewInt(int64(test.tipCap))
			err := ValidateTxStatic(tx)
			if test.ok {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrTipAboveFeeCap)
			}
		})
	}
}

func TestValidateTxStatic_IdentifiesGasPriceHigherThanFeeCap(t *testing.T) {
	tests := map[string]struct {
		gasPrice, feeCap int
		ok               bool
	}{
		"gas price > fee cap": {gasPrice: 2, feeCap: 1, ok: false},
		"gas price = fee cap": {gasPrice: 1, feeCap: 1, ok: true},
		"gas price < fee cap": {gasPrice: 1, feeCap: 2, ok: true},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			tx := makeValidFakeTx()
			tx.gasPrice = big.NewInt(int64(test.gasPrice))
			tx.gasFeeCap = big.NewInt(int64(test.feeCap))
			err := ValidateTxStatic(tx)
			if test.ok {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrGasPriceAboveFeeCap)
			}
		})
	}
}

func TestValidateTxStatic_IdentifiesUnexpectedCodeAuthorizations(t *testing.T) {
	tests := map[string]struct {
		txType   uint8
		authList []types.SetCodeAuthorization
		expected error
	}{
		"non-SetCodeTx with empty auth list": {
			txType:   types.LegacyTxType,
			authList: nil,
			expected: nil,
		},
		"non-SetCodeTx with non-empty auth list": {
			txType:   types.LegacyTxType,
			authList: []types.SetCodeAuthorization{{}},
			expected: ErrNonEmptyAuthorizations,
		},
		"SetCodeTx with empty auth list": {
			txType:   types.SetCodeTxType,
			authList: nil,
			expected: ErrEmptyAuthorizations,
		},
		"SetCodeTx with non-empty auth list": {
			txType:   types.SetCodeTxType,
			authList: []types.SetCodeAuthorization{{}},
			expected: nil,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			tx := makeValidFakeTx()
			tx.txType = test.txType
			tx.authList = test.authList
			err := ValidateTxStatic(tx)
			if test.expected != nil {
				require.ErrorIs(t, err, test.expected)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func Test_validateValueRanges_IdentifyExpectedIssues(t *testing.T) {

	properties := map[string]struct {
		set                        func(*fakeTxValidationTarget, *big.Int)
		missing, negative, tooHigh error
	}{
		"value": {
			set:      func(tx *fakeTxValidationTarget, val *big.Int) { tx.value = val },
			missing:  ErrValueMissing,
			negative: ErrValueNegative,
			tooHigh:  ErrValueTooHigh,
		},
		"gas fee cap": {
			set:      func(tx *fakeTxValidationTarget, val *big.Int) { tx.gasFeeCap = val },
			missing:  ErrFeeCapMissing,
			negative: ErrFeeCapNegative,
			tooHigh:  ErrFeeCapTooHigh,
		},
		"gas tip cap": {
			set:      func(tx *fakeTxValidationTarget, val *big.Int) { tx.gasTipCap = val },
			missing:  ErrTipCapMissing,
			negative: ErrTipCapNegative,
			tooHigh:  ErrTipCapTooHigh,
		},
		"gas price": {
			set:      func(tx *fakeTxValidationTarget, val *big.Int) { tx.gasPrice = val },
			missing:  ErrGasPriceMissing,
			negative: ErrGasPriceNegative,
			tooHigh:  ErrGasPriceTooHigh,
		},
		"total cost": {
			set:      func(tx *fakeTxValidationTarget, val *big.Int) { tx.cost = val },
			missing:  ErrCostMissing,
			negative: ErrCostNegative,
			tooHigh:  ErrCostTooHigh,
		},
		"blob gas fee cap": {
			set: func(tx *fakeTxValidationTarget, val *big.Int) {
				tx.txType = types.BlobTxType
				tx.blobGasFeeCap = val
			},
			missing:  ErrBlobGasFeeCapMissing,
			negative: ErrBlobGasFeeCapNegative,
			tooHigh:  ErrBlobGasFeeCapTooHigh,
		},
	}

	type testCase struct {
		mod      func(*fakeTxValidationTarget)
		expected error
	}
	tests := map[string]testCase{}

	minusOne := big.NewInt(-1)
	zero := big.NewInt(0)
	twoTo256 := new(big.Int).Lsh(big.NewInt(1), 256)
	max := new(big.Int).Sub(twoTo256, big.NewInt(1))
	for name, props := range properties {
		tests[fmt.Sprintf("%s missing", name)] = testCase{
			mod: func(tx *fakeTxValidationTarget) {
				props.set(tx, nil)
			},
			expected: props.missing,
		}
		tests[fmt.Sprintf("%s negative", name)] = testCase{
			mod: func(tx *fakeTxValidationTarget) {
				props.set(tx, minusOne)
			},
			expected: props.negative,
		}
		tests[fmt.Sprintf("%s zero", name)] = testCase{
			mod: func(tx *fakeTxValidationTarget) {
				props.set(tx, zero)
			},
			expected: nil,
		}
		tests[fmt.Sprintf("%s max", name)] = testCase{
			mod: func(tx *fakeTxValidationTarget) {
				props.set(tx, max)
			},
			expected: nil,
		}
		tests[fmt.Sprintf("%s too high", name)] = testCase{
			mod: func(tx *fakeTxValidationTarget) {
				props.set(tx, twoTo256)
			},
			expected: props.tooHigh,
		}
	}

	tests["nonce is zero"] = testCase{
		mod: func(tx *fakeTxValidationTarget) {
			tx.nonce = 0
		},
		expected: nil,
	}

	tests["nonce is max"] = testCase{
		mod: func(tx *fakeTxValidationTarget) {
			tx.nonce = math.MaxUint64
		},
		expected: ErrNonceTooHigh,
	}

	tests["nonce is max-1"] = testCase{
		mod: func(tx *fakeTxValidationTarget) {
			tx.nonce = math.MaxUint64 - 1
		},
		expected: nil,
	}

	tests["non-blob transactions can have nil as blob gas fee cap"] = testCase{
		mod: func(tx *fakeTxValidationTarget) {
			tx.txType = types.LegacyTxType
			tx.blobGasFeeCap = nil
		},
		expected: nil,
	}

	tests["if present, blob gas fee cap must not be negative"] = testCase{
		mod: func(tx *fakeTxValidationTarget) {
			tx.txType = types.LegacyTxType
			tx.blobGasFeeCap = minusOne
		},
		expected: ErrBlobGasFeeCapNegative,
	}

	tests["if present, blob gas fee cap must not exceed uint256"] = testCase{
		mod: func(tx *fakeTxValidationTarget) {
			tx.txType = types.LegacyTxType
			tx.blobGasFeeCap = twoTo256
		},
		expected: ErrBlobGasFeeCapTooHigh,
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			valid := makeValidFakeTx()
			require.NoError(t, validateValueRanges(valid))
			test.mod(valid)
			err := validateValueRanges(valid)
			if test.expected == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, test.expected)
			}
		})
	}

}

type fakeTxValidationTarget struct {
	txType        uint8
	nonce         uint64
	value         *big.Int
	gasPrice      *big.Int
	gasTipCap     *big.Int
	gasFeeCap     *big.Int
	blobGasFeeCap *big.Int
	cost          *big.Int
	authList      []types.SetCodeAuthorization
}

func makeValidFakeTx() *fakeTxValidationTarget {
	return &fakeTxValidationTarget{
		txType:    types.DynamicFeeTxType,
		nonce:     0,
		value:     big.NewInt(0),
		gasPrice:  big.NewInt(0),
		gasTipCap: big.NewInt(0),
		gasFeeCap: big.NewInt(0),
		cost:      big.NewInt(0),
		authList:  nil,
	}
}

func (f *fakeTxValidationTarget) Type() uint8 {
	return f.txType
}

func (f *fakeTxValidationTarget) Nonce() uint64 {
	return f.nonce
}

func (f *fakeTxValidationTarget) Value() *big.Int {
	return f.value
}

func (f *fakeTxValidationTarget) GasPrice() *big.Int {
	return f.gasPrice
}

func (f *fakeTxValidationTarget) GasTipCap() *big.Int {
	return f.gasTipCap
}

func (f *fakeTxValidationTarget) GasFeeCap() *big.Int {
	return f.gasFeeCap
}

func (f *fakeTxValidationTarget) BlobGasFeeCap() *big.Int {
	return f.blobGasFeeCap
}

func (f *fakeTxValidationTarget) Cost() *big.Int {
	return f.cost
}

func (f *fakeTxValidationTarget) SetCodeAuthorizations() []types.SetCodeAuthorization {
	return f.authList
}

////////////////////////////////////////////////////////////////////////////////
// Network Validation

func TestValidateTxForNetwork_BeforeEip2718_RejectsNonLegacyTransactions(t *testing.T) {

	tests := []types.TxData{
		&types.AccessListTx{},
		&types.DynamicFeeTx{},
		&types.BlobTx{},
		&types.SetCodeTx{
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {

			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			signer := NewMockSigner(ctrl)

			rules := NetworkRules{eip2718: false}
			err := ValidateTxForNetwork(types.NewTx(tx), rules, chain, signer)
			require.ErrorIs(t, ErrTxTypeNotSupported, err)
		})
	}
}

func TestValidateTxForNetwork_RejectsTxBasedOnTypeAndActiveRevision(t *testing.T) {

	tests := map[string]struct {
		tx    types.TxData
		rules NetworkRules
	}{
		"reject access list tx before eip2718": {
			tx:    &types.AccessListTx{},
			rules: NetworkRules{eip2718: false},
		},
		"reject dynamic fee tx before eip1559": {
			tx:    &types.DynamicFeeTx{},
			rules: NetworkRules{eip2718: true, eip1559: false},
		},
		"reject blob tx before eip4844": {
			tx:    &types.BlobTx{},
			rules: NetworkRules{eip2718: true, eip1559: true, eip4844: false},
		},
		"reject setCode tx before eip7702": {
			tx:    &types.SetCodeTx{AuthList: []types.SetCodeAuthorization{{}}},
			rules: NetworkRules{eip2718: true, eip1559: true, eip4844: false, eip7702: false},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			signer := NewMockSigner(ctrl)

			err := ValidateTxForNetwork(types.NewTx(test.tx), test.rules, chain, signer)
			require.ErrorIs(t, ErrTxTypeNotSupported, err)
		})
	}
}

func TestValidateTxForNetwork_Blobs_RejectsTxWith(t *testing.T) {
	//  only Blob Transactions with empty blob hash and no sidecar are accepted in sonic.

	t.Run("blob tx with non-empty blob hashes", func(t *testing.T) {
		tx := types.NewTx(&types.BlobTx{
			BlobHashes: []common.Hash{{0x01}},
		})

		rules := NetworkRules{eip2718: true, eip1559: true, eip4844: true}
		err := ValidateTxForNetwork(tx, rules, nil, nil)
		require.ErrorIs(t, err, ErrNonEmptyBlobTx)
	})

	t.Run("blob tx with non-empty sidecar", func(t *testing.T) {

		tx := types.NewTx(&types.BlobTx{
			Sidecar: &types.BlobTxSidecar{Commitments: []kzg4844.Commitment{{0x01}}},
		})

		rules := NetworkRules{eip2718: true, eip1559: true, eip4844: true}
		err := ValidateTxForNetwork(tx, rules, nil, nil)
		require.ErrorIs(t, err, ErrNonEmptyBlobTx)
	})
}

func TestValidateTxForNetwork_Gas_RejectsTx_IntrinsicGasTooLow(t *testing.T) {

	// 0 gas is always lower than any required intrinsic gas
	test := []types.TxData{
		&types.LegacyTx{},
		&types.AccessListTx{},
		&types.DynamicFeeTx{},
		&types.BlobTx{},
		&types.SetCodeTx{
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range test {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			rules := NetworkRules{eip2718: true, eip1559: true, eip4844: true, eip7702: true}
			err := ValidateTxForNetwork(types.NewTx(tx), rules, nil, nil)
			require.ErrorIs(t, err, ErrIntrinsicGas)
		})
	}
}

func TestValidateTxForNetwork_Gas_RejectsTx_GasLowerThanFloorDataGas(t *testing.T) {

	someData := make([]byte, 1024)
	floorDataGas, err := core.FloorDataGas(params.Rules{}, common.Address{}, nil, nil, someData, nil)
	require.NoError(t, err)

	// 0 gas is always lower than any required intrinsic gas
	test := []types.TxData{
		&types.LegacyTx{
			Data: someData,
			Gas:  floorDataGas - 1,
			To:   &common.Address{42}, // not a contract creation
		},
		&types.AccessListTx{
			Data: someData,
			Gas:  floorDataGas - 1,
			To:   &common.Address{42}, // not a contract creation
		},
		&types.DynamicFeeTx{
			Data: someData,
			Gas:  floorDataGas - 1,
			To:   &common.Address{42}, // not a contract creation
		},
		&types.BlobTx{
			Data: someData,
			Gas:  floorDataGas - 1,
		},
		&types.SetCodeTx{
			Data: someData,
			Gas:  floorDataGas - 1,
		},
	}

	for _, tx := range test {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			rules := NetworkRules{eip2718: true, eip1559: true, eip4844: true, eip7702: true, eip7623: true}
			err := ValidateTxForNetwork(types.NewTx(tx), rules, nil, nil)
			require.ErrorIs(t, err, ErrFloorDataGas)

			// check that the error is not happening with eip7623 disabled
			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil)

			rules.eip7623 = false
			err = ValidateTxForNetwork(types.NewTx(tx), rules, nil, signer)
			require.NoError(t, err)

		})
	}
}

func TestValidateTxForNetwork_Gas_RequiredGasDependsOnActiveRevisions(t *testing.T) {
	const nonZeroBytes, zeroBytes, words = 1000, 24, 32
	data := append(bytes.Repeat([]byte{1}, nonZeroBytes), make([]byte, zeroBytes)...)
	accessList := types.AccessList{{StorageKeys: []common.Hash{{}}}}

	for _, istanbul := range []bool{false, true} {
		for _, shanghai := range []bool{false, true} {
			for _, eip7623 := range []bool{false, true} {
				for _, create := range []bool{false, true} {
					name := fmt.Sprintf("istanbul=%t/shanghai=%t/eip7623=%t/create=%t", istanbul, shanghai, eip7623, create)
					t.Run(name, func(t *testing.T) {
						intrinsic := params.TxGas
						if create {
							intrinsic = params.TxGasContractCreation
						}
						nonZeroGas := params.TxDataNonZeroGasFrontier
						if istanbul {
							nonZeroGas = params.TxDataNonZeroGasEIP2028
						}
						intrinsic += nonZeroBytes*nonZeroGas + zeroBytes*params.TxDataZeroGas
						intrinsic += params.TxAccessListAddressGas + params.TxAccessListStorageKeyGas
						if create && shanghai {
							intrinsic += words * params.InitCodeWordGas
						}
						required, wantErr := intrinsic, ErrIntrinsicGas
						floor := params.TxGas + (nonZeroBytes*params.TxTokenPerNonZeroByte+zeroBytes)*params.TxCostFloorPerToken
						if eip7623 && floor > intrinsic {
							required, wantErr = floor, ErrFloorDataGas
						}

						var to *common.Address
						if !create {
							to = &common.Address{42}
						}
						tx := func(gas uint64) *types.Transaction {
							return types.NewTx(&types.AccessListTx{To: to, Gas: gas, Data: data, AccessList: accessList})
						}
						rules := NetworkRules{eip2718: true, istanbul: istanbul, shanghai: shanghai, eip7623: eip7623}
						signer := NewMockSigner(gomock.NewController(t))
						signer.EXPECT().Sender(gomock.Any()).Return(common.Address{1}, nil)

						require.NoError(t, ValidateTxForNetwork(tx(required), rules, nil, signer))
						require.ErrorIs(t, ValidateTxForNetwork(tx(required-1), rules, nil, signer), wantErr)
					})
				}
			}
		}
	}
}

func TestValidateTxForNetwork_GasLimitIsCheckedAfterOsaka(t *testing.T) {

	gasLimit := uint64(30_000_000)

	test := []types.TxData{
		&types.LegacyTx{
			To:  &common.Address{42}, // not a contract creation
			Gas: gasLimit + 1,
		},
		&types.AccessListTx{
			To:  &common.Address{42}, // not a contract creation
			Gas: gasLimit + 1,
		},
		&types.DynamicFeeTx{
			To:  &common.Address{42}, // not a contract creation
			Gas: gasLimit + 1,
		},
		&types.BlobTx{
			Gas: gasLimit + 1,
		},
		&types.SetCodeTx{
			Gas: gasLimit + 1,
		},
	}

	for _, tx := range test {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentMaxGasLimit().Return(gasLimit).AnyTimes()
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()

			rules := NetworkRules{
				eip2718: true,
				eip1559: true,
				eip4844: true,
				eip7702: true,
				eip7623: true,
				osaka:   true,
			}
			err := ValidateTxForNetwork(types.NewTx(tx), rules, chain, signer)
			require.ErrorIs(t, err, ErrGasLimitTooHigh)

			// check that the error is not reported with osaka disabled
			rules.osaka = false
			err = ValidateTxForNetwork(types.NewTx(tx), rules, chain, signer)
			require.NoError(t, err)
		})
	}
}

func TestValidateTxForNetwork_InitCodeTooLarge_ReturnsError(t *testing.T) {

	data := make([]byte, params.MaxInitCodeSize+1)
	gas, err := core.IntrinsicGas(data, nil, nil, common.Address{}, nil, nil,
		params.Rules{IsHomestead: true, IsIstanbul: true, IsShanghai: true})
	require.NoError(t, err)

	tests := []types.TxData{
		&types.LegacyTx{
			To:   nil, // contract creation
			Gas:  gas,
			Data: data,
		},
		&types.AccessListTx{
			To:   nil, // contract creation
			Gas:  gas,
			Data: data,
		},
		&types.DynamicFeeTx{
			To:   nil, // contract creation
			Gas:  gas,
			Data: data,
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()

			rules := NetworkRules{
				istanbul: true,
				shanghai: true,
				eip2718:  true,
				eip1559:  true,
				eip4844:  true,
			}

			err := ValidateTxForNetwork(types.NewTx(tx), rules, chain, signer)
			require.ErrorIs(t, err, ErrMaxInitCodeSizeExceeded)

			// check that the error is not happening with shanghai disabled
			rules.shanghai = false
			err = ValidateTxForNetwork(types.NewTx(tx), rules, chain, signer)
			require.NoError(t, err)
		})
	}
}

func TestValidateTxForNetwork_Signer_RejectsTxWithInvalidSigner(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{
			To:  &common.Address{42}, // not a contract creation
			Gas: 21000,
		},
		&types.AccessListTx{
			To:  &common.Address{42}, // not a contract creation
			Gas: 21000,
		},
		&types.DynamicFeeTx{
			To:  &common.Address{42}, // not a contract creation
			Gas: 21000,
		},
		&types.BlobTx{
			Gas: 21000,
		},
		&types.SetCodeTx{
			Gas:      50_000,
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, fmt.Errorf("some error"))

			rules := NetworkRules{
				istanbul: true,
				shanghai: true,
				eip2718:  true,
				eip1559:  true,
				eip4844:  true,
				eip7702:  true,
			}

			err := ValidateTxForNetwork(types.NewTx(tx), rules, chain, signer)
			require.ErrorIs(t, err, ErrInvalidSender)

		})
	}
}

func TestValidateTxForNetwork_AcceptsTransactions(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{
			To:  &common.Address{42}, // not a contract creation
			Gas: 21000,
		},
		&types.AccessListTx{
			To:  &common.Address{42}, // not a contract creation
			Gas: 21000,
		},
		&types.DynamicFeeTx{
			To:  &common.Address{42}, // not a contract creation
			Gas: 21000,
		},
		&types.BlobTx{
			Gas: 21000,
		},
		&types.SetCodeTx{
			Gas:      50_000,
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {

			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil)

			rules := NetworkRules{
				istanbul: true,
				shanghai: true,
				eip2718:  true,
				eip1559:  true,
				eip4844:  true,
				eip7702:  true,
			}

			err := ValidateTxForNetwork(types.NewTx(tx), rules, chain, signer)
			require.NoError(t, err)
		})
	}
}

func TestValidateTxForNetwork_CustomSonicCodeSizeLimitIsEnforced(t *testing.T) {
	tests := map[string]struct {
		customSize   bool
		initCodeSize uint64
		errorMessage string
	}{
		"Allegro below limit": {
			customSize:   false,
			initCodeSize: params.MaxInitCodeSize,
		},
		"Allegro above limit": {
			customSize:   false,
			initCodeSize: params.MaxInitCodeSize + 1,
			errorMessage: "max initcode size exceeded: code size 49153, limit 49152",
		},
		"Brio below limit": {
			customSize:   true,
			initCodeSize: opera.SonicBrioMaxInitCodeSize,
		},
		"Brio above limit": {
			customSize:   true,
			initCodeSize: opera.SonicBrioMaxInitCodeSize + 1,
			errorMessage: "max initcode size exceeded: code size 98305, limit 98304",
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()
			rules := NetworkRules{
				eip2718:  true,
				eip1559:  true,
				eip4844:  true,
				eip7702:  true,
				shanghai: true,
				brio:     test.customSize,
			}

			data := make([]byte, test.initCodeSize)
			gas, err := core.IntrinsicGas(data, nil, nil, common.Address{}, nil, nil,
				params.Rules{IsHomestead: true, IsIstanbul: true, IsShanghai: true})
			require.NoError(t, err)

			chain.EXPECT().CurrentMaxGasLimit().Return(gas).AnyTimes()

			tx := &types.LegacyTx{
				To:   nil, // contract creation
				Gas:  gas,
				Data: data,
			}

			err = ValidateTxForNetwork(types.NewTx(tx), rules, chain, signer)
			if test.errorMessage == "" {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrMaxInitCodeSizeExceeded)
				require.Contains(t, err.Error(), test.errorMessage)
			}
		})
	}
}

////////////////////////////////////////////////////////////////////////////////
// Block Inclusion Rules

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
			require.NoError(t, IsPermissible(tx, &rules, signer))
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
				require.NoError(t, IsPermissible(tx, &rules, nil))
			} else {
				require.ErrorContains(t,
					IsPermissible(tx, &rules, nil),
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

	issue := ValidateTxStatic(invalidTx)
	require.Error(t, issue)

	// Before Brio, static checks are ignored for permissibility.
	rules := opera.Rules{Upgrades: opera.Upgrades{Brio: false}}
	require.NoError(t, IsPermissible(invalidTx, &rules, nil))

	// With Brio, transactions failing static checks are not permissible.
	rules = opera.Rules{Upgrades: opera.Upgrades{Brio: true}}
	require.ErrorIs(t, IsPermissible(invalidTx, &rules, nil), issue)
}

func TestIsPermissible_WithBrio_DetectsInvalidTransactionsInBundles(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	invalidInnerTx := types.NewTx(&types.DynamicFeeTx{
		GasFeeCap: new(big.Int).Lsh(big.NewInt(1), 256), // Invalid fee cap
	})
	issue := ValidateTxStatic(invalidInnerTx)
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
			got := IsPermissible(tx, &rules, signer)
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
	require.NoError(IsPermissible(tx, &rules, nil))

	// With Brio, this transaction should not be permissible.
	rules.Upgrades.Brio = true
	require.ErrorContains(IsPermissible(tx, &rules, nil), "bundle-only transactions are not supported")
}

func TestIsPermissible_WithBrio_BundlesDisabled_RejectsBundleEnvelopes(t *testing.T) {
	require := require.New(t)
	signer := types.LatestSignerForChainID(big.NewInt(1))
	tx := bundle.AllOf().Build()

	require.True(bundle.IsEnvelope(tx))

	// Before Brio, envelopes are accepted, but not interpreted as such.
	rules := opera.Rules{Upgrades: opera.Upgrades{Brio: false}}
	require.NoError(IsPermissible(tx, &rules, signer))

	// With Brio, envelopes are rejected if bundles are disabled.
	rules.Upgrades.Brio = true
	rules.Upgrades.TransactionBundles = false
	require.ErrorContains(IsPermissible(tx, &rules, signer), "bundle transactions are disabled")

	// If bundles are enabled, envelopes should be accepted.
	rules.Upgrades.TransactionBundles = true
	require.NoError(IsPermissible(tx, &rules, signer))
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
	require.NoError(IsPermissible(tx, &rules, nil))

	// With Brio, and bundles disabled, this is rejected for being an envelope.
	rules.Upgrades.Brio = true
	rules.Upgrades.TransactionBundles = false
	require.ErrorContains(IsPermissible(tx, &rules, nil), "bundle transactions are disabled")

	// With Brio and bundles enabled, this should be rejected as it's an invalid envelope.
	rules.Upgrades.Brio = true
	rules.Upgrades.TransactionBundles = true
	require.ErrorContains(IsPermissible(tx, &rules, nil), "invalid bundle envelope")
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
	issue := IsPermissible(txs[0], &rules, signer)
	require.Error(issue)

	// Thus, the bundle should be rejected.
	got := IsPermissible(tx, &rules, signer)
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
	issue := IsPermissible(txs[0], &rules, signer)
	require.Error(issue)

	// Thus, the bundle should be rejected.
	got := IsPermissible(outer, &rules, signer)
	require.ErrorContains(got, "bundle contains non-permissible transaction")
	require.ErrorContains(got, issue.Error())
}

func TestIsPermissible_NestedBundles_AcceptsSameNestingDepthAsValidateEnvelope(t *testing.T) {
	signer := types.LatestSignerForChainID(big.NewInt(1))
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	rules := opera.Rules{Upgrades: opera.Upgrades{
		Allegro:            true,
		Brio:               true,
		TransactionBundles: true,
	}}

	envelope := bundle.NewBuilder().
		With(bundle.Step(key, &types.AccessListTx{})).
		WithSigner(signer).
		Build()

	for depth := range 20 {
		t.Run(fmt.Sprintf("depth=%d", depth), func(t *testing.T) {
			_, _, validationIssue := bundle.ValidateEnvelope(signer, envelope)
			issue := IsPermissible(envelope, &rules, signer)
			if depth <= bundle.MaxBundleNestingDepth {
				require.NoError(t, validationIssue)
				require.NoError(t, issue)
			} else {
				require.ErrorContains(t, validationIssue, "exceeds maximum nesting depth of bundles")
				require.ErrorContains(t, issue, "exceeds maximum nesting depth of bundles")
			}
		})
		envelope = bundle.NewBuilder().
			With(bundle.Step(key, envelope)).
			WithSigner(signer).
			Build()
	}
}

func TestIsPermissible_TooDeeplyNestedEnvelope_IsRejectedWithoutBeingOpened(t *testing.T) {
	signer := types.LatestSignerForChainID(big.NewInt(1))
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	rules := opera.Rules{Upgrades: opera.Upgrades{
		Allegro:            true,
		Brio:               true,
		TransactionBundles: true,
	}}

	// Opening the innermost envelope would fail with a decoding error.
	envelope := types.NewTx(&types.AccessListTx{
		To:   &bundle.BundleProcessor,
		Data: []byte("not a valid encoding"),
	})
	for range bundle.MaxBundleNestingDepth + 1 {
		envelope = bundle.NewBuilder().
			With(bundle.Step(key, envelope)).
			WithSigner(signer).
			Build()
	}

	issue := IsPermissible(envelope, &rules, signer)
	require.ErrorContains(t, issue, "exceeds maximum nesting depth of bundles")
	require.NotContains(t, issue.Error(), "invalid bundle envelope")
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
			err := IsPermissible(test.transaction, &rules, nil)
			require.ErrorContains(t, err, test.issue)
		})
	}
}

////////////////////////////////////////////////////////////////////////////////
// Block Validation

func TestValidateTxForBlock_MaxGas_RejectsTxWithGasOverMaxGas(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{
			To:       &common.Address{42}, // not a contract creation
			Gas:      100_000,
			GasPrice: big.NewInt(1),
		},
		&types.AccessListTx{
			To:       &common.Address{42}, // not a contract creation
			Gas:      100_000,
			GasPrice: big.NewInt(1),
		},
		&types.DynamicFeeTx{
			To:        &common.Address{42}, // not a contract creation
			Gas:       100_000,
			GasFeeCap: big.NewInt(1),
		},
		&types.BlobTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(1),
		},
		&types.SetCodeTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(1),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentMaxGasLimit().Return(uint64(99_999))
			chain.EXPECT().CurrentBaseFee().Return(big.NewInt(1)).AnyTimes()

			err := ValidateTxForBlock(types.NewTx(tx), NetworkRules{}, chain)
			require.ErrorIs(t, err, ErrGasLimit)
		})
	}
}

func TestValidateTxForBlock_BaseFee_RejectsTxWithGasPriceLowerThanBaseFee(t *testing.T) {
	tests := []types.TxData{
		&types.LegacyTx{
			To:       &common.Address{42}, // not a contract creation
			Gas:      100_000,
			GasPrice: big.NewInt(1),
		},
		&types.AccessListTx{
			To:       &common.Address{42}, // not a contract creation
			Gas:      100_000,
			GasPrice: big.NewInt(1),
		},
		&types.DynamicFeeTx{
			To:        &common.Address{42}, // not a contract creation
			Gas:       100_000,
			GasFeeCap: big.NewInt(1),
		},
		&types.BlobTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(1),
		},
		&types.SetCodeTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(1),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentBaseFee().Return(big.NewInt(2))

			err := ValidateTxForBlock(types.NewTx(tx), NetworkRules{}, chain)
			require.ErrorIs(t, err, ErrUnderpriced)
		})
	}
}

func TestValidateTxForBlock_IgnoresFeeCheck_ForSubsidies_WithFeatureFlag(t *testing.T) {
	ctrl := gomock.NewController(t)
	chain := NewMockStateReader(ctrl)
	chain.EXPECT().CurrentMaxGasLimit().Return(uint64(100_000))

	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	signer := types.LatestSignerForChainID(big.NewInt(1))

	rules := NetworkRules{
		gasSubsidies: true,
	}

	err = ValidateTxForBlock(
		types.MustSignNewTx(key, signer,
			&types.LegacyTx{
				To:       &common.Address{42}, // not a contract creation
				Gas:      100_000,
				GasPrice: big.NewInt(0), // sponsorship request
			}),
		rules, chain)
	require.NoError(t, err)
}

func TestValidateTxForBlock_IgnoresFeeCheck_ForBundles_WithBrio(t *testing.T) {
	ctrl := gomock.NewController(t)
	chain := NewMockStateReader(ctrl)
	chain.EXPECT().CurrentMaxGasLimit().Return(uint64(100_000))

	rules := NetworkRules{
		brio: true,
	}

	envelope := bundle.NewBuilder().Build()
	err := ValidateTxForBlock(envelope, rules, chain)
	require.NoError(t, err)
}

func TestValidateTxForBlock_AcceptsTransactions(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{
			To:       &common.Address{42}, // not a contract creation
			Gas:      100_000,
			GasPrice: big.NewInt(1),
		},
		&types.AccessListTx{
			To:       &common.Address{42}, // not a contract creation
			Gas:      100_000,
			GasPrice: big.NewInt(1),
		},
		&types.DynamicFeeTx{
			To:        &common.Address{42}, // not a contract creation
			Gas:       100_000,
			GasFeeCap: big.NewInt(1),
		},
		&types.BlobTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(1),
		},
		&types.SetCodeTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(1),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentMaxGasLimit().Return(uint64(100_000))
			chain.EXPECT().CurrentBaseFee().Return(big.NewInt(1))

			err := ValidateTxForBlock(types.NewTx(tx), NetworkRules{}, chain)
			require.NoError(t, err)
		})
	}
}

////////////////////////////////////////////////////////////////////////////////
// State Validation

func TestValidateTxForState_Signer_RejectsTxWithInvalidSigner(t *testing.T) {

	test := []types.TxData{
		&types.LegacyTx{},
		&types.AccessListTx{},
		&types.DynamicFeeTx{},
		&types.BlobTx{},
		&types.SetCodeTx{
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range test {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			signer := NewMockSigner(gomock.NewController(t))
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, fmt.Errorf("some error"))
			err := ValidateTxForState(types.NewTx(tx), nil, signer)
			require.ErrorIs(t, err, ErrInvalidSender)
		})
	}
}

func TestValidateTxForState_Nonce_RejectsTxWithOlderNonce(t *testing.T) {
	tests := []types.TxData{
		&types.LegacyTx{},
		&types.AccessListTx{},
		&types.DynamicFeeTx{},
		&types.BlobTx{},
		&types.SetCodeTx{
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}
	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			state := state.NewMockStateDB(ctrl)
			state.EXPECT().GetNonce(gomock.Any()).Return(uint64(1))
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil)

			err := ValidateTxForState(types.NewTx(tx), state, signer)
			require.ErrorIs(t, err, ErrNonceTooLow)
		})
	}
}

func TestValidateTxForState_Balance_RejectsTxWhenInsufficientBalance(t *testing.T) {
	tests := []types.TxData{
		&types.LegacyTx{
			Gas:      100,
			GasPrice: big.NewInt(1),
		},
		&types.AccessListTx{
			Gas:      100,
			GasPrice: big.NewInt(1),
		},
		&types.DynamicFeeTx{
			Gas:       100,
			GasFeeCap: big.NewInt(1),
		},
		&types.BlobTx{
			Gas:       100,
			GasFeeCap: uint256.NewInt(1),
		},
		&types.SetCodeTx{
			Gas:       100,
			GasFeeCap: uint256.NewInt(1),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}
	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			state := state.NewMockStateDB(ctrl)
			state.EXPECT().GetNonce(gomock.Any()).Return(uint64(0))
			state.EXPECT().GetBalance(gomock.Any()).Return(uint256.NewInt(99))
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil)

			err := ValidateTxForState(types.NewTx(tx), state, signer)
			require.ErrorIs(t, err, ErrInsufficientFunds)
		})
	}
}

func TestValidateTxForState_HasNonDelegationCode_RejectsWithInvalidSender(t *testing.T) {
	tests := []types.TxData{
		&types.LegacyTx{
			Gas:      100,
			GasPrice: big.NewInt(1),
		},
		&types.AccessListTx{
			Gas:      100,
			GasPrice: big.NewInt(1),
		},
		&types.DynamicFeeTx{
			Gas:       100,
			GasFeeCap: big.NewInt(1),
		},
		&types.BlobTx{
			Gas:       100,
			GasFeeCap: uint256.NewInt(1),
		},
		&types.SetCodeTx{
			Gas:       100,
			GasFeeCap: uint256.NewInt(1),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	codeCases := map[string]struct {
		code    []byte
		success bool
	}{
		"empty code": {
			code:    []byte{},
			success: true,
		},
		"delegation code": {
			code:    append(types.DelegationPrefix, make([]byte, 20)...),
			success: true,
		},
		"some other code": {
			code:    []byte("other code"),
			success: false,
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			for name, cc := range codeCases {
				t.Run(name, func(t *testing.T) {

					senderAddress := common.Address{42}

					ctrl := gomock.NewController(t)
					state := state.NewMockStateDB(ctrl)
					state.EXPECT().GetNonce(gomock.Any()).Return(uint64(0))
					state.EXPECT().GetBalance(gomock.Any()).Return(uint256.NewInt(101))
					signer := NewMockSigner(ctrl)
					signer.EXPECT().Sender(gomock.Any()).Return(senderAddress, nil)

					state.EXPECT().GetCode(senderAddress).Return(cc.code)

					err := ValidateTxForState(types.NewTx(tx), state, signer)
					if cc.success {
						require.NoError(t, err)
					} else {
						require.ErrorIs(t, err, ErrSenderNoEOA)
					}
				})
			}
		})
	}
}

func TestValidateTxForState_AcceptsTransactions(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{
			Gas:      100,
			GasPrice: big.NewInt(1),
		},
		&types.AccessListTx{
			Gas:      100,
			GasPrice: big.NewInt(1),
		},
		&types.DynamicFeeTx{
			Gas:       100,
			GasFeeCap: big.NewInt(1),
		},
		&types.BlobTx{
			Gas:       100,
			GasFeeCap: uint256.NewInt(1),
		},
		&types.SetCodeTx{
			Gas:       100,
			GasFeeCap: uint256.NewInt(1),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}
	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			state := state.NewMockStateDB(ctrl)
			state.EXPECT().GetNonce(gomock.Any()).Return(uint64(0))
			state.EXPECT().GetBalance(gomock.Any()).Return(uint256.NewInt(100))
			state.EXPECT().GetCode(gomock.Any()).Return(nil)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil)

			err := ValidateTxForState(types.NewTx(tx), state, signer)
			require.NoError(t, err)
		})
	}
}

////////////////////////////////////////////////////////////////////////////////
// TxPool Policies Validation

func TestValidateTxForPool_Data_RejectsTxWithOversizedData(t *testing.T) {
	data := make([]byte, txMaxSize+1)
	tests := []types.TxData{
		&types.LegacyTx{
			Data: data,
		},
		&types.AccessListTx{
			Data: data,
		},
		&types.DynamicFeeTx{
			Data: data,
		},
		&types.BlobTx{
			Data: data,
		},
		&types.SetCodeTx{
			Data:     data,
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			opts := poolOptions{}
			err := validateTxForPool(types.NewTx(tx), NetworkRules{}, opts, nil)
			require.ErrorIs(t, err, ErrOversizedData)
		})
	}
}

func TestValidateTxForPool_Signer_RejectsTxWithInvalidSigner(t *testing.T) {
	tests := []types.TxData{
		&types.LegacyTx{},
		&types.AccessListTx{},
		&types.DynamicFeeTx{},
		&types.BlobTx{},
		&types.SetCodeTx{
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			opts := poolOptions{}
			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, fmt.Errorf("some error"))
			err := validateTxForPool(types.NewTx(tx), NetworkRules{}, opts, signer)
			require.ErrorIs(t, err, ErrInvalidSender)
		})
	}
}

func TestValidateTxForPool_RejectsNonLocalTxWithTipLowerThanMinPool(t *testing.T) {
	tip := big.NewInt(1)
	tests := []types.TxData{
		&types.DynamicFeeTx{
			GasTipCap: tip,
		},
		&types.BlobTx{
			GasTipCap: uint256.MustFromBig(tip),
		},
		&types.SetCodeTx{
			GasTipCap: uint256.MustFromBig(tip),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			opts := poolOptions{
				minTip: new(big.Int).Add(tip, big.NewInt(1)),
				locals: newAccountSet(nil),
			}

			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil)

			err := validateTxForPool(types.NewTx(tx), NetworkRules{}, opts, signer)
			require.ErrorIs(t, err, ErrUnderpriced)
		})
	}

}

func TestValidateTxForPool_AcceptsNonLocalTxWithTipBiggerThanMin(t *testing.T) {

	tip := big.NewInt(2)
	tests := []types.TxData{
		&types.DynamicFeeTx{
			GasTipCap: tip,
		},
		&types.BlobTx{
			GasTipCap: uint256.MustFromBig(tip),
		},
		&types.SetCodeTx{
			GasTipCap: uint256.MustFromBig(tip),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			opts := poolOptions{
				minTip: big.NewInt(1),
				locals: newAccountSet(nil),
			}

			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil)

			err := validateTxForPool(types.NewTx(tx), NetworkRules{}, opts, signer)
			require.NoError(t, err)
		})
	}
}

func TestValidateTxForPool_IgnoresBundleAndSponsoredTx_ForTipChecks(t *testing.T) {
	signer := types.LatestSignerForChainID(params.TestChainConfig.ChainID)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	tests := map[string]struct {
		tx            *types.Transaction
		expectedError error
	}{
		"too low tip tx": {
			tx: types.MustSignNewTx(key, signer, &types.DynamicFeeTx{
				GasTipCap: big.NewInt(1),
			}),
			expectedError: ErrUnderpriced,
		},
		"sponsored tx": {
			tx: types.MustSignNewTx(key, signer, &types.DynamicFeeTx{
				To: &common.Address{42}, // not a contract creation
			})},
		"bundle envelope": {
			tx: bundle.NewBuilder().
				AllOf(bundle.Step(key, &types.DynamicFeeTx{})).
				Build(),
		},
		"priced bundle envelope": {
			tx: bundle.NewBuilder().
				SetEnvelopeGasPrice(big.NewInt(1)). // not a sponsorship request as it has a gas price; keep it below minTip to exercise the bundle exemption
				AllOf(bundle.Step(key, &types.DynamicFeeTx{})).
				Build(),
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			if test.expectedError == nil {
				// sanity check to make sure that inputs are adequate for the test
				require.True(t, subsidies.IsSponsorshipRequest(test.tx) || bundle.IsEnvelope(test.tx))
			}

			opts := poolOptions{
				minTip: big.NewInt(10),
				locals: newAccountSet(nil),
			}

			rules := NetworkRules{
				brio:               true,
				gasSubsidies:       true,
				transactionBundles: true,
			}
			err := validateTxForPool(test.tx, rules, opts, signer)
			if test.expectedError != nil {
				require.ErrorIs(t, err, test.expectedError)
			} else {
				require.NoError(t, err)
			}
		})
	}

}

////////////////////////////////////////////////////////////////////////////////
// ValidateTx

func TestValidateTx_RejectsTx_whenNetworkValidationFails(t *testing.T) {
	tests := []types.TxData{
		&types.LegacyTx{},
		&types.AccessListTx{},
		&types.DynamicFeeTx{},
		&types.BlobTx{},
		&types.SetCodeTx{
			AuthList: []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			opts := poolOptions{}

			rules := NetworkRules{}

			err := validateTx(types.NewTx(tx), opts, rules, nil, nil, nil, nil, nil, nil)
			require.Error(t, err)
		})
	}
}

func TestValidateTx_RejectsTx_WhenStaticValidationFails(t *testing.T) {
	tests := []types.TxData{
		&types.LegacyTx{
			Gas:      100_000,
			GasPrice: big.NewInt(-1), // invalid as it has negative gas price
		},
		&types.AccessListTx{
			Gas:      100_000,
			GasPrice: big.NewInt(-1), // invalid as it has negative gas price
		},
		&types.DynamicFeeTx{
			Gas:       100_000,
			GasFeeCap: big.NewInt(-1), // invalid as it has negative gas price
		},
		&types.BlobTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(1),
			GasTipCap: uint256.NewInt(2), // invalid as tip is above fee cap
		},
		&types.SetCodeTx{
			Gas: 100_000,
			// invalid as it has empty auth list
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			opts := poolOptions{}

			rules := NetworkRules{
				eip2718: true,
				eip1559: true,
				eip4844: true,
				eip7702: true,
			}
			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()

			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentBaseFee().Return(big.NewInt(5)).AnyTimes()
			state := state.NewMockStateDB(ctrl)

			err := validateTx(
				types.NewTx(tx),
				opts,
				rules,
				chain,
				state,
				expectNoSubsidies(t),
				expectNoBundleTransaction(ctrl),
				nil,
				signer)
			require.Error(t, err)
		})
	}
}

func TestValidateTx_RejectsTx_WhenBlockValidationFails(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{
			Gas:      100_000,
			GasPrice: big.NewInt(10),
		},
		&types.AccessListTx{
			Gas:      100_000,
			GasPrice: big.NewInt(10),
		},
		&types.DynamicFeeTx{
			Gas:       100_000,
			GasFeeCap: big.NewInt(10),
		},
		&types.BlobTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(10),
		},
		&types.SetCodeTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(10),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			opts := poolOptions{}

			rules := NetworkRules{
				eip2718: true,
				eip1559: true,
				eip4844: true,
				eip7702: true,
			}
			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()

			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentBaseFee().Return(big.NewInt(5)).AnyTimes()
			chain.EXPECT().CurrentMaxGasLimit().Return(uint64(50_000)).AnyTimes() // lower than tx gas
			state := state.NewMockStateDB(ctrl)

			err := validateTx(
				types.NewTx(tx),
				opts,
				rules,
				chain,
				state,
				expectNoSubsidies(t),
				expectNoBundleTransaction(ctrl),
				nil,
				signer,
			)
			require.Error(t, err)
		})
	}
}

func TestValidateTx_RejectsTx_WhenPoolValidationFails(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{
			Gas:      100_000,
			GasPrice: big.NewInt(10),
		},
		&types.AccessListTx{
			Gas:      100_000,
			GasPrice: big.NewInt(10),
		},
		&types.DynamicFeeTx{
			Gas:       100_000,
			GasFeeCap: big.NewInt(10),
		},
		&types.BlobTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(10),
		},
		&types.SetCodeTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(10),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {

			rules := NetworkRules{
				eip2718: true,
				eip1559: true,
				eip4844: true,
				eip7702: true,
			}
			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()
			signer.EXPECT().Equal(gomock.Any()).Return(false).AnyTimes()

			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentBaseFee().Return(big.NewInt(5)).AnyTimes()
			chain.EXPECT().CurrentMaxGasLimit().Return(uint64(100_000)).AnyTimes()
			state := state.NewMockStateDB(ctrl)

			opts := poolOptions{
				minTip: big.NewInt(20), // transactions are tipping 0, so this will fail
				locals: newAccountSet(signer),
			}

			err := validateTx(
				types.NewTx(tx),
				opts,
				rules,
				chain,
				state,
				expectNoSubsidies(t),
				expectNoBundleTransaction(ctrl),
				nil,
				signer)
			require.Error(t, err)
		})
	}
}

func TestValidateTx_RejectsTx_WhenStateValidationFails(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{
			Gas:      100_000,
			GasPrice: big.NewInt(10),
		},
		&types.AccessListTx{
			Gas:      100_000,
			GasPrice: big.NewInt(10),
		},
		&types.DynamicFeeTx{
			Gas:       100_000,
			GasFeeCap: big.NewInt(10),
		},
		&types.BlobTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(10),
		},
		&types.SetCodeTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(10),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {

			rules := NetworkRules{
				eip2718: true,
				eip1559: true,
				eip4844: true,
				eip7702: true,
			}
			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()
			signer.EXPECT().Equal(gomock.Any()).Return(false).AnyTimes()

			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentBaseFee().Return(big.NewInt(5)).AnyTimes()
			chain.EXPECT().CurrentMaxGasLimit().Return(uint64(100_000)).AnyTimes()
			state := state.NewMockStateDB(ctrl)
			state.EXPECT().GetNonce(gomock.Any()).Return(uint64(1)).AnyTimes() // higher than tx nonce 0

			opts := poolOptions{
				minTip:  big.NewInt(0),
				isLocal: true,
				locals:  newAccountSet(signer),
			}

			err := validateTx(
				types.NewTx(tx),
				opts,
				rules,
				chain,
				state,
				expectNoSubsidies(t),
				expectNoBundleTransaction(ctrl),
				nil,
				signer,
			)
			require.Error(t, err)
		})
	}
}

func TestValidateTx_RejectsTx_WhenBundleTransactionValidationFails(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	signer := NewMockSigner(ctrl)
	signer.EXPECT().Sender(gomock.Any()).AnyTimes()
	signer.EXPECT().Equal(gomock.Any()).AnyTimes()

	chain := NewMockStateReader(ctrl)
	chain.EXPECT().CurrentBaseFee().Return(big.NewInt(5)).AnyTimes()
	chain.EXPECT().CurrentMaxGasLimit().Return(uint64(100_000)).AnyTimes()

	state := state.NewMockStateDB(ctrl)
	state.EXPECT().GetNonce(gomock.Any()).Return(uint64(0)).AnyTimes()
	state.EXPECT().GetBalance(gomock.Any()).Return(uint256.NewInt(0)).AnyTimes()
	state.EXPECT().GetCode(gomock.Any()).Return(nil).AnyTimes()

	invalidBundle := types.NewTx(&types.LegacyTx{
		To:  &bundle.BundleProcessor,
		Gas: 100_000,
	})

	require.True(bundle.IsEnvelope(invalidBundle))
	require.ErrorIs(validateTx(
		invalidBundle,
		poolOptions{
			isLocal: true,
		},
		NetworkRules{
			brio:               true,
			transactionBundles: true,
		},
		chain,
		state,
		nil,
		nil,
		nil,
		signer,
	), ErrBundleTransactionInvalid)
}

func TestValidateTx_AcceptsZeroGasPriceTransactions_WhenSubsidiesAreEnabled(t *testing.T) {
	tests := []types.TxData{
		&types.LegacyTx{
			To:       &common.Address{42}, // not a contract creation
			Gas:      100_000,
			GasPrice: big.NewInt(0),
			V:        big.NewInt(27), // not an internal tx
		},
		&types.AccessListTx{
			To:       &common.Address{42}, // not a contract creation
			Gas:      50_000,
			GasPrice: big.NewInt(0),
			V:        big.NewInt(27), // not an internal tx
		},
		&types.DynamicFeeTx{
			To:        &common.Address{42}, // not a contract creation
			Gas:       50_000,
			GasFeeCap: big.NewInt(0),
			GasTipCap: big.NewInt(0),
			V:         big.NewInt(27), // not an internal tx
		},
		&types.BlobTx{
			Gas:       50_000,
			GasFeeCap: uint256.NewInt(0),
			GasTipCap: uint256.NewInt(0),
			V:         uint256.NewInt(27), // not an internal tx
		},
		&types.SetCodeTx{
			Gas:       50_000,
			GasFeeCap: uint256.NewInt(0),
			GasTipCap: uint256.NewInt(0),
			AuthList:  []types.SetCodeAuthorization{{}},
			V:         uint256.NewInt(27), // not an internal tx
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {
			rules := NetworkRules{
				eip2718:      true,
				eip1559:      true,
				eip4844:      true,
				eip7702:      true,
				gasSubsidies: true,
			}
			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()
			signer.EXPECT().Equal(gomock.Any()).Return(false).AnyTimes()

			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentBaseFee().Return(big.NewInt(5)).AnyTimes()
			chain.EXPECT().CurrentMaxGasLimit().Return(uint64(100_000)).AnyTimes()
			state := state.NewMockStateDB(ctrl)
			state.EXPECT().GetNonce(gomock.Any()).Return(uint64(0)).AnyTimes()
			state.EXPECT().GetBalance(gomock.Any()).Return(uint256.NewInt(0)).AnyTimes()
			state.EXPECT().GetCode(gomock.Any()).Return(nil)

			opts := poolOptions{
				minTip:  big.NewInt(0),
				isLocal: true,
				locals:  newAccountSet(signer),
			}

			err := validateTx(
				types.NewTx(tx),
				opts,
				rules,
				chain,
				state,
				acceptAnySponsorshipRequest,
				acceptAnyBundleTransaction(ctrl),
				nil,
				signer,
			)
			require.NoError(t, err)

			//Check that the same transaction is rejected when gas subsidies are disabled
			rules.gasSubsidies = false
			err = validateTx(
				types.NewTx(tx),
				opts,
				rules,
				chain,
				state,
				acceptAnySponsorshipRequest,
				acceptAnyBundleTransaction(ctrl),
				nil,
				signer,
			)
			require.Error(t, err)
		})
	}
}

func Test_validateSponsoredTransactions_RejectsSponsoredTransactions(t *testing.T) {

	tests := map[string]struct {
		subsidiesEnabled bool
		tx               types.TxData
		rejectSubsidy    bool
		expectedError    error
	}{
		"ignore non-sponsored tx when subsidies are disabled": {
			subsidiesEnabled: false,
			tx: &types.LegacyTx{
				// contract creation => never sponsored
				Gas:      100_000,
				GasPrice: big.NewInt(0),
				V:        big.NewInt(27), // not an internal tx
			},
		},
		"reject sponsored tx when subsidies are disabled": {
			subsidiesEnabled: false,
			tx: &types.LegacyTx{
				To:       &common.Address{42}, // not a contract creation
				Gas:      100_000,
				GasPrice: big.NewInt(0),
				V:        big.NewInt(27), // not an internal tx
			},
			expectedError: ErrSponsoredTransactionsDisabled,
		},
		"ignore tx when it is not a sponsor request": {
			subsidiesEnabled: true,
			tx: &types.LegacyTx{
				// contract creation => never sponsored
				Gas:      100_000,
				GasPrice: big.NewInt(0),
				V:        big.NewInt(27), // not an internal tx
			},
		},
		"reject tx when sponsorship is not approved": {
			subsidiesEnabled: true,
			tx: &types.LegacyTx{
				To:       &common.Address{42}, // not a contract creation
				Gas:      100_000,
				GasPrice: big.NewInt(0),
				V:        big.NewInt(27), // not an internal tx
			},
			rejectSubsidy: true,
			expectedError: ErrSponsorshipRejected,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			subsidiesChecker := func(*types.Transaction) bool {
				return !test.rejectSubsidy
			}

			netRules := NetworkRules{
				eip2718:      true,
				eip1559:      true,
				eip4844:      true,
				eip7702:      true,
				gasSubsidies: test.subsidiesEnabled,
			}

			err := validateSponsoredTransactions(types.NewTx(test.tx), netRules, subsidiesChecker)
			require.ErrorIs(t, err, test.expectedError)
		})
	}
}

func Test_validateSponsoredTransactions_TreatsBundleEnvelopesAsSponsoredBeforeBrioHardfork(t *testing.T) {

	callCount := 0
	subsidiesChecker := func(*types.Transaction) bool {
		callCount++
		return true
	}

	tx := types.NewTx(
		&types.LegacyTx{
			To: &bundle.BundleProcessor,
			V:  big.NewInt(27), // not an internal tx
		})
	rules := NetworkRules{
		brio:         false,
		gasSubsidies: true,
	}
	err := validateSponsoredTransactions(tx, rules, subsidiesChecker)
	require.NoError(t, err)
	require.Equal(t, 1, callCount)
}

func Test_validateSponsoredTransactions_IgnoresBundleEnvelopesAfterBrioHardfork(t *testing.T) {

	subsidiesChecker := func(*types.Transaction) bool {
		t.Fail() // this should not be called as bundle envelopes should be ignored after brio
		return false
	}

	tx := types.NewTx(
		&types.LegacyTx{
			To: &bundle.BundleProcessor,
			V:  big.NewInt(27), // not an internal tx
		})
	rules := NetworkRules{
		brio:         true,
		gasSubsidies: true,
	}
	err := validateSponsoredTransactions(tx, rules, subsidiesChecker)
	require.NoError(t, err)
}

func Test_validateBundleTransactions_AcceptNonBundleTransactions(t *testing.T) {
	tests := map[string]*types.Transaction{
		"legacy tx":      types.NewTx(&types.LegacyTx{}),
		"access list tx": types.NewTx(&types.AccessListTx{}),
		"dynamic fee tx": types.NewTx(&types.DynamicFeeTx{}),
		"blob tx":        types.NewTx(&types.BlobTx{}),
	}

	for name, tx := range tests {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			require.False(bundle.IsEnvelope(tx))
			require.NoError(validateBundleTransactions(tx, NetworkRules{}, nil, nil, nil, nil, nil))
		})
	}
}

func Test_validateBundleTransactions_RejectsBundleOnlyTxApprovingMultiplePlans(t *testing.T) {
	tx := types.NewTx(&types.AccessListTx{AccessList: types.AccessList{
		{Address: bundle.BundleOnly, StorageKeys: []common.Hash{{0x01}, {0x02}}},
	}})

	tests := map[string]struct {
		brio     bool
		rejected bool
	}{
		"before brio": {brio: false, rejected: false},
		"after brio":  {brio: true, rejected: true},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			err := validateBundleTransactions(tx, NetworkRules{brio: test.brio}, nil, nil, nil, nil, nil)
			if test.rejected {
				require.ErrorIs(t, err, ErrBundleTransactionInvalid)
				require.ErrorContains(t, err, "approves multiple execution plans")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func Test_validateBundleTransactions_RespectNetworkRules(t *testing.T) {
	signer := types.LatestSignerForChainID(big.NewInt(1))
	bundle := bundle.NewBuilder().Build()

	tests := map[string]struct {
		rules         NetworkRules
		expectedError error
	}{
		"bundle transactions disabled pre brio": {
			rules:         NetworkRules{},
			expectedError: nil,
		},
		"bundle transactions enabled pre brio": {
			rules:         NetworkRules{transactionBundles: true},
			expectedError: nil,
		},
		"bundle transactions disabled post brio": {
			rules:         NetworkRules{brio: true},
			expectedError: ErrBundleTransactionsDisabled,
		},
		"bundle transactions enabled post brio": {
			rules:         NetworkRules{brio: true, transactionBundles: true},
			expectedError: ErrBundleAlreadyProcessed,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)

			ctrl := gomock.NewController(t)
			state := state.NewMockStateDB(ctrl)
			state.EXPECT().HasBundleRecentlyBeenProcessed(gomock.Any()).Return(true).AnyTimes()

			err := validateBundleTransactions(bundle, test.rules, nil, nil, nil, state, signer)
			require.ErrorIs(err, test.expectedError)
		})
	}
}

func Test_validateBundleTransactions_ReturnsErrorWithMalformedEnvelope(t *testing.T) {
	malformedBundle := types.NewTx(&types.LegacyTx{
		To:  &bundle.BundleProcessor,
		Gas: 100_000,
	})

	require := require.New(t)
	require.True(bundle.IsEnvelope(malformedBundle))

	bundlesEnabled := NetworkRules{
		brio:               true,
		transactionBundles: true,
	}

	err := validateBundleTransactions(malformedBundle, bundlesEnabled, nil, nil, nil, nil, nil)
	require.ErrorIs(err, ErrBundleTransactionInvalid)
}

func Test_validateBundleTransactions_RejectsRecentlyProcessedBundles(t *testing.T) {

	ctrl := gomock.NewController(t)
	state := state.NewMockStateDB(ctrl)

	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	signer := types.LatestSignerForChainID(big.NewInt(1))
	envelope, plan := bundle.NewBuilder().
		AllOf(bundle.Step(key, &types.AccessListTx{})).
		BuildEnvelopeAndPlan()

	require := require.New(t)

	bundlesEnabled := NetworkRules{
		brio:               true,
		transactionBundles: true,
	}

	state.EXPECT().HasBundleRecentlyBeenProcessed(plan.Hash()).Return(true)

	err = validateBundleTransactions(envelope, bundlesEnabled, nil, nil, nil, state, signer)
	require.ErrorIs(err, ErrBundleAlreadyProcessed)
}

func Test_validateBundleTransactions_RejectsBundlesWithBareTransactionRoot(t *testing.T) {
	ctrl := gomock.NewController(t)
	state := state.NewMockStateDB(ctrl) // < no calls expected, rejected before

	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	signer := types.LatestSignerForChainID(big.NewInt(1))
	envelope := bundle.NewBuilder().
		With(bundle.Step(key, &types.AccessListTx{})).
		Build()

	bundlesEnabled := NetworkRules{
		brio:               true,
		transactionBundles: true,
	}

	err = validateBundleTransactions(envelope, bundlesEnabled, nil, nil, nil, state, signer)
	require.ErrorIs(t, err, ErrBundleTransactionInvalid)
	require.ErrorContains(t, err, "execution plan root must be a group")
}

func Test_validateBundleTransactionsInternal_EvaluatesBundleUsingGetBundleState(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	bundlesEnabled := NetworkRules{
		brio:               true,
		transactionBundles: true,
	}

	tests := map[string]struct {
		bundleState BundleState
		expectedErr error
	}{
		"bundle executable is accepted": {
			bundleState: BundleState{
				Executable: true,
			},
			expectedErr: nil,
		},
		"bundle temporarily not executable is rejected": {
			bundleState: BundleState{
				Executable:         false,
				TemporarilyBlocked: true,
			},
			expectedErr: ErrBundleNonExecutable,
		},
		"bundle non-ever executable": {
			bundleState: BundleState{
				Executable:         false,
				TemporarilyBlocked: false,
			},
			expectedErr: ErrBundleNonExecutable,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			reader := NewMockStateReader(ctrl)
			stateDb := state.NewMockStateDB(ctrl)
			stateDb.EXPECT().HasBundleRecentlyBeenProcessed(gomock.Any()).Return(false)

			signer := types.LatestSignerForChainID(big.NewInt(1))
			envelope := bundle.NewBuilder().
				AllOf(bundle.Step(key, &types.AccessListTx{})).
				Build()

			err = validateBundleTransactionsInternal(envelope,
				bundlesEnabled,
				reader,
				stateDb,
				signer,
				returnBundleState(ctrl, test.bundleState),
				nil,
			)

			if test.expectedErr != nil {
				require.ErrorIs(t, err, test.expectedErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func Test_validateBundleTransactionsInternal_AccumulatesRejectionReasons(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	bundlesEnabled := NetworkRules{
		brio:               true,
		transactionBundles: true,
	}

	ctrl := gomock.NewController(t)
	reader := NewMockStateReader(ctrl)
	stateDb := state.NewMockStateDB(ctrl)
	stateDb.EXPECT().HasBundleRecentlyBeenProcessed(gomock.Any()).Return(false)

	signer := types.LatestSignerForChainID(big.NewInt(1))
	envelope := bundle.NewBuilder().
		AllOf(bundle.Step(key, &types.AccessListTx{})).
		Build()

	reasons := []string{"reason1", "reason2"}

	err = validateBundleTransactionsInternal(envelope,
		bundlesEnabled,
		reader,
		stateDb,
		signer,
		returnBundleState(ctrl, BundleState{Reasons: reasons}),
		nil,
	)
	require.ErrorIs(t, err, ErrBundleNonExecutable)
	for _, reason := range reasons {
		require.ErrorContains(t, err, reason)
	}
}

func Test_approvesMultiplePlans_DetectsBundleOnlyTxsApprovingMoreThanOnePlan(t *testing.T) {
	tests := map[string]struct {
		accessList types.AccessList
		expected   bool
	}{
		"single plan": {
			accessList: types.AccessList{{Address: bundle.BundleOnly, StorageKeys: []common.Hash{{0x01}}}},
		},
		"same plan twice in one entry": {
			accessList: types.AccessList{{Address: bundle.BundleOnly, StorageKeys: []common.Hash{{0x01}, {0x01}}}},
			expected:   true,
		},
		"same plan twice in separate entries": {
			accessList: types.AccessList{
				{Address: bundle.BundleOnly, StorageKeys: []common.Hash{{0x01}}},
				{Address: bundle.BundleOnly, StorageKeys: []common.Hash{{0x01}}},
			},
			expected: true,
		},
		"multiple keys of other address": {
			accessList: types.AccessList{{Address: common.Address{0x42}, StorageKeys: []common.Hash{{0x01}, {0x02}}}},
		},
		"single plan with keys of other address": {
			accessList: types.AccessList{
				{Address: bundle.BundleOnly, StorageKeys: []common.Hash{{0x01}}},
				{Address: common.Address{0x42}, StorageKeys: []common.Hash{{0x01}, {0x02}}},
			},
		},
		"multiple plans in one entry": {
			accessList: types.AccessList{{Address: bundle.BundleOnly, StorageKeys: []common.Hash{{0x01}, {0x02}}}},
			expected:   true,
		},
		"multiple plans in separate entries": {
			accessList: types.AccessList{
				{Address: bundle.BundleOnly, StorageKeys: []common.Hash{{0x01}}},
				{Address: bundle.BundleOnly, StorageKeys: []common.Hash{{0x02}}},
			},
			expected: true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			tx := types.NewTx(&types.AccessListTx{AccessList: test.accessList})
			require.Equal(t, test.expected, approvesMultiplePlans(tx))
		})
	}
}

func TestValidateTx_AllowsSponsoredZeroGasPriceTransactions_WhenSubsidiesAreFunded(t *testing.T) {

	tests := map[string]struct {
		tx          types.TxData
		isSponsored bool
	}{
		"accept sponsored tx": {
			tx: &types.LegacyTx{
				To:       &common.Address{42}, // not a contract creation
				Gas:      100_000,
				GasPrice: big.NewInt(0),
				V:        big.NewInt(27), // not an internal tx
			},
			isSponsored: true,
		},
		"reject sponsored tx": {
			tx: &types.LegacyTx{
				To:       &common.Address{42}, // not a contract creation
				Gas:      100_000,
				GasPrice: big.NewInt(0),
				V:        big.NewInt(27), // not an internal tx
			},
			isSponsored: false,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			rules := NetworkRules{
				eip2718:      true,
				eip1559:      true,
				eip4844:      true,
				eip7702:      true,
				gasSubsidies: true,
			}
			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()
			signer.EXPECT().Equal(gomock.Any()).Return(false).AnyTimes()

			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentMaxGasLimit().Return(uint64(100_000))
			state := state.NewMockStateDB(ctrl)
			state.EXPECT().GetNonce(gomock.Any()).Return(uint64(0)).AnyTimes()
			state.EXPECT().GetBalance(gomock.Any()).Return(uint256.NewInt(0)).AnyTimes()

			state.EXPECT().GetCode(gomock.Any()).Return(nil)

			subsidiesChecker := func(*types.Transaction) bool {
				return test.isSponsored
			}

			opts := poolOptions{
				minTip:  big.NewInt(0),
				isLocal: true,
				locals:  newAccountSet(signer),
			}

			err := validateTx(
				types.NewTx(test.tx),
				opts,
				rules,
				chain,
				state,
				subsidiesChecker,
				acceptAnyBundleTransaction(ctrl),
				nil,
				signer,
			)
			if test.isSponsored {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, ErrSponsorshipRejected)
			}
		})
	}
}

func TestValidateTx_Success(t *testing.T) {

	tests := []types.TxData{
		&types.LegacyTx{
			Gas:      100_000,
			GasPrice: big.NewInt(10),
		},
		&types.AccessListTx{
			Gas:      100_000,
			GasPrice: big.NewInt(10),
		},
		&types.DynamicFeeTx{
			Gas:       100_000,
			GasFeeCap: big.NewInt(10),
			GasTipCap: big.NewInt(5),
		},
		&types.BlobTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(10),
			GasTipCap: uint256.NewInt(5),
		},
		&types.SetCodeTx{
			Gas:       100_000,
			GasFeeCap: uint256.NewInt(10),
			GasTipCap: uint256.NewInt(5),
			AuthList:  []types.SetCodeAuthorization{{}},
		},
	}

	for _, tx := range tests {
		t.Run(transactionTypeName(tx), func(t *testing.T) {

			rules := NetworkRules{
				eip2718: true,
				eip1559: true,
				eip4844: true,
				eip7702: true,
			}
			ctrl := gomock.NewController(t)
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(common.Address{42}, nil).AnyTimes()
			signer.EXPECT().Equal(gomock.Any()).Return(false).AnyTimes()

			chain := NewMockStateReader(ctrl)
			chain.EXPECT().CurrentBaseFee().Return(big.NewInt(5)).AnyTimes()
			chain.EXPECT().CurrentMaxGasLimit().Return(uint64(100_000)).AnyTimes()
			state := state.NewMockStateDB(ctrl)
			state.EXPECT().GetNonce(gomock.Any()).Return(uint64(0)).AnyTimes()
			state.EXPECT().GetBalance(gomock.Any()).Return(uint256.NewInt(1_000_000)).AnyTimes()
			state.EXPECT().GetCode(gomock.Any()).Return(nil)

			opts := poolOptions{
				minTip:  big.NewInt(0),
				isLocal: true,
				locals:  newAccountSet(signer),
			}

			err := validateTx(
				types.NewTx(tx),
				opts,
				rules,
				chain,
				state,
				expectNoSubsidies(t),
				acceptAnyBundleTransaction(ctrl),
				nil,
				signer,
			)
			require.NoError(t, err)
		})
	}
}

func Test_ValidateBundle_GetBundleStateAdaptor(t *testing.T) {
	hash := common.HexToHash("0x1234")
	number := uint64(100)

	tests := map[string]struct {
		setup  func(reader *MockStateReader)
		action func(adaptor *getBundleStateAdaptor)
	}{
		"current rules forwards call": {
			setup: func(reader *MockStateReader) { reader.EXPECT().CurrentRules() },
			action: func(adaptor *getBundleStateAdaptor) {
				adaptor.GetCurrentNetworkRules()
			},
		},
		"current config forwards call": {
			setup: func(reader *MockStateReader) { reader.EXPECT().CurrentConfig() },
			action: func(adaptor *getBundleStateAdaptor) {
				adaptor.GetCurrentChainConfig()
			},
		},
		"current block forwards call": {
			setup: func(reader *MockStateReader) { reader.EXPECT().CurrentBlock() },
			action: func(adaptor *getBundleStateAdaptor) {
				adaptor.GetLatestHeader()
			},
		},
		"block by hash and number forwards call": {
			setup: func(reader *MockStateReader) {
				reader.EXPECT().Block(hash, number).Return(&EvmBlock{
					EvmHeader: EvmHeader{
						Number: big.NewInt(int64(number)),
					},
				})
			},
			action: func(adaptor *getBundleStateAdaptor) {
				header := adaptor.Header(hash, number)
				require.EqualValues(t, header.Number.Uint64(), number)
			},
		},
		"missing block returns nil": {
			setup: func(reader *MockStateReader) {
				reader.EXPECT().Block(gomock.Any(), gomock.Any()).Return(nil)
			},
			action: func(adaptor *getBundleStateAdaptor) {
				header := adaptor.Header(common.Hash{}, 1)
				require.Nil(t, header)
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			reader := NewMockStateReader(ctrl)
			adaptor := &getBundleStateAdaptor{StateReader: reader}
			tt.setup(reader)
			tt.action(adaptor)
		})
	}
}

// =============================================================================
// Helpers
// =============================================================================

func transactionTypeName(tx types.TxData) string {
	switch tx.(type) {
	case *types.LegacyTx:
		return "legacy"
	case *types.AccessListTx:
		return "access list"
	case *types.DynamicFeeTx:
		return "dynamic fee"
	case *types.BlobTx:
		return "blob"
	case *types.SetCodeTx:
		return "setCode"
	default:
		return "unknown"
	}
}

// expectNoSubsidies returns a subsidies checker that fails the test if it is called,
// since these tests are not expected to have any subsidies transactions.
func expectNoSubsidies(t *testing.T) func(*types.Transaction) bool {
	return func(tx *types.Transaction) bool {
		t.Fatal("unexpected subsidies transaction in this test")
		return false
	}
}

// acceptAnySponsorshipRequest returns a subsidies checker that accepts any sponsorship request.
func acceptAnySponsorshipRequest(*types.Transaction) bool {
	return true
}

func expectNoBundleTransaction(ctrl *gomock.Controller) BundleEvaluator {
	mock := NewMockBundleEvaluator(ctrl)
	return mock
}

func acceptAnyBundleTransaction(ctrl *gomock.Controller) BundleEvaluator {
	mock := NewMockBundleEvaluator(ctrl)
	mock.EXPECT().GetBundleState(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(BundleState{Executable: true}).
		AnyTimes()
	return mock
}

func returnBundleState(ctrl *gomock.Controller, state BundleState) BundleEvaluator {
	mock := NewMockBundleEvaluator(ctrl)
	mock.EXPECT().GetBundleState(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(state).
		AnyTimes()
	return mock
}

func Test_validateBundleTransactions_RejectsBundleOnlyTransactionsOfProcessedBundles(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	signer := types.LatestSignerForChainID(big.NewInt(1))
	txBundle, plan := bundle.NewBuilder().
		WithSigner(signer).
		AllOf(bundle.Step(key, &types.AccessListTx{})).
		BuildBundleAndPlan()

	bundleOnlyTx := txBundle.GetTransactionsInReferencedOrder()[0]
	require.True(t, bundle.IsBundleOnly(bundleOnlyTx))

	tests := map[string]struct {
		rules       NetworkRules
		processed   bool
		expectedErr error
	}{
		"bundle not processed yet": {
			rules:     NetworkRules{brio: true, transactionBundles: true},
			processed: false,
		},
		"bundle already processed": {
			rules:       NetworkRules{brio: true, transactionBundles: true},
			processed:   true,
			expectedErr: ErrBundleAlreadyProcessed,
		},
		"bundles disabled": {
			// The transaction can not be executed by a bundle anymore either.
			rules:       NetworkRules{brio: true},
			processed:   true,
			expectedErr: ErrBundleAlreadyProcessed,
		},
		"before brio the mark is ignored": {
			rules:     NetworkRules{},
			processed: true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			state := state.NewMockStateDB(ctrl)
			state.EXPECT().HasBundleRecentlyBeenProcessed(plan.Hash()).
				Return(test.processed).AnyTimes()

			err := validateBundleTransactions(
				bundleOnlyTx, test.rules, nil, nil, nil, state, signer,
			)
			if test.expectedErr == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, test.expectedErr)
			}
		})
	}
}

func Test_validateBundleTransactions_RejectsBundleOnlyTransactionsApprovingNoPlan(t *testing.T) {
	tx := types.NewTx(&types.AccessListTx{
		AccessList: types.AccessList{{Address: bundle.BundleOnly}},
	})
	rules := NetworkRules{brio: true, transactionBundles: true}

	err := validateBundleTransactions(tx, rules, nil, nil, nil, nil, nil)
	require.ErrorIs(t, err, ErrBundleOnlyWithoutPlan)
}

func Test_isBundleOnlyOfProcessedBundles_RequiresAllApprovedPlansToBeProcessed(t *testing.T) {
	processed, pending := common.Hash{0x1}, common.Hash{0x2}

	tests := map[string]struct {
		accessList types.AccessList
		expected   bool
	}{
		"regular transaction": {},
		"unrelated entry": {
			accessList: types.AccessList{{Address: common.Address{0x1}, StorageKeys: []common.Hash{processed}}},
		},
		"mark without plans": {
			accessList: types.AccessList{{Address: bundle.BundleOnly}},
			expected:   true,
		},
		"pending plan": {
			accessList: types.AccessList{{Address: bundle.BundleOnly, StorageKeys: []common.Hash{pending}}},
		},
		"processed plan": {
			accessList: types.AccessList{{Address: bundle.BundleOnly, StorageKeys: []common.Hash{processed}}},
			expected:   true,
		},
		"processed and pending plan": {
			accessList: types.AccessList{{Address: bundle.BundleOnly, StorageKeys: []common.Hash{processed, pending}}},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			stateDb := state.NewMockStateDB(ctrl)
			stateDb.EXPECT().HasBundleRecentlyBeenProcessed(gomock.Any()).
				DoAndReturn(func(h common.Hash) bool { return h == processed }).AnyTimes()

			tx := types.NewTx(&types.AccessListTx{AccessList: test.accessList})
			require.Equal(t, test.expected, isBundleOnlyOfProcessedBundles(tx, stateDb))
		})
	}
}

func Test_checkPlanRootsAreGroups(t *testing.T) {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	signer := types.LatestSignerForChainID(big.NewInt(1))
	step := func() bundle.BuilderStep { return bundle.Step(key, &types.AccessListTx{}) }
	envelope := func(root bundle.BuilderStep) *types.Transaction {
		return bundle.NewBuilder().WithSigner(signer).With(root).Build()
	}

	tests := map[string]struct {
		root  bundle.BuilderStep
		valid bool
	}{
		"bare tx":                      {root: step()},
		"allOf group":                  {root: bundle.AllOf(step()), valid: true},
		"oneOf group":                  {root: bundle.OneOf(step()), valid: true},
		"nested envelope with bare tx": {root: bundle.AllOf(bundle.Step(key, envelope(step())))},
		"nested envelope with group": {
			root:  bundle.AllOf(bundle.Step(key, envelope(bundle.AllOf(step())))),
			valid: true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			txBundle, _ := bundle.NewBuilder().WithSigner(signer).With(test.root).BuildBundleAndPlan()
			err := checkPlanRootsAreGroups(signer, txBundle)
			if test.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "execution plan root must be a group")
			}
		})
	}
}

func Test_validateTxForFreeze_RejectsFrozenSenders(t *testing.T) {
	tests := map[string]struct {
		frozen bool
		want   error
	}{
		"frozen sender": {frozen: true, want: ErrFrozenAccount},
		"other sender":  {frozen: false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			sender := common.Address{0xf}
			signer := NewMockSigner(ctrl)
			signer.EXPECT().Sender(gomock.Any()).Return(sender, nil).AnyTimes()
			signer.EXPECT().Equal(gomock.Any()).Return(false).AnyTimes()
			checker := freeze.NewMockChecker(ctrl)
			checker.EXPECT().IsFrozen(sender).Return(test.frozen)

			err := validateTxForFreeze(types.NewTx(&types.LegacyTx{}), checker, signer)
			require.ErrorIs(t, err, test.want)
			if test.want != nil {
				require.EqualError(t, err, "account is frozen: "+sender.Hex()+" cannot send transactions")
			}
		})
	}
}

func Test_validateTxForFreeze_RejectsTxWithInvalidSender(t *testing.T) {
	ctrl := gomock.NewController(t)
	signer := NewMockSigner(ctrl)
	signer.EXPECT().Sender(gomock.Any()).Return(common.Address{}, fmt.Errorf("some error"))
	signer.EXPECT().Equal(gomock.Any()).Return(false).AnyTimes()

	err := validateTxForFreeze(types.NewTx(&types.LegacyTx{}), freeze.NewMockChecker(ctrl), signer)
	require.ErrorIs(t, err, ErrInvalidSender)
}
