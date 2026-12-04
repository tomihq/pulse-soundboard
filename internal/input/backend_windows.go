//go:build windows

package input

func AvailableBackends() []BackendInfo {
	return []BackendInfo{
		{ID: "auto", LabelKey: "backend_auto_windows"},
		{ID: "rawinput", LabelKey: "backend_rawinput"},
	}
}

func NewBackend(mode string) Backend {
	return NewRawInputBackend()
}
