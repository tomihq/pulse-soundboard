package desktop

import (
	"strconv"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/audio"
	"github.com/tomihq/live-engine-soundboard/internal/boardview"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

const idRegionStart = 5020
const idRegionPreview = 5024

type regionControls struct {
	edit                         [4]uintptr
	wave, summary, preview, loop uintptr
	data                         audio.Waveform
	drag                         int
}

func (b *board) buildRegion(hwnd uintptr, sound library.Sound) {
	r := &b.region
	r.drag = -1
	r.wave = b.mkCtrl("PulseWaveWnd", "", 0, 0, hwnd, 0)
	moveControl(r.wave, 20, 112, 480, 80)
	r.summary = b.mkCtrl("STATIC", b.t("analyzing_audio"), ssLeft, 0, hwnd, b.fontSm)
	moveControl(r.summary, 20, 196, 480, 19)
	for i, label := range []string{"start_ms", "end_ms_or_file", "fade_in_ms", "fade_out_ms"} {
		x := 20 + i*121
		labelWindow := b.mkCtrl("STATIC", b.t(label), ssLeft, 0, hwnd, b.fontSm)
		moveControl(labelWindow, x, 219, 115, 19)
		values := [4]int{sound.Start, sound.End, sound.In, sound.Out}
		r.edit[i] = b.mkCtrl("EDIT", strconv.Itoa(values[i]), wsTabStop|esAutoHScroll|0x00800000, uintptr(idRegionStart+i), hwnd, b.fontNorm)
		moveControl(r.edit[i], x, 240, 105, 25)
	}
	r.loop = b.mkCtrl("BUTTON", b.t("loop"), bsAutoCheck|wsTabStop, 0, hwnd, b.fontNorm)
	moveControl(r.loop, 20, 274, 210, 29)
	pSendMessageW.Call(r.loop, bmSetCheck, winBool(sound.Loop), 0)
	r.preview = b.mkCtrl("BUTTON", b.t("preview"), bsOwnerDraw|wsTabStop|wsDisabled, idRegionPreview, hwnd, b.fontNorm)
	moveControl(r.preview, 344, 272, 156, 30)
}

func (b *board) readRegion() (library.Region, error) {
	r := b.region
	checked, _, _ := pSendMessageW.Call(r.loop, bmGetCheck, 0, 0)
	return boardview.ParseRegion(windowText(r.edit[0]), windowText(r.edit[1]), windowText(r.edit[2]), windowText(r.edit[3]), checked == bstChecked)
}

func (b *board) syncEditor() {
	if b.editDlg == 0 {
		return
	}
	e, ready := b.playback.EditorResult()
	if !ready {
		return
	}
	if e.Err != nil {
		pSetWindowTextW.Call(b.region.summary, uintptr(unsafe.Pointer(u16(b.settings.Language.ErrorText(e.Err)))))
		return
	}
	if b.region.data.Duration == 0 {
		b.region.data = e.Wave
		pEnableWindow.Call(b.region.preview, 1)
		b.showRegion()
	}
	label := b.t("preview")
	if b.playback.Previewing() {
		label = b.t("stop_preview")
	}
	pSetWindowTextW.Call(b.region.preview, uintptr(unsafe.Pointer(u16(label))))
}

func (b *board) showRegion() {
	if b.region.data.Duration == 0 {
		return
	}
	r, err := b.readRegion()
	label := ""
	if err != nil {
		label = b.settings.Language.ErrorText(err)
	} else {
		label = boardview.RegionLabel(b.settings.Language, r, b.region.data.Duration)
	}
	pSetWindowTextW.Call(b.region.summary, uintptr(unsafe.Pointer(u16(label))))
	pInvalidateRect.Call(b.region.wave, 0, 0)
}

func (b *board) regionError(err error) {
	label := ""
	if err != nil {
		label = b.settings.Language.ErrorText(err)
	}
	pSetWindowTextW.Call(b.editError, uintptr(unsafe.Pointer(u16(label))))
}

func (b *board) previewRegion() {
	if b.playback.Previewing() {
		b.playback.StopPreview()
	} else {
		r, err := b.readRegion()
		if err == nil {
			err = b.playback.Preview(r, trackbarLevel(b.editVolume))
		}
		b.regionError(err)
	}
	b.syncEditor()
	b.syncTransport()
}

func (b *board) waveWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	r := &b.region
	switch message {
	case wmPaint:
		var ps paintStruct
		dc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		var area rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&area)))
		pFillRect.Call(dc, uintptr(unsafe.Pointer(&area)), b.brCard)
		if r.data.Duration > 0 && area.right > 0 {
			region, _ := b.readRegion()
			d := r.data.Duration
			end := region.End
			if end == 0 {
				end = d
			}
			startX := int32(float64(min(d, region.Start)) * float64(area.right) / float64(d))
			endX := int32(float64(min(d, end)) * float64(area.right) / float64(d))
			selected := rect{startX, 0, endX, area.bottom}
			pFillRect.Call(dc, uintptr(unsafe.Pointer(&selected)), b.brCardPl)
			middle := area.bottom / 2
			for i, peak := range r.data.Peaks {
				x := int32(i) * area.right / int32(len(r.data.Peaks))
				height := int32(peak * float32(middle-3))
				bar := rect{x, middle - height, x + 1, middle + height + 1}
				pFillRect.Call(dc, uintptr(unsafe.Pointer(&bar)), b.brAccent)
			}
			for _, x := range []int32{startX, endX} {
				x = min(x, area.right-2)
				handle := rect{x, 0, x + 2, area.bottom}
				pFillRect.Call(dc, uintptr(unsafe.Pointer(&handle)), b.brAccent)
			}
		}
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0201, 0x0200, 0x0202: // WM_LBUTTONDOWN, WM_MOUSEMOVE, WM_LBUTTONUP
		if r.data.Duration == 0 || (message != 0x0201 && r.drag < 0) {
			break
		}
		var area rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&area)))
		if area.right <= 0 {
			break
		}
		point := int(float64(max(0, min(area.right, int32(int16(lParam))))) * float64(r.data.Duration) / float64(area.right))
		region, _ := b.readRegion()
		if message == 0x0201 {
			r.drag = boardview.RegionHandle(region, r.data.Duration, point)
			pSetCapture.Call(hwnd)
		}
		value := boardview.DragRegion(region, r.drag, r.data.Duration, point)
		pSetWindowTextW.Call(r.edit[r.drag], uintptr(unsafe.Pointer(u16(strconv.Itoa(value)))))
		if message == 0x0202 {
			r.drag = -1
			pReleaseCapture.Call()
		}
		return 0
	case 0x0215: // WM_CAPTURECHANGED
		r.drag = -1
	}
	ret, _, _ := pDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return ret
}
