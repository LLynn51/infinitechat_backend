package contact

import (
	"backend/common/account"
	"backend/common/model/dto"
	"backend/common/social"
	"backend/service/user/api/internal/types"
	"context"
	"strconv"
	"time"
)

var unavailable = account.Unavailable

func limitRequests(ctx context.Context, service *account.Service, id string) error {
	if service == nil {
		return unavailable
	}
	return service.Limit(ctx, "friend-request:"+id, 30, time.Hour)
}

func self(ctx context.Context, value string) (int64, error) {
	id, err := positiveID(value)
	if err != nil {
		return 0, err
	}
	return account.RequireSelf(ctx, id)
}
func positiveID(value string) (int64, error) {
	id, err := account.ParseUserID(value)
	if err != nil || id <= 0 {
		return 0, account.Invalid
	}
	return id, nil
}
func friendVO(f social.Friend) *types.FriendDetailVO {
	return &types.FriendDetailVO{UserId: f.UserID, Nickname: f.Nickname, Avatar: f.Avatar, Email: f.Email, Phone: f.Phone, Signature: f.Signature, Gender: f.Gender, SessionId: f.SessionID, Status: f.Status}
}
func friendsVO(page *dto.PageResponse[social.Friend]) *types.FriendPage {
	list := []types.FriendDetailVO{}
	for _, f := range page.List {
		list = append(list, *friendVO(f))
	}
	return &types.FriendPage{List: list, Total: page.Total, PageNum: page.PageNum, PageSize: page.PageSize, Pages: page.Pages, HasNext: page.HasNext, HasPrevious: page.HasPrevious}
}
func applicationsVO(page *dto.PageResponse[social.Application]) *types.ApplicationPage {
	list := []types.FriendApplicationVO{}
	for _, a := range page.List {
		list = append(list, types.FriendApplicationVO{ApplicationId: a.ID, UserId: a.UserID, Nickname: a.Nickname, Avatar: a.Avatar, Msg: a.Message, Status: a.Status, IsReceiver: a.IsReceiver, Read: a.Read, Time: a.Time})
	}
	return &types.ApplicationPage{List: list, Total: page.Total, PageNum: page.PageNum, PageSize: page.PageSize, Pages: page.Pages, HasNext: page.HasNext, HasPrevious: page.HasPrevious}
}
func decisionStatus(value string) (int64, error) {
	status, err := strconv.ParseInt(value, 10, 64)
	if err != nil || status < 1 || status > 3 {
		return 0, account.Invalid
	}
	return status, nil
}
func senderIDs(values []string) ([]int64, error) {
	ids := []int64{}
	for _, value := range values {
		id, err := positiveID(value)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}
func requestVO(id int64) *types.FriendRequestResponse {
	return &types.FriendRequestResponse{Success: true, ApplicationId: strconv.FormatInt(id, 10)}
}
func decisionVO(sessions []social.Session) *types.FriendDecisionResponse {
	list := []types.DirectSessionVO{}
	for _, s := range sessions {
		list = append(list, types.DirectSessionVO{SessionId: s.SessionID, FriendId: s.FriendID})
	}
	return &types.FriendDecisionResponse{Success: true, Sessions: list}
}
