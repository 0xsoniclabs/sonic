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

package makefakegenesis

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"time"

	freezeRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/freeze/registry"
	priorityRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/priorities/registry"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/proxy"
	subsidiesRegistry "github.com/0xsoniclabs/sonic/gossip/blockproc/subsidies/registry"
	"github.com/0xsoniclabs/sonic/integration/makegenesis"
	"github.com/0xsoniclabs/sonic/inter"
	"github.com/0xsoniclabs/sonic/inter/drivertype"
	"github.com/0xsoniclabs/sonic/inter/iblockproc"
	"github.com/0xsoniclabs/sonic/inter/ier"
	"github.com/0xsoniclabs/sonic/opera"
	"github.com/0xsoniclabs/sonic/opera/contracts/driver"
	"github.com/0xsoniclabs/sonic/opera/contracts/driver/drivercall"
	"github.com/0xsoniclabs/sonic/opera/contracts/driverauth"
	"github.com/0xsoniclabs/sonic/opera/contracts/evmwriter"
	"github.com/0xsoniclabs/sonic/opera/contracts/netinit"
	"github.com/0xsoniclabs/sonic/opera/contracts/sfc"
	"github.com/0xsoniclabs/sonic/opera/genesis"
	"github.com/0xsoniclabs/sonic/opera/genesisstore"
	"github.com/0xsoniclabs/sonic/utils"
	"github.com/0xsoniclabs/sonic/utils/caution"
	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/Fantom-foundation/lachesis-base/inter/pos"
	"github.com/Fantom-foundation/lachesis-base/lachesis"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
)

type GenesisJson struct {
	Rules         opera.Rules
	BlockZeroTime time.Time
	Accounts      []Account     `json:",omitempty"`
	Txs           []Transaction `json:",omitempty"`
}

type Account struct {
	Name    string
	Address common.Address
	Balance *uint256.Int                `json:",omitempty"`
	Code    VariableLenCode             `json:",omitempty"`
	Nonce   uint64                      `json:",omitempty"`
	Storage map[common.Hash]common.Hash `json:",omitempty"`
}

type Transaction struct {
	Name string
	To   common.Address
	Data VariableLenCode `json:",omitempty"`
}

func LoadGenesisJson(filename string) (*GenesisJson, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, fmt.Errorf("failed to read genesis json file; %v", err)
	}
	var decoded GenesisJson
	upgrades := opera.GetSonicUpgrades()
	decoded.Rules = opera.FakeNetRules(upgrades) // use fakenet rules as defaults
	err = json.Unmarshal(data, &decoded)
	if err != nil {
		return nil, fmt.Errorf("failed to unmarshal genesis json file; %v", err)
	}
	return &decoded, nil
}

// GenerateFakeJsonGenesis creates a JSON genesis file with fake-net rules for
// the given feature set.
// It includes the infrastructure contracts and a creates a set of validators with
// the given stake amounts and funds them with 1 billion native tokens each.
func GenerateFakeJsonGenesis(
	upgrades opera.Upgrades,
	validatorsStake []uint64,
) *GenesisJson {
	jsonGenesis := &GenesisJson{
		Rules:         opera.FakeNetRules(upgrades),
		BlockZeroTime: time.Now(),
	}

	// Create infrastructure contracts.
	jsonGenesis.Accounts = []Account{
		{
			Name:    "NetworkInitializer",
			Address: netinit.ContractAddress,
			Code:    netinit.GetContractBin(),
			Nonce:   1,
		},
		{
			Name:    "NodeDriver",
			Address: driver.ContractAddress,
			Code:    driver.GetContractBin(),
			Nonce:   1,
		},
		{
			Name:    "NodeDriverAuth",
			Address: driverauth.ContractAddress,
			Code:    driverauth.GetContractBin(),
			Nonce:   1,
		},
		{
			Name:    "SFC",
			Address: sfc.ContractAddress,
			Code:    sfc.GetContractBin(),
			Nonce:   1,
		},
		{
			Name:    "ContractAddress",
			Address: evmwriter.ContractAddress,
			Code:    []byte{0},
			Nonce:   1,
		},
	}

	// Configure pre-deployed contracts, according to the hardfork of the fake-net
	if upgrades.Allegro {
		// Deploy the history storage contract
		// see: https://eips.ethereum.org/EIPS/eip-2935
		jsonGenesis.Accounts = append(jsonGenesis.Accounts, Account{
			Name:    "HistoryStorage",
			Address: params.HistoryStorageAddress,
			Code:    params.HistoryStorageCode,
			Nonce:   1,
		})
	}

	// Deploy the gas subsidies registry contract if enabled.
	if upgrades.GasSubsidies {
		implementationAddress := subsidiesRegistry.GetImplementationAddress()
		addressAsStorageValue := common.Hash{}
		copy(addressAsStorageValue[12:], implementationAddress[:])
		jsonGenesis.Accounts = append(jsonGenesis.Accounts, Account{
			Name:    "GasSubsidiesRegistryProxy",
			Address: subsidiesRegistry.GetAddress(),
			Code:    proxy.GetCode(),
			Nonce:   1,
			Storage: map[common.Hash]common.Hash{
				// Set the implementation address in the proxy contract.
				proxy.GetSlotForImplementation(): addressAsStorageValue,
			},
		})

		jsonGenesis.Accounts = append(jsonGenesis.Accounts, Account{
			Name:    "GasSubsidiesRegistryImplementation",
			Address: implementationAddress,
			Code:    subsidiesRegistry.GetCode(),
			Nonce:   1,
		})
	}

	// Deploy the transaction priority registry contract if enabled.
	if upgrades.TransactionPriorities {
		implementationAddress := priorityRegistry.GetImplementationAddress()
		addressAsStorageValue := common.Hash{}
		copy(addressAsStorageValue[12:], implementationAddress[:])
		jsonGenesis.Accounts = append(jsonGenesis.Accounts, Account{
			Name:    "PriorityRegistryProxy",
			Address: priorityRegistry.GetAddress(),
			Code:    proxy.GetCode(),
			Nonce:   1,
			Storage: map[common.Hash]common.Hash{
				// Set the implementation address in the proxy contract.
				proxy.GetSlotForImplementation(): addressAsStorageValue,
			},
		})

		jsonGenesis.Accounts = append(jsonGenesis.Accounts, Account{
			Name:    "PriorityRegistryImplementation",
			Address: implementationAddress,
			Code:    priorityRegistry.GetCode(),
			Nonce:   1,
		})
	}

	// Deploy the account freeze registry contract if enabled.
	if upgrades.AccountFreeze {
		implementationAddress := freezeRegistry.GetImplementationAddress()
		addressAsStorageValue := common.Hash{}
		copy(addressAsStorageValue[12:], implementationAddress[:])
		jsonGenesis.Accounts = append(jsonGenesis.Accounts, Account{
			Name:    "FreezeRegistryProxy",
			Address: freezeRegistry.GetAddress(),
			Code:    proxy.GetCode(),
			Nonce:   1,
			Storage: map[common.Hash]common.Hash{
				// Set the implementation address in the proxy contract.
				proxy.GetSlotForImplementation(): addressAsStorageValue,
			},
		})

		jsonGenesis.Accounts = append(jsonGenesis.Accounts, Account{
			Name:    "FreezeRegistryImplementation",
			Address: implementationAddress,
			Code:    freezeRegistry.GetCode(),
			Nonce:   1,
		})
	}

	// Create the validator accounts and provide some tokens.
	tokensPerValidator := utils.ToFtmU256(1_000_000_000)
	totalSupply := uint256.NewInt(0)
	validatorParameters := GetFakeValidators(idx.Validator(len(validatorsStake)))
	for _, validator := range validatorParameters {
		jsonGenesis.Accounts = append(jsonGenesis.Accounts, Account{
			Address: validator.Address,
			Balance: tokensPerValidator,
		})
		totalSupply.Add(totalSupply, tokensPerValidator)
	}

	var delegations []drivercall.Delegation
	for i, val := range validatorParameters {
		delegations = append(delegations, drivercall.Delegation{
			Address:            val.Address,
			ValidatorID:        val.ID,
			Stake:              utils.ToFtm(validatorsStake[i]),
			LockedStake:        new(big.Int),
			LockupFromEpoch:    0,
			LockupEndTime:      0,
			LockupDuration:     0,
			EarlyUnlockPenalty: new(big.Int),
			Rewards:            new(big.Int),
		})
	}

	// Create the genesis transactions.
	genesisTxs := GetGenesisTxs(0, validatorParameters, totalSupply.ToBig(), delegations, validatorParameters[0].Address)
	for _, tx := range genesisTxs {
		jsonGenesis.Txs = append(jsonGenesis.Txs, Transaction{
			To:   *tx.To(),
			Data: tx.Data(),
		})
	}

	return jsonGenesis
}

func GetGenesisIdFromJson(
	json *GenesisJson,
	tmpDir string,
	caches ...makegenesis.CacheSizes,
) (_ common.Hash, retErr error) {
	genesisTmpDir, err := utils.MakeTempDir(tmpDir, "sonic-tmp-genesis-json")
	if err != nil {
		return common.Hash{}, fmt.Errorf("failed to create temporary dir for genesis; %w", err)
	}
	defer func() {
		retErr = errors.Join(retErr, genesisTmpDir.Cleanup())
	}()

	store, err := ApplyGenesisJson(json, genesisTmpDir.Path(), caches...)
	if err != nil {
		return common.Hash{}, fmt.Errorf("failed to apply genesis json; %v", err)
	}
	defer caution.CloseAndReportError(nil, store, "failed to close the genesis store")
	return common.Hash(store.Genesis().GenesisID), nil
}

// ApplyGenesisJson builds a genesis store from the given JSON genesis definition. The given tmpDir is
// used for temporary data produced while reading the resulting store, see makegenesis.NewGenesisBuilder.
// The optional cache sizes have to be raised for a genesis carrying more accounts than the minimum
// cache holds -- see makegenesis.CacheSizes.
func ApplyGenesisJson(
	json *GenesisJson,
	tmpDir string,
	caches ...makegenesis.CacheSizes,
) (*genesisstore.Store, error) {
	if json.BlockZeroTime.IsZero() {
		return nil, fmt.Errorf("block zero time must be set")
	}

	builder, err := makegenesis.NewGenesisBuilder(tmpDir, caches...)
	if err != nil {
		return nil, fmt.Errorf("failed to create genesis builder: %v", err)
	}
	for _, acc := range json.Accounts {
		if acc.Balance != nil {
			builder.AddBalance(acc.Address, acc.Balance)
		}
		if acc.Code != nil {
			builder.SetCode(acc.Address, acc.Code)
		}
		if acc.Nonce != 0 {
			builder.SetNonce(acc.Address, acc.Nonce)
		}
		if acc.Storage != nil {
			for key, val := range acc.Storage {
				builder.SetStorage(acc.Address, key, val)
			}
		}
	}

	genesisTime := inter.Timestamp(json.BlockZeroTime.UnixNano())

	blockHash, genesisStateRoot, err := builder.FinalizeBlockZero(json.Rules, genesisTime)
	if err != nil {
		return nil, err
	}

	builder.SetCurrentEpoch(ier.LlrIdxFullEpochRecord{
		LlrFullEpochRecord: ier.LlrFullEpochRecord{
			BlockState: iblockproc.BlockState{
				LastBlock: iblockproc.BlockCtx{
					Idx:     0,
					Time:    genesisTime,
					Atropos: hash.Event{},
				},
				FinalizedStateRoot:    hash.Hash(genesisStateRoot),
				EpochGas:              0,
				EpochCheaters:         lachesis.Cheaters{},
				CheatersWritten:       0,
				ValidatorStates:       make([]iblockproc.ValidatorBlockState, 0),
				NextValidatorProfiles: make(map[idx.ValidatorID]drivertype.Validator),
				DirtyRules:            nil,
				AdvanceEpochs:         0,
			},
			EpochState: iblockproc.EpochState{
				Epoch:                          1,
				EpochStart:                     genesisTime + 1,
				PrevEpochStart:                 genesisTime,
				EpochStateRoot:                 hash.Hash(genesisStateRoot),
				Validators:                     pos.NewBuilder().Build(),
				ValidatorStates:                make([]iblockproc.ValidatorEpochState, 0),
				ValidatorProfiles:              make(map[idx.ValidatorID]drivertype.Validator),
				Rules:                          json.Rules,
				EpochEndBlockHash:              hash.Hash(blockHash),
				EpochEndExecutionPlanChainHash: hash.Hash{}, // < zero, since no bundles in genesis
				EpochSealingTxHashes:           nil,         // < no sealing transactions in genesis
			},
		},
		Idx: 1,
	})

	blockProc := makegenesis.DefaultBlockProc()
	buildTx := txBuilder()
	genesisTxs := make(types.Transactions, 0, len(json.Txs))
	for _, tx := range json.Txs {
		genesisTxs = append(genesisTxs, buildTx(tx.Data, tx.To))
	}
	err = builder.ExecuteGenesisTxs(blockProc, genesisTxs)
	if err != nil {
		return nil, fmt.Errorf("failed to execute json genesis txs; %v", err)
	}

	return builder.Build(genesis.Header{
		GenesisID:   builder.CurrentHash(),
		NetworkID:   json.Rules.NetworkID,
		NetworkName: json.Rules.Name,
	})
}

type VariableLenCode []byte

func (c *VariableLenCode) MarshalJSON() ([]byte, error) {
	out := make([]byte, hex.EncodedLen(len(*c))+4)
	out[0], out[1], out[2] = '"', '0', 'x'
	hex.Encode(out[3:], *c)
	out[len(out)-1] = '"'
	return out, nil
}

func (c *VariableLenCode) UnmarshalJSON(data []byte) error {
	if !bytes.HasPrefix(data, []byte(`"`)) || !bytes.HasSuffix(data, []byte(`"`)) {
		return fmt.Errorf("code must be in a string")
	}
	data = bytes.Trim(data, "\"")
	data = bytes.TrimPrefix(data, []byte("0x"))
	decoded := make([]byte, hex.DecodedLen(len(data)))
	_, err := hex.Decode(decoded, data)
	if err != nil {
		return err
	}
	*c = decoded
	return nil
}
