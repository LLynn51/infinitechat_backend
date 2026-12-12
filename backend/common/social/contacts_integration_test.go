package social

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"sync"
	"testing"

	"backend/common/account"
	"backend/common/events"
	"backend/common/storage"
	"backend/internal/testkit"
	"backend/migrations"
)

func fixture(t *testing.T) (*Service, []int64) {
	t.Helper()
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN required")
	}
	ctx := context.Background()
	db, err := storage.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	accounts := []string{"social-a@infinitechat.test", "social-b@infinitechat.test", "social-c@infinitechat.test"}
	if err := testkit.CleanUsers(ctx, db, accounts...); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := testkit.CleanUsers(ctx, db, accounts...); err != nil {
			t.Error(err)
		}
	})
	ids := []int64{}
	for i, value := range accounts {
		id, err := account.NewID()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO user(user_id,email,nickname,avatar,gender) VALUES(?,?,?,'',2)", id, value, "Social "+strconv.Itoa(i)); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return &Service{DB: db}, ids
}
func wantError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("wanted %v, got %v", want, got)
	}
}
func TestIntegrationContactsAndAtomicSessions(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	a, b, c := ids[0], ids[1], ids[2]
	applicationID, err := s.Request(ctx, a, b, "hello")
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := s.Request(ctx, a, b, "retry")
	if err != nil || duplicate != applicationID {
		t.Fatal("request retry duplicated", err)
	}
	count, err := s.UnreadApplications(ctx, b)
	if err != nil || count != 1 {
		t.Fatal("unread mismatch", count, err)
	}
	_, err = s.Decide(ctx, a, []int64{b}, 1)
	wantError(t, err, NotFound)
	// A failure late in a batch must roll back the accepted earlier request,
	// including both relationships, memberships, notifications and outbox rows.
	_, err = s.Decide(ctx, b, []int64{a, c}, 1)
	wantError(t, err, NotFound)
	var rows int
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM friend WHERE user_id IN (?,?)", a, b).Scan(&rows); err != nil || rows != 0 {
		t.Fatal("partial approval committed", rows, err)
	}
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM event_outbox WHERE aggregate_key IN (CAST(? AS CHAR),CAST(? AS CHAR))", a, b).Scan(&rows); err != nil || rows != 1 {
		t.Fatal("partial notification committed", rows, err)
	}
	if _, err := s.Decide(ctx, b, []int64{a}, 3); err != nil {
		t.Fatal(err)
	}
	count, err = s.UnreadApplications(ctx, b)
	if err != nil || count != 0 {
		t.Fatal("mark read failed", count, err)
	}
	applications, err := s.Applications(ctx, b, 1, 20)
	if err != nil || len(applications.List) != 1 || applications.List[0].Status != 0 || !applications.List[0].Read {
		t.Fatal("read lost pending status", err)
	}
	if _, err := s.Decide(ctx, b, []int64{a}, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Request(ctx, a, b, "again"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	sessionIDs := make(chan string, 2)
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sessions, err := s.Decide(ctx, b, []int64{a}, 1)
			results <- err
			if err == nil && len(sessions) == 1 {
				sessionIDs <- sessions[0].SessionID
			}
		}()
	}
	wg.Wait()
	close(results)
	close(sessionIDs)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	sidString := ""
	for value := range sessionIDs {
		if sidString != "" && sidString != value {
			t.Fatal("duplicate direct session")
		}
		sidString = value
	}
	sid, err := strconv.ParseInt(sidString, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateDirect(ctx, s.DB, a, b, sid); err != nil {
		t.Fatal(err)
	}
	wantError(t, s.ValidateDirect(ctx, s.DB, a, b, sid+1), account.Forbidden)
	page, err := s.Friends(ctx, a, 1, 20, "Social")
	if err != nil || page.Total != 1 || page.List[0].SessionID != sidString {
		t.Fatal("friend list failed", err)
	}
	found, err := s.Search(ctx, a, "social-b@infinitechat.test")
	if err != nil || found.UserID != strconv.FormatInt(b, 10) || found.Status != 0 {
		t.Fatal("search failed", err)
	}
	stranger, err := s.Detail(ctx, c, a)
	if err != nil || stranger.Email != "" || stranger.Status != -1 {
		t.Fatal("non-friend private contact leaked", err)
	}
	if err := s.SetRelation(ctx, b, a, 1); err != nil {
		t.Fatal(err)
	}
	wantError(t, s.ValidateDirect(ctx, s.DB, a, b, sid), account.Forbidden)
	wantError(t, s.ValidateDirect(ctx, s.DB, b, a, sid), account.Forbidden)
	if err := s.SetRelation(ctx, b, a, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateDirect(ctx, s.DB, a, b, sid); err != nil {
		t.Fatal("unblock did not immediately restore permission", err)
	}
	if err := s.SetRelation(ctx, a, b, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateDirect(ctx, s.DB, a, b, sid); err == nil {
		t.Fatal("deleted friendship can still send")
	}
	page, err = s.Friends(ctx, b, 1, 20, "")
	if err != nil || page.Total != 0 {
		t.Fatal("deleted friend still visible", err)
	}
	// Re-adding must reuse the historical direct session, not create a new one.
	if _, err := s.Request(ctx, a, b, "re-add"); err != nil {
		t.Fatal(err)
	}
	readded, err := s.Decide(ctx, b, []int64{a}, 1)
	if err != nil || len(readded) != 1 || readded[0].SessionID != sidString {
		t.Fatal("re-add created a second session", err)
	}
	if err := s.ValidateDirect(ctx, s.DB, a, b, sid); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRow("SELECT COUNT(*) FROM direct_session WHERE user_low=LEAST(?,?) AND user_high=GREATEST(?,?)", a, b, a, b).Scan(&rows); err != nil || rows != 1 {
		t.Fatal("direct pair uniqueness failed", rows, err)
	}
	_, err = s.Friends(ctx, a, 0, 20, "")
	wantError(t, err, account.Invalid)
	_, err = s.Request(ctx, a, a, "")
	wantError(t, err, account.Invalid)
	// Notification IDs are quoted strings on the event boundary; none pass
	// through map[string]interface{} / float64 before Kafka delivery.
	var payload string
	if err := s.DB.QueryRow("SELECT payload FROM event_outbox WHERE aggregate_key=CAST(? AS CHAR) LIMIT 1", b).Scan(&payload); err != nil {
		t.Fatal("notification identifier lost its JSON string representation", err)
	}
	var event events.Notification
	if err := json.Unmarshal([]byte(payload), &event); err != nil || event.ReceiverID != b || event.ID <= 0 {
		t.Fatal("notification identifiers did not round-trip exactly", err)
	}
}

func TestIntegrationReverseRequestsAndExpiry(t *testing.T) {
	s, ids := fixture(t)
	ctx := context.Background()
	a, b, c := ids[0], ids[1], ids[2]
	if _, err := s.Request(ctx, a, b, "forward"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Request(ctx, b, a, "reverse"); err != nil {
		t.Fatal(err)
	}
	accepted, err := s.Decide(ctx, b, []int64{a}, 1)
	if err != nil || len(accepted) != 1 {
		t.Fatal(err)
	}
	count, err := s.UnreadApplications(ctx, a)
	if err != nil || count != 0 {
		t.Fatal("reverse pending request not closed", count, err)
	}
	duplicate, err := s.Decide(ctx, a, []int64{b}, 1)
	if err != nil || len(duplicate) != 1 || duplicate[0].SessionID != accepted[0].SessionID {
		t.Fatal("reverse acceptance duplicated session", err)
	}
	if _, err := s.Request(ctx, c, a, "will expire"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec("UPDATE apply_friend SET updated_time=UTC_TIMESTAMP()-INTERVAL 8 DAY WHERE sender_id=? AND receiver_id=?", c, a); err != nil {
		t.Fatal(err)
	}
	_, err = s.Decide(ctx, a, []int64{c}, 1)
	wantError(t, err, InvalidState)
	if _, err := s.Request(ctx, c, a, "renewed"); err != nil {
		t.Fatal(err)
	}
	count, err = s.UnreadApplications(ctx, a)
	if err != nil || count != 1 {
		t.Fatal("expired request did not renew", count, err)
	}
	if _, err := s.DB.Exec("UPDATE user SET state=1 WHERE user_id=?", b); err != nil {
		t.Fatal(err)
	}
	if err := s.SetRelation(ctx, a, b, 2); err != nil {
		t.Fatal("cannot remove a disabled contact", err)
	}
}
