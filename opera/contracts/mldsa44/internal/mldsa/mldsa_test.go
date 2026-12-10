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

package mldsa

import (
	"compress/gzip"
	"crypto/mldsa"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVerify_SizesMatchTheStandardLibrary(t *testing.T) {
	require.Equal(t, mldsa.MLDSA44().PublicKeySize(), PublicKeySize)
	require.Equal(t, mldsa.MLDSA44().SignatureSize(), SignatureSize)
}

func TestVerify_AcceptsSignaturesOfTheStandardLibrary(t *testing.T) {
	for _, size := range []int{0, 1, 31, 32, 33, 136, 1000, 10_000} {
		t.Run(fmt.Sprintf("message of %d bytes", size), func(t *testing.T) {
			pk, msg, sig := newSignedMessage(t, size)
			require.True(t, Verify(pk, msg, sig))
		})
	}
}

func TestVerify_AgreesWithTheStandardLibraryOnCorruptedInputs(t *testing.T) {
	pk, msg, sig := newSignedMessage(t, 100)
	for offset := range len(pk) + len(sig) + len(msg) {
		pk, msg, sig := clone(pk), clone(msg), clone(sig)
		switch {
		case offset < len(pk):
			pk[offset] ^= 1 << (offset % 8)
		case offset < len(pk)+len(sig):
			sig[offset-len(pk)] ^= 1 << (offset % 8)
		default:
			msg[offset-len(pk)-len(sig)] ^= 1 << (offset % 8)
		}
		require.Equal(t, verifyWithStandardLibrary(pk, msg, sig), Verify(pk, msg, sig), "offset %d", offset)
		require.False(t, Verify(pk, msg, sig), "offset %d", offset)
	}
}

func TestVerify_RejectsSignaturesWithANonEmptyContext(t *testing.T) {
	key, err := mldsa.GenerateKey(mldsa.MLDSA44())
	require.NoError(t, err)
	msg := []byte("message")
	sig, err := key.Sign(nil, msg, &mldsa.Options{Context: "context"})
	require.NoError(t, err)
	require.False(t, Verify(key.PublicKey().Bytes(), msg, sig))
}

func TestVerify_RejectsInputsOfTheWrongLength(t *testing.T) {
	pk, msg, sig := newSignedMessage(t, 32)
	require.False(t, Verify(pk[:len(pk)-1], msg, sig))
	require.False(t, Verify(append(clone(pk), 0), msg, sig))
	require.False(t, Verify(pk, msg, sig[:len(sig)-1]))
	require.False(t, Verify(pk, msg, append(clone(sig), 0)))
	require.False(t, Verify(nil, nil, nil))
}

// The vectors are github.com/c2sp/wycheproof's testvectors_v1/mldsa_44_verify_test.json
// at v0.0.0-20260625212325-ee7b4f7e6119, the version Go 1.27.3 tests against.
func TestVerify_MatchesTheWycheproofVectors(t *testing.T) {
	file, err := os.Open("testdata/wycheproof/mldsa_44_verify_test.json.gz")
	require.NoError(t, err)
	defer func() { require.NoError(t, file.Close()) }()
	reader, err := gzip.NewReader(file)
	require.NoError(t, err)
	var vectors struct {
		NumberOfTests int
		TestGroups    []struct {
			PublicKey string
			Tests     []struct {
				TcID    int
				Comment string
				Msg     string
				Ctx     *string
				Sig     string
				Result  string
			}
		}
	}
	require.NoError(t, json.NewDecoder(reader).Decode(&vectors))

	count := 0
	for _, group := range vectors.TestGroups {
		pk := fromHex(t, group.PublicKey)
		for _, test := range group.Tests {
			count++
			t.Run(fmt.Sprintf("tcId %d: %s", test.TcID, test.Comment), func(t *testing.T) {
				require.Contains(t, []string{"valid", "invalid"}, test.Result)
				want := test.Result == "valid" && (test.Ctx == nil || *test.Ctx == "")
				require.Equal(t, want, Verify(pk, fromHex(t, test.Msg), fromHex(t, test.Sig)))
			})
		}
	}
	require.Equal(t, vectors.NumberOfTests, count)
}

func TestDecompose_MatchesTheSpecification(t *testing.T) {
	const γ2 = (q - 1) / 88
	for r := range uint32(q) {
		element, err := fieldToMontgomery(r)
		require.NoError(t, err)

		// FIPS 204, Algorithm 36
		r0 := centeredMod(r, 2*γ2)
		var r1 uint32
		if int32(r)-r0 == q-1 {
			r1, r0 = 0, r0-1
		} else {
			r1 = (uint32(int32(r) - r0)) / (2 * γ2)
		}
		gotR1, gotR0 := decompose88(element)
		if uint32(gotR1) != r1 || gotR0 != r0 {
			t.Fatalf("decompose88(%d) = (%d, %d), expected (%d, %d)", r, gotR1, gotR0, r1, r0)
		}

		// FIPS 204, Algorithm 40
		const m = (q - 1) / (2 * γ2)
		hinted := (r1 + m - 1) % m
		if r0 > 0 {
			hinted = (r1 + 1) % m
		}
		if got := useHint88(element, 0); uint32(got) != r1 {
			t.Fatalf("useHint88(%d, 0) = %d, expected %d", r, got, r1)
		}
		if got := useHint88(element, 1); uint32(got) != hinted {
			t.Fatalf("useHint88(%d, 1) = %d, expected %d", r, got, hinted)
		}
	}
}

func TestInfinityNorm_MatchesTheSpecification(t *testing.T) {
	for r := range uint32(q) {
		element, err := fieldToMontgomery(r)
		require.NoError(t, err)
		want := centeredMod(r, q)
		if want < 0 {
			want = -want
		}
		if got := fieldInfinityNorm(element); got != uint32(want) {
			t.Fatalf("fieldInfinityNorm(%d) = %d, expected %d", r, got, want)
		}
	}
}

func TestZetas_ArePowersOfTheRootOfUnityInBitReversedOrder(t *testing.T) {
	ζ, modulus := big.NewInt(1753), big.NewInt(q)
	for k, zeta := range zetas {
		var reversed uint8
		for bit := range 8 {
			reversed |= (uint8(k) >> bit & 1) << (7 - bit)
		}
		want := new(big.Int).Exp(ζ, big.NewInt(int64(reversed)), modulus)
		require.Equal(t, want.Uint64(), uint64(fieldFromMontgomery(zeta)), "zetas[%d]", k)
	}
}

func FuzzVerify(f *testing.F) {
	key, err := mldsa.NewPrivateKey(mldsa.MLDSA44(), make([]byte, 32))
	require.NoError(f, err)
	msg := []byte("message")
	sig, err := key.Sign(nil, msg, &mldsa.Options{})
	require.NoError(f, err)
	pk := key.PublicKey().Bytes()
	f.Add(pk, msg, sig)
	f.Add(pk, []byte("other message"), sig)
	f.Add(pk[:100], msg, sig)

	f.Fuzz(func(t *testing.T, pk, msg, sig []byte) {
		if got, want := Verify(pk, msg, sig), verifyWithStandardLibrary(pk, msg, sig); got != want {
			t.Fatalf("Verify returned %t, the standard library %t", got, want)
		}
	})
}

func BenchmarkVerify(b *testing.B) {
	pk, msg, sig := newSignedMessage(b, 32)
	for b.Loop() {
		if !Verify(pk, msg, sig) {
			b.Fatal("verification failed")
		}
	}
}

func newSignedMessage(t testing.TB, size int) (pk, msg, sig []byte) {
	t.Helper()
	key, err := mldsa.GenerateKey(mldsa.MLDSA44())
	require.NoError(t, err)
	msg = make([]byte, size)
	for i := range msg {
		msg[i] = byte(i)
	}
	sig, err = key.Sign(nil, msg, &mldsa.Options{})
	require.NoError(t, err)
	return key.PublicKey().Bytes(), msg, sig
}

func verifyWithStandardLibrary(pk, msg, sig []byte) bool {
	key, err := mldsa.NewPublicKey(mldsa.MLDSA44(), pk)
	if err != nil {
		return false
	}
	return mldsa.Verify(key, msg, sig, nil) == nil
}

func centeredMod(x, m uint32) int32 {
	x %= m
	if x > m/2 {
		return int32(x) - int32(m)
	}
	return int32(x)
}

func clone(b []byte) []byte {
	return append([]byte(nil), b...)
}

func fromHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}
