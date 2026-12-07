package types

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// asJSONBytes normalizes a sql.Scanner source value ([]byte from PostgreSQL JSONB
// or string from SQLite TEXT) into raw JSON bytes.
// Returns (nil, false, nil) when value is nil or empty/whitespace-only, and an
// error on unexpected source types so callers never silently drop stored data.
func asJSONBytes(value any) ([]byte, bool, error) {
	if value == nil {
		return nil, false, nil
	}
	var raw []byte
	switch v := value.(type) {
	case []byte:
		raw = v
	case string:
		raw = []byte(v)
	default:
		return nil, false, fmt.Errorf("unsupported JSON scan source type %T", value)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, false, nil
	}
	return raw, true, nil
}

// scanJSONValue unmarshals a SQL JSONB/TEXT value into dst when non-empty.
func scanJSONValue(value any, dst any) error {
	raw, ok, err := asJSONBytes(value)
	if err != nil || !ok {
		return err
	}
	return json.Unmarshal(raw, dst)
}
