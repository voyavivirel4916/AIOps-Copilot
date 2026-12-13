package queue

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/domain"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
)

func TestStreamPanic(t *testing.T) {
	dsn := os.Getenv("AIOPS_QUEUE_TEST_DSN")
	addr := os.Getenv("AIOPS_QUEUE_TEST_REDIS")
	if dsn == "" || addr == "" {
		t.Skip("requires isolated MySQL and Redis")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	client := redis.NewClient(&redis.Options{Addr: addr})
	defer client.Close()
	id := "panic-" + time.Now().Format("150405.000000000")
	s := Stream{Store: Store{DB: db, Capacity: 1}, Client: client, Key: "aiops:test:" + id}
	defer client.Del(ctx, s.Key)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(client.XGroupCreateMkStream(ctx, s.Key, group, "0").Err())
	d, err := domain.NewDiagnosis(id, "inc-002")
	check(err)
	created, err := s.Store.Accept(ctx, d)
	check(err)
	if !created {
		t.Fatal("duplicate fixture")
	}
	// First lose the lease during analysis. The same notification must remain pending.
	s.Analyze = func(context.Context, string) (string, error) {
		_, err := db.ExecContext(ctx, "UPDATE diagnosis_outbox SET lease_until=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE diagnosis_id=?", id)
		check(err)
		panic("analyzer panic")
	}
	var expired redis.XMessage
	for i, want := range []string{"running", "pending", "failed"} {
		_, err := client.XAdd(ctx, &redis.XAddArgs{Stream: s.Key, Values: map[string]any{"diagnosis_id": id, "schema_version": "1"}}).Result()
		check(err)
		rows, err := client.XReadGroup(ctx, &redis.XReadGroupArgs{Group: group, Consumer: "single", Streams: []string{s.Key, ">"}, Count: 1, Block: -1}).Result()
		check(err)
		s.process(ctx, rows[0].Messages[0])
		if i == 0 {
			expired = rows[0].Messages[0]
		}
		var status string
		check(db.QueryRowContext(ctx, "SELECT status FROM diagnoses WHERE id=?", id).Scan(&status))
		pending, err := client.XPending(ctx, s.Key, group).Result()
		check(err)
		if status != want || pending.Count != 1 || pending.Lower != expired.ID {
			t.Fatalf("attempt %d: status=%s pending=%d", i+1, status, pending.Count)
		}
		s.Analyze = func(context.Context, string) (string, error) { panic("analyzer panic") }
		if i == 1 {
			var scheduled bool
			check(db.QueryRowContext(ctx, "SELECT attempt=2 AND lease_until IS NULL AND available_at=publish_at FROM diagnosis_outbox WHERE diagnosis_id=?", id).Scan(&scheduled))
			if !scheduled {
				t.Fatal("retry was not scheduled")
			}
			_, err = db.ExecContext(ctx, "UPDATE diagnosis_outbox SET available_at=UTC_TIMESTAMP(6) WHERE diagnosis_id=?", id)
			check(err)
		}
	}
	// Replaying the stale delivery after terminal failure must only clean it up.
	s.Analyze = func(context.Context, string) (string, error) {
		t.Fatal("terminal task executed again")
		return "", nil
	}
	s.process(ctx, expired)
	pending, err := client.XPending(ctx, s.Key, group).Result()
	check(err)
	length, err := client.XLen(ctx, s.Key).Result()
	check(err)
	if pending.Count != 0 || length != 0 {
		t.Fatalf("pending=%d stream length=%d", pending.Count, length)
	}
}

func TestReliableQueue(t *testing.T) {
	dsn := os.Getenv("AIOPS_QUEUE_TEST_DSN")
	if dsn == "" {
		t.Skip("set AIOPS_QUEUE_TEST_DSN to a fresh isolated schema with migrations and seed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	client := redis.NewClient(&redis.Options{Addr: os.Getenv("AIOPS_QUEUE_TEST_REDIS")})
	defer client.Close()
	store := Store{DB: db, Capacity: 1}
	prefix := time.Now().Format("150405.000000000") + "-"
	create := func(id string) error {
		d, err := domain.NewDiagnosis(prefix+id, "inc-002")
		if err != nil {
			return err
		}
		ok, err := store.Accept(ctx, d)
		if !ok && err == nil {
			return errors.New("duplicate fixture")
		}
		return err
	}
	if err = create("queue-one"); err != nil {
		t.Fatal(err)
	}
	if err = create("queue-two"); !errors.Is(err, executor.ErrQueueFull) {
		t.Fatalf("expected capacity: %v", err)
	}
	type reservation struct {
		ticket ticket
		err    error
	}
	reservations := make(chan reservation, 2)
	for range 2 {
		go func() { ticket, err := store.reserve(ctx); reservations <- reservation{ticket, err} }()
	}
	var old ticket
	var winners int
	for range 2 {
		candidate := <-reservations
		if candidate.err == nil {
			old = candidate.ticket
			winners++
		} else if !errors.Is(candidate.err, sql.ErrNoRows) {
			t.Fatal(candidate.err)
		}
	}
	if winners != 1 {
		t.Fatalf("expected one publish lease, got %d", winners)
	}
	type claimResult struct {
		attempt attempt
		owned   bool
		err     error
	}
	claims := make(chan claimResult, 2)
	for range 2 {
		go func() { a, owned, err := store.claim(ctx, old.id); claims <- claimResult{a, owned, err} }()
	}
	var a attempt
	winners = 0
	for range 2 {
		candidate := <-claims
		if candidate.err != nil {
			t.Fatal(candidate.err)
		}
		if candidate.owned {
			a = candidate.attempt
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("expected one execution lease, got %d", winners)
	}
	var ok bool
	if _, ok, err = store.claim(ctx, old.id); ok || err != nil {
		t.Fatalf("duplicate claim: %v %v", ok, err)
	}
	if _, err = db.ExecContext(ctx, "UPDATE diagnosis_outbox SET lease_until=UTC_TIMESTAMP(6)-INTERVAL 1 SECOND WHERE diagnosis_id=?", old.id); err != nil {
		t.Fatal(err)
	}
	stale := a
	a, ok, err = store.claim(ctx, old.id)
	if err != nil || !ok || a.version <= stale.version {
		t.Fatalf("lease recovery: %v %v", ok, err)
	}
	if ok, err = store.finish(ctx, stale, "stale", nil); ok || err != nil {
		t.Fatalf("stale write: %v %v", ok, err)
	}
	if ok, err = store.finish(ctx, a, "", errors.New("temporary")); err != nil || !ok {
		t.Fatalf("retry: %v %v", ok, err)
	}
	if err = store.published(ctx, old); err != nil {
		t.Fatal(err)
	}
	var seconds int
	if err = db.QueryRow("SELECT TIMESTAMPDIFF(SECOND,UTC_TIMESTAMP(6),publish_at) FROM diagnosis_outbox WHERE diagnosis_id=?", prefix+"queue-one").Scan(&seconds); err != nil || seconds > 2 {
		t.Fatalf("stale publish overwrote retry: %d %v", seconds, err)
	}
	stream := Stream{Store: store, Client: client, Key: "aiops:test:" + time.Now().Format("150405.000000000"), Consumer: "test", Analyze: func(context.Context, string) (string, error) { return "ok", nil }}
	if err = client.XGroupCreateMkStream(ctx, stream.Key, group, "0").Err(); err != nil {
		t.Fatal(err)
	}
	// Deliver an unsupported message to a dead consumer and age its PEL entry.
	bad, err := client.XAdd(ctx, &redis.XAddArgs{Stream: stream.Key, Values: map[string]any{"schema_version": "99", "diagnosis_id": old.id}}).Result()
	if err != nil {
		t.Fatal(err)
	}
	if err = client.XReadGroup(ctx, &redis.XReadGroupArgs{Group: group, Consumer: "dead", Streams: []string{stream.Key, ">"}, Count: 1, Block: -1}).Err(); err != nil {
		t.Fatal(err)
	}
	if err = client.Do(ctx, "XCLAIM", stream.Key, group, "dead", 0, bad, "IDLE", 91000).Err(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); stream.Run(ctx, 2) }()
	defer func() { cancel(); <-done }()
	await := func(id string) {
		t.Helper()
		for ctx.Err() == nil {
			var status string
			if err := db.QueryRowContext(ctx, "SELECT status FROM diagnoses WHERE id=?", prefix+id).Scan(&status); err != nil {
				t.Fatal(err)
			}
			if status == "completed" {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("not completed", id)
	}
	await("queue-one")
	if messages, err := client.XRange(ctx, stream.Key, bad, bad).Result(); err != nil || len(messages) != 0 {
		t.Fatalf("reclaimed unsupported message must be ACKed and removed: %v %v", messages, err)
	}
	if err = client.XGroupDestroy(ctx, stream.Key, group).Err(); err != nil {
		t.Fatal(err)
	}
	if err = create("queue-two"); err != nil {
		t.Fatal(err)
	}
	await("queue-two")
	if container := os.Getenv("AIOPS_QUEUE_TEST_RESTART_CONTAINER"); container != "" {
		if container != "aiops-q-redis" {
			t.Fatal("restart requires the dedicated aiops-q-redis test container")
		}
		if err = create("queue-restart"); err != nil {
			t.Fatal(err)
		}
		if output, err := exec.CommandContext(ctx, "docker", "restart", container).CombinedOutput(); err != nil {
			t.Fatalf("restart: %v %s", err, output)
		}
		await("queue-restart")
	}
}
