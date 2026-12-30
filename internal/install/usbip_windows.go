package install

import (
	"errors"

	"github.com/Alia5/VIIPER/internal/usbipdriver"
)

const usbipWin2Version = usbipdriver.Version

var ErrNeedsAdmin = usbipdriver.ErrNeedsAdmin

func installUsbip(t *Target) error {
	err := usbipdriver.Install(usbipdriver.Options{
		Quiet: t.Quiet,
	})
	if errors.Is(err, usbipdriver.ErrRebootRequired) {
		return ErrRebootRequired
	}
	return err
}
