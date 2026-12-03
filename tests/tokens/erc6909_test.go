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

package tokens

import (
	"maps"
	"math/big"
	"slices"
	"testing"

	"github.com/0xsoniclabs/sonic/tests"
	"github.com/0xsoniclabs/sonic/tests/contracts/erc6909"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
)

func TestTokenStandards_ERC6909(t *testing.T) {
	allowanceBob := []erc6909Step{{alice, erc6909Approve(bob, 1, 50)}}
	operatorBob := []erc6909Step{{alice, erc6909SetOperator(bob, true)}}

	// Alice starts with 100 tokens of id 1.
	cases := map[string]tokenTest[erc6909.Erc6909, erc6909State]{
		"transfer with sufficient funds succeeds": {
			sender:   alice,
			action:   erc6909Transfer(carol, 1, 30),
			wantLogs: emits("Transfer", alice, alice, carol, 1, 30),
			want:     erc6909Held(balances{70, 0, 30}, 0, false),
		},
		"transfer of the entire balance succeeds": {
			sender:   alice,
			action:   erc6909Transfer(carol, 1, 100),
			wantLogs: emits("Transfer", alice, alice, carol, 1, 100),
			want:     erc6909Held(balances{0, 0, 100}, 0, false),
		},
		"transfer of zero tokens succeeds": {
			sender:   alice,
			action:   erc6909Transfer(carol, 1, 0),
			wantLogs: emits("Transfer", alice, alice, carol, 1, 0),
			want:     erc6909Held(balances{100, 0, 0}, 0, false),
		},
		"transfer to oneself succeeds": {
			sender:   alice,
			action:   erc6909Transfer(alice, 1, 30),
			wantLogs: emits("Transfer", alice, alice, alice, 1, 30),
			want:     erc6909Held(balances{100, 0, 0}, 0, false),
		},
		"transfer with insufficient funds fails": {
			sender: alice,
			action: erc6909Transfer(carol, 1, 101),
		},
		"transfer of an unminted id fails": {
			sender: alice,
			action: erc6909Transfer(carol, 2, 1),
		},

		"transferFrom by the holder succeeds without allowance": {
			sender:   alice,
			action:   erc6909TransferFrom(alice, carol, 1, 30),
			wantLogs: emits("Transfer", alice, alice, carol, 1, 30),
			want:     erc6909Held(balances{70, 0, 30}, 0, false),
		},
		"transferFrom with an allowance succeeds and decreases it": {
			setup:    allowanceBob,
			sender:   bob,
			action:   erc6909TransferFrom(alice, carol, 1, 40),
			wantLogs: emits("Transfer", bob, alice, carol, 1, 40),
			want:     erc6909Held(balances{60, 0, 40}, 10, false),
		},
		"transferFrom of the entire allowance succeeds": {
			setup:    allowanceBob,
			sender:   bob,
			action:   erc6909TransferFrom(alice, carol, 1, 50),
			wantLogs: emits("Transfer", bob, alice, carol, 1, 50),
			want:     erc6909Held(balances{50, 0, 50}, 0, false),
		},
		"transferFrom with the maximum allowance succeeds without decreasing it": {
			setup: []erc6909Step{{alice, func(o *bind.TransactOpts, c *erc6909.Erc6909, a tokenActors, _ *big.Int) (*types.Transaction, error) {
				return c.Approve(o, a[bob], big.NewInt(1), abi.MaxUint256)
			}}},
			sender:   bob,
			action:   erc6909TransferFrom(alice, carol, 1, 40),
			wantLogs: emits("Transfer", bob, alice, carol, 1, 40),
			want:     &erc6909State{balances{60, 0, 40}, *uint256.MustFromBig(abi.MaxUint256), false},
		},
		"transferFrom by an operator succeeds without using the allowance": {
			setup:    append(operatorBob, allowanceBob...),
			sender:   bob,
			action:   erc6909TransferFrom(alice, carol, 1, 60),
			wantLogs: emits("Transfer", bob, alice, carol, 1, 60),
			want:     erc6909Held(balances{40, 0, 60}, 50, true),
		},
		"transferFrom without approval fails": {
			sender: bob,
			action: erc6909TransferFrom(alice, carol, 1, 1),
		},
		"transferFrom exceeding the allowance fails": {
			setup:  allowanceBob,
			sender: bob,
			action: erc6909TransferFrom(alice, carol, 1, 51),
		},
		"transferFrom with an allowance but insufficient funds fails": {
			setup:  []erc6909Step{{alice, erc6909Approve(bob, 1, 200)}},
			sender: bob,
			action: erc6909TransferFrom(alice, carol, 1, 101),
		},
		"transferFrom with an allowance for another id fails": {
			setup:  []erc6909Step{{alice, erc6909Approve(bob, 2, 50)}},
			sender: bob,
			action: erc6909TransferFrom(alice, carol, 1, 1),
		},
		"transferFrom by an operator of another holder fails": {
			setup:  []erc6909Step{{carol, erc6909SetOperator(bob, true)}},
			sender: bob,
			action: erc6909TransferFrom(alice, carol, 1, 1),
		},
		"transferFrom by a revoked operator fails": {
			setup:  append(operatorBob, erc6909Step{alice, erc6909SetOperator(bob, false)}),
			sender: bob,
			action: erc6909TransferFrom(alice, carol, 1, 1),
		},

		"approve grants an allowance": {
			sender:   alice,
			action:   erc6909Approve(bob, 1, 20),
			wantLogs: emits("Approval", alice, bob, 1, 20),
			want:     erc6909Held(balances{100, 0, 0}, 20, false),
		},
		"approve overwrites a previous allowance": {
			setup:    allowanceBob,
			sender:   alice,
			action:   erc6909Approve(bob, 1, 20),
			wantLogs: emits("Approval", alice, bob, 1, 20),
			want:     erc6909Held(balances{100, 0, 0}, 20, false),
		},
		"approve of zero revokes the allowance": {
			setup:    allowanceBob,
			sender:   alice,
			action:   erc6909Approve(bob, 1, 0),
			wantLogs: emits("Approval", alice, bob, 1, 0),
			want:     erc6909Held(balances{100, 0, 0}, 0, false),
		},

		"setOperator grants an operator": {
			sender:   alice,
			action:   erc6909SetOperator(bob, true),
			wantLogs: emits("OperatorSet", alice, bob, true),
			want:     erc6909Held(balances{100, 0, 0}, 0, true),
		},
		"setOperator revokes an operator": {
			setup:    operatorBob,
			sender:   alice,
			action:   erc6909SetOperator(bob, false),
			wantLogs: emits("OperatorSet", alice, bob, false),
			want:     erc6909Held(balances{100, 0, 0}, 0, false),
		},
	}

	t.Parallel()
	session := tests.StartIntegrationTestNet(t).SpawnSession(t)
	supply := 100 * len(cases)
	token, deployment, shared := deployToken(t, session, deployErc6909(supply))

	t.Run("contract is correctly deployed for defined cases", func(t *testing.T) {
		require.Equal(t,
			emits("Transfer", deployer, zeroAddress, deployer, 1, supply),
			decodeTokenLogs(t, erc6909Events, deployment, shared, nil),
			"creating the contract must emit a Transfer of the entire supply from the zero address to the deployer")

		checkSupportedInterfaces(t, token.SupportsInterface, map[[4]byte]bool{
			erc165InterfaceId:  true,
			erc6909InterfaceId: true,
			erc1155InterfaceId: false,
		})
	})

	names := slices.Sorted(maps.Keys(cases))
	parties := newTokenParties(t, session, shared, len(names))
	fundTokenParties(t, session, token, parties, erc6909Transfer(alice, 1, 100))

	for i, name := range names {
		test, p := cases[name], parties[i]
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, step := range test.setup {
				applyAs(t, session, p.accounts[step.sender], true, issue(token, p, step.action))
			}
			before := observeErc6909(t, token, p.actors)
			receipt := applyAs(t, session, p.accounts[test.sender], test.want != nil, issue(token, p, test.action))

			after := observeErc6909(t, token, p.actors)
			require.Equal(t,
				test.wantLogs,
				decodeTokenLogs(t, erc6909Events, receipt, p.actors, nil),
				"the events emitted by the transaction; a reverted transaction emits none")
			if test.want == nil {
				require.Equal(t,
					before, after,
					"a reverted transaction must not change any balance, the allowance or the operator")
			} else {
				require.Equal(t,
					*test.want, after,
					"the balances of Alice, Bob and Carol for id 1, Bob's allowance over Alice's tokens of id 1, and whether Bob is Alice's operator after the transaction")
			}
		})
	}
}

// erc6909Events are the events as EIP-6909 specifies them.
var erc6909Events = parseEvents(`[
	{"type": "event", "name": "Transfer", "inputs": [
		{"name": "caller", "type": "address"},
		{"name": "sender", "type": "address", "indexed": true},
		{"name": "receiver", "type": "address", "indexed": true},
		{"name": "id", "type": "uint256", "indexed": true},
		{"name": "amount", "type": "uint256"}]},
	{"type": "event", "name": "OperatorSet", "inputs": [
		{"name": "owner", "type": "address", "indexed": true},
		{"name": "spender", "type": "address", "indexed": true},
		{"name": "approved", "type": "bool"}]},
	{"type": "event", "name": "Approval", "inputs": [
		{"name": "owner", "type": "address", "indexed": true},
		{"name": "spender", "type": "address", "indexed": true},
		{"name": "id", "type": "uint256", "indexed": true},
		{"name": "amount", "type": "uint256"}]}
]`)

type erc6909Step = tokenStep[erc6909.Erc6909]

type erc6909State struct {
	balances  balances    // of id 1
	allowance uint256.Int // of Bob over Alice's tokens of id 1
	operator  bool        // whether Bob is an operator for Alice
}

func erc6909Held(b balances, allowance uint64, operator bool) *erc6909State {
	return &erc6909State{b, *uint256.NewInt(allowance), operator}
}

func observeErc6909(t *testing.T, token *erc6909.Erc6909, a tokenActors) erc6909State {
	t.Helper()
	var s erc6909State
	id := big.NewInt(1)
	for i := range s.balances {
		balance, err := token.BalanceOf(nil, a[i], id)
		require.NoError(t, err, "balanceOf %v", tokenActor(i))
		require.True(t, balance.IsUint64(), "balanceOf %v exceeds uint64: %v", tokenActor(i), balance)
		s.balances[i] = balance.Uint64()
	}
	allowed, err := token.Allowance(nil, a[alice], a[bob], id)
	require.NoError(t, err, "allowance of Bob over Alice's tokens")
	s.allowance = *uint256.MustFromBig(allowed)
	operator, err := token.IsOperator(nil, a[alice], a[bob])
	require.NoError(t, err, "isOperator(Alice, Bob)")
	s.operator = operator
	return s
}

func deployErc6909(supply int) tests.ContractDeployer[erc6909.Erc6909] {
	return func(o *bind.TransactOpts, b bind.ContractBackend) (common.Address, *types.Transaction, *erc6909.Erc6909, error) {
		return erc6909.DeployErc6909(o, b, big.NewInt(1), big.NewInt(int64(supply)))
	}
}

func erc6909Transfer(receiver tokenActor, id, amount int64) tokenAction[erc6909.Erc6909] {
	return func(o *bind.TransactOpts, c *erc6909.Erc6909, a tokenActors, _ *big.Int) (*types.Transaction, error) {
		return c.Transfer(o, a[receiver], big.NewInt(id), big.NewInt(amount))
	}
}

func erc6909TransferFrom(sender, receiver tokenActor, id, amount int64) tokenAction[erc6909.Erc6909] {
	return func(o *bind.TransactOpts, c *erc6909.Erc6909, a tokenActors, _ *big.Int) (*types.Transaction, error) {
		return c.TransferFrom(o, a[sender], a[receiver], big.NewInt(id), big.NewInt(amount))
	}
}

func erc6909Approve(spender tokenActor, id, amount int64) tokenAction[erc6909.Erc6909] {
	return func(o *bind.TransactOpts, c *erc6909.Erc6909, a tokenActors, _ *big.Int) (*types.Transaction, error) {
		return c.Approve(o, a[spender], big.NewInt(id), big.NewInt(amount))
	}
}

func erc6909SetOperator(spender tokenActor, approved bool) tokenAction[erc6909.Erc6909] {
	return func(o *bind.TransactOpts, c *erc6909.Erc6909, a tokenActors, _ *big.Int) (*types.Transaction, error) {
		return c.SetOperator(o, a[spender], approved)
	}
}
