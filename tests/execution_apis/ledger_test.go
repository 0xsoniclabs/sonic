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

package execution_apis

import (
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/gossip"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/Fantom-foundation/lachesis-base/kvdb/memorydb"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/stretchr/testify/require"
)

// TestRecordedEVM_PostMergeBlocksReportTheRecordedEnvironment checks that a
// post-merge block runs under post-merge forks, and that PREVRANDAO, even if it is
// zero, and GASLIMIT report the recorded values.
func TestRecordedEVM_PostMergeBlocksReportTheRecordedEnvironment(t *testing.T) {
	// PREVRANDAO PUSH1 0 SSTORE GASLIMIT PUSH1 1 SSTORE; PUSH0 is only valid from
	// Shanghai on.
	code := []byte{0x44, 0x60, 0x00, 0x55, 0x45, 0x60, 0x01, 0x55, 0x5f}
	contract := common.Address{0x42}

	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	sender := crypto.PubkeyToAddress(key.PublicKey)

	for name, prevRandao := range map[string]common.Hash{
		"zero":     {},
		"non-zero": {0x12, 0x34},
	} {
		t.Run(name, func(t *testing.T) {
			store := evmstore.NewStore(memorydb.New(), gossip.MemTestStoreConfig(t.TempDir()).EVM, nil)
			require.NoError(t, store.Open())
			defer func() { require.NoError(t, store.Close()) }()

			db, err := openLiveState(store)
			require.NoError(t, err)
			before := common.Hash{0xff} // any value the code has to overwrite
			require.NoError(t, applyGenesisAlloc(db, types.GenesisAlloc{
				sender:   {Balance: big.NewInt(params.Ether)},
				contract: {Balance: new(big.Int), Code: code, Storage: map[common.Hash]common.Hash{{}: before}},
			}))

			config := params.MergedTestChainConfig
			tx := types.MustSignNewTx(key, types.LatestSigner(config), &types.LegacyTx{
				To: &contract, Gas: 100_000, GasPrice: big.NewInt(1),
			})
			zero := uint64(0)
			block := types.NewBlockWithHeader(&types.Header{
				Number:        big.NewInt(1),
				Difficulty:    new(big.Int),
				GasLimit:      1_000_000,
				BaseFee:       big.NewInt(1),
				MixDigest:     prevRandao,
				ExcessBlobGas: &zero,
				BlobGasUsed:   &zero,
			})

			evm := newRecordedEVM(config, []*types.Block{block})
			processor := evm.Start(1, 0, 0, db, &recordedChainStore{}, nil, opera.Rules{}, nil, common.Hash{}, nil)
			processor.Execute(types.Transactions{tx}, block.GasLimit(), 0)
			_, skipped, receipts, err := processor.Finalize()
			require.NoError(t, err)
			require.Zero(t, skipped)
			require.Len(t, receipts, 1)
			require.Equal(t, types.ReceiptStatusSuccessful, receipts[0].Status)
			require.Equal(t, prevRandao, db.GetState(contract, common.Hash{}))
			require.Equal(t, common.BigToHash(big.NewInt(1_000_000)), db.GetState(contract, common.Hash{31: 1}))
		})
	}
}
