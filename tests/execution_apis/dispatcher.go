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

package execution_apis

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/ethereum/go-ethereum/rpc"
)

// Dispatcher serves raw JSON-RPC requests from an in-process RPC server.
type Dispatcher struct {
	server *rpc.Server
}

// NewDispatcher creates a new Dispatcher with the given RPC APIs registered.
func NewDispatcher(apis []rpc.API) (*Dispatcher, error) {
	server := rpc.NewServer()
	for _, api := range apis {
		if err := server.RegisterName(api.Namespace, api.Service); err != nil {
			return nil, fmt.Errorf("registering %s API: %w", api.Namespace, err)
		}
	}
	return &Dispatcher{server: server}, nil
}

// Call sends a raw JSON-RPC request through the server's HTTP handler, as a node
// serves it, and returns the raw response.
func (d *Dispatcher) Call(ctx context.Context, request json.RawMessage) (json.RawMessage, error) {
	httpRequest := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", bytes.NewReader(request))
	httpRequest.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	d.server.ServeHTTP(recorder, httpRequest)
	if recorder.Code != http.StatusOK {
		return nil, fmt.Errorf("HTTP status %d: %s", recorder.Code, recorder.Body)
	}
	return recorder.Body.Bytes(), nil
}

// Close shuts down the dispatcher.
func (d *Dispatcher) Close() {
	d.server.Stop()
}
