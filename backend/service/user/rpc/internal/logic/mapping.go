package logic

import (
	"backend/common/account"
	"backend/service/user/rpc/user"
	"context"
	"database/sql"
	"errors"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"strings"
)

func rpcError(err error) error {
	if err == nil {
		return nil
	}
	if err == sql.ErrNoRows {
		return status.Error(codes.NotFound, "resource not found")
	}
	var problem *account.Error
	if errors.As(err, &problem) {
		switch problem.Status {
		case 400:
			return status.Error(codes.InvalidArgument, problem.Message)
		case 401:
			return status.Error(codes.Unauthenticated, problem.Message)
		case 403:
			return status.Error(codes.PermissionDenied, problem.Message)
		case 404:
			return status.Error(codes.NotFound, problem.Message)
		case 409:
			return status.Error(codes.FailedPrecondition, problem.Message)
		}
	}
	return status.Error(codes.Unavailable, "database unavailable")
}
func validation(err error) (*user.MessageValidateResp, error) {
	if err == nil {
		return &user.MessageValidateResp{Allowed: true}, nil
	}
	var problem *account.Error
	if errors.As(err, &problem) {
		return &user.MessageValidateResp{Allowed: false, RejectReason: problem.Message, ErrorCode: int32(problem.Status)}, nil
	}
	return nil, rpcError(err)
}
func unavailable() error { return status.Error(codes.Unavailable, "service not initialized") }
func infos(ctx context.Context, db *sql.DB, ids []int64) ([]*user.BatchUserInfoItem, error) {
	if len(ids) < 1 || len(ids) > 100 {
		return nil, rpcError(account.Invalid)
	}
	args := []any{}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 {
			return nil, rpcError(account.Invalid)
		}
		if !seen[id] {
			args = append(args, id)
			seen[id] = true
		}
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
	rows, err := db.QueryContext(ctx, "SELECT user_id,nickname,COALESCE(avatar,'') FROM user WHERE user_id IN ("+placeholders+") AND state=0 AND is_delete=0 ORDER BY user_id", args...)
	if err != nil {
		return nil, rpcError(err)
	}
	defer rows.Close()
	result := []*user.BatchUserInfoItem{}
	for rows.Next() {
		item := &user.BatchUserInfoItem{}
		if err := rows.Scan(&item.UserId, &item.Nickname, &item.Avatar); err != nil {
			return nil, rpcError(err)
		}
		result = append(result, item)
	}
	return result, rpcError(rows.Err())
}

var invalid = account.Invalid

func notFound() error { return status.Error(codes.NotFound, "user not found") }
