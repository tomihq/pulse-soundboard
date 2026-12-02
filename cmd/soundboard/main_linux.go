package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode"

	"github.com/tomihq/live-engine-soundboard/internal/library"
	"github.com/tomihq/live-engine-soundboard/internal/platform/linux"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

type platformOptions struct {
	playOnce bool
}

func (o *platformOptions) registerFlags() {
	flag.BoolVar(&o.playOnce, "play", false, "play the selected clip once and exit")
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

	lib, lock, err := linux.OpenLibrary()
	if err != nil {
		return err
	}
	defer lock.Close()
	input := &terminalInput{file: os.Stdin}
	defer func() { reportError(input.close()) }()

	c := console{ctx: ctx, player: player, library: lib}
	defer c.stop()
	fmt.Println("Live Engine Soundboard. Type help for commands.")
	commands := input.read(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-c.done:
			c.cancelPlayback()
			c.done = nil
			c.activeID = 0
			reportError(err)
		case cmd := <-commands:
			if strings.EqualFold(cmd.text, "quit") {
				return cmd.err
			}
			if cmd.err != nil {
				reportError(cmd.err)
				continue
			}
			reportError(c.handle(cmd.text))
		}
	}
}

type console struct {
	ctx            context.Context
	player         *linux.Player
	library        *library.Library
	activeID       int
	done           chan error
	cancelPlayback context.CancelFunc
}

func (c *console) handle(line string) error {
	cmd, rest := splitArgument(line)
	switch strings.ToLower(cmd) {
	case "":
		return nil
	case "help":
		fmt.Print(`list                 Show your sounds and assigned keys
add PATH             Import a local WAV, MP3 or OGG file
play ID              Play a sound by number (plain play uses the startup clip)
rename ID NAME       Change a sound's name
volume ID 0-100      Set a sound's volume
bind ID KEY          Assign a letter or number (use - to clear it)
keys                 Play with keys inside this terminal; Enter exits key mode
stop                 Stop playback
remove ID            Remove a sound and its imported copy
quit                 Close the soundboard
`)
	case "list":
		sounds := c.library.Sounds()
		if len(sounds) == 0 {
			fmt.Println("No imported sounds. Use add PATH.")
		}
		for _, s := range sounds {
			key := s.Key
			if key == "" {
				key = "-"
			}
			fmt.Printf("%d\t%s\t%s\t%d%%\n", s.ID, s.Name, key, s.Volume)
		}
	case "add":
		path, err := localPath(rest)
		if err != nil {
			return err
		}
		sound, err := c.library.Add(path)
		if err != nil {
			return err
		}
		fmt.Printf("Added %d: %s\n", sound.ID, sound.Name)
	case "keys":
		fmt.Println("Key mode. Press an assigned key to play, or Enter to return to commands.")
	case "commands":
		fmt.Println("Command mode. Type help for commands.")
	case "stop":
		c.stop()
	case "play":
		if rest == "" {
			c.start(0, c.player.Play)
			return nil
		}
		sound, extra, err := c.sound(rest)
		if err != nil {
			return err
		}
		if extra != "" {
			return errors.New("usage: play ID")
		}
		return c.playSound(sound)
	case "rename", "volume", "bind", "remove":
		return c.edit(strings.ToLower(cmd), rest)
	default:
		if library.ValidKey(strings.ToLower(cmd)) && rest == "" {
			sound, found := c.library.ByKey(cmd)
			if !found {
				return fmt.Errorf("key %q is unassigned", cmd)
			}
			return c.playSound(sound)
		}
		return fmt.Errorf("unknown command %q. Type help for commands", cmd)
	}
	return nil
}

func (c *console) edit(command, args string) error {
	sound, value, err := c.sound(args)
	if err != nil {
		return err
	}
	switch command {
	case "remove":
		if value != "" {
			return errors.New("usage: remove ID")
		}
		if c.activeID == sound.ID {
			c.stop()
		}
		if err := c.library.Remove(sound.ID); err != nil {
			return err
		}
		fmt.Printf("Removed %d: %s\n", sound.ID, sound.Name)
		return nil
	case "rename":
		sound.Name = value
	case "volume":
		sound.Volume, err = strconv.Atoi(value)
		if err != nil {
			return errors.New("usage: volume ID 0-100")
		}
	case "bind":
		sound.Key = strings.ToLower(value)
		if sound.Key == "-" {
			sound.Key = ""
		} else if !library.ValidKey(sound.Key) {
			return errors.New("usage: bind ID KEY (use - to clear)")
		}
	}
	if err := c.library.Update(sound); err != nil {
		return err
	}
	fmt.Printf("Updated %d: %s\n", sound.ID, sound.Name)
	return nil
}

func (c *console) sound(args string) (library.Sound, string, error) {
	number, rest := splitArgument(args)
	id, err := strconv.Atoi(number)
	if err != nil || id < 1 {
		return library.Sound{}, "", errors.New("provide a sound ID from list")
	}
	sound, found := c.library.Find(id)
	if !found {
		return library.Sound{}, "", fmt.Errorf("sound %d not found", id)
	}
	return sound, rest, nil
}

func (c *console) playSound(sound library.Sound) error {
	path := c.library.Path(sound)
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("open sound %d: %w", sound.ID, err)
	}
	c.start(sound.ID, func(ctx context.Context) error {
		return c.player.PlayFile(ctx, path, sound.Volume)
	})
	fmt.Printf("Playing %d: %s\n", sound.ID, sound.Name)
	return nil
}

func (c *console) start(id int, play func(context.Context) error) {
	c.stop()
	ctx, cancel := context.WithCancel(c.ctx)
	done := make(chan error, 1)
	c.cancelPlayback, c.done, c.activeID = cancel, done, id
	go func() { done <- play(ctx) }()
}

func (c *console) stop() {
	if c.done != nil {
		c.cancelPlayback()
		reportError(<-c.done)
		c.done = nil
		c.activeID = 0
	}
}

func splitArgument(text string) (string, string) {
	text = strings.TrimSpace(text)
	if index := strings.IndexFunc(text, unicode.IsSpace); index >= 0 {
		return text[:index], strings.TrimSpace(text[index:])
	}
	return text, ""
}

func localPath(path string) (string, error) {
	if len(path) >= 2 && (path[0] == '"' || path[0] == '\'') && path[0] == path[len(path)-1] {
		path = path[1 : len(path)-1]
	}
	if path == "" {
		return "", errors.New("usage: add PATH")
	}
	if strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[2:])
	}
	return path, nil
}

func reportError(err error) {
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, err)
	}
}
