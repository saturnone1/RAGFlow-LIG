package server

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

type contendedKeyStore struct {
	reads int
	value string
	err   error
}

func (s *contendedKeyStore) Get(context.Context, string) (string, error) {
	s.reads++
	if s.reads == 1 {
		return "", nil
	}
	return s.value, s.err
}
func (*contendedKeyStore) Set(context.Context, string, string, time.Duration) bool { return false }
func (*contendedKeyStore) SetNX(context.Context, string, string, time.Duration) (bool, error) {
	return false, nil
}

func TestSharedKeyNeverFallsBackToAnUnstoredLocalKey(t *testing.T) {
	for _, store := range []*contendedKeyStore{{}, {err: errors.New("storage unavailable")}} {
		value, err := GetOrCreateKey(t.Context(), store, SecretKeyRedisKey, "must-not-use-local-key")
		if err == nil || value != "" {
			t.Fatal("unconfirmed local key escaped after a competing writer")
		}
	}
}

type synchronizedKeyStore struct {
	mu      sync.Mutex
	value   string
	creates int
}

func (s *synchronizedKeyStore) Get(context.Context, string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value, nil
}
func (*synchronizedKeyStore) Set(context.Context, string, string, time.Duration) bool { return false }
func (s *synchronizedKeyStore) SetNX(_ context.Context, _ string, value string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ttl != 0 {
		return false, errors.New("shared key must not expire")
	}
	if s.value != "" {
		return false, nil
	}
	s.value = value
	s.creates++
	return true, nil
}

func TestSharedKeyIsIdenticalAcrossConcurrentInstancesAndRestarts(t *testing.T) {
	store := &synchronizedKeyStore{}
	var group sync.WaitGroup
	values := make(chan string, 32)
	for i := 0; i < cap(values); i++ {
		group.Go(func() {
			value, err := GetOrCreateKey(t.Context(), store, SecretKeyRedisKey, fmt.Sprintf("instance-key-%d", i))
			if err != nil {
				t.Error(err)
				return
			}
			values <- value
		})
	}
	group.Wait()
	close(values)
	for value := range values {
		if value != store.value {
			t.Fatal("instance used a different key")
		}
	}
	if store.creates != 1 {
		t.Fatalf("shared key created %d times", store.creates)
	}
	restarted, err := GetOrCreateKey(t.Context(), store, SecretKeyRedisKey, "new-process-random-key")
	if err != nil || restarted != store.value {
		t.Fatal("restart replaced shared key")
	}
}
