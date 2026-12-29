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

package gossip

import (
	"bytes"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/0xsoniclabs/sonic/eventcheck"
	"github.com/0xsoniclabs/sonic/eventcheck/gaspowercheck"
	"github.com/0xsoniclabs/sonic/eventcheck/parentscheck"
	"github.com/0xsoniclabs/sonic/eventcheck/proposalcheck"
	"github.com/0xsoniclabs/sonic/gossip/topology"
	"github.com/0xsoniclabs/sonic/inter"
	parentscheckbase "github.com/Fantom-foundation/lachesis-base/eventcheck/parentscheck"
	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/inter/idx"
	"github.com/Fantom-foundation/lachesis-base/inter/pos"
	"github.com/Fantom-foundation/lachesis-base/utils/cachescale"
	"github.com/Fantom-foundation/lachesis-base/utils/datasemaphore"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/forkid"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/p2p"
	"github.com/ethereum/go-ethereum/p2p/discover/discfilter"
	"github.com/ethereum/go-ethereum/p2p/enode"
	"github.com/ethereum/go-ethereum/p2p/enr"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestValidateEventPropertiesDependingOnParents(t *testing.T) {

	tests := map[string]struct {
		modify   func(*inter.MutableEventPayload)
		expected error
	}{
		"valid event": {
			modify: func(event *inter.MutableEventPayload) {},
		},
		"parents check violation": {
			modify: func(event *inter.MutableEventPayload) {
				event.SetLamport(2)
			},
			expected: parentscheckbase.ErrWrongLamport,
		},
		"gas power check violation": {
			modify: func(event *inter.MutableEventPayload) {
				event.SetGasPowerLeft(inter.GasPowerLeft{
					Gas: [inter.GasPowerConfigs]uint64{1000, 2000},
				})
			},
			expected: gaspowercheck.ErrWrongGasPowerLeft,
		},
		"proposal check violation": {
			modify: func(event *inter.MutableEventPayload) {
				event.SetVersion(3)
				event.SetPayload(inter.Payload{
					ProposalSyncState: inter.ProposalSyncState{
						LastSeenProposalTurn: 75,
					},
				})
			},
			expected: proposalcheck.ErrSyncStateProgressionWithoutProposal,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {

			ctrl := gomock.NewController(t)
			gasPowerCheckReader := gaspowercheck.NewMockReader(ctrl)
			proposalCheckReader := proposalcheck.NewMockReader(ctrl)

			checkers := &eventcheck.Checkers{
				Parentscheck:  parentscheck.New(),
				Gaspowercheck: gaspowercheck.New(gasPowerCheckReader),
				Proposalcheck: proposalcheck.New(proposalCheckReader),
			}

			epoch := idx.Epoch(12)

			creator := idx.ValidatorID(1)
			validatorsBuilder := pos.ValidatorsBuilder{}
			validatorsBuilder.Set(creator, pos.Weight(100))
			validators := validatorsBuilder.Build()

			// Create a parent event.
			builder := inter.MutableEventPayload{}
			builder.SetEpoch(epoch)
			builder.SetCreator(creator)
			builder.SetSeq(1)
			parent := builder.Build()

			// Create the event to be tested.
			builder = inter.MutableEventPayload{}
			builder.SetEpoch(epoch)
			builder.SetCreator(creator)
			builder.SetLamport(1)
			builder.SetSeq(2)
			builder.SetCreationTime(1)
			builder.SetParents([]hash.Event{parent.ID()})

			test.modify(&builder)

			event := builder.Build()

			// Set up the validation context.
			validationContext := &gaspowercheck.ValidationContext{
				Epoch:           epoch,
				Validators:      validators,
				ValidatorStates: []gaspowercheck.ValidatorState{{}},
			}
			gasPowerCheckReader.EXPECT().GetValidationContext().Return(validationContext).AnyTimes()

			proposalCheckReader.EXPECT().GetEventPayload(gomock.Any()).Return(inter.Payload{}).AnyTimes()

			// Run the actual check.
			require.ErrorIs(t, validateEventPropertiesDependingOnParents(
				checkers,
				event,
				[]inter.EventI{parent},
			), test.expected)
		})
	}
}

func TestHandleMsgEventsStreamResponse(t *testing.T) {
	h, err := makeFuzzedHandler(t)
	require.NoError(t, err)

	peerCfg := DefaultPeerCacheConfig(cachescale.Identity)
	makeTestPeer := func(rw p2p.MsgReadWriter) *peer {
		return newPeer(1, p2p.NewPeer(randomID(), "test-peer", []p2p.Cap{}), rw, peerCfg)
	}
	sendChunk := func(chunk dagChunk) error {
		encoded, err := rlp.EncodeToBytes(chunk)
		require.NoError(t, err)
		msg := &p2p.Msg{
			Code:    EventsStreamResponse,
			Size:    uint32(len(encoded)),
			Payload: bytes.NewReader(encoded),
		}
		return h.handleMsg(makeTestPeer(&fuzzMsgReadWriter{msg}))
	}

	t.Run("empty chunk with Done=false is rejected", func(t *testing.T) {
		err := sendChunk(dagChunk{SessionID: 1, Done: false})
		require.Error(t, err)
	})

	t.Run("empty chunk with Done=true is accepted", func(t *testing.T) {
		err := sendChunk(dagChunk{SessionID: 1, Done: true})
		require.NoError(t, err)
	})

	t.Run("chunk with IDs and Done=false is accepted", func(t *testing.T) {
		err := sendChunk(dagChunk{SessionID: 1, Done: false, IDs: hash.Events{hash.Event{}}})
		require.NoError(t, err)
	})

	t.Run("chunk with IDs and Done=true is accepted", func(t *testing.T) {
		err := sendChunk(dagChunk{SessionID: 1, Done: true, IDs: hash.Events{hash.Event{}}})
		require.NoError(t, err)
	})
}

func TestHandleMsg_EndPointUpdate_LimitsEnodeSize(t *testing.T) {
	h, err := makeFuzzedHandler(t)
	require.NoError(t, err)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	id := enode.PubkeyToIDV4(&key.PublicKey)
	sendEndPoint := func(enode string) (*peer, error) {
		p := newPeerWithMessage(t, id, EndPointUpdateMsg, enode)
		return p, h.handleMsg(p)
	}

	t.Run("record of a real node is accepted", func(t *testing.T) {
		// Build the record the same way as the P2P server of a running node,
		// reachable over both IPv4 and IPv6, and with further entries in common
		// use on Ethereum networks, to get a long but realistic record.
		db, err := enode.OpenDB("")
		require.NoError(t, err)
		defer db.Close()
		local := enode.NewLocalNode(db, key)
		local.SetStaticIP(net.ParseIP("203.0.113.10"))
		local.SetStaticIP(net.ParseIP("2001:db8::10"))
		local.SetFallbackUDP(5050)
		local.Set(enr.TCP(5050))
		local.Set(enr.TCP6(5050))
		local.Set(enr.UDP6(5050))
		forkID := forkid.ID{Hash: [4]byte{1, 2, 3, 4}, Next: 1_800_000_000}
		local.Set(enrEntry{ForkID: forkID})
		local.Set(enr.WithEntry("eth", []forkid.ID{forkID}))
		local.Set(enr.WithEntry("snap", []string{}))
		local.Set(enr.WithEntry("client", []string{"Sonic", "v2.2.10"})) // EIP-7636
		node := local.Node()

		p, err := sendEndPoint(node.String())
		require.NoError(t, err)
		info := p.endPoint.Load()
		require.NotNil(t, info)
		require.Equal(t, node.String(), info.enode.String())
	})

	t.Run("size limit is exact", func(t *testing.T) {
		node := enode.NewV4(&key.PublicKey, nil, 5050, 5050)
		limit := 512 // not maxEnodeLength, so that changing it fails this test
		overhead := len(node.WithHostname("a").String()) - 1

		p, err := sendEndPoint(node.WithHostname(strings.Repeat("a", limit-overhead)).String())
		require.NoError(t, err)
		require.NotNil(t, p.endPoint.Load())

		p, err = sendEndPoint(node.WithHostname(strings.Repeat("a", limit-overhead+1)).String())
		require.ErrorContains(t, err, errorToString[ErrMsgTooLarge])
		require.Nil(t, p.endPoint.Load())
	})
}

func TestHandleMsg_EndPointUpdate_IgnoresEndPointOfAnotherNode(t *testing.T) {
	h, err := makeFuzzedHandler(t)
	require.NoError(t, err)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	other := enode.NewV4(&key.PublicKey, net.IPv4(127, 0, 0, 1), 5050, 5050)

	p := newPeerWithMessage(t, randomID(), EndPointUpdateMsg, other.String())
	require.NoError(t, h.handleMsg(p))
	require.Nil(t, p.endPoint.Load())
}

func TestHandleMsg_PeerInfos_SkipsOversizedEnodes(t *testing.T) {
	// The handler is not started, as its loops would race for the advisor.
	config := DefaultConfig(cachescale.Identity)
	advisor := &recordingAdvisor{}
	h := &handler{
		config:            config,
		msgSemaphore:      datasemaphore.New(config.Protocol.MsgsSemaphoreLimit, nil),
		connectionAdvisor: advisor,
	}
	key, err := crypto.GenerateKey()
	require.NoError(t, err)

	node := enode.NewV4(&key.PublicKey, nil, 5050, 5050)
	limit := 512 // not maxEnodeLength, so that changing it fails this test
	overhead := len(node.WithHostname("a").String()) - 1
	longest := node.WithHostname(strings.Repeat("a", limit-overhead)).String()
	tooLong := node.WithHostname(strings.Repeat("a", limit-overhead+1)).String()

	p := newPeerWithMessage(t, randomID(), PeerInfosMsg, peerInfoMsg{
		Peers: []peerInfo{{Enode: tooLong}, {Enode: longest}},
	})
	require.NoError(t, h.handleMsg(p))
	require.Len(t, advisor.reported, 1)
	require.Equal(t, longest, advisor.reported[0].String())
}

// newPeerWithMessage creates a peer from which the given message can be read.
func newPeerWithMessage(t *testing.T, id enode.ID, code uint64, payload any) *peer {
	t.Helper()
	encoded, err := rlp.EncodeToBytes(payload)
	require.NoError(t, err)
	rw := &fuzzMsgReadWriter{&p2p.Msg{
		Code:    code,
		Size:    uint32(len(encoded)),
		Payload: bytes.NewReader(encoded),
	}}
	return newPeer(_Sonic_65, p2p.NewPeer(id, "test-peer", []p2p.Cap{}), rw,
		DefaultPeerCacheConfig(cachescale.Identity))
}

// recordingAdvisor keeps the last list of peers reported to it.
type recordingAdvisor struct {
	topology.ConnectionAdvisor
	reported []*enode.Node
}

func (a *recordingAdvisor) UpdatePeers(_ enode.ID, peers []*enode.Node) {
	a.reported = peers
}

// TestHandlePanicRecovery verifies that a panic anywhere inside handle()'s
// message loop is caught by its defer/recover and returned as an error,
// disconnecting only the offending peer rather than crashing the node.
func TestHandlePanicRecovery(t *testing.T) {
	h, err := makeFuzzedHandler(t)
	require.NoError(t, err)

	peerCfg := DefaultPeerCacheConfig(cachescale.Identity)
	rw := &handshakeThenPanicReadWriter{
		networkID: h.NetworkID,
		genesis:   common.Hash(h.store.GetGenesisID()),
		version:   1,
	}
	// Peer name must contain "sonic" or "opera" to not be rejected as useless
	// by isUseless() before the message loop is even reached.
	p := newPeer(1, p2p.NewPeer(randomID(), "Sonic/v1.0.0-test/linux-amd64/go1.25", []p2p.Cap{}), rw, peerCfg)

	err = h.handle(p)
	require.ErrorContains(t, err, "panic while handling peer")
}

func TestHandlePeerInputResilience(t *testing.T) {
	h, err := makeFuzzedHandler(t)
	require.NoError(t, err)

	peerCfg := DefaultPeerCacheConfig(cachescale.Identity)
	newTestPeer := func(rw p2p.MsgReadWriter) *peer {
		return newPeer(
			1,
			p2p.NewPeer(randomID(), "Sonic/resilience-test", []p2p.Cap{}),
			rw,
			peerCfg,
		)
	}

	makeMsg := func(code uint64, payload interface{}) *p2p.Msg {
		t.Helper()
		if payload == nil {
			return &p2p.Msg{Code: code, Size: 0, Payload: bytes.NewReader(nil)}
		}
		encoded, err := rlp.EncodeToBytes(payload)
		require.NoError(t, err)
		return &p2p.Msg{Code: code, Size: uint32(len(encoded)), Payload: bytes.NewReader(encoded)}
	}

	handshake := makeMsg(HandshakeMsg, &handshakeData{
		ProtocolVersion: 1,
		NetworkID:       h.NetworkID,
		Genesis:         common.Hash(h.store.GetGenesisID()),
	})

	tests := []struct {
		name            string
		steps           []readStep
		wantErrContains string
	}{
		{
			name: "invalid handshake code as first message",
			steps: []readStep{
				{msg: makeMsg(ProgressMsg, &PeerProgress{})},
			},
			wantErrContains: "No status message",
		},
		{
			name: "invalid handshake payload",
			steps: []readStep{
				{msg: &p2p.Msg{Code: HandshakeMsg, Size: 1, Payload: bytes.NewReader([]byte{0xff})}},
			},
			wantErrContains: "Invalid message",
		},
		{
			name: "successful handshake then malformed events payload",
			steps: []readStep{
				{msg: handshake},
				{msg: &p2p.Msg{Code: EventsMsg, Size: 1, Payload: bytes.NewReader([]byte{0xff})}},
			},
			wantErrContains: "Invalid message",
		},
		{
			name: "successful handshake then events containing nil event pointer",
			steps: []readStep{
				{msg: handshake},
				{msg: makeMsg(EventsMsg, inter.EventPayloads{nil})},
			},
			wantErrContains: "Invalid message",
		},
		{
			name: "successful handshake then event stream response with nil event pointer",
			steps: []readStep{
				{msg: handshake},
				{msg: makeMsg(EventsStreamResponse, dagChunk{SessionID: 1, Events: inter.EventPayloads{nil}})},
			},
			wantErrContains: "Invalid message",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rw := &scriptedReadWriter{steps: tc.steps}
			p := newTestPeer(rw)

			var gotErr error
			require.NotPanics(t, func() {
				gotErr = h.handle(p)
			})
			require.Error(t, gotErr)
			if tc.wantErrContains != "" {
				require.ErrorContains(t, gotErr, tc.wantErrContains)
			}
		})
	}
}

type readStep struct {
	msg *p2p.Msg
	err error
}

type scriptedReadWriter struct {
	mu    sync.Mutex
	steps []readStep
	pos   int
}

func (rw *scriptedReadWriter) ReadMsg() (p2p.Msg, error) {
	rw.mu.Lock()
	defer rw.mu.Unlock()

	if rw.pos >= len(rw.steps) {
		return p2p.Msg{}, io.EOF
	}
	step := rw.steps[rw.pos]
	rw.pos++
	if step.err != nil {
		return p2p.Msg{}, step.err
	}
	if step.msg == nil {
		return p2p.Msg{}, io.EOF
	}
	return *step.msg, nil
}

func (rw *scriptedReadWriter) WriteMsg(p2p.Msg) error {
	return nil
}

// handshakeThenPanicReadWriter satisfies p2p.MsgReadWriter. It returns a valid
// HandshakeMsg on the first ReadMsg call so that peer.Handshake() succeeds,
// then panics on subsequent calls to simulate a bug triggered by peer input.
type handshakeThenPanicReadWriter struct {
	networkID uint64
	genesis   common.Hash
	version   uint

	mu        sync.Mutex
	readCount int
}

func (rw *handshakeThenPanicReadWriter) ReadMsg() (p2p.Msg, error) {
	rw.mu.Lock()
	n := rw.readCount
	rw.readCount++
	rw.mu.Unlock()

	if n == 0 {
		encoded, err := rlp.EncodeToBytes(&handshakeData{
			ProtocolVersion: uint32(rw.version),
			NetworkID:       rw.networkID,
			Genesis:         rw.genesis,
		})
		if err != nil {
			panic(err)
		}
		return p2p.Msg{
			Code:    HandshakeMsg,
			Size:    uint32(len(encoded)),
			Payload: bytes.NewReader(encoded),
		}, nil
	}

	panic("simulated peer-input panic")
}

func (rw *handshakeThenPanicReadWriter) WriteMsg(p2p.Msg) error {
	return nil
}

func TestUnregisterPeer_DiscardsReportButKeepsPeerKnown(t *testing.T) {
	env := newTestEnv(2, 1, t)
	defer func() { require.NoError(t, env.Close()) }()
	h := env.handler
	left, other := &peer{Peer: newTestP2PPeer()}, newTestP2PPeer()
	require.NoError(t, h.peers.RegisterPeer(left))
	h.connectionAdvisor.UpdatePeers(left.ID(), []*enode.Node{other.Node()})
	h.connectionAdvisor.UpdatePeers(other.ID(), nil)
	require.NotNil(t, h.connectionAdvisor.GetRedundantPeerSuggestion())

	h.unregisterPeer(left.id)
	require.Nil(t, h.connectionAdvisor.GetRedundantPeerSuggestion())

	h.connectionAdvisor.UpdatePeers(other.ID(), []*enode.Node{left.Node()})
	require.Nil(t, h.connectionAdvisor.GetNewPeerSuggestion())
}

func TestIsUseless(t *testing.T) {
	validEnode := enode.MustParse("enode://3f4306c065eaa5d8079e17feb56c03a97577e67af3c9c17496bb8916f102f1ff603e87d2a4ebfa0a2f70b780b85db212618857ea4e9627b24a9b0dd2faeb826e@127.0.0.1:5050")
	sonicName := "Sonic/v1.0.0-a-61af51c2-1715085138/linux-amd64/go1.21.7"
	operaName := "go-opera/v1.1.2-rc.6-8e84c9dc-1688013329/linux-amd64/go1.19.11"
	invalidName := "bot"

	discfilter.Enable()
	if isUseless(validEnode, sonicName) {
		t.Errorf("sonic peer reported as useless")
	}
	if isUseless(validEnode, operaName) {
		t.Errorf("opera peer reported as useless")
	}
	if !isUseless(validEnode, invalidName) {
		t.Errorf("invalid peer not reported as useless")
	}
	if !isUseless(validEnode, operaName) {
		t.Errorf("peer not banned after marking as useless")
	}
}

func TestPeerInfoCollectionLoop_PassesProtectedPeersToAdvisor(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &peer{Peer: newTestP2PPeer(), rw: &testSession{}}
		advisor := &advisorStub{}
		h := &handler{
			config:            DefaultConfig(cachescale.Identity),
			peers:             newPeerSet(),
			connectionAdvisor: advisor,
		}
		require.NoError(t, h.peers.RegisterPeer(p))

		stop := make(chan struct{})
		h.loopsWg.Add(1)
		go h.peerInfoCollectionLoop(stop)
		time.Sleep(h.config.Protocol.PeerInfoCollectionPeriod)
		synctest.Wait()
		close(stop)

		require.Equal(t, []enode.ID{p.ID()}, advisor.protected)
	})
}

// advisorStub records the protected peers it is asked to not suggest.
type advisorStub struct {
	topology.ConnectionAdvisor
	protected []enode.ID
}

func (a *advisorStub) GetNewPeerSuggestion() *enode.Node { return &enode.Node{} }

func (a *advisorStub) GetRedundantPeerSuggestion(protected ...enode.ID) *enode.ID {
	a.protected = protected
	return nil
}

func TestProtectedPeers_SelectsTrustedStaticAndLongestConnectedPeers(t *testing.T) {
	tests := map[string]struct{ maxPeers, longestConnected int }{
		"at least one": {maxPeers: 5, longestConnected: 1},
		"ten percent":  {maxPeers: 50, longestConnected: 5},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			// Connected first, to check that they do not count as longest connected.
			peers := connectTrustedAndStaticPeer(t)
			for range test.longestConnected {
				peers = append(peers, &peer{Peer: newTestP2PPeer()})
			}
			newest := &peer{Peer: newTestP2PPeer()}
			peers = append([]*peer{newest}, peers...)

			protected := protectedPeers(peers, test.maxPeers)
			require.Len(t, protected, len(peers)-1)
			require.NotContains(t, protected, newest.ID())
		})
	}
}

// connectTrustedAndStaticPeer connects two p2p servers and returns the two ends
// of the connection: one sees a trusted peer, the other one a static peer.
func connectTrustedAndStaticPeer(t *testing.T) []*peer {
	t.Helper()

	connected := make(chan *p2p.Peer, 2)
	start := func() *p2p.Server {
		key, err := crypto.GenerateKey()
		require.NoError(t, err)
		server := &p2p.Server{Config: p2p.Config{
			PrivateKey:  key,
			MaxPeers:    1,
			NoDiscovery: true,
			ListenAddr:  "127.0.0.1:0",
			Protocols: []p2p.Protocol{{
				Run: func(p *p2p.Peer, rw p2p.MsgReadWriter) error {
					connected <- p
					_, err := rw.ReadMsg() // blocks until the server stops
					return err
				},
			}},
		}}
		require.NoError(t, server.Start())
		t.Cleanup(server.Stop)
		return server
	}

	listener, dialer := start(), start()
	listener.AddTrustedPeer(dialer.Self())
	dialer.AddPeer(listener.Self())
	return []*peer{{Peer: <-connected}, {Peer: <-connected}}
}
