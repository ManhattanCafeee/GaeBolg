package db

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// JSONRaw stores raw JSON documents in MySQL JSON columns without external GORM datatypes dependency.
type JSONRaw json.RawMessage

// Value implements driver.Valuer. Empty slices persist as SQL NULL so MySQL JSON validation never rejects "".
func (j JSONRaw) Value() (driver.Value, error) {
	if len(j) == 0 {
		return nil, nil
	}
	return string(j), nil
}

// Scan implements sql.Scanner.
func (j *JSONRaw) Scan(value any) error {
	if value == nil {
		*j = nil
		return nil
	}
	switch v := value.(type) {
	case []byte:
		if len(v) == 0 {
			*j = nil
			return nil
		}
		cp := make([]byte, len(v))
		copy(cp, v)
		*j = JSONRaw(cp)
		return nil
	case string:
		if v == "" {
			*j = nil
			return nil
		}
		*j = JSONRaw([]byte(v))
		return nil
	default:
		return fmt.Errorf("db.JSONRaw: unsupported scan type %T", value)
	}
}

// MarshalJSON implements json.Marshaler.
func (j JSONRaw) MarshalJSON() ([]byte, error) {
	if len(j) == 0 {
		return []byte("null"), nil
	}
	return json.RawMessage(j).MarshalJSON()
}

// UnmarshalJSON implements json.Unmarshaler.
func (j *JSONRaw) UnmarshalJSON(data []byte) error {
	if j == nil {
		return fmt.Errorf("db.JSONRaw: UnmarshalJSON on nil pointer")
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	*j = JSONRaw(cp)
	return nil
}

// GormDataType informs GORM to generate a MySQL JSON column.
func (JSONRaw) GormDataType() string {
	return "json"
}
