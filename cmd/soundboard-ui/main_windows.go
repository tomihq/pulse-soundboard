//go:build windows

package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/tomihq/live-engine-soundboard/internal/platform/windows/desktop"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := desktop.Run(ctx)
	stop()
	if err != nil {
		os.Exit(1)
	}
}
