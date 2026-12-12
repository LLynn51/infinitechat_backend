package integration_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"backend/common/account"
	"backend/common/messaging"
)

func TestIntegrationDurableMessagesAndCursors(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b, c := f.Users[0].ID, f.Users[1].ID, f.Users[2].ID
	req := f.request("first", "hello")
	first, err := f.Messages.Send(ctx, a, req)
	if err != nil || first.Message.Seq != 1 {
		t.Fatal("initial persistence failed", err)
	}
	duplicate, err := f.Messages.Send(ctx, a, req)
	if err != nil || !duplicate.Duplicate || duplicate.Message.MessageID != first.Message.MessageID {
		t.Fatal("retry created another message", err)
	}
	changed := req
	changed.Body.Content = "changed"
	if _, err := f.Messages.Send(ctx, a, changed); !errors.Is(err, messaging.DuplicateConflict) {
		t.Fatal("reused client ID accepted different body", err)
	}
	spoof := f.request("spoof", "no")
	spoof.SenderID = messaging.ID(b)
	if _, err := f.Messages.Send(ctx, a, spoof); !errors.Is(err, account.Forbidden) {
		t.Fatal("sender spoof accepted", err)
	}
	robot := f.request("robot-bypass", "no")
	robot.SessionType = 2
	if _, err := f.Messages.Send(ctx, a, robot); !errors.Is(err, account.Invalid) {
		t.Fatal("robot type bypass accepted", err)
	}
	fakePacket := f.request("fake-packet", "no")
	fakePacket.Type = 3
	if _, err := f.Messages.Send(ctx, a, fakePacket); !errors.Is(err, account.Invalid) {
		t.Fatal("client forged a red packet", err)
	}
	const concurrent = 20
	results := make(chan messaging.Result, concurrent)
	failures := make(chan error, concurrent)
	var wg sync.WaitGroup
	for i := 0; i < concurrent; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			result, err := f.Messages.Send(ctx, a, f.request(fmt.Sprintf("parallel-%d", i), "parallel"))
			results <- result
			failures <- err
		}(i)
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	seen := map[messaging.ID]bool{1: true}
	for result := range results {
		if seen[result.Message.Seq] {
			t.Fatal("duplicate sequence")
		}
		seen[result.Message.Seq] = true
	}
	if len(seen) != 21 {
		t.Fatal("missing committed messages")
	}
	// A real storage failure after the message row was inserted must roll back
	// its dedupe row, sequence and event together, and must never be acknowledged.
	constraint := `ALTER TABLE event_outbox ADD CONSTRAINT integration_message_failure
		CHECK(topic<>'message-topic' OR JSON_UNQUOTE(JSON_EXTRACT(payload,'$.message.clientMessageId'))<>'force-rollback')`
	if _, err := f.DB.Exec(constraint); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.DB.Exec("ALTER TABLE event_outbox DROP CHECK integration_message_failure") })
	if _, err := f.Messages.Send(ctx, a, f.request("force-rollback", "must roll back")); err == nil {
		t.Fatal("storage failure was swallowed")
	}
	var count, last int64
	if err := f.DB.QueryRow("SELECT COUNT(*) FROM message_index WHERE session_id=?", f.SessionID).Scan(&count); err != nil || count != 21 {
		t.Fatal("partial message committed", count, err)
	}
	if err := f.DB.QueryRow("SELECT last_seq FROM session_sequence WHERE session_id=?", f.SessionID).Scan(&last); err != nil || last != 21 {
		t.Fatal("failed send advanced the sequence", last, err)
	}
	if _, err := f.DB.Exec("ALTER TABLE event_outbox DROP CHECK integration_message_failure"); err != nil {
		t.Fatal(err)
	}
	// Equal timestamps do not affect sequence pagination.
	if _, err := f.DB.Exec("UPDATE message_index SET created_at='2020-01-01 00:00:00' WHERE session_id=?", f.SessionID); err != nil {
		t.Fatal(err)
	}
	history, err := f.Messages.History(ctx, b, f.SessionID, 0, 7)
	if err != nil || len(history.List) != 7 || !history.HasMore || history.List[0].Seq != 21 || history.NextCursor != 15 {
		t.Fatal("history cursor failed", err)
	}
	next, err := f.Messages.History(ctx, b, f.SessionID, int64(history.NextCursor), 20)
	if err != nil || len(next.List) != 14 || next.HasMore || next.List[0].Seq != 14 || next.List[13].Seq != 1 {
		t.Fatal("history lost equal-time rows", err)
	}
	for i := 0; i < 2; i++ {
		summaries, err := f.Messages.Summaries(ctx, b, 1, 20)
		if err != nil || len(summaries) != 1 || summaries[0].Count != 21 {
			t.Fatal("summary read destroyed unread state", err)
		}
	}
	if err := f.Messages.MarkRead(ctx, b, f.SessionID, 5); err != nil {
		t.Fatal(err)
	}
	if err := f.Messages.MarkRead(ctx, b, f.SessionID, 3); err != nil {
		t.Fatal(err)
	}
	if err := f.Messages.MarkRead(ctx, b, f.SessionID, 999); !errors.Is(err, account.Invalid) {
		t.Fatal("future read sequence accepted", err)
	}
	replay, err := f.Messages.After(ctx, b, f.SessionID, -1, 10)
	if err != nil || len(replay.List) != 10 || replay.List[0].Seq != 6 || !replay.HasMore || replay.NextCursor != 15 {
		t.Fatal("unread replay failed", err)
	}
	if _, err := f.Messages.History(ctx, c, f.SessionID, 0, 20); !errors.Is(err, account.Forbidden) {
		t.Fatal("stranger read private history", err)
	}
	if err := f.Messages.MarkRead(ctx, c, f.SessionID, 1); !errors.Is(err, account.Forbidden) {
		t.Fatal("stranger changed read state", err)
	}
	if err := f.Social.SetRelation(ctx, b, a, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Messages.Send(ctx, a, f.request("blocked", "no")); !errors.Is(err, account.Forbidden) {
		t.Fatal("block did not stop sending", err)
	}
	if err := f.Social.SetRelation(ctx, b, a, 0); err != nil {
		t.Fatal(err)
	}
	identity, err := f.Accounts.Authenticate(ctx, f.Users[0].Token)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Accounts.Logout(ctx, identity); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Messages.Send(account.WithIdentity(ctx, identity), a, f.request("revoked", "no")); !errors.Is(err, account.Unauthorized) {
		t.Fatal("revoked identity committed a message", err)
	}
	// A new service instance reconstructs all history/read state from MySQL.
	restarted := &messaging.Service{DB: f.DB, Social: f.Social}
	summaries, err := restarted.Summaries(ctx, b, 1, 20)
	if err != nil || summaries[0].Count != 16 || summaries[0].ReadSeq != 5 {
		t.Fatal("restart lost authoritative state", err)
	}
}
