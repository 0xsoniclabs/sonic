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

package rpctest

import (
	"crypto/ecdsa"
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
)

// This file contains utility functions and types for the RPC tests.

// Wallet is a simple wrapper around an ECDSA private key,
// providing a method to get the corresponding address.
type Wallet struct {
	PrivateKey *ecdsa.PrivateKey
}

// NewWallet creates a new wallet with a random private key.
func NewWallet(t testing.TB) *Wallet {
	t.Helper()
	key, err := crypto.GenerateKey()
	require.NoError(t, err, "failed to generate wallet key")
	return &Wallet{
		PrivateKey: key,
	}
}

// Address returns the public address corresponding to the private key.
func (a *Wallet) Address() *common.Address {
	addr := crypto.PubkeyToAddress(a.PrivateKey.PublicKey)
	return &addr
}

// ToHexUint64 converts a uint64 to a hexutil.Uint64.
func ToHexUint64(i uint64) *hexutil.Uint64 {
	hu := hexutil.Uint64(i)
	return &hu
}

// ToHexUint converts a uint to a hexutil.Uint.
func ToHexUint(i uint) *hexutil.Uint {
	hu := hexutil.Uint(i)
	return &hu
}

// ToHexBigInt converts a big.Int to a hexutil.Big.
func ToHexBigInt(i *big.Int) *hexutil.Big {
	if i == nil {
		return nil
	}
	hu := hexutil.Big(*i)
	return &hu
}

// ToHexBytes converts a byte slice to a hexutil.Bytes.
func ToHexBytes(b []byte) *hexutil.Bytes {
	hb := hexutil.Bytes(b)
	return &hb
}

// ConvertBlock converts a recorded go-ethereum block, together with the receipts
// of its transactions, into an entry of the fake backend's block history.
//
// The header is taken as recorded: it is the block the RPC layer must report, even
// when the receipts were produced by re-executing the block elsewhere. Receipts
// are looked up by transaction hash and may be missing, in which case the
// transaction is recorded without one.
func ConvertBlock(block *types.Block, receipts map[common.Hash]*types.Receipt) Block {
	header := block.Header()

	result := Block{
		Number:     header.Number.Uint64(),
		Time:       header.Time,
		Hash:       block.Hash(),
		ParentHash: header.ParentHash,
		BaseFee:    header.BaseFee,
		Difficulty: header.Difficulty,
		GasLimit:   header.GasLimit,
		GasUsed:    header.GasUsed,
		Root:       header.Root,
		TxHash:     header.TxHash,
	}

	// Set PrevRandao (MixDigest in the header, used as PREVRANDAO post-merge)
	if header.MixDigest != (common.Hash{}) {
		result.PrevRandao = header.MixDigest
	}

	if len(block.Transactions()) > 0 {
		result.Transactions = make(map[common.Hash]*Transaction, len(block.Transactions()))
		for i, tx := range block.Transactions() {
			result.Transactions[tx.Hash()] = NewTransaction(
				tx,
				header.Number.Uint64(),
				uint64(i),
				receipts[tx.Hash()],
			)
		}
	}

	return result
}

// ToEvmHeader converts a Block to an evmcore.EvmHeader under the given network
// rules.
//
// The conversion itself is delegated to evmcore.ToEvmHeader, so the fake backend
// reports whatever production would report for the same block - including the
// upgrade-gated fields (base fee, prev randao, withdrawals hash) and any field
// added there later.
//
// Two fields cannot come from that path and are assigned afterwards:
//
//   - Hash: inter.Block.Hash() commits to every field of an inter.Block, so a
//     recorded foreign block's hash is not reproducible from one. The Block's
//     recorded hash is what the RPC layer must report.
//   - TxHash: evmcore.ToEvmHeader leaves it unset; in production it is derived
//     from the transactions by evmcore.NewEvmBlock. The fake backend also serves
//     bare headers, which have no transactions to derive it from.
func ToEvmHeader(block Block, rules opera.Rules) *evmcore.EvmHeader {
	builder := inter.NewBlockBuilder().
		WithNumber(block.Number).
		WithParentHash(block.ParentHash).
		WithStateRoot(block.Root).
		WithTime(inter.FromUnix(int64(block.Time))).
		WithGasLimit(block.GasLimit).
		WithGasUsed(block.GasUsed).
		WithDifficulty(difficultyOf(block)).
		WithPrevRandao(block.PrevRandao)
	// A recorded pre-London block has no base fee.
	if block.BaseFee != nil {
		builder.WithBaseFee(block.BaseFee)
	}

	header := evmcore.ToEvmHeader(builder.Build(), block.ParentHash, rules)
	header.Hash = block.Hash
	header.TxHash = block.TxHash
	return header
}

// difficultyOf returns the block's difficulty as the uint64 an inter.Block
// carries. A block without a difficulty, and one whose difficulty exceeds what
// an inter.Block can hold, report zero -- the value every Sonic block has.
func difficultyOf(block Block) uint64 {
	if block.Difficulty == nil || !block.Difficulty.IsUint64() {
		return 0
	}
	return block.Difficulty.Uint64()
}

// ToBlockNum converts a uint64 to a *rpc.BlockNumber.
func ToBlockNum(i uint64) *rpc.BlockNumber {
	bn := rpc.BlockNumber(i)
	return &bn
}
