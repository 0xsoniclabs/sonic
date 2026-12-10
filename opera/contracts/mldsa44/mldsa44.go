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
	"github.com/0xsoniclabs/sonic/opera/contracts/mldsa44/internal/mldsa"
	"github.com/ethereum/go-ethereum/common"
)

// ContractAddress is the address of the ML-DSA-44 signature verification
// precompile.
var ContractAddress = common.HexToAddress("0x0000000000000000000000000000000000005c01")

const (
	VerifyBaseGas    = 9000
	VerifyPerWordGas = 6

	PublicKeySize = mldsa.PublicKeySize
	SignatureSize = mldsa.SignatureSize
)

// PreCompiledContract verifies an ML-DSA-44 signature (FIPS 204) with an empty
// context string. Its input is the encoded public key, followed by the
// signature, followed by the message, which takes all remaining bytes. It
// returns 32 bytes holding 1 for a valid signature and 0 for an invalid one or
// a malformed input, and fails only for lack of gas. This is the interface of
// VERIFY_MLDSA44 in the EIP-8355 draft.
type PreCompiledContract struct{}

func (PreCompiledContract) RequiredGas(input []byte) uint64 {
	messageSize := max(0, len(input)-PublicKeySize-SignatureSize)
	return VerifyBaseGas + VerifyPerWordGas*uint64((messageSize+31)/32)
}

func (PreCompiledContract) Run(input []byte) ([]byte, error) {
	result := make([]byte, 32)
	if len(input) < PublicKeySize+SignatureSize {
		return result, nil
	}
	pk := input[:PublicKeySize]
	sig := input[PublicKeySize : PublicKeySize+SignatureSize]
	msg := input[PublicKeySize+SignatureSize:]
	if mldsa.Verify(pk, msg, sig) {
		result[31] = 1
	}
	return result, nil
}

func (PreCompiledContract) Name() string {
	return "VERIFY_MLDSA44"
}
