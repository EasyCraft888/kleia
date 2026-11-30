package redis_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	goredis "github.com/redis/go-redis/v9"

	"github.com/easycraft/kleia/internal/adapters/redis"
	"github.com/easycraft/kleia/internal/errcode"
	"github.com/easycraft/kleia/internal/gateway"
	"github.com/easycraft/kleia/internal/ports"
)

// The conformance tables of the gateway's Redis ports, on miniredis: one
// per port, each row a contract the core relies on.

func server(t *testing.T) (*miniredis.Miniredis, goredis.UniversalClient) {
	t.Helper()
	redisServer := miniredis.RunT(t)
	client := goredis.NewClient(&goredis.Options{Addr: redisServer.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	return redisServer, client
}

var ctx = context.Background()

func TestJobStoreConformance(t *testing.T) {
	for name, check := range map[string]func(t *testing.T, redisServer *miniredis.Miniredis, jobs *redis.Jobs){
		"a job is read back whole, under its owner": func(t *testing.T, redisServer *miniredis.Miniredis, jobs *redis.Jobs) {
			queuedAt := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
			job := gateway.Job{ID: "j1", Owner: "default", Upstream: "docling", UploadID: "u1", MediaType: "application/pdf",
				State: gateway.JobFailed, QueuedAt: queuedAt, StartedAt: queuedAt.Add(time.Second), FinishedAt: queuedAt.Add(2 * time.Second),
				Error:  &gateway.JobError{Code: errcode.DocumentAnalysisTooLarge, Params: map[string]string{"limit": "1"}, Sentinel: "document.unreadable"},
				Result: &ports.ExtractedText{Chapters: []ports.ExtractedChapter{{Title: "One", Text: "Text."}}}}
			if err := jobs.Put(ctx, job, 15*time.Minute); err != nil {
				t.Fatal(err)
			}
			got, err := jobs.Get(ctx, "default", "j1")
			if err != nil || got.ID != job.ID || got.Owner != job.Owner || got.State != job.State || !got.StartedAt.Equal(job.StartedAt) ||
				got.Error.Sentinel != "document.unreadable" || got.Error.Params["limit"] != "1" || got.Result.Chapters[0].Title != "One" {
				t.Fatalf("got %+v, %v", got, err)
			}
			if ttl := redisServer.TTL("job:default:j1"); ttl != 15*time.Minute {
				t.Errorf("TTL %s", ttl)
			}
			if _, err := jobs.Get(ctx, "other", "j1"); !errors.Is(err, gateway.ErrJobNotFound) {
				t.Errorf("another owner: %v", err)
			}
		},
		"a deleted job is not found": func(t *testing.T, _ *miniredis.Miniredis, jobs *redis.Jobs) {
			_ = jobs.Put(ctx, gateway.Job{ID: "j1", Owner: "default", State: gateway.JobSucceeded}, time.Minute)
			if err := jobs.Delete(ctx, "default", "j1"); err != nil {
				t.Fatal(err)
			}
			if _, err := jobs.Get(ctx, "default", "j1"); !errors.Is(err, gateway.ErrJobNotFound) {
				t.Errorf("after Delete: %v", err)
			}
			if err := jobs.Delete(ctx, "default", "j1"); err != nil {
				t.Errorf("a second Delete: %v", err)
			}
		},
		"unfinished lists the queued and running jobs of every owner": func(t *testing.T, _ *miniredis.Miniredis, jobs *redis.Jobs) {
			for id, state := range map[string]gateway.JobState{"q": gateway.JobQueued, "r": gateway.JobRunning, "s": gateway.JobSucceeded, "l": gateway.JobLost} {
				_ = jobs.Put(ctx, gateway.Job{ID: id, Owner: gateway.Identity("o-" + id), State: state}, time.Hour)
			}
			got, err := jobs.Unfinished(ctx)
			if err != nil || len(got) != 2 {
				t.Fatalf("unfinished %+v, %v", got, err)
			}
		},
		"unfinished reads only the unfinished records, and forgets the expired ones": func(t *testing.T, redisServer *miniredis.Miniredis, jobs *redis.Jobs) {
			_ = jobs.Put(ctx, gateway.Job{ID: "a", Owner: "d", State: gateway.JobQueued}, time.Hour)
			_ = jobs.Put(ctx, gateway.Job{ID: "b", Owner: "d", State: gateway.JobRunning}, time.Minute)
			_ = jobs.Put(ctx, gateway.Job{ID: "a", Owner: "d", State: gateway.JobSucceeded}, time.Hour) // a finished
			_ = jobs.Put(ctx, gateway.Job{ID: "c", Owner: "d", State: gateway.JobQueued}, time.Hour)
			_ = jobs.Delete(ctx, "d", "c")
			if members, _ := redisServer.Members("jobs:unfinished"); len(members) != 1 || members[0] != "job:d:b" {
				t.Fatalf("index %v", members)
			}
			if ttl := redisServer.TTL("jobs:unfinished"); ttl <= 0 {
				t.Errorf("the index has no TTL: %s", ttl)
			}
			redisServer.Del("job:d:b") // expired
			if got, err := jobs.Unfinished(ctx); err != nil || len(got) != 0 {
				t.Fatalf("unfinished %+v, %v", got, err)
			}
			if redisServer.Exists("jobs:unfinished") {
				if members, _ := redisServer.Members("jobs:unfinished"); len(members) != 0 {
					t.Errorf("an expired key kept in the index: %v", members)
				}
			}
		},
		"a corrupted record is an error": func(t *testing.T, redisServer *miniredis.Miniredis, jobs *redis.Jobs) {
			_, _ = redisServer.SAdd("jobs:unfinished", "job:default:bad")
			_ = redisServer.Set("job:default:bad", "{")
			if _, err := jobs.Get(ctx, "default", "bad"); err == nil || errors.Is(err, gateway.ErrJobNotFound) {
				t.Errorf("get: %v", err)
			}
			if _, err := jobs.Unfinished(ctx); err == nil {
				t.Error("unfinished read a corrupted record")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			redisServer, client := server(t)
			check(t, redisServer, redis.NewJobs(client))
		})
	}
}

func TestJobEventsConformance(t *testing.T) {
	for name, check := range map[string]func(t *testing.T, redisServer *miniredis.Miniredis, events *redis.Events){
		"the events are read after a cursor, in order": func(t *testing.T, redisServer *miniredis.Miniredis, events *redis.Events) {
			first, err := events.Append(ctx, "default", "j1", gateway.JobQueued, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := events.Append(ctx, "default", "j1", gateway.JobRunning, time.Hour); err != nil {
				t.Fatal(err)
			}
			all, err := events.Read(ctx, "default", "j1", "")
			if err != nil || len(all) != 2 || all[0].Cursor != first || all[1].State != gateway.JobRunning {
				t.Fatalf("all %+v, %v", all, err)
			}
			after, err := events.Read(ctx, "default", "j1", first)
			if err != nil || len(after) != 1 || after[0].State != gateway.JobRunning {
				t.Fatalf("after %+v, %v", after, err)
			}
			if ttl := redisServer.TTL("events:default:j1"); ttl != time.Hour {
				t.Errorf("TTL %s", ttl)
			}
		},
		"a cursor that is no stream id reads from the start": func(t *testing.T, _ *miniredis.Miniredis, events *redis.Events) {
			_, _ = events.Append(ctx, "default", "j1", gateway.JobQueued, time.Hour)
			got, err := events.Read(ctx, "default", "j1", "(+ evil")
			if err != nil || len(got) != 1 {
				t.Errorf("got %+v, %v", got, err)
			}
		},
		"another owner reads nothing": func(t *testing.T, _ *miniredis.Miniredis, events *redis.Events) {
			_, _ = events.Append(ctx, "default", "j1", gateway.JobQueued, time.Hour)
			if got, err := events.Read(ctx, "other", "j1", ""); err != nil || len(got) != 0 {
				t.Errorf("got %+v, %v", got, err)
			}
		},
		"the stream is capped and deleted": func(t *testing.T, redisServer *miniredis.Miniredis, events *redis.Events) {
			for range 100 {
				_, _ = events.Append(ctx, "default", "j1", gateway.JobQueued, time.Hour)
			}
			if got, _ := events.Read(ctx, "default", "j1", ""); len(got) > 64 {
				t.Errorf("%d events kept", len(got))
			}
			if err := events.Delete(ctx, "default", "j1"); err != nil || redisServer.Exists("events:default:j1") {
				t.Errorf("delete: %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			redisServer, client := server(t)
			check(t, redisServer, redis.NewEvents(client))
		})
	}
}

func TestUploadsConformance(t *testing.T) {
	upload := gateway.Upload{ID: "u1", Owner: "default", Size: 10, SHA256: []byte{1, 2, 3}, State: gateway.UploadReceiving}
	for name, check := range map[string]func(t *testing.T, redisServer *miniredis.Miniredis, uploads *redis.Uploads){
		"a session is read back, confirmed and verified": func(t *testing.T, redisServer *miniredis.Miniredis, uploads *redis.Uploads) {
			if err := uploads.Begin(ctx, upload, time.Hour); err != nil {
				t.Fatal(err)
			}
			redisServer.FastForward(30 * time.Minute)
			if err := uploads.Confirm(ctx, "u1", 4, time.Hour); err != nil {
				t.Fatal(err)
			}
			if ttl := redisServer.TTL("upload:u1"); ttl != time.Hour {
				t.Errorf("the Append did not renew the TTL: %s", ttl)
			}
			if err := uploads.MarkVerified(ctx, "u1"); err != nil {
				t.Fatal(err)
			}
			got, err := uploads.Get(ctx, "u1")
			if err != nil || got.Owner != "default" || got.Size != 10 || got.Offset != 4 || string(got.SHA256) != "\x01\x02\x03" || got.State != gateway.UploadVerified {
				t.Fatalf("got %+v, %v", got, err)
			}
		},
		"an absent session is not found, and never created": func(t *testing.T, redisServer *miniredis.Miniredis, uploads *redis.Uploads) {
			if _, err := uploads.Get(ctx, "u1"); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("get: %v", err)
			}
			if err := uploads.Confirm(ctx, "u1", 4, time.Hour); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("confirm: %v", err)
			}
			if err := uploads.MarkVerified(ctx, "u1"); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("verify: %v", err)
			}
			if redisServer.Exists("upload:u1") {
				t.Error("a session was created")
			}
		},
		"an expired session is not found": func(t *testing.T, redisServer *miniredis.Miniredis, uploads *redis.Uploads) {
			_ = uploads.Begin(ctx, upload, time.Hour)
			redisServer.FastForward(time.Hour + time.Second)
			if _, err := uploads.Get(ctx, "u1"); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("get: %v", err)
			}
		},
		"a deleted session is not found": func(t *testing.T, _ *miniredis.Miniredis, uploads *redis.Uploads) {
			_ = uploads.Begin(ctx, upload, time.Hour)
			if err := uploads.Delete(ctx, "u1"); err != nil {
				t.Fatal(err)
			}
			if _, err := uploads.Get(ctx, "u1"); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("get: %v", err)
			}
		},
		"a corrupted session is an error": func(t *testing.T, redisServer *miniredis.Miniredis, uploads *redis.Uploads) {
			redisServer.HSet("upload:bad", "size", "ten")
			if _, err := uploads.Get(ctx, "bad"); err == nil || errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("get: %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			redisServer, client := server(t)
			check(t, redisServer, redis.NewUploads(client))
		})
	}
}

func TestStoresFailWhenRedisIsDown(t *testing.T) {
	redisServer := miniredis.RunT(t)
	address := redisServer.Addr()
	redisServer.Close()
	client := goredis.NewClient(&goredis.Options{Addr: address, MaxRetries: -1, DialerRetries: 1})
	t.Cleanup(func() { _ = client.Close() })
	jobs, events, uploads := redis.NewJobs(client), redis.NewEvents(client), redis.NewUploads(client)
	for name, err := range map[string]error{
		"get":        func() error { _, err := jobs.Get(ctx, "d", "j"); return err }(),
		"put":        jobs.Put(ctx, gateway.Job{ID: "j"}, time.Minute),
		"delete":     jobs.Delete(ctx, "d", "j"),
		"unfinished": func() error { _, err := jobs.Unfinished(ctx); return err }(),
		"append":     func() error { _, err := events.Append(ctx, "d", "j", gateway.JobQueued, time.Minute); return err }(),
		"read":       func() error { _, err := events.Read(ctx, "d", "j", ""); return err }(),
		"del events": events.Delete(ctx, "d", "j"),
		"begin":      uploads.Begin(ctx, gateway.Upload{ID: "u"}, time.Minute),
		"get upload": func() error { _, err := uploads.Get(ctx, "u"); return err }(),
		"confirm":    uploads.Confirm(ctx, "u", 1, time.Minute),
		"del upload": uploads.Delete(ctx, "u"),
	} {
		if err == nil || errors.Is(err, gateway.ErrJobNotFound) || errors.Is(err, gateway.ErrUploadNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOpen(t *testing.T) {
	redisServer := miniredis.RunT(t)
	client, err := redis.Open(ctx, "redis://"+redisServer.Addr()+"/0")
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Close()
	if _, err := redis.Open(ctx, "http://nowhere"); err == nil {
		t.Error("a non-redis URL opened")
	}
	address := redisServer.Addr()
	redisServer.Close()
	if _, err := redis.Open(ctx, "redis://"+address); err == nil {
		t.Error("a Redis that does not answer opened")
	}
}
