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
	"crypto/mldsa"
	"slices"
	"testing"

	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/contracts/mldsa44"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/core/vm/program"
	"github.com/stretchr/testify/require"
)

func TestMldsa44Precompile_VerifiesSignaturesStartingWithCanto(t *testing.T) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA44())
	require.NoError(t, err)
	msg := []byte("message")
	sig, err := key.Sign(nil, msg, &mldsa.Options{})
	require.NoError(t, err)
	input := slices.Concat(key.PublicKey().Bytes(), sig, msg)
	tampered := slices.Clone(input)
	tampered[len(tampered)-1] ^= 1

	precompile := mldsa44.ContractAddress
	for name, upgrades := range map[string]opera.Upgrades{
		"Brio":  opera.GetBrioUpgrades(),
		"Canto": opera.GetCantoUpgrades(),
	} {
		t.Run(name, func(t *testing.T) {
			session := getIntegrationTestNetSession(t, upgrades)
			t.Parallel()
			client, err := session.GetClient()
			require.NoError(t, err)
			defer client.Close()

			valid, err := client.CallContract(t.Context(), ethereum.CallMsg{To: &precompile, Data: input}, nil)
			require.NoError(t, err)
			invalid, err := client.CallContract(t.Context(), ethereum.CallMsg{To: &precompile, Data: tampered}, nil)
			require.NoError(t, err)
			if upgrades.Canto {
				require.Equal(t, common.LeftPadBytes([]byte{1}, 32), valid)
				require.Equal(t, make([]byte, 32), invalid)
			} else {
				require.Empty(t, valid)
				require.Empty(t, invalid)
			}

			// The verifier stores the precompile's result in slot 0. It embeds the
			// input in its code, as passing it as call data would make the
			// transaction pay the calldata floor instead of its execution.
			sender := session.GetSessionSponsor()
			receipt, err := session.Run(CreateTransaction(t, session, &types.LegacyTx{
				Gas:  10_000_000,
				Data: program.New().ReturnViaCodeCopy(newMldsa44Verifier(input)).Bytes(),
			}, sender))
			require.NoError(t, err)
			require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
			verifier := receipt.ContractAddress

			estimate := func(accessList types.AccessList) uint64 {
				gas, err := client.EstimateGas(t.Context(), ethereum.CallMsg{
					From: sender.Address(), To: &verifier, AccessList: accessList,
				})
				require.NoError(t, err)
				return gas
			}
			withoutAccessList := estimate(nil)
			withAccessList := estimate(types.AccessList{{Address: precompile, StorageKeys: []common.Hash{}}})
			if upgrades.Canto {
				require.Greater(t, withAccessList, withoutAccessList, "the precompile must be warm")
			} else {
				require.Less(t, withAccessList, withoutAccessList, "an empty account is cold")
			}

			receipt, err = session.Run(CreateTransaction(t, session, &types.LegacyTx{
				To:  &verifier,
				Gas: 1_000_000,
			}, sender))
			require.NoError(t, err)
			require.Equal(t, types.ReceiptStatusSuccessful, receipt.Status)
			stored, err := client.StorageAt(t.Context(), verifier, common.Hash{}, receipt.BlockNumber)
			require.NoError(t, err)
			want := common.Hash{}
			if upgrades.Canto {
				want = common.BytesToHash([]byte{1})
			}
			require.Equal(t, want, common.BytesToHash(stored))
		})
	}
}

// newMldsa44Verifier returns code that hands the input appended to it to the
// ML-DSA-44 precompile and stores the result in slot 0.
func newMldsa44Verifier(input []byte) []byte {
	size := len(input)
	build := func(dataOffset int) *program.Program {
		return program.New().
			Push(size).Push(dataOffset).Push(0).Op(vm.CODECOPY).
			StaticCall(nil, mldsa44.ContractAddress, 0, size, size, 32).Op(vm.POP).
			Push(size).Op(vm.MLOAD).Push(0).Op(vm.SSTORE).
			Op(vm.STOP)
	}
	code := build(0)
	code = build(code.Size())
	return append(code.Bytes(), input...)
}
