// Copyright 2014 The go-ethereum Authors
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

package evmcore

import (
	"errors"
	"fmt"
	"math"
	"math/big"

	"github.com/0xsoniclabs/sonic/gossip/blockproc/bundle"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/freeze"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/subsidies"
	"github.com/0xsoniclabs/sonic/gossip/gasprice/gaspricelimits"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/utils"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/log"
	"github.com/ethereum/go-ethereum/params"
)

//go:generate go tool mockgen -source=tx_validation.go -destination=tx_validation_mock.go -package=evmcore

// poolOptions is a set of options to adjust the validation of transactions
// according to the current state of the transaction pool.
type poolOptions struct {
	minTip  *big.Int    // Minimum gas tip to enforce for acceptance into the pool
	locals  *accountSet // Set of local transaction to exempt from eviction rules
	isLocal bool        // Whether the transaction came from a local source
}

// NetworkRules is a set of network rules to validate transactions
// according to the current state of the blockchain.
//
// This structure is derived from the transaction pool chainConfig and
// not from opera.Rules because the pool is not aware of opera.Rules and
// tx_pool_test.go heavily relies on chainConfig to set up the network rules.
type NetworkRules struct {
	istanbul bool // Fork indicator whether we are in the istanbul revision.
	shanghai bool // Fork indicator whether we are in the shanghai revision.
	osaka    bool // Fork indicator whether we are in the osaka revision.

	eip2718 bool // Fork indicator whether we are using EIP-2718 type transactions.
	eip1559 bool // Fork indicator whether we are using EIP-1559 type transactions.
	eip4844 bool // Fork indicator whether we are using EIP-4844 type transactions.
	eip7623 bool // Fork indicator whether we are using EIP-7623 floor gas validation.
	eip7702 bool // Fork indicator whether we are using EIP-7702 set code transactions.

	brio               bool // Indicator whether Brio revision is active
	gasSubsidies       bool // Indicator whether gas subsidies are active.
	transactionBundles bool // Indicator whether transaction bundles are active.
}

// Signer wraps types.Signer to allow mocking it in tests.
type Signer interface {
	types.Signer
}

// validateTx checks whether a transaction is valid according to the current
// options and adheres to some heuristic limits of the local node (price and size).
func validateTx(
	tx *types.Transaction,
	opt poolOptions,
	netRules NetworkRules,
	chain StateReader,
	state state.StateDB, // Although this can be retrieved from chain, it's passed explicitly to avoid extra db-pool accesses
	isSponsored utils.TransactionCheckFunc,
	bundleEvaluator BundleEvaluator,
	freezeChecker *freeze.CachedRegistryChecker,
	signer types.Signer,
) error {

	// The transaction is checked against network rules to detect unsupported
	// transaction types first, ensuring protocol compliance before performing
	// further validation.
	if err := ValidateTxForNetwork(tx, netRules, chain, signer); err != nil {
		return err
	}

	if err := ValidateTxStatic(tx); err != nil {
		return err
	}

	if err := ValidateTxForBlock(tx, netRules, chain); err != nil {
		return err
	}

	if err := validateTxForPool(tx, netRules, opt, signer); err != nil {
		return err
	}

	if err := ValidateTxForState(tx, state, signer); err != nil {
		return err
	}

	if err := validateSponsoredTransactions(tx, netRules, isSponsored); err != nil {
		return err
	}

	if err := validateBundleTransactions(tx, netRules, chain, bundleEvaluator, freezeChecker, state, signer); err != nil {
		return err
	}

	return nil
}

// ValidateTxForNetwork runs a set of verifications against the given
// network rules. It checks that:
// - the transaction's type is supported in the current network
// - if the network supports shanghai, it checks the init code size
// - the transaction's gas is enough to cover for the intrinsic gas
// - the transaction's gas is enough to cover for the floor data gas
// - the transaction has been signed with a valid signer for the current chain
//
// It returns an error if any of the checks fail.
func ValidateTxForNetwork(tx *types.Transaction, rules NetworkRules, chain StateReader, signer types.Signer) error {
	// With the introduction of EIP-2718 transaction envelope, the transaction
	// can be of different types. Before the Berlin fork
	// (https://blog.ethereum.org/2021/03/08/ethereum-berlin-upgrade-announcement),
	// the only accepted type of transaction is legacy.
	if !rules.eip2718 && tx.Type() != types.LegacyTxType {
		return ErrTxTypeNotSupported
	}
	// NOTE: between eip-2718 and eip-1559, access list transactions are allowed as well.

	// Reject dynamic fee transactions until EIP-1559 activates.
	if !rules.eip1559 && tx.Type() == types.DynamicFeeTxType {
		return ErrTxTypeNotSupported
	}
	// Reject blob transactions until EIP-4844 activates or if is already EIP-4844 and they are not empty
	if tx.Type() == types.BlobTxType {
		if !rules.eip4844 {
			return ErrTxTypeNotSupported
		}
		// Sonic only supports Blob transactions without blob data.
		if len(tx.BlobHashes()) > 0 ||
			(tx.BlobTxSidecar() != nil && len(tx.BlobTxSidecar().BlobHashes()) > 0) {
			return ErrNonEmptyBlobTx
		}
	}

	// validate EIP-7702 transactions, part of prague revision
	if tx.Type() == types.SetCodeTxType && !rules.eip7702 {
		return ErrTxTypeNotSupported
	}

	// This check does not validate gas, but depends on active revision.
	// Check whether the init code size has been exceeded, introduced in EIP-3860
	if tx.To() == nil && rules.shanghai {
		limit := params.MaxInitCodeSize
		if rules.brio {
			limit = opera.SonicBrioMaxInitCodeSize
		}
		if len(tx.Data()) > limit {
			return fmt.Errorf("%w: code size %v, limit %v", ErrMaxInitCodeSizeExceeded, len(tx.Data()), limit)
		}
	}

	gasRules := params.Rules{
		IsHomestead: true,
		IsIstanbul:  rules.istanbul,
		IsShanghai:  rules.shanghai,
	}

	// Ensure the transaction has more gas than the basic tx fee.
	intrGas, err := core.IntrinsicGas(
		tx.Data(),
		tx.AccessList(),
		tx.SetCodeAuthorizations(),
		common.Address{},
		tx.To(),
		nil,
		gasRules,
	)
	if err != nil {
		return err
	}
	if tx.Gas() < intrGas {
		return ErrIntrinsicGas
	}

	// EIP-7623 part of Prague revision: Floor data gas
	// see: https://eips.ethereum.org/EIPS/eip-7623
	if rules.eip7623 {
		floorDataGas, err := core.FloorDataGas(gasRules, common.Address{}, tx.To(), nil, tx.Data(), tx.AccessList())
		if err != nil {
			return err
		}
		if tx.Gas() < floorDataGas {
			return fmt.Errorf("%w: have %d, want %d", ErrFloorDataGas, tx.Gas(), floorDataGas)
		}
	}

	if rules.osaka && tx.Gas() > chain.CurrentMaxGasLimit() {
		return fmt.Errorf("%w: tx gas %v, should be under %v", ErrGasLimitTooHigh, tx.Gas(), chain.CurrentMaxGasLimit())
	}

	if _, err := types.Sender(signer, tx); err != nil {
		return ErrInvalidSender
	}

	return nil
}

// ValidateTxStatic runs a set of verification independent from any context with
// the aim to identify malformed transactions. It checks that the given
// transaction is able to provide a valid value for the following fields:
//   - value
//   - nonce
//   - gas fee cap
//   - gas tip cap
//   - gas price
//   - cost
//
// Furthermore, the following relations between fields are checked:
//   - gas fee cap must be greater than or equal to gas tip cap
//   - if the transaction is a blob transaction, the blob gas fee cap must be valid as well
//   - if the transaction is a set code transaction, it must have a non-empty authorization list
//
// It returns an error if any of the checks fail.
//
// This function does not make any assumptions on the implementation of the
// given transaction. Instead, it verifies the observable properties made
// available through its public interface.
func ValidateTxStatic(tx txValidationTarget) error {

	// Check value ranges of individual fields.
	if err := validateValueRanges(tx); err != nil {
		return err
	}

	// -- field combinations checks --

	// Ensure gasFeeCap is greater than or equal to gasTipCap.
	feeCap := tx.GasFeeCap()
	tipCap := tx.GasTipCap()
	if feeCap.Cmp(tipCap) < 0 {
		return ErrTipAboveFeeCap
	}

	// The gas price must be less or equal the fee cap.
	gasPrice := tx.GasPrice()
	if gasPrice.Cmp(feeCap) > 0 {
		return ErrGasPriceAboveFeeCap
	}

	// Check non-empty authorization list
	if tx.Type() == types.SetCodeTxType {
		if len(tx.SetCodeAuthorizations()) == 0 {
			return ErrEmptyAuthorizations
		}
	} else if len(tx.SetCodeAuthorizations()) > 0 {
		return ErrNonEmptyAuthorizations
	}

	return nil
}

// validateValueRanges checks that all big.Int values that can be read from a
// transaction are within valid ranges.
func validateValueRanges(tx txValidationTarget) error {
	// Range-check all big.Int values retrievable from transactions to be valid
	// uint256 values. This is a sanity check to prevent any potential value
	// range issues in the EVM execution.

	if err := validateU256(tx.Value(), ErrValueMissing, ErrValueNegative, ErrValueTooHigh); err != nil {
		return err
	}

	if err := validateU256(tx.GasFeeCap(), ErrFeeCapMissing, ErrFeeCapNegative, ErrFeeCapTooHigh); err != nil {
		return err
	}

	if err := validateU256(tx.GasTipCap(), ErrTipCapMissing, ErrTipCapNegative, ErrTipCapTooHigh); err != nil {
		return err
	}

	if err := validateU256(tx.GasPrice(), ErrGasPriceMissing, ErrGasPriceNegative, ErrGasPriceTooHigh); err != nil {
		return err
	}

	if err := validateU256(tx.Cost(), ErrCostMissing, ErrCostNegative, ErrCostTooHigh); err != nil {
		return err
	}

	if tx.Nonce() == math.MaxUint64 {
		return ErrNonceTooHigh
	}

	// Check blob gas fee cap range if transaction is a blob transaction.
	if tx.Type() == types.BlobTxType || tx.BlobGasFeeCap() != nil {
		if err := validateU256(tx.BlobGasFeeCap(), ErrBlobGasFeeCapMissing, ErrBlobGasFeeCapNegative, ErrBlobGasFeeCapTooHigh); err != nil {
			return err
		}
	}

	return nil
}

// txValidationTarget is an interface that abstracts the properties of a
// transaction that are relevant for validation.
type txValidationTarget interface {
	Type() uint8
	Nonce() uint64
	Value() *big.Int

	GasFeeCap() *big.Int
	GasTipCap() *big.Int
	BlobGasFeeCap() *big.Int

	GasPrice() *big.Int
	Cost() *big.Int

	SetCodeAuthorizations() []types.SetCodeAuthorization
}

// validateU256 is a helper function to check that a big.Int value is a valid
// uint256 and not nil.
func validateU256(
	value *big.Int,
	missing error,
	toLow error,
	toHigh error,
) error {
	if value == nil {
		return missing
	}
	if value.Sign() < 0 {
		return toLow
	}
	if value.BitLen() > 256 {
		return toHigh
	}
	return nil
}

// IsPermissible checks whether a transaction is allowed to be included in a
// block according to the network rules. It is used to control the set of
// supported transaction types and their properties on the block chain.
//
// Rejected transactions are considered non-permissible transactions.
// Honest validators should not suggest non-permissible transactions.
//
// Permissible transactions may still be rejected by the block processor due to
// nonce or balance issues. In such cases, the transaction is considered a
// skipped transaction. Skips should be minimized, but can not be completely
// avoided.
func IsPermissible(
	tx *types.Transaction,
	rules *opera.Rules,
	signer types.Signer,
) error {
	return isPermissibleInternal(tx, rules, signer, 0)
}

func isPermissibleInternal(
	tx *types.Transaction,
	rules *opera.Rules,
	signer types.Signer,
	bundleDepth int,
) error {
	if tx == nil {
		return fmt.Errorf("nil transaction")
	}

	// -- Check static properties --

	// TODO: verify whether the static checks are backward compatible to allow
	// this to be enabled before Brio as well.
	if rules.Upgrades.Brio {
		if err := ValidateTxStatic(tx); err != nil {
			return err
		}
	}

	// -- Check transaction type --

	maxTxType := uint8(types.BlobTxType)
	if rules.Upgrades.Allegro {
		maxTxType = types.SetCodeTxType
	}
	if tx.Type() > maxTxType {
		return fmt.Errorf("unsupported transaction type %d, max supported is %d", tx.Type(), maxTxType)
	}

	// -- Check Type specific properties --

	if tx.Type() == types.BlobTxType {
		if have := len(tx.BlobHashes()); have > 0 {
			return fmt.Errorf(
				"blob transaction with blob hashes is not supported, got %d",
				have,
			)
		}
	}

	if tx.Type() == types.SetCodeTxType {
		if have := len(tx.SetCodeAuthorizations()); have == 0 {
			return fmt.Errorf(
				"set code transaction without authorizations is not supported",
			)
		}
	}

	// Starting with Brio, rules for bundled transactions are introduced.
	if rules.Upgrades.Brio {
		// Bundle-only transactions must not be included in blocks stand-alone.
		if bundleDepth == 0 && bundle.IsBundleOnly(tx) {
			return fmt.Errorf("bundle-only transactions are not supported")
		}

		// Deal with envelopes.
		if bundle.IsEnvelope(tx) {
			// Envelopes delivering bundles are ignored if feature is disabled.
			if !rules.Upgrades.TransactionBundles {
				return fmt.Errorf("bundle transactions are disabled")
			}

			if bundleDepth > bundle.MaxBundleNestingDepth {
				return fmt.Errorf("exceeds maximum nesting depth of bundles")
			}

			// Make sure the envelope does not contain non-permissible transactions.
			txBundle, err := bundle.OpenEnvelope(signer, tx)
			if err != nil {
				return fmt.Errorf("invalid bundle envelope: %w", err)
			}
			for _, inner := range txBundle.Transactions {
				if err := isPermissibleInternal(inner, rules, signer, bundleDepth+1); err != nil {
					return fmt.Errorf("bundle contains non-permissible transaction: %w", err)
				}
			}
		}
	}

	return nil
}

// ValidateTxForBlock checks if a transaction is valid based on the max gas limit
// and base fee of the current block.
// An error is returned if the transaction's gas exceeds the block's gas limit
// or if the transaction's gas fee cap is below the minimum required base fee.
func ValidateTxForBlock(tx *types.Transaction, netRules NetworkRules, chain StateReader) error {

	// Ensure Sonic-specific hard bounds
	isSponsorRequest := netRules.gasSubsidies && subsidies.IsSponsorshipRequest(tx)
	isBundle := netRules.brio && bundle.IsEnvelope(tx)
	if !isSponsorRequest && !isBundle {
		baseFee := chain.CurrentBaseFee()
		limit := gaspricelimits.GetMinimumFeeCapForTransactionPool(baseFee)
		if tx.GasFeeCapIntCmp(limit) < 0 {
			log.Trace("Rejecting underpriced tx: minimumBaseFee", "minimumBaseFee", baseFee, "limit", limit, "tx.GasFeeCap", tx.GasFeeCap())
			return ErrUnderpriced
		}
	}

	// Ensure the transaction doesn't exceed the current block limit gas.
	if chain.CurrentMaxGasLimit() < tx.Gas() {
		return ErrGasLimit
	}

	return nil
}

// ValidateTxForState checks if a transaction is valid based on the sender's current state.
// Specifically, it ensures the sender has sufficient balance to cover the transaction cost,
// and that the transaction's nonce is not lower than the sender's nonce in the state.
// Returns an error if any of these conditions are not met.
func ValidateTxForState(tx *types.Transaction, state state.StateDB, signer types.Signer) error {

	// Make sure the transaction is signed properly.
	from, err := types.Sender(signer, tx)
	if err != nil {
		return ErrInvalidSender
	}

	// Ensure the transaction adheres to nonce ordering
	if state.GetNonce(from) > tx.Nonce() {
		return ErrNonceTooLow
	}

	// Transactor should have enough funds to cover the costs
	// cost == Value + GasPrice * Gas
	//
	// Note, sponsored transactions can have a value transfer, the sponsor will cover the gas cost.
	// However, the sender must still have enough balance to cover the value transfer.
	if utils.Uint256ToBigInt(state.GetBalance(from)).Cmp(tx.Cost()) < 0 {
		return ErrInsufficientFunds
	}

	senderCode := state.GetCode(from)
	_, ok := types.ParseDelegation(senderCode)
	if len(senderCode) > 0 && !ok {
		return ErrSenderNoEOA
	}

	return nil
}

// validateTxForFreeze rejects transactions sent by an account listed in the
// freeze registry, which the block processor would skip.
func validateTxForFreeze(
	tx *types.Transaction,
	checker freeze.Checker,
	signer types.Signer,
) error {
	from, err := types.Sender(signer, tx)
	if err != nil {
		return ErrInvalidSender
	}
	if checker.IsFrozen(from) {
		return fmt.Errorf("%w: %v cannot send transactions", ErrFrozenAccount, from)
	}
	return nil
}

// validateTxForPool checks whether a transaction is valid according to the
// current minimum tip for the pool. It returns an error if the transaction's
// tip is lower than the minimum tip.
func validateTxForPool(
	tx *types.Transaction,
	netRules NetworkRules,
	opt poolOptions,
	signer types.Signer,
) error {

	// Reject transactions over defined size to prevent DoS attacks
	if uint64(tx.Size()) > txMaxSize {
		return ErrOversizedData
	}

	// Make sure the transaction is signed properly.
	from, err := types.Sender(signer, tx)
	if err != nil {
		return ErrInvalidSender
	}

	// A transaction is local if received from the local RPC or if the sender belongs to the local accounts set.
	// For local transactions, minimum gas tips are not enforced.
	local := opt.isLocal || opt.locals.contains(from)
	if local {
		return nil
	}

	// Drop non-local transactions under our own minimal accepted gas price or tip.
	isSponsorRequest := netRules.gasSubsidies && subsidies.IsSponsorshipRequest(tx)
	isBundle := netRules.brio && bundle.IsEnvelope(tx)
	if !isSponsorRequest && !isBundle && tx.GasTipCapIntCmp(opt.minTip) < 0 {
		log.Trace("Rejecting underpriced tx: pool.minTip", "pool.minTip",
			opt.minTip, "tx.GasTipCap", tx.GasTipCap())
		return ErrUnderpriced
	}
	return nil
}

// validateSponsoredTransactions checks if a transaction is a sponsored transaction
// and if there is any subsidy fund which covers the gas costs
// If no fund is available, it returns an error rejecting the transaction
func validateSponsoredTransactions(
	tx *types.Transaction,
	netRules NetworkRules,
	isSponsored utils.TransactionCheckFunc,
) error {
	// Transaction Bundles are identified as sponsorship requests, but they are
	// checked independently.
	if netRules.brio && bundle.IsEnvelope(tx) {
		return nil
	}

	// No check is conducted if gas subsidies are not active.
	if !netRules.gasSubsidies {
		if !subsidies.IsSponsorshipRequest(tx) {
			return nil
		}
		return ErrSponsoredTransactionsDisabled
	}

	// If the transaction is not a sponsorship request, skip all sponsored transaction checks.
	if !subsidies.IsSponsorshipRequest(tx) {
		return nil
	}

	// Sponsored transactions are only valid if they are explicitly marked as sponsored by the subsidies checker.
	if !isSponsored(tx) {
		return ErrSponsorshipRejected
	}

	return nil
}

// validateBundleTransactions rejects individually submitted bundle-only transactions
// approving multiple execution plans. If the transaction is a bundle transaction, it
// validates the bundle structure and the validity of each transaction in the bundle.
// if the bundle is malformed or any bundle-only transactions is invalid,
// it returns an error rejecting the transaction.
func validateBundleTransactions(
	tx *types.Transaction,
	netRules NetworkRules,
	chainState StateReader,
	bundleEvaluator BundleEvaluator,
	freezeChecker *freeze.CachedRegistryChecker,
	// Although state can be retrieved from chain, it is passed explicitly to avoid extra db-pool accesses
	stateDb state.StateDB,
	signer types.Signer,
) error {
	return validateBundleTransactionsInternal(
		tx,
		netRules,
		chainState,
		stateDb,
		signer,
		bundleEvaluator,
		freezeChecker,
	)
}

func validateBundleTransactionsInternal(
	tx *types.Transaction,
	netRules NetworkRules,
	chainState StateReader,
	stateDb state.StateDB,
	signer types.Signer,
	bundleEvaluator BundleEvaluator,
	freezeChecker *freeze.CachedRegistryChecker,
) error {

	// Before brio, envelopes and bundle-only marks are regular tx content.
	if !netRules.brio {
		return nil
	}

	// A bundle-only transaction without a plan to run in, or of which all
	// plans have been processed already, would only block its sender's nonce.
	// Bundles may contain bundle-only transactions approving multiple
	// execution plans, the pool does not accept them individually.
	if bundle.IsBundleOnly(tx) {
		if len(bundle.GetApprovedExecutionPlans(tx)) == 0 {
			return ErrBundleOnlyWithoutPlan
		}
		if approvesMultiplePlans(tx) {
			return errors.Join(ErrBundleTransactionInvalid,
				errors.New("bundle-only transaction approves multiple execution plans"))
		}
		if isBundleOnlyOfProcessedBundles(tx, stateDb) {
			return ErrBundleAlreadyProcessed
		}
	}

	// The remaining checks only cover bundle envelopes, ignore the rest.
	if !bundle.IsEnvelope(tx) {
		return nil
	}
	// If transaction bundles are not active, reject the transaction.
	if !netRules.transactionBundles {
		return ErrBundleTransactionsDisabled
	}

	// If the transaction is a bundle, validate its structure and content.
	txBundle, plan, err := bundle.ValidateEnvelope(signer, tx)
	if err != nil {
		return errors.Join(ErrBundleTransactionInvalid, err)
	}

	// A plan with a bare transaction as root is valid for block processing,
	// but a failure of that transaction does not revert its nonce and fee
	// payment. Such bundles are only kept out of the pool, since rejecting
	// them during block processing would be a hard fork.
	if err := checkPlanRootsAreGroups(signer, txBundle); err != nil {
		return errors.Join(ErrBundleTransactionInvalid, err)
	}

	// Check that the bundle contained in the envelope has not been recently
	// processed to prevent replaying the same bundle multiple times in a short period.
	if stateDb.HasBundleRecentlyBeenProcessed(plan.Hash()) {
		return ErrBundleAlreadyProcessed
	}

	// Check that the bundle is executable.
	state := bundleEvaluator.GetBundleState(getBundleStateAdaptor{chainState}, stateDb, tx, freezeChecker)
	if !state.Executable {
		err := ErrBundleNonExecutable
		for _, reason := range state.Reasons {
			err = errors.Join(err, errors.New(reason))
		}
		return err
	}

	return nil
}

// checkPlanRootsAreGroups returns an error if the execution plan of the given
// bundle, or of any bundle nested in it, has a single transaction as its root.
// The bundle must have passed bundle.ValidateEnvelope.
func checkPlanRootsAreGroups(signer types.Signer, txBundle *bundle.TransactionBundle) error {
	if err := txBundle.Plan.Root.Accept(&rootGroupVisitor{}); err != nil {
		return err
	}
	for _, tx := range txBundle.Transactions {
		if !bundle.IsEnvelope(tx) {
			continue
		}
		nested, err := bundle.OpenEnvelope(signer, tx)
		if err != nil {
			return err
		}
		if err := checkPlanRootsAreGroups(signer, &nested); err != nil {
			return err
		}
	}
	return nil
}

// rootGroupVisitor fails on a transaction step visited outside of any group.
type rootGroupVisitor struct {
	inGroup bool
}

func (v *rootGroupVisitor) Step(bundle.ExecutionFlags, bundle.TxReference) error {
	if !v.inGroup {
		return errors.New("execution plan root must be a group")
	}
	return nil
}

func (v *rootGroupVisitor) BeginGroup(bool, bool) { v.inGroup = true }
func (v *rootGroupVisitor) EndGroup()             {}

// approvesMultiplePlans reports whether the transaction's bundle-only marker
// lists more than one execution plan, counting duplicates.
func approvesMultiplePlans(tx *types.Transaction) bool {
	plans := 0
	for _, entry := range tx.AccessList() {
		if entry.Address == bundle.BundleOnly {
			plans += len(entry.StorageKeys)
		}
	}
	return plans > 1
}

// getBundleState is a helper tool to get the state of a bundle transaction
type getBundleStateAdaptor struct {
	StateReader
}

func (f getBundleStateAdaptor) GetCurrentNetworkRules() opera.Rules {
	return f.CurrentRules()
}

func (f getBundleStateAdaptor) GetCurrentChainConfig() *params.ChainConfig {
	return f.CurrentConfig()
}

func (f getBundleStateAdaptor) GetLatestHeader() *EvmHeader {
	return f.CurrentBlock().Header()
}

func (f getBundleStateAdaptor) Header(hash common.Hash, number uint64) *EvmHeader {
	block := f.Block(hash, number)
	if block == nil {
		return nil
	}
	return block.Header()
}

// isBundleOnlyOfProcessedBundles reports whether the given transaction is
// bundle-only and all the execution plans it approves have been processed
// recently, so it can not be executed anymore.
func isBundleOnlyOfProcessedBundles(tx *types.Transaction, stateDb state.StateDB) bool {
	if !bundle.IsBundleOnly(tx) {
		return false
	}
	for _, planHash := range bundle.GetApprovedExecutionPlans(tx) {
		if !stateDb.HasBundleRecentlyBeenProcessed(planHash) {
			return false
		}
	}
	return true
}
