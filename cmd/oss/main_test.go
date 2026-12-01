package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apito-io/engine/models"
)

func TestApplyOSSDefaults(t *testing.T) {
	t.Run("unset env uses oss defaults", func(t *testing.T) {
		cfg := models.Config{
			ServePort:            "5050",
			SystemDatabaseEngine: "coredb",
			RealtimeEngine:       "nats",
		}
		applyOSSDefaults(&cfg, func(string) (string, bool) { return "", false })

		if cfg.ServePort != "5051" {
			t.Fatalf("ServePort = %q, want 5051", cfg.ServePort)
		}
		if cfg.SystemDatabaseEngine != "sqlite" {
			t.Fatalf("SystemDatabaseEngine = %q, want sqlite", cfg.SystemDatabaseEngine)
		}
		if cfg.RealtimeEngine != "memory" {
			t.Fatalf("RealtimeEngine = %q, want memory", cfg.RealtimeEngine)
		}
	})

	t.Run("explicit env respected except nats without URL", func(t *testing.T) {
		cfg := models.Config{
			ServePort:            "6060",
			SystemDatabaseEngine: "sqlite",
			RealtimeEngine:       "nats",
		}
		env := map[string]string{
			"SERVE_PORT":       "6060",
			"SYSTEM_DB_ENGINE": "sqlite",
			"REALTIME_ENGINE":  "nats",
		}
		applyOSSDefaults(&cfg, func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		})
		if cfg.ServePort != "6060" {
			t.Fatalf("ServePort = %q, want 6060", cfg.ServePort)
		}
		if cfg.RealtimeEngine != "memory" {
			t.Fatalf("RealtimeEngine = %q, want memory when nats has no URL", cfg.RealtimeEngine)
		}

		cfg.RealtimeEngine = "nats"
		cfg.RealtimeNatsURL = "nats://127.0.0.1:4222"
		applyOSSDefaults(&cfg, func(k string) (string, bool) {
			v, ok := env[k]
			return v, ok
		})
		if cfg.RealtimeEngine != "nats" {
			t.Fatalf("RealtimeEngine = %q, want nats when URL is provided", cfg.RealtimeEngine)
		}
	})
}

func TestResolveBrankaKey(t *testing.T) {
	t.Run("generates and reuses 32-byte key with 0600 mode", func(t *testing.T) {
		dir := t.TempDir()
		keyPath := filepath.Join(dir, ".apito", "branka.key")

		var cfg1 models.Config
		created, err := resolveBrankaKey(&cfg1, keyPath)
		if err != nil {
			t.Fatalf("resolveBrankaKey create: %v", err)
		}
		if !created {
			t.Fatal("expected created=true")
		}
		if len(cfg1.BrankaKey) != 32 {
			t.Fatalf("key length = %d, want 32", len(cfg1.BrankaKey))
		}
		info, err := os.Stat(keyPath)
		if err != nil {
			t.Fatalf("stat keyPath: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %o, want 0600", info.Mode().Perm())
		}

		var cfg2 models.Config
		created2, err := resolveBrankaKey(&cfg2, keyPath)
		if err != nil {
			t.Fatalf("resolveBrankaKey reuse: %v", err)
		}
		if created2 {
			t.Fatal("expected created=false on reuse")
		}
		if cfg2.BrankaKey != cfg1.BrankaKey {
			t.Fatal("reused key does not match generated key")
		}
	})

	t.Run("rejects invalid length env key without leaking it", func(t *testing.T) {
		cfg := models.Config{BrankaKey: "too-short-secret"}
		_, err := resolveBrankaKey(&cfg, filepath.Join(t.TempDir(), "branka.key"))
		if err == nil {
			t.Fatal("expected error for non-32-byte BRANKA_KEY")
		}
		if err.Error() != "BRANKA_KEY must be exactly 32 bytes" {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(err.Error(), "too-short-secret") {
			t.Fatal("error leaked secret key")
		}
	})
}

func TestEnsureOSSDirectories(t *testing.T) {
	dir := t.TempDir()
	cfg := models.Config{
		SQLiteDataDir:      filepath.Join(dir, "data"),
		DefaultDatabaseDir: filepath.Join(dir, "proj"),
	}
	if err := ensureOSSDirectories(&cfg); err != nil {
		t.Fatalf("ensureOSSDirectories: %v", err)
	}
	for _, want := range []string{
		filepath.Join(dir, "data", "sqlite", "system"),
		filepath.Join(dir, "proj"),
	} {
		info, err := os.Stat(want)
		if err != nil || !info.IsDir() {
			t.Fatalf("expected directory %s to exist: %v", want, err)
		}
	}
}
