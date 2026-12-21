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
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

// ResultSchemas holds the compiled JSON schema of the result of every method of
// an OpenRPC document, keyed by method name.
type ResultSchemas map[string]*jsonschema.Schema

// LoadResultSchemas reads the OpenRPC document of the execution-apis repository
// (openrpc.json) and compiles the result schema of every method it defines.
//
// This mirrors what the repository's own checker does with the same document:
// parseSpec reads the result content descriptor of each method
// (tools/cmd/speccheck/spec.go) and validate compiles its schema as JSON Schema
// draft 2019-09 (tools/cmd/speccheck/check.go). Only the result schemas are
// compiled here: the requests of this suite are the recorded ones, so
// validating them would test the vectors rather than Sonic.
func LoadResultSchemas(path string) (ResultSchemas, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the OpenRPC document: %w", err)
	}
	var doc struct {
		Methods []struct {
			Name   string `json:"name"`
			Result struct {
				Schema map[string]any `json:"schema"`
			} `json:"result"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parsing the OpenRPC document: %w", err)
	}
	if len(doc.Methods) == 0 {
		return nil, fmt.Errorf("the OpenRPC document %s defines no methods", path)
	}

	schemas := make(ResultSchemas)
	for _, method := range doc.Methods {
		// A method without a result schema is left out rather than reported: it
		// cannot be validated, and Validate says so.
		if method.Result.Schema == nil {
			continue
		}
		// Force draft 2019-09, as the execution-apis checker does.
		method.Result.Schema["$schema"] = "https://json-schema.org/draft/2019-09/schema"
		encoded, err := json.Marshal(method.Result.Schema)
		if err != nil {
			return nil, fmt.Errorf("encoding the result schema of %s: %w", method.Name, err)
		}
		schemas[method.Name], err = jsonschema.CompileString(method.Name+".result", string(encoded))
		if err != nil {
			return nil, fmt.Errorf("compiling the result schema of %s: %w", method.Name, err)
		}
	}

	return schemas, nil
}

// Validate reports whether the given JSON-RPC result is valid according to the
// schema the specification defines for the method's result.
//
// A method the document does not describe, or describes without a result
// schema, cannot be validated; that is reported as an error so that a vector is
// never silently left unchecked.
func (s ResultSchemas) Validate(method string, result json.RawMessage) error {
	schema, found := s[method]
	if !found {
		return fmt.Errorf("the OpenRPC document defines no result schema for %s", method)
	}
	var value interface{}
	if err := json.Unmarshal(result, &value); err != nil {
		return fmt.Errorf("parsing the result of %s: %w", method, err)
	}
	if err := schema.Validate(value); err != nil {
		// The default rendering of a validation error names one violation. The
		// verbose one lists them all, which matters here: a response can break
		// the specification in several places at once.
		var validation *jsonschema.ValidationError
		if errors.As(err, &validation) {
			return fmt.Errorf("the result does not match the specification:\n%#v", validation)
		}
		return fmt.Errorf("the result does not match the specification: %w", err)
	}
	return nil
}
