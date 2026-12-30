package usbipdriver

import (
	"errors"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
)

const (
	// Version is the minimum usbip-win2 version required on Windows.
	Version = "0.9.8.1"

	StageChecking    = 0
	StageDownloading = 1
	StageInstalling  = 2
	StageDone        = 3
)

var (
	ErrRebootRequired = errors.New("restart the system to finish installing USBIP")
	ErrNeedsAdmin     = errors.New("installing the USBIP driver needs elevated (administrator) privileges")
	ErrCanceled       = errors.New("USBIP driver installation canceled")
	ErrUnsupported    = errors.New("automatic USBIP driver installation is only supported on Windows")

	versionRe = regexp.MustCompile(`v?(\d+(?:\.\d+)*)(?:-(\d+)-g[0-9a-f]+)?`)
)

// ProgressFunc receives installation stage updates.
// During StageDownloading, current is bytes downloaded and total is Content-Length (or -1 if unknown).
type ProgressFunc func(stage int, current int64, total int64)

// Options configures USBIP driver installation behavior.
type Options struct {
	// Quiet suppresses the Inno Setup progress window on Windows (/VERYSILENT instead of /SILENT).
	Quiet bool
	// Force runs installation even if a compatible driver is already installed.
	Force bool
	// Progress optionally receives stage and download progress callbacks.
	Progress ProgressFunc
	// Logger optionally overrides slog.Default() for diagnostic messages.
	Logger *slog.Logger
}

func (o Options) logger() *slog.Logger {
	if o.Logger != nil {
		return o.Logger
	}
	return slog.Default()
}

func reportProgress(fn ProgressFunc, stage int, current, total int64) {
	if fn != nil {
		fn(stage, current, total)
	}
}

func parseVersion(s string) []int {
	m := versionRe.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	var parts []int
	for p := range strings.SplitSeq(m[1], ".") {
		n, _ := strconv.Atoi(p)
		parts = append(parts, n)
	}
	if m[2] != "" {
		n, _ := strconv.Atoi(m[2])
		parts = append(parts, n)
	}

	return parts
}

// ShouldUpdate reports whether latest is newer than version (or version is empty).
func ShouldUpdate(version, latest string) bool {
	if version == "" {
		return true
	}
	current := parseVersion(version)
	if current == nil {
		return false
	}
	available := parseVersion(latest)
	for i := range max(len(current), len(available)) {
		currentPart := 0
		if i < len(current) {
			currentPart = current[i]
		}
		availablePart := 0
		if i < len(available) {
			availablePart = available[i]
		}
		if currentPart != availablePart {
			return currentPart < availablePart
		}
	}

	return false
}
