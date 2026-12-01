package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	_const "github.com/apito-io/engine/const"
	ae "github.com/apito-io/engine/err"
	"github.com/apito-io/engine/models"
	"github.com/apito-io/engine/router"
	"github.com/apito-io/engine/utility"
	odfactory "github.com/apito-io/open_driver/factory"
	"github.com/ilyakaznacheev/cleanenv"
	"github.com/joho/godotenv"
)

const (
	defaultOSSPort      = "5051"
	defaultBrankaKeyDir = ".apito"
	defaultBrankaFile   = "branka.key"
)

func main() {
	if err := godotenv.Overload(".env"); err != nil {
		fmt.Printf("Info: No .env file found or error loading it: %v\n", err)
	}

	var cfg models.Config
	if err := cleanenv.ReadEnv(&cfg); err != nil {
		log.Fatalf("config: %v", err)
	}

	applyOSSDefaults(&cfg, os.LookupEnv)

	keyPath := filepath.Join(defaultBrankaKeyDir, defaultBrankaFile)
	created, err := resolveBrankaKey(&cfg, keyPath)
	if err != nil {
		log.Fatal(err)
	}
	if created {
		log.Printf("Generated BRANKA_KEY at %s", keyPath)
	}

	if err := ensureOSSDirectories(&cfg); err != nil {
		log.Fatalf("failed to prepare data directories: %v", err)
	}

	cfg.DriverFactory = odfactory.NewDefaultFactory()
	cfg.CacheFactory = odfactory.NewDefaultCacheFactory()
	cfg.KVFactory = odfactory.NewDefaultKVFactory()
	// In-process realtime. A functions-enabled host can inject a networked bus.
	cfg.RealtimeBusFactory = odfactory.NewDefaultMemoryRealtimeFactory()
	// Plugins are optional. This host boots without a plugin supervisor.
	cfg.PluginHost = odfactory.NewNoopPluginHost()

	_route, err := router.InitRouter(&cfg)
	if err != nil {
		ae.EwP(err, "Router Init")
		log.Fatal(err)
	}

	port := cfg.ServePort
	if port == "" {
		port = defaultOSSPort
	}
	log.Printf("Apito engine listening on :%s", port)
	if err := _route.Start(":" + port); err != nil {
		log.Fatal(err)
	}
	os.Exit(0)
}

func applyOSSDefaults(cfg *models.Config, lookupEnv func(string) (string, bool)) {
	if cfg == nil {
		return
	}
	if envPort, ok := lookupEnv("SERVE_PORT"); !ok || strings.TrimSpace(envPort) == "" {
		cfg.ServePort = defaultOSSPort
	}
	if envSysDB, ok := lookupEnv("SYSTEM_DB_ENGINE"); !ok || strings.TrimSpace(envSysDB) == "" {
		cfg.SystemDatabaseEngine = _const.SQLiteDriver
	}
	envRT, rtOK := lookupEnv("REALTIME_ENGINE")
	if !rtOK || strings.TrimSpace(envRT) == "" {
		if strings.TrimSpace(cfg.RealtimeNatsURL) == "" {
			cfg.RealtimeEngine = "memory"
		}
	} else if strings.EqualFold(strings.TrimSpace(cfg.RealtimeEngine), "nats") && strings.TrimSpace(cfg.RealtimeNatsURL) == "" {
		cfg.RealtimeEngine = "memory"
	}
	if strings.TrimSpace(cfg.RealtimeEngine) == "" {
		cfg.RealtimeEngine = "memory"
	}
}

func resolveBrankaKey(cfg *models.Config, keyFile string) (bool, error) {
	if cfg == nil {
		return false, errors.New("config is nil")
	}
	if cfg.BrankaKey != "" {
		if len(cfg.BrankaKey) != 32 {
			return false, errors.New("BRANKA_KEY must be exactly 32 bytes")
		}
		return false, nil
	}

	if raw, err := os.ReadFile(keyFile); err == nil {
		key := strings.TrimSpace(string(raw))
		if len(key) == 32 {
			cfg.BrankaKey = key
			return false, nil
		}
		if len(raw) == 32 {
			cfg.BrankaKey = string(raw)
			return false, nil
		}
		return false, fmt.Errorf("%s must contain exactly 32 bytes", keyFile)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("read %s: %w", keyFile, err)
	}

	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return false, fmt.Errorf("generate branka key: %w", err)
	}
	key := base64.RawURLEncoding.EncodeToString(buf)
	if len(key) != 32 {
		return false, fmt.Errorf("internal error: generated branka key length %d != 32", len(key))
	}

	if err := os.MkdirAll(filepath.Dir(keyFile), 0o700); err != nil {
		return false, fmt.Errorf("create %s: %w", filepath.Dir(keyFile), err)
	}
	if err := os.WriteFile(keyFile, []byte(key), 0o600); err != nil {
		return false, fmt.Errorf("write %s: %w", keyFile, err)
	}
	cfg.BrankaKey = key
	return true, nil
}

func ensureOSSDirectories(cfg *models.Config) error {
	if cfg == nil {
		return nil
	}
	if strings.TrimSpace(cfg.SQLiteDataDir) != "" {
		sysDir, err := utility.ExpandPath(filepath.Join(cfg.SQLiteDataDir, "sqlite", "system"))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(sysDir, 0o755); err != nil {
			return err
		}
	}
	if strings.TrimSpace(cfg.DefaultDatabaseDir) != "" {
		projDir, err := utility.ExpandPath(cfg.DefaultDatabaseDir)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(projDir, 0o755); err != nil {
			return err
		}
	}
	return nil
}
