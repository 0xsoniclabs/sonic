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

package tests

import (
	"math/big"
	"slices"
	"testing"

	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
)

func TestAccountCreation_CreateCallsWithInitCodesTooLargeAreSkipped(t *testing.T) {

	testSizes := map[string]int{
		"Sonic":   params.MaxInitCodeSize + 1,
		"Allegro": params.MaxInitCodeSize + 1,
		"Brio":    opera.SonicBrioMaxInitCodeSize + 1,
		"Canto":   params.MaxInitCodeSizeAmsterdam + 1,
	}

	for name, version := range opera.GetAllHardForksInOrder() {
		t.Run(name, func(t *testing.T) {
			net := StartIntegrationTestNetWithJsonGenesis(t, IntegrationTestNetOptions{
				Upgrades: &version,
			})

			client, err := net.GetClient()
			require.NoError(t, err)
			defer client.Close()

			sender := MakeAccountWithBalance(t, net, big.NewInt(1e18))
			other := MakeAccountWithBalance(t, net, big.NewInt(1e18))

			gasPrice, err := client.SuggestGasPrice(t.Context())
			require.NoError(t, err)

			chainId, err := client.ChainID(t.Context())
			require.NoError(t, err)

			testSize, ok := testSizes[name]
			require.True(t, ok, "test size should be defined for the hardfork")

			initCode := make([]byte, testSize)
			txData := &types.LegacyTx{
				Nonce:    0,
				Gas:      10000000,
				GasPrice: gasPrice,
				To:       nil, // address 0x00 for contract creation
				Value:    big.NewInt(0),
				Data:     initCode,
			}
			tx := SignTransaction(t, chainId, txData, sender)

			// Check balance before sending the transaction
			preBalance, err := client.BalanceAt(t.Context(), sender.Address(), nil)
			require.NoError(t, err)

			// Emit the creation in one event with a simple transaction, so the
			// block holding the simple transaction is the one that skipped it.
			simpleTxGas, err := client.EstimateGas(t.Context(), ethereum.CallMsg{
				From:  other.Address(),
				To:    &common.Address{0x42},
				Value: big.NewInt(42),
			})
			require.NoError(t, err)
			simpleTx := SignTransaction(t, chainId, &types.LegacyTx{
				Gas:      simpleTxGas,
				GasPrice: gasPrice,
				To:       &common.Address{0x42},
				Value:    big.NewInt(42),
			}, other)
			_, err = net.ForceEmitAll(t.Context(), []*types.Transaction{tx, simpleTx})
			require.NoError(t, err)

			receipt, err := net.GetReceipt(simpleTx.Hash())
			require.NoError(t, err)
			require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

			// Check that the simple transaction was included in the block
			blockTransaction, err := client.BlockByNumber(t.Context(), receipt.BlockNumber)
			require.NoError(t, err)
			contains := slices.ContainsFunc(blockTransaction.Transactions(), func(tx *types.Transaction) bool {
				return tx.Hash() == receipt.TxHash
			})
			require.True(t, contains, "transaction should be included in the block")

			// Check that no other transactions were included in the block
			require.Len(t, blockTransaction.Transactions(), 1, "block should contain exactly one transaction")

			// Check balance after sending the transaction
			postBalance, err := client.BalanceAt(t.Context(), sender.Address(), receipt.BlockNumber)
			require.NoError(t, err)

			// Before Allegro, skipped transactions keep the gas they bought.
			wantBalance := new(big.Int).Set(preBalance)
			if !version.Allegro {
				wantBalance.Sub(wantBalance, new(big.Int).Mul(new(big.Int).SetUint64(txData.Gas), gasPrice))
			}
			require.Equal(t, wantBalance.String(), postBalance.String(), "unexpected balance after skipped contract creation")

			postNonce, err := client.NonceAt(t.Context(), sender.Address(), receipt.BlockNumber)
			require.NoError(t, err)
			require.Zero(t, postNonce, "nonce should not change after skipped contract creation")
		})
	}
}

func TestAccountCreation_CreateCallsProducingCodesTooLargeProduceAUnsuccessfulReceipt(t *testing.T) {
	codeSize := uint256.NewInt(25000).Bytes32()
	initCode := []byte{byte(vm.PUSH32)}
	initCode = append(initCode, codeSize[:]...)
	initCode = append(initCode, []byte{
		byte(vm.PUSH1), byte(0),
		byte(vm.RETURN),
	}...)

	session := getIntegrationTestNetSession(t, opera.GetSonicUpgrades())
	t.Parallel()

	client, err := session.GetClient()
	require.NoError(t, err)
	defer client.Close()

	sender := MakeAccountWithBalance(t, session, big.NewInt(1e18))

	gasPrice, err := client.SuggestGasPrice(t.Context())
	require.NoError(t, err)

	chainId, err := client.ChainID(t.Context())
	require.NoError(t, err)

	txData := &types.LegacyTx{
		Nonce:    0,
		Gas:      100000,
		GasPrice: gasPrice,
		To:       nil, // address 0x00 for contract creation
		Value:    big.NewInt(0),
		Data:     initCode,
	}
	tx := SignTransaction(t, chainId, txData, sender)

	receipt, err := session.Run(tx)
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusFailed, receipt.Status)
}
