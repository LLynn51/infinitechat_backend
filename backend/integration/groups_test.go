package integration_test

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"

	"backend/common/account"
	"backend/common/messaging"
	"backend/common/notifications"
	"backend/common/social"
)

func befriend(t *testing.T, f *fixture, a, b int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.Social.Request(ctx, a, b, "group fixture"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Social.Decide(ctx, b, []int64{a}, 1); err != nil {
		t.Fatal(err)
	}
}
func groupRequest(sid int64, key string) messaging.Request {
	return messaging.Request{SessionID: messaging.ID(sid), SessionType: 1, ClientMessageID: key, Body: messaging.Body{Content: "group content"}}
}
func assertError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("expected %v, got %v", want, got)
	}
}

func TestIntegrationGroupLifecyclePermissionsAndNotifications(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b, c := f.Users[0].ID, f.Users[1].ID, f.Users[2].ID
	created, err := f.Social.CreateGroup(ctx, a, []int64{b, c}, "Group", "create-once")
	if err != nil || created.MembersCount != 2 || len(created.FailedMemberIDs) != 1 {
		t.Fatal("partial group creation failed", err)
	}
	sid, err := strconv.ParseInt(created.SessionID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := f.Social.CreateGroup(ctx, a, []int64{c, b}, "Group", "create-once")
	if err != nil || retry.SessionID != created.SessionID {
		t.Fatal("group creation retry duplicated session", err)
	}
	_, err = f.Social.CreateGroup(ctx, a, []int64{b}, "Different", "create-once")
	assertError(t, err, social.InvalidState)
	_, err = f.Social.GroupMembers(ctx, c, sid, 1, 20)
	assertError(t, err, account.Forbidden)
	_, err = f.Messages.Send(ctx, c, groupRequest(sid, "outsider"))
	assertError(t, err, account.Forbidden)
	first, err := f.Messages.Send(ctx, b, groupRequest(sid, "group-before-join"))
	if err != nil || len(first.Recipients) != 2 || first.Message.Role == nil || *first.Message.Role != social.Member {
		t.Fatal("group sender role/recipients incorrect", err)
	}
	befriend(t, f, a, c)
	invited, err := f.Social.InviteGroup(ctx, a, sid, []int64{c})
	if err != nil || len(invited.SuccessIDs) != 1 {
		t.Fatal("invite failed", err)
	}
	history, err := f.Messages.History(ctx, c, sid, 0, 100)
	if err != nil || len(history.List) != 0 {
		t.Fatal("new member could read pre-join history", err)
	}
	if err := f.Messages.MarkRead(ctx, c, sid, 1); err != nil {
		t.Fatal("initial join read position was not idempotent", err)
	}
	second, err := f.Messages.Send(ctx, a, groupRequest(sid, "group-after-join"))
	if err != nil || len(second.Recipients) != 3 || second.Message.Seq != 2 {
		t.Fatal("group send failed", err)
	}
	history, err = f.Messages.History(ctx, c, sid, 0, 100)
	if err != nil || len(history.List) != 1 || history.List[0].Seq != 2 {
		t.Fatal("joined sequence not respected", err)
	}
	oldReply := groupRequest(sid, "reply-before-join")
	oldReply.Body.ReplyID = first.Message.MessageID
	_, err = f.Messages.Send(ctx, c, oldReply)
	assertError(t, err, account.Forbidden)
	_, err = f.Social.KickGroup(ctx, c, sid, []int64{b})
	assertError(t, err, account.Forbidden)
	assertError(t, f.Social.RenameGroup(ctx, c, sid, "Forbidden"), account.Forbidden)
	if err := f.Social.SetGroupRole(ctx, a, sid, b, social.Admin); err != nil {
		t.Fatal(err)
	}
	result, err := f.Social.KickGroup(ctx, b, sid, []int64{a})
	if err != nil || len(result.SuccessIDs) != 0 || len(result.FailedIDs) != 1 {
		t.Fatal("administrator removed owner", err)
	}
	assertError(t, f.Social.TransferGroup(ctx, b, sid, c), account.Forbidden)
	if err := f.Social.RenameGroup(ctx, b, sid, "Renamed"); err != nil {
		t.Fatal(err)
	}
	result, err = f.Social.KickGroup(ctx, b, sid, []int64{c})
	if err != nil || len(result.SuccessIDs) != 1 {
		t.Fatal("administrator cannot remove member", err)
	}
	_, err = f.Messages.History(ctx, c, sid, 0, 100)
	assertError(t, err, account.Forbidden)
	_, err = f.Messages.Send(ctx, c, groupRequest(sid, "kicked-send"))
	assertError(t, err, account.Forbidden)
	if _, err := f.Social.InviteGroup(ctx, a, sid, []int64{c}); err != nil {
		t.Fatal(err)
	}
	history, err = f.Messages.History(ctx, c, sid, 0, 100)
	if err != nil || len(history.List) != 0 {
		t.Fatal("rejoined member could read earlier membership history", err)
	}
	if _, err := f.Messages.Send(ctx, b, groupRequest(sid, "after-rejoin")); err != nil {
		t.Fatal(err)
	}
	if err := f.Social.TransferGroup(ctx, a, sid, b); err != nil {
		t.Fatal(err)
	}
	var owners int
	if err := f.DB.QueryRow("SELECT COUNT(*) FROM user_session WHERE session_id=? AND role=0 AND status=0", sid).Scan(&owners); err != nil || owners != 1 {
		t.Fatal("group no longer has one owner", owners, err)
	}
	assertError(t, f.Social.ExitGroup(ctx, b, sid), social.InvalidState)
	if err := f.Social.ExitGroup(ctx, a, sid); err != nil {
		t.Fatal("former owner cannot exit after transfer", err)
	}
	if err := f.Social.DissolveGroup(ctx, b, sid); err != nil {
		t.Fatal(err)
	}
	_, err = f.Messages.History(ctx, b, sid, 0, 100)
	assertError(t, err, account.Forbidden)
	groups, err := f.Social.UserGroups(ctx, b, 1, 20)
	if err != nil || groups.Total != 0 {
		t.Fatal("dissolved group still listed", err)
	}
	// Marking a mixed-owner batch must reject the entire operation.
	n := &notifications.Service{DB: f.DB}
	own, err := n.Unread(ctx, b, 1, 100)
	if err != nil || len(own.List) < 2 {
		t.Fatal("group notifications missing", err)
	}
	other, err := n.Unread(ctx, a, 1, 100)
	if err != nil || len(other.List) == 0 {
		t.Fatal(err)
	}
	_, err = n.Mark(ctx, b, []int64{own.List[0].ID, other.List[0].ID})
	assertError(t, err, account.Forbidden)
	var read bool
	if err := f.DB.QueryRow("SELECT is_read FROM system_notification WHERE id=?", own.List[0].ID).Scan(&read); err != nil || read {
		t.Fatal("cross-owner batch partially marked", err)
	}
	changed, err := n.Mark(ctx, b, []int64{own.List[0].ID})
	if err != nil || changed != 1 {
		t.Fatal("single read failed", err)
	}
	changed, err = n.Mark(ctx, b, []int64{own.List[0].ID})
	if err != nil || changed != 0 {
		t.Fatal("read retry not idempotent", err)
	}
	_, err = n.Mark(ctx, b, []int64{own.List[1].ID, own.List[1].ID})
	assertError(t, err, account.Invalid)
	before, err := n.Count(ctx, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := n.MarkAll(ctx, b); err != nil {
		t.Fatal(err)
	}
	after, err := n.Count(ctx, a)
	if err != nil || before != after {
		t.Fatal("mark all changed another user's notifications", err)
	}
	remaining, err := n.Count(ctx, b)
	if err != nil || remaining != 0 {
		t.Fatal("mark all failed", err)
	}
}

func TestIntegrationConcurrentGroupSendsKicksAndOwnerTransfer(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b, c := f.Users[0].ID, f.Users[1].ID, f.Users[2].ID
	befriend(t, f, a, c)
	created, err := f.Social.CreateGroup(ctx, a, []int64{b, c}, "Concurrent", "concurrent")
	if err != nil {
		t.Fatal(err)
	}
	sid, err := strconv.ParseInt(created.SessionID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		if i > 0 {
			if _, err := f.Social.InviteGroup(ctx, a, sid, []int64{b}); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		var sendErr, kickErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, sendErr = f.Messages.Send(ctx, b, groupRequest(sid, fmt.Sprintf("kick-race-%d", i)))
		}()
		go func() { defer wg.Done(); _, kickErr = f.Social.KickGroup(ctx, a, sid, []int64{b}) }()
		wg.Wait()
		if kickErr != nil {
			t.Fatal(kickErr)
		}
		if sendErr != nil && !errors.Is(sendErr, account.Forbidden) {
			t.Fatal("send/kick did not serialize", sendErr)
		}
		_, err := f.Messages.Send(ctx, b, groupRequest(sid, fmt.Sprintf("after-kick-%d", i)))
		assertError(t, err, account.Forbidden)
	}
	if _, err := f.Social.InviteGroup(ctx, a, sid, []int64{b}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, target := range []int64{b, c} {
		wg.Add(1)
		go func(target int64) { defer wg.Done(); results <- f.Social.TransferGroup(ctx, a, sid, target) }(target)
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, account.Forbidden) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal("more than one concurrent ownership transfer succeeded", success)
	}
	var owners int
	if err := f.DB.QueryRow("SELECT COUNT(*) FROM user_session WHERE session_id=? AND role=0 AND status=0", sid).Scan(&owners); err != nil || owners != 1 {
		t.Fatal("owner invariant failed", owners, err)
	}
}
