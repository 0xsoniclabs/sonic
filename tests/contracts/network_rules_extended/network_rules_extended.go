// Code generated - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package network_rules_extended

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

// NetworkRulesExtendedMetaData contains all meta data concerning the NetworkRulesExtended contract.
var NetworkRulesExtendedMetaData = &bind.MetaData{
	ABI: "[{\"inputs\":[{\"internalType\":\"uint256[32]\",\"name\":\"values\",\"type\":\"uint256[32]\"}],\"name\":\"set\",\"outputs\":[],\"stateMutability\":\"nonpayable\",\"type\":\"function\"}]",
	Bin: "0x6080604052348015600e575f5ffd5b506101da8061001c5f395ff3fe608060405234801561000f575f5ffd5b5060043610610029575f3560e01c806342e241121461002d575b5f5ffd5b61004061003b366004610144565b610042565b005b61004b5f610110565b813510156100b05760405162461bcd60e51b815260206004820152602860248201527f4e6574776f726b52756c65733a2068617264466f726b206973206e6f6e2d64656044820152676372656173696e6760c01b606482015260840160405180910390fd5b5f5b602081101561010c575f6100e6827fdfda76dd5c11ddaf6b5ec2f2c370cd41164c24b764058c431e849d543a65b50061017f565b90505f8383602081106100fb576100fb61016b565b6020020135909155506001016100b2565b5050565b5f8061013c837fdfda76dd5c11ddaf6b5ec2f2c370cd41164c24b764058c431e849d543a65b50061017f565b549392505050565b5f6104008284031215610155575f5ffd5b8261040083011115610165575f5ffd5b50919050565b634e487b7160e01b5f52603260045260245ffd5b8082018082111561019e57634e487b7160e01b5f52601160045260245ffd5b9291505056fea2646970667358221220e5deba9700a269a636e1cc52542528454321e4f36e8423bf3299dc914e29dcf764736f6c634300081e0033",
}

// NetworkRulesExtendedABI is the input ABI used to generate the binding from.
// Deprecated: Use NetworkRulesExtendedMetaData.ABI instead.
var NetworkRulesExtendedABI = NetworkRulesExtendedMetaData.ABI

// NetworkRulesExtendedBin is the compiled bytecode used for deploying new contracts.
// Deprecated: Use NetworkRulesExtendedMetaData.Bin instead.
var NetworkRulesExtendedBin = NetworkRulesExtendedMetaData.Bin

// DeployNetworkRulesExtended deploys a new Ethereum contract, binding an instance of NetworkRulesExtended to it.
func DeployNetworkRulesExtended(auth *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *NetworkRulesExtended, error) {
	parsed, err := NetworkRulesExtendedMetaData.GetAbi()
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	if parsed == nil {
		return common.Address{}, nil, nil, errors.New("GetABI returned nil")
	}

	address, tx, contract, err := bind.DeployContract(auth, *parsed, common.FromHex(NetworkRulesExtendedBin), backend)
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	return address, tx, &NetworkRulesExtended{NetworkRulesExtendedCaller: NetworkRulesExtendedCaller{contract: contract}, NetworkRulesExtendedTransactor: NetworkRulesExtendedTransactor{contract: contract}, NetworkRulesExtendedFilterer: NetworkRulesExtendedFilterer{contract: contract}}, nil
}

// NetworkRulesExtended is an auto generated Go binding around an Ethereum contract.
type NetworkRulesExtended struct {
	NetworkRulesExtendedCaller     // Read-only binding to the contract
	NetworkRulesExtendedTransactor // Write-only binding to the contract
	NetworkRulesExtendedFilterer   // Log filterer for contract events
}

// NetworkRulesExtendedCaller is an auto generated read-only Go binding around an Ethereum contract.
type NetworkRulesExtendedCaller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// NetworkRulesExtendedTransactor is an auto generated write-only Go binding around an Ethereum contract.
type NetworkRulesExtendedTransactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// NetworkRulesExtendedFilterer is an auto generated log filtering Go binding around an Ethereum contract events.
type NetworkRulesExtendedFilterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// NetworkRulesExtendedSession is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type NetworkRulesExtendedSession struct {
	Contract     *NetworkRulesExtended // Generic contract binding to set the session for
	CallOpts     bind.CallOpts         // Call options to use throughout this session
	TransactOpts bind.TransactOpts     // Transaction auth options to use throughout this session
}

// NetworkRulesExtendedCallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type NetworkRulesExtendedCallerSession struct {
	Contract *NetworkRulesExtendedCaller // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts               // Call options to use throughout this session
}

// NetworkRulesExtendedTransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type NetworkRulesExtendedTransactorSession struct {
	Contract     *NetworkRulesExtendedTransactor // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts               // Transaction auth options to use throughout this session
}

// NetworkRulesExtendedRaw is an auto generated low-level Go binding around an Ethereum contract.
type NetworkRulesExtendedRaw struct {
	Contract *NetworkRulesExtended // Generic contract binding to access the raw methods on
}

// NetworkRulesExtendedCallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type NetworkRulesExtendedCallerRaw struct {
	Contract *NetworkRulesExtendedCaller // Generic read-only contract binding to access the raw methods on
}

// NetworkRulesExtendedTransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type NetworkRulesExtendedTransactorRaw struct {
	Contract *NetworkRulesExtendedTransactor // Generic write-only contract binding to access the raw methods on
}

// NewNetworkRulesExtended creates a new instance of NetworkRulesExtended, bound to a specific deployed contract.
func NewNetworkRulesExtended(address common.Address, backend bind.ContractBackend) (*NetworkRulesExtended, error) {
	contract, err := bindNetworkRulesExtended(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &NetworkRulesExtended{NetworkRulesExtendedCaller: NetworkRulesExtendedCaller{contract: contract}, NetworkRulesExtendedTransactor: NetworkRulesExtendedTransactor{contract: contract}, NetworkRulesExtendedFilterer: NetworkRulesExtendedFilterer{contract: contract}}, nil
}

// NewNetworkRulesExtendedCaller creates a new read-only instance of NetworkRulesExtended, bound to a specific deployed contract.
func NewNetworkRulesExtendedCaller(address common.Address, caller bind.ContractCaller) (*NetworkRulesExtendedCaller, error) {
	contract, err := bindNetworkRulesExtended(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &NetworkRulesExtendedCaller{contract: contract}, nil
}

// NewNetworkRulesExtendedTransactor creates a new write-only instance of NetworkRulesExtended, bound to a specific deployed contract.
func NewNetworkRulesExtendedTransactor(address common.Address, transactor bind.ContractTransactor) (*NetworkRulesExtendedTransactor, error) {
	contract, err := bindNetworkRulesExtended(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &NetworkRulesExtendedTransactor{contract: contract}, nil
}

// NewNetworkRulesExtendedFilterer creates a new log filterer instance of NetworkRulesExtended, bound to a specific deployed contract.
func NewNetworkRulesExtendedFilterer(address common.Address, filterer bind.ContractFilterer) (*NetworkRulesExtendedFilterer, error) {
	contract, err := bindNetworkRulesExtended(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &NetworkRulesExtendedFilterer{contract: contract}, nil
}

// bindNetworkRulesExtended binds a generic wrapper to an already deployed contract.
func bindNetworkRulesExtended(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := NetworkRulesExtendedMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_NetworkRulesExtended *NetworkRulesExtendedRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _NetworkRulesExtended.Contract.NetworkRulesExtendedCaller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_NetworkRulesExtended *NetworkRulesExtendedRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _NetworkRulesExtended.Contract.NetworkRulesExtendedTransactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_NetworkRulesExtended *NetworkRulesExtendedRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _NetworkRulesExtended.Contract.NetworkRulesExtendedTransactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_NetworkRulesExtended *NetworkRulesExtendedCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _NetworkRulesExtended.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_NetworkRulesExtended *NetworkRulesExtendedTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _NetworkRulesExtended.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_NetworkRulesExtended *NetworkRulesExtendedTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _NetworkRulesExtended.Contract.contract.Transact(opts, method, params...)
}

// Set is a paid mutator transaction binding the contract method 0x42e24112.
//
// Solidity: function set(uint256[32] values) returns()
func (_NetworkRulesExtended *NetworkRulesExtendedTransactor) Set(opts *bind.TransactOpts, values [32]*big.Int) (*types.Transaction, error) {
	return _NetworkRulesExtended.contract.Transact(opts, "set", values)
}

// Set is a paid mutator transaction binding the contract method 0x42e24112.
//
// Solidity: function set(uint256[32] values) returns()
func (_NetworkRulesExtended *NetworkRulesExtendedSession) Set(values [32]*big.Int) (*types.Transaction, error) {
	return _NetworkRulesExtended.Contract.Set(&_NetworkRulesExtended.TransactOpts, values)
}

// Set is a paid mutator transaction binding the contract method 0x42e24112.
//
// Solidity: function set(uint256[32] values) returns()
func (_NetworkRulesExtended *NetworkRulesExtendedTransactorSession) Set(values [32]*big.Int) (*types.Transaction, error) {
	return _NetworkRulesExtended.Contract.Set(&_NetworkRulesExtended.TransactOpts, values)
}
