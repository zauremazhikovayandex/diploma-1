package config

import (
	"fmt"
	_ "github.com/lib/pq"
	"time"
)

var AppConfig *Config

type Config struct {
	ServiceName        string
	Env                string
	ServerAddr         string
	JWTCookieName      string
	JWTSecretKey       string
	JWTTokenExp        time.Duration
	DBConfig           *DBConfig
	AccrualBaseURL     string
	AccrualHTTPTimeout time.Duration
	AccrualRPM         int
}

type DBConfig struct {
	Database  string `json:"database"`
	User      string `json:"user"`
	Password  string `json:"password"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	PoolSize  int    `json:"poolSize"`
	DBTimeout int    `json:"db-timeout"`
}

func GetDBConfig() *DBConfig {
	config := DBConfig{
		Database:  "aviato",
		User:      "postgres",
		Password:  "postgres",
		Host:      "localhost",
		Port:      5432,
		PoolSize:  50,
		DBTimeout: 5000,
	}
	return &config
}

func InitConfig() {
	AppConfig = &Config{
		ServiceName:        fmt.Sprintf("Diploma-1"),
		Env:                "prod",
		ServerAddr:         ":8080",
		JWTCookieName:      "auth_token",
		JWTSecretKey:       "supersecretkey",
		JWTTokenExp:        time.Hour * 720,
		DBConfig:           GetDBConfig(),
		AccrualBaseURL:     "http://accrual:8080",
		AccrualHTTPTimeout: 3 * time.Second,
		AccrualRPM:         60,
	}
}
