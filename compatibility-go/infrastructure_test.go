//go:build integration

package compatibility_test

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/go-sql-driver/mysql"
	"github.com/hibiken/asynq"
	"github.com/hibiken/asynqmon"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
)

func endpoint(t *testing.T, service, port string) string {
	t.Helper()
	data, err := exec.Command("docker", "compose", "port", service, port).CombinedOutput()
	if err != nil {
		t.Fatalf("resolve %s: %v: %s", service, err, data)
	}
	return strings.TrimSpace(string(data))
}

func receipts(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("mysql", "root@tcp("+endpoint(t, "mysql", "3306")+")/compatibility?timeout=4s&readTimeout=8s&writeTimeout=8s")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	_, err = db.Exec("CREATE TABLE IF NOT EXISTS receipts (business_key VARCHAR(120) PRIMARY KEY) ENGINE=InnoDB")
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("condition unmet after 45s")
}

func TestEntMySQLTransaction(t *testing.T) {
	db := receipts(t)
	driver := entsql.OpenDB(dialect.MySQL, db)
	key := fmt.Sprintf("ent-%d", time.Now().UnixNano())
	builder := entsql.Dialect(dialect.MySQL)
	query, args := builder.Insert("receipts").Columns("business_key").Values(key).Query()
	tx, err := driver.Tx(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(t.Context(), query, args, nil); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM receipts WHERE business_key=?", key).Scan(&count); err != nil || count != 0 {
		t.Fatalf("after rollback: %d, %v", count, err)
	}
	if err := driver.Exec(t.Context(), query, args, nil); err != nil {
		t.Fatal(err)
	}
	if err := driver.Exec(t.Context(), query, args, nil); err == nil {
		t.Fatal("duplicate key accepted")
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM receipts WHERE business_key=?", key).Scan(&count); err != nil || count != 1 {
		t.Fatalf("committed: %d, %v", count, err)
	}
	t.Logf("business_key=%s rollback=0 committed=1", key)
}

func TestOutboxWorker(t *testing.T) {
	db := receipts(t)
	addr := endpoint(t, "redis", "6379")
	opt := asynq.RedisClientOpt{Addr: addr}
	client := asynq.NewClient(opt)
	inspector := asynq.NewInspector(opt)
	t.Cleanup(func() {
		if err := inspector.Close(); err != nil {
			t.Error(err)
		}
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	key := fmt.Sprintf("event-%d", time.Now().UnixNano())
	queue := key
	_, err := db.Exec("CREATE TABLE IF NOT EXISTS outbox (event_id VARCHAR(120) PRIMARY KEY, done BOOL NOT NULL DEFAULT FALSE)")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO receipts VALUES (?)", "source-"+key); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("INSERT INTO outbox (event_id) VALUES (?)", key); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var event string
	if err := db.QueryRow("SELECT event_id FROM outbox WHERE event_id=? AND done=0", key).Scan(&event); err != nil {
		t.Fatal(err)
	}
	var attempts atomic.Int32
	mux := asynq.NewServeMux()
	mux.HandleFunc("record", func(ctx context.Context, task *asynq.Task) error {
		if attempts.Add(1) == 1 {
			return fmt.Errorf("temporary test failure")
		}
		id := string(task.Payload())
		if _, err := db.ExecContext(ctx, "INSERT INTO receipts VALUES (?) ON DUPLICATE KEY UPDATE business_key=business_key", id); err != nil {
			return err
		}
		_, err := db.ExecContext(ctx, "UPDATE outbox SET done=1 WHERE event_id=?", id)
		return err
	})
	mux.HandleFunc("invalid", func(context.Context, *asynq.Task) error { return asynq.SkipRetry })
	server := asynq.NewServer(opt, asynq.Config{Concurrency: 1, Queues: map[string]int{queue: 1}, RetryDelayFunc: func(int, error, *asynq.Task) time.Duration { return time.Second }, DelayedTaskCheckInterval: time.Second})
	enqueue := func(kind string) string {
		info, err := client.Enqueue(asynq.NewTask(kind, []byte(event)), asynq.Queue(queue), asynq.Retention(time.Minute), asynq.MaxRetry(2))
		if err != nil {
			t.Fatal(err)
		}
		return info.ID
	}
	first, duplicate, invalid := enqueue("record"), enqueue("record"), enqueue("invalid")
	q, err := inspector.GetQueueInfo(queue)
	if err != nil || q.Pending != 3 {
		t.Fatalf("initial backlog: %v, %v", q, err)
	}
	monitor := httptest.NewServer(asynqmon.New(asynqmon.Options{RootPath: "/", RedisConnOpt: opt, ReadOnly: true}))
	defer monitor.Close()
	resp, err := http.Get(monitor.URL + "/api/queues")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	if closeErr := resp.Body.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil || resp.StatusCode != 200 || !strings.Contains(string(body), queue) {
		t.Fatalf("asynqmon queue: HTTP %d, %v", resp.StatusCode, err)
	}
	if err := server.Start(mux); err != nil {
		t.Fatal(err)
	}
	defer server.Shutdown()
	waitFor(t, func() bool {
		q, err := inspector.GetQueueInfo(queue)
		return err == nil && q.Completed == 2 && q.Archived == 1
	})
	firstInfo, err := inspector.GetTaskInfo(queue, first)
	if err != nil || firstInfo.Retried != 1 {
		t.Fatalf("retry result: %v, %v", firstInfo, err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM receipts JOIN outbox ON business_key=event_id WHERE event_id=? AND done=1", event).Scan(&count); err != nil || count != 1 {
		t.Fatalf("receipts: %d, %v", count, err)
	}
	t.Logf("event=%s tasks=%s,%s archived=%s attempts=%d receipts=%d", event, first, duplicate, invalid, attempts.Load(), count)
}

func TestRedisCache(t *testing.T) {
	db := receipts(t)
	r := redis.NewClient(&redis.Options{Addr: endpoint(t, "redis", "6379")})
	defer func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}()
	key := fmt.Sprintf("cache-%d", time.Now().UnixNano())
	ctx := t.Context()
	if err := r.Set(ctx, key, "old", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO receipts VALUES (?)", key); err != nil {
		t.Fatal(err)
	}
	if err := r.Del(ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	_, err := r.Get(ctx, key).Result()
	if err != redis.Nil {
		t.Fatalf("expected miss, got %v", err)
	}
	var value string
	if err := db.QueryRow("SELECT business_key FROM receipts WHERE business_key=?", key).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if err := r.Set(ctx, key, value, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	got, err := r.Get(ctx, key).Result()
	if err != nil || got != key {
		t.Fatalf("cache value: %q, %v", got, err)
	}
}

func TestRabbitRedelivery(t *testing.T) {
	db := receipts(t)
	addr := endpoint(t, "rabbitmq", "5672")
	conn, err := amqp.Dial("amqp://guest:guest@" + addr + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	}()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	queue, err := ch.QueueDeclare("", false, false, true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Confirm(false); err != nil {
		t.Fatal(err)
	}
	id := fmt.Sprintf("amqp-%d", time.Now().UnixNano())
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	published, err := ch.PublishWithDeferredConfirmWithContext(ctx, "", queue.Name, true, false, amqp.Publishing{MessageId: id, Body: []byte(id)})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := published.WaitContext(ctx); err != nil || !ok {
		t.Fatalf("confirm %v, %v", ok, err)
	}
	record := func(ch *amqp.Channel, redelivered bool) amqp.Delivery {
		delivery, found, err := ch.Get(queue.Name, false)
		if err != nil || !found || delivery.MessageId != id || delivery.Redelivered != redelivered {
			t.Fatalf("delivery found=%v redelivered=%v err=%v", found, delivery.Redelivered, err)
		}
		if _, err = db.Exec("INSERT INTO receipts VALUES (?) ON DUPLICATE KEY UPDATE business_key=business_key", id); err != nil {
			t.Fatal(err)
		}
		return delivery
	}
	record(ch, false)
	if err := ch.Close(); err != nil {
		t.Fatal(err)
	}
	ch, err = conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	d := record(ch, true)
	if err := d.Ack(false); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM receipts WHERE business_key=?", id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("receipts=%d: %v", count, err)
	}
	t.Logf("message_id=%s confirmed=true redelivered=true receipts=%d", id, count)
}
