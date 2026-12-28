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

package regressions

import (
	"math/big"
	"testing"
	"time"

	"github.com/0xsoniclabs/sonic/gossip/blockproc/bundle"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/tests"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

// The tests in this file reproduce a panic caused by sponsorship requests with
// a value exceeding 256 bits, reachable through bundles in the transaction pool
// and, before Brio, through transactions emitted by a modified validator.

func TestSponsoredValueOverflow_BundleIsRejectedAndPoolStaysResponsive(t *testing.T) {
	net := startSponsoringNet(t, getBundleUpgrades(), 1)
	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()

	block, err := client.BlockNumber(t.Context())
	require.NoError(t, err)
	envelope := bundle.NewBuilder().
		WithSigner(types.LatestSignerForChainID(net.GetChainId())).
		SetEarliest(block).
		AllOf(bundle.Step(tests.NewAccount().PrivateKey, oversizedRequest(net))).
		Build()

	err = client.SendTransaction(t.Context(), envelope)
	require.ErrorContains(t, err, "bundle is not executable")

	// The pool must still accept and process transactions.
	_, err = net.EndowAccount(common.Address{0x42}, big.NewInt(1))
	require.NoError(t, err)
}

func TestSponsoredValueOverflow_PoolSurvivesReEvaluationOfBundle(t *testing.T) {
	net := startSponsoringNet(t, getBundleUpgrades(), 2)
	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()
	peer, err := net.GetClientConnectedToNode(1)
	require.NoError(t, err)
	defer peer.Close()

	account := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))
	block, err := client.BlockNumber(t.Context())
	require.NoError(t, err)
	valid := tests.SetTransactionDefaults(t, net, &types.AccessListTx{To: &common.Address{0x42}}, account)
	valid.Gas = 50_000
	envelope := bundle.NewBuilder().
		WithSigner(types.LatestSignerForChainID(net.GetChainId())).
		SetEarliest(block).
		OneOf(
			bundle.Step(account.PrivateKey, valid),
			bundle.Step(tests.NewAccount().PrivateKey, oversizedRequest(net)),
		).
		Build()
	require.NoError(t, client.SendTransaction(t.Context(), envelope))

	// The bundle is gossiped to the pool of the other node.
	require.Eventually(t, func() bool {
		_, pending, err := peer.TransactionByHash(t.Context(), envelope.Hash())
		return err == nil && pending
	}, 10*time.Second, 50*time.Millisecond)

	// Consuming the nonce of the first step makes the pool evaluate the second.
	plain := tests.CreateTransaction(t, net, &types.LegacyTx{To: &common.Address{0x42}}, account)
	receipt, err := net.Run(plain)
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

	net.AdvanceEpoch(t, 1)
	_, err = net.EndowAccount(common.Address{0x42}, big.NewInt(1))
	require.NoError(t, err)
}

func TestSponsoredValueOverflow_BlockProcessorSkipsTransaction(t *testing.T) {
	for name, upgrades := range map[string]opera.Upgrades{
		"allegro": opera.GetAllegroUpgrades(),
		"brio":    opera.GetBrioUpgrades(),
	} {
		t.Run(name, func(t *testing.T) {
			net := startSponsoringNet(t, upgrades, 1)
			client, err := net.GetClient()
			require.NoError(t, err)
			defer client.Close()

			tx := types.MustSignNewTx(
				tests.NewAccount().PrivateKey,
				types.LatestSignerForChainID(net.GetChainId()),
				oversizedRequest(net),
			)

			// Send the transaction by-passing the transaction pool.
			_, err = net.ForceEmit(t.Context(), tx)
			require.NoError(t, err)
			net.AdvanceEpoch(t, 1)

			_, err = net.EndowAccount(common.Address{0x42}, big.NewInt(1))
			require.NoError(t, err)
			_, err = client.TransactionReceipt(t.Context(), tx.Hash())
			require.ErrorIs(t, err, ethereum.NotFound)
		})
	}
}

func getBundleUpgrades() opera.Upgrades {
	upgrades := opera.GetBrioUpgrades()
	upgrades.TransactionBundles = true
	return upgrades
}

func startSponsoringNet(t *testing.T, upgrades opera.Upgrades, numNodes int) *tests.IntegrationTestNet {
	upgrades.GasSubsidies = true
	return tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{
		Upgrades: &upgrades,
		NumNodes: numNodes,
	})
}

func oversizedRequest(net *tests.IntegrationTestNet) *types.AccessListTx {
	return &types.AccessListTx{
		ChainID:  net.GetChainId(),
		To:       &common.Address{0x42},
		Gas:      50_000,
		GasPrice: big.NewInt(0),
		Value:    new(big.Int).Lsh(big.NewInt(1), 256),
	}
}
