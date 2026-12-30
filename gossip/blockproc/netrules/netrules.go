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

// Package netrules holds the client side of the NetworkRules contract, which holds the
// network rules from Canto on. The client reads the rules directly from the contract's
// storage, without an EVM call.
package netrules

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"math/big"
	"reflect"

	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/utils"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/status-im/keycard-go/hexutils"
)

//go:generate solc --optimize --optimize-runs 200 --bin --bin-runtime --abi network_rules.sol -o build --overwrite
//go:generate abigen --bin=build/NetworkRules.bin --abi=build/NetworkRules.abi --pkg=netrules --type=NetworkRules --out=network_rules_abigen.go
//go:generate cp build/NetworkRules.bin-runtime network_rules_contract.bin

// GetAddress returns the address of the NetworkRules contract, a proxy.
func GetAddress() common.Address {
	return common.HexToAddress("0xd100c0f100000000000000000000000000000000")
}

// GetImplementationAddress returns the address at which fake networks deploy the
// NetworkRules implementation behind the proxy.
func GetImplementationAddress() common.Address {
	return common.Address{1, 2, 3, 4, 5, 6, 10}
}

// GetCode returns the runtime bytecode of the NetworkRules contract.
func GetCode() []byte {
	return bytes.Clone(contractCode)
}

// The contract stores field i at SlotFor(i); this package defines what each field
// holds. Never reorder or reuse an index. Keep FieldCount in sync with
// network_rules.sol.
const (
	FieldHardFork uint64 = iota
	FieldFeatures
	firstRuleField

	FieldCount = firstRuleField + 29
)

// Bits of the features field.
const (
	FeatureSingleProposerBlockFormation uint64 = 1 << iota
	FeatureGasSubsidies
	FeatureTransactionBundles
	FeatureTransactionPriorities
	FeatureAccountFreeze

	allFeatures = FeatureSingleProposerBlockFormation | FeatureGasSubsidies | FeatureTransactionBundles |
		FeatureTransactionPriorities | FeatureAccountFreeze
)

// HardFork is the Sonic hard-fork ladder in ascending order, stored in the hard
// fork field as its numeric value.
type HardFork uint8

const (
	HardForkSonic HardFork = iota
	HardForkAllegro
	HardForkBrio
	HardForkCanto
)

// ruleFields returns pointers to the rules stored from firstRuleField on, in field order.
func ruleFields(r *opera.Rules) []any {
	return []any{
		&r.Dag.MaxParents, &r.Dag.MaxFreeParents, &r.Dag.MaxExtraData,
		&r.Emitter.Interval, &r.Emitter.StallThreshold, &r.Emitter.StalledInterval,
		&r.Epochs.MaxEpochGas, &r.Epochs.MaxEpochDuration,
		&r.Blocks.MaxBlockGas, &r.Blocks.MaxEmptyBlockSkipPeriod,
		&r.Economy.BlockMissedSlack, &r.Economy.MinGasPrice, &r.Economy.MinBaseFee,
		&r.Economy.Gas.MaxEventGas, &r.Economy.Gas.EventGas, &r.Economy.Gas.ParentGas,
		&r.Economy.Gas.ExtraDataGas, &r.Economy.Gas.BlockVotesBaseGas, &r.Economy.Gas.BlockVoteGas,
		&r.Economy.Gas.EpochVoteGas, &r.Economy.Gas.MisbehaviourProofGas,
		&r.Economy.ShortGasPower.AllocPerSec, &r.Economy.ShortGasPower.MaxAllocPeriod,
		&r.Economy.ShortGasPower.StartupAllocPeriod, &r.Economy.ShortGasPower.MinStartupGas,
		&r.Economy.LongGasPower.AllocPerSec, &r.Economy.LongGasPower.MaxAllocPeriod,
		&r.Economy.LongGasPower.StartupAllocPeriod, &r.Economy.LongGasPower.MinStartupGas,
	}
}

// A change to a rule struct in opera breaks the build here, so that ruleFields,
// hardForkFlags and featureFlags get updated along with it.
func _(r opera.Rules) {
	_ = struct {
		Name      string
		NetworkID uint64
		Dag       opera.DagRules
		Emitter   opera.EmitterRules
		Epochs    opera.EpochsRules
		Blocks    opera.BlocksRules
		Economy   opera.EconomyRules
		Upgrades  opera.Upgrades
	}(r)
	_ = struct {
		MaxParents, MaxFreeParents idx.Event
		MaxExtraData               uint32
	}(r.Dag)
	_ = struct{ Interval, StallThreshold, StalledInterval inter.Timestamp }(r.Emitter)
	_ = struct {
		MaxEpochGas      uint64
		MaxEpochDuration inter.Timestamp
	}(r.Epochs)
	_ = struct {
		MaxBlockGas             uint64
		MaxEmptyBlockSkipPeriod inter.Timestamp
	}(r.Blocks)
	_ = struct {
		BlockMissedSlack            idx.Block
		Gas                         opera.GasRules
		MinGasPrice, MinBaseFee     *big.Int
		ShortGasPower, LongGasPower opera.GasPowerRules
	}(r.Economy)
	_ = struct {
		MaxEventGas, EventGas, ParentGas, ExtraDataGas, BlockVotesBaseGas, BlockVoteGas, EpochVoteGas, MisbehaviourProofGas uint64
	}(r.Economy.Gas)
	_ = struct {
		AllocPerSec                        uint64
		MaxAllocPeriod, StartupAllocPeriod inter.Timestamp
		MinStartupGas                      uint64
	}(r.Economy.ShortGasPower)
	_ = struct {
		Berlin, London, Llr, Sonic, Allegro, Brio, Canto                                                     bool
		SingleProposerBlockFormation, GasSubsidies, TransactionBundles, TransactionPriorities, AccountFreeze bool
	}(r.Upgrades)
}

// hardForkFlags returns pointers to the upgrade flags of the hard forks, indexed by HardFork.
func hardForkFlags(up *opera.Upgrades) []*bool {
	return []*bool{&up.Sonic, &up.Allegro, &up.Brio, &up.Canto}
}

// featureFlags returns pointers to the upgrade flags of the features, keyed by feature bit.
func featureFlags(up *opera.Upgrades) map[uint64]*bool {
	return map[uint64]*bool{
		FeatureSingleProposerBlockFormation: &up.SingleProposerBlockFormation,
		FeatureGasSubsidies:                 &up.GasSubsidies,
		FeatureTransactionBundles:           &up.TransactionBundles,
		FeatureTransactionPriorities:        &up.TransactionPriorities,
		FeatureAccountFreeze:                &up.AccountFreeze,
	}
}

// ErrUnsupported reports a hard fork or feature that this client does not know.
var ErrUnsupported = errors.New("not supported by this client")

// StateReader provides the storage of accounts.
type StateReader interface {
	GetState(addr common.Address, key common.Hash) common.Hash
}

// Encode returns the value of every field of the contract, indexed by field, for the
// given rules. It fails if a rule does not fit in its field.
func Encode(rules opera.Rules) ([FieldCount]*big.Int, error) {
	var fork, features uint64
	for f, on := range hardForkFlags(&rules.Upgrades) {
		if *on {
			fork = uint64(f)
		}
	}
	for bit, on := range featureFlags(&rules.Upgrades) {
		if *on {
			features |= bit
		}
	}
	var res [FieldCount]*big.Int
	res[FieldHardFork] = new(big.Int).SetUint64(fork)
	res[FieldFeatures] = new(big.Int).SetUint64(features)
	for i, field := range ruleFields(&rules) {
		index := firstRuleField + uint64(i)
		value, err := encodeField(field)
		if err != nil {
			return [FieldCount]*big.Int{}, fmt.Errorf("network rules: field %d: %w", index, err)
		}
		res[index] = value
	}
	return res, nil
}

// InitialStorage returns the storage that makes the contract hold the given rules, for
// seeding the contract at genesis. It fails if a rule does not fit in its field.
func InitialStorage(rules opera.Rules) (map[common.Hash]common.Hash, error) {
	values, err := Encode(rules)
	if err != nil {
		return nil, err
	}
	res := map[common.Hash]common.Hash{}
	for index, value := range values {
		res[SlotFor(uint64(index))] = common.BigToHash(value)
	}
	return res, nil
}

// ReadRules returns a copy of base with every rule the contract holds replaced by the
// contract's value. It fails with ErrUnsupported for an unknown hard fork or feature,
// and with another error if a field holds a value no rule can take.
func ReadRules(state StateReader, base opera.Rules) (opera.Rules, error) {
	hardFork := readSlot(state, FieldHardFork).Big()
	if !hardFork.IsUint64() || hardFork.Uint64() >= uint64(len(hardForkFlags(&base.Upgrades))) {
		return opera.Rules{}, fmt.Errorf("network rules: hard fork %v: %w", hardFork, ErrUnsupported)
	}
	features := readSlot(state, FieldFeatures).Big()
	if !features.IsUint64() || features.Uint64()&^allFeatures != 0 {
		return opera.Rules{}, fmt.Errorf("network rules: features %#x: %w", features, ErrUnsupported)
	}

	res := base.Copy()
	for f, on := range hardForkFlags(&res.Upgrades) {
		*on = uint64(f) <= hardFork.Uint64()
	}
	for bit, on := range featureFlags(&res.Upgrades) {
		*on = features.Uint64()&bit != 0
	}
	for i, field := range ruleFields(&res) {
		index := firstRuleField + uint64(i)
		if err := decodeField(field, readSlot(state, index)); err != nil {
			return opera.Rules{}, fmt.Errorf("network rules: field %d: %w", index, err)
		}
	}
	return res, nil
}

// SlotFor returns the storage slot of the field at the given index.
func SlotFor(index uint64) common.Hash {
	return common.BigToHash(new(big.Int).Add(namespaceBaseSlot.Big(), new(big.Int).SetUint64(index)))
}

// encodeField returns the value of a rule field, which is a *big.Int or an unsigned integer.
// It fails for a *big.Int that is nil, negative or wider than 256 bits.
func encodeField(field any) (*big.Int, error) {
	if f, ok := field.(**big.Int); ok {
		if *f == nil {
			return nil, errors.New("value is not set")
		}
		value, err := utils.BigIntToUint256(*f)
		if err != nil {
			return nil, err
		}
		return value.ToBig(), nil
	}
	return new(big.Int).SetUint64(reflect.ValueOf(field).Elem().Uint()), nil
}

// decodeField sets a rule field, which is a *big.Int or an unsigned integer, to value.
func decodeField(field any, value common.Hash) error {
	v := value.Big()
	if f, ok := field.(**big.Int); ok {
		*f = v
		return nil
	}
	elem := reflect.ValueOf(field).Elem()
	if bits := elem.Type().Bits(); v.BitLen() > bits {
		return fmt.Errorf("value %v exceeds %d bits", v, bits)
	}
	elem.SetUint(v.Uint64())
	return nil
}

func readSlot(state StateReader, index uint64) common.Hash {
	return state.GetState(GetAddress(), SlotFor(index))
}

// namespaceBaseSlot is the ERC-7201 root slot of the rules storage:
//
//	keccak256(abi.encode(uint256(keccak256("sonic.networkrules.storage")) - 1)) & ~0xff
var namespaceBaseSlot = common.HexToHash("0xdfda76dd5c11ddaf6b5ec2f2c370cd41164c24b764058c431e849d543a65b500")

//go:embed network_rules_contract.bin
var contractCodeInHex string
var contractCode = hexutils.HexToBytes(contractCodeInHex)
