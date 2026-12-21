package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"devpulse/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	if err := app.Run(ctx); err != nil {
		slog.Error("DevPulse stopped", "err", err)
		stop()
		os.Exit(1)
	}
	stop()
}
