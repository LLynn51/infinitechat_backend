package user

import (
	"backend/common/account"
	"backend/service/user/api/internal/types"
	"context"
	"strconv"
)

var accountUnavailable = account.Unavailable

func loginResponse(result account.Login) *types.LoginResponse {
	return &types.LoginResponse{UserId: strconv.FormatInt(result.ID, 10), Account: result.Account, Nickname: result.Nickname, Avatar: result.Avatar, Description: result.Description, Gender: result.Gender, Token: result.Token, RefreshToken: result.RefreshToken, ExpiresIn: result.ExpiresIn, WsServerUri: result.WSURL}
}
func userResponse(result account.User) *types.UserInfoResponse {
	return &types.UserInfoResponse{UserId: strconv.FormatInt(result.ID, 10), Account: result.Account, Nickname: result.Nickname, Avatar: result.Avatar, Description: result.Description, Gender: result.Gender}
}
func actor(ctx context.Context, claimed string) (int64, error) {
	id, err := account.ParseUserID(claimed)
	if err != nil {
		return 0, err
	}
	return account.RequireSelf(ctx, id)
}
func identity(ctx context.Context) (account.Identity, error) { return account.Current(ctx) }
