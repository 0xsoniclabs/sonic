// Code generated - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package payer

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

// PayerFactoryMetaData contains all meta data concerning the PayerFactory contract.
var PayerFactoryMetaData = &bind.MetaData{
	ABI: "[{\"inputs\":[],\"name\":\"create\",\"outputs\":[],\"stateMutability\":\"payable\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"bytes32\",\"name\":\"salt\",\"type\":\"bytes32\"}],\"name\":\"create2\",\"outputs\":[],\"stateMutability\":\"payable\",\"type\":\"function\"}]",
	Bin: "0x6080604052348015600e575f5ffd5b5061081f8061001c5f395ff3fe608060405260043610610028575f3560e01c806378ab7b3e1461002c578063efc81a8c14610048575b5f5ffd5b610046600480360381019061004191906100f5565b610052565b005b610050610085565b005b348190604051610061906100b1565b82906040518091039083f59050905080158015610080573d5f5f3e3d5ffd5b505050565b34604051610092906100b1565b6040518091039082f09050801580156100ad573d5f5f3e3d5ffd5b5050565b6106c98061012183390190565b5f5ffd5b5f819050919050565b6100d4816100c2565b81146100de575f5ffd5b50565b5f813590506100ef816100cb565b92915050565b5f6020828403121561010a576101096100be565b5b5f610117848285016100e1565b9150509291505056fe60806040526106b8806100115f395ff3fe608060405260043610610037575f3560e01c806360f33168146100425780636fadcf721461006a578063c4076876146100925761003e565b3661003e57005b5f5ffd5b34801561004d575f5ffd5b506100686004803603810190610063919061034f565b6100ba565b005b348015610075575f5ffd5b50610090600480360381019061008b9190610429565b61015d565b005b34801561009d575f5ffd5b506100b860048036038101906100b3919061034f565b61020d565b005b7fa407512f55b997f70a9a70748a26ed0835149ad64fe171ac710d2df831322fe182826040516100eb9291906104f0565b60405180910390a18173ffffffffffffffffffffffffffffffffffffffff168160405161011790610544565b5f6040518083038185875af1925050503d805f8114610151576040519150601f19603f3d011682016040523d82523d5f602084013e610156565b606091505b5050505050565b5f8373ffffffffffffffffffffffffffffffffffffffff16838360405161018592919061058a565b5f604051808303815f865af19150503d805f81146101be576040519150601f19603f3d011682016040523d82523d5f602084013e6101c3565b606091505b5050905080610207576040517f08c379a00000000000000000000000000000000000000000000000000000000081526004016101fe906105fc565b60405180910390fd5b50505050565b5f8273ffffffffffffffffffffffffffffffffffffffff168260405161023290610544565b5f6040518083038185875af1925050503d805f811461026c576040519150601f19603f3d011682016040523d82523d5f602084013e610271565b606091505b50509050806102b5576040517f08c379a00000000000000000000000000000000000000000000000000000000081526004016102ac90610664565b60405180910390fd5b505050565b5f5ffd5b5f5ffd5b5f73ffffffffffffffffffffffffffffffffffffffff82169050919050565b5f6102eb826102c2565b9050919050565b6102fb816102e1565b8114610305575f5ffd5b50565b5f81359050610316816102f2565b92915050565b5f819050919050565b61032e8161031c565b8114610338575f5ffd5b50565b5f8135905061034981610325565b92915050565b5f5f60408385031215610365576103646102ba565b5b5f61037285828601610308565b92505060206103838582860161033b565b9150509250929050565b5f610397826102c2565b9050919050565b6103a78161038d565b81146103b1575f5ffd5b50565b5f813590506103c28161039e565b92915050565b5f5ffd5b5f5ffd5b5f5ffd5b5f5f83601f8401126103e9576103e86103c8565b5b8235905067ffffffffffffffff811115610406576104056103cc565b5b602083019150836001820283011115610422576104216103d0565b5b9250929050565b5f5f5f604084860312156104405761043f6102ba565b5b5f61044d868287016103b4565b935050602084013567ffffffffffffffff81111561046e5761046d6102be565b5b61047a868287016103d4565b92509250509250925092565b5f819050919050565b5f6104a96104a461049f846102c2565b610486565b6102c2565b9050919050565b5f6104ba8261048f565b9050919050565b5f6104cb826104b0565b9050919050565b6104db816104c1565b82525050565b6104ea8161031c565b82525050565b5f6040820190506105035f8301856104d2565b61051060208301846104e1565b9392505050565b5f81905092915050565b50565b5f61052f5f83610517565b915061053a82610521565b5f82019050919050565b5f61054e82610524565b9150819050919050565b828183375f83830152505050565b5f6105718385610517565b935061057e838584610558565b82840190509392505050565b5f610596828486610566565b91508190509392505050565b5f82825260208201905092915050565b7f666f7277617264206661696c65640000000000000000000000000000000000005f82015250565b5f6105e6600e836105a2565b91506105f1826105b2565b602082019050919050565b5f6020820190508181035f830152610613816105da565b9050919050565b7f7061796d656e74206661696c65640000000000000000000000000000000000005f82015250565b5f61064e600e836105a2565b91506106598261061a565b602082019050919050565b5f6020820190508181035f83015261067b81610642565b905091905056fea26469706673582212204469cca05b86d1afc78d414f496e972f367f6a835a030ab87c352b8b0f1bca7164736f6c634300081e0033a26469706673582212208f5232e7dd2f2b2e707cfa5f23fa24ed0e7fcc17b1a6ee1ca5bebac67f49891764736f6c634300081e0033",
}

// PayerFactoryABI is the input ABI used to generate the binding from.
// Deprecated: Use PayerFactoryMetaData.ABI instead.
var PayerFactoryABI = PayerFactoryMetaData.ABI

// PayerFactoryBin is the compiled bytecode used for deploying new contracts.
// Deprecated: Use PayerFactoryMetaData.Bin instead.
var PayerFactoryBin = PayerFactoryMetaData.Bin

// DeployPayerFactory deploys a new Ethereum contract, binding an instance of PayerFactory to it.
func DeployPayerFactory(auth *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *PayerFactory, error) {
	parsed, err := PayerFactoryMetaData.GetAbi()
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	if parsed == nil {
		return common.Address{}, nil, nil, errors.New("GetABI returned nil")
	}

	address, tx, contract, err := bind.DeployContract(auth, *parsed, common.FromHex(PayerFactoryBin), backend)
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	return address, tx, &PayerFactory{PayerFactoryCaller: PayerFactoryCaller{contract: contract}, PayerFactoryTransactor: PayerFactoryTransactor{contract: contract}, PayerFactoryFilterer: PayerFactoryFilterer{contract: contract}}, nil
}

// PayerFactory is an auto generated Go binding around an Ethereum contract.
type PayerFactory struct {
	PayerFactoryCaller     // Read-only binding to the contract
	PayerFactoryTransactor // Write-only binding to the contract
	PayerFactoryFilterer   // Log filterer for contract events
}

// PayerFactoryCaller is an auto generated read-only Go binding around an Ethereum contract.
type PayerFactoryCaller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// PayerFactoryTransactor is an auto generated write-only Go binding around an Ethereum contract.
type PayerFactoryTransactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// PayerFactoryFilterer is an auto generated log filtering Go binding around an Ethereum contract events.
type PayerFactoryFilterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// PayerFactorySession is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type PayerFactorySession struct {
	Contract     *PayerFactory     // Generic contract binding to set the session for
	CallOpts     bind.CallOpts     // Call options to use throughout this session
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// PayerFactoryCallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type PayerFactoryCallerSession struct {
	Contract *PayerFactoryCaller // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts       // Call options to use throughout this session
}

// PayerFactoryTransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type PayerFactoryTransactorSession struct {
	Contract     *PayerFactoryTransactor // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts       // Transaction auth options to use throughout this session
}

// PayerFactoryRaw is an auto generated low-level Go binding around an Ethereum contract.
type PayerFactoryRaw struct {
	Contract *PayerFactory // Generic contract binding to access the raw methods on
}

// PayerFactoryCallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type PayerFactoryCallerRaw struct {
	Contract *PayerFactoryCaller // Generic read-only contract binding to access the raw methods on
}

// PayerFactoryTransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type PayerFactoryTransactorRaw struct {
	Contract *PayerFactoryTransactor // Generic write-only contract binding to access the raw methods on
}

// NewPayerFactory creates a new instance of PayerFactory, bound to a specific deployed contract.
func NewPayerFactory(address common.Address, backend bind.ContractBackend) (*PayerFactory, error) {
	contract, err := bindPayerFactory(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &PayerFactory{PayerFactoryCaller: PayerFactoryCaller{contract: contract}, PayerFactoryTransactor: PayerFactoryTransactor{contract: contract}, PayerFactoryFilterer: PayerFactoryFilterer{contract: contract}}, nil
}

// NewPayerFactoryCaller creates a new read-only instance of PayerFactory, bound to a specific deployed contract.
func NewPayerFactoryCaller(address common.Address, caller bind.ContractCaller) (*PayerFactoryCaller, error) {
	contract, err := bindPayerFactory(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &PayerFactoryCaller{contract: contract}, nil
}

// NewPayerFactoryTransactor creates a new write-only instance of PayerFactory, bound to a specific deployed contract.
func NewPayerFactoryTransactor(address common.Address, transactor bind.ContractTransactor) (*PayerFactoryTransactor, error) {
	contract, err := bindPayerFactory(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &PayerFactoryTransactor{contract: contract}, nil
}

// NewPayerFactoryFilterer creates a new log filterer instance of PayerFactory, bound to a specific deployed contract.
func NewPayerFactoryFilterer(address common.Address, filterer bind.ContractFilterer) (*PayerFactoryFilterer, error) {
	contract, err := bindPayerFactory(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &PayerFactoryFilterer{contract: contract}, nil
}

// bindPayerFactory binds a generic wrapper to an already deployed contract.
func bindPayerFactory(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := PayerFactoryMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_PayerFactory *PayerFactoryRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _PayerFactory.Contract.PayerFactoryCaller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_PayerFactory *PayerFactoryRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _PayerFactory.Contract.PayerFactoryTransactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_PayerFactory *PayerFactoryRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _PayerFactory.Contract.PayerFactoryTransactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_PayerFactory *PayerFactoryCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _PayerFactory.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_PayerFactory *PayerFactoryTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _PayerFactory.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_PayerFactory *PayerFactoryTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _PayerFactory.Contract.contract.Transact(opts, method, params...)
}

// Create is a paid mutator transaction binding the contract method 0xefc81a8c.
//
// Solidity: function create() payable returns()
func (_PayerFactory *PayerFactoryTransactor) Create(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _PayerFactory.contract.Transact(opts, "create")
}

// Create is a paid mutator transaction binding the contract method 0xefc81a8c.
//
// Solidity: function create() payable returns()
func (_PayerFactory *PayerFactorySession) Create() (*types.Transaction, error) {
	return _PayerFactory.Contract.Create(&_PayerFactory.TransactOpts)
}

// Create is a paid mutator transaction binding the contract method 0xefc81a8c.
//
// Solidity: function create() payable returns()
func (_PayerFactory *PayerFactoryTransactorSession) Create() (*types.Transaction, error) {
	return _PayerFactory.Contract.Create(&_PayerFactory.TransactOpts)
}

// Create2 is a paid mutator transaction binding the contract method 0x78ab7b3e.
//
// Solidity: function create2(bytes32 salt) payable returns()
func (_PayerFactory *PayerFactoryTransactor) Create2(opts *bind.TransactOpts, salt [32]byte) (*types.Transaction, error) {
	return _PayerFactory.contract.Transact(opts, "create2", salt)
}

// Create2 is a paid mutator transaction binding the contract method 0x78ab7b3e.
//
// Solidity: function create2(bytes32 salt) payable returns()
func (_PayerFactory *PayerFactorySession) Create2(salt [32]byte) (*types.Transaction, error) {
	return _PayerFactory.Contract.Create2(&_PayerFactory.TransactOpts, salt)
}

// Create2 is a paid mutator transaction binding the contract method 0x78ab7b3e.
//
// Solidity: function create2(bytes32 salt) payable returns()
func (_PayerFactory *PayerFactoryTransactorSession) Create2(salt [32]byte) (*types.Transaction, error) {
	return _PayerFactory.Contract.Create2(&_PayerFactory.TransactOpts, salt)
}
