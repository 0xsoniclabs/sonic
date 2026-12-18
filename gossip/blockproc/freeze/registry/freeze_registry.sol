// SPDX-License-Identifier: UNLICENSED
pragma solidity ^0.8.24;

import {EnumerableSet} from "./EnumerableSet.sol";

// FreezeRegistry is a stand-in for Sonic's account freeze registry in local
// testing and development, deployed behind the EIP-1967 proxy at the registry
// address.
//
// The client never calls the registry but reads its storage directly, so a
// real registry replacing this one must:
//   - keep FreezeStorage at the ERC-7201 namespace `sonic.freeze.registry`,
//     with OpenZeppelin's EnumerableSet.AddressSet layout, from which the
//     client computes the slots it reads;
//   - hash every change to the sets into `revision`: the client loads the
//     sets again only when the revision changes, so any two different
//     sequences of changes must lead to different revisions, also on states
//     that never become part of the chain, or it enforces outdated sets;
//   - keep each set at MAX_SET_SIZE members or fewer: the client reads both
//     lists in full whenever the revision changes. Loading a list of 10,000
//     members takes about 14 ms (BenchmarkCachedRegistryChecker_Load_Miss),
//     and block processing, the emitter and the tx pool each load both lists,
//     so a change costs up to 6 times that. They load once per transaction
//     that changed the sets, so several accounts to freeze or tokens to opt
//     out should change in one transaction, not one each, be it through a
//     bulk setter or a contract calling a single setter several times;
//   - provide isFrozen and isOptedOut: tests check the client's reads against
//     these views without needing to know how the setters are guarded.
contract FreezeRegistry {
    using EnumerableSet for EnumerableSet.AddressSet;

    /// @custom:storage-location erc7201:sonic.freeze.registry
    struct FreezeStorage {
        // base + 0 and base + 1: the accounts whose transfers are disabled
        EnumerableSet.AddressSet frozen;
        // base + 2 and base + 3: the tokens whose transfers ignore account freezes
        EnumerableSet.AddressSet optedOut;
        // base + 4: every change to the sets, hashed into the previous value
        bytes32 revision;
    }

    // keccak256(abi.encode(uint256(keccak256("sonic.freeze.registry")) - 1)) & ~bytes32(uint256(0xff))
    bytes32 private constant STORAGE_LOCATION =
        0x79438978416e308cc48db3f2f690ad3d9d4d8848bddb35c7c4dfe2c0165d5900;

    // The number of members each set holds at most.
    uint256 private constant MAX_SET_SIZE = 10_000;

    function setFrozen(address account, bool value) external {
        _set(_storage().frozen, "frozen", account, value);
    }

    function setOptedOut(address token, bool value) external {
        _set(_storage().optedOut, "optedOut", token, value);
    }

    function isFrozen(address account) external view returns (bool) {
        return _storage().frozen.contains(account);
    }

    function isOptedOut(address token) external view returns (bool) {
        return _storage().optedOut.contains(token);
    }

    // _set adds entry to set if value is true and removes it otherwise, hashing
    // the set's name, value and entry into the revision if the set changed. It
    // reverts if the set would grow beyond MAX_SET_SIZE members.
    function _set(EnumerableSet.AddressSet storage set, bytes32 name, address entry, bool value) private {
        if (value ? set.add(entry) : set.remove(entry)) {
            require(!value || set.length() <= MAX_SET_SIZE, "set is full");
            FreezeStorage storage $ = _storage();
            $.revision = keccak256(abi.encodePacked($.revision, name, value, entry));
        }
    }

    function _storage() private pure returns (FreezeStorage storage $) {
        assembly {
            $.slot := STORAGE_LOCATION
        }
    }
}
