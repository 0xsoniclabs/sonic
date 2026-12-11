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

// Package freeze implements Sonic's account freeze: accounts the on-chain
// registry lists as frozen may not move native S or tokens, except tokens whose
// contracts the registry lists as opted out. Freeze status is read directly
// from the registry's storage, never by calling the contract.
package freeze

import (
	"encoding/binary"

	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/contracts/systemcontracts"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/params"
)

//go:generate go tool mockgen -source=freeze.go -destination=freeze_mock.go -package=freeze

// Checker reports the freeze status of addresses.
type Checker interface {
	// IsEnabled reports whether the freeze applies at all.
	IsEnabled() bool
	// Load prepares the checks of a transaction running on db.
	Load(db StateReader)
	// IsFrozen reports whether account is frozen.
	IsFrozen(account common.Address) bool
	// IsOptedOut reports whether token is opted out of the freeze: transfers
	// of this token contract are exempt from the freezing logic. It is meant
	// to exclude token contracts, not to keep accounts from being frozen.
	IsOptedOut(token common.Address) bool
}

// StateReader is the part of the state needed to read the registry.
type StateReader interface {
	GetStateAndCommittedState(common.Address, common.Hash) (common.Hash, common.Hash)
}

// UncachedRegistryChecker is a Checker reading each address's position slot
// from the committed state of db, so the running transaction's own writes to
// the registry do not apply to it.
type UncachedRegistryChecker struct {
	upgrades opera.Upgrades
	db       StateReader
}

// NewUncachedRegistryChecker creates an UncachedRegistryChecker reading db.
func NewUncachedRegistryChecker(upgrades opera.Upgrades, db StateReader) *UncachedRegistryChecker {
	return &UncachedRegistryChecker{upgrades: upgrades, db: db}
}

// IsEnabled implements Checker.
func (c *UncachedRegistryChecker) IsEnabled() bool {
	return c.upgrades.AccountFreeze
}

// Load implements Checker. It does nothing, as every check reads the committed
// state of the checker's db.
func (c *UncachedRegistryChecker) Load(StateReader) {}

// IsFrozen implements Checker.
func (c *UncachedRegistryChecker) IsFrozen(account common.Address) bool {
	if !c.IsEnabled() || isExempt(account, c.upgrades) {
		return false
	}
	_, committed := c.db.GetStateAndCommittedState(registry.GetAddress(), registry.GetFrozenPositionSlot(account))
	return committed != (common.Hash{})
}

// IsOptedOut implements Checker.
func (c *UncachedRegistryChecker) IsOptedOut(token common.Address) bool {
	if !c.IsEnabled() {
		return false
	}
	_, committed := c.db.GetStateAndCommittedState(registry.GetAddress(), registry.GetOptedOutPositionSlot(token))
	return committed != (common.Hash{})
}

// CachedRegistryChecker is a Checker holding the registry's sets as last
// loaded. It is not safe for concurrent use.
type CachedRegistryChecker struct {
	revision common.Hash
	upgrades opera.Upgrades
	frozen   map[common.Address]bool
	optedOut map[common.Address]bool
}

// NewCachedRegistryChecker creates a CachedRegistryChecker loaded from db.
func NewCachedRegistryChecker(upgrades opera.Upgrades, db StateReader) *CachedRegistryChecker {
	c := &CachedRegistryChecker{upgrades: upgrades}
	c.Load(db)
	return c
}

// SetUpgrades sets the upgrades the checks apply, keeping the loaded sets.
func (c *CachedRegistryChecker) SetUpgrades(upgrades opera.Upgrades) {
	c.upgrades = upgrades
}

// Load implements Checker, loading the registry's sets from the committed state
// of db, so the running transaction's own writes to the registry do not apply to
// it. It reads them again only if the registry's revision changed.
func (c *CachedRegistryChecker) Load(db StateReader) {
	if !c.upgrades.AccountFreeze {
		return
	}
	_, revision := db.GetStateAndCommittedState(registry.GetAddress(), registry.GetRevisionSlot())
	if c.frozen == nil || c.revision != revision {
		c.revision = revision
		c.frozen = readList(db, registry.GetFrozenListLengthSlot(), registry.GetFrozenListEntrySlot)
		c.optedOut = readList(db, registry.GetOptedOutListLengthSlot(), registry.GetOptedOutListEntrySlot)
	}
}

// IsEnabled implements Checker.
func (c *CachedRegistryChecker) IsEnabled() bool {
	return c.upgrades.AccountFreeze
}

// IsFrozen implements Checker.
func (c *CachedRegistryChecker) IsFrozen(account common.Address) bool {
	return c.IsEnabled() && c.frozen[account] && !isExempt(account, c.upgrades)
}

// IsOptedOut implements Checker.
func (c *CachedRegistryChecker) IsOptedOut(token common.Address) bool {
	return c.IsEnabled() && c.optedOut[token]
}

// readList returns the members of the registry list whose length is at lengthSlot.
func readList(db StateReader, lengthSlot common.Hash, entrySlot func(uint64) common.Hash) map[common.Address]bool {
	_, lengthBytes := db.GetStateAndCommittedState(registry.GetAddress(), lengthSlot)
	length := binary.BigEndian.Uint64(lengthBytes[24:])
	members := map[common.Address]bool{}
	for i := range length {
		_, member := db.GetStateAndCommittedState(registry.GetAddress(), entrySlot(i))
		members[common.BytesToAddress(member[:])] = true
	}
	return members
}

// isExempt reports whether addr is never frozen, so that internal transactions
// and system calls are never blocked.
func isExempt(addr common.Address, upgrades opera.Upgrades) bool {
	return addr == (common.Address{}) || addr == params.SystemAddress || systemcontracts.IsSystemContract(addr, upgrades)
}
