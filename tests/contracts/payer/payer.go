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

// PayerMetaData contains all meta data concerning the Payer contract.
var PayerMetaData = &bind.MetaData{
	ABI: "[{\"inputs\":[],\"stateMutability\":\"payable\",\"type\":\"constructor\"},{\"anonymous\":false,\"inputs\":[{\"indexed\":false,\"internalType\":\"address\",\"name\":\"to\",\"type\":\"address\"},{\"indexed\":false,\"internalType\":\"uint256\",\"name\":\"amount\",\"type\":\"uint256\"}],\"name\":\"Paying\",\"type\":\"event\"},{\"inputs\":[{\"internalType\":\"address\",\"name\":\"to\",\"type\":\"address\"},{\"internalType\":\"bytes\",\"name\":\"data\",\"type\":\"bytes\"}],\"name\":\"forward\",\"outputs\":[],\"stateMutability\":\"nonpayable\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"addresspayable\",\"name\":\"to\",\"type\":\"address\"},{\"internalType\":\"uint256\",\"name\":\"amount\",\"type\":\"uint256\"}],\"name\":\"pay\",\"outputs\":[],\"stateMutability\":\"nonpayable\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"addresspayable\",\"name\":\"to\",\"type\":\"address\"},{\"internalType\":\"uint256\",\"name\":\"amount\",\"type\":\"uint256\"}],\"name\":\"payIgnoringResult\",\"outputs\":[],\"stateMutability\":\"nonpayable\",\"type\":\"function\"},{\"stateMutability\":\"payable\",\"type\":\"receive\"}]",
	Bin: "0x60806040526106b8806100115f395ff3fe608060405260043610610037575f3560e01c806360f33168146100425780636fadcf721461006a578063c4076876146100925761003e565b3661003e57005b5f5ffd5b34801561004d575f5ffd5b506100686004803603810190610063919061034f565b6100ba565b005b348015610075575f5ffd5b50610090600480360381019061008b9190610429565b61015d565b005b34801561009d575f5ffd5b506100b860048036038101906100b3919061034f565b61020d565b005b7fa407512f55b997f70a9a70748a26ed0835149ad64fe171ac710d2df831322fe182826040516100eb9291906104f0565b60405180910390a18173ffffffffffffffffffffffffffffffffffffffff168160405161011790610544565b5f6040518083038185875af1925050503d805f8114610151576040519150601f19603f3d011682016040523d82523d5f602084013e610156565b606091505b5050505050565b5f8373ffffffffffffffffffffffffffffffffffffffff16838360405161018592919061058a565b5f604051808303815f865af19150503d805f81146101be576040519150601f19603f3d011682016040523d82523d5f602084013e6101c3565b606091505b5050905080610207576040517f08c379a00000000000000000000000000000000000000000000000000000000081526004016101fe906105fc565b60405180910390fd5b50505050565b5f8273ffffffffffffffffffffffffffffffffffffffff168260405161023290610544565b5f6040518083038185875af1925050503d805f811461026c576040519150601f19603f3d011682016040523d82523d5f602084013e610271565b606091505b50509050806102b5576040517f08c379a00000000000000000000000000000000000000000000000000000000081526004016102ac90610664565b60405180910390fd5b505050565b5f5ffd5b5f5ffd5b5f73ffffffffffffffffffffffffffffffffffffffff82169050919050565b5f6102eb826102c2565b9050919050565b6102fb816102e1565b8114610305575f5ffd5b50565b5f81359050610316816102f2565b92915050565b5f819050919050565b61032e8161031c565b8114610338575f5ffd5b50565b5f8135905061034981610325565b92915050565b5f5f60408385031215610365576103646102ba565b5b5f61037285828601610308565b92505060206103838582860161033b565b9150509250929050565b5f610397826102c2565b9050919050565b6103a78161038d565b81146103b1575f5ffd5b50565b5f813590506103c28161039e565b92915050565b5f5ffd5b5f5ffd5b5f5ffd5b5f5f83601f8401126103e9576103e86103c8565b5b8235905067ffffffffffffffff811115610406576104056103cc565b5b602083019150836001820283011115610422576104216103d0565b5b9250929050565b5f5f5f604084860312156104405761043f6102ba565b5b5f61044d868287016103b4565b935050602084013567ffffffffffffffff81111561046e5761046d6102be565b5b61047a868287016103d4565b92509250509250925092565b5f819050919050565b5f6104a96104a461049f846102c2565b610486565b6102c2565b9050919050565b5f6104ba8261048f565b9050919050565b5f6104cb826104b0565b9050919050565b6104db816104c1565b82525050565b6104ea8161031c565b82525050565b5f6040820190506105035f8301856104d2565b61051060208301846104e1565b9392505050565b5f81905092915050565b50565b5f61052f5f83610517565b915061053a82610521565b5f82019050919050565b5f61054e82610524565b9150819050919050565b828183375f83830152505050565b5f6105718385610517565b935061057e838584610558565b82840190509392505050565b5f610596828486610566565b91508190509392505050565b5f82825260208201905092915050565b7f666f7277617264206661696c65640000000000000000000000000000000000005f82015250565b5f6105e6600e836105a2565b91506105f1826105b2565b602082019050919050565b5f6020820190508181035f830152610613816105da565b9050919050565b7f7061796d656e74206661696c65640000000000000000000000000000000000005f82015250565b5f61064e600e836105a2565b91506106598261061a565b602082019050919050565b5f6020820190508181035f83015261067b81610642565b905091905056fea26469706673582212204469cca05b86d1afc78d414f496e972f367f6a835a030ab87c352b8b0f1bca7164736f6c634300081e0033",
}

// PayerABI is the input ABI used to generate the binding from.
// Deprecated: Use PayerMetaData.ABI instead.
var PayerABI = PayerMetaData.ABI

// PayerBin is the compiled bytecode used for deploying new contracts.
// Deprecated: Use PayerMetaData.Bin instead.
var PayerBin = PayerMetaData.Bin

// DeployPayer deploys a new Ethereum contract, binding an instance of Payer to it.
func DeployPayer(auth *bind.TransactOpts, backend bind.ContractBackend) (common.Address, *types.Transaction, *Payer, error) {
	parsed, err := PayerMetaData.GetAbi()
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	if parsed == nil {
		return common.Address{}, nil, nil, errors.New("GetABI returned nil")
	}

	address, tx, contract, err := bind.DeployContract(auth, *parsed, common.FromHex(PayerBin), backend)
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	return address, tx, &Payer{PayerCaller: PayerCaller{contract: contract}, PayerTransactor: PayerTransactor{contract: contract}, PayerFilterer: PayerFilterer{contract: contract}}, nil
}

// Payer is an auto generated Go binding around an Ethereum contract.
type Payer struct {
	PayerCaller     // Read-only binding to the contract
	PayerTransactor // Write-only binding to the contract
	PayerFilterer   // Log filterer for contract events
}

// PayerCaller is an auto generated read-only Go binding around an Ethereum contract.
type PayerCaller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// PayerTransactor is an auto generated write-only Go binding around an Ethereum contract.
type PayerTransactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// PayerFilterer is an auto generated log filtering Go binding around an Ethereum contract events.
type PayerFilterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// PayerSession is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type PayerSession struct {
	Contract     *Payer            // Generic contract binding to set the session for
	CallOpts     bind.CallOpts     // Call options to use throughout this session
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// PayerCallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type PayerCallerSession struct {
	Contract *PayerCaller  // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts // Call options to use throughout this session
}

// PayerTransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type PayerTransactorSession struct {
	Contract     *PayerTransactor  // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// PayerRaw is an auto generated low-level Go binding around an Ethereum contract.
type PayerRaw struct {
	Contract *Payer // Generic contract binding to access the raw methods on
}

// PayerCallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type PayerCallerRaw struct {
	Contract *PayerCaller // Generic read-only contract binding to access the raw methods on
}

// PayerTransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type PayerTransactorRaw struct {
	Contract *PayerTransactor // Generic write-only contract binding to access the raw methods on
}

// NewPayer creates a new instance of Payer, bound to a specific deployed contract.
func NewPayer(address common.Address, backend bind.ContractBackend) (*Payer, error) {
	contract, err := bindPayer(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &Payer{PayerCaller: PayerCaller{contract: contract}, PayerTransactor: PayerTransactor{contract: contract}, PayerFilterer: PayerFilterer{contract: contract}}, nil
}

// NewPayerCaller creates a new read-only instance of Payer, bound to a specific deployed contract.
func NewPayerCaller(address common.Address, caller bind.ContractCaller) (*PayerCaller, error) {
	contract, err := bindPayer(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &PayerCaller{contract: contract}, nil
}

// NewPayerTransactor creates a new write-only instance of Payer, bound to a specific deployed contract.
func NewPayerTransactor(address common.Address, transactor bind.ContractTransactor) (*PayerTransactor, error) {
	contract, err := bindPayer(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &PayerTransactor{contract: contract}, nil
}

// NewPayerFilterer creates a new log filterer instance of Payer, bound to a specific deployed contract.
func NewPayerFilterer(address common.Address, filterer bind.ContractFilterer) (*PayerFilterer, error) {
	contract, err := bindPayer(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &PayerFilterer{contract: contract}, nil
}

// bindPayer binds a generic wrapper to an already deployed contract.
func bindPayer(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := PayerMetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Payer *PayerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Payer.Contract.PayerCaller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Payer *PayerRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Payer.Contract.PayerTransactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Payer *PayerRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Payer.Contract.PayerTransactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Payer *PayerCallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Payer.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Payer *PayerTransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Payer.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Payer *PayerTransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Payer.Contract.contract.Transact(opts, method, params...)
}

// Forward is a paid mutator transaction binding the contract method 0x6fadcf72.
//
// Solidity: function forward(address to, bytes data) returns()
func (_Payer *PayerTransactor) Forward(opts *bind.TransactOpts, to common.Address, data []byte) (*types.Transaction, error) {
	return _Payer.contract.Transact(opts, "forward", to, data)
}

// Forward is a paid mutator transaction binding the contract method 0x6fadcf72.
//
// Solidity: function forward(address to, bytes data) returns()
func (_Payer *PayerSession) Forward(to common.Address, data []byte) (*types.Transaction, error) {
	return _Payer.Contract.Forward(&_Payer.TransactOpts, to, data)
}

// Forward is a paid mutator transaction binding the contract method 0x6fadcf72.
//
// Solidity: function forward(address to, bytes data) returns()
func (_Payer *PayerTransactorSession) Forward(to common.Address, data []byte) (*types.Transaction, error) {
	return _Payer.Contract.Forward(&_Payer.TransactOpts, to, data)
}

// Pay is a paid mutator transaction binding the contract method 0xc4076876.
//
// Solidity: function pay(address to, uint256 amount) returns()
func (_Payer *PayerTransactor) Pay(opts *bind.TransactOpts, to common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Payer.contract.Transact(opts, "pay", to, amount)
}

// Pay is a paid mutator transaction binding the contract method 0xc4076876.
//
// Solidity: function pay(address to, uint256 amount) returns()
func (_Payer *PayerSession) Pay(to common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Payer.Contract.Pay(&_Payer.TransactOpts, to, amount)
}

// Pay is a paid mutator transaction binding the contract method 0xc4076876.
//
// Solidity: function pay(address to, uint256 amount) returns()
func (_Payer *PayerTransactorSession) Pay(to common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Payer.Contract.Pay(&_Payer.TransactOpts, to, amount)
}

// PayIgnoringResult is a paid mutator transaction binding the contract method 0x60f33168.
//
// Solidity: function payIgnoringResult(address to, uint256 amount) returns()
func (_Payer *PayerTransactor) PayIgnoringResult(opts *bind.TransactOpts, to common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Payer.contract.Transact(opts, "payIgnoringResult", to, amount)
}

// PayIgnoringResult is a paid mutator transaction binding the contract method 0x60f33168.
//
// Solidity: function payIgnoringResult(address to, uint256 amount) returns()
func (_Payer *PayerSession) PayIgnoringResult(to common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Payer.Contract.PayIgnoringResult(&_Payer.TransactOpts, to, amount)
}

// PayIgnoringResult is a paid mutator transaction binding the contract method 0x60f33168.
//
// Solidity: function payIgnoringResult(address to, uint256 amount) returns()
func (_Payer *PayerTransactorSession) PayIgnoringResult(to common.Address, amount *big.Int) (*types.Transaction, error) {
	return _Payer.Contract.PayIgnoringResult(&_Payer.TransactOpts, to, amount)
}

// Receive is a paid mutator transaction binding the contract receive function.
//
// Solidity: receive() payable returns()
func (_Payer *PayerTransactor) Receive(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Payer.contract.RawTransact(opts, nil) // calldata is disallowed for receive function
}

// Receive is a paid mutator transaction binding the contract receive function.
//
// Solidity: receive() payable returns()
func (_Payer *PayerSession) Receive() (*types.Transaction, error) {
	return _Payer.Contract.Receive(&_Payer.TransactOpts)
}

// Receive is a paid mutator transaction binding the contract receive function.
//
// Solidity: receive() payable returns()
func (_Payer *PayerTransactorSession) Receive() (*types.Transaction, error) {
	return _Payer.Contract.Receive(&_Payer.TransactOpts)
}

// PayerPayingIterator is returned from FilterPaying and is used to iterate over the raw logs and unpacked data for Paying events raised by the Payer contract.
type PayerPayingIterator struct {
	Event *PayerPaying // Event containing the contract specifics and raw log

	contract *bind.BoundContract // Generic contract to use for unpacking event data
	event    string              // Event name to use for unpacking event data

	logs chan types.Log        // Log channel receiving the found contract events
	sub  ethereum.Subscription // Subscription for errors, completion and termination
	done bool                  // Whether the subscription completed delivering logs
	fail error                 // Occurred error to stop iteration
}

// Next advances the iterator to the subsequent event, returning whether there
// are any more events found. In case of a retrieval or parsing error, false is
// returned and Error() can be queried for the exact failure.
func (it *PayerPayingIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(PayerPaying)
			if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
				it.fail = err
				return false
			}
			it.Event.Raw = log
			return true

		default:
			return false
		}
	}
	// Iterator still in progress, wait for either a data or an error event
	select {
	case log := <-it.logs:
		it.Event = new(PayerPaying)
		if err := it.contract.UnpackLog(it.Event, it.event, log); err != nil {
			it.fail = err
			return false
		}
		it.Event.Raw = log
		return true

	case err := <-it.sub.Err():
		it.done = true
		it.fail = err
		return it.Next()
	}
}

// Error returns any retrieval or parsing error occurred during filtering.
func (it *PayerPayingIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *PayerPayingIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// PayerPaying represents a Paying event raised by the Payer contract.
type PayerPaying struct {
	To     common.Address
	Amount *big.Int
	Raw    types.Log // Blockchain specific contextual infos
}

// FilterPaying is a free log retrieval operation binding the contract event 0xa407512f55b997f70a9a70748a26ed0835149ad64fe171ac710d2df831322fe1.
//
// Solidity: event Paying(address to, uint256 amount)
func (_Payer *PayerFilterer) FilterPaying(opts *bind.FilterOpts) (*PayerPayingIterator, error) {

	logs, sub, err := _Payer.contract.FilterLogs(opts, "Paying")
	if err != nil {
		return nil, err
	}
	return &PayerPayingIterator{contract: _Payer.contract, event: "Paying", logs: logs, sub: sub}, nil
}

// WatchPaying is a free log subscription operation binding the contract event 0xa407512f55b997f70a9a70748a26ed0835149ad64fe171ac710d2df831322fe1.
//
// Solidity: event Paying(address to, uint256 amount)
func (_Payer *PayerFilterer) WatchPaying(opts *bind.WatchOpts, sink chan<- *PayerPaying) (event.Subscription, error) {

	logs, sub, err := _Payer.contract.WatchLogs(opts, "Paying")
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(PayerPaying)
				if err := _Payer.contract.UnpackLog(event, "Paying", log); err != nil {
					// If the signature doesn't match, skip this log.
					if errors.Is(err, bind.ErrEventSignatureMismatch) {
						continue
					}
					return err
				}
				event.Raw = log

				select {
				case sink <- event:
				case err := <-sub.Err():
					return err
				case <-quit:
					return nil
				}
			case err := <-sub.Err():
				return err
			case <-quit:
				return nil
			}
		}
	}), nil
}

// ParsePaying is a log parse operation binding the contract event 0xa407512f55b997f70a9a70748a26ed0835149ad64fe171ac710d2df831322fe1.
//
// Solidity: event Paying(address to, uint256 amount)
func (_Payer *PayerFilterer) ParsePaying(log types.Log) (*PayerPaying, error) {
	event := new(PayerPaying)
	if err := _Payer.contract.UnpackLog(event, "Paying", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}
