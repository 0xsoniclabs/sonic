// Copyright 2024 The go-ethereum Authors
// This file is part of the go-ethereum library.
//
// The go-ethereum library is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// The go-ethereum library is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with the go-ethereum library. If not, see <http://www.gnu.org/licenses/>.

package ethapi

// Implements eth_simulateV1, adapted from go-ethereum's
// internal/ethapi/simulate.go to work with sonic's Backend interface and types.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"time"

	"github.com/0xsoniclabs/sonic/evmcore"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/subsidies"
	"github.com/0xsoniclabs/sonic/gossip/evmstore"
	interState "github.com/0xsoniclabs/sonic/inter/state"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/log"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/ethereum/go-ethereum/trie"
	"github.com/holiman/uint256"

	"github.com/0xsoniclabs/sonic/inter"
)

const (
	// maxSimulateBlocks is the maximum number of blocks that can be simulated
	// in a single request.
	maxSimulateBlocks = 256

	// maxSimulateCallsPerBlock is the maximum number of calls in one simulated block.
	maxSimulateCallsPerBlock = 5000

	// maxSimulateTotalCalls is the maximum number of calls across all blocks of a request.
	maxSimulateTotalCalls = 10000

	// timestampIncrement is the default increment between block timestamps.
	timestampIncrement = 12

	// maxSimTimestamp is the largest block timestamp, in seconds, that a
	// simulated block may have. Header times are kept in nanoseconds, and
	// larger values would not fit into an int64 nanosecond timestamp.
	maxSimTimestamp = math.MaxInt64 / uint64(time.Second)
)

// simBlockOverrides contains block header fields that can be overridden per
// simulated block.
type simBlockOverrides struct {
	Number        *hexutil.Big       `json:"number"`
	Time          *hexutil.Uint64    `json:"time"`
	GasLimit      *hexutil.Uint64    `json:"gasLimit"`
	FeeRecipient  *common.Address    `json:"feeRecipient"`
	PrevRandao    *common.Hash       `json:"prevRandao"`
	BaseFeePerGas *hexutil.Big       `json:"baseFeePerGas"`
	Withdrawals   *types.Withdrawals `json:"withdrawals"`
}

// applyTo creates a new EvmHeader based on a given header and applies the
// overrides. Fields not provided in the overrides remain from the original header.
func (o *simBlockOverrides) applyTo(header *evmcore.EvmHeader) *evmcore.EvmHeader {
	h := *header // copy
	if o == nil {
		return &h
	}
	if o.Number != nil {
		h.Number = new(big.Int).Set(o.Number.ToInt())
	}
	if o.Time != nil {
		h.Time = inter.FromUnix(int64(*o.Time))
	}
	if o.GasLimit != nil {
		h.GasLimit = uint64(*o.GasLimit)
	}
	if o.FeeRecipient != nil {
		h.Coinbase = *o.FeeRecipient
	}
	if o.PrevRandao != nil {
		h.PrevRandao = *o.PrevRandao
	}
	if o.BaseFeePerGas != nil {
		h.BaseFee = o.BaseFeePerGas.ToInt()
	}
	return &h
}

// simBlock is a batch of calls to be simulated sequentially.
type simBlock struct {
	BlockOverrides *simBlockOverrides `json:"blockOverrides"`
	StateOverrides *StateOverride     `json:"stateOverrides"`
	Calls          []TransactionArgs  `json:"calls"`
}

// UnmarshalJSON rejects unknown names of block and state overrides, which would
// otherwise be ignored and yield a result for a different block or state.
func (b *simBlock) UnmarshalJSON(input []byte) error {
	// The type is named to keep the errors of encoding/json readable.
	type rawSimBlock struct {
		BlockOverrides json.RawMessage   `json:"blockOverrides"`
		StateOverrides json.RawMessage   `json:"stateOverrides"`
		Calls          []TransactionArgs `json:"calls"`
	}
	var raw rawSimBlock
	if err := json.Unmarshal(input, &raw); err != nil {
		return err
	}
	res := simBlock{Calls: raw.Calls}
	if err := unmarshalKnownFields(raw.BlockOverrides, &res.BlockOverrides); err != nil {
		return fmt.Errorf("invalid blockOverrides: %w", err)
	}
	if err := unmarshalKnownFields(raw.StateOverrides, &res.StateOverrides); err != nil {
		return fmt.Errorf("invalid stateOverrides: %w", err)
	}
	*b = res
	return nil
}

// unmarshalKnownFields decodes the input, if there is any, and fails for fields
// that the target does not define.
func unmarshalKnownFields(input json.RawMessage, target any) error {
	if len(input) == 0 {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

// callError is the error returned by a single simulated call.
type callError struct {
	Message string `json:"message"`
	Code    int    `json:"code"`
	Data    string `json:"data,omitempty"`
}

// simCallResult is the result of a single simulated call.
type simCallResult struct {
	ReturnValue hexutil.Bytes  `json:"returnData"`
	Logs        []*types.Log   `json:"logs"`
	GasUsed     hexutil.Uint64 `json:"gasUsed"`
	Status      hexutil.Uint64 `json:"status"`
	Error       *callError     `json:"error,omitempty"`
}

func (r *simCallResult) MarshalJSON() ([]byte, error) {
	type alias simCallResult
	// Ensure logs serialize as [] instead of null when empty.
	if r.Logs == nil {
		r.Logs = []*types.Log{}
	}
	return json.Marshal((*alias)(r))
}

// simBlockResult is the result of a simulated block.
type simBlockResult struct {
	block    *evmcore.EvmBlock
	calls    []simCallResult
	chainId  *big.Int
	fullTx   bool
	senders  map[common.Hash]common.Address
	receipts []*types.Receipt
}

func (r *simBlockResult) MarshalJSON() ([]byte, error) {
	blockJson, err := RPCMarshalBlock(r.block, r.receipts, true, r.fullTx, r.chainId)
	if err != nil {
		return nil, err
	}

	// Fix up the "from" field for full transaction objects.
	if r.fullTx && blockJson.Txs != nil {
		for _, txRaw := range blockJson.Txs {
			if tx, ok := txRaw.(*RPCTransaction); ok {
				if sender, found := r.senders[tx.Hash]; found {
					tx.From = sender
				}
			}
		}
	}

	// Marshal the block to a map to inject the "calls" field.
	blockBytes, err := json.Marshal(blockJson)
	if err != nil {
		return nil, err
	}
	var blockMap map[string]json.RawMessage
	if err := json.Unmarshal(blockBytes, &blockMap); err != nil {
		return nil, err
	}

	// Ensure calls marshal as [] when empty.
	calls := r.calls
	if calls == nil {
		calls = []simCallResult{}
	}
	callsBytes, err := json.Marshal(calls)
	if err != nil {
		return nil, err
	}
	blockMap["calls"] = callsBytes

	return json.Marshal(blockMap)
}

// simOpts are the inputs to eth_simulateV1.
type simOpts struct {
	BlockStateCalls        []simBlock `json:"blockStateCalls"`
	TraceTransfers         bool       `json:"traceTransfers"`
	Validation             bool       `json:"validation"`
	ReturnFullTransactions bool       `json:"returnFullTransactions"`
}

// simDummyChain implements evmcore.DummyChain so the EVM's BLOCKHASH opcode
// can look up headers from the real chain or from already-simulated blocks.
type simDummyChain struct {
	ctx              context.Context
	backend          Backend
	base             *evmcore.EvmHeader
	processedHeaders []*evmcore.EvmHeader // previously simulated headers in this request
}

// Header returns the header for a given hash and number, checking simulated headers first
func (c *simDummyChain) Header(hash common.Hash, number uint64) *evmcore.EvmHeader {
	// Check the base (real) block.
	if c.base.Number.Uint64() == number && c.base.Hash == hash {
		return c.base
	}
	// Check already-assembled simulated headers.
	for _, h := range c.processedHeaders {
		if h != nil && h.Number.Uint64() == number && h.Hash == hash {
			return h
		}
	}
	// Fall back to the real chain.
	header, err := c.backend.HeaderByNumber(c.ctx, rpc.BlockNumber(number))
	if err != nil || header == nil || header.Hash != hash {
		return nil
	}
	return header
}

// simulator is a stateful object that simulates a series of blocks.
// It is NOT safe for concurrent use.
type simulator struct {
	b              Backend
	state          interState.StateDB
	base           *evmcore.EvmHeader
	chainConfig    *params.ChainConfig
	rules          executionRules
	gp             *core.GasPool
	traceTransfers bool
	validate       bool
	fullTx         bool
}

// execute runs the simulation over all provided blocks and returns the results.
func (sim *simulator) execute(ctx context.Context, blocks []simBlock) ([]*simBlockResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var (
		cancel  context.CancelFunc
		timeout = sim.b.RPCEVMTimeout()
	)
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	} else {
		ctx, cancel = context.WithCancel(ctx)
	}
	defer cancel()

	var err error
	blocks, err = sim.sanitizeChain(blocks)
	if err != nil {
		return nil, err
	}
	headers, err := sim.makeHeaders(blocks)
	if err != nil {
		return nil, err
	}

	var (
		results = make([]*simBlockResult, len(blocks))
		parent  = sim.base
	)
	for bi, block := range blocks {
		evmBlock, callResults, senders, receipts, err := sim.processBlock(ctx, &block, headers[bi], parent, headers[:bi], timeout)
		if err != nil {
			return nil, err
		}
		// Update the header slot with the assembled block's header (including hash).
		headers[bi] = evmBlock.Header()
		results[bi] = &simBlockResult{
			block:    evmBlock,
			calls:    callResults,
			chainId:  sim.chainConfig.ChainID,
			fullTx:   sim.fullTx,
			senders:  senders,
			receipts: receipts,
		}
		parent = evmBlock.Header()
	}
	return results, nil
}

// processBlock simulates a single block and returns the assembled EvmBlock,
// per-call results, and a map of tx-hash to sender for full-transaction output.
func (sim *simulator) processBlock(
	ctx context.Context,
	block *simBlock,
	header *evmcore.EvmHeader,
	parent *evmcore.EvmHeader,
	prevHeaders []*evmcore.EvmHeader,
	timeout time.Duration,
) (*evmcore.EvmBlock, []simCallResult, map[common.Hash]common.Address, []*types.Receipt, error) {

	if parent == nil {
		return nil, nil, nil, nil, errors.New("parent header is nil")
	}

	// Resolve base fee.
	header.ParentHash = parent.Hash
	if header.BaseFee == nil {
		if sim.validate && parent.BaseFee != nil {
			header.BaseFee = new(big.Int).Set(parent.BaseFee)
		} else {
			header.BaseFee = big.NewInt(0)
		}
	}

	// Build block context.
	chain := &simDummyChain{ctx: ctx, backend: sim.b, base: sim.base, processedHeaders: prevHeaders}
	blockContext := evmcore.NewEVMBlockContext(header, chain, nil)

	precompiles := sim.activePrecompiles(sim.base)
	statePrecompiles := maps.Clone(sim.rules.vmConfig.StatePrecompiles)

	if err := sim.applyStateOverrides(block.StateOverrides, precompiles, statePrecompiles, sim.state); err != nil {
		return nil, nil, nil, nil, err
	}

	var (
		gasUsed     uint64
		txes        = make([]*types.Transaction, len(block.Calls))
		callResults = make([]simCallResult, len(block.Calls))
		senders     = make(map[common.Hash]common.Address)
		receipts    = make([]*types.Receipt, len(block.Calls))
		vmConfig    = sim.rules.vmConfig
	)
	vmConfig.StatePrecompiles = statePrecompiles

	tracer := newSimTracer(sim.traceTransfers, blockContext.BlockNumber.Uint64(), blockContext.Time,
		common.Hash{}, common.Hash{}, 0)
	if hooks := tracer.Hooks(); hooks != nil {
		vmConfig.Tracer = hooks
	}
	activeState := evmstore.WrapStateDbWithLogger(sim.state, tracer.Hooks())

	freezeChecker := sim.rules.freezeChecker(sim.state)
	evm := vm.NewEVM(blockContext, activeState, sim.chainConfig, vmConfig)
	defer evm.Release()
	if precompiles != nil {
		evm.SetPrecompiles(precompiles)
	}

	// EIP-2935: store parent block hash in history contract.
	if sim.chainConfig.IsPrague(header.Number, uint64(header.Time.Unix())) {
		evmcore.ProcessParentBlockHash(header.ParentHash, evm, activeState)
	}

	for i, call := range block.Calls {
		if err := ctx.Err(); err != nil {
			return nil, nil, nil, nil, err
		}

		if err := sim.sanitizeCall(&call, activeState, header, &gasUsed); err != nil {
			return nil, nil, nil, nil, err
		}

		tx, err := call.ToTransaction()
		if err != nil {
			return nil, nil, nil, nil, err
		}
		txHash := tx.Hash()
		txes[i] = tx
		senders[txHash] = call.from()

		// Block processing runs a sponsorship request that a subsidy covers
		// without the base-fee check, so validation does the same; one that no
		// subsidy covers is refused by the base-fee check, as the processor
		// leaves it out of the block.
		evm.Config.NoBaseFee = !sim.validate
		if sim.validate {
			// The registry query runs with the call's tracer, and the logs it
			// emits are discarded, so it must not advance the log index.
			logCount := tracer.count
			covered, err := sim.isCoveredBySubsidy(gasPoolVM{evm, sim.gp}, activeState, tx, call.from(), header.BaseFee)
			tracer.count = logCount
			if err != nil {
				return nil, nil, nil, nil, simTxValidationError(err)
			}
			evm.Config.NoBaseFee = covered
		}

		tracer.reset(txHash, uint(i))
		activeState.SetTxContext(txHash, i, uint32(i+1))

		msg, err := call.toMessage(sim.gp.Available(false, 0), header.BaseFee, log.Root())
		if err != nil {
			return nil, nil, nil, nil, simTxValidationError(err)
		}
		msg.SkipEOACheck().SkipGasLimitCapCheck()
		if !sim.validate {
			msg.SkipNonceCheck()
		}

		result, applyErr := applySimMessage(ctx, evm, msg, timeout, sim.gp, freezeChecker)
		if applyErr != nil {
			return nil, nil, nil, nil, simTxValidationError(applyErr)
		}
		activeState.EndTransaction()
		gasUsed += result.UsedGas

		// Build the per-call result.
		// Use result.ReturnData directly so that revert payloads are included
		callRes := simCallResult{
			ReturnValue: result.ReturnData,
			GasUsed:     hexutil.Uint64(result.UsedGas),
		}
		callRes.Logs = tracer.Logs()

		if result.Failed() {
			callRes.Status = hexutil.Uint64(types.ReceiptStatusFailed)
			if errors.Is(result.Err, vm.ErrExecutionReverted) {
				revertErr := newRevertError(result)
				callRes.Error = &callError{
					Message: revertErr.Error(),
					Code:    errCodeReverted,
					Data:    revertErr.ErrorData().(string),
				}
			} else {
				callRes.Error = &callError{Message: result.Err.Error(), Code: errCodeVMError}
			}
		} else {
			callRes.Status = hexutil.Uint64(types.ReceiptStatusSuccessful)
		}
		callResults[i] = callRes

		receipt := &types.Receipt{
			Status: uint64(callRes.Status),
			Logs:   callRes.Logs,
		}
		receipt.Bloom = types.CreateBloom(receipt)
		receipts[i] = receipt
	}

	header.GasUsed = gasUsed
	header.Root = activeState.GetStateHash()

	if len(txes) == 0 {
		header.TxHash = types.EmptyRootHash
	} else {
		header.TxHash = types.DeriveSha(types.Transactions(txes), trie.NewStackTrie(nil))
	}
	evmBlock := evmcore.NewEvmBlock(header, txes)
	ethHdr := evmBlock.EthHeader()
	blockHash := ethHdr.Hash()
	evmBlock.Hash = blockHash

	// Repair all log entries with the now-known block hash.
	repairSimLogs(callResults, evmBlock)

	return evmBlock, callResults, senders, receipts, nil
}

// isCoveredBySubsidy reports whether tx, sent by from, is a sponsorship request
// that a gas subsidy covers on the given state, as block processing decides it.
//
// A simulated call is unsigned, and an unsigned transaction is an internal one
// to the subsidies code, never a sponsorship request. The call is therefore
// judged as the transaction its sender would sign: a copy with a placeholder
// signature, whose sender is from. The registry query reads the sender, target,
// value, nonce, data and gas, never the signature. No one can sign for the zero
// address, so a call from it stays internal, as the driver's transactions are.
//
// The registry is queried in a snapshot that is reverted, so the query leaves
// nothing behind in the state the call then runs on.
func (sim *simulator) isCoveredBySubsidy(
	evm subsidies.VirtualMachine,
	state interState.StateDB,
	tx *types.Transaction,
	from common.Address,
	baseFee *big.Int,
) (bool, error) {
	if !sim.rules.upgrades.GasSubsidies || from == (common.Address{}) {
		return false, nil
	}
	signer := types.LatestSignerForChainID(sim.chainConfig.ChainID)
	placeholder := make([]byte, crypto.SignatureLength)
	placeholder[31], placeholder[63] = 1, 1 // r = 1, s = 1
	request, err := tx.WithSignature(signer, placeholder)
	if err != nil {
		return false, fmt.Errorf("failed to judge call as a sponsorship request: %w", err)
	}
	if !subsidies.IsSponsorshipRequest(request) {
		return false, nil
	}
	snapshot := state.Snapshot()
	sponsorship, err := subsidies.IsCovered(sim.rules.upgrades, evm, simSenderSigner{Signer: signer, from: from}, request, baseFee)
	state.RevertToSnapshot(snapshot)
	if err != nil {
		return false, fmt.Errorf("failed to query subsidies registry: %w", err)
	}
	return sponsorship.IsSponsored(), nil
}

// gasPoolVM runs each registry query on the request's gas pool. A state
// override of the registry can give the query any gas limit, and the EVM
// timeout does not stop a loop inside a contract, so the pool bounds the query
// as it bounds the simulated calls.
type gasPoolVM struct {
	subsidies.VirtualMachine
	gp *core.GasPool
}

func (v gasPoolVM) Call(
	from, to common.Address,
	input []byte,
	gas vm.GasBudget,
	value *uint256.Int,
) ([]byte, vm.GasBudget, error) {
	gas.ExecutionGas = min(gas.ExecutionGas, v.gp.Available(false, 0))
	result, left, err := v.VirtualMachine.Call(from, to, input, gas, value)
	used := gas.ExecutionGas - min(left.ExecutionGas, gas.ExecutionGas)
	// Cannot fail, as the query used at most the gas that was available.
	_ = v.gp.CheckGasLegacy(used)
	return result, left, err
}

// simSenderSigner gives the sender of a simulated call, which is unsigned, to
// code that derives a transaction's sender through a types.Signer.
type simSenderSigner struct {
	types.Signer
	from common.Address
}

func (s simSenderSigner) Sender(*types.Transaction) (common.Address, error) {
	return s.from, nil
}

func (s simSenderSigner) Equal(other types.Signer) bool {
	o, ok := other.(simSenderSigner)
	return ok && o.from == s.from
}

// repairSimLogs updates the BlockHash, BlockNumber, and BlockTimestamp
// fields in collected logs. These fields are not known until the block
// is assembled.
func repairSimLogs(calls []simCallResult, evmBlock *evmcore.EvmBlock) {
	blockHash := evmBlock.Hash
	for i := range calls {
		for j := range calls[i].Logs {
			calls[i].Logs[j].BlockHash = blockHash
			calls[i].Logs[j].BlockNumber = evmBlock.NumberU64()
			calls[i].Logs[j].BlockTimestamp = uint64(evmBlock.Time.Unix())
		}
	}
}

// applySimMessage executes a message on the EVM, cancelling on context
// expiry, and wraps timeout errors appropriately.
func applySimMessage(ctx context.Context, evm *vm.EVM, msg *core.Message, timeout time.Duration, gp *core.GasPool, freezeChecker freeze.Checker) (*core.ExecutionResult, error) {
	go func() {
		<-ctx.Done()
		evm.Cancel()
	}()
	result, err := freeze.ApplyMessage(evm, msg, gp, freezeChecker)
	if evm.Cancelled() {
		return nil, fmt.Errorf("execution aborted (timeout = %v)", timeout)
	}
	if err != nil {
		return result, fmt.Errorf("err: %w (supplied gas %d)", err, msg.GasLimit)
	}
	return result, nil
}

// applyStateOverrides applies account overrides to the state before a block's transactions run
func (sim *simulator) applyStateOverrides(
	overrides *StateOverride,
	precompiles vm.PrecompiledContracts,
	statePrecompiles map[common.Address]vm.PrecompiledStateContract,
	state interState.StateDB,
) error {
	if overrides == nil {
		return nil
	}
	for addr, account := range *overrides {
		// If this address is a precompile, remove it (the account override takes
		// precedence and the code/state can be replaced below).
		delete(precompiles, addr)
		delete(statePrecompiles, addr)

		if account.Nonce != nil {
			state.SetNonce(addr, uint64(*account.Nonce), tracing.NonceChangeUnspecified)
		}
		if account.Code != nil {
			state.SetCode(addr, *account.Code, tracing.CodeChangeUnspecified)
		}
		if account.Balance != nil && *account.Balance != nil {
			state.SetBalance(addr, (*uint256.Int)(*account.Balance))
		}
		if account.State != nil && account.StateDiff != nil {
			return fmt.Errorf("account %s has both 'state' and 'stateDiff'", addr.Hex())
		}
		if account.State != nil {
			state.SetStorage(addr, *account.State)
		}
		if account.StateDiff != nil {
			for key, value := range *account.StateDiff {
				state.SetState(addr, key, value)
			}
		}
	}
	// Calls must see the overrides as committed state of a preceding transaction.
	state.EndTransaction()
	return nil
}

// sanitizeCall fills in defaults for a single simulated call.
func (sim *simulator) sanitizeCall(call *TransactionArgs, state interState.StateDB, header *evmcore.EvmHeader, gasUsed *uint64) error {
	// Ensure the call has the correct chain ID set.
	if call.ChainID == nil {
		call.ChainID = (*hexutil.Big)(new(big.Int).Set(sim.chainConfig.ChainID))
	} else if have, want := call.ChainID.ToInt(), sim.chainConfig.ChainID; have.Cmp(want) != 0 {
		return fmt.Errorf("chainId does not match node's (have=%v, want=%v)", have, want)
	}

	// Default nonce to the sender's current nonce in state.
	if call.Nonce == nil {
		nonce := state.GetNonce(call.from())
		call.Nonce = (*hexutil.Uint64)(&nonce)
	}
	// Default gas to the remaining block gas. Compare against the remaining
	// gas, not the sum of used and requested gas, so large values cannot wrap.
	remaining := header.GasLimit - min(*gasUsed, header.GasLimit)
	if call.Gas == nil {
		call.Gas = (*hexutil.Uint64)(&remaining)
	}
	if uint64(*call.Gas) > remaining {
		return simBlockGasLimitReachedError(
			fmt.Sprintf("block gas limit reached: remaining: %d, required: %d", remaining, uint64(*call.Gas)),
		)
	}
	// Reject blob and setcode transaction types without a recipient. They
	// cannot be represented as a transaction, so reject them up front with the
	// same errors that message execution would return for them.
	if call.To == nil {
		if call.BlobHashes != nil || call.BlobFeeCap != nil {
			return core.ErrBlobTxCreate
		}
		if call.AuthorizationList != nil {
			return core.ErrSetCodeTxCreate
		}
	}
	// Set price-related defaults (no-backend equivalent of setDefaults).
	if err := sim.setCallPriceDefaults(call, header.BaseFee); err != nil {
		return err
	}
	return nil
}

// setCallPriceDefaults fills in gas-price fields based on the simulated base fee.
func (sim *simulator) setCallPriceDefaults(call *TransactionArgs, baseFee *big.Int) error {
	if call.GasPrice != nil && (call.MaxFeePerGas != nil || call.MaxPriorityFeePerGas != nil) {
		return errors.New("both gasPrice and (maxFeePerGas or maxPriorityFeePerGas) specified")
	}
	if call.Value == nil {
		call.Value = new(hexutil.Big)
	}
	if baseFee != nil && call.GasPrice == nil {
		// EIP-1559 style: default to zero fees so calls succeed without funds.
		if call.MaxFeePerGas == nil {
			call.MaxFeePerGas = (*hexutil.Big)(new(big.Int))
		}
		if call.MaxPriorityFeePerGas == nil {
			call.MaxPriorityFeePerGas = (*hexutil.Big)(new(big.Int))
		}
	} else if call.GasPrice == nil {
		call.GasPrice = (*hexutil.Big)(new(big.Int))
	}
	return nil
}

// activePrecompiles returns the precompiled contracts active at the base block.
func (sim *simulator) activePrecompiles(base *evmcore.EvmHeader) vm.PrecompiledContracts {
	rules := sim.chainConfig.Rules(base.Number, base.PrevRandao != (common.Hash{}), uint64(base.Time.Unix()))
	return vm.ActivePrecompiledContracts(rules)
}

// sanitizeChain validates and fills gaps in the sequence of simulated blocks.
// Blocks must be in strictly increasing order; gaps are filled with empty blocks.
func (sim *simulator) sanitizeChain(blocks []simBlock) ([]simBlock, error) {
	var (
		res           = make([]simBlock, 0, len(blocks))
		base          = sim.base
		prevNumber    = new(big.Int).Set(base.Number)
		prevTimestamp = uint64(base.Time.Unix())
	)
	for _, block := range blocks {
		if block.BlockOverrides == nil {
			block.BlockOverrides = new(simBlockOverrides)
		}
		if block.BlockOverrides.Number == nil {
			n := new(big.Int).Add(prevNumber, big.NewInt(1))
			block.BlockOverrides.Number = (*hexutil.Big)(n)
		}
		if block.BlockOverrides.Withdrawals == nil {
			block.BlockOverrides.Withdrawals = &types.Withdrawals{}
		}

		diff := new(big.Int).Sub(block.BlockOverrides.Number.ToInt(), prevNumber)
		if diff.Cmp(common.Big0) <= 0 {
			return nil, simInvalidBlockNumberError(
				fmt.Sprintf("block numbers must be in order: %d <= %d",
					block.BlockOverrides.Number.ToInt().Uint64(), prevNumber.Uint64()),
			)
		}
		if total := new(big.Int).Sub(block.BlockOverrides.Number.ToInt(), base.Number); total.Cmp(big.NewInt(maxSimulateBlocks)) > 0 {
			return nil, simClientLimitExceededError("too many blocks")
		}

		// Fill any gap with empty blocks.
		if diff.Cmp(big.NewInt(1)) > 0 {
			gap := new(big.Int).Sub(diff, big.NewInt(1))
			for i := uint64(0); i < gap.Uint64(); i++ {
				n := new(big.Int).Add(prevNumber, big.NewInt(int64(i+1)))
				t, err := nextSimTimestamp(prevTimestamp)
				if err != nil {
					return nil, err
				}
				res = append(res, simBlock{
					BlockOverrides: &simBlockOverrides{
						Number:      (*hexutil.Big)(n),
						Time:        (*hexutil.Uint64)(&t),
						Withdrawals: &types.Withdrawals{},
					},
				})
				prevTimestamp = t
			}
		}

		prevNumber = new(big.Int).Set(block.BlockOverrides.Number.ToInt())
		if block.BlockOverrides.Time == nil {
			t, err := nextSimTimestamp(prevTimestamp)
			if err != nil {
				return nil, err
			}
			block.BlockOverrides.Time = (*hexutil.Uint64)(&t)
			prevTimestamp = t
		} else {
			t := uint64(*block.BlockOverrides.Time)
			if t <= prevTimestamp {
				return nil, simInvalidBlockTimestampError(
					fmt.Sprintf("block timestamps must be in order: %d <= %d", t, prevTimestamp),
				)
			}
			if err := checkSimTimestampUpperBound(t); err != nil {
				return nil, err
			}
			prevTimestamp = t
		}

		res = append(res, block)
	}
	return res, nil
}

// checkSimTimestampUpperBound rejects a block timestamp that cannot be represented in
// a simulated block header. Since every accepted timestamp is at most
// maxSimTimestamp, adding timestampIncrement to it cannot wrap either.
func checkSimTimestampUpperBound(t uint64) error {
	if t > maxSimTimestamp {
		return simInvalidBlockTimestampError(
			fmt.Sprintf("block timestamp too large: %d > %d", t, maxSimTimestamp),
		)
	}
	return nil
}

// nextSimTimestamp returns the default timestamp of the block that follows a
// block with timestamp prev, or an error if it exceeds maxSimTimestamp.
func nextSimTimestamp(prev uint64) (uint64, error) {
	t := prev + timestampIncrement
	if err := checkSimTimestampUpperBound(t); err != nil {
		return 0, err
	}
	return t, nil
}

// makeHeaders creates preliminary EvmHeader objects for each simulated block.
// Some fields (GasUsed, Root, TxHash, Hash) are filled in later, after execution.
func (sim *simulator) makeHeaders(blocks []simBlock) ([]*evmcore.EvmHeader, error) {
	res := make([]*evmcore.EvmHeader, len(blocks))
	prev := sim.base

	for bi, block := range blocks {
		if block.BlockOverrides == nil || block.BlockOverrides.Number == nil {
			return nil, errors.New("empty block number")
		}
		overrides := block.BlockOverrides
		number := overrides.Number.ToInt()
		timestamp := uint64(*overrides.Time)

		// Determine whether to set a withdrawals hash (Shanghai+).
		var withdrawalsHash *common.Hash
		if sim.chainConfig.IsShanghai(number, timestamp) {
			withdrawalsHash = &types.EmptyWithdrawalsHash
		}

		// Template header inheriting fields from the previous block.
		templateHeader := &evmcore.EvmHeader{
			Number:          number,
			Time:            inter.FromUnix(int64(timestamp)),
			Coinbase:        prev.Coinbase,
			GasLimit:        prev.GasLimit,
			BaseFee:         prev.BaseFee,
			PrevRandao:      prev.PrevRandao,
			WithdrawalsHash: withdrawalsHash,
		}
		// Apply user overrides.
		header := overrides.applyTo(templateHeader)
		res[bi] = header
		prev = header
	}
	return res, nil
}
