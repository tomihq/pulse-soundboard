//go:build windows

package input

func AvailableBackends() []BackendInfo {
	return []BackendInfo{
		{ID: "auto", Label: "Automático (Raw Input recomendado)"},
		{ID: "rawinput", Label: "Windows — Raw Input (RIDEV_INPUTSINK)"},
	}
}

func NewBackend(mode string) Backend {
	return NewRawInputBackend()
}
