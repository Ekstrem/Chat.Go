// Package config loads the environment configuration for the standalone
// Messages service. It currently supports only the single-process budgetCQRS
// deployment profile: one Messages host, an explicit command/read PostgreSQL
// pair, and no separate command/query/event roles.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// ProfileBudgetCQRS is the canonical deployment profile supported by cmd/messages.
// The environment value is matched case-insensitively.
const ProfileBudgetCQRS = "budgetCQRS"

const (
	defaultServerPort       = 8090
	defaultEventSchema      = "Commands"
	defaultProjectionSchema = "ReadModel"
)

// Config is the effective Messages host configuration. Connection strings are
// intentionally not included in errors or logs.
type Config struct {
	Profile            string
	ServerPort         int
	CommandStoreDSN    string
	ReadStoreDSN       string
	CommandStoreSchema string
	ReadStoreSchema    string
	RebuildBatchSize   int
}

// Load reads the service environment through getenv. A nil getenv uses the
// current process environment.
func Load(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	value := func(key, fallback string) string {
		if raw := strings.TrimSpace(getenv(key)); raw != "" {
			return raw
		}
		return fallback
	}

	profileInput := value("DEPLOYMENT_PROFILE", ProfileBudgetCQRS)
	if !strings.EqualFold(profileInput, ProfileBudgetCQRS) {
		return Config{}, fmt.Errorf("messages config: DEPLOYMENT_PROFILE=%q is unsupported; only %s is available", profileInput, ProfileBudgetCQRS)
	}
	profile := ProfileBudgetCQRS

	port, err := positiveInt("SERVER_PORT", value("SERVER_PORT", strconv.Itoa(defaultServerPort)))
	if err != nil {
		return Config{}, err
	}
	if port > 65535 {
		return Config{}, errors.New("messages config: SERVER_PORT must be between 1 and 65535")
	}

	commandDSN := value("COMMAND_STORE_CONNECTION", "")
	if commandDSN == "" {
		return Config{}, errors.New("messages config: COMMAND_STORE_CONNECTION is required")
	}
	readDSN := value("READ_STORE_CONNECTION", commandDSN)

	rebuildBatchSize, err := nonNegativeInt("REBUILD_BATCH_SIZE", value("REBUILD_BATCH_SIZE", "0"))
	if err != nil {
		return Config{}, err
	}

	return Config{
		Profile:            profile,
		ServerPort:         port,
		CommandStoreDSN:    commandDSN,
		ReadStoreDSN:       readDSN,
		CommandStoreSchema: value("COMMAND_STORE_SCHEMA", defaultEventSchema),
		ReadStoreSchema:    value("READ_STORE_SCHEMA", defaultProjectionSchema),
		RebuildBatchSize:   rebuildBatchSize,
	}, nil
}

func positiveInt(name, raw string) (int, error) {
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("messages config: %s must be a positive integer", name)
	}
	return parsed, nil
}

func nonNegativeInt(name, raw string) (int, error) {
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("messages config: %s must be a non-negative integer", name)
	}
	return parsed, nil
}
