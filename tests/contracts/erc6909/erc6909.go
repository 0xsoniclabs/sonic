// Code generated - DO NOT EDIT.
// This file is a generated binding and any manual changes will be lost.

package erc6909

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

// Erc6909MetaData contains all meta data concerning the Erc6909 contract.
var Erc6909MetaData = &bind.MetaData{
	ABI: "[{\"inputs\":[{\"internalType\":\"uint256\",\"name\":\"id\",\"type\":\"uint256\"},{\"internalType\":\"uint256\",\"name\":\"amount\",\"type\":\"uint256\"}],\"stateMutability\":\"nonpayable\",\"type\":\"constructor\"},{\"anonymous\":false,\"inputs\":[{\"indexed\":true,\"internalType\":\"address\",\"name\":\"owner\",\"type\":\"address\"},{\"indexed\":true,\"internalType\":\"address\",\"name\":\"spender\",\"type\":\"address\"},{\"indexed\":true,\"internalType\":\"uint256\",\"name\":\"id\",\"type\":\"uint256\"},{\"indexed\":false,\"internalType\":\"uint256\",\"name\":\"amount\",\"type\":\"uint256\"}],\"name\":\"Approval\",\"type\":\"event\"},{\"anonymous\":false,\"inputs\":[{\"indexed\":true,\"internalType\":\"address\",\"name\":\"owner\",\"type\":\"address\"},{\"indexed\":true,\"internalType\":\"address\",\"name\":\"spender\",\"type\":\"address\"},{\"indexed\":false,\"internalType\":\"bool\",\"name\":\"approved\",\"type\":\"bool\"}],\"name\":\"OperatorSet\",\"type\":\"event\"},{\"anonymous\":false,\"inputs\":[{\"indexed\":false,\"internalType\":\"address\",\"name\":\"caller\",\"type\":\"address\"},{\"indexed\":true,\"internalType\":\"address\",\"name\":\"sender\",\"type\":\"address\"},{\"indexed\":true,\"internalType\":\"address\",\"name\":\"receiver\",\"type\":\"address\"},{\"indexed\":true,\"internalType\":\"uint256\",\"name\":\"id\",\"type\":\"uint256\"},{\"indexed\":false,\"internalType\":\"uint256\",\"name\":\"amount\",\"type\":\"uint256\"}],\"name\":\"Transfer\",\"type\":\"event\"},{\"inputs\":[{\"internalType\":\"address\",\"name\":\"\",\"type\":\"address\"},{\"internalType\":\"address\",\"name\":\"\",\"type\":\"address\"},{\"internalType\":\"uint256\",\"name\":\"\",\"type\":\"uint256\"}],\"name\":\"allowance\",\"outputs\":[{\"internalType\":\"uint256\",\"name\":\"\",\"type\":\"uint256\"}],\"stateMutability\":\"view\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"address\",\"name\":\"spender\",\"type\":\"address\"},{\"internalType\":\"uint256\",\"name\":\"id\",\"type\":\"uint256\"},{\"internalType\":\"uint256\",\"name\":\"amount\",\"type\":\"uint256\"}],\"name\":\"approve\",\"outputs\":[{\"internalType\":\"bool\",\"name\":\"\",\"type\":\"bool\"}],\"stateMutability\":\"nonpayable\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"address\",\"name\":\"\",\"type\":\"address\"},{\"internalType\":\"uint256\",\"name\":\"\",\"type\":\"uint256\"}],\"name\":\"balanceOf\",\"outputs\":[{\"internalType\":\"uint256\",\"name\":\"\",\"type\":\"uint256\"}],\"stateMutability\":\"view\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"address\",\"name\":\"\",\"type\":\"address\"},{\"internalType\":\"address\",\"name\":\"\",\"type\":\"address\"}],\"name\":\"isOperator\",\"outputs\":[{\"internalType\":\"bool\",\"name\":\"\",\"type\":\"bool\"}],\"stateMutability\":\"view\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"address\",\"name\":\"spender\",\"type\":\"address\"},{\"internalType\":\"bool\",\"name\":\"approved\",\"type\":\"bool\"}],\"name\":\"setOperator\",\"outputs\":[{\"internalType\":\"bool\",\"name\":\"\",\"type\":\"bool\"}],\"stateMutability\":\"nonpayable\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"bytes4\",\"name\":\"interfaceId\",\"type\":\"bytes4\"}],\"name\":\"supportsInterface\",\"outputs\":[{\"internalType\":\"bool\",\"name\":\"\",\"type\":\"bool\"}],\"stateMutability\":\"pure\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"address\",\"name\":\"receiver\",\"type\":\"address\"},{\"internalType\":\"uint256\",\"name\":\"id\",\"type\":\"uint256\"},{\"internalType\":\"uint256\",\"name\":\"amount\",\"type\":\"uint256\"}],\"name\":\"transfer\",\"outputs\":[{\"internalType\":\"bool\",\"name\":\"\",\"type\":\"bool\"}],\"stateMutability\":\"nonpayable\",\"type\":\"function\"},{\"inputs\":[{\"internalType\":\"address\",\"name\":\"sender\",\"type\":\"address\"},{\"internalType\":\"address\",\"name\":\"receiver\",\"type\":\"address\"},{\"internalType\":\"uint256\",\"name\":\"id\",\"type\":\"uint256\"},{\"internalType\":\"uint256\",\"name\":\"amount\",\"type\":\"uint256\"}],\"name\":\"transferFrom\",\"outputs\":[{\"internalType\":\"bool\",\"name\":\"\",\"type\":\"bool\"}],\"stateMutability\":\"nonpayable\",\"type\":\"function\"}]",
	Bin: "0x608060405234801561000f575f5ffd5b50604051610f91380380610f9183398181016040528101906100319190610127565b805f5f3373ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8481526020019081526020015f2081905550813373ffffffffffffffffffffffffffffffffffffffff165f73ffffffffffffffffffffffffffffffffffffffff167f1b3d7edb2e9c0b0e7c525b20aaaef0f5940d2ed71663c7d39266ecafac72885933856040516100e19291906101b3565b60405180910390a450506101da565b5f5ffd5b5f819050919050565b610106816100f4565b8114610110575f5ffd5b50565b5f81519050610121816100fd565b92915050565b5f5f6040838503121561013d5761013c6100f0565b5b5f61014a85828601610113565b925050602061015b85828601610113565b9150509250929050565b5f73ffffffffffffffffffffffffffffffffffffffff82169050919050565b5f61018e82610165565b9050919050565b61019e81610184565b82525050565b6101ad816100f4565b82525050565b5f6040820190506101c65f830185610195565b6101d360208301846101a4565b9392505050565b610daa806101e75f395ff3fe608060405234801561000f575f5ffd5b5060043610610085575f3560e01c8063558a729711610059578063558a729714610149578063598af9e714610179578063b6363cf2146101a9578063fe99049a146101d957610085565b8062fdd58e1461008957806301ffc9a7146100b9578063095bcdb6146100e9578063426a849314610119575b5f5ffd5b6100a3600480360381019061009e91906109e8565b610209565b6040516100b09190610a35565b60405180910390f35b6100d360048036038101906100ce9190610aa3565b610228565b6040516100e09190610ae8565b60405180910390f35b61010360048036038101906100fe9190610b01565b610289565b6040516101109190610ae8565b60405180910390f35b610133600480360381019061012e9190610b01565b6103bf565b6040516101409190610ae8565b60405180910390f35b610163600480360381019061015e9190610b7b565b6104bd565b6040516101709190610ae8565b60405180910390f35b610193600480360381019061018e9190610bb9565b6105bc565b6040516101a09190610a35565b60405180910390f35b6101c360048036038101906101be9190610c09565b6105e7565b6040516101d09190610ae8565b60405180910390f35b6101f360048036038101906101ee9190610c47565b610611565b6040516102009190610ae8565b60405180910390f35b5f602052815f5260405f20602052805f5260405f205f91509150505481565b5f6301ffc9a760e01b827bffffffffffffffffffffffffffffffffffffffffffffffffffffffff191614806102825750630f632fb360e01b827bffffffffffffffffffffffffffffffffffffffffffffffffffffffff1916145b9050919050565b5f815f5f3373ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8581526020019081526020015f205f8282546102e49190610cd8565b92505081905550815f5f8673ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8581526020019081526020015f205f8282546103459190610d0b565b92505081905550828473ffffffffffffffffffffffffffffffffffffffff163373ffffffffffffffffffffffffffffffffffffffff167f1b3d7edb2e9c0b0e7c525b20aaaef0f5940d2ed71663c7d39266ecafac72885933866040516103ac929190610d4d565b60405180910390a4600190509392505050565b5f8160015f3373ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8673ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8581526020019081526020015f2081905550828473ffffffffffffffffffffffffffffffffffffffff163373ffffffffffffffffffffffffffffffffffffffff167fb3fd5071835887567a0671151121894ddccc2842f1d10bedad13e0d17cace9a7856040516104aa9190610a35565b60405180910390a4600190509392505050565b5f8160025f3373ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8573ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f6101000a81548160ff0219169083151502179055508273ffffffffffffffffffffffffffffffffffffffff163373ffffffffffffffffffffffffffffffffffffffff167fceb576d9f15e4e200fdb5096d64d5dfd667e16def20c1eefd14256d8e3faa267846040516105aa9190610ae8565b60405180910390a36001905092915050565b6001602052825f5260405f20602052815f5260405f20602052805f5260405f205f9250925050505481565b6002602052815f5260405f20602052805f5260405f205f915091509054906101000a900460ff1681565b5f8473ffffffffffffffffffffffffffffffffffffffff163373ffffffffffffffffffffffffffffffffffffffff16141580156106d0575060025f8673ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f3373ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f9054906101000a900460ff16155b15610821575f60015f8773ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f3373ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8581526020019081526020015f205490507fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff811461081f5782816107939190610cd8565b60015f8873ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f3373ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8681526020019081526020015f20819055505b505b815f5f8773ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8581526020019081526020015f205f82825461087b9190610cd8565b92505081905550815f5f8673ffffffffffffffffffffffffffffffffffffffff1673ffffffffffffffffffffffffffffffffffffffff1681526020019081526020015f205f8581526020019081526020015f205f8282546108dc9190610d0b565b92505081905550828473ffffffffffffffffffffffffffffffffffffffff168673ffffffffffffffffffffffffffffffffffffffff167f1b3d7edb2e9c0b0e7c525b20aaaef0f5940d2ed71663c7d39266ecafac7288593386604051610943929190610d4d565b60405180910390a460019050949350505050565b5f5ffd5b5f73ffffffffffffffffffffffffffffffffffffffff82169050919050565b5f6109848261095b565b9050919050565b6109948161097a565b811461099e575f5ffd5b50565b5f813590506109af8161098b565b92915050565b5f819050919050565b6109c7816109b5565b81146109d1575f5ffd5b50565b5f813590506109e2816109be565b92915050565b5f5f604083850312156109fe576109fd610957565b5b5f610a0b858286016109a1565b9250506020610a1c858286016109d4565b9150509250929050565b610a2f816109b5565b82525050565b5f602082019050610a485f830184610a26565b92915050565b5f7fffffffff0000000000000000000000000000000000000000000000000000000082169050919050565b610a8281610a4e565b8114610a8c575f5ffd5b50565b5f81359050610a9d81610a79565b92915050565b5f60208284031215610ab857610ab7610957565b5b5f610ac584828501610a8f565b91505092915050565b5f8115159050919050565b610ae281610ace565b82525050565b5f602082019050610afb5f830184610ad9565b92915050565b5f5f5f60608486031215610b1857610b17610957565b5b5f610b25868287016109a1565b9350506020610b36868287016109d4565b9250506040610b47868287016109d4565b9150509250925092565b610b5a81610ace565b8114610b64575f5ffd5b50565b5f81359050610b7581610b51565b92915050565b5f5f60408385031215610b9157610b90610957565b5b5f610b9e858286016109a1565b9250506020610baf85828601610b67565b9150509250929050565b5f5f5f60608486031215610bd057610bcf610957565b5b5f610bdd868287016109a1565b9350506020610bee868287016109a1565b9250506040610bff868287016109d4565b9150509250925092565b5f5f60408385031215610c1f57610c1e610957565b5b5f610c2c858286016109a1565b9250506020610c3d858286016109a1565b9150509250929050565b5f5f5f5f60808587031215610c5f57610c5e610957565b5b5f610c6c878288016109a1565b9450506020610c7d878288016109a1565b9350506040610c8e878288016109d4565b9250506060610c9f878288016109d4565b91505092959194509250565b7f4e487b71000000000000000000000000000000000000000000000000000000005f52601160045260245ffd5b5f610ce2826109b5565b9150610ced836109b5565b9250828203905081811115610d0557610d04610cab565b5b92915050565b5f610d15826109b5565b9150610d20836109b5565b9250828201905080821115610d3857610d37610cab565b5b92915050565b610d478161097a565b82525050565b5f604082019050610d605f830185610d3e565b610d6d6020830184610a26565b939250505056fea264697066735822122002db41b21cdc88168a950b2e39fb14ddcfb73a327283757cafe80309ce2ea93264736f6c634300081e0033",
}

// Erc6909ABI is the input ABI used to generate the binding from.
// Deprecated: Use Erc6909MetaData.ABI instead.
var Erc6909ABI = Erc6909MetaData.ABI

// Erc6909Bin is the compiled bytecode used for deploying new contracts.
// Deprecated: Use Erc6909MetaData.Bin instead.
var Erc6909Bin = Erc6909MetaData.Bin

// DeployErc6909 deploys a new Ethereum contract, binding an instance of Erc6909 to it.
func DeployErc6909(auth *bind.TransactOpts, backend bind.ContractBackend, id *big.Int, amount *big.Int) (common.Address, *types.Transaction, *Erc6909, error) {
	parsed, err := Erc6909MetaData.GetAbi()
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	if parsed == nil {
		return common.Address{}, nil, nil, errors.New("GetABI returned nil")
	}

	address, tx, contract, err := bind.DeployContract(auth, *parsed, common.FromHex(Erc6909Bin), backend, id, amount)
	if err != nil {
		return common.Address{}, nil, nil, err
	}
	return address, tx, &Erc6909{Erc6909Caller: Erc6909Caller{contract: contract}, Erc6909Transactor: Erc6909Transactor{contract: contract}, Erc6909Filterer: Erc6909Filterer{contract: contract}}, nil
}

// Erc6909 is an auto generated Go binding around an Ethereum contract.
type Erc6909 struct {
	Erc6909Caller     // Read-only binding to the contract
	Erc6909Transactor // Write-only binding to the contract
	Erc6909Filterer   // Log filterer for contract events
}

// Erc6909Caller is an auto generated read-only Go binding around an Ethereum contract.
type Erc6909Caller struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// Erc6909Transactor is an auto generated write-only Go binding around an Ethereum contract.
type Erc6909Transactor struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// Erc6909Filterer is an auto generated log filtering Go binding around an Ethereum contract events.
type Erc6909Filterer struct {
	contract *bind.BoundContract // Generic contract wrapper for the low level calls
}

// Erc6909Session is an auto generated Go binding around an Ethereum contract,
// with pre-set call and transact options.
type Erc6909Session struct {
	Contract     *Erc6909          // Generic contract binding to set the session for
	CallOpts     bind.CallOpts     // Call options to use throughout this session
	TransactOpts bind.TransactOpts // Transaction auth options to use throughout this session
}

// Erc6909CallerSession is an auto generated read-only Go binding around an Ethereum contract,
// with pre-set call options.
type Erc6909CallerSession struct {
	Contract *Erc6909Caller // Generic contract caller binding to set the session for
	CallOpts bind.CallOpts  // Call options to use throughout this session
}

// Erc6909TransactorSession is an auto generated write-only Go binding around an Ethereum contract,
// with pre-set transact options.
type Erc6909TransactorSession struct {
	Contract     *Erc6909Transactor // Generic contract transactor binding to set the session for
	TransactOpts bind.TransactOpts  // Transaction auth options to use throughout this session
}

// Erc6909Raw is an auto generated low-level Go binding around an Ethereum contract.
type Erc6909Raw struct {
	Contract *Erc6909 // Generic contract binding to access the raw methods on
}

// Erc6909CallerRaw is an auto generated low-level read-only Go binding around an Ethereum contract.
type Erc6909CallerRaw struct {
	Contract *Erc6909Caller // Generic read-only contract binding to access the raw methods on
}

// Erc6909TransactorRaw is an auto generated low-level write-only Go binding around an Ethereum contract.
type Erc6909TransactorRaw struct {
	Contract *Erc6909Transactor // Generic write-only contract binding to access the raw methods on
}

// NewErc6909 creates a new instance of Erc6909, bound to a specific deployed contract.
func NewErc6909(address common.Address, backend bind.ContractBackend) (*Erc6909, error) {
	contract, err := bindErc6909(address, backend, backend, backend)
	if err != nil {
		return nil, err
	}
	return &Erc6909{Erc6909Caller: Erc6909Caller{contract: contract}, Erc6909Transactor: Erc6909Transactor{contract: contract}, Erc6909Filterer: Erc6909Filterer{contract: contract}}, nil
}

// NewErc6909Caller creates a new read-only instance of Erc6909, bound to a specific deployed contract.
func NewErc6909Caller(address common.Address, caller bind.ContractCaller) (*Erc6909Caller, error) {
	contract, err := bindErc6909(address, caller, nil, nil)
	if err != nil {
		return nil, err
	}
	return &Erc6909Caller{contract: contract}, nil
}

// NewErc6909Transactor creates a new write-only instance of Erc6909, bound to a specific deployed contract.
func NewErc6909Transactor(address common.Address, transactor bind.ContractTransactor) (*Erc6909Transactor, error) {
	contract, err := bindErc6909(address, nil, transactor, nil)
	if err != nil {
		return nil, err
	}
	return &Erc6909Transactor{contract: contract}, nil
}

// NewErc6909Filterer creates a new log filterer instance of Erc6909, bound to a specific deployed contract.
func NewErc6909Filterer(address common.Address, filterer bind.ContractFilterer) (*Erc6909Filterer, error) {
	contract, err := bindErc6909(address, nil, nil, filterer)
	if err != nil {
		return nil, err
	}
	return &Erc6909Filterer{contract: contract}, nil
}

// bindErc6909 binds a generic wrapper to an already deployed contract.
func bindErc6909(address common.Address, caller bind.ContractCaller, transactor bind.ContractTransactor, filterer bind.ContractFilterer) (*bind.BoundContract, error) {
	parsed, err := Erc6909MetaData.GetAbi()
	if err != nil {
		return nil, err
	}
	return bind.NewBoundContract(address, *parsed, caller, transactor, filterer), nil
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Erc6909 *Erc6909Raw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Erc6909.Contract.Erc6909Caller.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Erc6909 *Erc6909Raw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Erc6909.Contract.Erc6909Transactor.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Erc6909 *Erc6909Raw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Erc6909.Contract.Erc6909Transactor.contract.Transact(opts, method, params...)
}

// Call invokes the (constant) contract method with params as input values and
// sets the output to result. The result type might be a single field for simple
// returns, a slice of interfaces for anonymous returns and a struct for named
// returns.
func (_Erc6909 *Erc6909CallerRaw) Call(opts *bind.CallOpts, result *[]interface{}, method string, params ...interface{}) error {
	return _Erc6909.Contract.contract.Call(opts, result, method, params...)
}

// Transfer initiates a plain transaction to move funds to the contract, calling
// its default method if one is available.
func (_Erc6909 *Erc6909TransactorRaw) Transfer(opts *bind.TransactOpts) (*types.Transaction, error) {
	return _Erc6909.Contract.contract.Transfer(opts)
}

// Transact invokes the (paid) contract method with params as input values.
func (_Erc6909 *Erc6909TransactorRaw) Transact(opts *bind.TransactOpts, method string, params ...interface{}) (*types.Transaction, error) {
	return _Erc6909.Contract.contract.Transact(opts, method, params...)
}

// Allowance is a free data retrieval call binding the contract method 0x598af9e7.
//
// Solidity: function allowance(address , address , uint256 ) view returns(uint256)
func (_Erc6909 *Erc6909Caller) Allowance(opts *bind.CallOpts, arg0 common.Address, arg1 common.Address, arg2 *big.Int) (*big.Int, error) {
	var out []interface{}
	err := _Erc6909.contract.Call(opts, &out, "allowance", arg0, arg1, arg2)

	if err != nil {
		return *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)

	return out0, err

}

// Allowance is a free data retrieval call binding the contract method 0x598af9e7.
//
// Solidity: function allowance(address , address , uint256 ) view returns(uint256)
func (_Erc6909 *Erc6909Session) Allowance(arg0 common.Address, arg1 common.Address, arg2 *big.Int) (*big.Int, error) {
	return _Erc6909.Contract.Allowance(&_Erc6909.CallOpts, arg0, arg1, arg2)
}

// Allowance is a free data retrieval call binding the contract method 0x598af9e7.
//
// Solidity: function allowance(address , address , uint256 ) view returns(uint256)
func (_Erc6909 *Erc6909CallerSession) Allowance(arg0 common.Address, arg1 common.Address, arg2 *big.Int) (*big.Int, error) {
	return _Erc6909.Contract.Allowance(&_Erc6909.CallOpts, arg0, arg1, arg2)
}

// BalanceOf is a free data retrieval call binding the contract method 0x00fdd58e.
//
// Solidity: function balanceOf(address , uint256 ) view returns(uint256)
func (_Erc6909 *Erc6909Caller) BalanceOf(opts *bind.CallOpts, arg0 common.Address, arg1 *big.Int) (*big.Int, error) {
	var out []interface{}
	err := _Erc6909.contract.Call(opts, &out, "balanceOf", arg0, arg1)

	if err != nil {
		return *new(*big.Int), err
	}

	out0 := *abi.ConvertType(out[0], new(*big.Int)).(**big.Int)

	return out0, err

}

// BalanceOf is a free data retrieval call binding the contract method 0x00fdd58e.
//
// Solidity: function balanceOf(address , uint256 ) view returns(uint256)
func (_Erc6909 *Erc6909Session) BalanceOf(arg0 common.Address, arg1 *big.Int) (*big.Int, error) {
	return _Erc6909.Contract.BalanceOf(&_Erc6909.CallOpts, arg0, arg1)
}

// BalanceOf is a free data retrieval call binding the contract method 0x00fdd58e.
//
// Solidity: function balanceOf(address , uint256 ) view returns(uint256)
func (_Erc6909 *Erc6909CallerSession) BalanceOf(arg0 common.Address, arg1 *big.Int) (*big.Int, error) {
	return _Erc6909.Contract.BalanceOf(&_Erc6909.CallOpts, arg0, arg1)
}

// IsOperator is a free data retrieval call binding the contract method 0xb6363cf2.
//
// Solidity: function isOperator(address , address ) view returns(bool)
func (_Erc6909 *Erc6909Caller) IsOperator(opts *bind.CallOpts, arg0 common.Address, arg1 common.Address) (bool, error) {
	var out []interface{}
	err := _Erc6909.contract.Call(opts, &out, "isOperator", arg0, arg1)

	if err != nil {
		return *new(bool), err
	}

	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)

	return out0, err

}

// IsOperator is a free data retrieval call binding the contract method 0xb6363cf2.
//
// Solidity: function isOperator(address , address ) view returns(bool)
func (_Erc6909 *Erc6909Session) IsOperator(arg0 common.Address, arg1 common.Address) (bool, error) {
	return _Erc6909.Contract.IsOperator(&_Erc6909.CallOpts, arg0, arg1)
}

// IsOperator is a free data retrieval call binding the contract method 0xb6363cf2.
//
// Solidity: function isOperator(address , address ) view returns(bool)
func (_Erc6909 *Erc6909CallerSession) IsOperator(arg0 common.Address, arg1 common.Address) (bool, error) {
	return _Erc6909.Contract.IsOperator(&_Erc6909.CallOpts, arg0, arg1)
}

// SupportsInterface is a free data retrieval call binding the contract method 0x01ffc9a7.
//
// Solidity: function supportsInterface(bytes4 interfaceId) pure returns(bool)
func (_Erc6909 *Erc6909Caller) SupportsInterface(opts *bind.CallOpts, interfaceId [4]byte) (bool, error) {
	var out []interface{}
	err := _Erc6909.contract.Call(opts, &out, "supportsInterface", interfaceId)

	if err != nil {
		return *new(bool), err
	}

	out0 := *abi.ConvertType(out[0], new(bool)).(*bool)

	return out0, err

}

// SupportsInterface is a free data retrieval call binding the contract method 0x01ffc9a7.
//
// Solidity: function supportsInterface(bytes4 interfaceId) pure returns(bool)
func (_Erc6909 *Erc6909Session) SupportsInterface(interfaceId [4]byte) (bool, error) {
	return _Erc6909.Contract.SupportsInterface(&_Erc6909.CallOpts, interfaceId)
}

// SupportsInterface is a free data retrieval call binding the contract method 0x01ffc9a7.
//
// Solidity: function supportsInterface(bytes4 interfaceId) pure returns(bool)
func (_Erc6909 *Erc6909CallerSession) SupportsInterface(interfaceId [4]byte) (bool, error) {
	return _Erc6909.Contract.SupportsInterface(&_Erc6909.CallOpts, interfaceId)
}

// Approve is a paid mutator transaction binding the contract method 0x426a8493.
//
// Solidity: function approve(address spender, uint256 id, uint256 amount) returns(bool)
func (_Erc6909 *Erc6909Transactor) Approve(opts *bind.TransactOpts, spender common.Address, id *big.Int, amount *big.Int) (*types.Transaction, error) {
	return _Erc6909.contract.Transact(opts, "approve", spender, id, amount)
}

// Approve is a paid mutator transaction binding the contract method 0x426a8493.
//
// Solidity: function approve(address spender, uint256 id, uint256 amount) returns(bool)
func (_Erc6909 *Erc6909Session) Approve(spender common.Address, id *big.Int, amount *big.Int) (*types.Transaction, error) {
	return _Erc6909.Contract.Approve(&_Erc6909.TransactOpts, spender, id, amount)
}

// Approve is a paid mutator transaction binding the contract method 0x426a8493.
//
// Solidity: function approve(address spender, uint256 id, uint256 amount) returns(bool)
func (_Erc6909 *Erc6909TransactorSession) Approve(spender common.Address, id *big.Int, amount *big.Int) (*types.Transaction, error) {
	return _Erc6909.Contract.Approve(&_Erc6909.TransactOpts, spender, id, amount)
}

// SetOperator is a paid mutator transaction binding the contract method 0x558a7297.
//
// Solidity: function setOperator(address spender, bool approved) returns(bool)
func (_Erc6909 *Erc6909Transactor) SetOperator(opts *bind.TransactOpts, spender common.Address, approved bool) (*types.Transaction, error) {
	return _Erc6909.contract.Transact(opts, "setOperator", spender, approved)
}

// SetOperator is a paid mutator transaction binding the contract method 0x558a7297.
//
// Solidity: function setOperator(address spender, bool approved) returns(bool)
func (_Erc6909 *Erc6909Session) SetOperator(spender common.Address, approved bool) (*types.Transaction, error) {
	return _Erc6909.Contract.SetOperator(&_Erc6909.TransactOpts, spender, approved)
}

// SetOperator is a paid mutator transaction binding the contract method 0x558a7297.
//
// Solidity: function setOperator(address spender, bool approved) returns(bool)
func (_Erc6909 *Erc6909TransactorSession) SetOperator(spender common.Address, approved bool) (*types.Transaction, error) {
	return _Erc6909.Contract.SetOperator(&_Erc6909.TransactOpts, spender, approved)
}

// Transfer is a paid mutator transaction binding the contract method 0x095bcdb6.
//
// Solidity: function transfer(address receiver, uint256 id, uint256 amount) returns(bool)
func (_Erc6909 *Erc6909Transactor) Transfer(opts *bind.TransactOpts, receiver common.Address, id *big.Int, amount *big.Int) (*types.Transaction, error) {
	return _Erc6909.contract.Transact(opts, "transfer", receiver, id, amount)
}

// Transfer is a paid mutator transaction binding the contract method 0x095bcdb6.
//
// Solidity: function transfer(address receiver, uint256 id, uint256 amount) returns(bool)
func (_Erc6909 *Erc6909Session) Transfer(receiver common.Address, id *big.Int, amount *big.Int) (*types.Transaction, error) {
	return _Erc6909.Contract.Transfer(&_Erc6909.TransactOpts, receiver, id, amount)
}

// Transfer is a paid mutator transaction binding the contract method 0x095bcdb6.
//
// Solidity: function transfer(address receiver, uint256 id, uint256 amount) returns(bool)
func (_Erc6909 *Erc6909TransactorSession) Transfer(receiver common.Address, id *big.Int, amount *big.Int) (*types.Transaction, error) {
	return _Erc6909.Contract.Transfer(&_Erc6909.TransactOpts, receiver, id, amount)
}

// TransferFrom is a paid mutator transaction binding the contract method 0xfe99049a.
//
// Solidity: function transferFrom(address sender, address receiver, uint256 id, uint256 amount) returns(bool)
func (_Erc6909 *Erc6909Transactor) TransferFrom(opts *bind.TransactOpts, sender common.Address, receiver common.Address, id *big.Int, amount *big.Int) (*types.Transaction, error) {
	return _Erc6909.contract.Transact(opts, "transferFrom", sender, receiver, id, amount)
}

// TransferFrom is a paid mutator transaction binding the contract method 0xfe99049a.
//
// Solidity: function transferFrom(address sender, address receiver, uint256 id, uint256 amount) returns(bool)
func (_Erc6909 *Erc6909Session) TransferFrom(sender common.Address, receiver common.Address, id *big.Int, amount *big.Int) (*types.Transaction, error) {
	return _Erc6909.Contract.TransferFrom(&_Erc6909.TransactOpts, sender, receiver, id, amount)
}

// TransferFrom is a paid mutator transaction binding the contract method 0xfe99049a.
//
// Solidity: function transferFrom(address sender, address receiver, uint256 id, uint256 amount) returns(bool)
func (_Erc6909 *Erc6909TransactorSession) TransferFrom(sender common.Address, receiver common.Address, id *big.Int, amount *big.Int) (*types.Transaction, error) {
	return _Erc6909.Contract.TransferFrom(&_Erc6909.TransactOpts, sender, receiver, id, amount)
}

// Erc6909ApprovalIterator is returned from FilterApproval and is used to iterate over the raw logs and unpacked data for Approval events raised by the Erc6909 contract.
type Erc6909ApprovalIterator struct {
	Event *Erc6909Approval // Event containing the contract specifics and raw log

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
func (it *Erc6909ApprovalIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(Erc6909Approval)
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
		it.Event = new(Erc6909Approval)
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
func (it *Erc6909ApprovalIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *Erc6909ApprovalIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// Erc6909Approval represents a Approval event raised by the Erc6909 contract.
type Erc6909Approval struct {
	Owner   common.Address
	Spender common.Address
	Id      *big.Int
	Amount  *big.Int
	Raw     types.Log // Blockchain specific contextual infos
}

// FilterApproval is a free log retrieval operation binding the contract event 0xb3fd5071835887567a0671151121894ddccc2842f1d10bedad13e0d17cace9a7.
//
// Solidity: event Approval(address indexed owner, address indexed spender, uint256 indexed id, uint256 amount)
func (_Erc6909 *Erc6909Filterer) FilterApproval(opts *bind.FilterOpts, owner []common.Address, spender []common.Address, id []*big.Int) (*Erc6909ApprovalIterator, error) {

	var ownerRule []interface{}
	for _, ownerItem := range owner {
		ownerRule = append(ownerRule, ownerItem)
	}
	var spenderRule []interface{}
	for _, spenderItem := range spender {
		spenderRule = append(spenderRule, spenderItem)
	}
	var idRule []interface{}
	for _, idItem := range id {
		idRule = append(idRule, idItem)
	}

	logs, sub, err := _Erc6909.contract.FilterLogs(opts, "Approval", ownerRule, spenderRule, idRule)
	if err != nil {
		return nil, err
	}
	return &Erc6909ApprovalIterator{contract: _Erc6909.contract, event: "Approval", logs: logs, sub: sub}, nil
}

// WatchApproval is a free log subscription operation binding the contract event 0xb3fd5071835887567a0671151121894ddccc2842f1d10bedad13e0d17cace9a7.
//
// Solidity: event Approval(address indexed owner, address indexed spender, uint256 indexed id, uint256 amount)
func (_Erc6909 *Erc6909Filterer) WatchApproval(opts *bind.WatchOpts, sink chan<- *Erc6909Approval, owner []common.Address, spender []common.Address, id []*big.Int) (event.Subscription, error) {

	var ownerRule []interface{}
	for _, ownerItem := range owner {
		ownerRule = append(ownerRule, ownerItem)
	}
	var spenderRule []interface{}
	for _, spenderItem := range spender {
		spenderRule = append(spenderRule, spenderItem)
	}
	var idRule []interface{}
	for _, idItem := range id {
		idRule = append(idRule, idItem)
	}

	logs, sub, err := _Erc6909.contract.WatchLogs(opts, "Approval", ownerRule, spenderRule, idRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(Erc6909Approval)
				if err := _Erc6909.contract.UnpackLog(event, "Approval", log); err != nil {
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

// ParseApproval is a log parse operation binding the contract event 0xb3fd5071835887567a0671151121894ddccc2842f1d10bedad13e0d17cace9a7.
//
// Solidity: event Approval(address indexed owner, address indexed spender, uint256 indexed id, uint256 amount)
func (_Erc6909 *Erc6909Filterer) ParseApproval(log types.Log) (*Erc6909Approval, error) {
	event := new(Erc6909Approval)
	if err := _Erc6909.contract.UnpackLog(event, "Approval", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// Erc6909OperatorSetIterator is returned from FilterOperatorSet and is used to iterate over the raw logs and unpacked data for OperatorSet events raised by the Erc6909 contract.
type Erc6909OperatorSetIterator struct {
	Event *Erc6909OperatorSet // Event containing the contract specifics and raw log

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
func (it *Erc6909OperatorSetIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(Erc6909OperatorSet)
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
		it.Event = new(Erc6909OperatorSet)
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
func (it *Erc6909OperatorSetIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *Erc6909OperatorSetIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// Erc6909OperatorSet represents a OperatorSet event raised by the Erc6909 contract.
type Erc6909OperatorSet struct {
	Owner    common.Address
	Spender  common.Address
	Approved bool
	Raw      types.Log // Blockchain specific contextual infos
}

// FilterOperatorSet is a free log retrieval operation binding the contract event 0xceb576d9f15e4e200fdb5096d64d5dfd667e16def20c1eefd14256d8e3faa267.
//
// Solidity: event OperatorSet(address indexed owner, address indexed spender, bool approved)
func (_Erc6909 *Erc6909Filterer) FilterOperatorSet(opts *bind.FilterOpts, owner []common.Address, spender []common.Address) (*Erc6909OperatorSetIterator, error) {

	var ownerRule []interface{}
	for _, ownerItem := range owner {
		ownerRule = append(ownerRule, ownerItem)
	}
	var spenderRule []interface{}
	for _, spenderItem := range spender {
		spenderRule = append(spenderRule, spenderItem)
	}

	logs, sub, err := _Erc6909.contract.FilterLogs(opts, "OperatorSet", ownerRule, spenderRule)
	if err != nil {
		return nil, err
	}
	return &Erc6909OperatorSetIterator{contract: _Erc6909.contract, event: "OperatorSet", logs: logs, sub: sub}, nil
}

// WatchOperatorSet is a free log subscription operation binding the contract event 0xceb576d9f15e4e200fdb5096d64d5dfd667e16def20c1eefd14256d8e3faa267.
//
// Solidity: event OperatorSet(address indexed owner, address indexed spender, bool approved)
func (_Erc6909 *Erc6909Filterer) WatchOperatorSet(opts *bind.WatchOpts, sink chan<- *Erc6909OperatorSet, owner []common.Address, spender []common.Address) (event.Subscription, error) {

	var ownerRule []interface{}
	for _, ownerItem := range owner {
		ownerRule = append(ownerRule, ownerItem)
	}
	var spenderRule []interface{}
	for _, spenderItem := range spender {
		spenderRule = append(spenderRule, spenderItem)
	}

	logs, sub, err := _Erc6909.contract.WatchLogs(opts, "OperatorSet", ownerRule, spenderRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(Erc6909OperatorSet)
				if err := _Erc6909.contract.UnpackLog(event, "OperatorSet", log); err != nil {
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

// ParseOperatorSet is a log parse operation binding the contract event 0xceb576d9f15e4e200fdb5096d64d5dfd667e16def20c1eefd14256d8e3faa267.
//
// Solidity: event OperatorSet(address indexed owner, address indexed spender, bool approved)
func (_Erc6909 *Erc6909Filterer) ParseOperatorSet(log types.Log) (*Erc6909OperatorSet, error) {
	event := new(Erc6909OperatorSet)
	if err := _Erc6909.contract.UnpackLog(event, "OperatorSet", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}

// Erc6909TransferIterator is returned from FilterTransfer and is used to iterate over the raw logs and unpacked data for Transfer events raised by the Erc6909 contract.
type Erc6909TransferIterator struct {
	Event *Erc6909Transfer // Event containing the contract specifics and raw log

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
func (it *Erc6909TransferIterator) Next() bool {
	// If the iterator failed, stop iterating
	if it.fail != nil {
		return false
	}
	// If the iterator completed, deliver directly whatever's available
	if it.done {
		select {
		case log := <-it.logs:
			it.Event = new(Erc6909Transfer)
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
		it.Event = new(Erc6909Transfer)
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
func (it *Erc6909TransferIterator) Error() error {
	return it.fail
}

// Close terminates the iteration process, releasing any pending underlying
// resources.
func (it *Erc6909TransferIterator) Close() error {
	it.sub.Unsubscribe()
	return nil
}

// Erc6909Transfer represents a Transfer event raised by the Erc6909 contract.
type Erc6909Transfer struct {
	Caller   common.Address
	Sender   common.Address
	Receiver common.Address
	Id       *big.Int
	Amount   *big.Int
	Raw      types.Log // Blockchain specific contextual infos
}

// FilterTransfer is a free log retrieval operation binding the contract event 0x1b3d7edb2e9c0b0e7c525b20aaaef0f5940d2ed71663c7d39266ecafac728859.
//
// Solidity: event Transfer(address caller, address indexed sender, address indexed receiver, uint256 indexed id, uint256 amount)
func (_Erc6909 *Erc6909Filterer) FilterTransfer(opts *bind.FilterOpts, sender []common.Address, receiver []common.Address, id []*big.Int) (*Erc6909TransferIterator, error) {

	var senderRule []interface{}
	for _, senderItem := range sender {
		senderRule = append(senderRule, senderItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}
	var idRule []interface{}
	for _, idItem := range id {
		idRule = append(idRule, idItem)
	}

	logs, sub, err := _Erc6909.contract.FilterLogs(opts, "Transfer", senderRule, receiverRule, idRule)
	if err != nil {
		return nil, err
	}
	return &Erc6909TransferIterator{contract: _Erc6909.contract, event: "Transfer", logs: logs, sub: sub}, nil
}

// WatchTransfer is a free log subscription operation binding the contract event 0x1b3d7edb2e9c0b0e7c525b20aaaef0f5940d2ed71663c7d39266ecafac728859.
//
// Solidity: event Transfer(address caller, address indexed sender, address indexed receiver, uint256 indexed id, uint256 amount)
func (_Erc6909 *Erc6909Filterer) WatchTransfer(opts *bind.WatchOpts, sink chan<- *Erc6909Transfer, sender []common.Address, receiver []common.Address, id []*big.Int) (event.Subscription, error) {

	var senderRule []interface{}
	for _, senderItem := range sender {
		senderRule = append(senderRule, senderItem)
	}
	var receiverRule []interface{}
	for _, receiverItem := range receiver {
		receiverRule = append(receiverRule, receiverItem)
	}
	var idRule []interface{}
	for _, idItem := range id {
		idRule = append(idRule, idItem)
	}

	logs, sub, err := _Erc6909.contract.WatchLogs(opts, "Transfer", senderRule, receiverRule, idRule)
	if err != nil {
		return nil, err
	}
	return event.NewSubscription(func(quit <-chan struct{}) error {
		defer sub.Unsubscribe()
		for {
			select {
			case log := <-logs:
				// New log arrived, parse the event and forward to the user
				event := new(Erc6909Transfer)
				if err := _Erc6909.contract.UnpackLog(event, "Transfer", log); err != nil {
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

// ParseTransfer is a log parse operation binding the contract event 0x1b3d7edb2e9c0b0e7c525b20aaaef0f5940d2ed71663c7d39266ecafac728859.
//
// Solidity: event Transfer(address caller, address indexed sender, address indexed receiver, uint256 indexed id, uint256 amount)
func (_Erc6909 *Erc6909Filterer) ParseTransfer(log types.Log) (*Erc6909Transfer, error) {
	event := new(Erc6909Transfer)
	if err := _Erc6909.contract.UnpackLog(event, "Transfer", log); err != nil {
		return nil, err
	}
	event.Raw = log
	return event, nil
}
