package state

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// Encode is items as rows, each keyed by key (given the item and its index).
func Encode[T any](items []T, key func(i int, item T) string) ([]Row, error) {
	rows := make([]Row, 0, len(items))
	for i, item := range items {
		body, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		rows = append(rows, Row{Key: key(i, item), Body: body})
	}
	return rows, nil
}

// Decode is the records of rows, in their order.
func Decode[T any](rows []Row) ([]T, error) {
	out := make([]T, 0, len(rows))
	for _, r := range rows {
		var item T
		if err := json.Unmarshal(r.Body, &item); err != nil {
			return nil, fmt.Errorf("record %q: %w", r.Key, err)
		}
		out = append(out, item)
	}
	return out, nil
}

// EncodeMap is m as rows, one per entry, keyed by key(k), sorted by key.
func EncodeMap[K comparable, V any](m map[K]V, key func(K) string) ([]Row, error) {
	rows := make([]Row, 0, len(m))
	for k, v := range m {
		body, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		rows = append(rows, Row{Key: key(k), Body: body})
	}
	slices.SortFunc(rows, func(a, b Row) int {
		switch {
		case a.Key < b.Key:
			return -1
		case a.Key > b.Key:
			return 1
		}
		return 0
	})
	return rows, nil
}

// DecodeMap is rows as a map, each key read back with key.
func DecodeMap[K comparable, V any](rows []Row, key func(string) (K, error)) (map[K]V, error) {
	out := make(map[K]V, len(rows))
	for _, r := range rows {
		k, err := key(r.Key)
		if err != nil {
			return nil, fmt.Errorf("record %q: %w", r.Key, err)
		}
		var v V
		if err := json.Unmarshal(r.Body, &v); err != nil {
			return nil, fmt.Errorf("record %q: %w", r.Key, err)
		}
		out[k] = v
	}
	return out, nil
}

// StringKey and IntKey are the key functions of maps keyed by string or by int (a media id).
func StringKey(k string) string { return k }

func IntKey(k int) string { return strconv.Itoa(k) }

func ParseStringKey(k string) (string, error) { return k, nil }

func ParseIntKey(k string) (int, error) { return strconv.Atoi(k) }

// IndexKey keys a list's records by position, for records with no id of their own.
func IndexKey[T any](i int, _ T) string { return strconv.Itoa(i) }

// ParseList is the import of a file that held a JSON array of T.
func ParseList[T any](key func(i int, item T) string) ParseFunc {
	return func(data []byte) ([]Row, error) {
		var items []T
		if err := json.Unmarshal(data, &items); err != nil {
			return nil, err
		}
		return Encode(items, key)
	}
}

// ParseMap is the import of a file that held a JSON object of V by key.
func ParseMap[K comparable, V any](key func(K) string) ParseFunc {
	return func(data []byte) ([]Row, error) {
		var m map[K]V
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, err
		}
		return EncodeMap(m, key)
	}
}

// LoadDoc is a Doc table's record as a T; the zero T when none was saved.
func LoadDoc[T any](t *Table) (T, error) {
	var doc T
	body, err := t.Doc()
	if err != nil || body == nil {
		return doc, err
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return doc, err
	}
	return doc, nil
}

// SaveDocValue writes doc as a Doc table's record.
func SaveDocValue[T any](t *Table, doc T) error {
	body, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return t.SaveDoc(body)
}

// ParseDoc is the import of a file that held one JSON object of type T: one row. Parsed into T
// (not copied as is) so a file the store could not read is not imported either.
func ParseDoc[T any]() ParseFunc {
	return func(data []byte) ([]Row, error) {
		var doc T
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, err
		}
		body, err := json.Marshal(doc)
		if err != nil {
			return nil, err
		}
		return []Row{{Key: "", Body: body}}, nil
	}
}
