//go:build windows

package usbipdriver

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	usbipUninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\{199505b0-b93d-4521-a8c7-897818e0205a}_is1`
	usbipInstallerURL = "https://github.com/vadimgrn/usbip-win2/releases/download/v." + Version + "/USBip-" + Version + "-%s.exe"

	seeMaskNoCloseProcess = 0x00000040
	errCodeCancelled      = 1223 // ERROR_CANCELLED
)

var (
	shell32            = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteEx = shell32.NewProc("ShellExecuteExW")
)

type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.Handle
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIcon        windows.Handle
	hProcess     windows.Handle
}

// IsInstalled reports whether usbip-win2 >= Version is installed on Windows.
func IsInstalled() (bool, string, error) {
	installed := ""
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, usbipUninstallKey, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err == nil {
		installed, _, err = key.GetStringValue("DisplayVersion")
		key.Close() //nolint:errcheck
	}
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return false, "", err
	}

	return !ShouldUpdate(installed, Version), installed, nil
}

// Install downloads and installs usbip-win2 on Windows if missing/outdated (or if opts.Force is set).
func Install(opts Options) error {
	reportProgress(opts.Progress, StageChecking, 0, 0)

	ok, installed, err := IsInstalled()
	if err != nil {
		return err
	}
	if ok && !opts.Force {
		opts.logger().Info("usbip-win2 is already installed", "installed", installed)
		reportProgress(opts.Progress, StageDone, 1, 1)
		return nil
	}

	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	url := fmt.Sprintf(usbipInstallerURL, arch)
	installer := filepath.Join(os.TempDir(), fmt.Sprintf("USBip-%s-%s-setup.exe", Version, arch))

	if err := downloadWithProgress(url, installer, opts.Progress, opts.logger()); err != nil {
		return err
	}
	defer os.Remove(installer) //nolint:errcheck

	silentFlag := "/SILENT"
	if opts.Quiet {
		silentFlag = "/VERYSILENT"
	}
	switches := []string{
		silentFlag,
		"/SUPPRESSMSGBOXES",
		"/NORESTART",
		fmt.Sprintf("/RESTARTEXITCODE=%d", windows.ERROR_SUCCESS_REBOOT_REQUIRED),
	}

	opts.logger().Info("running usbip-win2 installer", "installed", installed, "version", Version, "quiet", opts.Quiet)
	reportProgress(opts.Progress, StageInstalling, 0, 0)

	exitCode, err := runInstaller(installer, switches)
	if err != nil {
		return err
	}
	if exitCode == uint32(windows.ERROR_SUCCESS_REBOOT_REQUIRED) {
		return ErrRebootRequired
	}
	if exitCode != 0 {
		return fmt.Errorf("usbip-win2 installer failed with exit code %d", exitCode)
	}

	reportProgress(opts.Progress, StageDone, 1, 1)
	return nil
}

func downloadWithProgress(url, dstPath string, progress ProgressFunc, logger *slog.Logger) error {
	logger.Info("downloading usbip-win2 installer", "url", url)

	httpClient := &http.Client{Timeout: 5 * time.Minute}
	resp, err := httpClient.Get(url)
	if err != nil {
		return fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close() //nolint:errcheck

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP status %d", url, resp.StatusCode)
	}

	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}

	total := resp.ContentLength
	var downloaded int64
	reportProgress(progress, StageDownloading, 0, total)

	buf := make([]byte, 32*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := f.Write(buf[:n]); writeErr != nil {
				f.Close() //nolint:errcheck
				return writeErr
			}
			downloaded += int64(n)
			reportProgress(progress, StageDownloading, downloaded, total)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			f.Close() //nolint:errcheck
			return fmt.Errorf("download %s: %w", url, readErr)
		}
	}

	return f.Close()
}

func runInstaller(installer string, switches []string) (uint32, error) {
	if windows.GetCurrentProcessToken().IsElevated() {
		err := exec.Command(installer, switches...).Run()
		if err == nil {
			return 0, nil
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return uint32(exit.ExitCode()), nil
		}
		return 0, fmt.Errorf("usbip-win2 installer: %w", err)
	}

	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return 0, err
	}
	filePtr, err := windows.UTF16PtrFromString(installer)
	if err != nil {
		return 0, err
	}
	paramsPtr, err := windows.UTF16PtrFromString(strings.Join(switches, " "))
	if err != nil {
		return 0, err
	}

	sei := shellExecuteInfo{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:        seeMaskNoCloseProcess,
		lpVerb:       verbPtr,
		lpFile:       filePtr,
		lpParameters: paramsPtr,
		nShow:        windows.SW_SHOWNORMAL,
	}

	r1, _, callErr := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&sei)))
	if r1 == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == errCodeCancelled {
			return 0, ErrCanceled
		}
		return 0, fmt.Errorf("%w: %w", ErrNeedsAdmin, callErr)
	}
	if sei.hProcess == 0 {
		return 0, nil
	}
	defer windows.CloseHandle(sei.hProcess) //nolint:errcheck

	if _, err := windows.WaitForSingleObject(sei.hProcess, windows.INFINITE); err != nil {
		return 0, fmt.Errorf("waiting for usbip-win2 installer: %w", err)
	}

	var exitCode uint32
	if err := windows.GetExitCodeProcess(sei.hProcess, &exitCode); err != nil {
		return 0, fmt.Errorf("reading usbip-win2 installer exit code: %w", err)
	}

	return exitCode, nil
}
