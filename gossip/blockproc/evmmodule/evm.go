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

package evmmodule

import (
	"fmt"
	"math/big"
	"time"

	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/params"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/evmcore/core_types"
	"github.com/0xsoniclabs/sonic/gossip/blockproc"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/gossip/gasprice"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
)

//go:generate go tool mockgen -source=evm.go -destination=evm_mock.go -package=evmmodule

type EVMModule struct {
	// Whether the module is used for replaying blocks or for head state processing.
	forReplay bool

	// overrideInterpreter, if not nil, replaces the interpreter factory of the VM
	// configuration of the network rules.
	overrideInterpreter vm.InterpreterFactory

	// foreignEnvAt, if not nil, supplies the block environment of a chain Sonic
	// did not produce; see NewForForeignChain.
	foreignEnvAt func(idx.Block) *ForeignBlockEnv
}

// ForeignBlockEnv is the block environment of a recorded block of a chain that
// Sonic did not produce, e.g. an Ethereum test chain. It replaces every part of
// the environment Sonic would otherwise derive from its own rules.
type ForeignBlockEnv struct {
	// EvmChainConfig is the recorded chain's config, which selects its forks.
	EvmChainConfig *params.ChainConfig
	Coinbase       common.Address
	// BaseFee is taken as recorded; nil means the block has no base fee.
	BaseFee     *big.Int
	BlobBaseFee *big.Int
	GasLimit    uint64
	// Difficulty is what the DIFFICULTY opcode reports; zero marks the block as
	// post-merge.
	Difficulty *big.Int
}

// NewForForeignChain creates an EVM module replaying the blocks of a chain that
// Sonic did not produce. envAt returns the recorded environment of a block. The
// blocks run under the Ethereum reference VM semantics (see
// opera.GetEthereumVmConfig). It must not be used by a Sonic node.
func NewForForeignChain(envAt func(idx.Block) *ForeignBlockEnv) *EVMModule {
	return &EVMModule{forReplay: true, foreignEnvAt: envAt}
}

// New creates an EVM module for head state processing.
func New() *EVMModule {
	return &EVMModule{}
}

// NewForReplay creates an EVM module for replaying blocks. If overrideInterpreter
// is not nil, the interpreters it creates execute the transactions instead of the
// default ones.
func NewForReplay(overrideInterpreter vm.InterpreterFactory) *EVMModule {
	return &EVMModule{forReplay: true, overrideInterpreter: overrideInterpreter}
}

func (p *EVMModule) Start(
	blockNumber idx.Block,
	blockTime inter.Timestamp,
	epoch idx.Epoch,
	statedb state.StateDB,
	reader evmcore.DummyChain,
	onNewLog func(*core_types.Log),
	rules opera.Rules,
	evmCfg *params.ChainConfig,
	prevrandao common.Hash,
	metrics evmcore.BlockExecutionMetrics,
) blockproc.EVMProcessor {
	var prevBlockHash common.Hash
	var baseFee *big.Int
	var foreignEnv *ForeignBlockEnv
	if p.foreignEnvAt != nil {
		foreignEnv = p.foreignEnvAt(blockNumber)
		if foreignEnv.EvmChainConfig != nil {
			evmCfg = foreignEnv.EvmChainConfig
		}
	}
	if foreignEnv != nil {
		baseFee = foreignEnv.BaseFee
		if blockNumber != 0 {
			prevBlockHash = reader.Header(common.Hash{}, uint64(blockNumber-1)).Hash
		}
	} else if blockNumber == 0 {
		baseFee = gasprice.GetInitialBaseFee(rules.Economy)
	} else {
		header := reader.Header(common.Hash{}, uint64(blockNumber-1))
		prevBlockHash = header.Hash
		baseFee = gasprice.GetBaseFeeForNextBlock(gasprice.ParentBlockInfo{
			BaseFee:  header.BaseFee,
			Duration: header.Duration,
			GasUsed:  header.GasUsed,
		}, rules.Economy)
	}

	// Start block
	statedb.BeginBlock(uint64(blockNumber))

	return &OperaEVMProcessor{
		blockTime:           blockTime,
		epoch:               epoch,
		reader:              reader,
		statedb:             statedb,
		onNewLog:            onNewLog,
		rules:               rules,
		evmCfg:              evmCfg,
		blockIdx:            uint64(blockNumber),
		prevBlockHash:       prevBlockHash,
		prevRandao:          prevrandao,
		gasBaseFee:          baseFee,
		processorFactory:    stateProcessorFactory{},
		freezeChecker:       freeze.NewRegistryChecker(rules.Upgrades.AccountFreeze, statedb),
		metrics:             metrics,
		forReplay:           p.forReplay,
		overrideInterpreter: p.overrideInterpreter,
		foreignEnv:          foreignEnv,
	}
}

type OperaEVMProcessor struct {
	blockTime inter.Timestamp
	epoch     idx.Epoch
	reader    evmcore.DummyChain
	statedb   state.StateDB
	onNewLog  func(*core_types.Log)
	rules     opera.Rules
	evmCfg    *params.ChainConfig

	blockIdx      uint64
	prevBlockHash common.Hash
	gasBaseFee    *big.Int

	gasUsed uint64

	processedTxs []evmcore.ProcessedTransaction
	prevRandao   common.Hash

	processorFactory _stateProcessorFactory

	// freezeChecker is shared by all Execute calls of the block.
	freezeChecker freeze.Checker

	metrics evmcore.BlockExecutionMetrics

	// Whether the processor is used for replaying blocks or for head state processing.
	forReplay bool

	// overrideInterpreter, if not nil, replaces the interpreter factory of the VM
	// configuration of the network rules.
	overrideInterpreter vm.InterpreterFactory

	// foreignEnv is the recorded environment of a block of a foreign chain. It
	// is nil for Sonic blocks.
	foreignEnv *ForeignBlockEnv
}

func (p *OperaEVMProcessor) evmBlockWith(txs types.Transactions) *evmcore.EvmBlock {
	baseFee := p.rules.Economy.MinGasPrice
	if !p.rules.Upgrades.London {
		baseFee = nil
	} else if p.rules.Upgrades.Sonic {
		baseFee = p.gasBaseFee
	}

	prevRandao := common.Hash{}
	// This condition must be kept, otherwise Sonic will not be able to synchronize
	if p.rules.Upgrades.Sonic {
		prevRandao = p.prevRandao
	}

	var withdrawalsHash *common.Hash = nil
	if p.rules.Upgrades.Sonic {
		withdrawalsHash = &types.EmptyWithdrawalsHash
	}

	blobBaseFee := evmcore.GetBlobBaseFee().ToBig()
	coinbase := evmcore.GetCoinbase()
	gasLimit := p.rules.Blocks.MaxBlockGas
	if env := p.foreignEnv; env != nil {
		coinbase = env.Coinbase
		prevRandao = p.prevRandao
		baseFee = env.BaseFee
		if env.BlobBaseFee != nil {
			blobBaseFee = env.BlobBaseFee
		}
		if env.GasLimit != 0 {
			gasLimit = env.GasLimit
		}
	}
	h := &evmcore.EvmHeader{
		Number:          new(big.Int).SetUint64(p.blockIdx),
		ParentHash:      p.prevBlockHash,
		Root:            common.Hash{}, // state root is added later
		Time:            p.blockTime,
		Coinbase:        coinbase,
		GasLimit:        gasLimit,
		GasUsed:         p.gasUsed,
		BaseFee:         baseFee,
		BlobBaseFee:     blobBaseFee,
		PrevRandao:      prevRandao,
		WithdrawalsHash: withdrawalsHash,
		Epoch:           p.epoch,
	}

	return evmcore.NewEvmBlock(h, txs)
}

func (p *OperaEVMProcessor) Execute(txs types.Transactions, gasLimit uint64, sizeLimit uint64) evmcore.ProcessSummary {
	var evmProcessor _stateProcessor
	if p.forReplay {
		evmProcessor = p.processorFactory.NewStateProcessorForReplay(p.evmCfg, p.reader, p.rules.Upgrades)
	} else {
		evmProcessor = p.processorFactory.NewStateProcessorForHeadState(p.evmCfg, p.reader, p.rules.Upgrades, p.metrics)
	}
	trueTxsOffset := int(0)
	for _, tx := range p.processedTxs {
		if tx.Receipt != nil {
			trueTxsOffset++
		}
	}

	vmConfig := opera.GetVmConfig(p.rules)
	if p.overrideInterpreter != nil {
		vmConfig.Interpreter = p.overrideInterpreter
	}

	// Process txs
	evmBlock := p.evmBlockWith(txs)
	var summary evmcore.ProcessSummary
	if env := p.foreignEnv; env != nil {
		vmConfig = opera.GetEthereumVmConfig()
		difficulty := new(big.Int) // copied: the block context may zero it
		if env.Difficulty != nil {
			difficulty.Set(env.Difficulty)
		}
		summary = evmProcessor.ProcessWithDifficulty(evmBlock, p.statedb, p.freezeChecker, vmConfig, gasLimit, &p.gasUsed, trueTxsOffset, p.onNewLog, difficulty, sizeLimit)
	} else {
		summary = evmProcessor.Process(evmBlock, p.statedb, p.freezeChecker, vmConfig, gasLimit, &p.gasUsed, trueTxsOffset, p.onNewLog, sizeLimit)
	}

	p.processedTxs = append(p.processedTxs, summary.ProcessedTransactions...)

	return summary
}

func (p *OperaEVMProcessor) Finalize() (evmBlock *evmcore.EvmBlock, numSkipped int, receipts types.Receipts, err error) {
	transactions := make(types.Transactions, 0, len(p.processedTxs))
	receipts = make(types.Receipts, 0, len(p.processedTxs))
	for _, tx := range p.processedTxs {
		if tx.Receipt != nil {
			transactions = append(transactions, tx.Transaction)
			receipts = append(receipts, tx.Receipt)
		} else {
			numSkipped++
		}
	}

	evmBlock = p.evmBlockWith(transactions)

	// Apply the block to the live state.
	stagedBlock, err := p.statedb.EndBlock(evmBlock.Number.Uint64())
	if err != nil {
		// Any failures invalidate the DB, and there is no way of recovering from it.
		return nil, 0, nil, fmt.Errorf("failed to end block %d: %w", evmBlock.Number, err)
	}
	if stagedBlock == nil {
		// defensive: a committable StateDB never returns a nil staged block
		return nil, 0, nil, fmt.Errorf("staged block %d is nil", evmBlock.Number)
	}
	// Commits to the archive right away as no staging is supported in sonic.
	done, err := stagedBlock.Commit()
	if err != nil {
		return nil, 0, nil, fmt.Errorf("failed to commit block %d: %w", evmBlock.Number, err)
	}
	// Use asynchronous archive update for blocks older than one hour to speed up catching up.
	// For recent blocks (within the last hour), wait for the update to complete
	// to ensure the latest state is available for both live and archive databases.
	if time.Since(evmBlock.Time.Time()) < 1*time.Hour && done != nil {
		if err := done.Wait(); err != nil {
			// the underlying database has collected an error during finalize or
			// a previous operation. State consistency and its persistence my
			// have been compromised.
			return nil, 0, nil, fmt.Errorf("failed to finalize block %d on archive: %w", evmBlock.Number, err)
		}
	}

	evmBlock.Root = p.statedb.GetStateHash()

	return
}

// _stateProcessorFactory is an internal interface to allow introducing mocked
// state processors in tests.
type _stateProcessorFactory interface {
	NewStateProcessorForHeadState(
		evmCfg *params.ChainConfig,
		reader evmcore.DummyChain,
		upgrades opera.Upgrades,
		metrics evmcore.BlockExecutionMetrics,
	) _stateProcessor

	NewStateProcessorForReplay(
		evmCfg *params.ChainConfig,
		reader evmcore.DummyChain,
		upgrades opera.Upgrades,
	) _stateProcessor
}

// _stateProcessor is an internal interface to allow introducing mocked
// state processors in tests.
type _stateProcessor interface {
	Process(
		block *evmcore.EvmBlock,
		statedb state.StateDB,
		freezeChecker freeze.Checker,
		vmCfg vm.Config,
		gasLimit uint64,
		gasUsed *uint64,
		trueTxOffset int,
		onNewLog func(*core_types.Log),
		remainingSize uint64,
	) evmcore.ProcessSummary

	ProcessWithDifficulty(
		block *evmcore.EvmBlock,
		statedb state.StateDB,
		freezeChecker freeze.Checker,
		vmCfg vm.Config,
		gasLimit uint64,
		gasUsed *uint64,
		trueTxOffset int,
		onNewLog func(*core_types.Log),
		difficulty *big.Int,
		remainingSize uint64,
	) evmcore.ProcessSummary
}

// stateProcessorFactory is the production implementation of the
// _stateProcessorFactory using the real evmcore.StateProcessor.
type stateProcessorFactory struct{}

func (stateProcessorFactory) NewStateProcessorForHeadState(
	evmCfg *params.ChainConfig,
	reader evmcore.DummyChain,
	upgrades opera.Upgrades,
	metrics evmcore.BlockExecutionMetrics,
) _stateProcessor {
	return evmcore.NewStateProcessorForHeadState(evmCfg, reader, upgrades, metrics)
}

func (stateProcessorFactory) NewStateProcessorForReplay(
	evmCfg *params.ChainConfig,
	reader evmcore.DummyChain,
	upgrades opera.Upgrades,
) _stateProcessor {
	return evmcore.NewStateProcessorForReplay(evmCfg, reader, upgrades)
}
