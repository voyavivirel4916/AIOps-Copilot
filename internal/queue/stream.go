package queue

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/voyavivirel4916/AIOps-Copilot/internal/executor"
)

type Stream struct {
	Store    Store
	Client   *redis.Client
	Key      string
	Consumer string
	Analyze  func(context.Context, string) (string, error)
}

const group = "diagnoses"

func (s Stream) Run(ctx context.Context, workers int) {
	var wg sync.WaitGroup
	wg.Go(func() {
		for ctx.Err() == nil {
			err := s.publish(ctx)
			if err != nil {
				if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
					slog.Warn("queue publish failed", "error", err)
				}
				pause(ctx, 50*time.Millisecond)
			}
		}
	})
	for range workers {
		wg.Go(func() { s.consume(ctx) })
	}
	wg.Wait()
}

func (s Stream) publish(ctx context.Context) error {
	t, err := s.Store.reserve(ctx)
	if err != nil {
		return err
	}
	if err = s.Client.XAdd(ctx, &redis.XAddArgs{Stream: s.Key, Values: map[string]any{"schema_version": "1", "diagnosis_id": t.id, "dispatch_version": t.version}}).Err(); err != nil {
		return err
	}
	return s.Store.published(ctx, t)
}

func (s Stream) consume(ctx context.Context) {
	cursor := "0-0"
	for ctx.Err() == nil {
		reclaimed, next, err := s.Client.XAutoClaim(ctx, &redis.XAutoClaimArgs{Stream: s.Key, Group: group, Consumer: s.Consumer, MinIdle: 90 * time.Second, Start: cursor, Count: 1}).Result()
		if err == nil {
			cursor = next
			for _, m := range reclaimed {
				s.process(ctx, m)
			}
			streams, readErr := s.Client.XReadGroup(ctx, &redis.XReadGroupArgs{Group: group, Consumer: s.Consumer, Streams: []string{s.Key, ">"}, Count: 1, Block: 250 * time.Millisecond}).Result()
			err = readErr
			for _, stream := range streams {
				for _, m := range stream.Messages {
					s.process(ctx, m)
				}
			}
		}
		if err == nil || errors.Is(err, redis.Nil) {
			continue
		}
		if strings.HasPrefix(err.Error(), "NOGROUP") {
			err = s.Client.XGroupCreateMkStream(ctx, s.Key, group, "0").Err()
			if err == nil || strings.HasPrefix(err.Error(), "BUSYGROUP") {
				cursor = "0-0"
				continue
			}
		}
		if ctx.Err() == nil {
			slog.Warn("queue read failed", "error", err)
		}
		pause(ctx, 250*time.Millisecond)
	}
}

func (s Stream) process(ctx context.Context, m redis.XMessage) {
	id, ok := m.Values["diagnosis_id"].(string)
	defer executor.RecoverHandler(id, "redis.process")
	if !ok || id == "" || m.Values["schema_version"] != "1" {
		slog.Warn("invalid diagnosis message", "message_id", m.ID)
	} else {
		a, owned, err := s.Store.claim(ctx, id)
		if err != nil {
			slog.Warn("queue claim failed", "error", err)
			return
		}
		if owned {
			analysisCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
			result, analysisErr := executor.RunTask(id, "redis.analyze", func() (string, error) {
				return s.Analyze(analysisCtx, a.logs)
			})
			if analysisCtx.Err() != nil {
				analysisErr = analysisCtx.Err()
			}
			cancel()
			if ctx.Err() != nil {
				return
			}
			if committed, err := s.Store.finish(ctx, a, result, analysisErr); err != nil || !committed {
				slog.Warn("queue result not committed", "error", err)
				return
			}
		} else {
			// Duplicates, obsolete notifications and missing tasks require no execution.
			slog.Debug("diagnosis notification skipped", "diagnosis_id", id)
		}
	}
	if err := ackAndDelete.Run(ctx, s.Client, []string{s.Key}, group, m.ID).Err(); err != nil {
		slog.Warn("queue ack and cleanup failed", "error", err)
	}
}

// The stream has one consumer group. Delete only an entry this call acknowledged.
var ackAndDelete = redis.NewScript(`
local acked = redis.call('XACK', KEYS[1], ARGV[1], ARGV[2])
if acked == 1 then
    redis.call('XDEL', KEYS[1], ARGV[2])
end
return acked
`)

func pause(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
