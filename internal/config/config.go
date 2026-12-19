package config

import (
	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

type PostgresConfig struct {
	Database      string `env:"POSTGRES_DATABASE"`
	Password      string `env:"POSTGRES_PASSWORD"`
	Host          string `env:"POSTGRES_HOST"`
	Port          string `env:"POSTGRES_PORT"`
	Username      string `env:"POSTGRES_USER"`
	MigrationsDir string `env:"POSTGRES_MIGRATIONS_DIR"`
	SSLMode       string `env:"POSTGRES_SSLMODE"`
}

type ConsumerConfig struct {
	Brokers []string `env:"CONSUMER_BROKERS,required" envSeparator:","`
	Topic   string   `env:"CONSUMER_TOPIC,required"`
	GroupID string   `env:"CONSUMER_GROUP_ID,required"`
}

type Config struct {
	PostgresConfig            PostgresConfig
	ConsumerConfig            ConsumerConfig
	NotificationTopic         string `env:"NOTIFICATION_TOPIC"`
	PersonalURL               string `env:"PERSONAL_URL" envDefault:"http://personal:8080"`
	CategoryURL               string `env:"CATEGORY_MODEL_URL"`
	CategoryModel             string `env:"CATEGORY_MODEL" envDefault:"qwen2.5-0.5b-instruct"`
	TimepadNotificationRadius int    `env:"TIMEPAD_NOTIFICATION_RADIUS_METERS" envDefault:"3000"`
}

func NewConfig() (*Config, error) {
	if err := godotenv.Load("internal/config/.env"); err != nil {
		return nil, err
	}
	cfg := &Config{}

	if err := env.Parse(cfg); err != nil {
		return nil, err
	}

	return cfg, nil
}
