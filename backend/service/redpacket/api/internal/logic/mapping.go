package logic

import (
	"backend/common/account"
	"context"
	"encoding/json"
)

func actor(ctx context.Context, claimed string) (int64, error) {
	id, err := account.ParseUserID(claimed)
	if err != nil {
		return 0, err
	}
	return account.RequireSelf(ctx, id)
}
func positive(value string) (int64, error) {
	id, err := account.ParseUserID(value)
	if err != nil || id <= 0 {
		return 0, account.Invalid
	}
	return id, nil
}

// Typed JSON mapping preserves all decimal-string IDs and monetary values.
func convert[T any](value any) (*T, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
