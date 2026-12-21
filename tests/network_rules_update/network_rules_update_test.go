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

package network_rules_update

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/0xsoniclabs/sonic/api/ethapi"
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/netrules"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/proxy"
	"github.com/0xsoniclabs/sonic/gossip/contract/driverauth100"
	"github.com/0xsoniclabs/sonic/integration/makefakegenesis"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/contracts/driverauth"
	"github.com/0xsoniclabs/sonic/tests"
	"github.com/0xsoniclabs/sonic/tests/contracts/network_rules_extended"
	"github.com/0xsoniclabs/tosca/go/tosca/vm"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
)

func TestNetworkRule_Update_RulesChangeIsDelayedUntilNextEpochStart(t *testing.T) {
	require := require.New(t)
	net := tests.StartIntegrationTestNetWithFakeGenesis(t,
		tests.IntegrationTestNetOptions{
			Upgrades: tests.AsPointer(opera.GetAllegroUpgrades()),
		})

	client, err := net.GetClient()
	require.NoError(err)
	defer client.Close()

	type rulesType struct {
		Economy struct {
			MinBaseFee *big.Int
		}
	}

	var originalRules rulesType
	err = client.Client().Call(&originalRules, "eth_getRules", "latest")
	require.NoError(err)
	require.NotEqual(0, originalRules.Economy.MinBaseFee.Int64(), "MinBaseFee should be filled")

	newMinBaseFee := 1e3 * originalRules.Economy.MinBaseFee.Int64()
	updateRequest := rulesType{}
	updateRequest.Economy.MinBaseFee = new(big.Int).SetInt64(newMinBaseFee)

	// Update network rules
	tests.UpdateNetworkRules(t, net, updateRequest)

	// Network rule should not change - it must be an epoch bound
	var updatedRules rulesType
	err = client.Client().Call(&updatedRules, "eth_getRules", "latest")
	require.NoError(err)

	require.Equal(originalRules.Economy.MinBaseFee, updatedRules.Economy.MinBaseFee,
		"Network rules should not change - it must be an epoch bound")

	// produce a block to make sure the rule is not applied
	_, err = net.EndowAccount(common.Address{}, big.NewInt(1))
	require.NoError(err)

	blockBefore, err := client.BlockByNumber(t.Context(), nil)
	require.NoError(err)

	require.Less(blockBefore.BaseFee().Int64(), newMinBaseFee, "BaseFee should not reflect new MinBaseFee")

	// apply epoch change
	net.AdvanceEpoch(t, 1)

	// rule should be effective
	err = client.Client().Call(&updatedRules, "eth_getRules", "latest")
	require.NoError(err)

	require.Equal(newMinBaseFee, updatedRules.Economy.MinBaseFee.Int64(),
		"Network rules should become effective after epoch change")

	blockAfter, err := client.BlockByNumber(t.Context(), nil)
	require.NoError(err)

	require.GreaterOrEqual(blockAfter.BaseFee().Int64(), newMinBaseFee, "BaseFee should reflect new MinBaseFee")
}

func TestNetworkRule_Update_RulesChangeDuringEpoch_PreAllegro(t *testing.T) {
	require := require.New(t)
	net := tests.StartIntegrationTestNetWithFakeGenesis(t,
		tests.IntegrationTestNetOptions{
			Upgrades: tests.AsPointer(opera.GetSonicUpgrades()),
		})

	client, err := net.GetClient()
	require.NoError(err)
	defer client.Close()

	type rulesType struct {
		Economy struct {
			MinBaseFee *big.Int
		}
	}

	var originalRules rulesType
	err = client.Client().Call(&originalRules, "eth_getRules", "latest")
	require.NoError(err)
	require.NotEqual(0, originalRules.Economy.MinBaseFee.Int64(), "MinBaseFee should be filled")

	newMinBaseFee := 10 * originalRules.Economy.MinBaseFee.Int64()
	updateRequest := rulesType{}
	updateRequest.Economy.MinBaseFee = new(big.Int).SetInt64(newMinBaseFee)

	// Update network rules
	tests.UpdateNetworkRules(t, net, updateRequest)

	// Network rule applied immediately - only for pre-Allegro versions
	var updatedRules rulesType
	err = client.Client().Call(&updatedRules, "eth_getRules", "latest")
	require.NoError(err)

	require.Equal(updatedRules.Economy.MinBaseFee.Int64(), newMinBaseFee,
		"Network rules not changed")

	// produce a block to make sure the rule is applied
	_, err = net.EndowAccount(common.Address{}, big.NewInt(1))
	require.NoError(err)

	blockAfter, err := client.BlockByNumber(t.Context(), nil)
	require.NoError(err)

	require.GreaterOrEqual(blockAfter.BaseFee().Int64(), newMinBaseFee, "BaseFee should reflect new MinBaseFee")
}

func TestNetworkRule_Update_Restart_Recovers_Original_Value(t *testing.T) {
	require := require.New(t)
	net := tests.StartIntegrationTestNetWithFakeGenesis(t,
		tests.IntegrationTestNetOptions{
			Upgrades: tests.AsPointer(opera.GetAllegroUpgrades()),
		})

	client, err := net.GetClient()
	require.NoError(err)
	defer client.Close()

	type rulesType struct {
		Economy struct {
			MinBaseFee *big.Int
		}
	}

	var originalRules rulesType
	err = client.Client().Call(&originalRules, "eth_getRules", "latest")
	require.NoError(err)
	require.NotEqual(0, originalRules.Economy.MinBaseFee.Int64(), "MinBaseFee should be filled")

	newMinBaseFee := 1e3 * originalRules.Economy.MinBaseFee.Int64()
	updateRequest := rulesType{}
	updateRequest.Economy.MinBaseFee = new(big.Int).SetInt64(newMinBaseFee)

	// Update network rules
	tests.UpdateNetworkRules(t, net, updateRequest)

	// Restart the network, since the rules happened within a current epoch
	// it should not be applied immediately but persisted to be applied at the end of the epoch.
	err = net.RestartWithExportImport()
	require.NoError(err)

	client2, err := net.GetClient()
	require.NoError(err)
	defer client2.Close()

	// produce a block to make sure the rule is not applied
	_, err = net.EndowAccount(common.Address{}, big.NewInt(1))
	require.NoError(err)

	blockAfterRestart, err := client2.BlockByNumber(t.Context(), nil)
	require.NoError(err)

	require.Less(blockAfterRestart.BaseFee().Int64(), newMinBaseFee, "BaseFee should not reflect new MinBaseFee")

	// Network rule should not change - it must be an epoch bound
	var updatedRules rulesType
	err = client2.Client().Call(&updatedRules, "eth_getRules", "latest")
	require.NoError(err)

	require.Equal(originalRules.Economy.MinBaseFee, updatedRules.Economy.MinBaseFee,
		"Network rules should not change - it must be an epoch bound")

	// apply epoch change
	net.AdvanceEpoch(t, 1)

	// rule change should be effective
	err = client2.Client().Call(&updatedRules, "eth_getRules", "latest")
	require.NoError(err)

	require.Equal(newMinBaseFee, updatedRules.Economy.MinBaseFee.Int64(),
		"Network rules should become effective after epoch change")

	blockAfter, err := client2.BlockByNumber(t.Context(), nil)
	require.NoError(err)

	require.GreaterOrEqual(blockAfter.BaseFee().Int64(), newMinBaseFee, "BaseFee should reflect new MinBaseFee")
}

func TestNetworkRules_UpdateMaxEventGas_DropsLargeGasTxs(t *testing.T) {
	require := require.New(t)
	net := tests.StartIntegrationTestNetWithFakeGenesis(t,
		tests.IntegrationTestNetOptions{
			Upgrades: tests.AsPointer(opera.GetAllegroUpgrades()),
		})

	client, err := net.GetClient()
	require.NoError(err)
	defer client.Close()

	newAccount := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))

	// make a transaction with over 20M gas
	tx := tests.CreateTransaction(t, net, &types.LegacyTx{
		To:    &common.Address{1},
		Gas:   21_000_000,
		Nonce: 1, // High nonce that cannot be executed yet but will not be dropped from the txpool
	}, newAccount)

	err = client.SendTransaction(t.Context(), tx)
	require.NoError(err, "failed to send high gas transaction")

	var content map[string]map[string]map[string]*ethapi.RPCTransaction
	err = client.Client().Call(&content, "txpool_content")
	require.NoError(err, "failed to get tx pool status")
	require.Equal(1, len(content["queued"]), "expected the high gas tx to be in the queued section of the tx pool")

	type rulesType struct {
		Economy  struct{ Gas opera.GasRules }
		Upgrades struct{ Brio bool }
	}

	var originalRules rulesType
	err = client.Client().Call(&originalRules, "eth_getRules", "latest")
	require.NoError(err)
	require.NotNil(originalRules.Economy.Gas, "GasRules should be filled")
	require.NotEqual(0, originalRules.Economy.Gas.MaxEventGas, "GasRules should be filled")

	updatedRules := originalRules
	defaultGasRules := opera.DefaultGasRules()
	defaultGasRules.MaxEventGas = 16_777_216 // inspired by params.MaxTxGas
	updatedRules.Economy.Gas = defaultGasRules

	// Update network rules
	tests.UpdateNetworkRules(t, net, updatedRules)

	err = client.Client().Call(&content, "txpool_content")
	require.NoError(err, "failed to get tx pool status")
	require.Equal(1, len(content["queued"]), "expected the high gas tx to be in the queued section of the tx pool")

	// reach epoch ceiling to apply the new rules
	net.AdvanceEpoch(t, 1)

	err = client.Client().Call(&content, "txpool_content")
	require.NoError(err, "failed to get tx pool status")
	require.Equal(0, len(content["queued"]))
}

func TestNetworkRule_MinEventGas_AllowsChangingRules(t *testing.T) {

	require := require.New(t)
	net := tests.StartIntegrationTestNetWithFakeGenesis(t,
		tests.IntegrationTestNetOptions{
			Upgrades: tests.AsPointer(opera.GetSonicUpgrades()),
		})

	client, err := net.GetClient()
	require.NoError(err)
	defer client.Close()

	var rules opera.Rules
	data, err := json.Marshal(rules)
	require.NoError(err)

	abi, err := driverauth100.ContractMetaData.GetAbi()
	require.NoError(err)

	input, err := abi.Pack("updateNetworkRules", data)
	require.NoError(err)

	gasPrice, err := client.SuggestGasPrice(t.Context())
	require.NoError(err)

	msg := ethereum.CallMsg{
		From:     net.GetSessionSponsor().Address(),
		To:       &driverauth.ContractAddress,
		GasPrice: gasPrice.Mul(gasPrice, big.NewInt(10)),
		Data:     input,
	}

	gas, err := client.EstimateGas(t.Context(), msg)
	require.NoError(err)

	defaultGasRules := opera.DefaultGasRules()

	require.Less(gas, defaultGasRules.MaxEventGas, "Gas should be less than MaxEventGas")
	require.Less(gas, opera.UpperBoundForRuleChangeGasCosts(), "Gas should be less than upper bound for rule change gas costs")

	require.Less(gas, opera.UpperBoundForRuleChangeGasCosts()/10, "There should be a factor of 10 head room for gas costs")

	// Check that these two properties do not contradict each other
	require.Less(opera.UpperBoundForRuleChangeGasCosts(), defaultGasRules.MaxEventGas, "Upper bound for rule change gas costs should be less than MaxEventGas")
}

func TestNetworkRules_PragueFeaturesBecomeAvailableWithAllegroUpgrade(t *testing.T) {
	net := tests.StartIntegrationTestNetWithFakeGenesis(t,
		tests.IntegrationTestNetOptions{
			// Explicitly set the network to use the Sonic Hard Fork
			Upgrades: tests.AsPointer(opera.GetSonicUpgrades()),
			// Use 2 nodes to test the rules update propagation
			NumNodes: 2,
		},
	)

	account := tests.MakeAccountWithBalance(t, net, big.NewInt(1e18))

	t.Run("expectations before sonic-allegro hardfork", func(t *testing.T) {
		forEachClientInNet(t, net, func(t *testing.T, client *tests.PooledEthClient) {
			tx := makeSetCodeTx(t, net, account)
			err := client.SendTransaction(t.Context(), tx)
			require.ErrorContains(t,
				err, evmcore.ErrTxTypeNotSupported.Error(),
				"SetCodeTx cannot be accepted before Prague hard fork")
		})
	})

	// Update network rules to enable the Allegro Hard Fork
	type rulesType struct {
		Upgrades struct{ Allegro bool }
	}
	rulesDiff := rulesType{
		Upgrades: struct{ Allegro bool }{Allegro: true},
	}
	tests.UpdateNetworkRules(t, net, rulesDiff)

	// reach epoch ceiling to apply the new rules
	net.AdvanceEpoch(t, 1)

	// Give the account extra balance for the SetCodeTx it will submit below.
	receipt, err := net.EndowAccount(account.Address(), big.NewInt(1e18))
	require.NoError(t, err, "failed to endow account with balance")
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

	t.Run("expectations before sonic-allegro hardfork", func(t *testing.T) {

		// Submit a transaction that requires the new behavior.
		//
		// Activating Allegro happens at an epoch boundary, which triggers a
		// reorg in the tx pool. During that reorg the pool re-derives the fork
		// flags and re-validates its content, and it may drop an already-accepted
		// transaction (demoteUnexecutables/reinjection in evmcore/tx_pool.go).
		// A dropped transaction is not resubmitted automatically, so a single
		// send is not enough to guarantee it is eventually mined. Resubmit until
		// a receipt is observed to be robust against that race.
		tx := makeSetCodeTx(t, net, account)
		receipt := runTxWithResubmit(t, net, tx)
		require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)

		delegationIndicator :=
			hexutil.MustDecode("0xEF01002A00000000000000000000000000000000000000")

		forEachClientInNet(t, net, func(t *testing.T, client *tests.PooledEthClient) {

			// Query receipt from each node, this will ensure that the transaction
			// is executed and the new rules are in effect on all nodes.
			err := tests.WaitFor(t.Context(), func(ctx context.Context) (bool, error) {
				_, err := client.TransactionReceipt(ctx, tx.Hash())
				if err != nil {
					return false, nil
				}
				return true, nil
			})
			require.NoError(t, err, "failed to get receipt for the transaction")

			code, err := client.CodeAt(t.Context(), account.Address(), nil)
			require.NoError(t, err)
			require.Equal(t, code, delegationIndicator)
		})
	})
}

func forEachClientInNet(
	t *testing.T,
	net *tests.IntegrationTestNet,
	fn func(t *testing.T, client *tests.PooledEthClient),
) {
	for i := 0; i < net.NumNodes(); i++ {
		t.Run(fmt.Sprintf("client%d", i), func(t *testing.T) {
			client, err := net.GetClientConnectedToNode(i)
			require.NoError(t, err)
			defer client.Close()
			fn(t, client)
		})
	}
}

func makeSetCodeTx(
	t *testing.T,
	net *tests.IntegrationTestNet,
	account *tests.Account,
) *types.Transaction {
	chainID := net.GetChainId()
	client, err := net.GetClient()
	require.NoError(t, err, "failed to get client for the network")
	nonce, err := client.PendingNonceAt(t.Context(), account.Address())
	require.NoError(t, err, "failed to get nonce for the account")
	authorization, err := types.SignSetCode(account.PrivateKey, types.SetCodeAuthorization{
		ChainID: *uint256.MustFromBig(chainID),
		Address: common.Address{42},
		Nonce:   nonce + 1,
	})
	require.NoError(t, err, "failed to sign SetCode authorization")

	txData := &types.SetCodeTx{
		// Gas estimation rejects SetCode transactions before Prague.
		Gas:      150_000,
		AuthList: []types.SetCodeAuthorization{authorization},
	}
	return tests.CreateTransaction(t, net, txData, account)
}

// runTxWithResubmit submits the given transaction and waits for its receipt,
// resubmitting periodically until the receipt is observed or the timeout is
// reached. Unlike net.Run, which sends the transaction exactly once, this
// tolerates the transaction being dropped by the tx pool (e.g. during the
// reorg that an epoch boundary / upgrade activation triggers) by resubmitting
// the same signed transaction until it lands.
func runTxWithResubmit(
	t *testing.T,
	net *tests.IntegrationTestNet,
	tx *types.Transaction,
) *types.Receipt {
	t.Helper()

	client, err := net.GetClient()
	require.NoError(t, err, "failed to get client for the network")
	defer client.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Second)
	defer cancel()

	var lastSubmit time.Time
	const resubmitInterval = 2 * time.Second
	for {
		if lastSubmit.IsZero() || time.Since(lastSubmit) >= resubmitInterval {
			// (Re)submit the transaction, tolerating benign errors:
			//   - ErrAlreadyKnown: still in the pool, keep waiting.
			//   - ErrNonceTooLow: already mined, the receipt is on its way.
			//   - ErrTxTypeNotSupported: this node has not applied the Allegro
			//     rules to its pool yet, keep retrying until it has.
			err := client.SendTransaction(ctx, tx)
			if err != nil &&
				!strings.Contains(err.Error(), evmcore.ErrAlreadyKnown.Error()) &&
				!strings.Contains(err.Error(), evmcore.ErrNonceTooLow.Error()) &&
				!strings.Contains(err.Error(), evmcore.ErrTxTypeNotSupported.Error()) {
				require.NoError(t, err, "failed to submit transaction")
			}
			lastSubmit = time.Now()
		}

		receipt, err := client.TransactionReceipt(ctx, tx.Hash())
		if err == nil {
			return receipt
		}

		select {
		case <-ctx.Done():
			t.Fatalf("transaction %s was never mined: %v", tx.Hash(), ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func TestNetworkRulesUpdate_BrioFeaturesBecomeAvailable_WhenBrioUpgradesEnabled(t *testing.T) {
	// This Test verifies that the Brio upgrade features (namely CLZ opcode)
	// become available when the Brio upgrade is enabled via network rules update.

	code := []byte{
		byte(vm.PUSH1), 0x00, // constant input for CLZ
		byte(vm.CLZ),  // count leading zeros
		byte(vm.STOP), // stop
	}

	address := common.HexToAddress("0x42")
	net := tests.StartIntegrationTestNet(t,
		tests.IntegrationTestNetOptions{
			Upgrades: tests.AsPointer(opera.GetSonicUpgrades()),
			Accounts: []makefakegenesis.Account{{
				Name:    "account",
				Address: address,
				Code:    code,
			}},
		},
	)

	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()

	// get current network rules
	var rules opera.Rules
	err = client.Client().Call(&rules, "eth_getRules", "latest")
	require.NoError(t, err)
	require.False(t, rules.Upgrades.Brio, "Brio upgrade should be disabled initially")

	for _, upgrade := range opera.GetAllHardForksInOrder() {
		// update network
		rules.Upgrades = upgrade
		tests.UpdateNetworkRules(t, net, rules)
		// reach epoch ceiling to apply the new rules
		net.AdvanceEpoch(t, 1)

		txData := &types.LegacyTx{
			Gas: 58_000,
			To:  &address,
		}
		tx := tests.CreateTransaction(t, net, txData, net.GetSessionSponsor())
		receipt, err := net.Run(tx)
		require.NoError(t, err)
		if !upgrade.Brio {
			require.Equal(t, types.ReceiptStatusFailed, receipt.Status)
		} else {
			require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
		}
	}
}

func TestNetworkRulesUpdate_AllegroAndBrioCannotBeDisabledOnceEnabled(t *testing.T) {
	net := tests.StartIntegrationTestNetWithFakeGenesis(t,
		tests.IntegrationTestNetOptions{
			Upgrades: tests.AsPointer(opera.GetBrioUpgrades()),
		},
	)

	// Verify that both Allegro and Brio are enabled initially
	rules := tests.GetNetworkRules(t, net)
	require.True(t, rules.Upgrades.Allegro, "Allegro should be enabled initially")
	require.True(t, rules.Upgrades.Brio, "Brio should be enabled initially")

	t.Run("Allegro upgrade cannot be disabled", func(t *testing.T) {
		type rulesType struct {
			Upgrades struct{ Allegro bool }
		}
		tests.UpdateNetworkRules(t, net, rulesType{
			Upgrades: struct{ Allegro bool }{Allegro: false},
		})
		net.AdvanceEpoch(t, 1)

		rules := tests.GetNetworkRules(t, net)
		require.True(t, rules.Upgrades.Allegro,
			"Allegro should still be enabled after attempting to disable it")
	})

	t.Run("Brio upgrade cannot be disabled", func(t *testing.T) {
		type rulesType struct {
			Upgrades struct{ Brio bool }
		}
		tests.UpdateNetworkRules(t, net, rulesType{
			Upgrades: struct{ Brio bool }{Brio: false},
		})
		net.AdvanceEpoch(t, 1)

		rules := tests.GetNetworkRules(t, net)
		require.True(t, rules.Upgrades.Brio,
			"Brio should still be enabled after attempting to disable it")
	})
}

func TestNetworkRulesUpdate_FromCantoOn_RulesComeFromTheContract(t *testing.T) {
	for name, upgrades := range map[string]opera.Upgrades{
		"Canto genesis": opera.GetCantoUpgrades(),
		"Brio to Canto": opera.GetBrioUpgrades(),
	} {
		t.Run(name, func(t *testing.T) {
			net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{Upgrades: &upgrades})
			if !upgrades.Canto {
				rules := tests.GetNetworkRules(t, net)
				rules.Upgrades.Canto = true
				tests.UpdateNetworkRules(t, net, rules)
				net.AdvanceEpoch(t, 1)
			}
			activated := tests.GetNetworkRules(t, net)
			require.True(t, activated.Upgrades.Canto)
			client, err := net.GetClient()
			require.NoError(t, err)
			defer client.Close()
			code, err := client.CodeAt(t.Context(), netrules.GetAddress(), nil)
			require.NoError(t, err)
			require.Equal(t, proxy.GetCode(), code)

			// the first seal from Canto on keeps the rules
			net.AdvanceEpoch(t, 1)
			before := tests.GetNetworkRules(t, net)
			require.Equal(t, activated, before)

			rules := before.Copy()
			rules.Economy.MinBaseFee = new(big.Int).Mul(before.Economy.MinBaseFee, big.NewInt(10))
			rules.Economy.BlockMissedSlack++
			tests.UpdateNetworkRules(t, net, rules)
			require.Equal(t, before, tests.GetNetworkRules(t, net))

			net.AdvanceEpoch(t, 1)

			after := tests.GetNetworkRules(t, net)
			require.Equal(t, rules.Economy.MinBaseFee, after.Economy.MinBaseFee)
			require.Equal(t, rules.Economy.BlockMissedSlack, after.Economy.BlockMissedSlack)
		})
	}
}

func TestNetworkRulesUpdate_ContractWithMoreFields_IgnoresTheFieldsThisClientDoesNotKnow(t *testing.T) {
	upgrades := opera.GetCantoUpgrades()
	net := tests.StartIntegrationTestNet(t, tests.IntegrationTestNetOptions{Upgrades: &upgrades})
	client, err := net.GetClient()
	require.NoError(t, err)
	defer client.Close()

	// the proxy switches to an implementation with one field more, before any hard fork using it
	implementation := tests.MustDeployContract(t, net, network_rules_extended.DeployNetworkRulesExtended)
	rulesProxy, err := proxy.NewProxy(netrules.GetAddress(), client)
	require.NoError(t, err)
	receipt, err := net.Apply(func(o *bind.TransactOpts) (*types.Transaction, error) {
		return rulesProxy.Update(o, implementation)
	})
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	contract, err := network_rules_extended.NewNetworkRulesExtended(netrules.GetAddress(), client)
	require.NoError(t, err)

	rules := tests.GetNetworkRules(t, net)
	rules.Economy.BlockMissedSlack++
	known, err := netrules.Encode(rules)
	require.NoError(t, err)
	extra := common.MaxHash.Big()
	values := [netrules.FieldCount + 1]*big.Int{netrules.FieldCount: extra}
	copy(values[:], known[:])
	receipt, err = net.Apply(func(o *bind.TransactOpts) (*types.Transaction, error) {
		return contract.Set(o, values)
	})
	require.NoError(t, err)
	require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
	stored, err := client.StorageAt(t.Context(), netrules.GetAddress(), netrules.SlotFor(netrules.FieldCount), nil)
	require.NoError(t, err)
	require.Equal(t, common.BigToHash(extra).Bytes(), stored)

	net.AdvanceEpoch(t, 1)
	require.Equal(t, rules, tests.GetNetworkRules(t, net))
}
