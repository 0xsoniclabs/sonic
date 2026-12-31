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
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Fantom-foundation/lachesis-base/hash"
	"github.com/Fantom-foundation/lachesis-base/utils/cachescale"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/p2p"
	"github.com/ethereum/go-ethereum/p2p/enode"
	"github.com/ethereum/go-ethereum/p2p/enr"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/stretchr/testify/require"
)

func TestHandleMsg_SlowReadingPeersDoNotBlockOtherPeers(t *testing.T) {
	const numSlowPeers = 50 // the default peer limit

	// Requests within the limit block on the reply, larger ones are rejected.
	for size, tooLarge := range map[int]bool{maxSmallMsgSize: false, protocolMaxMsgSize: true} {
		t.Run(fmt.Sprintf("size=%d", size), func(t *testing.T) {
			h, err := makeFuzzedHandler(t)
			require.NoError(t, err)

			var wg sync.WaitGroup
			release := make(chan struct{})
			t.Cleanup(wg.Wait)
			t.Cleanup(func() { close(release) })

			// All messages share the padding to keep the memory usage low.
			request := make([]byte, size)
			request[0] = 0xc0 // empty RLP list
			writing := make(chan struct{}, numSlowPeers)
			returned := make(chan error, numSlowPeers)
			for range numSlowPeers {
				p := newMsgSizeTestPeer(t, &slowReader{
					fuzzMsgReadWriter: fuzzMsgReadWriter{newRawMsg(GetPeerInfosMsg, request)},
					writing:           writing,
					release:           release,
				})
				wg.Go(func() { returned <- h.handleMsg(p) })
			}

			// Wait until the slow peers hold as much as they can get.
			for range numSlowPeers {
				select {
				case <-writing:
					require.False(t, tooLarge, "oversized request was answered")
				case err := <-returned:
					require.True(t, tooLarge, "request was not answered: %v", err)
					require.ErrorContains(t, err, errorToString[ErrMsgTooLarge])
				case <-time.After(5 * time.Second):
					t.Fatal("slow peers exhausted the message semaphore")
				}
			}

			progress, err := rlp.EncodeToBytes(&PeerProgress{Epoch: 7})
			require.NoError(t, err)
			honest := newMsgSizeTestPeer(t, &fuzzMsgReadWriter{newRawMsg(ProgressMsg, progress)})
			done := make(chan error, 1)
			wg.Go(func() { done <- h.handleMsg(honest) })
			select {
			case err := <-done:
				require.NoError(t, err)
				require.EqualValues(t, 7, honest.GetProgress().Epoch)
			case <-time.After(5 * time.Second):
				t.Fatal("message of honest peer is blocked by slow peers")
			}
		})
	}
}

func TestHandleMsg_SizeLimitOfMessageTypeIsExact(t *testing.T) {
	h, err := makeFuzzedHandler(t)
	require.NoError(t, err)

	const KiB, MiB = 1024, 1024 * 1024
	limits := map[uint64]uint32{
		HandshakeMsg:         64 * KiB,
		ProgressMsg:          64 * KiB,
		EvmTxsMsg:            10 * MiB,
		NewEvmTxHashesMsg:    64 * KiB,
		GetEvmTxsMsg:         64 * KiB,
		NewEventIDsMsg:       64 * KiB,
		GetEventsMsg:         64 * KiB,
		EventsMsg:            10 * MiB,
		RequestEventsStream:  64 * KiB,
		EventsStreamResponse: 64 * KiB,
		GetPeerInfosMsg:      64 * KiB,
		PeerInfosMsg:         10 * MiB, // ignored above 1 MiB
		GetEndPointMsg:       64 * KiB,
		EndPointUpdateMsg:    64 * KiB,
	}
	require.Len(t, limits, EndPointUpdateMsg+1)

	for code, limit := range limits {
		for size, tooLarge := range map[uint32]bool{limit: false, limit + 1: true} {
			t.Run(fmt.Sprintf("code=%d/size=%d", code, size), func(t *testing.T) {
				msg := newRawMsg(code, make([]byte, size))
				err := h.handleMsg(newMsgSizeTestPeer(t, &fuzzMsgReadWriter{msg}))
				// Messages within the limit may still fail to decode.
				require.Equal(t, tooLarge, strings.Contains(fmt.Sprint(err), errorToString[ErrMsgTooLarge]))
			})
		}
	}
}

func TestHandleMsg_OversizedPeerInfosAreIgnored(t *testing.T) {
	h, err := makeFuzzedHandler(t)
	require.NoError(t, err)

	// The payload is not a valid message, so an error shows that it was decoded.
	handle := func(size int) error {
		msg := newRawMsg(PeerInfosMsg, make([]byte, size))
		return h.handleMsg(newMsgSizeTestPeer(t, &fuzzMsgReadWriter{msg}))
	}
	require.ErrorContains(t, handle(maxPeerInfosMsgSize), errorToString[ErrDecode])
	require.NoError(t, handle(maxPeerInfosMsgSize+1))
	require.NoError(t, handle(protocolMaxMsgSize))
}

func TestHandleMsg_OversizedEndPointsAreIgnored(t *testing.T) {
	h, err := makeFuzzedHandler(t)
	require.NoError(t, err)

	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	var record enr.Record
	record.Set(enr.IPv4{127, 0, 0, 1})
	record.Set(enr.TCP(5050))
	require.NoError(t, enode.SignV4(&record, key))
	node, err := enode.New(enode.ValidSchemes, &record)
	require.NoError(t, err)

	tests := map[string]struct {
		endPoint string
		stored   bool
	}{
		"IPv4":       {newEnodeURL(t, "127.0.0.1"), true},
		"IPv6":       {newEnodeURL(t, "[2001:db8::1]"), true},
		"DNS name":   {newEnodeURL(t, strings.Repeat("a", 253)), true},
		"ENR":        {node.String(), true},
		"at limit":   {newEnodeURLOfSize(t, maxEndPointSize), true},
		"over limit": {newEnodeURLOfSize(t, maxEndPointSize+1), false},
		// Escaping triples the size when the end-point is passed on.
		"over limit when escaped": {newEnodeURL(t, strings.Repeat("ü", 300)), false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			// Rejected end-points must be valid, so that only their size matters.
			var parsed enode.Node
			require.NoError(t, parsed.UnmarshalText([]byte(test.endPoint)))
			require.Equal(t, test.stored, len(parsed.String()) <= maxEndPointSize)

			previous := &peerEndPointInfo{}
			p := newMsgSizeTestPeer(t, &fuzzMsgReadWriter{newEndPointMsg(t, test.endPoint)})
			p.endPoint.Store(previous)
			require.NoError(t, h.handleMsg(p))
			if test.stored {
				require.Equal(t, test.endPoint, p.endPoint.Load().enode.String())
			} else {
				require.Same(t, previous, p.endPoint.Load())
			}
		})
	}
}

func TestHandleMsg_LargestPeerInfosReplyIsAccepted(t *testing.T) {
	h, err := makeFuzzedHandler(t)
	require.NoError(t, err)

	for range hardLimitItems + 1 {
		p := newMsgSizeTestPeer(t, &fuzzMsgReadWriter{newEndPointMsg(t, newEnodeURLOfSize(t, maxEndPointSize))})
		require.NoError(t, h.handleMsg(p))
		require.NoError(t, h.peers.RegisterPeer(p))
	}

	rw := &replyRecorder{fuzzMsgReadWriter: fuzzMsgReadWriter{newRawMsg(GetPeerInfosMsg, []byte{0xc0})}}
	require.NoError(t, h.handleMsg(newMsgSizeTestPeer(t, rw)))
	require.EqualValues(t, PeerInfosMsg, rw.reply.Code)
	require.LessOrEqual(t, rw.reply.Size, uint32(maxPeerInfosMsgSize))

	var infos peerInfoMsg
	require.NoError(t, rw.reply.Decode(&infos))
	require.Len(t, infos.Peers, hardLimitItems)
}

func TestMaxMsgSize_LargestValidMessagesFit(t *testing.T) {
	hashes := make([]common.Hash, hardLimitItems)
	ids := make(hash.Events, hardLimitItems)
	for i := range hardLimitItems {
		hashes[i] = common.MaxHash
		ids[i] = hash.Event(common.MaxHash)
	}
	infos := make([]peerInfo, hardLimitItems)
	for i := range infos {
		infos[i].Enode = strings.Repeat("a", maxEndPointSize)
	}

	tests := map[string]struct {
		code    uint64
		payload any
	}{
		"tx hashes":     {NewEvmTxHashesMsg, hashes},
		"tx request":    {GetEvmTxsMsg, hashes},
		"event IDs":     {NewEventIDsMsg, ids},
		"event request": {GetEventsMsg, ids},
		// The handler counts the chunk itself as an item.
		"stream response": {EventsStreamResponse, &dagChunk{SessionID: 1<<32 - 1, IDs: ids[1:]}},
		"peer infos":      {PeerInfosMsg, &peerInfoMsg{Peers: infos}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			encoded, err := rlp.EncodeToBytes(test.payload)
			require.NoError(t, err)
			require.LessOrEqual(t, len(encoded), int(maxMsgSize(test.code)))
		})
	}
}

func newRawMsg(code uint64, payload []byte) *p2p.Msg {
	return &p2p.Msg{Code: code, Size: uint32(len(payload)), Payload: bytes.NewReader(payload)}
}

func newEndPointMsg(t *testing.T, endPoint string) *p2p.Msg {
	encoded, err := rlp.EncodeToBytes(endPoint)
	require.NoError(t, err)
	return newRawMsg(EndPointUpdateMsg, encoded)
}

func newEnodeURL(t *testing.T, host string) string {
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	return fmt.Sprintf("enode://%x@%s:5050", crypto.FromECDSAPub(&key.PublicKey)[1:], host)
}

func newEnodeURLOfSize(t *testing.T, size int) string {
	return newEnodeURL(t, strings.Repeat("a", size-len(newEnodeURL(t, ""))))
}

func newMsgSizeTestPeer(t *testing.T, rw p2p.MsgReadWriter) *peer {
	p := newPeer(1, p2p.NewPeer(randomID(), "test-peer", nil), rw, DefaultPeerCacheConfig(cachescale.Identity))
	t.Cleanup(p.Close)
	return p
}

// replyRecorder is a peer that keeps the last reply it was sent.
type replyRecorder struct {
	fuzzMsgReadWriter
	reply p2p.Msg
}

func (rw *replyRecorder) WriteMsg(msg p2p.Msg) error {
	rw.reply = msg
	return nil
}

// slowReader is a peer that does not read replies until it is released.
type slowReader struct {
	fuzzMsgReadWriter
	writing chan<- struct{}
	release <-chan struct{}
}

func (rw *slowReader) WriteMsg(p2p.Msg) error {
	rw.writing <- struct{}{}
	<-rw.release
	return nil
}
