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
	"fmt"
	"io"
	"os"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rlp"
)

// LoadChain reads a chain.rlp file and decodes it into a sequence of
// rpctest.Block structs suitable for the fake backend builder.
//
// chain.rlp contains a stream of RLP-encoded go-ethereum blocks (header + txs + uncles).
func LoadChain(path string) ([]*types.Block, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening chain.rlp: %w", err)
	}
	defer func() { _ = f.Close() }()

	stream := rlp.NewStream(f, 0)
	var rawBlocks []*types.Block
	for {
		var block types.Block
		err := stream.Decode(&block)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decoding block at index %d: %w", len(rawBlocks), err)
		}

		rawBlocks = append(rawBlocks, &block)
	}

	return rawBlocks, nil
}
