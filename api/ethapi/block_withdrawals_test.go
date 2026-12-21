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

package ethapi

import (
	"encoding/json"
	"math/big"
	"testing"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

func TestRPCMarshalBlock_ReportsWithdrawalsAlongTheWithdrawalsRoot(t *testing.T) {
	tests := map[string]struct {
		withdrawalsHash *common.Hash
		want            string // the encoded withdrawals field, empty if absent
	}{
		"block with a withdrawals root reports an empty list": {
			withdrawalsHash: &types.EmptyWithdrawalsHash,
			want:            `[]`,
		},
		"block without a withdrawals root reports no withdrawals": {
			withdrawalsHash: nil,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			block := &evmcore.EvmBlock{EvmHeader: evmcore.EvmHeader{
				Number:          big.NewInt(1),
				WithdrawalsHash: test.withdrawalsHash,
			}}
			for _, inclTx := range []bool{false, true} {
				marshalled, err := RPCMarshalBlock(block, nil, inclTx, false, big.NewInt(1))
				require.NoError(t, err)
				encoded, err := json.Marshal(marshalled)
				require.NoError(t, err)

				var fields map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(encoded, &fields))
				withdrawals, present := fields["withdrawals"]
				if test.want == "" {
					require.False(t, present, "withdrawals reported: %s", withdrawals)
					continue
				}
				require.True(t, present, "withdrawals not reported")
				require.JSONEq(t, test.want, string(withdrawals))
			}
		})
	}
}
