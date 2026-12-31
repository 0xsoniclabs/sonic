// SPDX-License-Identifier: UNLICENSED
pragma solidity ^0.8.24;

// NetworkRules is the on-chain source of truth for the network rules. It is written
// as a whole through set and read by the client at every epoch seal -- directly from the storage
// slots computed below, without an EVM call.
//
// This is the stand-in implementation used in local testing and development. It is
// installed behind a proxy and set is open to anyone.
//
// Storage layout (ERC-7201 namespaced): all fields are laid out at consecutive slots
// starting at RULES_STORAGE_LOCATION, one full 32-byte slot per field, so the client
// can pre-compute a field's slot as (base + index). What each index holds and how it
// is encoded is defined by the Field constants and ruleFields of the Go client
// (gossip/blockproc/netrules/netrules.go); never reorder or reuse an index.
contract NetworkRules {

    uint256 private constant HARD_FORK = 0;
    uint256 private constant FIELD_COUNT = 31;

    // keccak256(abi.encode(uint256(keccak256("sonic.networkrules.storage")) - 1)) & ~bytes32(uint256(0xff))
    bytes32 private constant RULES_STORAGE_LOCATION =
        0xdfda76dd5c11ddaf6b5ec2f2c370cd41164c24b764058c431e849d543a65b500;

    // set writes all fields at once. The hard fork only ever rises.
    function set(uint256[FIELD_COUNT] calldata values) external {
        require(values[HARD_FORK] >= _load(HARD_FORK), "NetworkRules: hardFork is non-decreasing");
        for (uint256 i = 0; i < FIELD_COUNT; i++) {
            bytes32 slot = bytes32(uint256(RULES_STORAGE_LOCATION) + i);
            uint256 value = values[i];
            assembly {
                sstore(slot, value)
            }
        }
    }

    // get returns all fields.
    function get() external view returns (uint256[FIELD_COUNT] memory values) {
        for (uint256 i = 0; i < FIELD_COUNT; i++) {
            values[i] = _load(i);
        }
    }

    function _load(uint256 index) private view returns (uint256 value) {
        bytes32 slot = bytes32(uint256(RULES_STORAGE_LOCATION) + index);
        assembly {
            value := sload(slot)
        }
    }
}
