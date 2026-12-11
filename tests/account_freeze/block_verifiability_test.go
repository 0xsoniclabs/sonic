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

package account_freeze

import (
	"math/big"
	"testing"

	freeze_registry "github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/tests"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

func TestAccountFreeze_BlocksWithFrozenAccountsCanBeReplayedAndVerified(t *testing.T) {
	upgrades := opera.GetCantoUpgrades()
	upgrades.AccountFreeze = true
	net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{
		Upgrades: &upgrades,
	})

	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()

	reg, err := freeze_registry.NewRegistry(freeze_registry.GetAddress(), client)
	require.NoError(t, err)

	sender := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))
	frozen := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))
	account := frozen.Address()
	token, _ := deployToken(t, net)

	// in one block, account is frozen and paid S and tokens; the payments
	// succeed, as the freeze applies from the next block. One sender sends
	// all, as a block keeps only the order of the transactions of a sender.
	opts := unsentOpts(t, net, sender)
	freezing, err := reg.SetFrozen(opts, account, true)
	require.NoError(t, err)
	payment := tests.CreateTransaction(t, net, &types.LegacyTx{Nonce: 1, To: &account, Value: big.NewInt(1), Gas: 21_000}, sender)
	opts.Nonce = big.NewInt(2)
	minting, err := token.Mint(opts, account, big.NewInt(1))
	require.NoError(t, err)
	hashes, err := net.ForceEmitAll(t.Context(), []*types.Transaction{freezing, payment, minting})
	require.NoError(t, err)
	receipts, err := net.GetReceipts(hashes)
	require.NoError(t, err)
	require.Equal(t, receipts[0].BlockNumber, receipts[2].BlockNumber)
	require.Equal(t,
		[]uint64{types.ReceiptStatusSuccessful, types.ReceiptStatusSuccessful, types.ReceiptStatusSuccessful},
		[]uint64{receipts[0].Status, receipts[1].Status, receipts[2].Status},
	)

	// a later block skips a transaction sent by account and fails paying it
	// S and tokens. The replay never sees the skipped transaction, so the
	// block verifies only if skipping it left no effects behind.
	skipped := valueTransfer(t, net, frozen, common.Address{0x1})
	payment = tests.CreateTransaction(t, net, &types.LegacyTx{Nonce: 3, To: &account, Value: big.NewInt(1), Gas: 21_000}, sender)
	opts.Nonce = big.NewInt(4)
	minting, err = token.Mint(opts, account, big.NewInt(1))
	require.NoError(t, err)
	_, err = net.ForceEmitAll(t.Context(), []*types.Transaction{skipped, payment, minting})
	require.NoError(t, err)
	receipts, err = net.GetReceipts([]common.Hash{payment.Hash(), minting.Hash()})
	require.NoError(t, err)
	require.Equal(t, receipts[0].BlockNumber, receipts[1].BlockNumber)
	require.Equal(t,
		[]uint64{types.ReceiptStatusFailed, types.ReceiptStatusFailed},
		[]uint64{receipts[0].Status, receipts[1].Status},
	)
	_, err = client.TransactionReceipt(t.Context(), skipped.Hash())
	require.ErrorIs(t, err, ethereum.NotFound)

	blocks := []*types.Block{}
	for number := range receipts[0].BlockNumber.Int64() + 1 {
		block, err := client.BlockByNumber(t.Context(), big.NewInt(number))
		require.NoError(t, err)
		blocks = append(blocks, block)
	}
	tests.VerifyBlocks(t, net.GetJsonGenesis(), blocks)
}
