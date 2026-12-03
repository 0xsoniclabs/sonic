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
	"encoding/json"
	"fmt"
	"math/big"
	"os"

	"github.com/0xsoniclabs/sonic/api/rpctest"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
)

// LoadGenesis loads a genesis.json file and returns the parsed genesis object.
func LoadGenesis(path string) (*core.Genesis, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading genesis file: %w", err)
	}

	var genesis core.Genesis
	if err := json.Unmarshal(data, &genesis); err != nil {
		return nil, fmt.Errorf("parsing genesis JSON: %w", err)
	}

	return &genesis, nil
}

// GenesisBlock returns a rpctest.Block representing the genesis block (block 0)
// derived from the genesis specification.
func GenesisBlock(genesis *core.Genesis) rpctest.Block {
	var baseFee *big.Int
	if genesis.BaseFee != nil {
		baseFee = genesis.BaseFee
	}

	return rpctest.Block{
		Number:  0,
		Hash:    common.Hash{}, // will be derived from first chain block's parent
		BaseFee: baseFee,
	}
}
