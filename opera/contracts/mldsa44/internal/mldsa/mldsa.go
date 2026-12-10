// Copyright 2025 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package mldsa verifies ML-DSA-44 signatures as specified in FIPS 204.
//
// It is a frozen copy of the verification path of crypto/internal/fips140/mldsa
// in Go 1.27.3. Its results are part of Sonic's consensus rules, so it must not
// follow upstream changes. Differences to the original:
//   - only verification and the ML-DSA-44 parameter set are kept, with the
//     parameters as constants and the context string fixed to be empty,
//   - constant-time selections are plain comparisons, as verification only
//     handles public data,
//   - SHAKE is taken from crypto/sha3.
package mldsa

import (
	"bytes"
	"crypto/sha3"
	"errors"
)

// ML-DSA-44 parameters; γ2 = (q - 1) / 88 is implied by useHint88 and w1Encode.
const (
	k, l = 4, 4 // dimensions of A
	η    = 2    // bound for secret coefficients
	γ1   = 17   // log₂(γ₁), where [-γ₁+1, γ₁] is the bound of y
	λ    = 128  // collison strength
	τ    = 39   // number of non-zero coefficients in challenge
	ω    = 80   // max number of hints in MakeHint
)

const (
	PublicKeySize = 32 + k*n*10/8
	SignatureSize = λ/4 + l*n*(γ1+1)/8 + ω + k
)

// Verify reports whether sig is a valid ML-DSA-44 signature of msg under the
// encoded public key pk, with an empty context string.
func Verify(pk, msg, sig []byte) bool {
	if len(pk) != PublicKeySize {
		return false
	}
	tr := computePublicKeyHash(pk)
	μ := computeMessageHash(tr[:], msg)
	return verifyInternal(pk, &μ, sig) == nil
}

func computeMatrixA(A []nttElement, ρ []byte) {
	for r := range k {
		for s := range l {
			A[r*l+s] = sampleNTT(ρ, byte(s), byte(r))
		}
	}
}

func computePublicKeyHash(pk []byte) [64]byte {
	H := sha3.NewSHAKE256()
	H.Write(pk)
	var tr [64]byte
	H.Read(tr[:])
	return tr
}

func computeT1Hat(t1Hat []nttElement, t1 [][n]uint16) {
	for i := range t1 {
		var w ringElement
		for j := range t1[i] {
			// t₁ <= 2¹⁰ - 1
			// t₁ ⋅ 2ᵈ <= 2ᵈ(2¹⁰ - 1) = 2²³ - 2¹³ < q = 2²³ - 2¹³ + 1
			z, _ := fieldToMontgomery(uint32(t1[i][j]) << 13)
			w[j] = z
		}
		t1Hat[i] = ntt(w)
	}
}

func pkDecode(pk []byte, t1 [][n]uint16) (ρ []byte, err error) {
	if len(pk) != PublicKeySize {
		return nil, errInvalidPublicKeyLength
	}
	ρ, pk = pk[:32], pk[32:]
	for r := range t1 {
		// Decode four at a time from 4 * 10 bits = 5 bytes.
		for i := 0; i < n; i += 4 {
			b0, b1, b2, b3, b4 := pk[0], pk[1], pk[2], pk[3], pk[4]
			t1[r][i+0] = uint16(b0>>0) | uint16(b1&0b0000_0011)<<8
			t1[r][i+1] = uint16(b1>>2) | uint16(b2&0b0000_1111)<<6
			t1[r][i+2] = uint16(b2>>4) | uint16(b3&0b0011_1111)<<4
			t1[r][i+3] = uint16(b3>>6) | uint16(b4&0b1111_1111)<<2
			pk = pk[5:]
		}
	}
	return ρ, nil
}

var errInvalidPublicKeyLength = errors.New("mldsa: invalid public key length")

func computeMessageHash(tr []byte, msg []byte) [64]byte {
	H := sha3.NewSHAKE256()
	H.Write(tr)
	H.Write([]byte{0}) // ML-DSA / HashML-DSA domain separator
	H.Write([]byte{0}) // length of the empty context
	H.Write(msg)
	var μ [64]byte
	H.Read(μ[:])
	return μ
}

// w1Encode implements w1Encode from FIPS 204, writing directly into H.
func w1Encode(H *sha3.SHAKE, w [n]byte) {
	// Coefficients are <= (q − 1)/(2γ2) − 1 = 43, six bits each.
	buf := make([]byte, 6*n/8)
	for i := 0; i < n; i += 4 {
		b0 := w[i]
		b1 := w[i+1]
		b2 := w[i+2]
		b3 := w[i+3]
		buf[3*i/4+0] = (b0 >> 0) | (b1 << 6)
		buf[3*i/4+1] = (b1 >> 2) | (b2 << 4)
		buf[3*i/4+2] = (b2 >> 4) | (b3 << 2)
	}
	H.Write(buf)
}

func coefficientsExceedBound(w ringElement, bound uint32) bool {
	// If this function appears in profiles, it might be possible to deduplicate
	// the work of fieldFromMontgomery inside fieldInfinityNorm with the
	// subsequent encoding of w.
	for i := range w {
		if fieldInfinityNorm(w[i]) >= bound {
			return true
		}
	}
	return false
}

func verifyInternal(pk []byte, μ *[64]byte, sig []byte) error {
	const β = τ * η
	const γ1β = 1<<γ1 - β

	t1 := make([][n]uint16, k)
	ρ, err := pkDecode(pk, t1)
	if err != nil {
		return err
	}
	A := make([]nttElement, k*l)
	computeMatrixA(A, ρ)
	t1Hat := make([]nttElement, k)
	computeT1Hat(t1Hat, t1) // NTT(t₁ ⋅ 2ᵈ)

	z := make([]ringElement, l)
	h := make([][n]byte, k)
	ch, err := sigDecode(sig, z, h)
	if err != nil {
		return err
	}

	c := ntt(sampleInBall(ch))

	// w = Â ∘ NTT(z) − NTT(c) ∘ NTT(t₁ ⋅ 2ᵈ)
	zHat := make([]nttElement, l)
	for i := range zHat {
		zHat[i] = ntt(z[i])
	}
	w := make([]ringElement, k)
	for i := range w {
		var wHat nttElement
		for j := range l {
			wHat = polyAdd(wHat, nttMul(A[i*l+j], zHat[j]))
		}
		wHat = polySub(wHat, nttMul(c, t1Hat[i]))
		w[i] = inverseNTT(wHat)
	}

	// Use hints h to compute w₁ from w(approx).
	w1 := make([][n]byte, k)
	for i := range w {
		w1[i] = useHint(w[i], h[i])
	}

	H := sha3.NewSHAKE256()
	H.Write(μ[:])
	for i := range w {
		w1Encode(H, w1[i])
	}
	computedCH := make([]byte, λ/4)
	H.Read(computedCH)

	for i := range z {
		if coefficientsExceedBound(z[i], γ1β) {
			return errInvalidSignatureCoeffBounds
		}
	}

	if !bytes.Equal(ch, computedCH) {
		return errInvalidSignatureChallenge
	}

	return nil
}

func sigDecode(sig []byte, z []ringElement, h [][n]byte) (ch []byte, err error) {
	if len(sig) != SignatureSize {
		return nil, errInvalidSignatureLength
	}
	ch, sig = sig[:λ/4], sig[λ/4:]
	for i := range z {
		length := (γ1 + 1) * n / 8
		z[i] = bitUnpack18(sig[:length])
		sig = sig[length:]
	}
	if err := hintDecode(sig, h); err != nil {
		return nil, err
	}
	return ch, nil
}

func hintDecode(y []byte, h [][n]byte) error {
	if len(y) != ω+k {
		return errors.New("mldsa: internal error: invalid signature hint length")
	}
	var idx byte
	for i := range k {
		limit := y[ω+i]
		if limit < idx || limit > byte(ω) {
			return errInvalidSignatureHintLimits
		}
		first := idx
		for idx < limit {
			if idx > first && y[idx-1] >= y[idx] {
				return errInvalidSignatureHintIndexOrder
			}
			h[i][y[idx]] = 1
			idx++
		}
	}
	for i := idx; i < byte(ω); i++ {
		if y[i] != 0 {
			return errInvalidSignatureHintExtraIndices
		}
	}
	return nil
}

var (
	errInvalidSignatureLength           = errors.New("mldsa: invalid signature length")
	errInvalidSignatureCoeffBounds      = errors.New("mldsa: invalid signature")
	errInvalidSignatureChallenge        = errors.New("mldsa: invalid signature")
	errInvalidSignatureHintLimits       = errors.New("mldsa: invalid signature encoding")
	errInvalidSignatureHintIndexOrder   = errors.New("mldsa: invalid signature encoding")
	errInvalidSignatureHintExtraIndices = errors.New("mldsa: invalid signature encoding")
)
