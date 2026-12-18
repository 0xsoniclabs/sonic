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

package evmstore

import (
	"testing"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"

	"github.com/0xsoniclabs/sonic/evmcore"
)

func TestStore_SetCachedEvmBlock_RefusesBlocksReadWithoutTransactions(t *testing.T) {
	store := cachedStore()
	header := evmcore.EvmHeader{TxHash: types.EmptyRootHash}

	require.Panics(t, func() { store.SetCachedEvmBlock(1, &evmcore.EvmBlock{EvmHeader: header}) })
	require.Nil(t, store.GetCachedEvmBlock(1))

	complete := evmcore.NewEvmBlock(&header, types.Transactions{})
	store.SetCachedEvmBlock(2, complete)
	require.Same(t, complete, store.GetCachedEvmBlock(2))
}
