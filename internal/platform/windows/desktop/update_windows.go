//go:build windows

package desktop

import "github.com/tomihq/live-engine-soundboard/internal/update"

const (
	idUpdatePrimary = 7601 + iota
	idUpdateSecondary
	idUpdateSkip
)

const (
	swHide         = 0
	pbmSetPos      = 0x0402
	pbmSetBarColor = 0x0409
)

type updateWidgets struct {
	window, icon, title, body, progress uintptr
	primary, secondary, skip            uintptr
	highlight                           bool
}

func (b *board) pollUpdate() {
	if b.updater != nil && b.updater.Poll(b.playback.State().HasPlayback) {
		b.syncUpdate()
	}
}

func (b *board) syncUpdateButton() {
	if b.updater == nil || b.updateButton == 0 {
		return
	}
	label, highlight, enabled := b.updater.Settings(b.settings.Language)
	b.updateUI.highlight = highlight
	setWindowLabel(b.updateButton, label)
	pEnableWindow.Call(b.updateButton, winBool(enabled))
}

func (b *board) syncUpdate() {
	b.syncUpdateButton()
	if b.updater.ShouldClose() {
		pPostMessageW.Call(b.hwnd, wmClose, 0, 0)
		return
	}
	if !b.updater.IsOpen() {
		if b.updateUI.window != 0 {
			pShowWindow.Call(b.updateUI.window, swHide)
		}
		return
	}
	if b.updateUI.window == 0 {
		b.createUpdatePanel()
	}
	if b.updateUI.window == 0 {
		return
	}
	v := b.updater.View(b.settings.Language)
	setWindowLabel(b.updateUI.title, v.Title)
	setWindowLabel(b.updateUI.body, v.Body)
	setWindowLabel(b.updateUI.icon, v.Icon)
	pShowWindow.Call(b.updateUI.progress, windowVisibility(v.Phase == update.Downloading))
	pSendMessageW.Call(b.updateUI.progress, pbmSetPos, uintptr(v.Fraction*100), 0)
	y := 68
	if v.Phase == update.Downloading {
		y = 89
	}
	moveControl(b.updateUI.body, 22, y, 550, 100)
	for _, button := range []struct {
		hwnd  uintptr
		label string
	}{
		{b.updateUI.primary, v.Primary},
		{b.updateUI.secondary, v.Secondary},
		{b.updateUI.skip, v.Skip},
	} {
		setWindowLabel(button.hwnd, button.label)
		pShowWindow.Call(button.hwnd, windowVisibility(button.label != ""))
	}
	if !b.closing {
		visible, _, _ := pIsWindowVisible.Call(b.updateUI.window)
		if visible == 0 {
			pShowWindow.Call(b.updateUI.window, swShow)
		}
	}
}

func windowVisibility(visible bool) uintptr {
	if visible {
		return swShow
	}
	return swHide
}

func (b *board) createUpdatePanel() {
	w := &b.updateUI
	w.window = b.panel(b.t("app_name"), 610, 292)
	if w.window == 0 {
		return
	}
	w.icon = b.mkCtrl("STATIC", "", ssLeft, 0, w.window, b.fontBold)
	w.title = b.mkCtrl("STATIC", "", ssLeft, 0, w.window, b.fontBold)
	w.body = b.mkCtrl("STATIC", "", ssLeft, 0, w.window, b.fontNorm)
	moveControl(w.icon, 24, 25, 30, 22)
	moveControl(w.title, 60, 25, 510, 28)
	w.primary = b.mkCtrl("BUTTON", "", bsOwnerDraw|wsTabStop, idUpdatePrimary, w.window, b.fontBold)
	w.secondary = b.mkCtrl("BUTTON", "", bsOwnerDraw|wsTabStop, idUpdateSecondary, w.window, b.fontNorm)
	w.skip = b.mkCtrl("BUTTON", "", bsOwnerDraw|wsTabStop, idUpdateSkip, w.window, b.fontSm)
	moveControl(w.skip, 22, 195, 145, 34)
	moveControl(w.secondary, 191, 195, 152, 34)
	moveControl(w.primary, 355, 195, 217, 34)
	if initializeVolumeControls() {
		w.progress = b.mkCtrl("msctls_progress32", "", 0, 0, w.window, 0)
		moveControl(w.progress, 22, 68, 550, 8)
		pSendMessageW.Call(w.progress, pbmSetBarColor, 0, rgb(0xA7, 0x8B, 0xFA))
	}
}

func (b *board) updateMessage(message uint32, param uintptr) bool {
	switch message {
	case wmClose:
		b.updater.Dismiss()
	case wmCommand:
		switch param & 0xffff {
		case idUpdatePrimary:
			if b.updater.View(b.settings.Language).Phase == update.Confirming {
				b.updater.ConfirmRestart(b.playback.State().HasPlayback)
			} else {
				b.updater.Act(update.Primary)
			}
		case idUpdateSecondary:
			b.updater.Act(update.Secondary)
		case idUpdateSkip:
			b.updater.Act(update.Skip)
		case 2:
			b.updater.Dismiss()
		default:
			return false
		}
	default:
		return false
	}
	if url := b.updater.TakeURL(); url != "" {
		openURL(url)
	}
	b.syncUpdate()
	return true
}
