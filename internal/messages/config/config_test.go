package config_test

import (
	"strings"
	"testing"

	"github.com/Ekstrem/Chat.Go/internal/messages/config"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoadDefaultsForBudgetCQRS(t *testing.T) {
	const dsn = "postgres://messages:secret@postgres:5432/chat_messages?sslmode=disable"
	cfg, err := config.Load(env(map[string]string{"COMMAND_STORE_CONNECTION": dsn}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Profile != config.ProfileBudgetCQRS {
		t.Fatalf("Profile = %q, want %q", cfg.Profile, config.ProfileBudgetCQRS)
	}
	if cfg.ServerPort != 8090 {
		t.Fatalf("ServerPort = %d, want 8090", cfg.ServerPort)
	}
	if cfg.CommandStoreDSN != dsn || cfg.ReadStoreDSN != dsn {
		t.Fatalf("DSNs = command %q, read %q; want both to equal command DSN", cfg.CommandStoreDSN, cfg.ReadStoreDSN)
	}
	if cfg.CommandStoreSchema != "Commands" || cfg.ReadStoreSchema != "ReadModel" {
		t.Fatalf("schemas = command %q, read %q; want Commands/ReadModel", cfg.CommandStoreSchema, cfg.ReadStoreSchema)
	}
	if cfg.RebuildBatchSize != 0 {
		t.Fatalf("RebuildBatchSize = %d, want 0 (library default)", cfg.RebuildBatchSize)
	}
}

func TestLoadAcceptsProfileCaseVariants(t *testing.T) {
	for _, input := range []string{"budgetCQRS", "BudgetCQRS", "BudgetCqrs", "budgetcqrs"} {
		t.Run(input, func(t *testing.T) {
			cfg, err := config.Load(env(map[string]string{
				"DEPLOYMENT_PROFILE":       input,
				"COMMAND_STORE_CONNECTION": "postgres://postgres@localhost/chat_messages",
			}))
			if err != nil {
				t.Fatalf("Load() error = %v", err)
			}
			if cfg.Profile != config.ProfileBudgetCQRS {
				t.Fatalf("Profile = %q, want canonical %q", cfg.Profile, config.ProfileBudgetCQRS)
			}
		})
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{
		"DEPLOYMENT_PROFILE":       "budgetCQRS",
		"SERVER_PORT":              "18090",
		"COMMAND_STORE_CONNECTION": "postgres://m:secret@command/chat_messages",
		"READ_STORE_CONNECTION":    "postgres://m:secret@read/chat_messages",
		"COMMAND_STORE_SCHEMA":     "MessagesCommands",
		"READ_STORE_SCHEMA":        "MessagesReadModel",
		"REBUILD_BATCH_SIZE":       "25",
	}))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.ServerPort != 18090 || cfg.RebuildBatchSize != 25 {
		t.Fatalf("port/batch = %d/%d, want 18090/25", cfg.ServerPort, cfg.RebuildBatchSize)
	}
	if cfg.CommandStoreDSN != "postgres://m:secret@command/chat_messages" ||
		cfg.ReadStoreDSN != "postgres://m:secret@read/chat_messages" {
		t.Fatalf("DSNs = command %q, read %q", cfg.CommandStoreDSN, cfg.ReadStoreDSN)
	}
	if cfg.CommandStoreSchema != "MessagesCommands" || cfg.ReadStoreSchema != "MessagesReadModel" {
		t.Fatalf("schemas = command %q, read %q", cfg.CommandStoreSchema, cfg.ReadStoreSchema)
	}
}

func TestLoadRejectsUnsupportedValues(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "unsupported profile",
			env: map[string]string{
				"DEPLOYMENT_PROFILE":       "CQRS",
				"COMMAND_STORE_CONNECTION": "postgres://postgres@localhost/chat_messages",
			},
			want: "DEPLOYMENT_PROFILE",
		},
		{
			name: "missing command DSN",
			env:  map[string]string{},
			want: "COMMAND_STORE_CONNECTION",
		},
		{
			name: "invalid port",
			env: map[string]string{
				"SERVER_PORT":              "not-a-port",
				"COMMAND_STORE_CONNECTION": "postgres://postgres@localhost/chat_messages",
			},
			want: "SERVER_PORT",
		},
		{
			name: "out of range port",
			env: map[string]string{
				"SERVER_PORT":              "70000",
				"COMMAND_STORE_CONNECTION": "postgres://postgres@localhost/chat_messages",
			},
			want: "SERVER_PORT",
		},
		{
			name: "negative rebuild batch",
			env: map[string]string{
				"REBUILD_BATCH_SIZE":       "-1",
				"COMMAND_STORE_CONNECTION": "postgres://postgres@localhost/chat_messages",
			},
			want: "REBUILD_BATCH_SIZE",
		},
		{
			name: "non-numeric rebuild batch",
			env: map[string]string{
				"REBUILD_BATCH_SIZE":       "many",
				"COMMAND_STORE_CONNECTION": "postgres://postgres@localhost/chat_messages",
			},
			want: "REBUILD_BATCH_SIZE",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := config.Load(env(test.env))
			if err == nil {
				t.Fatal("Load() returned nil error")
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %q, want it to mention %q", err, test.want)
			}
		})
	}
}

func TestLoadDoesNotLeakConnectionString(t *testing.T) {
	const secret = "super-secret-password"
	cfg, err := config.Load(env(map[string]string{
		"DEPLOYMENT_PROFILE":       "CQRS",
		"COMMAND_STORE_CONNECTION": "postgres://messages:" + secret + "@postgres/chat_messages",
	}))
	if err == nil {
		t.Fatal("Load() returned nil error for unsupported profile")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked connection secret: %v", err)
	}
	if cfg.CommandStoreDSN != "" {
		t.Fatalf("Config returned on error = %#v", cfg)
	}
}
