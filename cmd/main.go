package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"supportai/internal/app"
	"syscall"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	c, err := app.LoadConfig()
	if err != nil {
		logger.Error("configuration invalid", "error", err.Error())
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.Run(ctx, c, logger); err != nil {
		logger.Error("service stopped", "error", err.Error())
		os.Exit(1)
	}
}
