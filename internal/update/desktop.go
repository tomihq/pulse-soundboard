package update

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
)

type Phase int

const (
	Idle Phase = iota
	Checking
	Available
	Downloading
	Ready
	Failed
	Waiting
	Confirming
)

type Action int

const (
	Primary Action = iota + 1
	Secondary
	Skip
)

type View struct {
	Phase                                 Phase
	Title, Body, Primary, Secondary, Skip string
	Icon                                  string
	Fraction                              float64
}

type event struct {
	release  *Release
	err      error
	progress int64
	download bool
	done     bool
}

// Desktop belongs to the UI thread. Workers report through the desktop wake mechanism.
type Desktop struct {
	store          *Store
	target         Target
	installed      string
	phase          Phase
	release        *Release
	previous       int64
	notify         func()
	ctx            context.Context
	cancel         context.CancelFunc
	jobCancel      context.CancelFunc
	wg             sync.WaitGroup
	events         chan event
	open           bool
	restart        bool
	cancelled      bool
	installFailed  bool
	installOnClose bool
	closeRequested bool
	url            string
}

func NewDesktop(ctx context.Context, store *Store, target Target, installed string, notify func()) *Desktop {
	ctx, cancel := context.WithCancel(ctx)
	d := &Desktop{store: store, target: target, installed: installed, notify: notify, ctx: ctx,
		cancel: cancel, events: make(chan event, 16)}
	if store == nil || target.Package == 0 || !versionPattern.MatchString(installed) {
		return d
	}
	state, err := store.State()
	if err == nil && state.Accepted != nil && target.Eligible(installed, *state.Accepted) {
		d.release = state.Accepted
		switch {
		case state.InstallFailed:
			d.phase, d.installFailed = Failed, state.Ready
		case state.Ready:
			d.phase, d.installOnClose = Ready, true
		default:
			d.download()
		}
		return d
	}
	d.check()
	return d
}

func (d *Desktop) send(e event) {
	select {
	case d.events <- e:
		d.notify()
	case <-d.ctx.Done():
	}
}

func (d *Desktop) check() {
	d.phase = Checking
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		r, err := Check(d.ctx, d.installed, d.target.Package)
		d.send(event{release: r, err: err, done: true})
	}()
}

func (d *Desktop) download() {
	d.phase = Downloading
	d.previous = 0
	d.cancelled = false
	ctx, cancel := context.WithCancel(d.ctx)
	d.jobCancel = cancel
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		defer cancel()
		var last time.Time
		err := d.store.Download(ctx, func(received, total int64) {
			if received == total || time.Since(last) >= 100*time.Millisecond {
				d.send(event{download: true, progress: received})
				last = time.Now()
			}
		})
		d.send(event{download: true, done: true, err: err})
	}()
}

func (d *Desktop) Poll(hasPlayback bool) bool {
	changed := false
	for {
		select {
		case result := <-d.events:
			changed = true
			d.applyEvent(result)
		default:
			if d.phase == Waiting && !hasPlayback {
				d.closeRequested = true
				return true
			}
			return changed
		}
	}
}

func (d *Desktop) applyEvent(e event) {
	if e.download {
		if !e.done {
			d.previous = e.progress
			return
		}
		d.jobCancel = nil
		if d.cancelled {
			d.phase = Available
			if err := d.store.Clear(); err != nil {
				d.phase = Failed
			}
			return
		}
		if e.err != nil {
			d.phase = Failed
			return
		}
		d.phase, d.installOnClose = Ready, true
		return
	}
	if e.release == nil {
		d.phase = Idle
		if e.err != nil && d.open {
			d.phase = Failed
		}
		return
	}
	d.release, d.phase = e.release, Available
	state, err := d.store.State()
	if err == nil && state.Prompts[d.release.Version] == "" {
		if d.store.MarkNotified(d.release.Version) == nil {
			d.open = true
		}
	}
}

func (d *Desktop) Open() {
	if d.store == nil || d.target.Package == 0 || !versionPattern.MatchString(d.installed) {
		return
	}
	d.open = true
	if d.phase == Idle {
		d.check()
	}
}

func (d *Desktop) Dismiss() {
	if d.phase == Waiting || d.phase == Confirming {
		d.restart = false
		d.phase = Ready
	}
	d.open = false
}

func (d *Desktop) Act(action Action) {
	switch d.phase {
	case Available:
		switch action {
		case Primary:
			if err := d.store.Accept(*d.release); err != nil {
				d.phase = Failed
				return
			}
			d.download()
		case Skip:
			if err := d.store.Skip(d.release.Version); err != nil {
				d.phase = Failed
				return
			}
			d.Dismiss()
		case Secondary:
			d.Dismiss()
		}
	case Downloading:
		if action == Secondary && d.jobCancel != nil {
			d.cancelled = true
			d.jobCancel()
		}
	case Ready:
		if action == Primary {
			d.phase = Confirming
		}
		if action == Secondary {
			d.Dismiss()
		}
	case Confirming:
		d.phase = Ready
	case Waiting:
		d.Dismiss()
	case Failed:
		if action == Secondary {
			d.url = versionURL(d.release)
			return
		}
		if d.installFailed {
			if d.store.RetryInstall() == nil {
				d.installFailed, d.installOnClose, d.phase = false, true, Ready
			}
		} else if d.release != nil {
			if d.store.Accept(*d.release) == nil {
				d.download()
			}
		} else {
			d.check()
		}
	default:
		d.Dismiss()
	}
}

func (d *Desktop) ConfirmRestart(hasPlayback bool) {
	if d.phase != Confirming {
		return
	}
	d.restart = true
	if hasPlayback {
		d.phase = Waiting
	} else {
		d.closeRequested = true
	}
}

func (d *Desktop) ShouldClose() bool { return d.closeRequested }
func (d *Desktop) IsOpen() bool      { return d.open }

func (d *Desktop) TakeURL() string {
	url := d.url
	d.url = ""
	return url
}

func versionURL(r *Release) string {
	if r != nil {
		return r.URL()
	}
	return "https://github.com/tomihq/live-engine-soundboard/releases"
}

func (d *Desktop) Stop() (install, restart bool) {
	d.cancel()
	d.wg.Wait()
	if d.cancelled && d.store != nil {
		_ = d.store.Clear()
	}
	return d.installOnClose, d.restart
}

func (d *Desktop) Settings(lang i18n.Language) (string, bool, bool) {
	label := "update_check"
	highlight := false
	enabled := d.store != nil && d.target.Package != 0 && versionPattern.MatchString(d.installed)
	switch d.phase {
	case Available:
		label = "update_available"
		state, err := d.store.State()
		highlight = err == nil && state.Prompts[d.release.Version] != promptSkipped
		if !highlight {
			label = "update_check"
		}
	case Ready, Waiting, Confirming:
		label, highlight = "update_ready", true
	case Downloading:
		label = "update_downloading_short"
	case Failed:
		label, highlight = "update_failed", true
	}
	return lang.Text(label), highlight, enabled
}

func (d *Desktop) View(lang i18n.Language) View {
	v := View{Phase: d.phase, Icon: "↑"}
	switch d.phase {
	case Checking:
		v.Title, v.Secondary = lang.Text("update_checking"), lang.Text("close")
	case Available:
		v.Title = lang.Text("update_available")
		v.Body = lang.Text("update_offer", d.release.Version, d.installed, megabytes(d.release.Size))
		v.Primary, v.Secondary, v.Skip = lang.Text("update_download"), lang.Text("update_later"), lang.Text("update_skip")
	case Downloading:
		v.Icon = "↓"
		v.Title, v.Secondary = lang.Text("update_downloading", d.release.Version), lang.Text("cancel")
		v.Fraction = float64(d.previous) / float64(d.release.Size)
		v.Body = lang.Text("update_progress", megabytes(d.previous), megabytes(d.release.Size), int(v.Fraction*100))
		if d.cancelled {
			v.Secondary = ""
		}
	case Ready:
		v.Icon = "✓"
		v.Title, v.Body = lang.Text("update_ready"), lang.Text("update_ready_body")
		v.Primary, v.Secondary = lang.Text("update_restart"), lang.Text("update_at_close")
	case Confirming:
		v.Icon = "✓"
		v.Title, v.Body = lang.Text("update_restart"), lang.Text("update_confirm")
		v.Primary, v.Secondary = lang.Text("update_restart"), lang.Text("cancel")
	case Waiting:
		v.Icon = "✓"
		v.Title, v.Body, v.Secondary = lang.Text("update_ready"), lang.Text("update_waiting"), lang.Text("cancel")
	case Failed:
		v.Icon = "!"
		v.Title, v.Body = lang.Text("update_failed"), lang.Text("update_failed_body")
		v.Primary, v.Secondary = lang.Text("update_retry"), lang.Text("update_manual")
	default:
		v.Title, v.Secondary = lang.Text("update_current"), lang.Text("close")
	}
	return v
}

func megabytes(size int64) string { return fmt.Sprintf("%.1f", float64(size)/1e6) }
