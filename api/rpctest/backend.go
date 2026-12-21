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

// Package rpctest provides tools for testing RPC handlers.
//
// The core component is a fake backend that implements the ethapi.Backend interface,
// allowing developers to create controlled environments for testing various RPC
// methods without needing a full node. NewBackendBuilder is the main entry point
// for constructing a fake backend, and therefore using the tools in this package.
//
// The features implemented in the fake backend are introduced on demand as tests
// require more of them, if a new test uses a backend method which is not yet implemented,
// the fake backend will panic.
package rpctest

import (
	"cmp"
	"context"
	"errors"
	"math/big"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/0xsoniclabs/sonic/api/ethapi"
	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/bundle"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	notify "github.com/ethereum/go-ethereum/event"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rpc"
)

//go:generate go tool mockgen -source=backend.go -destination=backend_mock.go -package=rpctest

// AccountState represents the state of an account
// in the fake backend's state database.
type AccountState struct {
	Nonce   uint64
	Balance *big.Int
	Code    []byte
	Store   map[common.Hash]common.Hash
}

// Block represents a block in the fake backend's block history.
type Block struct {
	Number     uint64
	Time       uint64
	Hash       common.Hash
	ParentHash common.Hash
	// PrevRandao is the previous block's RANDAO value.
	// If non zero, it enables Shanghai, Cancun, Prague, and Osaka features
	// depending on the chain config.
	PrevRandao common.Hash
	BaseFee    *big.Int
	// Difficulty is the block's difficulty. It is zero for Sonic blocks and for
	// post-merge Ethereum blocks; a recorded pre-merge block carries its own.
	Difficulty   *big.Int
	GasLimit     uint64
	GasUsed      uint64
	Root         common.Hash
	TxHash       common.Hash
	Transactions map[common.Hash]*Transaction
}

// Transaction represents a transaction in the fake backend's block history.
type Transaction struct {
	tx          *types.Transaction
	blockNumber uint64
	txIndex     uint64
	receipt     *types.Receipt
}

// NewTransaction creates a Transaction with the given parameters.
// receipt may be nil for tests that don't require receipt data.
func NewTransaction(tx *types.Transaction, blockNumber uint64, txIndex uint64, receipt *types.Receipt) *Transaction {
	return &Transaction{
		tx:          tx,
		blockNumber: blockNumber,
		txIndex:     txIndex,
		receipt:     receipt,
	}
}

// backendBuilder accumulates the configuration of a fakeBackend. It holds the
// backend by pointer because fakeBackend contains an event feed, which must not
// be copied.
type backendBuilder struct {
	be *fakeBackend
}

// NewBackendBuilder creates a new backendBuilder with default values for all fields of the fakeBackend.
//
// An example of using the builder in a test:
//
//		func TestMyRPCMethod(t *testing.T) {
//		    backend := rpctest.NewBackendBuilder(t).
//
//		        // preload some account state
//		        WithAccount(someAddress, rpctest.AccountState{Balance: big.NewInt(1e18)}).
//
//		        // Define a custom block history
//		        WithBlockHistory([]Block{
//		            {Number: 1, Hash: common.HexToHash("0xabc"), ParentHash: common.HexToHash("0xdef")},
//		            {Number: 2, Hash: common.HexToHash("0xdef"), ParentHash: common.HexToHash("0xabc")},
//		        }).
//
//		        // Build the instance
//		        Build()
//
//		    // Use backend in the test...
//		    api := SomeRPCHandler{backend: backend}
//
//		    // Call the RPC method
//		    result, err := api.MyRPCMethod(t.Context(), ...)
//
//	     	// Assert results...
//		}
func NewBackendBuilder(t *testing.T) backendBuilder {
	return backendBuilder{
		be: &fakeBackend{
			chainID:      opera.FakeNetworkID,
			state:        NewTestState(t),
			blockHistory: defaultBlockHistory(),
		},
	}
}

// WithChainID sets the chain ID for the fake backend.
//
// By default, the chain ID is set to the FakeNetworkID defined in the opera package.
func (b backendBuilder) WithChainID(chainID uint64) backendBuilder {
	b.be.chainID = chainID
	return b
}

// WithBlockHistory sets the block history for the fake backend.
//
// By default, the block history contains a single block with number 1 and hash "0x1".
func (b backendBuilder) WithBlockHistory(blocks []Block) backendBuilder {
	if len(blocks) == 0 {
		b.be.blockHistory = defaultBlockHistory()
	} else {
		b.be.blockHistory = blocks
	}
	return b
}

// WithPool sets the transaction pool for the fake backend. This method is
// compatible with a mocks of the transaction pool, using the TxPool interface
// defined at the end of this file.
//
// By default, the transaction pool is nil, any RPC method that tries to access
// the transaction pool without it being set will cause the fake backend to panic.
func (b backendBuilder) WithPool(pool TxPool) backendBuilder {
	b.be.pool = pool
	return b
}

// WithAccount preloads the state of a given account in the fake backend's state database.
// This allows tests to set up specific account conditions (e.g., balance, nonce, code)
// before executing RPC methods that depend on that state.
//
// By default, the fake backend's state database is empty
func (b backendBuilder) WithAccount(addr common.Address, account AccountState) backendBuilder {
	b.be.state.setAccount(addr, account)
	return b
}

// WithUpgrade sets the network upgrades for the fake backend's rules.
//
// By default, the fake backend uses the Brio upgrades defined in the opera package.
func (b backendBuilder) WithUpgrade(blockHeight idx.Block, upgrades opera.Upgrades) backendBuilder {
	if b.be.upgrades == nil {
		b.be.upgrades = make(map[idx.Block]opera.Upgrades)
	}
	b.be.upgrades[blockHeight] = upgrades
	return b
}

// WithEvmChainConfig sets the EVM chain config the backend reports for every
// block height, overriding the one it would derive from the network upgrades. It
// is meant for replaying a chain whose fork schedule Sonic's transient chain
// config cannot express.
//
// By default the backend derives the chain config per height from the configured
// upgrades.
func (b backendBuilder) WithEvmChainConfig(cfg *params.ChainConfig) backendBuilder {
	b.be.evmChainCfg = cfg
	return b
}

// WithStateDB replaces the backend's state database. It is meant for serving RPC
// requests from a state that was produced elsewhere, for instance by replaying a
// chain. The caller keeps ownership of the state's lifetime.
//
// By default the backend uses a fresh, empty Carmen-backed state.
func (b backendBuilder) WithStateDB(db state.StateDB) backendBuilder {
	b.be.state = &testState{StateDB: db}
	return b
}

// WithStateProvider makes the backend resolve the world state of a block through
// the given function, instead of answering every request from a single head
// state. It is meant for serving historic-state requests from an archive, for
// instance the one a chain replay left behind. The function is called with the
// number of the block the request resolved to, and the state it returns is
// released by the caller of the RPC method.
//
// By default the backend has no state provider and every request is served from
// the state set with WithStateDB.
func (b backendBuilder) WithStateProvider(provider func(blockNumber uint64) (state.StateDB, error)) backendBuilder {
	b.be.stateAt = provider
	return b
}

// WithEthereumVmSemantics makes every message the RPC layer re-executes --
// eth_call, eth_estimateGas, eth_createAccessList and the tracers -- run under
// the Ethereum reference VM semantics instead of Sonic's (see EthereumVmConfig).
//
// It is meant for serving a chain that Sonic did not produce, whose blocks were
// executed under these semantics. Otherwise, a call re-executed through the RPC
// would report a different amount of gas than the recorded receipts do.
//
// By default the backend uses opera.GetVmConfig of the rules in effect at the
// executed block's height, Sonic's modifications included.
func (b backendBuilder) WithEthereumVmSemantics() backendBuilder {
	b.be.ethereumVmSemantics = true
	return b
}

func UpgradesFromChainConfigAndHistory(cfg *params.ChainConfig, rawBlocks []*types.Block) (map[idx.Block]opera.Upgrades, error) {
	if cfg == nil {
		return nil, errors.New("chain config is nil")
	}
	if cfg.ChainID == nil {
		return nil, errors.New("chain config chain ID is nil")
	}

	// Rules in effect from the first block on. Height 0 is seeded
	// unconditionally: GetNetworkRules resolves a height by scanning for the
	// greatest entry less than or equal to it, so without an entry at 0 every
	// lookup below the first time-based upgrade finds no rules at all. That in
	// turn makes MaxGasLimit report 0 and every gas estimation fail with
	// "gas required exceeds allowance (0)".
	base := opera.Upgrades{
		Berlin: cfg.BerlinBlock != nil,
		London: cfg.LondonBlock != nil,
		Llr:    false,
		Sonic:  cfg.CancunTime != nil,
	}

	upgrades := map[idx.Block]opera.Upgrades{0: base}

	for _, block := range rawBlocks {
		upgrade := base

		upgraded := false
		if cfg.PragueTime != nil && block.Time() >= *cfg.PragueTime {
			upgrade.Allegro = true
			upgraded = true
		}
		if cfg.OsakaTime != nil && block.Time() >= *cfg.OsakaTime {
			upgrade.Brio = true
			upgraded = true
		}

		if upgraded {
			upgrades[idx.Block(block.NumberU64())] = upgrade
		}
	}

	return upgrades, nil
}

// Build constructs the fakeBackend instance with the configured parameters.
func (b backendBuilder) Build() *fakeBackend {
	if b.be.upgrades == nil {
		b.be.upgrades = make(map[idx.Block]opera.Upgrades)
		b.be.upgrades[0] = opera.GetBrioUpgrades()
	}
	return b.be
}

// defaultBlockHistory returns a default block history with a single block (number 1, hash "0x1").
func defaultBlockHistory() []Block {
	return []Block{
		{
			Number: 1,
			Hash:   common.HexToHash("0x1"),
		},
	}
}

// fakeBackend is a simple implementation of the ethapi.Backend interface,
// with only the methods needed for testing implemented.
//
// This type is not exported as it is meant to be used via the builder constructed
// by NewBackendBuilder.
//
// When using the backend in new tests, if a method is called which is not yet
// implemented, the test will panic. ethapi.Backend methods are to be implemented
// on demand as the tests require more of them.
type fakeBackend struct {
	ethapi.Backend

	chainID      uint64
	evmChainCfg  *params.ChainConfig
	state        *testState
	stateAt      func(blockNumber uint64) (state.StateDB, error)
	pool         TxPool
	txFeed       notify.Feed
	blockHistory []Block
	upgrades     map[idx.Block]opera.Upgrades

	// ethereumVmSemantics runs the messages the RPC layer re-executes under the
	// Ethereum reference VM semantics; see WithEthereumVmSemantics.
	ethereumVmSemantics bool
}

// GetSigner is a helper method outside of the ethapi.Backend interface,
// to facilitate the use of the correct signer in tests.
func (b *fakeBackend) GetSigner() types.Signer {
	return types.LatestSignerForChainID(b.ChainID())
}

func (b *fakeBackend) ChainID() *big.Int {
	return big.NewInt(int64(b.chainID))
}

func (b *fakeBackend) CurrentBlock() *evmcore.EvmBlock {
	lastblock := b.blockHistory[len(b.blockHistory)-1]
	return &evmcore.EvmBlock{EvmHeader: *b.toEvmHeader(lastblock)}
}

// Progress reports the backend as a fully synced node: the head of the fake
// backend's block history is by definition the head of the chain. The reported
// block time is the current wall-clock time so that eth_syncing reports false
// regardless of the (possibly ancient) timestamps of the served blocks.
func (b *fakeBackend) Progress() ethapi.PeerProgress {
	head := b.blockHistory[len(b.blockHistory)-1]
	return ethapi.PeerProgress{
		CurrentBlock:     idx.Block(head.Number),
		CurrentBlockHash: hash.Event(head.Hash),
		CurrentBlockTime: inter.Timestamp(time.Now().UnixNano()),
		HighestBlock:     idx.Block(head.Number),
	}
}

// GetUpgradeHeights returns the backend's upgrade history in ascending height
// order, as the production backend serves it from its store.
func (b *fakeBackend) GetUpgradeHeights() []opera.UpgradeHeight {
	heights := make([]opera.UpgradeHeight, 0, len(b.upgrades))
	for height, upgrades := range b.upgrades {
		heights = append(heights, opera.MakeUpgradeHeight(upgrades, height))
	}
	slices.SortFunc(heights, func(a, b opera.UpgradeHeight) int {
		return cmp.Compare(a.Height, b.Height)
	})
	return heights
}

// GetGenesisID returns a fixed fake genesis ID. It only seeds derived
// identifiers such as eth_config's forkId, which no test compares by value.
func (b *fakeBackend) GetGenesisID() common.Hash {
	return common.HexToHash("0xfa4e9e5510")
}

// toEvmHeader converts a block of the fake backend's history into the header the
// RPC layer serves, using the network rules in effect at the block's height.
func (b *fakeBackend) toEvmHeader(block Block) *evmcore.EvmHeader {
	upgrades, ok := UpgradesAt(b.upgrades, idx.Block(block.Number))
	if !ok {
		// No upgrade history configured: assume the latest upgrades, which is
		// what a Sonic network the fake backend stands in for would run.
		upgrades = opera.GetBrioUpgrades()
	}
	return ToEvmHeader(block, opera.FakeNetRules(upgrades))
}

func (b *fakeBackend) GetEVM(
	ctx context.Context,
	state vm.StateDB,
	header *evmcore.EvmHeader,
	vmConfig *vm.Config,
	blockContext *vm.BlockContext,
) (*vm.EVM, func() error, error) {
	if blockContext == nil {
		blkctx := ethapi.GetBlockContext(ctx, b, header)
		blockContext = &blkctx
	}
	blockContext = b.withPostMergeRandao(header, blockContext)
	chainConfig := b.ChainConfig(idx.Block(blockContext.BlockNumber.Uint64()))
	if vmConfig == nil {
		defaultCfg := vm.Config{}
		vmConfig = &defaultCfg
	}
	if b.ethereumVmSemantics {
		// Keep the caller's per-call options (tracer, base fee handling), but
		// replace Sonic's semantics with Ethereum's.
		cfg := EthereumVmConfig()
		cfg.Tracer = vmConfig.Tracer
		cfg.NoBaseFee = vmConfig.NoBaseFee
		cfg.EnablePreimageRecording = vmConfig.EnablePreimageRecording
		vmConfig = &cfg
	}
	return vm.NewEVM(*blockContext, state, chainConfig, *vmConfig), func() error { return nil }, nil
}

// withPostMergeRandao returns the block context with the prevRandao of a
// recorded post-merge block set, even if it is zero. The RPC layer takes a zero
// prevRandao for a pre-merge block, which would disable Shanghai and all later
// forks. Blocks without a recorded difficulty, as all Sonic blocks, are not
// affected. Blocks simulated on top of the head follow the head.
func (b *fakeBackend) withPostMergeRandao(header *evmcore.EvmHeader, blockContext *vm.BlockContext) *vm.BlockContext {
	if header == nil || blockContext.Random != nil || len(b.blockHistory) == 0 {
		return blockContext
	}
	block := &b.blockHistory[len(b.blockHistory)-1]
	if number := header.Number.Uint64(); number < block.Number {
		block = nil
		for i := range b.blockHistory {
			if b.blockHistory[i].Number == number {
				block = &b.blockHistory[i]
				break
			}
		}
	}
	if block == nil || block.Difficulty == nil || block.Difficulty.Sign() != 0 {
		return blockContext
	}
	res := *blockContext
	random := header.PrevRandao
	res.Random = &random
	res.Difficulty = new(big.Int)
	return &res
}

func (b *fakeBackend) HeaderByNumber(ctx context.Context, number rpc.BlockNumber) (*evmcore.EvmHeader, error) {

	block, err := b.blockByNumber(number)
	if block == nil || err != nil {
		return nil, err
	}
	return b.toEvmHeader(*block), nil
}

func (b *fakeBackend) HeaderByHash(ctx context.Context, hash common.Hash) (*evmcore.EvmHeader, error) {
	block := b.blockByHash(hash)
	if block == nil {
		return nil, nil
	}
	return b.toEvmHeader(*block), nil
}

func (b *fakeBackend) BlockByNumber(ctx context.Context, number rpc.BlockNumber) (*evmcore.EvmBlock, error) {

	block, err := b.blockByNumber(number)
	if block == nil || err != nil {
		return nil, err
	}
	return b.toEvmBlock(block), nil
}

func (b *fakeBackend) ResolveRpcBlockNumberOrHash(ctx context.Context, blockNrOrHash rpc.BlockNumberOrHash) (idx.Block, error) {
	if blockNrOrHash.BlockHash != nil {
		header, err := b.HeaderByHash(ctx, *blockNrOrHash.BlockHash)
		if err != nil {
			return 0, err
		}
		if header == nil {
			return 0, errors.New("block not found")
		}
		return idx.Block(header.Number.Uint64()), nil
	}
	block, err := b.blockByNumber(*blockNrOrHash.BlockNumber)
	if err != nil {
		return 0, err
	}
	if block == nil {
		return 0, errors.New("block not found")
	}
	return idx.Block(block.Number), nil
}

func (b *fakeBackend) BlockByHash(ctx context.Context, hash common.Hash) (*evmcore.EvmBlock, error) {
	block := b.blockByHash(hash)
	if block == nil {
		return nil, nil
	}
	return b.toEvmBlock(block), nil
}

// toEvmBlock converts a block of the fake backend's history, including its
// transactions, into the representation used by the RPC layer.
func (b *fakeBackend) toEvmBlock(block *Block) *evmcore.EvmBlock {
	return &evmcore.EvmBlock{
		EvmHeader:    *b.toEvmHeader(*block),
		Transactions: getBlockTransactions(block),
	}
}

func (b *fakeBackend) MaxGasLimit() uint64 {
	rules, err := b.GetNetworkRules(context.Background(), 0)
	if err != nil {
		return 0
	}
	return rules.Economy.Gas.MaxEventGas
}

func (b *fakeBackend) MinGasPrice() *big.Int {
	if current := b.CurrentBlock(); current != nil && current.BaseFee != nil {
		return new(big.Int).Set(current.BaseFee)
	}
	return big.NewInt(1)
}

func (b *fakeBackend) SuggestGasTipCap(ctx context.Context, certainty uint64) *big.Int {
	return big.NewInt(0)
}

func (b *fakeBackend) RPCGasCap() uint64 {
	return 50_000_000
}

func (b *fakeBackend) RPCTxFeeCap() float64 {
	return 1.0
}

func (b *fakeBackend) RPCEVMTimeout() time.Duration {
	return 5 * time.Second
}

func (b *fakeBackend) SendTx(ctx context.Context, signedTx *types.Transaction) error {
	if b.pool == nil {
		// This error indicates that the test is trying to send a transaction
		// without having set a transaction pool in the fake backend.
		panic("transaction pool not set in fake backend; use WithPool to set it")
	}
	return b.pool.AddLocal(signedTx)
}

func (b *fakeBackend) GetPoolTransactions() (types.Transactions, error) {
	return types.Transactions{}, nil
}

func (b *fakeBackend) GetPoolTransaction(txHash common.Hash) *types.Transaction {
	return nil
}

func (b *fakeBackend) GetPoolNonce(ctx context.Context, addr common.Address) (uint64, error) {
	return b.state.GetNonce(addr), nil
}

func (b *fakeBackend) Stats() (pending int, queued int) {
	return 0, 0
}

func (b *fakeBackend) TxPoolContent() (map[common.Address]types.Transactions, map[common.Address]types.Transactions) {
	return map[common.Address]types.Transactions{}, map[common.Address]types.Transactions{}
}

func (b *fakeBackend) TxPoolContentFrom(addr common.Address) (types.Transactions, types.Transactions) {
	return types.Transactions{}, types.Transactions{}
}

func (b *fakeBackend) SubscribeNewTxsNotify(ch chan<- evmcore.NewTxsNotify) notify.Subscription {
	return b.txFeed.Subscribe(ch)
}

func (b *fakeBackend) StateAndBlockByNumberOrHash(ctx context.Context, blockNrOrHash rpc.BlockNumberOrHash) (state.StateDB, *evmcore.EvmBlock, error) {

	var (
		block *evmcore.EvmBlock
		err   error
	)
	if blockNrOrHash.BlockNumber != nil {
		block, err = b.BlockByNumber(ctx, *blockNrOrHash.BlockNumber)
		if err != nil {
			return nil, nil, err
		}
	} else if blockNrOrHash.BlockHash != nil {
		block, err = b.BlockByHash(ctx, *blockNrOrHash.BlockHash)
		if err != nil {
			return nil, nil, err
		}
	} else {
		return nil, nil, errors.New("invalid block number or hash")
	}

	if block == nil {
		return nil, nil, errors.New("header not found")
	}
	if block.Number == nil {
		return nil, nil, errors.New("block number is nil")
	}

	// A state provider serves the state of the resolved block itself, which is
	// what a historic-state request asks for.
	if b.stateAt != nil {
		stateDb, err := b.stateAt(block.Number.Uint64())
		if err != nil {
			return nil, nil, err
		}
		return stateDb, block, nil
	}

	return b.state.Copy(), block, nil
}

// GetNetworkRules returns the network rules applicable at a given block height.
func (b *fakeBackend) GetNetworkRules(ctx context.Context, blockHeight idx.Block) (*opera.Rules, error) {
	upgrades, ok := UpgradesAt(b.upgrades, blockHeight)
	if !ok {
		return nil, errors.New("no network rules found for the given block height")
	}
	rules := opera.FakeNetRules(upgrades)
	return &rules, nil
}

// UpgradesAt returns the upgrades in effect at the given block height: the entry
// with the greatest height less than or equal to it. It reports whether such an
// entry exists.
func UpgradesAt(upgrades map[idx.Block]opera.Upgrades, height idx.Block) (opera.Upgrades, bool) {
	heights := make([]idx.Block, 0, len(upgrades))
	for k := range upgrades {
		heights = append(heights, k)
	}
	sort.Slice(heights, func(i, j int) bool { return heights[i] < heights[j] })

	for i := len(heights) - 1; i >= 0; i-- {
		if heights[i] <= height {
			return upgrades[heights[i]], true
		}
	}
	return opera.Upgrades{}, false
}

// ChainConfig returns the chain configuration applicable at a given block height,
// based on the defined network upgrades.
func (b *fakeBackend) ChainConfig(blockHeight idx.Block) *params.ChainConfig {
	if b.evmChainCfg != nil {
		return b.evmChainCfg
	}

	heights := make([]opera.UpgradeHeight, 0, len(b.upgrades))
	for height, upgrades := range b.upgrades {

		heights = append(heights, opera.MakeUpgradeHeight(upgrades, height))
	}
	return opera.CreateTransientEvmChainConfig(b.chainID, heights, blockHeight)
}

// UnprotectedAllowed returns false — only EIP-155 protected transactions allowed.
func (b *fakeBackend) UnprotectedAllowed() bool {
	return false
}

// GetBundleExecutionInfo returns nil — not used in fake backend tests.
func (b *fakeBackend) GetBundleExecutionInfo(_ common.Hash) *bundle.ExecutionInfo {
	panic("not implemented")
}

// GetTransaction looks up a transaction by its hash in the fake backend's block history,
// returning the transaction, the block number it was included in, and its index within that block.
//
// If the transaction is not found in any block, it returns an error.
func (b *fakeBackend) GetTransaction(ctx context.Context, hash common.Hash) (*types.Transaction, uint64, uint64, error) {
	for _, block := range b.blockHistory {
		for _, tx := range block.Transactions {
			if tx.tx.Hash() == hash {
				return tx.tx, block.Number, tx.txIndex, nil
			}
		}
	}
	return nil, 0, 0, nil
}

// GetReceiptsByNumber looks up a block by its number in the fake backend's block history,
// and returns the receipts of all transactions included in that block.
//
// If the block is not found, it returns no receipts and no error.
func (b *fakeBackend) GetReceiptsByNumber(ctx context.Context, number rpc.BlockNumber) (types.Receipts, error) {
	block, err := b.blockByNumber(number)
	if block == nil || err != nil {
		return nil, err
	}

	ordered := orderTransactionsByIndex(block.Transactions)
	receipts := make(types.Receipts, 0, len(ordered))
	for _, tx := range ordered {
		receipts = append(receipts, tx.receipt)
	}
	return receipts, nil
}

// FetchReceiptsForBlock returns receipts for the given block.
func (b *fakeBackend) FetchReceiptsForBlock(block *evmcore.EvmBlock) types.Receipts {
	if block == nil {
		return nil
	}
	for _, blk := range b.blockHistory {
		if blk.Number == block.Number.Uint64() {
			ordered := orderTransactionsByIndex(blk.Transactions)
			receipts := make(types.Receipts, 0, len(ordered))
			for _, tx := range ordered {
				if tx.receipt != nil {
					receipts = append(receipts, tx.receipt)
				}
			}
			return receipts
		}
	}
	return nil
}

func orderTransactionsByIndex(txs map[common.Hash]*Transaction) []*Transaction {
	ordered := make([]*Transaction, 0, len(txs))
	for _, tx := range txs {
		ordered = append(ordered, tx)
	}
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].txIndex < ordered[j].txIndex
	})
	return ordered
}

// blockByNumber is a helper function that looks up a block by its number in the
// fake backend's block history. An unknown block is reported as a nil block
// without an error, matching the ethapi.Backend contract: the RPC layer turns
// that into a null result, whereas an error would surface as a JSON-RPC error.
func (b *fakeBackend) blockByNumber(rpcNumber rpc.BlockNumber) (*Block, error) {
	if len(b.blockHistory) == 0 {
		return nil, nil
	}
	switch rpcNumber {
	case rpc.LatestBlockNumber, rpc.PendingBlockNumber, rpc.FinalizedBlockNumber, rpc.SafeBlockNumber:
		return &b.blockHistory[len(b.blockHistory)-1], nil
	case rpc.EarliestBlockNumber:
		return &b.blockHistory[0], nil
	default:
		n := rpcNumber.Int64()
		for _, block := range b.blockHistory {
			if int64(block.Number) == n {
				return &block, nil
			}
		}
		return nil, nil
	}
}

// blockByHash looks up a block by its hash in the fake backend's block history.
// Returns nil when the hash is unknown; see blockByNumber for why that is not
// an error.
func (b *fakeBackend) blockByHash(hash common.Hash) *Block {
	for _, block := range b.blockHistory {
		if block.Hash == hash {
			return &block
		}
	}
	return nil
}

// getBlockTransactions is a helper function that extracts the transactions from a
// given block in the fake backend's block history, in the order they are included
// in the block. The block holds them in a map keyed by hash, so they have to be
// ordered explicitly: their position in the block is what identifies them in the
// receipts derived for the block.
func getBlockTransactions(block *Block) types.Transactions {
	ordered := orderTransactionsByIndex(block.Transactions)
	txs := make(types.Transactions, 0, len(ordered))
	for _, tx := range ordered {
		txs = append(txs, tx.tx)
	}
	return txs
}

// TxPool is a minimal interface for the transaction pool, only including the methods needed for testing.
type TxPool interface {
	AddLocal(*types.Transaction) error
}

// EthereumVmConfig returns a VM configuration following the Ethereum reference
// semantics: the reference interpreter, without any of Sonic's modifications.
func EthereumVmConfig() vm.Config {
	interpreter := func(evm *vm.EVM) vm.Interpreter { return vm.NewEvmInterpreter(evm) }
	return vm.Config{Interpreter: interpreter, InterpreterForTracing: interpreter}
}
