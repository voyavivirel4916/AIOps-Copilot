package queue

import (
	"context"
	"crypto/rand"
	"os"
	"testing"

	"github.com/redis/go-redis/v9"
)

func TestStreamCleanup(t *testing.T) {
	addr := os.Getenv("AIOPS_QUEUE_TEST_REDIS")
	if addr == "" {
		t.Skip("set AIOPS_QUEUE_TEST_REDIS")
	}
	ctx := context.Background()
	client := redis.NewClient(&redis.Options{Addr: addr})
	defer client.Close()
	for _, scenario := range []struct {
		name                       string
		deliver, remove, dropGroup bool
		remaining                  int64
	}{
		{"pending", true, false, false, 0},
		{"already acknowledged", true, false, false, 1},
		{"never delivered", false, false, false, 1},
		{"deleted pending payload", true, true, false, 0},
		{"group missing", true, false, true, 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			s := Stream{Client: client, Key: "aiops:test:cleanup:" + rand.Text()}
			t.Cleanup(func() { client.Del(ctx, s.Key) })
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(client.XGroupCreateMkStream(ctx, s.Key, group, "0").Err())
			id, err := client.XAdd(ctx, &redis.XAddArgs{Stream: s.Key, Values: map[string]any{"schema_version": "99"}}).Result()
			check(err)
			if scenario.deliver {
				check(client.XReadGroup(ctx, &redis.XReadGroupArgs{Group: group, Consumer: "test", Streams: []string{s.Key, ">"}, Count: 1, Block: -1}).Err())
			}
			if scenario.remove {
				check(client.XDel(ctx, s.Key, id).Err())
			}
			if scenario.dropGroup {
				check(client.XGroupDestroy(ctx, s.Key, group).Err())
			}
			if scenario.name == "already acknowledged" {
				check(client.XAck(ctx, s.Key, group, id).Err())
			}
			for range 2 {
				s.process(ctx, redis.XMessage{ID: id})
			}
			n, err := client.XLen(ctx, s.Key).Result()
			check(err)
			if n != scenario.remaining {
				t.Fatalf("stream length %d, want %d", n, scenario.remaining)
			}
			if !scenario.dropGroup {
				pending, err := client.XPending(ctx, s.Key, group).Result()
				check(err)
				if pending.Count != 0 {
					t.Fatalf("pending count %d", pending.Count)
				}
			}
		})
	}
}
