// Code generated - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package netrules

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"time"

	ethereum "github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/event"
)

// Reference imports to suppress errors if they are not otherwise used.
var (
	_ = errors.New
	_ = big.NewInt
	_ = strings.NewReader
	_ = ethereum.NotFound
	_ = bind.Bind
	_ = common.Big1
	_ = types.BloomLookup
	_ = event.NewSubscription
	_ = abi.ConvertType
	_ = time.Tick
	_ = context.Background
)

// NetworkRulesMetaData contains all meta data concerning the NetworkRules contract.
var NetworkRulesMetaData = &bind.MetaData{
	ABI: "[{\"inputs\":[],\"name\":\"get\",\"outputs\":[{\"internalType\":\"uint256[31]\",\"name\":\"values\",\"type\":\"uint256[31]\"}],\"stateMutability\":\"view\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"uint256[31]\",\"name\":\"values\",\"type\":\"uint256[31]\"}],\"name\":\"set\",\"outputs\":[],\"stateMutability\":\"nonpayable\",\"type\":\"function\"}]",
	Bin: "0x6080604052348015600e575f5ffd5b506102928061001c5f395ff3fe608060405234801561000f575f5ffd5b5060043610610034575f3560e01c80636d4ce63c146100385780637d1170bf14610056575b5f5ffd5b61004061006b565b60405161004d91906101cb565b60405180910390f35b6100696100643660046101fc565b6100aa565b005b6100736101ac565b5f5b601f8110156100a65761008781610178565b8282601f811061009957610099610223565b6020020152600101610075565b5090565b6100b35f610178565b813510156101185760405162461bcd60e51b815260206004820152602860248201527f4e6574776f726b52756c65733a2068617264466f726b206973206e6f6e2d64656044820152676372656173696e6760c01b606482015260840160405180910390fd5b5f5b601f811015610174575f61014e827fdfda76dd5c11ddaf6b5ec2f2c370cd41164c24b764058c431e849d543a65b500610237565b90505f8383601f811061016357610163610223565b60200201359091555060010161011a565b5050565b5f806101a4837fdfda76dd5c11ddaf6b5ec2f2c370cd41164c24b764058c431e849d543a65b500610237565b549392505050565b604051806103e00160405280601f906020820280368337509192915050565b6103e0810181835f5b601f8110156101f35781518352602092830192909101906001016101d4565b50505092915050565b5f6103e0828403121561020d575f5ffd5b826103e08301111561021d575f5ffd5b50919050565b634e487b7160e01b5f52603260045260245ffd5b8082018082111561025657634e487b7160e01b5f52601160045260245ffd5b9291505056fea26469706673582212201e9a55f62fc2dee9cd1f2dbd16700b035d497fc0e60a0c27532146c3eac3deed64736f6c634300081e0033",
}

// NetworkRulesABI is the input ABI used to generate the binding from.
// Deprecated: Use NetworkRulesMetaData.ABI instead.
var NetworkRulesABI = NetworkRulesMetaData.ABI

// NetworkRulesBin is the compiled bytecode used for deploying new contracts.
// Deprecated: Use NetworkRulesMetaData.Bin instead.
var NetworkRulesBin = NetworkRulesMetaData.Bin

// DeployNetworkRules deploys a new Ethereum contract, binding an instance of NetworkRules to it.
func DeployNetworkRules(auth *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *NetworkRules, error) {
	parsed, err := NetworkRulesMetaData.GetAbi()
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	if parsed == nil {
		return common.Address{}, nil, nil, errors.New("GetABI returned nil")
	}

	address, tx, contract, err := bind.DeployContract(auth, *parsed, common.FromHex(NetworkRulesBin), backend)
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	return address, tx, &NetworkRules{NetworkRulesCaller: NetworkRulesCaller{contract: contract}, NetworkRulesTransactor: NetworkRulesTransactor{contract: contract}, NetworkRulesFilterer: NetworkRulesFilterer{contract: contract}}, nil
}

// NetworkRules is an auto generated Go binding around an Ethereum contract.
type NetworkRules struct {
	NetworkRulesCaller     // Read-only binding to the contract
	NetworkRulesTransactor // Write-only binding to the contract
	NetworkRulesFilterer   // Log filterer for contract events
}

// NetworkRulesCaller is an auto generated read-only Go binding around an Ethereum contract.
type NetworkRulesCaller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// NetworkRulesTransactor is an auto generated write-only Go binding around an Ethereum contract.
type NetworkRulesTransactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// NetworkRulesFilterer is an auto generated log filtering Go binding around an Ethereum contract events.
type NetworkRulesFilterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// NetworkRulesSession is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type NetworkRulesSession struct {
	Contract     *NetworkRules     // Generic contract binding to set the session for
	CallOpts     bind.CallOpts     // Call options to use throughout this session
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// NetworkRulesCallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type NetworkRulesCallerSession struct {
	Contract *NetworkRulesCaller // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts       // Call options to use throughout this session
}

// NetworkRulesTransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type NetworkRulesTransactorSession struct {
	Contract     *NetworkRulesTransactor // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts       // Transaction auth options to use throughout this session
}

// NetworkRulesRaw is an auto generated low-level Go binding around an Ethereum contract.
type NetworkRulesRaw struct {
	Contract *NetworkRules // Generic contract binding to access the raw methods on
}

// NetworkRulesCallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type NetworkRulesCallerRaw struct {
	Contract *NetworkRulesCaller // Generic read-only contract binding to access the raw methods on
}

// NetworkRulesTransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type NetworkRulesTransactorRaw struct {
	Contract *NetworkRulesTransactor // Generic write-only contract binding to access the raw methods on
}

// NewNetworkRules creates a new instance of NetworkRules, bound to a specific deployed contract.
func NewNetworkRules(address common.Address, backend bind.ContractBackend) (*NetworkRules, error) {
	contract, err := bindNetworkRules(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &NetworkRules{NetworkRulesCaller: NetworkRulesCaller{contract: contract}, NetworkRulesTransactor: NetworkRulesTransactor{contract: contract}, NetworkRulesFilterer: NetworkRulesFilterer{contract: contract}}, nil
}

// NewNetworkRulesCaller creates a new read-only instance of NetworkRules, bound to a specific deployed contract.
func NewNetworkRulesCaller(address common.Address, caller bind.ContractCaller) (*NetworkRulesCaller, error) {
	contract, err := bindNetworkRules(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &NetworkRulesCaller{contract: contract}, nil
}

// NewNetworkRulesTransactor creates a new write-only instance of NetworkRules, bound to a specific deployed contract.
func NewNetworkRulesTransactor(address common.Address, transactor bind.ContractTransactor) (*NetworkRulesTransactor, error) {
	contract, err := bindNetworkRules(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &NetworkRulesTransactor{contract: contract}, nil
}

// NewNetworkRulesFilterer creates a new log filterer instance of NetworkRules, bound to a specific deployed contract.
func NewNetworkRulesFilterer(address common.Address, filterer bind.ContractFilterer) (*NetworkRulesFilterer, error) {
	contract, err := bindNetworkRules(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &NetworkRulesFilterer{contract: contract}, nil
}

// bindNetworkRules binds a generic wrapper to an already deployed contract.
func bindNetworkRules(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := NetworkRulesMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_NetworkRules *NetworkRulesRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _NetworkRules.Contract.NetworkRulesCaller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_NetworkRules *NetworkRulesRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _NetworkRules.Contract.NetworkRulesTransactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_NetworkRules *NetworkRulesRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _NetworkRules.Contract.NetworkRulesTransactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_NetworkRules *NetworkRulesCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _NetworkRules.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_NetworkRules *NetworkRulesTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _NetworkRules.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_NetworkRules *NetworkRulesTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _NetworkRules.Contract.contract.Transact(opts, method, params...)
}

// Get is a free data retrieval call binding the contract method 0x6d4ce63c.
//
// Solidity: function get() view returns(uint256[31] values)
func (_NetworkRules *NetworkRulesCaller) Get(opts *bind.CallOpts) ([31]*big.Int, error) {
	var out []interface{}
	err := _NetworkRules.contract.Call(opts, &out, "get")

	if err != nil {
		return *new([31]*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new([31]*big.Int)).(*[31]*big.Int)

	return out0, err

}

// Get is a free data retrieval call binding the contract method 0x6d4ce63c.
//
// Solidity: function get() view returns(uint256[31] values)
func (_NetworkRules *NetworkRulesSession) Get() ([31]*big.Int, error) {
	return _NetworkRules.Contract.Get(&_NetworkRules.CallOpts)
}

// Get is a free data retrieval call binding the contract method 0x6d4ce63c.
//
// Solidity: function get() view returns(uint256[31] values)
func (_NetworkRules *NetworkRulesCallerSession) Get() ([31]*big.Int, error) {
	return _NetworkRules.Contract.Get(&_NetworkRules.CallOpts)
}

// Set is a paid mutator transaction binding the contract method 0x7d1170bf.
//
// Solidity: function set(uint256[31] values) returns()
func (_NetworkRules *NetworkRulesTransactor) Set(opts *bind.TransactOpts, values [31]*big.Int) (*types.Transaction, error) {
	return _NetworkRules.contract.Transact(opts, "set", values)
}

// Set is a paid mutator transaction binding the contract method 0x7d1170bf.
//
// Solidity: function set(uint256[31] values) returns()
func (_NetworkRules *NetworkRulesSession) Set(values [31]*big.Int) (*types.Transaction, error) {
	return _NetworkRules.Contract.Set(&_NetworkRules.TransactOpts, values)
}

// Set is a paid mutator transaction binding the contract method 0x7d1170bf.
//
// Solidity: function set(uint256[31] values) returns()
func (_NetworkRules *NetworkRulesTransactorSession) Set(values [31]*big.Int) (*types.Transaction, error) {
	return _NetworkRules.Contract.Set(&_NetworkRules.TransactOpts, values)
}
