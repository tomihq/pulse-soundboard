package update

import (
	"fmt"
	"os"
	"os/exec"
)

func (t Target) Install(path string) error {
	switch t.Package {
	case UbuntuPortable:
		return installTar(path, t.Executable)
	case UbuntuDeb:
		var cmd *exec.Cmd
		if os.Geteuid() == 0 {
			cmd = exec.Command("/usr/bin/dpkg", "--install", path)
		} else {
			cmd = exec.Command("/usr/bin/pkexec", "--disable-internal-agent", "/usr/bin/dpkg", "--install", path)
		}
		output, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("dpkg: %w: %s", err, output)
		}
		return nil
	default:
		return fmt.Errorf("unsupported installation")
	}
}
