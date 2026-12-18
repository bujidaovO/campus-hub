package main

import (
	"campus_hub/internal/database"
	"campus_hub/internal/httpapi"
	"fmt"
	"log"
	"net/http"
	"os"
)

type TLSConfig struct {
	certFile string
	keyFile  string
}

func main() {
	// 先让 run 返回并执行延迟清理，再由 log.Fatal 退出进程。
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	tlsConfig, err := loadTLSConfig()
	if err != nil {
		return fmt.Errorf("load TLS config: %w", err)
	}

	db, err := database.Connect()
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer db.Close()

	err = http.ListenAndServeTLS(
		"127.0.0.1:8080",
		tlsConfig.certFile,
		tlsConfig.keyFile,
		httpapi.NewRouter(db),
	)
	// ListenAndServeTLS 在服务运行时会阻塞，返回时 err 一定非空。
	return fmt.Errorf("HTTPS server: %w", err)
}

func loadTLSConfig() (TLSConfig, error) {
	var cfg TLSConfig

	cfg.certFile = os.Getenv("TLS_CERT_FILE")
	cfg.keyFile = os.Getenv("TLS_KEY_FILE")

	if cfg.certFile == "" || cfg.keyFile == "" {
		return TLSConfig{}, fmt.Errorf("TLS_CERT_FILE and TLS_KEY_FILE must both be set")
	}

	return cfg, nil
}
