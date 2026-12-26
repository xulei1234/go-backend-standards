//go:build integration

package compatibility_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hibiken/asynq"
)

type planSource struct {
	db            *sql.DB
	key           string
	disabledReads atomic.Int64
}

func (s *planSource) GetConfigs() ([]*asynq.PeriodicTaskConfig, error) {
	var enabled bool
	if err := s.db.QueryRow("SELECT enabled FROM compat_plans WHERE plan_key=?", s.key).Scan(&enabled); err != nil {
		return nil, err
	}
	if !enabled {
		s.disabledReads.Add(1)
		return nil, nil
	}
	return []*asynq.PeriodicTaskConfig{{
		Cronspec: "@every 1s", Task: asynq.NewTask("window", []byte(s.key)),
		Opts: []asynq.Option{asynq.Queue(s.key), asynq.Retention(time.Minute)},
	}}, nil
}

// TestDynamicSchedule 验证计划启停、周期入队和手动补跑使用同一窗口凭证。
func TestDynamicSchedule(t *testing.T) {
	db := receipts(t)
	key := fmt.Sprintf("plan-%d", time.Now().UnixNano())
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS compat_plans (plan_key VARCHAR(120) PRIMARY KEY, enabled BOOL NOT NULL)"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO compat_plans VALUES (?,0)", key); err != nil {
		t.Fatal(err)
	}
	opt := asynq.RedisClientOpt{Addr: endpoint(t, "redis", "6379")}
	source := &planSource{db: db, key: key}
	var ticks atomic.Int64
	mgr, err := asynq.NewPeriodicTaskManager(asynq.PeriodicTaskManagerOpts{
		RedisConnOpt: opt, PeriodicTaskConfigProvider: source, SyncInterval: 100 * time.Millisecond,
		SchedulerOpts: &asynq.SchedulerOpts{PostEnqueueFunc: func(info *asynq.TaskInfo, err error) {
			if err != nil {
				t.Error(err)
				return
			}
			ticks.Add(1)
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := asynq.NewServeMux()
	var handled atomic.Int64
	mux.HandleFunc("window", func(ctx context.Context, task *asynq.Task) error {
		_, err := db.ExecContext(ctx, "INSERT INTO receipts VALUES (?) ON DUPLICATE KEY UPDATE business_key=business_key", string(task.Payload()))
		if err == nil {
			handled.Add(1)
		}
		return err
	})
	worker := asynq.NewServer(opt, asynq.Config{Queues: map[string]int{key: 1}, Concurrency: 1})
	if err := worker.Start(mux); err != nil {
		t.Fatal(err)
	}
	defer worker.Shutdown()
	if err := mgr.Start(); err != nil {
		t.Fatal(err)
	}
	defer mgr.Shutdown()
	if _, err := db.Exec("UPDATE compat_plans SET enabled=1 WHERE plan_key=?", key); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return ticks.Load() > 0 && handled.Load() > 0 })
	if _, err := db.Exec("UPDATE compat_plans SET enabled=0 WHERE plan_key=?", key); err != nil {
		t.Fatal(err)
	}
	reads := source.disabledReads.Load()
	waitFor(t, func() bool { return source.disabledReads.Load() >= reads+2 })
	atStop := ticks.Load()
	client := asynq.NewClient(opt)
	defer func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	}()
	info, err := client.Enqueue(asynq.NewTask("window", []byte(key)), asynq.Queue(key))
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return handled.Load() >= atStop+1 })
	time.Sleep(1300 * time.Millisecond)
	if ticks.Load() != atStop {
		t.Fatal("disabled plan continued enqueuing")
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM receipts WHERE business_key=?", key).Scan(&count); err != nil || count != 1 {
		t.Fatalf("receipts=%d: %v", count, err)
	}
	t.Logf("window=%s periodic=%d manual_task=%s handled=%d receipts=%d", key, atStop, info.ID, handled.Load(), count)
}
