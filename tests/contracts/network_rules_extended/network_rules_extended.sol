// SPDX-License-Identifier: UNLICENSED
pragma solidity ^0.8.24;

// NetworkRulesExtended is a successor of the NetworkRules stand-in that stores one
// field more than the client knows, at the next slot of the same storage layout.
contract NetworkRulesExtended {

    uint256 private constant HARD_FORK = 0;
    uint256 private constant FIELD_COUNT = 32;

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

    function _load(uint256 index) private view returns (uint256 value) {
        bytes32 slot = bytes32(uint256(RULES_STORAGE_LOCATION) + index);
        assembly {
            value := sload(slot)
        }
    }
}
