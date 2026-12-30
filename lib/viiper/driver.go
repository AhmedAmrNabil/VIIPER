package main

/*
#include <stddef.h>
#include <stdint.h>

typedef enum {
	VIIPER_USBIP_OK = 0,
	VIIPER_USBIP_REBOOT_REQUIRED = 1,
	VIIPER_USBIP_NEEDS_ADMIN = -1,
	VIIPER_USBIP_CANCELED = -2,
	VIIPER_USBIP_UNSUPPORTED = -3,
	VIIPER_USBIP_ERROR = -4,
} VIIPERUSBIPInstallResult;

typedef enum {
	VIIPER_USBIP_STAGE_CHECKING = 0,
	VIIPER_USBIP_STAGE_DOWNLOADING = 1,
	VIIPER_USBIP_STAGE_INSTALLING = 2,
	VIIPER_USBIP_STAGE_DONE = 3,
} VIIPERUSBIPInstallStage;

typedef void (*VIIPERUSBIPProgressCallback)(VIIPERUSBIPInstallStage stage, int64_t current, int64_t total);

static void viiper_call_usbip_progress(VIIPERUSBIPProgressCallback fn, VIIPERUSBIPInstallStage stage, int64_t current, int64_t total) {
	fn(stage, current, total);
}
*/
import "C"

import (
	"errors"
	"log/slog"
	"unsafe"

	"github.com/Alia5/VIIPER/internal/usbipdriver"
)

func writeCError(buf *C.char, bufLen C.size_t, err error) {
	if buf == nil || bufLen == 0 || err == nil {
		return
	}
	msg := err.Error()
	maxCopy := int(bufLen) - 1
	if len(msg) > maxCopy {
		msg = msg[:maxCopy]
	}
	out := unsafe.Slice((*byte)(unsafe.Pointer(buf)), int(bufLen))
	copy(out, msg)
	out[len(msg)] = 0
}

// IsUSBIPInstalled checks whether the usbip-win2 driver is installed and meets the minimum version on Windows.
// Returns false on non-Windows platforms.
//
//export IsUSBIPInstalled
func IsUSBIPInstalled() bool {
	ok, _, err := usbipdriver.IsInstalled()
	return err == nil && ok
}

// InstallUSBIP downloads and installs the signed usbip-win2 driver on Windows.
// Runs elevated via UAC with /SILENT (or /VERYSILENT when quiet is true).
// Returns VIIPER_USBIP_UNSUPPORTED on non-Windows platforms.
// @param quiet When true, hides the installer progress window (/VERYSILENT).
// @param force When true, reinstalls even if a compatible driver is already present.
// @param progressCallback Optional callback receiving stage and download byte progress.
// @param errBuf Optional buffer receiving a NUL-terminated error description on failure.
// @param errBufLen Size of errBuf in bytes.
//
//export InstallUSBIP
func InstallUSBIP(quiet bool, force bool, progressCallback C.VIIPERUSBIPProgressCallback, errBuf *C.char, errBufLen C.size_t) C.VIIPERUSBIPInstallResult {
	if errBuf != nil && errBufLen > 0 {
		*errBuf = 0
	}

	var progress usbipdriver.ProgressFunc
	if progressCallback != nil {
		progress = func(stage int, current, total int64) {
			C.viiper_call_usbip_progress(
				progressCallback,
				C.VIIPERUSBIPInstallStage(stage),
				C.int64_t(current),
				C.int64_t(total),
			)
		}
	}

	err := usbipdriver.Install(usbipdriver.Options{
		Quiet:    quiet,
		Force:    force,
		Progress: progress,
		Logger:   slog.New(slog.DiscardHandler),
	})
	if err == nil {
		return C.VIIPER_USBIP_OK
	}

	writeCError(errBuf, errBufLen, err)
	switch {
	case errors.Is(err, usbipdriver.ErrRebootRequired):
		return C.VIIPER_USBIP_REBOOT_REQUIRED
	case errors.Is(err, usbipdriver.ErrNeedsAdmin):
		return C.VIIPER_USBIP_NEEDS_ADMIN
	case errors.Is(err, usbipdriver.ErrCanceled):
		return C.VIIPER_USBIP_CANCELED
	case errors.Is(err, usbipdriver.ErrUnsupported):
		return C.VIIPER_USBIP_UNSUPPORTED
	default:
		return C.VIIPER_USBIP_ERROR
	}
}
