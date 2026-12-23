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

package makegenesis

import (
	"crypto/ecdsa"
	"errors"
	"io"
	"math/big"
	"path/filepath"
	"testing"

	"github.com/0xsoniclabs/sonic/gossip/blockproc"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/drivertype"
	"github.com/0xsoniclabs/sonic/inter/iblockproc"
	"github.com/0xsoniclabs/sonic/inter/ier"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/genesis"
	"github.com/0xsoniclabs/sonic/opera/genesisstore"
	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/Fantom-foundation/lachesis-base/inter/pos"
	"github.com/Fantom-foundation/lachesis-base/lachesis"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestGenesisBuilder_NewGenesisBuilder_ReturnsErrorWhenTmpDirDoesNotExist(t *testing.T) {
	require := require.New(t)

	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	builder, err := NewGenesisBuilder(missingDir)

	require.Error(err)
	require.Nil(builder)
	require.Contains(err.Error(), "failed to create temporary dir")
}

func TestGenesisBuilder_ExecuteGenesisTxs_ExecutesTransactionsAccordingToUpgrades(t *testing.T) {
	rules := opera.FakeNetRules(opera.GetAllegroUpgrades())
	builder, err := NewGenesisBuilder(t.TempDir())
	require.NoError(t, err)

	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	address := crypto.PubkeyToAddress(key.PublicKey)
	builder.AddBalance(address, uint256.NewInt(1e18))

	finalizeBlockZero(t, builder, rules)

	setCodeTx := makeSetCodeTransaction(t, new(big.Int).SetUint64(rules.NetworkID), key)
	blockProc := DefaultBlockProc()

	// With sonic features and attempting to execute setcode tx: log.Crit is called and program exits.
	// https://github.com/0xsoniclabs/sonic/blob/03bd8b828db3ac51cb9b06254f9d33c75c12c8bd/gossip/blockproc/evmmodule/evm.go#L130
	// TODO: investigate the suitability of containing log.Crit inside of block processing
	err = builder.ExecuteGenesisTxs(blockProc, []*types.Transaction{setCodeTx})
	require.NoError(t, err)
}

func TestGenesisBuilder_ExecuteGenesisTxs_ReturnsErrorOfFinalize(t *testing.T) {
	builder, err := NewGenesisBuilder(t.TempDir())
	require.NoError(t, err)
	finalizeBlockZero(t, builder, opera.FakeNetRules(opera.GetAllegroUpgrades()))

	ctrl := gomock.NewController(t)
	_any := gomock.Any()
	injectedErr := errors.New("injected error")
	evmProcessor := blockproc.NewMockEVMProcessor(ctrl)
	evmProcessor.EXPECT().Execute(_any, _any, _any).Times(3)
	evmProcessor.EXPECT().Finalize().Return(nil, 0, nil, injectedErr)
	evmModule := blockproc.NewMockEVM(ctrl)
	evmModule.EXPECT().Start(_any, _any, _any, _any, _any, _any, _any, _any, _any, _any).Return(evmProcessor)
	blockProc := DefaultBlockProc()
	blockProc.EVMModule = evmModule

	err = builder.ExecuteGenesisTxs(blockProc, nil)
	require.ErrorIs(t, err, injectedErr)
}

func TestGenesisBuilder_ExecuteGenesisTxs_SealsAZeroMinGasPriceOnlyBeforeCanto(t *testing.T) {
	tests := map[string]struct {
		upgrades opera.Upgrades
		want     *big.Int
	}{
		"Brio":  {upgrades: opera.GetBrioUpgrades(), want: big.NewInt(0)},
		"Canto": {upgrades: opera.GetCantoUpgrades(), want: opera.FakeNetRules(opera.GetCantoUpgrades()).Economy.MinGasPrice},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			builder, err := NewGenesisBuilder(t.TempDir())
			require.NoError(t, err)
			finalizeBlockZero(t, builder, opera.FakeNetRules(test.upgrades))

			require.NoError(t, builder.ExecuteGenesisTxs(DefaultBlockProc(), nil))
			require.Equal(t, test.want, builder.currentEpoch.EpochState.Rules.Economy.MinGasPrice)
		})
	}
}

func TestGenesisBuilder_Build_CleansScratchDirAfterDBExport(t *testing.T) {
	testCases := map[string]struct {
		runExport func(s *genesisstore.Store) (io.Reader, error)
		dirName   string
	}{
		"live": {
			runExport: func(s *genesisstore.Store) (io.Reader, error) {
				return s.FwsLiveSection().GetReader()
			},
			dirName: "live-scratch",
		},
		"archive": {
			runExport: func(s *genesisstore.Store) (io.Reader, error) {
				return s.FwsArchiveSection().GetReader()
			},
			dirName: "archive-scratch",
		},
	}

	for name, tc := range testCases {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			tmpDir := t.TempDir()
			builder, err := NewGenesisBuilder(tmpDir)
			require.NoError(err)
			rules := opera.FakeNetRules(opera.GetAllegroUpgrades())

			store, err := builder.Build(genesis.Header{
				GenesisID:   hash.Zero,
				NetworkID:   rules.NetworkID,
				NetworkName: rules.Name,
			})
			require.NoError(err)

			scratchDir := filepath.Join(tmpDir, tc.dirName)

			reader, err := tc.runExport(store)
			require.NoError(err)

			// read a single byte to ensure the reader is used and the export is complete
			singleByte := make([]byte, 1)
			n, err := reader.Read(singleByte)
			require.Equal(n, 1)
			require.NoError(err)

			require.NoDirExists(scratchDir)
		})
	}
}

func finalizeBlockZero(t *testing.T, builder *GenesisBuilder, rules opera.Rules) {
	t.Helper()

	genesisTime := inter.Timestamp(1234)

	builder.SetCurrentEpoch(ier.LlrIdxFullEpochRecord{
		LlrFullEpochRecord: ier.LlrFullEpochRecord{
			BlockState: iblockproc.BlockState{
				LastBlock: iblockproc.BlockCtx{
					Idx:     0,
					Time:    genesisTime,
					Atropos: hash.Event{},
				},
				FinalizedStateRoot:    hash.Hash{0x42},
				EpochGas:              0,
				EpochCheaters:         lachesis.Cheaters{},
				CheatersWritten:       0,
				ValidatorStates:       make([]iblockproc.ValidatorBlockState, 0),
				NextValidatorProfiles: make(map[idx.ValidatorID]drivertype.Validator),
				DirtyRules:            nil,
				AdvanceEpochs:         0,
			},
			EpochState: iblockproc.EpochState{
				Epoch:                          1,
				EpochStart:                     genesisTime + 1,
				PrevEpochStart:                 genesisTime,
				EpochStateRoot:                 hash.Hash{0x43},
				Validators:                     pos.NewBuilder().Build(),
				ValidatorStates:                make([]iblockproc.ValidatorEpochState, 0),
				ValidatorProfiles:              make(map[idx.ValidatorID]drivertype.Validator),
				Rules:                          rules,
				EpochEndBlockHash:              hash.Hash{0x44},
				EpochEndExecutionPlanChainHash: hash.Hash{0x45},
				EpochSealingTxHashes:           []hash.Hash{{0x46}, {0x47}},
			},
		},
		Idx: 1,
	})

	_, _, err := builder.FinalizeBlockZero(rules, genesisTime)
	require.NoError(t, err)
}

func makeSetCodeTransaction(t *testing.T, chainID *big.Int, key *ecdsa.PrivateKey) *types.Transaction {
	t.Helper()

	address := crypto.PubkeyToAddress(key.PublicKey)

	auth := types.SetCodeAuthorization{
		Address: common.Address{},
		ChainID: *uint256.MustFromBig(chainID),
		Nonce:   0,
	}

	txData := types.SetCodeTx{
		To:        address,
		Gas:       550_000,
		GasFeeCap: uint256.NewInt(10_000_000_000),
		AuthList:  []types.SetCodeAuthorization{auth},
	}

	signer := types.LatestSignerForChainID(chainID)
	tx, err := types.SignTx(types.NewTx(&txData), signer, key)
	require.NoError(t, err)
	return tx
}
