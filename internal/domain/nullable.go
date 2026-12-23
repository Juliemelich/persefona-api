package domain

import (
	"bytes"
	"encoding/json"
)

// NullableString is a PATCH field that tells a missing field (Set false)
// from an explicit null (Set true, Value nil) and a string value.
type NullableString struct {
	Set   bool
	Value *string
}

// UnmarshalJSON is called only for fields present in the body.
func (n *NullableString) UnmarshalJSON(b []byte) error {
	n.Set = true
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		n.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	n.Value = &s
	return nil
}

// MarshalJSON writes the value or null.
func (n NullableString) MarshalJSON() ([]byte, error) {
	if n.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*n.Value)
}
