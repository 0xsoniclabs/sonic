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

package blob_sidecar

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/bundle"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/tests"
	"github.com/0xsoniclabs/sonic/tests/gas_subsidies"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
)

// TestBlobSidecar_DivergingEncodingsDoNotBreakConsensus offers a transaction
// with a nil sidecar to one validator and with an empty sidecar to the other.
// Both encodings have the same transaction hash but differ in their bytes. The
// network must execute the transaction and agree on all blocks, whether or not
// the empty sidecar is accepted.
func TestBlobSidecar_DivergingEncodingsDoNotBreakConsensus(t *testing.T) {
	// Transactions are submitted in order, alternating between the two nodes.
	// The first two are the encodings. They are queued behind a nonce gap, and
	// thus not gossiped, until the third transaction closes the gap.
	generators := map[string]func(*testing.T, *tests.IntegrationTestNet) (
		txs []*types.Transaction, executed []common.Hash,
	){
		"blob tx":                makeBlobTxs,
		"sponsored blob tx":      makeSponsoredBlobTxs,
		"blob envelope":          makeBlobEnvelopes,
		"bundled blob tx":        makeBundledBlobTxs,
		"bundled sponsored blob": makeBundledSponsoredBlobTxs,
	}
	for _, singleProposer := range []bool{false, true} {
		for name, generate := range generators {
			t.Run(fmt.Sprintf("singleProposer=%t/%s", singleProposer, name), func(t *testing.T) {
				net, clients := startNetwork(t, singleProposer)
				txs, executed := generate(t, net)
				for i, tx := range txs {
					err := clients[i%2].SendTransaction(t.Context(), tx)
					if err != nil {
						require.ErrorContains(t, err, evmcore.ErrNonEmptyBlobTx.Error())
					}
				}
				for _, client := range clients {
					waitForReceipts(t, client, executed)
				}
				checkSameBlocks(t, clients)
			})
		}
	}
}

// TestBlobSidecar_EventWithEncodingDifferentFromPoolIsAccepted checks that a
// node does not replace a blob transaction of a received event with the
// differently encoded instance in its pool, which would invalidate the event.
func TestBlobSidecar_EventWithEncodingDifferentFromPoolIsAccepted(t *testing.T) {
	net, clients := startNetwork(t, false)
	txs, executed := makeBlobTxs(t, net)
	require.NoError(t, clients[1].SendTransaction(t.Context(), txs[0]))

	// Node 0 emits the other encoding, bypassing its pool.
	_, err := net.ForceEmit(t.Context(), txs[1])
	require.NoError(t, err)

	require.NoError(t, clients[0].SendTransaction(t.Context(), txs[2]))
	waitForReceipts(t, clients[1], executed)
}

func startNetwork(t *testing.T, singleProposer bool) (*tests.IntegrationTestNet, [2]*tests.PooledEthClient) {
	upgrades := opera.GetBrioUpgrades()
	upgrades.TransactionBundles = true
	upgrades.GasSubsidies = true
	upgrades.SingleProposerBlockFormation = singleProposer
	net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{
		Upgrades: &upgrades,
		NumNodes: 2,
	})
	var clients [2]*tests.PooledEthClient
	for i := range clients {
		client, err := net.GetClientConnectedToNode(i)
		require.NoError(t, err)
		t.Cleanup(client.Close)
		clients[i] = client
	}
	return net, clients
}

func waitForReceipts(t *testing.T, client *tests.PooledEthClient, hashes []common.Hash) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, hash := range hashes {
		require.NoError(t, tests.WaitFor(ctx, func(ctx context.Context) (bool, error) {
			_, err := client.TransactionReceipt(ctx, hash)
			return err == nil, nil
		}), "transaction not executed, network stalled")
	}
}

func checkSameBlocks(t *testing.T, clients [2]*tests.PooledEthClient) {
	type block struct{ Hash, TransactionsRoot, StateRoot common.Hash }
	var heads [2]uint64
	for i, client := range clients {
		head, err := client.BlockNumber(t.Context())
		require.NoError(t, err)
		heads[i] = head
	}
	for number := range min(heads[0], heads[1]) + 1 {
		var blocks [2]block
		for i, client := range clients {
			require.NoError(t, client.Client().Call(&blocks[i], "eth_getBlockByNumber", hexutil.Uint64(number), false))
		}
		require.Equal(t, blocks[0], blocks[1], "nodes disagree on block %d", number)
	}
}

// --- transaction generators ---

func makeBlobTxs(t *testing.T, net *tests.IntegrationTestNet) ([]*types.Transaction, []common.Hash) {
	sender := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))
	return signEncodings(t, net, sender, blobTx(net, 1, 1e12), 1e12)
}

func makeSponsoredBlobTxs(t *testing.T, net *tests.IntegrationTestNet) ([]*types.Transaction, []common.Hash) {
	sender := tests.NewAccount()
	gas_subsidies.Fund(t, net, sender.Address(), big.NewInt(1e18))
	return signEncodings(t, net, sender, blobTx(net, 1, 0), 0)
}

// makeBlobEnvelopes wraps a regular bundle into an envelope of blob type.
func makeBlobEnvelopes(t *testing.T, net *tests.IntegrationTestNet) ([]*types.Transaction, []common.Hash) {
	accounts := tests.MakeAccountsWithBalance(t, net, 2, big.NewInt(1e18))
	envelope, content, _ := bundle.NewBuilder().
		WithSigner(types.LatestSignerForChainID(net.GetChainId())).
		AllOf(bundle.Step(accounts[0].PrivateKey, blobTx(net, 0, 1e12))).
		BuildEnvelopeBundleAndPlan()

	tx := blobTx(net, 1, 0)
	tx.To = *envelope.To()
	tx.Data = envelope.Data()
	tx.Gas = envelope.Gas()
	txs, _ := signEncodings(t, net, accounts[1], tx, 1e12)
	return txs, []common.Hash{content.GetTransactionsInReferencedOrder()[0].Hash()}
}

func makeBundledBlobTxs(t *testing.T, net *tests.IntegrationTestNet) ([]*types.Transaction, []common.Hash) {
	sender := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))
	return bundleEncodings(t, net, sender, 1e12)
}

func makeBundledSponsoredBlobTxs(t *testing.T, net *tests.IntegrationTestNet) ([]*types.Transaction, []common.Hash) {
	sender := tests.NewAccount()
	gas_subsidies.Fund(t, net, sender.Address(), big.NewInt(1e18))
	return bundleEncodings(t, net, sender, 0)
}

func signEncodings(
	t *testing.T, net *tests.IntegrationTestNet, sender *tests.Account, data *types.BlobTx, gapGasPrice int64,
) ([]*types.Transaction, []common.Hash) {
	tx := tests.SignTransaction(t, net.GetChainId(), data, sender)
	withSidecar := tx.WithBlobTxSidecar(&types.BlobTxSidecar{})
	require.Equal(t, tx.Hash(), withSidecar.Hash())
	closeGap := makeGapTx(t, net, sender, gapGasPrice)
	return []*types.Transaction{tx, withSidecar, closeGap}, []common.Hash{closeGap.Hash(), tx.Hash()}
}

// bundleEncodings places the two encodings inside of regular envelopes. Unlike
// the encodings, the envelopes have different hashes.
func bundleEncodings(
	t *testing.T, net *tests.IntegrationTestNet, sender *tests.Account, gasPrice uint64,
) ([]*types.Transaction, []common.Hash) {
	envelopeSender := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))
	signer := types.LatestSignerForChainID(net.GetChainId())
	content, _ := bundle.NewBuilder().
		WithSigner(signer).
		AllOf(bundle.Step(sender.PrivateKey, blobTx(net, 0, gasPrice))).
		BuildBundleAndPlan()
	inner := content.GetTransactionsInReferencedOrder()[0]
	envelope := bundle.NewEnvelope(signer, envelopeSender.PrivateKey, 1, new(big.Int), content)

	// The builder drops sidecars, so it is attached to the signed bundle.
	for ref, tx := range content.Transactions {
		content.Transactions[ref] = tx.WithBlobTxSidecar(&types.BlobTxSidecar{})
	}
	withSidecar := bundle.NewEnvelope(signer, envelopeSender.PrivateKey, 1, new(big.Int), content)
	require.NotEqual(t, envelope.Hash(), withSidecar.Hash())

	closeGap := makeGapTx(t, net, envelopeSender, 1e12)
	return []*types.Transaction{envelope, withSidecar, closeGap}, []common.Hash{closeGap.Hash(), inner.Hash()}
}

func blobTx(net *tests.IntegrationTestNet, nonce uint64, gasPrice uint64) *types.BlobTx {
	return &types.BlobTx{
		ChainID:    uint256.MustFromBig(net.GetChainId()),
		Nonce:      nonce,
		To:         common.Address{0x42},
		Gas:        21_000,
		GasFeeCap:  uint256.NewInt(gasPrice),
		GasTipCap:  uint256.NewInt(0),
		BlobFeeCap: uint256.NewInt(1),
	}
}

func makeGapTx(t *testing.T, net *tests.IntegrationTestNet, sender *tests.Account, gasPrice int64) *types.Transaction {
	return tests.SignTransaction(t, net.GetChainId(), &types.LegacyTx{
		To:       &common.Address{0x42},
		Gas:      21_000,
		GasPrice: big.NewInt(gasPrice),
	}, sender)
}
