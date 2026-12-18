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

package freeze_test

import (
	"encoding/binary"
	"fmt"
	"math/big"
	"testing"

	carmen "github.com/0xsoniclabs/carmen/go/state"
	"github.com/0xsoniclabs/carmen/go/state/gostate"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

// accountTrieDepth is the number of branch nodes on the path from the state root
// to the registry's account, about as many as in a state of millions of accounts.
const accountTrieDepth = 6

// BenchmarkCachedRegistryChecker_Load_Miss times loading the registry's frozen
// list of a committed Carmen state into a new checker, with empty slot caches.
func BenchmarkCachedRegistryChecker_Load_Miss(b *testing.B) {
	siblings := registrySiblings()
	for _, size := range []int{1_000, 2_000, 5_000, 10_000, 20_000, 50_000} {
		b.Run(fmt.Sprintf("%d frozen", size), func(b *testing.B) {
			st, err := carmen.NewState(carmen.Parameters{
				Variant:   gostate.VariantGoFile,
				Schema:    carmen.Schema(5),
				Archive:   carmen.NoArchive,
				Directory: b.TempDir(),
				LiveCache: 1940 << 20, // a node's default
			})
			require.NoError(b, err)
			b.Cleanup(func() { _ = st.Close() })
			db := evmstore.CreateCarmenStateDb(carmen.CreateCustomStateDBUsing(st, 0), nil)

			block := uint64(0)
			nextBlock := func() {
				require.NoError(b, evmstore.EndBlockAndCommit(db, block))
				db.GetStateHash()
				block++
				db.BeginBlock(block)
			}
			db.BeginBlock(block)
			for _, address := range append(siblings, registry.GetAddress()) {
				db.CreateAccount(address)
				db.SetNonce(address, 1, tracing.NonceChangeUnspecified)
			}
			for i := range uint64(size) {
				if i > 0 && i%10_000 == 0 { // keeps a block's modified nodes within the node cache
					nextBlock()
				}
				db.SetState(registry.GetAddress(), registry.GetFrozenListEntrySlot(i), common.BytesToHash(account(i).Bytes()))
			}
			db.SetState(registry.GetAddress(), registry.GetFrozenListLengthSlot(), common.BigToHash(big.NewInt(int64(size))))
			nextBlock()

			upgrades := opera.Upgrades{AccountFreeze: true}
			var checker *freeze.CachedRegistryChecker
			for b.Loop() {
				b.StopTimer()
				// a new StateDB has empty slot caches; a small cross-block one is
				// quick to make and, like a node's full one, evicts on every insert
				db = evmstore.CreateCarmenStateDb(carmen.CreateCustomStateDBUsing(st, 1), nil)
				b.StartTimer()

				checker = freeze.NewCachedRegistryChecker(upgrades, db)
			}
			require.True(b, checker.IsFrozen(account(uint64(size-1))))
		})
	}
}

// registrySiblings returns, for each of the first accountTrieDepth nibbles of
// the registry's hashed address, an address whose hash first differs from it
// there, so each adds one branch node to the path to the registry.
func registrySiblings() []common.Address {
	target := crypto.Keccak256(registry.GetAddress().Bytes())
	siblings := make([]common.Address, accountTrieDepth)
	for found, i := 0, uint64(0); found < accountTrieDepth; i++ {
		a := common.Address{0xe}
		binary.BigEndian.PutUint64(a[12:], i)
		hash := crypto.Keccak256(a.Bytes())
		depth := 0
		for depth < accountTrieDepth && nibble(hash, depth) == nibble(target, depth) {
			depth++
		}
		if depth < accountTrieDepth && siblings[depth] == (common.Address{}) {
			siblings[depth] = a
			found++
		}
	}
	return siblings
}

// nibble returns the i-th nibble of b.
func nibble(b []byte, i int) byte {
	return b[i/2] >> (4 * (1 - i%2)) & 0xf
}

// account returns the i-th frozen account of the benchmark.
func account(i uint64) common.Address {
	a := common.Address{0xf}
	binary.BigEndian.PutUint64(a[12:], i)
	return a
}
