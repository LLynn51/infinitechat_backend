package systemnotification

import (
	"backend/common/account"
	"backend/common/model/dto"
	"backend/common/notifications"
	"backend/service/offline/api/internal/types"
	"context"
	"encoding/json"
	"strconv"
	"time"
)

var unavailable = account.Unavailable

func actor(ctx context.Context, claim string) (int64, error) {
	id, err := positive(claim)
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
func pageVO(page *dto.PageResponse[notifications.Notification]) *types.NotificationPage {
	list := []types.NotificationVO{}
	for _, item := range page.List {
		list = append(list, types.NotificationVO{Id: strconv.FormatInt(item.ID, 10), MessageId: item.MessageID, Type: item.Type, Content: json.RawMessage(item.Content), IsRead: item.IsRead, CreatedTime: item.CreatedTime.UTC().Format(time.RFC3339)})
	}
	return &types.NotificationPage{List: list, Total: page.Total, PageNum: page.PageNum, PageSize: page.PageSize, Pages: page.Pages, HasNext: page.HasNext, HasPrevious: page.HasPrevious}
}
