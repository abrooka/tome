package meta

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/abrooka/tome/internal/hash"
)

// canonicalBytes re-encodes v as compact JSON with object keys sorted. The
// intermediate decode uses json.Number so 64-bit integers survive unchanged.
func canonicalBytes(v any) ([]byte, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var tree any
	if err := dec.Decode(&tree); err != nil {
		return nil, fmt.Errorf("decode json: %w", err)
	}

	return json.Marshal(tree)
}

func encode(v any) ([]byte, string, error) {
	data, err := canonicalBytes(v)
	if err != nil {
		return nil, "", err
	}
	return data, hash.Bytes(data), nil
}
