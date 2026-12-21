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

package tests

import (
	"encoding/json"
	"testing"

	"github.com/0xsoniclabs/sonic/opera"
	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

func TestRpc_UnknownBlockHash_LookupsReturnNullAndQueriesFail(t *testing.T) {
	session := getIntegrationTestNetSession(t, opera.GetBrioUpgrades())
	client, err := session.GetClient()
	require.NoError(t, err)
	defer client.Close()

	unknown := common.HexToHash("0xdeadbeef")
	tests := map[string]struct {
		method  string
		params  []any
		wantErr string // empty if a null result is expected
	}{
		"block": {
			method: "eth_getBlockByHash",
			params: []any{unknown, false},
		},
		"header": {
			method: "eth_getHeaderByHash",
			params: []any{unknown},
		},
		"block receipts": {
			method: "eth_getBlockReceipts",
			params: []any{unknown},
		},
		"logs": {
			method:  "eth_getLogs",
			params:  []any{map[string]any{"blockHash": unknown}},
			wantErr: "unknown block",
		},
		"gas estimation": {
			method:  "eth_estimateGas",
			params:  []any{map[string]any{"to": common.Address{1}}, unknown},
			wantErr: "block does not exists",
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var result json.RawMessage
			err := client.Client().CallContext(t.Context(), &result, test.method, test.params...)
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
				return
			}
			require.NoError(t, err)
			require.JSONEq(t, "null", string(result))
		})
	}
}
