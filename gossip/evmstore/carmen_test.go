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

package evmstore

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	cc "github.com/0xsoniclabs/carmen/go/common"
	carmen "github.com/0xsoniclabs/carmen/go/state"
	"github.com/0xsoniclabs/sonic/gossip/blockproc/bundle"
	"github.com/0xsoniclabs/sonic/inter/state"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestCarmenStateDB_CreateCarmenStateDb_CreatesACommittableInstance(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	backend := carmen.NewMockStateDB(ctrl)
	processedBundleStore := NewMockProcessedBundleStore(ctrl)
	state := CreateCarmenStateDb(backend, processedBundleStore)
	require.Same(state.db, backend)
	require.Same(state.processedExecPlanStore, processedBundleStore)
	require.True(state.committable)
}

func TestCarmenStateDB_CreateNonCommittableCarmenStateDb_CreatesANonCommittableInstance(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	backend := carmen.NewMockNonCommittableStateDB(ctrl)
	processedBundleStore := NewMockProcessedBundleStore(ctrl)
	state := CreateNonCommittableCarmenStateDb(backend, processedBundleStore)
	require.Same(state.db, backend)
	require.Same(state.processedExecPlanStore, processedBundleStore)
	require.False(state.committable)
}

func TestCarmenStateDB_Copy_CopiesNonCommittableStateDB(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	backend := carmen.NewMockNonCommittableStateDB(ctrl)
	backend2 := carmen.NewMockNonCommittableStateDB(ctrl)
	backend.EXPECT().Copy().Return(backend2)

	processedBundleStore := NewMockProcessedBundleStore(ctrl)
	state := CreateNonCommittableCarmenStateDb(backend, processedBundleStore)

	copied := state.Copy()
	copiedDb, isOfProperType := copied.(*CarmenStateDB)
	require.True(isOfProperType)
	require.Same(copiedDb.db, backend2)
	require.Same(copiedDb.processedExecPlanStore, processedBundleStore)
	require.False(copiedDb.committable)
}

func TestCarmenStateDB_Copy_PanicsForCommittableStateDB(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	backend := carmen.NewMockStateDB(ctrl)
	processedBundleStore := NewMockProcessedBundleStore(ctrl)
	state := CreateCarmenStateDb(backend, processedBundleStore)
	require.PanicsWithValue(
		"unable to copy committable (live) StateDB",
		func() { state.Copy() },
	)
}

func TestCarmenStateDB_Copy_CreatesADeepCopyOfStateDb(t *testing.T) {
	ctrl := gomock.NewController(t)

	carmenStateDbA := carmen.NewMockNonCommittableStateDB(ctrl)
	carmenStateDbB := carmen.NewMockNonCommittableStateDB(ctrl)
	carmenStateDbA.EXPECT().Copy().Return(carmenStateDbB)

	store := NewMockProcessedBundleStore(ctrl)

	original := &CarmenStateDB{
		db:                     carmenStateDbA,
		blockNum:               123,
		txHash:                 common.Hash{1, 2, 3},
		txIndex:                5,
		processedExecPlanStore: store,
		processedExecPlans: []processedExecPlan{{
			execPlanHash: common.Hash{1},
			position:     bundle.PositionInBlock{Offset: 1, Count: 2},
		}},
		interTxSnapshots: []interTxSnapshots{{
			stateDbSnapshotId:     carmen.InterTxSnapshotID(24),
			numProcessedExecPlans: 1,
		}},
		issue: fmt.Errorf("induced issue"),
	}

	copy := original.Copy()
	require.NotNil(t, copy)

	copyCarmenStateDb, ok := copy.(*CarmenStateDB)
	require.True(t, ok, "copied state DB should be of type *CarmenStateDB")

	require.Equal(t, carmenStateDbB, copyCarmenStateDb.db)

	// Nil out non-comparable fields before deep equality check
	original.db = nil
	copyCarmenStateDb.db = nil

	require.Equal(t, original, copyCarmenStateDb, "copied state DB should be equal to the original")

	// But the data structures should be cloned, not shared.
	require.NotSame(t, &original.processedExecPlans[0], &copyCarmenStateDb.processedExecPlans[0])
	require.NotSame(t, &original.interTxSnapshots[0], &copyCarmenStateDb.interTxSnapshots[0])
}

func TestCarmenStateDB_Copy_CannotCloneCommittableStateDB(t *testing.T) {
	ctrl := gomock.NewController(t)
	db := carmen.NewMockVmStateDB(ctrl)
	_, ok := any(db).(carmen.NonCommittableStateDB)
	require.False(t, ok, "mocked VmStateDB should not implement NonCommittableStateDB")

	state := &CarmenStateDB{db: db}
	require.PanicsWithValue(t, "unable to copy committable (live) StateDB", func() {
		state.Copy()
	})
}

func TestCarmenStateDB_EndBlock_FailsIfNotConvertibleToCarmenStateDB(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := carmen.NewMockVmStateDB(ctrl)

	state := &CarmenStateDB{db: db, committable: true}

	block, err := state.EndBlock(123)
	require.Nil(block)
	require.ErrorContains(err, "StateDB does not support EndBlock")
}

func TestCarmenStateDB_EndBlock_FailsIfStateDBReturnsNilStagedBlock(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := carmen.NewMockStateDB(ctrl)
	db.EXPECT().EndBlock(uint64(123)).Return(nil, nil)

	state := &CarmenStateDB{db: db, committable: true}

	block, err := state.EndBlock(123)
	require.Nil(block)
	require.ErrorContains(err, "StateDB returned no staged block for block 123")
}

func TestCarmenStateDB_EndBlock_Committable_CallsEndBlockOnStateDB(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	backend := carmen.NewMockStateDB(ctrl)
	state := CreateCarmenStateDb(backend, nil)
	require.True(state.committable)

	// Expect EndBlock to be called on the backend when EndBlock is called on the state.
	injectedErr := fmt.Errorf("injected error")
	backend.EXPECT().EndBlock(uint64(0)).Return(nil, injectedErr)
	got, err := state.EndBlock(0)
	require.Nil(got)
	require.ErrorIs(err, injectedErr)
}

func TestCarmenStateDB_EndBlock_Committable_ProcessedExecPlansAreFlushedAndReset(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	plan1 := common.Hash{1}
	plan2 := common.Hash{2}

	pos1 := bundle.PositionInBlock{Offset: 1, Count: 2}
	pos2 := bundle.PositionInBlock{Offset: 3, Count: 4}

	bundleStore := NewMockProcessedBundleStore(ctrl)
	bundleStore.EXPECT().AddProcessedBundles(uint64(123), map[common.Hash]bundle.PositionInBlock{
		plan1: pos1,
		plan2: pos2,
	})

	db := carmen.NewMockStateDB(ctrl)
	db.EXPECT().EndBlock(uint64(123)).Return(carmen.NewMockStagedBlock(ctrl), nil)
	state := &CarmenStateDB{
		db:                     db,
		committable:            true,
		processedExecPlanStore: bundleStore,
	}

	require.Empty(state.processedExecPlans)
	state.AddProcessedBundle(plan1, pos1)
	require.Equal(state.processedExecPlans, []processedExecPlan{{execPlanHash: plan1, position: pos1}})

	state.AddProcessedBundle(plan2, pos2)
	require.Equal(state.processedExecPlans, []processedExecPlan{{execPlanHash: plan1, position: pos1}, {execPlanHash: plan2, position: pos2}})

	_, err := state.EndBlock(123)
	require.NoError(err)
	require.Empty(state.processedExecPlans)
}

func TestCarmenStateDB_EndBlock_RecordsBundlesOnlyWhenBackendAcceptsBlock(t *testing.T) {
	injectedErr := fmt.Errorf("injected error")
	plan := common.Hash{1}
	pos := bundle.PositionInBlock{Offset: 1, Count: 2}

	tests := map[string]struct {
		backendErr  error
		wantErr     error
		wantPending int
	}{
		"backend accepts block": {
			backendErr:  nil,
			wantErr:     nil,
			wantPending: 0,
		},
		"backend rejects block": {
			backendErr:  injectedErr,
			wantErr:     injectedErr,
			wantPending: 1,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			ctrl := gomock.NewController(t)

			db := carmen.NewMockStateDB(ctrl)
			bundleStore := NewMockProcessedBundleStore(ctrl)
			if test.backendErr == nil {
				db.EXPECT().EndBlock(uint64(123)).Return(carmen.NewMockStagedBlock(ctrl), nil)
				bundleStore.EXPECT().AddProcessedBundles(uint64(123), map[common.Hash]bundle.PositionInBlock{plan: pos})
			} else {
				// the store must not see any update when the backend rejects the block
				db.EXPECT().EndBlock(uint64(123)).Return(nil, test.backendErr)
			}

			state := &CarmenStateDB{db: db, committable: true, processedExecPlanStore: bundleStore}
			state.AddProcessedBundle(plan, pos)

			_, err := state.EndBlock(123)
			require.ErrorIs(err, test.wantErr)
			require.Len(state.processedExecPlans, test.wantPending, "pending bundles must be kept only on failure")
		})
	}
}

func TestCarmenStateDB_EndBlock_NotCommittable_ReturnsError(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	backend := carmen.NewMockNonCommittableStateDB(ctrl)
	processedBundleStore := NewMockProcessedBundleStore(ctrl)
	state := CreateNonCommittableCarmenStateDb(backend, processedBundleStore)

	block, err := state.EndBlock(0)
	require.Nil(block)
	require.ErrorContains(err, "called EndBlock on a non-committable StateDB")
}

func TestCarmenStateDB_EndBlock_SnapshotListIsReset(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := carmen.NewMockStateDB(ctrl)
	db.EXPECT().InterTxSnapshot().AnyTimes()
	db.EXPECT().EndBlock(uint64(123)).Return(carmen.NewMockStagedBlock(ctrl), nil)

	state := &CarmenStateDB{db: db, committable: true}

	require.Empty(state.interTxSnapshots)
	state.InterTxSnapshot()
	require.Len(state.interTxSnapshots, 1)

	state.InterTxSnapshot()
	require.Len(state.interTxSnapshots, 2)

	_, err := state.EndBlock(123)
	require.NoError(err)
	require.Empty(state.interTxSnapshots)
}

func TestCarmenStateDB_EndBlock_ProcessedExecPlansAreReset(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := carmen.NewMockStateDB(ctrl)
	db.EXPECT().EndBlock(uint64(123)).Return(carmen.NewMockStagedBlock(ctrl), nil)

	state := &CarmenStateDB{db: db, committable: true}

	state.AddProcessedBundle(common.Hash{1}, bundle.PositionInBlock{})
	state.AddProcessedBundle(common.Hash{2}, bundle.PositionInBlock{})
	require.Len(state.processedExecPlans, 2)

	_, err := state.EndBlock(123)
	require.NoError(err)
	require.Empty(state.processedExecPlans)
}

func TestCarmenStateDB_EndBlock_CanEndBlockWithoutProcessedBundleStore(t *testing.T) {
	ctrl := gomock.NewController(t)

	db := carmen.NewMockStateDB(ctrl)
	db.EXPECT().EndBlock(uint64(123)).Return(carmen.NewMockStagedBlock(ctrl), nil)
	state := &CarmenStateDB{db: db, committable: true, processedExecPlanStore: nil}

	_, err := state.EndBlock(123) // exec plan store is nil, but EndBlock passes
	require.NoError(t, err)
}

func TestCarmenStateDB_InterTxSnapshot_DelegatesToUnderlyingDb(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := carmen.NewMockStateDB(ctrl)
	db.EXPECT().InterTxSnapshot().Return(carmen.InterTxSnapshotID(24))
	db.EXPECT().InterTxSnapshot().Return(carmen.InterTxSnapshotID(42))

	state := &CarmenStateDB{
		db:                 db,
		processedExecPlans: make([]processedExecPlan, 5),
	}

	// Verify the proper creation of a snapshot.
	snapshot := state.InterTxSnapshot()
	require.EqualValues(0, snapshot)
	require.Equal(state.interTxSnapshots, []interTxSnapshots{
		{
			stateDbSnapshotId:     carmen.InterTxSnapshotID(24),
			numProcessedExecPlans: 5,
		},
	})

	// Check that a second snapshot is added on top.
	state.processedExecPlans = make([]processedExecPlan, 10)
	snapshot = state.InterTxSnapshot()
	require.EqualValues(1, snapshot)
	require.Equal(state.interTxSnapshots, []interTxSnapshots{
		{
			stateDbSnapshotId:     carmen.InterTxSnapshotID(24),
			numProcessedExecPlans: 5,
		},
		{
			stateDbSnapshotId:     carmen.InterTxSnapshotID(42),
			numProcessedExecPlans: 10,
		},
	})
}

func TestCarmenStateDB_RevertToInterTxSnapshot_DelegatesToUnderlyingDbAndPrunesInternalData(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := carmen.NewMockStateDB(ctrl)

	snapshots := []interTxSnapshots{
		{
			stateDbSnapshotId: carmen.InterTxSnapshotID(24),
		}, {
			stateDbSnapshotId: carmen.InterTxSnapshotID(42),
		},
	}

	gomock.InOrder(
		db.EXPECT().RevertToInterTxSnapshot(carmen.InterTxSnapshotID(42)),
		db.EXPECT().RevertToInterTxSnapshot(carmen.InterTxSnapshotID(24)),
	)

	state := &CarmenStateDB{
		db:                 db,
		processedExecPlans: make([]processedExecPlan, 5),
		interTxSnapshots:   slices.Clone(snapshots),
	}

	state.RevertToInterTxSnapshot(1)
	require.Equal(state.interTxSnapshots, snapshots[:1])

	state.RevertToInterTxSnapshot(0)
	require.Empty(state.interTxSnapshots)
}

func TestCarmenStateDB_RevertToInterTxSnapshot_InvalidSnapshotIdCreatesIssue(t *testing.T) {
	for _, invalidId := range []int{-1, 0, 1, state.InvalidSnapshotID} {
		require := require.New(t)
		ctrl := gomock.NewController(t)

		db := carmen.NewMockStateDB(ctrl)
		db.EXPECT().Check().Return(nil).AnyTimes()

		state := &CarmenStateDB{db: db}

		require.NoError(state.issue)
		state.RevertToInterTxSnapshot(invalidId)
		require.ErrorContains(state.issue, "failed to revert to invalid snapshot id")
	}
}

func TestCarmenStateDB_HasBundleRecentlyBeenProcessed_ConsultsUnderlyingStore(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	plan1 := common.Hash{1}
	plan2 := common.Hash{2}

	store := NewMockProcessedBundleStore(ctrl)
	store.EXPECT().HasBundleRecentlyBeenProcessed(plan1).Return(false)
	store.EXPECT().HasBundleRecentlyBeenProcessed(plan2).Return(true)

	state := &CarmenStateDB{
		processedExecPlanStore: store,
	}

	require.False(state.HasBundleRecentlyBeenProcessed(plan1))
	require.True(state.HasBundleRecentlyBeenProcessed(plan2))
}

func TestCarmenStateDB_HasBundleRecentlyBeenProcessed_ReturnsFalseIfNoUnderlyingStore(t *testing.T) {
	require := require.New(t)

	plan := common.Hash{1}
	state := &CarmenStateDB{
		processedExecPlanStore: nil,
	}

	require.False(state.HasBundleRecentlyBeenProcessed(plan))
}

func TestCarmenStateDB_ReportedExecutionPlansAreMarkedAsExecuted(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)
	store := NewMockProcessedBundleStore(ctrl)
	store.EXPECT().HasBundleRecentlyBeenProcessed(gomock.Any()).Return(false).AnyTimes()

	state := &CarmenStateDB{
		processedExecPlanStore: store,
	}

	plan1 := common.Hash{1}
	plan2 := common.Hash{2}
	plan3 := common.Hash{3}

	require.False(state.HasBundleRecentlyBeenProcessed(plan1))
	require.False(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))

	state.AddProcessedBundle(plan1, bundle.PositionInBlock{})

	require.True(state.HasBundleRecentlyBeenProcessed(plan1))
	require.False(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))

	state.AddProcessedBundle(plan2, bundle.PositionInBlock{})

	require.True(state.HasBundleRecentlyBeenProcessed(plan1))
	require.True(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))

	// Marking a plan as processed multiple times should not cause any issues
	state.AddProcessedBundle(plan1, bundle.PositionInBlock{})
	state.AddProcessedBundle(plan2, bundle.PositionInBlock{})

	require.True(state.HasBundleRecentlyBeenProcessed(plan1))
	require.True(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))
}

func TestCarmenStateDB_ReportedExecutionPlansCanBeRolledBack(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := carmen.NewMockVmStateDB(ctrl)
	db.EXPECT().InterTxSnapshot().AnyTimes()
	db.EXPECT().RevertToInterTxSnapshot(gomock.Any()).AnyTimes()

	store := NewMockProcessedBundleStore(ctrl)
	store.EXPECT().HasBundleRecentlyBeenProcessed(gomock.Any()).Return(false).AnyTimes()

	state := &CarmenStateDB{
		db:                     db,
		processedExecPlanStore: store,
	}

	plan1 := common.Hash{1}
	plan2 := common.Hash{2}
	plan3 := common.Hash{3}

	require.False(state.HasBundleRecentlyBeenProcessed(plan1))
	require.False(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))

	s1 := state.InterTxSnapshot()
	state.AddProcessedBundle(plan1, bundle.PositionInBlock{})

	s2 := state.InterTxSnapshot()
	state.AddProcessedBundle(plan2, bundle.PositionInBlock{})

	require.True(state.HasBundleRecentlyBeenProcessed(plan1))
	require.True(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))

	state.RevertToInterTxSnapshot(s2)

	require.True(state.HasBundleRecentlyBeenProcessed(plan1))
	require.False(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))

	state.RevertToInterTxSnapshot(s1)

	require.False(state.HasBundleRecentlyBeenProcessed(plan1))
	require.False(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))
}

func TestCarmenStateDB_ReportedExecutionPlansCanBeRolledBackSkippingSnapshots(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := carmen.NewMockVmStateDB(ctrl)
	db.EXPECT().InterTxSnapshot().AnyTimes()
	db.EXPECT().RevertToInterTxSnapshot(gomock.Any()).AnyTimes()

	store := NewMockProcessedBundleStore(ctrl)
	store.EXPECT().HasBundleRecentlyBeenProcessed(gomock.Any()).Return(false).AnyTimes()

	state := &CarmenStateDB{
		db:                     db,
		processedExecPlanStore: store,
	}

	plan1 := common.Hash{1}
	plan2 := common.Hash{2}
	plan3 := common.Hash{3}

	require.False(state.HasBundleRecentlyBeenProcessed(plan1))
	require.False(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))

	s1 := state.InterTxSnapshot()
	state.AddProcessedBundle(plan1, bundle.PositionInBlock{})

	s2 := state.InterTxSnapshot()
	require.NotEqual(s1, s2)
	state.AddProcessedBundle(plan2, bundle.PositionInBlock{})

	require.True(state.HasBundleRecentlyBeenProcessed(plan1))
	require.True(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))

	// Ignore snapshot s2 and revert to s1 directly
	state.RevertToInterTxSnapshot(s1)

	require.False(state.HasBundleRecentlyBeenProcessed(plan1))
	require.False(state.HasBundleRecentlyBeenProcessed(plan2))
	require.False(state.HasBundleRecentlyBeenProcessed(plan3))
}

func TestEndBlockAndCommit_EndsCommitsAndWaits(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := state.NewMockStateDB(ctrl)
	staged := carmen.NewMockStagedBlock(ctrl)

	channel := make(chan error, 1)
	close(channel) // simulate successful commit
	waitCalled := false
	handle := carmen.NewWaitHandle(channel)
	handle = handle.Then(func(err error) error {
		require.NoError(err)
		waitCalled = true
		return nil
	})
	db.EXPECT().EndBlock(uint64(7)).Return(staged, nil)
	staged.EXPECT().Commit().Return(handle, nil)

	require.NoError(EndBlockAndCommit(db, 7))
	require.True(waitCalled)
}

func TestEndBlockAndCommit_EndCommitsAndDoesNotWaitForNilWaitHandle(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	db := state.NewMockStateDB(ctrl)
	staged := carmen.NewMockStagedBlock(ctrl)

	db.EXPECT().EndBlock(uint64(7)).Return(staged, nil)
	staged.EXPECT().Commit().Return(nil, nil)

	// A wait() on a nil wait handle would panic
	require.NotPanics(
		func() {
			require.NoError(EndBlockAndCommit(db, 7))
		},
	)
}

func TestEndBlockAndCommit_ReportsFailures(t *testing.T) {
	const injectedString = "injected error"
	injectedErr := errors.New(injectedString)
	tests := map[string]struct {
		setup   func(db *state.MockStateDB, staged *carmen.MockStagedBlock)
		wantErr string
	}{
		"EndBlock fails": {
			setup: func(db *state.MockStateDB, _ *carmen.MockStagedBlock) {
				db.EXPECT().EndBlock(uint64(7)).Return(nil, injectedErr)
			},
			wantErr: injectedString,
		},
		"Nil staged block": {
			setup: func(db *state.MockStateDB, _ *carmen.MockStagedBlock) {
				db.EXPECT().EndBlock(uint64(7)).Return(nil, nil)
			},
			wantErr: "StateDB returned no staged block for block 7",
		},
		"Commit fails": {
			setup: func(db *state.MockStateDB, staged *carmen.MockStagedBlock) {
				db.EXPECT().EndBlock(uint64(7)).Return(staged, nil)
				staged.EXPECT().Commit().Return(nil, injectedErr)
			},
			wantErr: injectedString,
		},
		"Wait fails": {
			setup: func(db *state.MockStateDB, staged *carmen.MockStagedBlock) {
				done := make(chan error, 1)
				done <- injectedErr
				db.EXPECT().EndBlock(uint64(7)).Return(staged, nil)
				staged.EXPECT().Commit().Return(carmen.NewWaitHandle(done), nil)
			},
			wantErr: injectedString,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := state.NewMockStateDB(ctrl)
			staged := carmen.NewMockStagedBlock(ctrl)
			test.setup(db, staged)

			err := EndBlockAndCommit(db, 7)
			require.Error(t, err)
			require.ErrorContains(t, err, test.wantErr)
		})
	}
}

func TestCarmenStagedBlock_Commit_DelegatesToWrappedType(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	staged := carmen.NewMockStagedBlock(ctrl)
	handle := carmen.NewWaitHandle(nil)
	staged.EXPECT().Commit().Return(handle, nil)

	db := carmen.NewMockStateDB(ctrl)
	db.EXPECT().EndBlock(uint64(123)).Return(staged, nil)
	state := &CarmenStateDB{db: db, committable: true}

	block, err := state.EndBlock(123)
	require.NoError(err)
	require.IsType(&CarmenStagedBlock{}, block)

	got, err := block.Commit()
	require.NoError(err)
	require.Same(handle, got)
}

func TestCarmenStagedBlock_Rollback_FailsWithError(t *testing.T) {
	require := require.New(t)
	ctrl := gomock.NewController(t)

	staged := carmen.NewMockStagedBlock(ctrl)
	db := carmen.NewMockStateDB(ctrl)
	db.EXPECT().EndBlock(uint64(123)).Return(staged, nil)
	state := &CarmenStateDB{db: db, committable: true}

	block, err := state.EndBlock(123)
	require.NoError(err)
	require.IsType(&CarmenStagedBlock{}, block)

	err = block.Rollback()
	require.ErrorContains(err, "rollback is not supported")
}

func TestCarmenStateDB_AddLog_ForwardsLogAndReportsAssignedIndexToCaller(t *testing.T) {
	tests := map[string]struct {
		log           *types.Log
		assignedIndex uint
	}{
		"first log of block": {
			log:           &types.Log{Address: common.Address{1}},
			assignedIndex: 0,
		},
		"later log of block": {
			log:           &types.Log{Address: common.Address{2}},
			assignedIndex: 7,
		},
		"large index": {
			log:           &types.Log{Address: common.Address{3}},
			assignedIndex: 1 << 20,
		},
		"log with topics and data": {
			log: &types.Log{
				Address: common.Address{4},
				Topics:  []common.Hash{{1}, {2}, {3}},
				Data:    []byte{4, 5, 6},
			},
			assignedIndex: 3,
		},
		"log without topics and data": {
			log:           &types.Log{Address: common.Address{5}},
			assignedIndex: 1,
		},
		"stale index set by caller is overwritten": {
			log:           &types.Log{Address: common.Address{6}, Index: 99},
			assignedIndex: 2,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			ctrl := gomock.NewController(t)
			db := carmen.NewMockVmStateDB(ctrl)

			want := *test.log
			want.Index = test.assignedIndex

			// Carmen assigns the index to the log it is handed, which is not
			// the log object owned by the caller.
			db.EXPECT().AddLog(gomock.Any()).Do(func(log *cc.Log) {
				require.Equal(cc.Address(want.Address), log.Address)
				require.Equal(want.Data, log.Data)
				require.Len(log.Topics, len(want.Topics))
				for i, topic := range want.Topics {
					require.Equal(cc.Hash(topic), log.Topics[i])
				}
				log.Index = test.assignedIndex
			})

			state := &CarmenStateDB{db: db}
			state.AddLog(test.log)

			require.Equal(&want, test.log)
		})
	}
}

func TestCarmenStateDB_EndTransaction_PassesTheRevisionToCarmen(t *testing.T) {
	tests := map[string]struct {
		rules params.Rules
		want  carmen.Revision
	}{
		"before Amsterdam":  {rules: params.Rules{}, want: carmen.CANCUN},
		"from Amsterdam on": {rules: params.Rules{IsAmsterdam: true}, want: carmen.AMSTERDAM},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			db := carmen.NewMockVmStateDB(ctrl)
			db.EXPECT().EndTransaction(test.want)
			state := &CarmenStateDB{db: db}

			state.EndTransaction(test.rules)
		})
	}
}

func TestCarmenStateDB_SelfDestruct_KeepsTheBalanceFromAmsterdamOn(t *testing.T) {
	contract := common.Address{1}
	key := common.Hash{2}
	tests := map[string]struct {
		rules       params.Rules
		wantExists  bool
		wantBalance uint64
	}{
		"before Amsterdam":  {rules: params.Rules{}},
		"from Amsterdam on": {rules: params.Rules{IsAmsterdam: true}, wantExists: true, wantBalance: 17},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			state := newInMemoryCarmenStateDB(t)

			state.BeginBlock(1)
			state.CreateAccount(contract)
			state.CreateContract(contract)
			state.SetNonce(contract, 1, tracing.NonceChangeUnspecified)
			state.SetCode(contract, []byte{1, 2, 3}, tracing.CodeChangeUnspecified)
			state.SetState(contract, key, common.Hash{3})
			state.AddBalance(contract, uint256.NewInt(12), tracing.BalanceChangeUnspecified)
			state.SelfDestruct(contract)
			state.AddBalance(contract, uint256.NewInt(5), tracing.BalanceChangeUnspecified)
			state.EndTransaction(test.rules)
			require.NoError(EndBlockAndCommit(state, 1))

			require.Equal(test.wantExists, state.Exist(contract))
			require.Equal(uint256.NewInt(test.wantBalance), state.GetBalance(contract))
			require.Zero(state.GetNonce(contract))
			require.Empty(state.GetCode(contract))
			require.Equal(common.Hash{}, state.GetState(contract, key))
		})
	}
}

func TestCarmenStateDB_RevertToInterTxSnapshot_RevertsABalanceOnlyAccountFromAmsterdamOn(t *testing.T) {
	require := require.New(t)
	contract := common.Address{1}
	state := newInMemoryCarmenStateDB(t)

	state.BeginBlock(1)
	snapshot := state.InterTxSnapshot()
	state.CreateAccount(contract)
	state.CreateContract(contract)
	state.AddBalance(contract, uint256.NewInt(12), tracing.BalanceChangeUnspecified)
	state.SelfDestruct(contract)
	state.EndTransaction(params.Rules{IsAmsterdam: true})
	require.True(state.Exist(contract))

	state.RevertToInterTxSnapshot(snapshot)
	require.NoError(EndBlockAndCommit(state, 1))

	require.False(state.Exist(contract))
	require.True(state.GetBalance(contract).IsZero())
}

func TestCarmenStateDB_SetStorage_ReplacesTheStorageAndKeepsTheAccount(t *testing.T) {
	addr := common.Address{1}
	oldKey, newKey := common.Hash{2}, common.Hash{3}
	code := []byte{1, 2, 3}
	tests := map[string]params.Rules{
		"before Amsterdam":  {},
		"from Amsterdam on": {IsAmsterdam: true},
	}
	for name, rules := range tests {
		t.Run(name, func(t *testing.T) {
			require := require.New(t)
			state := newInMemoryCarmenStateDB(t)

			state.BeginBlock(1)
			state.CreateAccount(addr)
			state.AddBalance(addr, uint256.NewInt(100), tracing.BalanceChangeUnspecified)
			state.SetNonce(addr, 3, tracing.NonceChangeUnspecified)
			state.SetCode(addr, code, tracing.CodeChangeUnspecified)
			state.SetState(addr, oldKey, common.Hash{4})
			state.EndTransaction(rules)

			state.SetStorage(addr, map[common.Hash]common.Hash{newKey: {5}})
			state.EndTransaction(rules)
			require.NoError(EndBlockAndCommit(state, 1))

			require.Equal(uint256.NewInt(100), state.GetBalance(addr))
			require.Equal(uint64(3), state.GetNonce(addr))
			require.Equal(code, state.GetCode(addr))
			require.Equal(common.Hash{}, state.GetState(addr, oldKey))
			require.Equal(common.Hash{5}, state.GetState(addr, newKey))
		})
	}
}
