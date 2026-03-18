package config

import (
	"os"
	"strconv"
)

// Config — конфигурация микросервиса.
type Config struct {
	DeploymentRole string
	Server         ServerConfig
	CommandStore   CommandStoreConfig
	EventBus       EventBusConfig
	ReadStore      ReadStoreConfig
}

// ServerConfig — настройки HTTP-сервера.
type ServerConfig struct {
	Port int
}

// CommandStoreConfig — настройки Event Store.
type CommandStoreConfig struct {
	Provider         string // Postgres, Mongo
	ConnectionString string
	SchemaName       string
}

// EventBusConfig — настройки EventBus.
type EventBusConfig struct {
	Strategy         string // InMemory, Kafka, Postgres
	ConnectionString string
	BootstrapServers string
	TopicPrefix      string
	GroupID          string
}

// ReadStoreConfig — настройки Read Store.
type ReadStoreConfig struct {
	Provider         string // Postgres, Redis, Scylla
	ConnectionString string
	SchemaName       string
}

// Load загружает конфигурацию из переменных окружения.
func Load() *Config {
	return &Config{
		DeploymentRole: getEnv("DEPLOYMENT_ROLE", "All"),
		Server: ServerConfig{
			Port: getEnvInt("SERVER_PORT", 8080),
		},
		CommandStore: CommandStoreConfig{
			Provider:         getEnv("COMMAND_STORE_PROVIDER", "Postgres"),
			ConnectionString: getEnv("COMMAND_STORE_CONNECTION", "postgres://postgres:postgres@localhost:5432/chat?sslmode=disable"),
			SchemaName:       getEnv("COMMAND_STORE_SCHEMA", "commands"),
		},
		EventBus: EventBusConfig{
			Strategy:         getEnv("EVENT_BUS_STRATEGY", "InMemory"),
			ConnectionString: getEnv("EVENT_BUS_CONNECTION", ""),
			BootstrapServers: getEnv("EVENT_BUS_KAFKA_BOOTSTRAP", "localhost:9092"),
			TopicPrefix:      getEnv("EVENT_BUS_KAFKA_TOPIC_PREFIX", "chat-events"),
			GroupID:          getEnv("EVENT_BUS_KAFKA_GROUP_ID", "chat-group"),
		},
		ReadStore: ReadStoreConfig{
			Provider:         getEnv("READ_STORE_PROVIDER", "Postgres"),
			ConnectionString: getEnv("READ_STORE_CONNECTION", ""),
			SchemaName:       getEnv("READ_STORE_SCHEMA", "read_model"),
		},
	}
}

func getEnv(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return defaultValue
}
