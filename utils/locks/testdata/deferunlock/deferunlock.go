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

// Package deferunlock contains correct and wrong uses of locks. The expected
// findings are marked with "want".
package deferunlock

import (
	"sync"

	"github.com/0xsoniclabs/sonic/api/ethapi"
	"github.com/0xsoniclabs/sonic/utils/wgmutex"
	"github.com/ethereum/go-ethereum/common"
)

type state struct {
	mu sync.Mutex
	rw sync.RWMutex
	wg *wgmutex.WgMutex
	sync.RWMutex
	addrs ethapi.AddrLocker
}

func deferred(s *state, locker sync.Locker, addr common.Address) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rw.RLock()
	defer s.rw.RUnlock()
	s.wg.Lock()
	defer s.wg.Unlock()
	s.wg.RLock()
	defer s.wg.RUnlock()
	s.Lock()
	defer s.Unlock()
	locker.Lock()
	defer locker.Unlock()
	s.addrs.LockAddr(addr)
	defer s.addrs.UnlockAddr(addr)
	if s.mu.TryLock() {
		defer s.mu.Unlock()
	}
	if s.rw.TryLock() {
		defer s.rw.Unlock()
	}
	if !s.rw.TryRLock() {
		return
	}
	defer s.rw.RUnlock()
	switch {
	default:
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	select {
	default:
		s.mu.Lock()
		defer s.mu.Unlock()
	}
	for range 2 {
		func() {
			s.mu.Lock()
			defer s.mu.Unlock()
		}()
	}
}

func notDeferred(s *state, locker sync.Locker) {
	s.mu.Lock()         // want: not a lock directly followed by its deferred unlock
	s.mu.Unlock()       // want: not a lock directly followed by its deferred unlock
	s.wg.Lock()         // want: not a lock directly followed by its deferred unlock
	s.wg.Unlock()       // want: not a lock directly followed by its deferred unlock
	locker.Lock()       // want: not a lock directly followed by its deferred unlock
	locker.Unlock()     // want: not a lock directly followed by its deferred unlock
	if s.mu.TryLock() { // want: not a lock directly followed by its deferred unlock
		s.mu.Unlock() // want: not a lock directly followed by its deferred unlock
	}
}

func deferredIndirectly(s *state) {
	s.mu.Lock()                      // want: not a lock directly followed by its deferred unlock
	defer func() { s.mu.Unlock() }() // want: not a lock directly followed by its deferred unlock
}

func deferredAsValue(s *state) {
	s.mu.Lock()                        // want: not a lock directly followed by its deferred unlock
	defer sync.OnceFunc(s.mu.Unlock)() // want: not a lock directly followed by its deferred unlock
}

func deferredForOtherLock(s, other *state, addr, otherAddr common.Address) {
	s.mu.Lock()                         // want: not a lock directly followed by its deferred unlock
	defer other.mu.Unlock()             // want: not a lock directly followed by its deferred unlock
	s.addrs.LockAddr(addr)              // want: not a lock directly followed by its deferred unlock
	defer s.addrs.UnlockAddr(otherAddr) // want: not a lock directly followed by its deferred unlock
}

func deferredOfOtherKind(s *state) {
	s.rw.RLock()         // want: not a lock directly followed by its deferred unlock
	defer s.rw.Unlock()  // want: not a lock directly followed by its deferred unlock
	if s.rw.TryRLock() { // want: not a lock directly followed by its deferred unlock
		defer s.rw.Unlock() // want: not a lock directly followed by its deferred unlock
	}
}

func deferredWithoutTryLockSuccess(s *state) {
	s.mu.TryLock()       // want: not a lock directly followed by its deferred unlock
	defer s.mu.Unlock()  // want: not a lock directly followed by its deferred unlock
	if !s.mu.TryLock() { // want: not a lock directly followed by its deferred unlock
		defer s.mu.Unlock() // want: not a lock directly followed by its deferred unlock
	}
	if s.mu.TryLock() { // want: not a lock directly followed by its deferred unlock
		return
	}
	defer s.mu.Unlock()  // want: not a lock directly followed by its deferred unlock
	if !s.mu.TryLock() { // want: not a lock directly followed by its deferred unlock
		println()
	}
	defer s.mu.Unlock()  // want: not a lock directly followed by its deferred unlock
	if !s.mu.TryLock() { // want: not a lock directly followed by its deferred unlock
		return
	} else {
		println()
	}
	defer s.mu.Unlock() // want: not a lock directly followed by its deferred unlock
}

func deferredInLoop(s *state) {
	for {
		s.mu.Lock()
		defer s.mu.Unlock() // want: deferred unlock in a loop
		for range 2 {
			if s.rw.TryRLock() {
				defer s.rw.RUnlock() // want: deferred unlock in a loop
			}
		}
	}
}
