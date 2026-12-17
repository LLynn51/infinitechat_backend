package integration_test

import (
	"backend/common/events"
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
)

type captureEvents struct {
	mu       sync.Mutex
	failKey  string
	fail     bool
	captured []events.Envelope
}

func (s *captureEvents) Publish(_ context.Context, e events.Envelope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail && s.failKey == e.Key {
		return errors.New("test transport unavailable")
	}
	s.captured = append(s.captured, e)
	return nil
}
func TestIntegrationOutboxOrderingBackoffAndLeadership(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a := f.Users[0].ID
	for i := 0; i < 3; i++ {
		if _, err := f.Messages.Send(ctx, a, f.request("bus-order-"+strconv.Itoa(i), "ordered")); err != nil {
			t.Fatal(err)
		}
	}
	key := strconv.FormatInt(f.SessionID, 10)
	sink := &captureEvents{fail: true, failKey: key}
	publisher := &events.Outbox{DB: f.DB, Sink: sink}
	if _, err := publisher.Tick(ctx); err == nil {
		t.Fatal("expected transport failure")
	}
	var attempts, published int
	if err := f.DB.QueryRow("SELECT SUM(attempts),SUM(published_at IS NOT NULL) FROM event_outbox WHERE topic=? AND aggregate_key=?", events.MessageTopic, key).Scan(&attempts, &published); err != nil || attempts != 1 || published != 0 {
		t.Fatal("failed event was not retained", attempts, published, err)
	}
	if _, err := publisher.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	for _, e := range sink.captured {
		if e.Key == key {
			t.Fatal("later sequence bypassed failed head")
		}
	}
	if _, err := f.DB.Exec("UPDATE event_outbox SET next_attempt=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE topic=? AND aggregate_key=?", events.MessageTopic, key); err != nil {
		t.Fatal(err)
	}
	sink.fail = false
	// Multiple independent publishers must serialize the head of each stream.
	var wg sync.WaitGroup
	failures := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := (&events.Outbox{DB: f.DB, Sink: sink}).Tick(ctx); failures <- err }()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 5; i++ {
		if _, err := publisher.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	seq := int64(0)
	for _, e := range sink.captured {
		if e.Topic != events.MessageTopic || e.Key != key {
			continue
		}
		var next int64
		if err := f.DB.QueryRow("SELECT CAST(JSON_UNQUOTE(JSON_EXTRACT(payload,'$.message.seq')) AS UNSIGNED) FROM event_outbox WHERE event_id=?", e.EventID).Scan(&next); err != nil {
			t.Fatal(err)
		}
		if next != seq+1 {
			t.Fatal("duplicate or out-of-order publication", next, seq)
		}
		seq = next
	}
	if seq != 3 {
		t.Fatal("publication did not recover", seq)
	}
	// Invalid persisted metadata is quarantined without claiming publication.
	if _, err := f.DB.Exec("INSERT INTO event_outbox(event_id,aggregate_key,topic,payload) VALUES(?,?,?,'{}')", int64(9223372036854775800), strconv.FormatInt(a, 10), events.MessageTopic); err != nil {
		t.Fatal(err)
	}
	if _, err := publisher.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	var quarantined int
	if err := f.DB.QueryRow("SELECT COUNT(*) FROM outbox_quarantine WHERE event_id=?", int64(9223372036854775800)).Scan(&quarantined); err != nil || quarantined != 1 {
		t.Fatal("poison outbox record not quarantined", err)
	}
	t.Cleanup(func() { f.DB.Exec("DELETE FROM outbox_quarantine WHERE event_id=?", int64(9223372036854775800)) })
}
