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
	m := miniredis.RunT(t)
	c := goredis.NewClient(&goredis.Options{Addr: m.Addr()})
	t.Cleanup(func() { _ = c.Close() })
	return m, c
}

var ctx = context.Background()

func TestJobStoreConformance(t *testing.T) {
	for name, check := range map[string]func(t *testing.T, m *miniredis.Miniredis, s *redis.Jobs){
		"a job is read back whole, under its owner": func(t *testing.T, m *miniredis.Miniredis, s *redis.Jobs) {
			at := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
			j := gateway.Job{ID: "j1", Owner: "default", Upstream: "docling", UploadID: "u1", MediaType: "application/pdf",
				State: gateway.JobFailed, QueuedAt: at, StartedAt: at.Add(time.Second), FinishedAt: at.Add(2 * time.Second),
				Error:  &gateway.JobError{Code: errcode.DocumentAnalysisTooLarge, Params: map[string]string{"limit": "1"}, Sentinel: "document.unreadable"},
				Result: &ports.ExtractedText{Chapters: []ports.ExtractedChapter{{Title: "One", Text: "Text."}}}}
			if err := s.Put(ctx, j, 15*time.Minute); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(ctx, "default", "j1")
			if err != nil || got.ID != j.ID || got.Owner != j.Owner || got.State != j.State || !got.StartedAt.Equal(j.StartedAt) ||
				got.Error.Sentinel != "document.unreadable" || got.Error.Params["limit"] != "1" || got.Result.Chapters[0].Title != "One" {
				t.Fatalf("got %+v, %v", got, err)
			}
			if ttl := m.TTL("job:default:j1"); ttl != 15*time.Minute {
				t.Errorf("TTL %s", ttl)
			}
			if _, err := s.Get(ctx, "other", "j1"); !errors.Is(err, gateway.ErrJobNotFound) {
				t.Errorf("another owner: %v", err)
			}
		},
		"a deleted job is not found": func(t *testing.T, _ *miniredis.Miniredis, s *redis.Jobs) {
			_ = s.Put(ctx, gateway.Job{ID: "j1", Owner: "default", State: gateway.JobSucceeded}, time.Minute)
			if err := s.Delete(ctx, "default", "j1"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Get(ctx, "default", "j1"); !errors.Is(err, gateway.ErrJobNotFound) {
				t.Errorf("after Delete: %v", err)
			}
			if err := s.Delete(ctx, "default", "j1"); err != nil {
				t.Errorf("a second Delete: %v", err)
			}
		},
		"unfinished lists the queued and running jobs of every owner": func(t *testing.T, _ *miniredis.Miniredis, s *redis.Jobs) {
			for id, st := range map[string]gateway.JobState{"q": gateway.JobQueued, "r": gateway.JobRunning, "s": gateway.JobSucceeded, "l": gateway.JobLost} {
				_ = s.Put(ctx, gateway.Job{ID: id, Owner: gateway.Identity("o-" + id), State: st}, time.Hour)
			}
			got, err := s.Unfinished(ctx)
			if err != nil || len(got) != 2 {
				t.Fatalf("unfinished %+v, %v", got, err)
			}
		},
		"unfinished reads only the unfinished records, and forgets the expired ones": func(t *testing.T, m *miniredis.Miniredis, s *redis.Jobs) {
			_ = s.Put(ctx, gateway.Job{ID: "a", Owner: "d", State: gateway.JobQueued}, time.Hour)
			_ = s.Put(ctx, gateway.Job{ID: "b", Owner: "d", State: gateway.JobRunning}, time.Minute)
			_ = s.Put(ctx, gateway.Job{ID: "a", Owner: "d", State: gateway.JobSucceeded}, time.Hour) // a finished
			_ = s.Put(ctx, gateway.Job{ID: "c", Owner: "d", State: gateway.JobQueued}, time.Hour)
			_ = s.Delete(ctx, "d", "c")
			if members, _ := m.Members("jobs:unfinished"); len(members) != 1 || members[0] != "job:d:b" {
				t.Fatalf("index %v", members)
			}
			if ttl := m.TTL("jobs:unfinished"); ttl <= 0 {
				t.Errorf("the index has no TTL: %s", ttl)
			}
			m.Del("job:d:b") // expired
			if got, err := s.Unfinished(ctx); err != nil || len(got) != 0 {
				t.Fatalf("unfinished %+v, %v", got, err)
			}
			if m.Exists("jobs:unfinished") {
				if members, _ := m.Members("jobs:unfinished"); len(members) != 0 {
					t.Errorf("an expired key kept in the index: %v", members)
				}
			}
		},
		"a corrupted record is an error": func(t *testing.T, m *miniredis.Miniredis, s *redis.Jobs) {
			_, _ = m.SAdd("jobs:unfinished", "job:default:bad")
			_ = m.Set("job:default:bad", "{")
			if _, err := s.Get(ctx, "default", "bad"); err == nil || errors.Is(err, gateway.ErrJobNotFound) {
				t.Errorf("get: %v", err)
			}
			if _, err := s.Unfinished(ctx); err == nil {
				t.Error("unfinished read a corrupted record")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, c := server(t)
			check(t, m, redis.NewJobs(c))
		})
	}
}

func TestJobEventsConformance(t *testing.T) {
	for name, check := range map[string]func(t *testing.T, m *miniredis.Miniredis, s *redis.Events){
		"the events are read after a cursor, in order": func(t *testing.T, m *miniredis.Miniredis, s *redis.Events) {
			first, err := s.Append(ctx, "default", "j1", gateway.JobQueued, time.Hour)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Append(ctx, "default", "j1", gateway.JobRunning, time.Hour); err != nil {
				t.Fatal(err)
			}
			all, err := s.Read(ctx, "default", "j1", "")
			if err != nil || len(all) != 2 || all[0].Cursor != first || all[1].State != gateway.JobRunning {
				t.Fatalf("all %+v, %v", all, err)
			}
			after, err := s.Read(ctx, "default", "j1", first)
			if err != nil || len(after) != 1 || after[0].State != gateway.JobRunning {
				t.Fatalf("after %+v, %v", after, err)
			}
			if ttl := m.TTL("events:default:j1"); ttl != time.Hour {
				t.Errorf("TTL %s", ttl)
			}
		},
		"a cursor that is no stream id reads from the start": func(t *testing.T, _ *miniredis.Miniredis, s *redis.Events) {
			_, _ = s.Append(ctx, "default", "j1", gateway.JobQueued, time.Hour)
			got, err := s.Read(ctx, "default", "j1", "(+ evil")
			if err != nil || len(got) != 1 {
				t.Errorf("got %+v, %v", got, err)
			}
		},
		"another owner reads nothing": func(t *testing.T, _ *miniredis.Miniredis, s *redis.Events) {
			_, _ = s.Append(ctx, "default", "j1", gateway.JobQueued, time.Hour)
			if got, err := s.Read(ctx, "other", "j1", ""); err != nil || len(got) != 0 {
				t.Errorf("got %+v, %v", got, err)
			}
		},
		"the stream is capped and deleted": func(t *testing.T, m *miniredis.Miniredis, s *redis.Events) {
			for range 100 {
				_, _ = s.Append(ctx, "default", "j1", gateway.JobQueued, time.Hour)
			}
			if got, _ := s.Read(ctx, "default", "j1", ""); len(got) > 64 {
				t.Errorf("%d events kept", len(got))
			}
			if err := s.Delete(ctx, "default", "j1"); err != nil || m.Exists("events:default:j1") {
				t.Errorf("delete: %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, c := server(t)
			check(t, m, redis.NewEvents(c))
		})
	}
}

func TestUploadsConformance(t *testing.T) {
	up := gateway.Upload{ID: "u1", Owner: "default", Size: 10, SHA256: []byte{1, 2, 3}, State: gateway.UploadReceiving}
	for name, check := range map[string]func(t *testing.T, m *miniredis.Miniredis, s *redis.Uploads){
		"a session is read back, confirmed and verified": func(t *testing.T, m *miniredis.Miniredis, s *redis.Uploads) {
			if err := s.Begin(ctx, up, time.Hour); err != nil {
				t.Fatal(err)
			}
			m.FastForward(30 * time.Minute)
			if err := s.Confirm(ctx, "u1", 4, time.Hour); err != nil {
				t.Fatal(err)
			}
			if ttl := m.TTL("upload:u1"); ttl != time.Hour {
				t.Errorf("the Append did not renew the TTL: %s", ttl)
			}
			if err := s.MarkVerified(ctx, "u1"); err != nil {
				t.Fatal(err)
			}
			got, err := s.Get(ctx, "u1")
			if err != nil || got.Owner != "default" || got.Size != 10 || got.Offset != 4 || string(got.SHA256) != "\x01\x02\x03" || got.State != gateway.UploadVerified {
				t.Fatalf("got %+v, %v", got, err)
			}
		},
		"an absent session is not found, and never created": func(t *testing.T, m *miniredis.Miniredis, s *redis.Uploads) {
			if _, err := s.Get(ctx, "u1"); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("get: %v", err)
			}
			if err := s.Confirm(ctx, "u1", 4, time.Hour); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("confirm: %v", err)
			}
			if err := s.MarkVerified(ctx, "u1"); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("verify: %v", err)
			}
			if m.Exists("upload:u1") {
				t.Error("a session was created")
			}
		},
		"an expired session is not found": func(t *testing.T, m *miniredis.Miniredis, s *redis.Uploads) {
			_ = s.Begin(ctx, up, time.Hour)
			m.FastForward(time.Hour + time.Second)
			if _, err := s.Get(ctx, "u1"); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("get: %v", err)
			}
		},
		"a deleted session is not found": func(t *testing.T, _ *miniredis.Miniredis, s *redis.Uploads) {
			_ = s.Begin(ctx, up, time.Hour)
			if err := s.Delete(ctx, "u1"); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Get(ctx, "u1"); !errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("get: %v", err)
			}
		},
		"a corrupted session is an error": func(t *testing.T, m *miniredis.Miniredis, s *redis.Uploads) {
			m.HSet("upload:bad", "size", "ten")
			if _, err := s.Get(ctx, "bad"); err == nil || errors.Is(err, gateway.ErrUploadNotFound) {
				t.Errorf("get: %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, c := server(t)
			check(t, m, redis.NewUploads(c))
		})
	}
}

func TestStoresFailWhenRedisIsDown(t *testing.T) {
	m := miniredis.RunT(t)
	addr := m.Addr()
	m.Close()
	c := goredis.NewClient(&goredis.Options{Addr: addr, MaxRetries: -1, DialerRetries: 1})
	t.Cleanup(func() { _ = c.Close() })
	jobs, events, uploads := redis.NewJobs(c), redis.NewEvents(c), redis.NewUploads(c)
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
	m := miniredis.RunT(t)
	c, err := redis.Open(ctx, "redis://"+m.Addr()+"/0")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Close()
	if _, err := redis.Open(ctx, "http://nowhere"); err == nil {
		t.Error("a non-redis URL opened")
	}
	addr := m.Addr()
	m.Close()
	if _, err := redis.Open(ctx, "redis://"+addr); err == nil {
		t.Error("a Redis that does not answer opened")
	}
}
