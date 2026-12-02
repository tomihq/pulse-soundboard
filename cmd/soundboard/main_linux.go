package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/tomihq/live-engine-soundboard/internal/platform/linux"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

type platformOptions struct {
	playOnce bool
}

func (o *platformOptions) registerFlags() {
	flag.BoolVar(&o.playOnce, "play", false, "play the clip once and exit")
}

func (o platformOptions) run(clip playback.Clip) error {
	player, err := linux.NewPlayer(clip)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if o.playOnce {
		err := player.Play(ctx)
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}

	fmt.Println("Live Engine Soundboard probe. Enter play, stop or quit.")
	commands := readCommands(ctx)
	var done chan error
	var stop context.CancelFunc
	stopPlayback := func() {
		if done == nil {
			return
		}
		stop()
		reportPlayback(<-done)
		done = nil
	}
	defer stopPlayback()

	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-done:
			stop()
			done = nil
			reportPlayback(err)
		case cmd := <-commands:
			switch cmd.text {
			case "quit":
				return cmd.err
			case "stop":
				stopPlayback()
			case "play":
				stopPlayback()
				playCtx, cancelPlayback := context.WithCancel(ctx)
				stop = cancelPlayback
				done = make(chan error, 1)
				go func(result chan<- error) {
					result <- player.Play(playCtx)
				}(done)
			case "":
			default:
				fmt.Fprintln(os.Stderr, "Enter play, stop or quit.")
			}
		}
	}
}

type terminalCommand struct {
	text string
	err  error
}

func readCommands(ctx context.Context) <-chan terminalCommand {
	commands := make(chan terminalCommand)
	go func() {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			cmd := terminalCommand{text: strings.ToLower(strings.TrimSpace(scanner.Text()))}
			select {
			case commands <- cmd:
			case <-ctx.Done():
				return
			}
		}
		select {
		case commands <- terminalCommand{text: "quit", err: scanner.Err()}:
		case <-ctx.Done():
		}
	}()
	return commands
}

func reportPlayback(err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
	}
}
