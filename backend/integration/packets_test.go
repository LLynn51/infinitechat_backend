package integration_test

import (
	"backend/common/account"
	"backend/common/messaging"
	"backend/common/packet"
	"backend/common/storage"
	"backend/common/wallet"
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"
)

func packetService(f *fixture) *packet.Service {
	return &packet.Service{DB: f.DB, Social: f.Social, Messages: f.Messages, TTL: time.Hour}
}
func fundPacketSender(t *testing.T, f *fixture, amount int64) {
	t.Helper()
	if err := storage.WithinTx(context.Background(), f.DB, func(tx *sql.Tx) error { return wallet.InitializeTx(context.Background(), tx, f.Users[0].ID, amount) }); err != nil {
		t.Fatal(err)
	}
}
func packetRequest(f *fixture, key, amount string) packet.SendRequest {
	return packet.SendRequest{SessionID: f.SessionID, ReceiverID: f.Users[1].ID, ClientMessageID: key, TotalAmount: amount, Count: 1}
}
func packetID(t *testing.T, out packet.SendResult) int64 {
	t.Helper()
	id, err := strconv.ParseInt(out.PacketID, 10, 64)
	if err != nil || id <= 0 {
		t.Fatal("missing packet ID", err)
	}
	return id
}
func balanceFen(t *testing.T, f *fixture, id int64) int64 {
	t.Helper()
	out, err := (&wallet.Service{DB: f.DB}).Balance(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	value, err := strconv.ParseInt(out.BalanceFen, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return value
}
func assertReconciles(t *testing.T, p *packet.Service) {
	t.Helper()
	report, err := p.Reconcile(context.Background())
	if err != nil || len(report.Violations) > 0 {
		t.Fatalf("financial drift: %+v %v", report, err)
	}
}

func TestIntegrationPacketDirectAtomicityAndIdempotence(t *testing.T) {
	f := newFixture(t)
	p := packetService(f)
	ctx := context.Background()
	a, b, c := f.Users[0].ID, f.Users[1].ID, f.Users[2].ID
	fundPacketSender(t, f, 100000)
	request := packetRequest(f, "packet-once", "1.01")
	var wg sync.WaitGroup
	results := make(chan packet.SendResult, 20)
	failures := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); out, err := p.Send(ctx, a, request); results <- out; failures <- err }()
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	var sent packet.SendResult
	newCount := 0
	for out := range results {
		if sent.PacketID != "" && sent.PacketID != out.PacketID {
			t.Fatal("retry created another packet")
		}
		sent = out
		if !out.Duplicate {
			newCount++
		}
	}
	if newCount != 1 || !sent.Durable || balanceFen(t, f, a) != 99899 {
		t.Fatal("duplicate debit", newCount)
	}
	id := packetID(t, sent)
	request.TotalAmount = "1.02"
	_, err := p.Send(ctx, a, request)
	assertError(t, err, packet.RequestConflict)
	request.TotalAmount = "1.010"
	_, err = p.Send(ctx, a, request)
	assertError(t, err, account.Invalid)
	history, err := f.Messages.History(ctx, b, f.SessionID, 0, 20)
	if err != nil || len(history.List) != 1 || history.List[0].Type != 3 || history.List[0].Body.RedPacketID != sent.PacketID {
		t.Fatal("packet message not atomic", err)
	}
	forged := f.request("forged-packet", "forged")
	forged.Type = 3
	_, err = f.Messages.Send(ctx, a, forged)
	assertError(t, err, account.Invalid)
	_, err = p.Claim(ctx, a, id)
	assertError(t, err, account.Forbidden)
	_, err = p.Claim(ctx, c, id)
	assertError(t, err, account.Forbidden)
	claims := make(chan packet.ClaimResult, 20)
	failures = make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); out, err := p.Claim(ctx, b, id); claims <- out; failures <- err }()
	}
	wg.Wait()
	close(claims)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	newCount = 0
	for claim := range claims {
		if !claim.Success || claim.AmountFen != "101" || claim.Status != packet.Completed {
			t.Fatal("claim result", claim)
		}
		if !claim.Duplicate {
			newCount++
		}
	}
	if newCount != 1 || balanceFen(t, f, b) != 101 {
		t.Fatal("duplicate credit")
	}
	if err := p.Expire(ctx, id); err != nil {
		t.Fatal(err)
	}
	assertReconciles(t, p)
	// Message-key collision occurs after debit and allocation. It must roll all
	// of those writes back, including the journal and packet request record.
	if _, err := f.Messages.Send(ctx, a, f.request("shared-message-key", "text")); err != nil {
		t.Fatal(err)
	}
	_, err = p.Send(ctx, a, packetRequest(f, "shared-message-key", "1.00"))
	assertError(t, err, messaging.DuplicateConflict)
	if balanceFen(t, f, a) != 99899 {
		t.Fatal("late send failure retained debit")
	}
	var count int
	if err := f.DB.QueryRow("SELECT COUNT(*) FROM red_packet WHERE sender_id=?", a).Scan(&count); err != nil || count != 1 {
		t.Fatal("orphan packet", err)
	}
	_, err = p.Send(ctx, a, packetRequest(f, "insufficient", "200.01"))
	if err == nil {
		t.Fatal("expected per-share cap validation")
	}
	request = packetRequest(f, "insufficient", "200.00")
	if _, err := f.DB.Exec("UPDATE user_balance SET balance=1 WHERE user_id=?", a); err != nil {
		t.Fatal(err)
	}
	_, err = p.Send(ctx, a, request)
	assertError(t, err, wallet.Insufficient)
	if _, err := f.DB.Exec("UPDATE user_balance SET balance=99899 WHERE user_id=?", a); err != nil {
		t.Fatal(err)
	}
	assertReconciles(t, p)
}

func groupPacket(t *testing.T, f *fixture, key, amount string, count, kind int) packet.SendRequest {
	t.Helper()
	befriend(t, f, f.Users[0].ID, f.Users[2].ID)
	group, err := f.Social.CreateGroup(context.Background(), f.Users[0].ID, []int64{f.Users[1].ID, f.Users[2].ID}, "Packet group", key)
	if err != nil {
		t.Fatal(err)
	}
	sid, err := strconv.ParseInt(group.SessionID, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return packet.SendRequest{SessionID: sid, SessionType: 1, Kind: kind, TotalAmount: amount, Count: count, ClientMessageID: key}
}
func TestIntegrationPacketGroupConservationAndEligibility(t *testing.T) {
	f := newFixture(t)
	p := packetService(f)
	ctx := context.Background()
	a, b, c := f.Users[0].ID, f.Users[1].ID, f.Users[2].ID
	fundPacketSender(t, f, 100000)
	req := groupPacket(t, f, "group-packet", "1.01", 3, 1)
	sent, err := p.Send(ctx, a, req)
	if err != nil {
		t.Fatal(err)
	}
	id := packetID(t, sent)
	var wg sync.WaitGroup
	errors := make(chan error, 6)
	amounts := make(chan int64, 3)
	for _, actor := range []int64{a, b, c} {
		wg.Add(1)
		go func(actor int64) {
			defer wg.Done()
			out, err := p.Claim(ctx, actor, id)
			errors <- err
			value, e := strconv.ParseInt(out.AmountFen, 10, 64)
			if e != nil {
				errors <- e
			}
			amounts <- value
		}(actor)
	}
	wg.Wait()
	close(errors)
	close(amounts)
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	var sum int64
	for amount := range amounts {
		if amount <= 0 {
			t.Fatal("zero share")
		}
		sum += amount
	}
	if sum != 101 || balanceFen(t, f, a)+balanceFen(t, f, b)+balanceFen(t, f, c) != 100000 {
		t.Fatal("money not conserved")
	}
	assertReconciles(t, p)
	// Packet snapshots and the message join boundary both survive leave/rejoin.
	req.ClientMessageID = "before-kick"
	sent, err = p.Send(ctx, a, req)
	if err != nil {
		t.Fatal(err)
	}
	id = packetID(t, sent)
	if _, err := f.Social.KickGroup(ctx, a, req.SessionID, []int64{c}); err != nil {
		t.Fatal(err)
	}
	_, err = p.Claim(ctx, c, id)
	assertError(t, err, account.Forbidden)
	if _, err := f.Social.InviteGroup(ctx, a, req.SessionID, []int64{c}); err != nil {
		t.Fatal(err)
	}
	_, err = p.Claim(ctx, c, id)
	assertError(t, err, account.Forbidden)
	_, err = p.Detail(ctx, c, id, 1, 20)
	assertError(t, err, account.Forbidden)
	group, err := f.Social.CreateGroup(ctx, a, []int64{b}, "Snapshot", "snapshot")
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := strconv.ParseInt(group.SessionID, 10, 64)
	req.SessionID = sid
	req.ClientMessageID = "before-invite"
	sent, err = p.Send(ctx, a, req)
	if err != nil {
		t.Fatal(err)
	}
	id = packetID(t, sent)
	if _, err := f.Social.InviteGroup(ctx, a, sid, []int64{c}); err != nil {
		t.Fatal(err)
	}
	_, err = p.Claim(ctx, c, id)
	assertError(t, err, account.Forbidden)
	assertReconciles(t, p)
}

func TestIntegrationPacketRollbackAndDurableExpiry(t *testing.T) {
	f := newFixture(t)
	p := packetService(f)
	ctx := context.Background()
	a, b := f.Users[0].ID, f.Users[1].ID
	fundPacketSender(t, f, 100000)
	sent, err := p.Send(ctx, a, packetRequest(f, "rollback-claim", "1.00"))
	if err != nil {
		t.Fatal(err)
	}
	id := packetID(t, sent)
	constraint := fmt.Sprintf("ALTER TABLE red_packet_receive ADD CONSTRAINT packet_test_claim_failure CHECK(receiver_id<>%d)", b)
	if _, err := f.DB.Exec(constraint); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.DB.Exec("ALTER TABLE red_packet_receive DROP CHECK packet_test_claim_failure") })
	if _, err := p.Claim(ctx, b, id); err == nil {
		t.Fatal("expected injected receipt failure")
	}
	if balanceFen(t, f, b) != 0 {
		t.Fatal("failed claim credited balance")
	}
	assertReconciles(t, p)
	if _, err := f.DB.Exec("ALTER TABLE red_packet_receive DROP CHECK packet_test_claim_failure"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Claim(ctx, b, id); err != nil {
		t.Fatal("claim did not recover", err)
	}
	req := groupPacket(t, f, "partial-expiry", "0.05", 3, 1)
	sent, err = p.Send(ctx, a, req)
	if err != nil {
		t.Fatal(err)
	}
	id = packetID(t, sent)
	claim, err := p.Claim(ctx, b, id)
	if err != nil || !claim.Success {
		t.Fatal(err)
	}
	if _, err := f.DB.Exec("UPDATE packet_state SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE packet_id=?", id); err != nil {
		t.Fatal(err)
	}
	constraint = fmt.Sprintf("ALTER TABLE system_notification ADD CONSTRAINT packet_test_refund_failure CHECK(NOT(receiver_id=%d AND type=111))", a)
	if _, err := f.DB.Exec(constraint); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.DB.Exec("ALTER TABLE system_notification DROP CHECK packet_test_refund_failure") })
	before := balanceFen(t, f, a)
	if _, err := p.Sweep(ctx, 100); err == nil {
		t.Fatal("expected injected refund failure")
	}
	if balanceFen(t, f, a) != before {
		t.Fatal("failed refund credited sender")
	}
	assertReconciles(t, p)
	var attempts int
	if err := f.DB.QueryRow("SELECT attempts FROM packet_retry WHERE packet_id=?", id).Scan(&attempts); err != nil || attempts != 1 {
		t.Fatal("failed refund retry was not durable", err)
	}
	// Hold the failed job in backoff, then prove a one-item batch can progress
	// a healthy sender instead of being stuck behind the failed oldest packet.
	if _, err := f.DB.Exec("UPDATE packet_retry SET next_attempt=UTC_TIMESTAMP(6)+INTERVAL 1 MINUTE WHERE packet_id=?", id); err != nil {
		t.Fatal(err)
	}
	healthy, err := p.Send(ctx, b, packet.SendRequest{SessionID: f.SessionID, ReceiverID: a, ClientMessageID: "healthy-refund", TotalAmount: "0.01", Count: 1})
	if err != nil {
		t.Fatal(err)
	}
	healthyID := packetID(t, healthy)
	if _, err := f.DB.Exec("UPDATE packet_state SET expires_at=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE packet_id=?", healthyID); err != nil {
		t.Fatal(err)
	}
	if count, err := p.Sweep(ctx, 1); err != nil || count != 1 {
		t.Fatal("failed refund starved healthy work", count, err)
	}
	if _, err := f.DB.Exec("ALTER TABLE system_notification DROP CHECK packet_test_refund_failure"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.DB.Exec("UPDATE packet_retry SET next_attempt=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE packet_id=?", id); err != nil {
		t.Fatal(err)
	}
	// Simulate service restart and a disabled sender: the due work is durable,
	// and the refund must not depend on the sender's ability to log in.
	if _, err := f.DB.Exec("UPDATE user SET state=1 WHERE user_id=?", a); err != nil {
		t.Fatal(err)
	}
	restarted := packetService(f)
	job, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); restarted.RunExpiry(job, 10*time.Millisecond) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		var status int
		if err := f.DB.QueryRow("SELECT status FROM red_packet WHERE red_packet_id=?", id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status == packet.Expired {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("expiry worker did not recover due packet")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	if _, err := f.DB.Exec("UPDATE user SET state=0 WHERE user_id=?", a); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	failures := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); failures <- restarted.Expire(ctx, id) }()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	detail, err := p.Detail(ctx, a, id, 1, 20)
	if err != nil || detail.Status != packet.Expired || detail.ReceivedCount != 1 {
		t.Fatal("bad expiry state", detail, err)
	}
	received, _ := strconv.ParseInt(claim.AmountFen, 10, 64)
	refunded, _ := strconv.ParseInt(detail.RefundedAmountFen, 10, 64)
	if received+refunded != 5 || balanceFen(t, f, a) != 99900-received {
		t.Fatal("partial refund not exact")
	}
	expired, err := p.Claim(ctx, f.Users[2].ID, id)
	if err != nil || expired.Success || expired.Status != packet.Expired {
		t.Fatal("expired claim", expired, err)
	}
	retry, err := p.Claim(ctx, b, id)
	if err != nil || !retry.Duplicate || retry.AmountFen != claim.AmountFen {
		t.Fatal("expired receipt retry", retry, err)
	}
	assertReconciles(t, p)
	// A corrupted balance is detected rather than silently repaired.
	if _, err := f.DB.Exec("UPDATE user_balance SET balance=balance+1 WHERE user_id=?", b); err != nil {
		t.Fatal(err)
	}
	report, err := p.Reconcile(ctx)
	if err != nil || len(report.Violations) == 0 {
		t.Fatal("audit missed drift", err)
	}
	if _, err := f.DB.Exec("UPDATE user_balance SET balance=balance-1 WHERE user_id=?", b); err != nil {
		t.Fatal(err)
	}
	assertReconciles(t, p)
	if _, err := f.DB.Exec("DELETE FROM wallet_operation WHERE user_id=? AND related_id=? AND type=1", b, id); err != nil {
		t.Fatal(err)
	}
	report, err = p.Reconcile(ctx)
	if err != nil || len(report.Violations) != 1 || report.Violations[0].Invariant != "operation_matches_journal" {
		t.Fatal("audit missed absent idempotency record", report, err)
	}
	if _, err := f.DB.Exec(`INSERT INTO wallet_operation(operation_key,user_id,amount,type,related_id,balance_log_id) SELECT CONCAT('packet:claim:',related_id),user_id,amount,type,related_id,balance_log_id FROM balance_log WHERE user_id=? AND related_id=? AND type=1`, b, id); err != nil {
		t.Fatal(err)
	}
	assertReconciles(t, p)
}
