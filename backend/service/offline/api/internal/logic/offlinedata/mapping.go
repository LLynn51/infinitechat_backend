package offlinedata

import (
	"backend/common/account"
	"backend/common/messaging"
	"backend/service/offline/api/internal/types"
	"context"
	"strconv"
	"time"
)

var unavailable = account.Unavailable
var invalid = account.Invalid

func actor(ctx context.Context, claim string) (int64, error) {
	id, err := account.ParseUserID(claim)
	if err != nil {
		return 0, err
	}
	return account.RequireSelf(ctx, id)
}
func sessionID(value string) (int64, error) {
	id, err := account.ParseUserID(value)
	if err != nil || id <= 0 {
		return 0, account.Invalid
	}
	return id, nil
}
func cursor(value string, defaultValue int64) (int64, error) {
	if value == "" {
		return defaultValue, nil
	}
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n < 0 {
		return 0, account.Invalid
	}
	return n, nil
}
func optionalID(id messaging.ID) string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(int64(id), 10)
}
func messageVO(m messaging.Message) types.MessageVO {
	result := types.MessageVO{MessageId: optionalID(m.MessageID), SessionId: optionalID(m.SessionID), Seq: optionalID(m.Seq), SenderId: optionalID(m.SenderID), SessionType: m.SessionType, Type: m.Type, ClientMessageId: m.ClientMessageID, Body: types.MessageBody{Content: m.Body.Content, ReplyId: optionalID(m.Body.ReplyID), RedPacketId: m.Body.RedPacketID, RedPacketWrapperText: m.Body.RedPacketWrapperText}, Nickname: m.Nickname, Avatar: m.Avatar, CreatedTime: m.CreatedTime.UTC().Format(time.RFC3339Nano)}
	if m.ReceiverID != nil {
		result.ReceiverId = optionalID(*m.ReceiverID)
	}
	result.Role = m.Role
	return result
}
func pageVO(page messaging.Page) *types.MessagePage {
	list := []types.MessageVO{}
	for _, m := range page.List {
		list = append(list, messageVO(m))
	}
	return &types.MessagePage{List: list, NextCursor: strconv.FormatInt(int64(page.NextCursor), 10), HasMore: page.HasMore}
}
func summaryVO(items []messaging.Summary) *types.SummaryResponse {
	list := []types.SessionSummary{}
	for _, s := range items {
		item := types.SessionSummary{SessionId: optionalID(s.SessionID), SessionType: s.SessionType, Name: s.Name, Avatar: s.Avatar, LastSeq: strconv.FormatInt(int64(s.LastSeq), 10), ReadSeq: strconv.FormatInt(int64(s.ReadSeq), 10), Count: s.Count}
		if s.LastMessage != nil {
			last := messageVO(*s.LastMessage)
			item.LastMessage = &last
		}
		list = append(list, item)
	}
	return &types.SummaryResponse{List: list}
}
