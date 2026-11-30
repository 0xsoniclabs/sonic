// SPDX-License-Identifier: MIT
pragma solidity ^0.8.20;

// Payer holds native S and pays it out, or forwards calls, on request, for
// tests only.
contract Payer {
    event Paying(address to, uint256 amount);

    constructor() payable {}

    receive() external payable {}

    function pay(address payable to, uint256 amount) external {
        (bool ok, ) = to.call{value: amount}("");
        require(ok, "payment failed");
    }

    // payIgnoringResult emits Paying and pays to without checking whether the
    // payment succeeded.
    function payIgnoringResult(address payable to, uint256 amount) external {
        emit Paying(to, amount);
        to.call{value: amount}("");
    }

    // forward calls to with data and reverts if the call fails.
    function forward(address to, bytes calldata data) external {
        (bool ok, ) = to.call(data);
        // A real router would bubble up the inner revert data;
        // test code omits it for simplicity.
        require(ok, "forward failed");
    }
}

// PayerFactory deploys Payers funded with the value sent, for tests only.
contract PayerFactory {
    // create deploys a Payer with CREATE.
    function create() external payable {
        new Payer{value: msg.value}();
    }

    // create2 deploys a Payer with CREATE2 at the address of salt.
    function create2(bytes32 salt) external payable {
        new Payer{value: msg.value, salt: salt}();
    }
}
