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

package mldsa44

import (
	"crypto/mldsa"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
)

var (
	valid   = common.LeftPadBytes([]byte{1}, 32)
	invalid = make([]byte, 32)
)

func TestPreCompiledContract_MatchesTheEip8355Vectors(t *testing.T) {
	// The vectors are priced with the EIP-8355 draft's base gas.
	const eip8355BaseGas = 6500
	var vectors []struct {
		Name     string
		Input    string
		Expected string
		Gas      uint64
	}
	data, err := os.ReadFile("testdata/eip8355_mldsa44.json")
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(data, &vectors))
	require.NotEmpty(t, vectors)

	for _, vector := range vectors {
		t.Run(vector.Name, func(t *testing.T) {
			input, err := hex.DecodeString(vector.Input)
			require.NoError(t, err)
			want, err := hex.DecodeString(vector.Expected)
			require.NoError(t, err)

			got, err := PreCompiledContract{}.Run(input)
			require.NoError(t, err)
			require.Equal(t, want, got)
			require.Equal(t, vector.Gas-eip8355BaseGas+VerifyBaseGas, PreCompiledContract{}.RequiredGas(input))
		})
	}
}

func TestPreCompiledContract_RequiredGasChargesPerMessageWord(t *testing.T) {
	tests := map[int]uint64{
		0:                                  VerifyBaseGas,
		PublicKeySize + SignatureSize - 1:  VerifyBaseGas,
		PublicKeySize + SignatureSize:      VerifyBaseGas,
		PublicKeySize + SignatureSize + 1:  VerifyBaseGas + VerifyPerWordGas,
		PublicKeySize + SignatureSize + 32: VerifyBaseGas + VerifyPerWordGas,
		PublicKeySize + SignatureSize + 33: VerifyBaseGas + 2*VerifyPerWordGas,
	}
	for size, want := range tests {
		require.Equal(t, want, PreCompiledContract{}.RequiredGas(make([]byte, size)), "input of %d bytes", size)
	}
}

func TestPreCompiledContract_VerifiesSignaturesOfTheStandardLibrary(t *testing.T) {
	for _, size := range []int{0, 1, 32, 1000} {
		t.Run(fmt.Sprintf("message of %d bytes", size), func(t *testing.T) {
			input := newSignedInput(t, size)
			got, err := PreCompiledContract{}.Run(input)
			require.NoError(t, err)
			require.Equal(t, valid, got)

			input = append(input, 0)
			got, err = PreCompiledContract{}.Run(input)
			require.NoError(t, err)
			require.Equal(t, invalid, got)
		})
	}
}

func TestPreCompiledContract_RejectsShortInputs(t *testing.T) {
	input := newSignedInput(t, 0)
	for _, size := range []int{0, 1, PublicKeySize, len(input) - 1} {
		got, err := PreCompiledContract{}.Run(input[:size])
		require.NoError(t, err)
		require.Equal(t, invalid, got, "input of %d bytes", size)
	}
}

func TestPreCompiledContract_ResultsAreNotShared(t *testing.T) {
	input := newSignedInput(t, 32)
	first, err := PreCompiledContract{}.Run(input)
	require.NoError(t, err)
	first[31] = 0
	second, err := PreCompiledContract{}.Run(input)
	require.NoError(t, err)
	require.Equal(t, valid, second)
}

func TestPreCompiledContract_HasTheExpectedAddressAndName(t *testing.T) {
	require.Equal(t, common.HexToAddress("0x5c01"), ContractAddress)
	require.Equal(t, "VERIFY_MLDSA44", PreCompiledContract{}.Name())
}

func BenchmarkPreCompiledContract(b *testing.B) {
	for _, size := range []int{32, 1024, 32 * 1024} {
		b.Run(fmt.Sprintf("message of %d bytes", size), func(b *testing.B) {
			input := newSignedInput(b, size)
			gas := PreCompiledContract{}.RequiredGas(input)
			for b.Loop() {
				out, err := PreCompiledContract{}.Run(input)
				if err != nil || out[31] != 1 {
					b.Fatal("verification failed")
				}
			}
			b.ReportMetric(float64(gas), "gas/op")
			b.ReportMetric(float64(gas)*float64(b.N)/b.Elapsed().Seconds()/1e6, "mgas/s")
		})
	}
}

func newSignedInput(t testing.TB, size int) []byte {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA44())
	require.NoError(t, err)
	msg := make([]byte, size)
	for i := range msg {
		msg[i] = byte(i)
	}
	sig, err := key.Sign(nil, msg, &mldsa.Options{})
	require.NoError(t, err)
	return slices.Concat(key.PublicKey().Bytes(), sig, msg)
}
