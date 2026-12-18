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

package freeze

import (
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/holiman/uint256"
)

// StateDB wraps the state an EVM runs on and records the first move of a
// frozen account's funds. Moves in reverted snapshots do not count.
type StateDB struct {
	vm.StateDB
	checker      Checker
	frozenMove   string         // describes the first frozen move, empty if none
	frozenMoveAt map[int]string // frozenMove when each snapshot was taken
}

// Wrap returns db with the frozen-move tracking used by the freeze, asking
// checker for the freeze status of addresses.
func Wrap(db vm.StateDB, checker Checker) *StateDB {
	return &StateDB{StateDB: db, checker: checker, frozenMoveAt: map[int]string{}}
}

func (s *StateDB) Snapshot() int {
	id := s.StateDB.Snapshot()
	s.frozenMoveAt[id] = s.frozenMove
	return id
}

func (s *StateDB) RevertToSnapshot(id int) {
	s.StateDB.RevertToSnapshot(id)
	s.frozenMove = s.frozenMoveAt[id]
}

// CheckCall returns the revert data of a call that started at snapshot if it
// moved frozen funds, and nil otherwise. After an earlier move it returns nil too,
// as the call that made that move fails and undoes this one.
func (s *StateDB) CheckCall(snapshot int) (revertData []byte) {
	if s.frozenMove != "" && s.frozenMoveAt[snapshot] == "" {
		return frozenRevertData(s.frozenMove)
	}
	return nil
}

// --- native token transfers ---
// AddBalance and SubBalance track every non-zero balance change of a frozen
// account.

func (s *StateDB) AddBalance(addr common.Address, amount *uint256.Int, reason tracing.BalanceChangeReason) uint256.Int {
	if !amount.IsZero() && s.checker.IsFrozen(addr) && s.frozenMove == "" {
		s.frozenMove = fmt.Sprintf("%v cannot move S", addr)
	}
	return s.StateDB.AddBalance(addr, amount, reason)
}

func (s *StateDB) SubBalance(addr common.Address, amount *uint256.Int, reason tracing.BalanceChangeReason) uint256.Int {
	if !amount.IsZero() && s.checker.IsFrozen(addr) && s.frozenMove == "" {
		s.frozenMove = fmt.Sprintf("%v cannot move S", addr)
	}
	return s.StateDB.SubBalance(addr, amount, reason)
}

// --- non-native token transfers ---
// AddLog tracks ERC-20, ERC-721, ERC-1155 and ERC-6909 transfer events from or
// to a frozen account.

func (s *StateDB) AddLog(log *types.Log) {
	if move := frozenTokenMove(s.checker, log); move != "" && s.frozenMove == "" {
		s.frozenMove = move
	}
	s.StateDB.AddLog(log)
}

var (
	transferTopic        = crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))
	transferSingleTopic  = crypto.Keccak256Hash([]byte("TransferSingle(address,address,address,uint256,uint256)"))
	transferBatchTopic   = crypto.Keccak256Hash([]byte("TransferBatch(address,address,address,uint256[],uint256[])"))
	erc6909TransferTopic = crypto.Keccak256Hash([]byte("Transfer(address,address,address,uint256,uint256)"))
)

// frozenTokenMove returns the reason a frozen token move fails if log is a
// standard ERC-20, ERC-721, ERC-1155 or ERC-6909 transfer event from or to a
// frozen account, emitted by a token not opted out, and "" otherwise. An
// ERC-1155 operator or ERC-6909 caller is not checked.
func frozenTokenMove(checker Checker, log *types.Log) string {
	var addresses []common.Hash
	switch topics := log.Topics; {
	// ERC-20: indexed topics = [event signature, from, to]
	case len(topics) == 3 && topics[0] == transferTopic:
		addresses = topics[1:]
	// ERC-721: indexed topics = [event signature, from, to, token id]
	case len(topics) == 4 && topics[0] == transferTopic:
		addresses = topics[1:3]
	// ERC-1155: indexed topics = [event signature, operator, from, to]
	case len(topics) == 4 && (topics[0] == transferSingleTopic || topics[0] == transferBatchTopic):
		addresses = topics[2:]
	// ERC-6909: indexed topics = [event signature, from, to, token id]
	case len(topics) == 4 && topics[0] == erc6909TransferTopic:
		addresses = topics[1:3]
	default:
		return ""
	}

	if checker.IsOptedOut(log.Address) {
		return ""
	}

	// addresses = [from, to]
	for _, address := range addresses {
		if account := common.BytesToAddress(address.Bytes()); checker.IsFrozen(account) {
			return fmt.Sprintf("%v cannot move token %v", account, log.Address)
		}
	}
	return ""
}
