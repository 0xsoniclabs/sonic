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
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"os"
	"path/filepath"

	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/utils"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/holiman/uint256"

	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rlp"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/blockproc"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/drivermodule"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/eventmodule"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/evmmodule"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/sealmodule"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	"github.com/0xsoniclabs/sonic/gossip/gasprice"
	"github.com/0xsoniclabs/sonic/inter/iblockproc"
	"github.com/0xsoniclabs/sonic/inter/ibr"
	"github.com/0xsoniclabs/sonic/inter/ier"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/genesis"
	"github.com/0xsoniclabs/sonic/opera/genesisstore"

	mptIo "github.com/0xsoniclabs/carmen/go/database/mpt/io"
	carmen "github.com/0xsoniclabs/carmen/go/state"
)

type GenesisBuilder struct {
	tmpStateDB    state.StateDB
	carmenDir     string
	carmenStateDb carmen.StateDB
	totalSupply   *uint256.Int

	blocks       []ibr.LlrIdxFullBlockRecord
	epochs       []ier.LlrIdxFullEpochRecord
	currentEpoch ier.LlrIdxFullEpochRecord

	tmpDir string // caller-owned directory for temporary genesis export data
}

type BlockProc struct {
	SealerModule     blockproc.SealerModule
	TxListenerModule blockproc.TxListenerModule
	PreTxTransactor  blockproc.TxTransactor
	PostTxTransactor blockproc.TxTransactor
	EventsModule     blockproc.ConfirmedEventsModule
	EVMModule        blockproc.EVM
}

func DefaultBlockProc() BlockProc {
	return BlockProc{
		SealerModule:     sealmodule.New(),
		TxListenerModule: drivermodule.NewDriverTxListenerModule(),
		PreTxTransactor:  drivermodule.NewDriverTxPreTransactor(),
		PostTxTransactor: drivermodule.NewDriverTxTransactor(),
		EventsModule:     eventmodule.New(),
		EVMModule:        evmmodule.New(),
	}
}

func (b *GenesisBuilder) AddBalance(acc common.Address, balance *uint256.Int) {
	if len(b.blocks) > 0 {
		panic("cannot add balance after block zero is finalized")
	}
	b.tmpStateDB.AddBalance(acc, balance, tracing.BalanceIncreaseGenesisBalance)
	b.totalSupply.Add(b.totalSupply, balance)
}

func (b *GenesisBuilder) SetCode(acc common.Address, code []byte) {
	if len(b.blocks) > 0 {
		panic("cannot add code after block zero is finalized")
	}
	b.tmpStateDB.SetCode(acc, code, tracing.CodeChangeGenesis)
}

func (b *GenesisBuilder) SetNonce(acc common.Address, nonce uint64) {
	if len(b.blocks) > 0 {
		panic("cannot add nonce after block zero is finalized")
	}
	b.tmpStateDB.SetNonce(acc, nonce, tracing.NonceChangeGenesis)
}

func (b *GenesisBuilder) SetStorage(acc common.Address, key, val common.Hash) {
	if len(b.blocks) > 0 {
		panic("cannot set storage after block zero is finalized")
	}
	b.tmpStateDB.SetState(acc, key, val)
}

func (b *GenesisBuilder) SetCurrentEpoch(er ier.LlrIdxFullEpochRecord) {
	b.currentEpoch = er
}

// AddCurrentEpoch appends the current epoch record to the genesis' epoch history.
// ExecuteGenesisTxs does this as part of sealing the genesis epoch; it is exported
// for genesis variants that bake no transactions at all and therefore do not run
// that step, since a genesis without any epoch record cannot be applied to a store.
func (b *GenesisBuilder) AddCurrentEpoch() {
	b.epochs = append(b.epochs, b.currentEpoch)
}

func (b *GenesisBuilder) TotalSupply() *big.Int {
	return b.totalSupply.ToBig()
}

func (b *GenesisBuilder) CurrentHash() hash.Hash {
	er := b.epochs[len(b.epochs)-1]
	return er.Hash()
}

// CacheSizes are the Carmen cache sizes a genesis builder runs with. The zero value asks for the
// minimum, which is what a genesis of a few hundred accounts needs.
//
// A bigger genesis needs more: it is written as a single block, and Carmen panics rather than writing
// out a node whose hash it has not computed yet, so a cache that cannot hold the whole genesis trie
// brings the process down with "unable to store account node with dirty hash".
type CacheSizes struct {
	LiveBytes    int64 // size of the live db cache, in bytes
	ArchiveBytes int64 // size of the archive cache, in bytes
	StateDbItems int   // number of data elements cached by the state db
}

// NewGenesisBuilder creates a builder for a new genesis. The given tmpDir is used as the
// parent directory for the Carmen database and data produced while exporting the state into the genesis
// store returned by Build. It must exist and remain available until that store has been
// fully read; removing it is the responsibility of the caller.
//
// The caches default to the minimum, since most genesis blocks are small; pass CacheSizes to import
// more accounts than that can hold.
func NewGenesisBuilder(tmpDir string, sizes ...CacheSizes) (*GenesisBuilder, error) {
	caches := CacheSizes{}
	if len(sizes) > 0 {
		caches = sizes[0]
	}
	caches.LiveBytes = max(caches.LiveBytes, 1)
	caches.ArchiveBytes = max(caches.ArchiveBytes, 1)
	caches.StateDbItems = max(caches.StateDbItems, 1024)

	carmenDir, err := os.MkdirTemp(tmpDir, "opera-tmp-genesis")
	if err != nil {
		return nil, fmt.Errorf("failed to create temporary dir for GenesisBuilder: %v", err)
	}
	carmenState, err := carmen.NewState(carmen.Parameters{
		Variant:      "go-file",
		Schema:       carmen.Schema(5),
		Archive:      carmen.S5Archive,
		Directory:    carmenDir,
		LiveCache:    caches.LiveBytes,
		ArchiveCache: caches.ArchiveBytes,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create carmen state; %s", err)
	}
	carmenStateDb := carmen.CreateCustomStateDBUsing(carmenState, caches.StateDbItems)
	tmpStateDB := evmstore.CreateCarmenStateDb(carmenStateDb, nil)

	return &GenesisBuilder{
		tmpStateDB:    tmpStateDB,
		carmenDir:     carmenDir,
		carmenStateDb: carmenStateDb,
		totalSupply:   new(uint256.Int),
		tmpDir:        tmpDir,
	}, nil
}

type dummyHeaderReturner struct {
	blocks []ibr.LlrIdxFullBlockRecord
}

func (d dummyHeaderReturner) Header(_ common.Hash, position uint64) *evmcore.EvmHeader {
	if position < uint64(len(d.blocks)) {
		return &evmcore.EvmHeader{
			Hash:    common.Hash(d.blocks[position].BlockHash),
			BaseFee: d.blocks[position].BaseFee,
		}
	}
	return &evmcore.EvmHeader{
		BaseFee: big.NewInt(0),
	}
}

// FinalizeBlockZero finalizes the genesis block 0 by computing the state root hash of
// the initial block and filling in other block header information. This function must
// be called before ExecuteGenesisTxs.
func (b *GenesisBuilder) FinalizeBlockZero(
	rules opera.Rules,
	genesisTime inter.Timestamp,
) (
	blockHash common.Hash,
	stateRoot common.Hash,
	err error,
) {
	if len(b.blocks) > 0 {
		return common.Hash{}, common.Hash{}, errors.New("block zero already finalized")
	}

	if rules.Upgrades.Allegro {
		if err := rules.Validate(opera.Rules{}); err != nil {
			return common.Hash{}, common.Hash{}, fmt.Errorf("invalid rules: %w", err)
		}
	}

	// construct state root of initial state
	if err := evmstore.EndBlockAndCommit(b.tmpStateDB, 0); err != nil {
		return common.Hash{}, common.Hash{}, fmt.Errorf("failed to finalize block zero: %w", err)
	}
	genesisStateRoot := b.tmpStateDB.GetStateHash()

	// construct the block record for the genesis block
	blockBuilder := inter.NewBlockBuilder().
		WithEpoch(1).
		WithNumber(0).
		WithParentHash(common.Hash{}).
		WithStateRoot(genesisStateRoot).
		WithTime(genesisTime).
		WithDuration(0).
		WithGasLimit(rules.Blocks.MaxBlockGas).
		WithGasUsed(0).
		WithBaseFee(gasprice.GetInitialBaseFee(rules.Economy)).
		WithPrevRandao(common.Hash{31: 1})

	block := blockBuilder.Build()
	llrBlock := ibr.FullBlockRecordFor(block, nil, nil)
	b.blocks = append(b.blocks, ibr.LlrIdxFullBlockRecord{
		LlrFullBlockRecord: *llrBlock,
		Idx:                0,
	})

	return common.Hash(b.blocks[0].BlockHash), genesisStateRoot, nil
}

func (b *GenesisBuilder) ExecuteGenesisTxs(blockProc BlockProc, genesisTxs types.Transactions) error {
	if len(b.blocks) == 0 {
		return errors.New("no block zero - run FinalizeBlockZero first")
	}

	bs, es := b.currentEpoch.BlockState.Copy(), b.currentEpoch.EpochState.Copy()
	es.Rules.Economy.MinGasPrice = big.NewInt(0) // < needed since genesis transactions have gas price 0

	blockCtx := iblockproc.BlockCtx{
		Idx:     bs.LastBlock.Idx + 1,
		Time:    bs.LastBlock.Time + 1,
		Atropos: hash.Event{},
	}

	sealer := blockProc.SealerModule.Start(blockCtx, bs, es)
	txListener := blockProc.TxListenerModule.Start(blockCtx, bs, es)
	chainConfig := opera.CreateTransientEvmChainConfig(
		es.Rules.NetworkID,
		// apply upgrades described in genesis rules, effect immediately
		[]opera.UpgradeHeight{{
			Upgrades: es.Rules.Upgrades,
			Height:   blockCtx.Idx,
		}},
		blockCtx.Idx,
	)
	evmProcessor := blockProc.EVMModule.Start(
		blockCtx.Idx, blockCtx.Time, blockCtx.Atropos.Epoch(), b.tmpStateDB, dummyHeaderReturner{b.blocks},
		func(l *core_types.Log) { txListener.OnNewLog(l) },
		es.Rules,
		chainConfig,
		common.Hash{0x01}, // non-zero PrevRandao necessary to enable Cancun
		nil,
	)

	// Execute genesis transactions
	evmProcessor.Execute(genesisTxs, es.Rules.Blocks.MaxBlockGas, math.MaxUint64)
	bs = txListener.Finalize()

	// Execute pre-internal transactions
	preInternalTxs := blockProc.PreTxTransactor.PopInternalTxs(blockCtx, bs, es, true, blockproc.NewNonceSource(b.tmpStateDB))
	evmProcessor.Execute(preInternalTxs, es.Rules.Blocks.MaxBlockGas, math.MaxUint64)
	bs = txListener.Finalize()

	// Seal epoch
	sealer.Update(bs, es)
	bs, es = sealer.SealEpoch(
		hash.Hash(b.blocks[len(b.blocks)-1].BlockHash),
		hash.Hash{},
		preInternalTxs,
	)
	txListener.Update(bs, es)

	// Execute post-internal transactions
	internalTxs := blockProc.PostTxTransactor.PopInternalTxs(blockCtx, bs, es, true, blockproc.NewNonceSource(b.tmpStateDB))
	evmProcessor.Execute(internalTxs, es.Rules.Blocks.MaxBlockGas, math.MaxUint64)

	evmBlock, numSkippedTxs, receipts, err := evmProcessor.Finalize()
	if err != nil {
		return err
	}
	for i, r := range receipts {
		if r.Status == 0 {
			return fmt.Errorf("genesis transaction %d of %d reverted", i, len(receipts))
		}
	}
	if numSkippedTxs != 0 {
		return fmt.Errorf("genesis transaction is skipped (num=%d)", numSkippedTxs)
	}
	bs = txListener.Finalize()
	bs.FinalizedStateRoot = hash.Hash(evmBlock.Root)

	bs.LastBlock = blockCtx

	receiptsStorage := make([]*types.ReceiptForStorage, len(receipts))
	for i, r := range receipts {
		receiptsStorage[i] = (*types.ReceiptForStorage)(r)
	}

	// construct the block record for the genesis block
	blockBuilder := inter.NewBlockBuilder().
		WithEpoch(1).
		WithNumber(uint64(blockCtx.Idx)).
		WithParentHash(common.Hash(b.blocks[len(b.blocks)-1].BlockHash)).
		WithStateRoot(common.Hash(bs.FinalizedStateRoot)).
		WithTime(evmBlock.Time).
		WithDuration(1).
		WithGasLimit(evmBlock.GasLimit).
		WithGasUsed(evmBlock.GasUsed).
		WithBaseFee(evmBlock.BaseFee).
		WithPrevRandao(evmBlock.PrevRandao)

	for txIndex, transaction := range evmBlock.Transactions {
		if !bytes.Equal(transaction.Hash().Bytes(), receipts[txIndex].TxHash.Bytes()) {
			return fmt.Errorf("genesis transaction hash %d of %d does not match with the receipt",
				txIndex, len(receipts))
		}
		blockBuilder.AddTransaction(transaction, receipts[txIndex])
	}

	block := blockBuilder.Build()
	llrBlock := ibr.FullBlockRecordFor(block, evmBlock.Transactions, receiptsStorage)
	b.blocks = append(b.blocks, ibr.LlrIdxFullBlockRecord{
		LlrFullBlockRecord: *llrBlock,
		Idx:                blockCtx.Idx,
	})

	// add epochs
	b.epochs = append(b.epochs, b.currentEpoch) // safe epoch 1
	b.currentEpoch = ier.LlrIdxFullEpochRecord{ // create epoch 2
		LlrFullEpochRecord: ier.LlrFullEpochRecord{
			BlockState: bs,
			EpochState: es,
		},
		Idx: es.Epoch,
	}
	b.epochs = append(b.epochs, b.currentEpoch)

	return nil
}

type memFile struct {
	*bytes.Buffer
}

func (f *memFile) Close() error {
	*f = memFile{}
	return nil
}

func (b *GenesisBuilder) Build(head genesis.Header) (*genesisstore.Store, error) {
	err := b.carmenStateDb.Close()
	if err != nil {
		return nil, fmt.Errorf("failed to close genesis carmen state; %s", err)
	}
	return genesisstore.NewStore(func(name string) (_ io.Reader, retErr error) {
		buf := &memFile{bytes.NewBuffer(nil)}
		if name == genesisstore.BlocksSection(0) {
			for i := len(b.blocks) - 1; i >= 0; i-- {
				_ = rlp.Encode(buf, b.blocks[i])
			}
			return buf, nil
		}
		if name == genesisstore.EpochsSection(0) {
			for i := len(b.epochs) - 1; i >= 0; i-- {
				_ = rlp.Encode(buf, b.epochs[i])
			}
			return buf, nil
		}
		if name == genesisstore.FwsLiveSection(0) {
			{
				scratchDir, err := utils.MakeTempDir(b.tmpDir, "live-scratch")
				if err != nil {
					return nil, fmt.Errorf("failed to create scratch dir for FWS live export; %v", err)
				}
				defer func() {
					retErr = errors.Join(retErr, scratchDir.Cleanup())
				}()

				err = mptIo.Export(context.Background(), mptIo.NewLog(), filepath.Join(b.carmenDir, "live"), buf, scratchDir.Path())
				if err != nil {
					return nil, err
				}
			}
		}
		if name == genesisstore.FwsArchiveSection(0) {
			{
				scratchDir, err := utils.MakeTempDir(b.tmpDir, "archive-scratch")
				if err != nil {
					return nil, fmt.Errorf("failed to create scratch dir for FWS archive export; %v", err)
				}
				defer func() {
					retErr = errors.Join(retErr, scratchDir.Cleanup())
				}()

				err = mptIo.ExportArchive(context.Background(), mptIo.NewLog(), filepath.Join(b.carmenDir, "archive"), buf, scratchDir.Path())
				if err != nil {
					return nil, err
				}
			}
		}
		if buf.Len() == 0 {
			return nil, errors.New("not found")
		}
		return buf, nil
	}, head, func() error {
		err := os.RemoveAll(b.carmenDir)
		*b = GenesisBuilder{}
		return err
	}), nil
}
