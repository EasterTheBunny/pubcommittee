// Package memwrite implements the private and write ports of
// internal/data/write in process memory, for tests and the memory target.
// It is the memory counterpart of the SQL adapter and is never imported by
// read-api. Nothing persists. Each port has its own type with its own lock.
package memwrite

import (
	"encoding/base64"
	"fmt"
	"strconv"

	"github.com/easterthebunny/pubcommittee/internal/data"
)

// defaultLimit is the page size when Page.Limit is zero.
const defaultLimit = 50

// Paginate returns the page of items (already sorted by the caller) that p
// asks for. The cursor is opaque: an encoded index. A malformed cursor is
// data.ErrInvalid.
func Paginate[T any](items []T, p data.Page) (data.Paged[T], error) {
	start := 0
	if p.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(p.Cursor)
		if err != nil {
			return data.Paged[T]{}, fmt.Errorf("cursor %q: %w", p.Cursor, data.ErrInvalid)
		}
		n, err := strconv.Atoi(string(raw))
		if err != nil || n < 0 {
			return data.Paged[T]{}, fmt.Errorf("cursor %q: %w", p.Cursor, data.ErrInvalid)
		}
		start = n
	}
	if start > len(items) {
		start = len(items)
	}
	limit := p.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	end := min(start+limit, len(items))
	out := data.Paged[T]{Items: append([]T(nil), items[start:end]...)}
	if end < len(items) {
		out.Next = base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(end)))
	}
	return out, nil
}
