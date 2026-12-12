package group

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

func actor(ctx context.Context, claim string) (int64, error) {
	id, err := account.ParseUserID(claim)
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
func ids(values []string) ([]int64, error) {
	result := []int64{}
	for _, value := range values {
		id, err := positive(value)
		if err != nil {
			return nil, err
		}
		result = append(result, id)
	}
	return result, nil
}
func createVO(g social.GroupCreated) *types.GroupCreatedVO {
	return &types.GroupCreatedVO{SessionId: g.SessionID, SessionName: g.SessionName, SessionType: g.SessionType, Avatar: g.Avatar, CreatorId: g.CreatorID, MembersCount: g.MembersCount, FailedMemberIds: g.FailedMemberIDs}
}
func batchVO(g social.GroupBatch) *types.GroupBatchVO {
	return &types.GroupBatchVO{SuccessIds: g.SuccessIDs, FailedIds: g.FailedIDs}
}
func membersVO(page *dto.PageResponse[social.GroupMember]) *types.GroupMemberPage {
	list := []types.GroupMemberVO{}
	for _, m := range page.List {
		list = append(list, types.GroupMemberVO{UserId: m.UserID, Nickname: m.Nickname, Avatar: m.Avatar, Role: m.Role, State: m.State})
	}
	return &types.GroupMemberPage{List: list, Total: page.Total, PageNum: page.PageNum, PageSize: page.PageSize, Pages: page.Pages, HasNext: page.HasNext, HasPrevious: page.HasPrevious}
}
func groupsVO(page *dto.PageResponse[social.Group]) *types.UserGroupPage {
	list := []types.UserGroupVO{}
	for _, g := range page.List {
		list = append(list, types.UserGroupVO{SessionId: g.SessionID, SessionName: g.SessionName, Avatar: g.Avatar, CreatorId: g.CreatorID, Role: g.Role, MemberCount: g.MemberCount, CreatedTime: g.CreatedTime})
	}
	return &types.UserGroupPage{List: list, Total: page.Total, PageNum: page.PageNum, PageSize: page.PageSize, Pages: page.Pages, HasNext: page.HasNext, HasPrevious: page.HasPrevious}
}
func limit(ctx context.Context, a *account.Service, id int64) error {
	if a == nil {
		return unavailable
	}
	return a.Limit(ctx, "group-create:"+strconv.FormatInt(id, 10), 20, time.Hour)
}
