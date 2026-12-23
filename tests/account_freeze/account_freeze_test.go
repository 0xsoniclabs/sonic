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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/0xsoniclabs/sonic/gossip/blockproc/bundle"
	freeze_registry "github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/netrules"
	"github.com/0xsoniclabs/sonic/gossip/contract/driverauth100"
	"github.com/0xsoniclabs/sonic/gossip/contract/sfc100"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/contracts/driverauth"
	"github.com/0xsoniclabs/sonic/opera/contracts/sfc"
	"github.com/0xsoniclabs/sonic/tests"
	testbundles "github.com/0xsoniclabs/sonic/tests/bundles"
	"github.com/0xsoniclabs/sonic/tests/contracts/counter"
	"github.com/0xsoniclabs/sonic/tests/contracts/erc1155"
	"github.com/0xsoniclabs/sonic/tests/contracts/erc20"
	"github.com/0xsoniclabs/sonic/tests/contracts/erc6909"
	"github.com/0xsoniclabs/sonic/tests/contracts/erc721"
	"github.com/0xsoniclabs/sonic/tests/contracts/payer"
	"github.com/0xsoniclabs/sonic/tests/contracts/selfdestruct"
	"github.com/0xsoniclabs/sonic/tests/gas_subsidies"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/core/vm/program"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
)

func TestAccountFreeze_FrozenSendersAndFundMoves(t *testing.T) {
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

	oneS := big.NewInt(1e18)
	frozen := tests.MakeAccountWithBalance(t, net, oneS)
	freeze(t, net, reg, frozen.Address(), true)

	t.Run("pool rejects frozen sender", func(t *testing.T) {
		tx := valueTransfer(t, net, frozen, common.Address{0x1})
		_, err := net.Send(tx)
		require.ErrorContains(t, err, "account is frozen: "+frozen.Address().Hex()+" cannot send transactions")
	})

	t.Run("frozen sender is skipped in a block", func(t *testing.T) {
		tx := valueTransfer(t, net, frozen, common.Address{0x1})
		nonce, err := client.NonceAt(t.Context(), frozen.Address(), nil)
		require.NoError(t, err)

		_, err = net.ForceEmit(t.Context(), tx)
		require.NoError(t, err)

		waitBlocks(t, net, 3)

		_, err = client.TransactionReceipt(t.Context(), tx.Hash())
		require.ErrorIs(t, err, ethereum.NotFound)
		after, err := client.NonceAt(t.Context(), frozen.Address(), nil)
		require.NoError(t, err)
		require.Equal(t, nonce, after)
	})

	t.Run("pool drops pending transactions of a newly frozen sender", func(t *testing.T) {
		account := tests.MakeAccountWithBalance(t, net, oneS)
		nonce, err := client.NonceAt(t.Context(), account.Address(), nil)
		require.NoError(t, err)
		to := common.Address{0x1}
		gapped := tests.CreateTransaction(t, net, &types.LegacyTx{Nonce: nonce + 1, To: &to, Value: big.NewInt(1), Gas: 21_000}, account)
		_, err = net.Send(gapped)
		require.NoError(t, err)
		require.Len(t, poolContentFrom(t, net, account.Address())["queued"], 1)

		freeze(t, net, reg, account.Address(), true)
		content := poolContentFrom(t, net, account.Address())
		require.Empty(t, content["queued"])
		require.Empty(t, content["pending"])
	})

	t.Run("freeze applies from the transaction after the freezing one", func(t *testing.T) {
		sender := tests.MakeAccountWithBalance(t, net, oneS)
		account := tests.NewAccount().Address()
		abi, err := freeze_registry.RegistryMetaData.GetAbi()
		require.NoError(t, err)
		input, err := abi.Pack("setFrozen", account, true)
		require.NoError(t, err)
		freezeAndPay := program.New().
			Mstore(input, 0).
			Call(nil, freeze_registry.GetAddress(), 0, 0, len(input), 0, 0).Op(vm.POP).
			Call(nil, account, 1, 0, 0, 0, 0).Op(vm.POP).
			Bytes()
		// one sender sends both, as a block keeps only the order of the
		// transactions of a sender
		freezing := tests.CreateTransaction(t, net, &types.LegacyTx{Value: big.NewInt(1), Gas: 1_000_000, Data: freezeAndPay}, sender)
		payment := tests.CreateTransaction(t, net, &types.LegacyTx{Nonce: 1, To: &account, Value: big.NewInt(1), Gas: 21_000}, sender)

		_, err = net.ForceEmitAll(t.Context(), []*types.Transaction{freezing, payment})
		require.NoError(t, err)
		receipts, err := net.GetReceipts([]common.Hash{freezing.Hash(), payment.Hash()})
		require.NoError(t, err)
		require.Equal(t, receipts[0].BlockNumber, receipts[1].BlockNumber)
		require.Equal(t, []uint64{types.ReceiptStatusSuccessful, types.ReceiptStatusFailed}, []uint64{receipts[0].Status, receipts[1].Status})
		// the freezing transaction still pays account, as its own freeze does not apply to it
		require.Equal(t, big.NewInt(1), balanceOf(t, client, account))

		// tracing the payment replays the freeze before it
		var trace map[string]any
		require.NoError(t, client.Client().Call(&trace, "debug_traceTransaction", payment.Hash(), map[string]any{"tracer": "callTracer"}))
		require.Equal(t, "account is frozen: "+account.Hex()+" cannot move S", trace["revertReason"])
	})

	t.Run("native S sent to a frozen account fails", func(t *testing.T) {
		sender := tests.MakeAccountWithBalance(t, net, oneS)
		before := balanceOf(t, client, frozen.Address())

		receipt, err := net.Run(valueTransfer(t, net, sender, frozen.Address()))
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusFailed, receipt.Status)
		fee := new(big.Int).Mul(new(big.Int).SetUint64(receipt.GasUsed), receipt.EffectiveGasPrice)
		require.Equal(t, new(big.Int).Sub(oneS, fee), balanceOf(t, client, sender.Address()))

		require.Equal(t, before, balanceOf(t, client, frozen.Address()))
		nonce, err := client.NonceAt(t.Context(), sender.Address(), nil)
		require.NoError(t, err)
		require.Equal(t, uint64(1), nonce)
	})

	t.Run("transaction moving frozen funds through code keeps its EIP-7702 authorizations", func(t *testing.T) {
		account := tests.MakeAccountWithBalance(t, net, oneS)
		_, receipt, err := tests.DeployContract(net, payer.DeployPayer)
		require.NoError(t, err)
		payerABI, err := payer.PayerMetaData.GetAbi()
		require.NoError(t, err)
		input, err := payerABI.Pack("pay", frozen.Address(), big.NewInt(1))
		require.NoError(t, err)
		// The account delegates to the payer and, in the same transaction,
		// pays the frozen account through the delegated code.
		auth, err := types.SignSetCode(account.PrivateKey, types.SetCodeAuthorization{
			ChainID: *uint256.MustFromBig(net.GetChainId()),
			Address: receipt.ContractAddress,
			Nonce:   1,
		})
		require.NoError(t, err)

		receipt, err = net.Run(tests.CreateTransaction(t, net, &types.SetCodeTx{
			To: account.Address(), Gas: 200_000, Data: input, AuthList: []types.SetCodeAuthorization{auth},
		}, account))
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusFailed, receipt.Status)

		code, err := client.CodeAt(t.Context(), account.Address(), nil)
		require.NoError(t, err)
		require.Equal(t, types.AddressToDelegation(auth.Address), code)
		nonce, err := client.NonceAt(t.Context(), account.Address(), nil)
		require.NoError(t, err)
		require.Equal(t, uint64(2), nonce)
	})

	t.Run("contract cannot pay a frozen account", func(t *testing.T) {
		cases := map[string]struct {
			pay          func(*payer.Payer, *bind.TransactOpts, common.Address, *big.Int) (*types.Transaction, error)
			expectStatus uint64
			expectLogs   int
			expectError  string // of the contract's call in the trace
		}{
			"checking the result": {pay: (*payer.Payer).Pay, expectStatus: types.ReceiptStatusFailed, expectError: "Reverted"},
			"ignoring the result": {pay: (*payer.Payer).PayIgnoringResult, expectStatus: types.ReceiptStatusSuccessful, expectLogs: 1},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				contract, address := deployFundedPayer(t, net, 10)
				before := balanceOf(t, client, frozen.Address())

				tx, err := c.pay(contract, unsentOpts(t, net, net.GetSessionSponsor()), frozen.Address(), big.NewInt(1))
				require.NoError(t, err)
				receipt, err := net.Run(tx)
				require.NoError(t, err)
				require.Equal(t, c.expectStatus, receipt.Status)
				require.Len(t, receipt.Logs, c.expectLogs)

				require.Equal(t, int64(10), balanceOf(t, client, address).Int64())
				require.Equal(t, before, balanceOf(t, client, frozen.Address()))

				var traces []struct{ Error string }
				require.NoError(t, client.Client().Call(&traces, "trace_transaction", tx.Hash()))
				require.Equal(t, []struct{ Error string }{{c.expectError}, {"account is frozen: " + frozen.Address().Hex() + " cannot move S"}}, traces)
			})
		}
	})

	t.Run("contract paying zero to a frozen account succeeds", func(t *testing.T) {
		contract, _, err := tests.DeployContract(net, payer.DeployPayer)
		require.NoError(t, err)

		tx, err := contract.Pay(unsentOpts(t, net, net.GetSessionSponsor()), frozen.Address(), big.NewInt(0))
		require.NoError(t, err)
		receipt, err := net.Run(tx)
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	})

	t.Run("payment undone by a reverted call does not fail the transaction", func(t *testing.T) {
		contract, address := deployFundedPayer(t, net, 10)
		// The token has no receive function, so a call paying it reverts
		// after the payment.
		_, rejecting := deployToken(t, net)
		freeze(t, net, reg, rejecting, true)

		tx, err := contract.PayIgnoringResult(unsentOpts(t, net, net.GetSessionSponsor()), rejecting, big.NewInt(1))
		require.NoError(t, err)
		receipt, err := net.Run(tx)
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

		require.Equal(t, int64(10), balanceOf(t, client, address).Int64())
	})

	t.Run("selfdestruct cannot pay a frozen account", func(t *testing.T) {
		cases := map[string]struct {
			destroy func(*testing.T, *selfdestruct.SelfDestructFactory) *types.Transaction
		}{
			"contract created in the same transaction": {destroy: func(t *testing.T, factory *selfdestruct.SelfDestructFactory) *types.Transaction {
				opts := unsentOpts(t, net, net.GetSessionSponsor())
				opts.Value = big.NewInt(1)
				tx, err := factory.CreateAndDestroy(opts, frozen.Address())
				require.NoError(t, err)
				return tx
			}},
			"contract created earlier": {destroy: func(t *testing.T, factory *selfdestruct.SelfDestructFactory) *types.Transaction {
				receipt, err := net.Apply(func(opts *bind.TransactOpts) (*types.Transaction, error) {
					opts.Value = big.NewInt(1)
					return factory.Create(opts)
				})
				require.NoError(t, err)
				require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
				tx, err := factory.Destroy(unsentOpts(t, net, net.GetSessionSponsor()), frozen.Address())
				require.NoError(t, err)
				return tx
			}},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				factory, receipt, err := tests.DeployContract(net, selfdestruct.DeploySelfDestructFactory)
				require.NoError(t, err)
				require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
				before := balanceOf(t, client, frozen.Address())

				receipt, err = net.Run(c.destroy(t, factory))
				require.NoError(t, err)
				require.Equal(t, types.ReceiptStatusFailed, receipt.Status)

				require.Equal(t, before, balanceOf(t, client, frozen.Address()))
			})
		}
	})

	t.Run("contract creation cannot pay a frozen address", func(t *testing.T) {
		factory, receipt, err := tests.DeployContract(net, payer.DeployPayerFactory)
		require.NoError(t, err)
		factoryAddr := receipt.ContractAddress
		initCodeHash := crypto.Keccak256(common.FromHex(payer.PayerMetaData.Bin))

		cases := map[string]struct {
			create func(*testing.T, *bind.TransactOpts) (common.Address, *types.Transaction)
		}{
			"creation transaction": {create: func(t *testing.T, opts *bind.TransactOpts) (common.Address, *types.Transaction) {
				address, tx, _, err := payer.DeployPayer(opts, client)
				require.NoError(t, err)
				return address, tx
			}},
			"CREATE": {create: func(t *testing.T, opts *bind.TransactOpts) (common.Address, *types.Transaction) {
				nonce, err := client.NonceAt(t.Context(), factoryAddr, nil)
				require.NoError(t, err)
				tx, err := factory.Create(opts)
				require.NoError(t, err)
				return crypto.CreateAddress(factoryAddr, nonce), tx
			}},
			"CREATE2": {create: func(t *testing.T, opts *bind.TransactOpts) (common.Address, *types.Transaction) {
				tx, err := factory.Create2(opts, [32]byte{})
				require.NoError(t, err)
				return crypto.CreateAddress2(factoryAddr, [32]byte{}, initCodeHash), tx
			}},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				opts := unsentOpts(t, net, tests.MakeAccountWithBalance(t, net, oneS))
				opts.Value = big.NewInt(1)
				address, tx := c.create(t, opts)
				freeze(t, net, reg, address, true)

				receipt, err := net.Run(tx)
				require.NoError(t, err)
				require.Equal(t, types.ReceiptStatusFailed, receipt.Status)

				code, err := client.CodeAt(t.Context(), address, nil)
				require.NoError(t, err)
				require.Empty(t, code)
				require.Zero(t, balanceOf(t, client, address).Sign())
			})
		}
	})

	t.Run("selfdestruct in a constructor cannot pay a frozen account", func(t *testing.T) {
		before := balanceOf(t, client, frozen.Address())

		_, receipt, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *selfdestruct.SelfDestruct, error) {
			opts.Value = big.NewInt(1)
			return selfdestruct.DeploySelfDestruct(opts, backend, true, false, frozen.Address())
		})
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusFailed, receipt.Status)

		require.Equal(t, before, balanceOf(t, client, frozen.Address()))
	})

	t.Run("frozen contract cannot pay out", func(t *testing.T) {
		contract, address := deployFundedPayer(t, net, 10)
		freeze(t, net, reg, address, true)

		tx, err := contract.Pay(unsentOpts(t, net, net.GetSessionSponsor()), common.Address{0x1}, big.NewInt(1))
		require.NoError(t, err)
		receipt, err := net.Run(tx)
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusFailed, receipt.Status)

		require.Equal(t, int64(10), balanceOf(t, client, address).Int64())
	})

	t.Run("frozen contract runs calls that move no funds", func(t *testing.T) {
		contract, receipt, err := tests.DeployContract(net, counter.DeployCounter)
		require.NoError(t, err)
		freeze(t, net, reg, receipt.ContractAddress, true)

		tx, err := contract.IncrementCounter(unsentOpts(t, net, net.GetSessionSponsor()))
		require.NoError(t, err)
		receipt, err = net.Run(tx)
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

		count, err := contract.GetCount(nil)
		require.NoError(t, err)
		require.Equal(t, int64(1), count.Int64())
	})

	t.Run("frozen contract selfdestructs", func(t *testing.T) {
		cases := map[string]struct {
			toItself bool
			status   uint64
		}{
			"to another account fails":             {toItself: false, status: types.ReceiptStatusFailed},
			"to itself succeeds, as nothing moves": {toItself: true, status: types.ReceiptStatusSuccessful},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				contract, receipt, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *selfdestruct.SelfDestruct, error) {
					opts.Value = big.NewInt(1)
					return selfdestruct.DeploySelfDestruct(opts, backend, false, false, common.Address{})
				})
				require.NoError(t, err)
				address := receipt.ContractAddress
				freeze(t, net, reg, address, true)

				tx, err := contract.DestroyContract(unsentOpts(t, net, net.GetSessionSponsor()), c.toItself, common.Address{0x1})
				require.NoError(t, err)
				receipt, err = net.Run(tx)
				require.NoError(t, err)
				require.Equal(t, c.status, receipt.Status)

				require.Equal(t, int64(1), balanceOf(t, client, address).Int64())
			})
		}
	})

	t.Run("EIP-7702 delegated frozen account cannot move its funds", func(t *testing.T) {
		account := tests.MakeAccountWithBalance(t, net, oneS)
		_, receipt, err := tests.DeployContract(net, payer.DeployPayer)
		require.NoError(t, err)
		auth, err := types.SignSetCode(account.PrivateKey, types.SetCodeAuthorization{
			ChainID: *uint256.MustFromBig(net.GetChainId()),
			Address: receipt.ContractAddress,
			Nonce:   1,
		})
		require.NoError(t, err)
		receipt, err = net.Run(tests.CreateTransaction(t, net, &types.SetCodeTx{
			To: account.Address(), Gas: 100_000, AuthList: []types.SetCodeAuthorization{auth},
		}, account))
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
		freeze(t, net, reg, account.Address(), true)
		before := balanceOf(t, client, account.Address())
		delegated, err := payer.NewPayer(account.Address(), client)
		require.NoError(t, err)

		tx, err := delegated.Pay(unsentOpts(t, net, net.GetSessionSponsor()), common.Address{0x1}, big.NewInt(1))
		require.NoError(t, err)
		receipt, err = net.Run(tx)
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusFailed, receipt.Status)

		require.Equal(t, before, balanceOf(t, client, account.Address()))
	})

	t.Run("authorization of a frozen account is applied", func(t *testing.T) {
		account := tests.MakeAccountWithBalance(t, net, oneS)
		freeze(t, net, reg, account.Address(), true)
		delegate := tests.MustDeployContract(t, net, payer.DeployPayer)
		auth, err := types.SignSetCode(account.PrivateKey, types.SetCodeAuthorization{
			ChainID: *uint256.MustFromBig(net.GetChainId()),
			Address: delegate,
		})
		require.NoError(t, err)

		receipt, err := net.Run(tests.CreateTransaction(t, net, &types.SetCodeTx{
			To: common.Address{0x1}, Gas: 100_000, AuthList: []types.SetCodeAuthorization{auth},
		}, net.GetSessionSponsor()))
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

		code, err := client.CodeAt(t.Context(), account.Address(), nil)
		require.NoError(t, err)
		require.Equal(t, types.AddressToDelegation(delegate), code)
	})

	t.Run("tokens cannot move to a frozen account", func(t *testing.T) {
		sponsor := net.GetSessionSponsor().Address()
		token, _ := deployToken(t, net)
		nft, _, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *erc721.Erc721, error) {
			return erc721.DeployErc721(opts, backend, big.NewInt(1))
		})
		require.NoError(t, err)
		multi, _, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *erc1155.Erc1155, error) {
			return erc1155.DeployErc1155(opts, backend, []*big.Int{big.NewInt(1)}, []*big.Int{big.NewInt(10)})
		})
		require.NoError(t, err)
		claims, _, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *erc6909.Erc6909, error) {
			return erc6909.DeployErc6909(opts, backend, big.NewInt(1), big.NewInt(10))
		})
		require.NoError(t, err)
		one := []*big.Int{big.NewInt(1)}

		cases := map[string]struct {
			transfer func(*bind.TransactOpts) (*types.Transaction, error)
		}{
			"erc-20": {transfer: func(opts *bind.TransactOpts) (*types.Transaction, error) {
				return token.Transfer(opts, frozen.Address(), big.NewInt(1))
			}},
			"erc-20 mint": {transfer: func(opts *bind.TransactOpts) (*types.Transaction, error) {
				return token.Mint(opts, frozen.Address(), big.NewInt(1))
			}},
			"erc-20 zero value": {transfer: func(opts *bind.TransactOpts) (*types.Transaction, error) {
				return token.Transfer(opts, frozen.Address(), big.NewInt(0))
			}},
			"erc-721": {transfer: func(opts *bind.TransactOpts) (*types.Transaction, error) {
				return nft.TransferFrom(opts, sponsor, frozen.Address(), big.NewInt(1))
			}},
			"erc-1155 single": {transfer: func(opts *bind.TransactOpts) (*types.Transaction, error) {
				return multi.SafeTransferFrom(opts, sponsor, frozen.Address(), big.NewInt(1), big.NewInt(1), nil)
			}},
			"erc-1155 batch": {transfer: func(opts *bind.TransactOpts) (*types.Transaction, error) {
				return multi.SafeBatchTransferFrom(opts, sponsor, frozen.Address(), one, one, nil)
			}},
			"erc-6909": {transfer: func(opts *bind.TransactOpts) (*types.Transaction, error) {
				return claims.Transfer(opts, frozen.Address(), big.NewInt(1), big.NewInt(1))
			}},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				tx, err := c.transfer(unsentOpts(t, net, net.GetSessionSponsor()))
				require.NoError(t, err)
				receipt, err := net.Run(tx)
				require.NoError(t, err)
				require.Equal(t, types.ReceiptStatusFailed, receipt.Status)
			})
		}
	})

	t.Run("frozen ERC-1155 operator can move tokens between unfrozen accounts", func(t *testing.T) {
		sponsor := net.GetSessionSponsor()
		multi, receipt, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *erc1155.Erc1155, error) {
			return erc1155.DeployErc1155(opts, backend, []*big.Int{big.NewInt(1)}, []*big.Int{big.NewInt(10)})
		})
		require.NoError(t, err)
		multiAddr := receipt.ContractAddress
		operator, receipt, err := tests.DeployContract(net, payer.DeployPayer)
		require.NoError(t, err)
		operatorAddr := receipt.ContractAddress
		receipt, err = net.Apply(func(opts *bind.TransactOpts) (*types.Transaction, error) {
			return multi.SetApprovalForAll(opts, operatorAddr, true)
		})
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
		freeze(t, net, reg, operatorAddr, true)

		multiABI, err := erc1155.Erc1155MetaData.GetAbi()
		require.NoError(t, err)
		input, err := multiABI.Pack("safeTransferFrom", sponsor.Address(), common.Address{0x1}, big.NewInt(1), big.NewInt(1), []byte{})
		require.NoError(t, err)
		tx, err := operator.Forward(unsentOpts(t, net, sponsor), multiAddr, input)
		require.NoError(t, err)
		receipt, err = net.Run(tx)
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	})

	t.Run("old ERC-20 allowance cannot move tokens out of a frozen account", func(t *testing.T) {
		holder := tests.MakeAccountWithBalance(t, net, oneS)
		spender := tests.MakeAccountWithBalance(t, net, oneS)
		token, tokenAddr := deployToken(t, net)
		// Before the freeze the holder receives tokens and grants allowances,
		// to the spender and to a router contract.
		receipt, err := net.Apply(func(opts *bind.TransactOpts) (*types.Transaction, error) {
			return token.Transfer(opts, holder.Address(), big.NewInt(100))
		})
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
		router, receipt, err := tests.DeployContract(net, payer.DeployPayer)
		require.NoError(t, err)
		for _, approved := range []common.Address{spender.Address(), receipt.ContractAddress} {
			tx, err := token.Approve(unsentOpts(t, net, holder), approved, big.NewInt(100))
			require.NoError(t, err)
			receipt, err = net.Run(tx)
			require.NoError(t, err)
			require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
		}
		freeze(t, net, reg, holder.Address(), true)

		// An old allowance cannot move tokens out of the account.
		tx, err := token.TransferFrom(unsentOpts(t, net, spender), holder.Address(), spender.Address(), big.NewInt(10))
		require.NoError(t, err)
		receipt, err = net.Run(tx)
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusFailed, receipt.Status)

		// A router moving the tokens fails as well.
		tokenABI, err := erc20.Erc20MetaData.GetAbi()
		require.NoError(t, err)
		input, err := tokenABI.Pack("transferFrom", holder.Address(), spender.Address(), big.NewInt(10))
		require.NoError(t, err)
		tx, err = router.Forward(unsentOpts(t, net, spender), tokenAddr, input)
		require.NoError(t, err)
		receipt, err = net.Run(tx)
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusFailed, receipt.Status)

		balance, err := token.BalanceOf(nil, holder.Address())
		require.NoError(t, err)
		require.Equal(t, int64(100), balance.Int64())
	})

	t.Run("old ERC-6909 allowance or operator cannot move tokens out of a frozen account", func(t *testing.T) {
		holder := tests.MakeAccountWithBalance(t, net, oneS)
		spender := tests.MakeAccountWithBalance(t, net, oneS)
		operator := tests.MakeAccountWithBalance(t, net, oneS)
		id, amount := big.NewInt(1), big.NewInt(100)
		claims, _, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *erc6909.Erc6909, error) {
			return erc6909.DeployErc6909(opts, backend, id, amount)
		})
		require.NoError(t, err)
		// Before the freeze the holder receives tokens, grants the spender an
		// allowance and approves the operator.
		receipt, err := net.Apply(func(opts *bind.TransactOpts) (*types.Transaction, error) {
			return claims.Transfer(opts, holder.Address(), id, amount)
		})
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
		for _, grant := range []func(*bind.TransactOpts) (*types.Transaction, error){
			func(opts *bind.TransactOpts) (*types.Transaction, error) {
				return claims.Approve(opts, spender.Address(), id, amount)
			},
			func(opts *bind.TransactOpts) (*types.Transaction, error) {
				return claims.SetOperator(opts, operator.Address(), true)
			},
		} {
			tx, err := grant(unsentOpts(t, net, holder))
			require.NoError(t, err)
			receipt, err = net.Run(tx)
			require.NoError(t, err)
			require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
		}
		freeze(t, net, reg, holder.Address(), true)

		for _, mover := range []*tests.Account{spender, operator} {
			tx, err := claims.TransferFrom(unsentOpts(t, net, mover), holder.Address(), mover.Address(), id, big.NewInt(10))
			require.NoError(t, err)
			receipt, err = net.Run(tx)
			require.NoError(t, err)
			require.Equal(t, types.ReceiptStatusFailed, receipt.Status)
		}

		balance, err := claims.BalanceOf(nil, holder.Address(), id)
		require.NoError(t, err)
		require.Equal(t, int64(100), balance.Int64())
	})

	t.Run("opted-out ERC-20 token is not checked", func(t *testing.T) {
		token, tokenAddr := deployToken(t, net)
		optOut(t, net, reg, tokenAddr)

		tx, err := token.Transfer(unsentOpts(t, net, net.GetSessionSponsor()), frozen.Address(), big.NewInt(1))
		require.NoError(t, err)
		receipt, err := net.Run(tx)
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	})

	t.Run("zero address, system address and system contracts cannot be frozen", func(t *testing.T) {
		token, _ := deployToken(t, net)
		contract, _ := deployFundedPayer(t, net, 1)
		sfcContract, err := sfc100.NewContract(sfc.ContractAddress, client)
		require.NoError(t, err)

		// each move involves the listed address; a mint's Transfer event names
		// the zero address as sender
		cases := map[string]struct {
			address common.Address
			move    func(*bind.TransactOpts) (*types.Transaction, error)
		}{
			"zero address": {
				address: common.Address{},
				move: func(opts *bind.TransactOpts) (*types.Transaction, error) {
					return token.Mint(opts, common.Address{0x1}, big.NewInt(1))
				},
			},
			"system address": {
				address: params.SystemAddress,
				move: func(opts *bind.TransactOpts) (*types.Transaction, error) {
					return contract.Pay(opts, params.SystemAddress, big.NewInt(1))
				},
			},
			"SFC": {
				address: sfc.ContractAddress,
				move: func(opts *bind.TransactOpts) (*types.Transaction, error) {
					opts.Value = big.NewInt(1)
					return sfcContract.Delegate(opts, big.NewInt(1)) // to validator 1
				},
			},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				freeze(t, net, reg, c.address, true)

				tx, err := c.move(unsentOpts(t, net, net.GetSessionSponsor()))
				require.NoError(t, err)
				receipt, err := net.Run(tx)
				require.NoError(t, err)
				require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
			})
		}
	})

	t.Run("unfreezing restores normal behaviour", func(t *testing.T) {
		sender := tests.MakeAccountWithBalance(t, net, oneS)
		freeze(t, net, reg, frozen.Address(), false)

		receipt, err := net.Run(valueTransfer(t, net, frozen, common.Address{0x1}))
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

		receipt, err = net.Run(valueTransfer(t, net, sender, frozen.Address()))
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	})
}

func TestAccountFreeze_SingleProposerAppliesTheFreezeFromTheNextTransaction(t *testing.T) {
	upgrades := opera.GetCantoUpgrades()
	upgrades.AccountFreeze = true
	upgrades.SingleProposerBlockFormation = true
	net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{
		Upgrades: &upgrades,
	})

	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()

	reg, err := freeze_registry.NewRegistry(freeze_registry.GetAddress(), client)
	require.NoError(t, err)

	sender := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))
	account := tests.NewAccount().Address()
	// forced emission is not supported with a single proposer, so both go
	// through the pool; one sender sends both, so the proposer schedules them
	// in nonce order
	freezing, err := reg.SetFrozen(unsentOpts(t, net, sender), account, true)
	require.NoError(t, err)
	payment := tests.CreateTransaction(t, net, &types.LegacyTx{Nonce: 1, To: &account, Value: big.NewInt(1), Gas: 21_000}, sender)

	hashes, err := net.SendAllToPool(t.Context(), []*types.Transaction{freezing, payment})
	require.NoError(t, err)
	receipts, err := net.GetReceipts(hashes)
	require.NoError(t, err)
	require.Equal(t, receipts[0].BlockNumber, receipts[1].BlockNumber)
	require.Equal(t, []uint64{types.ReceiptStatusSuccessful, types.ReceiptStatusFailed}, []uint64{receipts[0].Status, receipts[1].Status})
}

func TestAccountFreeze_BundledTransactions(t *testing.T) {
	upgrades := opera.GetCantoUpgrades()
	upgrades.AccountFreeze = true
	upgrades.TransactionBundles = true
	net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{
		Upgrades: &upgrades,
	})

	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()

	reg, err := freeze_registry.NewRegistry(freeze_registry.GetAddress(), client)
	require.NoError(t, err)

	oneS := big.NewInt(1e18)
	sender := tests.MakeAccountWithBalance(t, net, oneS)
	frozen := tests.MakeAccountWithBalance(t, net, oneS)
	freeze(t, net, reg, frozen.Address(), true)
	signer := types.LatestSignerForChainID(net.GetChainId())
	transfer := func(t *testing.T, from *tests.Account, to common.Address) bundle.BuilderStep {
		return testbundles.Step(t, net, from, &types.AccessListTx{To: &to, Value: big.NewInt(1), Gas: 21_000})
	}

	t.Run("pool rejects a bundle involving a frozen account", func(t *testing.T) {
		cases := map[string]struct {
			from *tests.Account
			to   common.Address
		}{
			"frozen sender":       {from: frozen, to: common.Address{0x1}},
			"moving frozen funds": {from: sender, to: frozen.Address()},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				block, err := client.BlockNumber(t.Context())
				require.NoError(t, err)
				envelope := bundle.NewBuilder().WithSigner(signer).SetEarliest(block).
					AllOf(transfer(t, c.from, c.to)).
					Build()

				_, err = net.Send(envelope)
				require.ErrorContains(t, err, "bundle trial-run failed")
			})
		}
	})

	t.Run("bundle involving a frozen account", func(t *testing.T) {
		other := tests.MakeAccountWithBalance(t, net, oneS)
		// the bundle runs a transfer from `from` to `to` with flags, followed by
		// one of other; want holds the statuses of the transactions included
		cases := map[string]struct {
			from  *tests.Account
			to    common.Address
			flags bundle.ExecutionFlags
			want  []uint64
		}{
			"frozen sender rolls it back": {
				from: frozen,
				to:   common.Address{0x1},
			},
			"tolerated frozen sender is skipped": {
				from:  frozen,
				to:    common.Address{0x1},
				flags: bundle.EF_TolerateInvalid,
				want:  []uint64{types.ReceiptStatusSuccessful},
			},
			"moving frozen funds rolls it back": {
				from: sender,
				to:   frozen.Address(),
			},
			"tolerated move of frozen funds fails": {
				from:  sender,
				to:    frozen.Address(),
				flags: bundle.EF_TolerateFailed,
				want:  []uint64{types.ReceiptStatusFailed, types.ReceiptStatusSuccessful},
			},
		}
		for name, c := range cases {
			t.Run(name, func(t *testing.T) {
				block, err := client.BlockNumber(t.Context())
				require.NoError(t, err)
				envelope, txBundle, plan := bundle.NewBuilder().WithSigner(signer).SetEarliest(block).
					AllOf(transfer(t, c.from, c.to).WithFlags(c.flags), transfer(t, other, common.Address{0x1})).
					BuildEnvelopeBundleAndPlan()

				_, err = net.ForceEmit(t.Context(), envelope)
				require.NoError(t, err)
				_, err = testbundles.WaitForBundleExecution(t.Context(), client.Client(), plan.Hash())
				require.NoError(t, err)

				var got []uint64
				for _, tx := range txBundle.GetTransactionsInReferencedOrder() {
					receipt, err := client.TransactionReceipt(t.Context(), tx.Hash())
					if errors.Is(err, ethereum.NotFound) {
						continue
					}
					require.NoError(t, err)
					got = append(got, receipt.Status)
				}
				require.Equal(t, c.want, got)
			})
		}
	})

	t.Run("freeze earlier in the same block rolls a bundle back", func(t *testing.T) {
		account := tests.MakeAccountWithBalance(t, net, oneS)
		// one sender sends both, as a block keeps only the order of the
		// transactions of a sender
		sponsor := net.GetSessionSponsor()
		freezing, err := reg.SetFrozen(unsentOpts(t, net, sponsor), account.Address(), true)
		require.NoError(t, err)
		block, err := client.BlockNumber(t.Context())
		require.NoError(t, err)
		envelope, _, plan := bundle.NewBuilder().WithSigner(signer).SetEarliest(block).
			SetEnvelopeSenderKey(sponsor.PrivateKey).SetEnvelopeNonce(freezing.Nonce() + 1).
			AllOf(transfer(t, account, common.Address{0x1})).
			BuildEnvelopeBundleAndPlan()

		_, err = net.ForceEmitAll(t.Context(), []*types.Transaction{freezing, envelope})
		require.NoError(t, err)
		receipt, err := net.GetReceipt(freezing.Hash())
		require.NoError(t, err)
		info, err := testbundles.WaitForBundleExecution(t.Context(), client.Client(), plan.Hash())
		require.NoError(t, err)
		require.EqualValues(t, receipt.BlockNumber.Uint64(), info.Block)
		require.Zero(t, info.Count)
	})
}

func TestAccountFreeze_SponsoredTransactions(t *testing.T) {
	upgrades := opera.GetCantoUpgrades()
	upgrades.AccountFreeze = true
	upgrades.GasSubsidies = true
	net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{
		Upgrades: &upgrades,
	})

	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()

	reg, err := freeze_registry.NewRegistry(freeze_registry.GetAddress(), client)
	require.NoError(t, err)

	oneS := big.NewInt(1e18)
	sender := tests.MakeAccountWithBalance(t, net, oneS)
	frozen := tests.MakeAccountWithBalance(t, net, oneS)
	freeze(t, net, reg, frozen.Address(), true)

	subsidies := gas_subsidies.Fund(t, net, frozen.Address(), oneS)
	fundOf := func(t *testing.T, sponsee common.Address, block *big.Int) uint64 {
		_, id, err := subsidies.AccountSponsorshipFundId(nil, sponsee)
		require.NoError(t, err)
		sponsorship, err := subsidies.Sponsorships(&bind.CallOpts{BlockNumber: block}, id)
		require.NoError(t, err)
		return sponsorship.Funds.Uint64()
	}

	t.Run("pool rejects sponsored transaction of a frozen sender", func(t *testing.T) {
		_, err := net.Send(sponsoredTransfer(t, net, frozen, common.Address{0x1}))
		require.ErrorContains(t, err, "account is frozen: "+frozen.Address().Hex()+" cannot send transactions")
	})

	t.Run("sponsored transaction of a frozen sender is skipped in a block", func(t *testing.T) {
		tx := sponsoredTransfer(t, net, frozen, common.Address{0x1})
		before := fundOf(t, frozen.Address(), nil)

		// once a transaction of sender emitted with it is mined, so is the block that skips it
		included := valueTransfer(t, net, sender, common.Address{0x1})
		_, err := net.ForceEmitAll(t.Context(), []*types.Transaction{tx, included})
		require.NoError(t, err)
		_, err = net.GetReceipt(included.Hash())
		require.NoError(t, err)

		_, err = client.TransactionReceipt(t.Context(), tx.Hash())
		require.ErrorIs(t, err, ethereum.NotFound)
		require.Equal(t, before, fundOf(t, frozen.Address(), nil))
	})

	t.Run("sponsored transaction moving frozen funds fails and is paid for", func(t *testing.T) {
		gas_subsidies.Fund(t, net, sender.Address(), oneS)

		receipt, err := net.Run(sponsoredTransfer(t, net, sender, frozen.Address()))
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusFailed, receipt.Status)

		parent := new(big.Int).Sub(receipt.BlockNumber, big.NewInt(1))
		require.Less(t, fundOf(t, sender.Address(), receipt.BlockNumber), fundOf(t, sender.Address(), parent))
	})
}

func TestAccountFreeze_AppliesOnlyWhileEnabledOnARunningNetwork(t *testing.T) {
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

	oneS := big.NewInt(1e18)
	sender := tests.MakeAccountWithBalance(t, net, oneS)
	frozen := tests.MakeAccountWithBalance(t, net, oneS)
	freeze(t, net, reg, frozen.Address(), true)
	setEnabled := func(enabled bool) {
		var rules struct{ Upgrades struct{ AccountFreeze bool } }
		rules.Upgrades.AccountFreeze = enabled
		tests.UpdateNetworkRules(t, net, rules)
		net.AdvanceEpoch(t, 1)
	}

	// while disabled, the frozen account sends and receives
	setEnabled(false)
	receipt, err := net.Run(valueTransfer(t, net, frozen, common.Address{0x1}))
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	receipt, err = net.Run(valueTransfer(t, net, sender, frozen.Address()))
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

	// enabled again, the freeze kept in the registry applies again
	setEnabled(true)
	_, err = net.Send(valueTransfer(t, net, frozen, common.Address{0x1}))
	require.ErrorContains(t, err, "account is frozen: "+frozen.Address().Hex()+" cannot send transactions")
	receipt, err = net.Run(valueTransfer(t, net, sender, frozen.Address()))
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusFailed, receipt.Status)
}

// TestAccountFreeze_FrozenDriverOwnerCanDisableTheFreeze ensures that freezing
// the owner of the driver contracts does not take away its control over the
// network rules, which it changes through the NetworkRules contract.
func TestAccountFreeze_FrozenDriverOwnerCanDisableTheFreeze(t *testing.T) {
	for name, ownerIsContract := range map[string]bool{"contract": true, "key with an EIP-7702 delegation": false} {
		t.Run(name, func(t *testing.T) {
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
			driverAuth, err := driverauth100.NewContract(driverauth.ContractAddress, client)
			require.NoError(t, err)
			relayer := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))
			run := func(tx types.TxData) uint64 {
				receipt, err := net.Run(tests.CreateTransaction(t, net, tx, relayer))
				require.NoError(t, err)
				return receipt.Status
			}

			// freeze the owner, which runs the code of forwarder
			forwarder := tests.MustDeployContract(t, net, payer.DeployPayer)
			if ownerIsContract {
				receipt, err := net.Apply(func(opts *bind.TransactOpts) (*types.Transaction, error) {
					return driverAuth.TransferOwnership(opts, forwarder)
				})
				require.NoError(t, err)
				require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
			}
			owner, err := driverAuth.Owner(nil)
			require.NoError(t, err)
			freeze(t, net, reg, owner, true)
			if !ownerIsContract {
				key := net.GetSessionSponsor()
				require.Equal(t, key.Address(), owner)
				_, err := net.Send(valueTransfer(t, net, key, common.Address{0x1}))
				require.ErrorContains(t, err, "account is frozen: "+owner.Hex()+" cannot send transactions")

				nonce, err := client.NonceAt(t.Context(), owner, nil)
				require.NoError(t, err)
				auth, err := types.SignSetCode(key.PrivateKey, types.SetCodeAuthorization{
					ChainID: *uint256.MustFromBig(net.GetChainId()), Address: forwarder, Nonce: nonce,
				})
				require.NoError(t, err)
				require.Equal(t, types.ReceiptStatusSuccessful, run(&types.SetCodeTx{
					To: common.Address{0x1}, Gas: 100_000, AuthList: []types.SetCodeAuthorization{auth},
				}))
			}

			// payOwner has gas for the owner's code, so only the freeze fails it
			payOwner := func() uint64 {
				return run(&types.LegacyTx{To: &owner, Value: big.NewInt(1), Gas: 100_000})
			}
			require.Equal(t, types.ReceiptStatusFailed, payOwner())

			// the relayer makes the owner call the NetworkRules contract and the driver
			forward := func(to common.Address, call []byte) {
				data := tests.MustGetMethodParameters(t, payer.PayerMetaData, "forward", to, call)
				require.Equal(t, types.ReceiptStatusSuccessful, run(&types.LegacyTx{To: &owner, Data: data, Gas: 1_000_000}))
			}
			rules := tests.GetNetworkRules(t, net)
			rules.Upgrades.AccountFreeze = false
			values, err := netrules.Encode(rules)
			require.NoError(t, err)
			forward(netrules.GetAddress(), tests.MustGetMethodParameters(t, netrules.NetworkRulesMetaData, "set", values))
			forward(driverauth.ContractAddress, tests.MustGetMethodParameters(t, driverauth100.ContractMetaData, "advanceEpochs", big.NewInt(1)))

			// each payment also produces a block, letting the epoch end
			require.NoError(t, tests.WaitFor(t.Context(), func(context.Context) (bool, error) {
				return payOwner() == types.ReceiptStatusSuccessful, nil
			}))
			require.False(t, tests.GetNetworkRules(t, net).Upgrades.AccountFreeze)
		})
	}
}

func TestAccountFreeze_RPCReportsTheFreezeAsReason(t *testing.T) {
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

	oneS := big.NewInt(1e18)
	sender := tests.MakeAccountWithBalance(t, net, oneS)
	frozen := tests.MakeAccountWithBalance(t, net, oneS)
	freeze(t, net, reg, frozen.Address(), true)
	second := tests.MakeAccountWithBalance(t, net, oneS)

	token, deployed, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *erc20.Erc20, error) {
		return erc20.DeployErc20(opts, backend, big.NewInt(2))
	})
	require.NoError(t, err)
	tokenAddress := deployed.ContractAddress
	for _, holder := range []*tests.Account{sender, second} {
		receipt, err := net.Apply(func(opts *bind.TransactOpts) (*types.Transaction, error) {
			return token.Transfer(opts, holder.Address(), big.NewInt(1))
		})
		require.NoError(t, err)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	}
	tokenAbi, err := erc20.Erc20MetaData.GetAbi()
	require.NoError(t, err)
	tokenToFrozen, err := tokenAbi.Pack("transfer", frozen.Address(), big.NewInt(1))
	require.NoError(t, err)

	stringType, err := abi.NewType("string", "", nil)
	require.NoError(t, err)
	fromFrozenErr := "account is frozen: " + frozen.Address().Hex() + " cannot send transactions"

	callTracer := map[string]any{"tracer": "callTracer"}
	simulate := func(call map[string]any) map[string]any {
		return map[string]any{"blockStateCalls": []any{map[string]any{"calls": []any{call}}}}
	}

	// replayPath and replayWant locate the frozen account's balance in the
	// prestate of a transaction, which the replay of an earlier move must not
	// have changed
	moves := map[string]struct {
		to         common.Address
		value      *big.Int
		data       []byte
		reason     string
		replayPath []any
		replayWant map[string]any
	}{
		"native transfer": {
			to:         frozen.Address(),
			value:      big.NewInt(1),
			reason:     "account is frozen: " + frozen.Address().Hex() + " cannot move S",
			replayPath: []any{strings.ToLower(frozen.Address().Hex())},
			replayWant: map[string]any{"balance": hexutil.EncodeBig(oneS)},
		},
		"ERC-20 transfer": {
			to:         tokenAddress,
			data:       tokenToFrozen,
			reason:     "account is frozen: " + frozen.Address().Hex() + " cannot move token " + tokenAddress.Hex(),
			replayPath: []any{strings.ToLower(tokenAddress.Hex()), "storage"},
			replayWant: map[string]any{crypto.Keccak256Hash(common.LeftPadBytes(frozen.Address().Bytes(), 32), common.Hash{}.Bytes()).Hex(): common.Hash{}.Hex()},
		},
	}
	for name, move := range moves {
		t.Run(name, func(t *testing.T) {
			reason, err := abi.Arguments{{Type: stringType}}.Pack(move.reason)
			require.NoError(t, err)
			frozenRevertData := hexutil.Encode(append(crypto.Keccak256([]byte("Error(string)"))[:4], reason...))
			callTracerReason := map[string]any{"error": "execution reverted", "revertReason": move.reason}
			structLoggerReason := map[string]any{"failed": true, "returnValue": frozenRevertData}
			parityReason := map[string]any{"error": move.reason}

			// tracing the later of two frozen moves in a block replays the earlier one
			moveFrom := func(from *tests.Account) *types.Transaction {
				return tests.CreateTransaction(t, net, &types.LegacyTx{To: &move.to, Value: move.value, Data: move.data, Gas: 200_000}, from)
			}
			hashes, err := net.ForceEmitAll(t.Context(), []*types.Transaction{moveFrom(sender), moveFrom(second)})
			require.NoError(t, err)
			receipts, err := net.GetReceipts(hashes)
			require.NoError(t, err)
			require.Equal(t, receipts[0].BlockNumber, receipts[1].BlockNumber)
			require.Equal(t, []uint64{types.ReceiptStatusFailed, types.ReceiptStatusFailed}, []uint64{receipts[0].Status, receipts[1].Status})
			receipt := slices.MaxFunc(receipts, func(a, b *types.Receipt) int { return cmp.Compare(a.TransactionIndex, b.TransactionIndex) })

			toFrozen := map[string]any{"from": sender.Address(), "to": move.to, "value": (*hexutil.Big)(move.value), "data": hexutil.Bytes(move.data)}
			fromFrozen := maps.Clone(toFrozen)
			fromFrozen["from"] = frozen.Address()
			withGas := maps.Clone(toFrozen)
			withGas["gas"] = hexutil.Uint64(200_000)
			fromFrozenWithGas := maps.Clone(withGas)
			fromFrozenWithGas["from"] = frozen.Address()
			tx, number := receipt.TxHash, hexutil.EncodeBig(receipt.BlockNumber)

			t.Run("results carry the reason", func(t *testing.T) {
				cases := map[string]struct {
					method string
					params []any
					path   []any
					want   map[string]any
				}{
					"eth_simulateV1": {
						method: "eth_simulateV1",
						params: []any{simulate(toFrozen), "latest"},
						path:   []any{0, "calls", 0, "error"},
						want:   map[string]any{"code": -32000.0, "message": "execution reverted: " + move.reason, "data": frozenRevertData},
					},
					"eth_createAccessList with gas": {
						method: "eth_createAccessList",
						params: []any{withGas, "latest"},
						want:   map[string]any{"error": "execution reverted: " + move.reason},
					},
					"debug_traceCall with callTracer": {
						method: "debug_traceCall",
						params: []any{toFrozen, "latest", callTracer},
						want:   callTracerReason,
					},
					"debug_traceCall with struct logger": {
						method: "debug_traceCall",
						params: []any{toFrozen, "latest", map[string]any{}},
						want:   structLoggerReason,
					},
					"trace_call": {
						method: "trace_call",
						params: []any{toFrozen, []string{"trace"}, "latest"},
						path:   []any{"trace", 0},
						want:   parityReason,
					},
					"trace_callMany": {
						method: "trace_callMany",
						params: []any{[]any{[]any{toFrozen, []string{"trace"}}}, "latest"},
						path:   []any{0, "trace", 0},
						want:   parityReason,
					},
					"debug_traceTransaction with callTracer": {
						method: "debug_traceTransaction",
						params: []any{tx, callTracer},
						want:   callTracerReason,
					},
					"debug_traceTransaction with struct logger": {
						method: "debug_traceTransaction",
						params: []any{tx, map[string]any{}},
						want:   structLoggerReason,
					},
					"debug_traceTransaction after the replay of an earlier frozen move": {
						method: "debug_traceTransaction",
						params: []any{tx, map[string]any{"tracer": "prestateTracer"}},
						path:   move.replayPath,
						want:   move.replayWant,
					},
					"debug_traceBlockByNumber with callTracer": {
						method: "debug_traceBlockByNumber",
						params: []any{number, callTracer},
						path:   []any{map[string]any{"txHash": tx.Hex()}, "result"},
						want:   callTracerReason,
					},
					"debug_traceBlockByNumber with struct logger": {
						method: "debug_traceBlockByNumber",
						params: []any{number, map[string]any{}},
						path:   []any{map[string]any{"txHash": tx.Hex()}, "result"},
						want:   structLoggerReason,
					},
					"debug_traceBlockByHash with callTracer": {
						method: "debug_traceBlockByHash",
						params: []any{receipt.BlockHash, callTracer},
						path:   []any{map[string]any{"txHash": tx.Hex()}, "result"},
						want:   callTracerReason,
					},
					"debug_traceBlockByHash with struct logger": {
						method: "debug_traceBlockByHash",
						params: []any{receipt.BlockHash, map[string]any{}},
						path:   []any{map[string]any{"txHash": tx.Hex()}, "result"},
						want:   structLoggerReason,
					},
					"trace_transaction": {
						method: "trace_transaction",
						params: []any{tx},
						path:   []any{0},
						want:   parityReason,
					},
					"trace_block": {
						method: "trace_block",
						params: []any{number},
						path:   []any{map[string]any{"transactionHash": tx.Hex()}},
						want:   parityReason,
					},
				}
				for name, test := range cases {
					t.Run(name, func(t *testing.T) {
						var result any
						require.NoError(t, client.Client().Call(&result, test.method, test.params...))
						for _, step := range test.path {
							switch step := step.(type) {
							case string:
								result = result.(map[string]any)[step]
							case int:
								result = result.([]any)[step]
							case map[string]any:
								i := slices.IndexFunc(result.([]any), func(e any) bool {
									return maps.Equal(step, fieldsOf(e.(map[string]any), step))
								})
								require.NotEqual(t, -1, i)
								result = result.([]any)[i]
							}
						}
						require.Equal(t, test.want, fieldsOf(result.(map[string]any), test.want))
					})
				}
			})

			t.Run("errors carry the reason", func(t *testing.T) {
				cases := map[string]struct {
					method   string
					params   []any
					wantCode int
					wantErr  string
					wantData any
				}{
					"eth_call moving frozen funds": {
						method:   "eth_call",
						params:   []any{toFrozen, "latest"},
						wantCode: 3,
						wantErr:  "execution reverted: " + move.reason,
						wantData: frozenRevertData,
					},
					"eth_estimateGas moving frozen funds": {
						method:   "eth_estimateGas",
						params:   []any{toFrozen, "latest"},
						wantCode: 3,
						wantErr:  "execution reverted: " + move.reason,
						wantData: frozenRevertData,
					},
					"eth_createAccessList without gas": {
						method:   "eth_createAccessList",
						params:   []any{toFrozen, "latest"},
						wantCode: 3,
						wantErr:  "execution reverted: " + move.reason,
						wantData: frozenRevertData,
					},
					"eth_call from frozen": {
						method:   "eth_call",
						params:   []any{fromFrozen, "latest"},
						wantCode: -32000,
						wantErr:  fromFrozenErr,
					},
					"eth_estimateGas from frozen": {
						method:   "eth_estimateGas",
						params:   []any{fromFrozen, "latest"},
						wantCode: -32000,
						wantErr:  fromFrozenErr,
					},
					"eth_simulateV1 from frozen": {
						method:   "eth_simulateV1",
						params:   []any{simulate(fromFrozen), "latest"},
						wantCode: -32602,
						wantErr:  fromFrozenErr,
					},
					"eth_createAccessList from frozen": {
						method:   "eth_createAccessList",
						params:   []any{fromFrozenWithGas, "latest"},
						wantCode: -32000,
						wantErr:  fromFrozenErr,
					},
					"debug_traceCall from frozen": {
						method:   "debug_traceCall",
						params:   []any{fromFrozen, "latest", callTracer},
						wantCode: -32000,
						wantErr:  fromFrozenErr,
					},
					"trace_call from frozen": {
						method:   "trace_call",
						params:   []any{fromFrozen, []string{"trace"}, "latest"},
						wantCode: -32000,
						wantErr:  fromFrozenErr,
					},
					"trace_callMany from frozen": {
						method:   "trace_callMany",
						params:   []any{[]any{[]any{fromFrozen, []string{"trace"}}}, "latest"},
						wantCode: -32000,
						wantErr:  fromFrozenErr,
					},
				}
				for name, test := range cases {
					t.Run(name, func(t *testing.T) {
						var result any
						err := client.Client().Call(&result, test.method, test.params...)
						require.ErrorContains(t, err, test.wantErr)
						var rpcErr interface {
							rpc.Error
							rpc.DataError
						}
						require.ErrorAs(t, err, &rpcErr)
						require.Equal(t, test.wantCode, rpcErr.ErrorCode())
						require.Equal(t, test.wantData, rpcErr.ErrorData())
					})
				}
			})
		})
	}
}

func TestAccountFreeze_RPCAppliesTheFreezeOfTheQueriedBlock(t *testing.T) {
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

	oneS := big.NewInt(1e18)
	sender := tests.MakeAccountWithBalance(t, net, oneS)
	frozen := tests.MakeAccountWithBalance(t, net, oneS)
	frozenAt := freeze(t, net, reg, frozen.Address(), true).BlockNumber
	beforeFreeze := hexutil.EncodeBig(new(big.Int).Sub(frozenAt, big.NewInt(1)))

	calls := map[string]struct {
		call    map[string]any
		wantErr string
	}{
		"moving frozen funds": {
			call:    map[string]any{"from": sender.Address(), "to": frozen.Address(), "value": "0x1"},
			wantErr: "account is frozen: " + frozen.Address().Hex() + " cannot move S",
		},
		"from frozen": {
			call:    map[string]any{"from": frozen.Address(), "to": sender.Address(), "value": "0x1"},
			wantErr: "account is frozen: " + frozen.Address().Hex() + " cannot send transactions",
		},
	}
	for name, test := range calls {
		t.Run(name, func(t *testing.T) {
			var result hexutil.Bytes
			require.NoError(t, client.Client().Call(&result, "eth_call", test.call, beforeFreeze))
			require.ErrorContains(t, client.Client().Call(&result, "eth_call", test.call, "latest"), test.wantErr)
		})
	}
}

func TestAccountFreeze_RPCAppliesTheFreezeOnlyWhileEnabled(t *testing.T) {
	sender, frozen := tests.NewAccount().Address(), tests.NewAccount().Address()
	oneS := hexutil.EncodeBig(big.NewInt(1e18))
	overrides := map[string]any{
		freeze_registry.GetAddress().Hex(): map[string]any{
			"nonce":     "0x1", // keeps the registry from being empty while the feature is disabled
			"stateDiff": map[string]any{freeze_registry.GetFrozenPositionSlot(frozen).Hex(): common.BytesToHash([]byte{1}).Hex()},
		},
		sender.Hex(): map[string]any{"balance": oneS},
		frozen.Hex(): map[string]any{"balance": oneS},
	}
	toFrozen := map[string]any{"from": sender, "to": frozen, "value": "0x1"}
	fromFrozen := map[string]any{"from": frozen, "to": common.Address{0x1}, "value": "0x1"}
	cases := map[string]struct {
		method string
		params []any
	}{
		"eth_call moving frozen funds": {
			method: "eth_call",
			params: []any{toFrozen, "latest", overrides},
		},
		"eth_call from frozen": {
			method: "eth_call",
			params: []any{fromFrozen, "latest", overrides},
		},
		"eth_estimateGas moving frozen funds": {
			method: "eth_estimateGas",
			params: []any{toFrozen, "latest", overrides},
		},
		"eth_estimateGas from frozen": {
			method: "eth_estimateGas",
			params: []any{fromFrozen, "latest", overrides},
		},
		"eth_simulateV1": {
			method: "eth_simulateV1",
			params: []any{map[string]any{"blockStateCalls": []any{map[string]any{"stateOverrides": overrides, "calls": []any{toFrozen}}}}, "latest"},
		},
		"eth_simulateV1 from frozen": {
			method: "eth_simulateV1",
			params: []any{map[string]any{"blockStateCalls": []any{map[string]any{"stateOverrides": overrides, "calls": []any{fromFrozen}}}}, "latest"},
		},
		"debug_traceCall": {
			method: "debug_traceCall",
			params: []any{toFrozen, "latest", map[string]any{"tracer": "callTracer", "stateOverrides": overrides}},
		},
		"trace_call": {
			method: "trace_call",
			params: []any{toFrozen, []string{"trace"}, "latest", map[string]any{"StateOverrides": overrides}},
		},
		"trace_callMany": {
			method: "trace_callMany",
			params: []any{[]any{[]any{toFrozen, []string{"trace"}}}, "latest", map[string]any{"StateOverrides": overrides}},
		},
	}
	for name, enabled := range map[string]bool{"enabled": true, "disabled": false} {
		t.Run(name, func(t *testing.T) {
			upgrades := opera.GetCantoUpgrades()
			upgrades.AccountFreeze = enabled
			net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{
				Upgrades: &upgrades,
			})
			client, err := net.GetClient()
			require.NoError(t, err)
			defer client.Close()

			for name, test := range cases {
				t.Run(name, func(t *testing.T) {
					var result json.RawMessage
					err := client.Client().Call(&result, test.method, test.params...)
					if !enabled {
						require.NoError(t, err)
					}
					require.Equal(t, enabled, strings.Contains(fmt.Sprint(err)+string(result), "account is frozen"))
				})
			}
		})
	}
}

func TestAccountFreeze_RPCAppliesTheFreezeOnlyToCallsWithASender(t *testing.T) {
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

	frozen := tests.NewAccount().Address()
	freeze(t, net, reg, frozen, true)
	_, token := deployToken(t, net)
	tokenAbi, err := erc20.Erc20MetaData.GetAbi()
	require.NoError(t, err)
	mint, err := tokenAbi.Pack("mint", frozen, big.NewInt(1))
	require.NoError(t, err)
	// created last, as the tracing methods run on the state before the
	// transactions of the latest block
	sender := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18)).Address()

	// without a sender, a call runs as the zero address, which is exempt
	for name, from := range map[string]*common.Address{"with a sender": &sender, "without a sender": nil} {
		t.Run(name, func(t *testing.T) {
			call := map[string]any{"from": from, "to": token, "data": hexutil.Bytes(mint)}
			// eth_createAccessList is left out: it fills in a gas price, which
			// fails for lack of funds without a sender
			cases := map[string][]any{
				"eth_call":        {call, "latest"},
				"eth_estimateGas": {call, "latest"},
				"eth_simulateV1":  {map[string]any{"blockStateCalls": []any{map[string]any{"calls": []any{call}}}}, "latest"},
				"debug_traceCall": {call, "latest", map[string]any{"tracer": "callTracer"}},
				"trace_call":      {call, []string{"trace"}, "latest"},
				"trace_callMany":  {[]any{[]any{call, []string{"trace"}}}, "latest"},
			}
			for method, args := range cases {
				t.Run(method, func(t *testing.T) {
					var result json.RawMessage
					err := client.Client().Call(&result, method, args...)
					if from == nil {
						require.NoError(t, err)
						require.NotContains(t, string(result), `"error"`)
					}
					require.Equal(t, from != nil, strings.Contains(fmt.Sprint(err)+string(result), "account is frozen"))
				})
			}
		})
	}
}

// fieldsOf returns the fields of m named by the keys of names.
func fieldsOf(m map[string]any, names map[string]any) map[string]any {
	fields := map[string]any{}
	for name := range names {
		fields[name] = m[name]
	}
	return fields
}

// deployToken deploys an ERC-20 whose supply is held by the session sponsor.
func deployToken(t *testing.T, net *tests.IntegrationTestNet) (*erc20.Erc20, common.Address) {
	t.Helper()
	token, receipt, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *erc20.Erc20, error) {
		return erc20.DeployErc20(opts, backend, big.NewInt(1_000_000))
	})
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	return token, receipt.ContractAddress
}

// deployFundedPayer deploys a Payer holding amount wei of native S.
func deployFundedPayer(t *testing.T, net *tests.IntegrationTestNet, amount int64) (*payer.Payer, common.Address) {
	t.Helper()
	contract, receipt, err := tests.DeployContract(net, func(opts *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *payer.Payer, error) {
		opts.Value = big.NewInt(amount)
		return payer.DeployPayer(opts, backend)
	})
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	return contract, receipt.ContractAddress
}

// poolContentFrom returns the pending and queued pool transactions of account.
func poolContentFrom(t *testing.T, net *tests.IntegrationTestNet, account common.Address) map[string]map[string]any {
	t.Helper()
	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()
	var content map[string]map[string]any
	require.NoError(t, client.Client().Call(&content, "txpool_contentFrom", account))
	return content
}

// freeze sets the freeze status of account and waits until the pool has seen it.
func freeze(t *testing.T, net *tests.IntegrationTestNet, reg *freeze_registry.Registry, account common.Address, value bool) *types.Receipt {
	t.Helper()
	var tx *types.Transaction
	receipt, err := net.Apply(func(opts *bind.TransactOpts) (*types.Transaction, error) {
		var err error
		tx, err = reg.SetFrozen(opts, account, value)
		return tx, err
	})
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()
	require.NoError(t, tests.WaitUntilTransactionIsRetiredFromPool(t, client, tx))
	return receipt
}

// optOut exempts the token contract at account from the freeze.
func optOut(t *testing.T, net *tests.IntegrationTestNet, reg *freeze_registry.Registry, account common.Address) {
	t.Helper()
	receipt, err := net.Apply(func(opts *bind.TransactOpts) (*types.Transaction, error) {
		return reg.SetOptedOut(opts, account, true)
	})
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
}

// unsentOpts returns options that make a contract binding sign but not send.
func unsentOpts(t *testing.T, net *tests.IntegrationTestNet, account *tests.Account) *bind.TransactOpts {
	t.Helper()
	opts, err := net.GetTransactOptions(account)
	require.NoError(t, err)
	opts.NoSend = true
	return opts
}

// valueTransfer signs a transfer of 1 wei from `from` to `to`.
func valueTransfer(t *testing.T, net *tests.IntegrationTestNet, from *tests.Account, to common.Address) *types.Transaction {
	t.Helper()
	return tests.CreateTransaction(t, net, &types.LegacyTx{To: &to, Value: big.NewInt(1), Gas: 21_000}, from)
}

// sponsoredTransfer signs a transfer of 1 wei from `from` to `to` whose gas is
// to be paid by a sponsorship.
func sponsoredTransfer(t *testing.T, net *tests.IntegrationTestNet, from *tests.Account, to common.Address) *types.Transaction {
	t.Helper()
	tx := tests.SetTransactionDefaults(t, net, &types.LegacyTx{To: &to, Value: big.NewInt(1), Gas: 21_000}, from)
	tx.GasPrice = big.NewInt(0)
	return tests.SignTransaction(t, net.GetChainId(), tx, from)
}

// waitBlocks lets n blocks pass by sending a transaction for each.
func waitBlocks(t *testing.T, net *tests.IntegrationTestNet, n int) {
	t.Helper()
	for range n {
		_, err := net.EndowAccount(common.Address{0x2}, big.NewInt(1))
		require.NoError(t, err)
	}
}

// balanceOf returns the native S balance of account.
func balanceOf(t *testing.T, client *tests.PooledEthClient, account common.Address) *big.Int {
	t.Helper()
	balance, err := client.BalanceAt(t.Context(), account, nil)
	require.NoError(t, err)
	return balance
}
