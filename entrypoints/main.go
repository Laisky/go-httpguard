package main

import (
	"context"
	"fmt"
	"os"

	httpguard "github.com/Laisky/go-httpguard"
	glog "github.com/Laisky/go-utils/v7/log"
	"github.com/Laisky/zap"
	"github.com/spf13/pflag"
)

func run(ctx context.Context) error {
	pflag.Bool("debug", false, "run in debug mode")
	pflag.Bool("dry", false, "run in dry mode")
	pflag.String("config", "/etc/go-httpguard", "configuration file path")
	pflag.String("host", "", "hostname")
	pflag.String("log-level", "info", "log level")
	pflag.Parse()
	if err := httpguard.Settings.BindPFlags(pflag.CommandLine); err != nil {
		return fmt.Errorf("bind command-line flags: %w", err)
	}
	if err := loadConfig(httpguard.Settings.GetString("config")); err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	logger, err := setupLogger(ctx, httpguard.Settings, glog.Shared)
	if err != nil {
		return fmt.Errorf("configure alerts: %w", err)
	}
	glog.Shared = logger

	controller := httpguard.NewController(
		httpguard.NewAuth(httpguard.Settings.GetString("secret")),
		httpguard.NewAudit(),
		httpguard.NewBackend(),
	)
	if err := controller.Run(); err != nil {
		return fmt.Errorf("run HTTPGuard: %w", err)
	}
	return nil
}

func loadConfig(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open YAML settings: %w", err)
	}
	defer file.Close()
	httpguard.Settings.SetConfigType("yaml")
	if err := httpguard.Settings.ReadConfig(file); err != nil {
		return fmt.Errorf("read YAML settings: %w", err)
	}
	return nil
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := run(ctx); err != nil {
		glog.Shared.Error("HTTPGuard stopped", zap.Error(err))
		cancel()
		os.Exit(1)
	}
}
