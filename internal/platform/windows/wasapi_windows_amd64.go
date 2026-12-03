package windows

import (
	"fmt"
	"syscall"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

var (
	ole32            = syscall.NewLazyDLL("ole32.dll")
	coInitializeEx   = ole32.NewProc("CoInitializeEx")
	coUninitialize   = ole32.NewProc("CoUninitialize")
	coCreateInstance = ole32.NewProc("CoCreateInstance")

	mmDeviceEnumerator  = syscall.GUID{Data1: 0xbcde0395, Data2: 0xe52f, Data3: 0x467c, Data4: [8]byte{0x8e, 0x3d, 0xc4, 0x57, 0x92, 0x91, 0x69, 0x2e}}
	iidDeviceEnumerator = syscall.GUID{Data1: 0xa95664d2, Data2: 0x9614, Data3: 0x4f35, Data4: [8]byte{0xa7, 0x46, 0xde, 0x8d, 0xb6, 0x36, 0x17, 0xe6}}
	iidAudioClient      = syscall.GUID{Data1: 0x1cb9ad4c, Data2: 0xdbfa, Data3: 0x4c32, Data4: [8]byte{0xb1, 0x78, 0xc2, 0xf5, 0x68, 0xa7, 0x03, 0xb2}}
	iidRenderClient     = syscall.GUID{Data1: 0xf294acfc, Data2: 0x3146, Data3: 0x4483, Data4: [8]byte{0xa7, 0xbf, 0xad, 0xdc, 0xa7, 0xc2, 0x60, 0xe2}}
)

const (
	clsctxInprocServer  = 1
	eRender             = 0
	eMultimedia         = 1
	sharedMode          = 0
	eventCallback       = 0x00040000
	autoConvertPCM      = 0x80000000
	srcDefaultQuality   = 0x08000000
	waveFormatIEEEFloat = 3
)

// Slots include the three IUnknown entries at the beginning of each vtable.
const (
	releaseSlot                 = 2
	getDefaultAudioEndpointSlot = 4 // IMMDeviceEnumerator
	activateSlot                = 3 // IMMDevice

	initializeSlot        = 3 // IAudioClient
	getBufferSizeSlot     = 4
	getCurrentPaddingSlot = 6
	startSlot             = 10
	stopSlot              = 11
	resetSlot             = 12
	setEventHandleSlot    = 13
	getServiceSlot        = 14

	getBufferSlot     = 3 // IAudioRenderClient
	releaseBufferSlot = 4
)

type comObject struct {
	vtable *[15]uintptr
}

//go:uintptrescapes
func (obj *comObject) call(slot int, args ...uintptr) uintptr {
	// These interfaces use at most six arguments beyond the receiver.
	var params [7]uintptr
	params[0] = uintptr(unsafe.Pointer(obj))
	copy(params[1:], args)
	result, _, _ := syscall.SyscallN(obj.vtable[slot], params[:1+len(args)]...)
	return result
}

func (obj *comObject) release() {
	obj.call(releaseSlot)
}

func checkHRESULT(operation string, result uintptr) error {
	if int32(result) < 0 {
		return fmt.Errorf("%s: HRESULT 0x%08X", operation, uint32(result))
	}
	return nil
}

type waveFormat struct {
	tag            uint16
	channels       uint16
	rate           uint32
	bytesPerSecond uint32
	blockAlign     uint16
	bitsPerSample  uint16
	extraSize      uint16
}

type wasapiStream struct {
	client *comObject
	render *comObject
	event  syscall.Handle
	frames uint32
	gain   float32
}

func openDefaultStream(event syscall.Handle, gain float32) (*wasapiStream, error) {
	var enumerator *comObject
	result, _, _ := coCreateInstance.Call(
		uintptr(unsafe.Pointer(&mmDeviceEnumerator)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidDeviceEnumerator)), uintptr(unsafe.Pointer(&enumerator)),
	)
	if err := checkHRESULT("create WASAPI device enumerator", result); err != nil {
		return nil, err
	}
	defer enumerator.release()

	var endpoint *comObject
	result = enumerator.call(getDefaultAudioEndpointSlot, eRender, eMultimedia, uintptr(unsafe.Pointer(&endpoint)))
	if err := checkHRESULT("get default multimedia output", result); err != nil {
		return nil, err
	}
	defer endpoint.release()

	var client *comObject
	result = endpoint.call(activateSlot,
		uintptr(unsafe.Pointer(&iidAudioClient)), clsctxInprocServer, 0, uintptr(unsafe.Pointer(&client)),
	)
	if err := checkHRESULT("activate WASAPI audio client", result); err != nil {
		return nil, err
	}
	stream := &wasapiStream{client: client, event: event, gain: gain}
	if err := stream.initialize(); err != nil {
		client.release()
		return nil, err
	}
	return stream, nil
}

func (s *wasapiStream) initialize() error {
	format := waveFormat{
		tag:            waveFormatIEEEFloat,
		channels:       playback.Channels,
		rate:           playback.SampleRate,
		bytesPerSecond: playback.SampleRate * playback.Channels * 4,
		blockAlign:     playback.Channels * 4,
		bitsPerSample:  32,
	}
	result := s.client.call(initializeSlot, sharedMode, eventCallback|autoConvertPCM|srcDefaultQuality,
		0, 0, uintptr(unsafe.Pointer(&format)), 0)
	if err := checkHRESULT("initialize shared-mode WASAPI stream", result); err != nil {
		return err
	}
	result = s.client.call(setEventHandleSlot, uintptr(s.event))
	if err := checkHRESULT("set WASAPI render event", result); err != nil {
		return err
	}
	result = s.client.call(getBufferSizeSlot, uintptr(unsafe.Pointer(&s.frames)))
	if err := checkHRESULT("get WASAPI buffer size", result); err != nil {
		return err
	}
	result = s.client.call(getServiceSlot,
		uintptr(unsafe.Pointer(&iidRenderClient)), uintptr(unsafe.Pointer(&s.render)))
	return checkHRESULT("get WASAPI render service", result)
}

func (s *wasapiStream) close() {
	s.render.release()
	s.client.release()
}

func (s *wasapiStream) capacity() uint32 {
	return s.frames
}

func (s *wasapiStream) padding() (uint32, error) {
	var frames uint32
	// Keep this result on the worker's stack. The synchronous COM call never retains it.
	result, _, _ := syscall.SyscallN(s.client.vtable[getCurrentPaddingSlot],
		uintptr(unsafe.Pointer(s.client)), uintptr(unsafe.Pointer(&frames)))
	return frames, checkHRESULT("get WASAPI padding", result)
}

func (s *wasapiStream) write(samples []float32) error {
	frames := uintptr(len(samples) / playback.Channels)
	var buffer *float32
	result, _, _ := syscall.SyscallN(s.render.vtable[getBufferSlot],
		uintptr(unsafe.Pointer(s.render)), frames, uintptr(unsafe.Pointer(&buffer)))
	if err := checkHRESULT("acquire WASAPI render buffer", result); err != nil {
		return err
	}
	playback.CopyWithGain(unsafe.Slice(buffer, len(samples)), samples, s.gain)
	result, _, _ = syscall.SyscallN(s.render.vtable[releaseBufferSlot], uintptr(unsafe.Pointer(s.render)), frames, 0)
	return checkHRESULT("submit WASAPI render buffer", result)
}

func (s *wasapiStream) start() error {
	if err := Reset(s.event); err != nil {
		return err
	}
	return checkHRESULT("start WASAPI stream", s.client.call(startSlot))
}

func (s *wasapiStream) stop() error {
	if err := checkHRESULT("stop WASAPI stream", s.client.call(stopSlot)); err != nil {
		return err
	}
	return checkHRESULT("reset WASAPI stream", s.client.call(resetSlot))
}

func (s *wasapiStream) pause() error {
	return checkHRESULT("pause WASAPI stream", s.client.call(stopSlot))
}
