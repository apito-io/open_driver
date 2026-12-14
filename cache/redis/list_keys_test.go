package redis

import (
	"context"
	"testing"
)

func TestRedisCacheListKeysNilSafe(t *testing.T) {
	var nilDriver *CacheDriver
	keys, err := nilDriver.ListKeys(context.Background())
	if err != nil {
		t.Fatalf("nil driver error: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("expected empty keys, got %v", keys)
	}

	empty := &CacheDriver{}
	keys, err = empty.ListKeys(context.Background())
	if err != nil {
		t.Fatalf("nil db error: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("expected empty keys, got %v", keys)
	}
}
