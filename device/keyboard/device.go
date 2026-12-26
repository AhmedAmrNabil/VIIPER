// Package keyboard provides a HID keyboard device implementation with full N-key rollover.
package keyboard

import (
	"bytes"
	"context"
	"sync"
	"sync/atomic"

	"github.com/Alia5/VIIPER/device"
	usbserver "github.com/Alia5/VIIPER/internal/server/usb"
	"github.com/Alia5/VIIPER/usb"
	"github.com/Alia5/VIIPER/usb/hid"
	"github.com/Alia5/VIIPER/usbip"
)

const maxPendingReports = 32

// Keyboard implements the Device interface for a full HID keyboard with LED and Consumer Control support.
type Keyboard struct {
	ctx context.Context

	tick             uint64
	stateMu          sync.Mutex
	inputState       InputState
	lastKbReport     []byte
	lastConsumerMask uint8
	pendingReports   [][]byte
	ledState         uint8
	ledCallback      func(LEDState)
	descriptor       usb.Descriptor
}

// New returns a new Keyboard device.
func New(ctx context.Context, o *device.CreateOptions) (*Keyboard, error) {
	d := &Keyboard{
		ctx:        ctx,
		descriptor: defaultDescriptor,
	}
	if o != nil {
		if o.IDVendor != nil {
			d.descriptor.Device.IDVendor = *o.IDVendor
		}
		if o.IDProduct != nil {
			d.descriptor.Device.IDProduct = *o.IDProduct
		}
	}
	d.inputState = *NewInputState()
	d.lastKbReport = d.inputState.BuildReport()
	d.lastConsumerMask = d.inputState.ConsumerMask()
	return d, nil
}

// SetLEDCallback sets a callback that will be invoked when LED state changes.
func (k *Keyboard) SetLEDCallback(f func(LEDState)) {
	k.ledCallback = f
}

// GetLEDState returns the current LED state from the host.
func (k *Keyboard) GetLEDState() LEDState {
	k.stateMu.Lock()
	defer k.stateMu.Unlock()
	return LEDState{
		NumLock:    k.ledState&LEDNumLock != 0,
		CapsLock:   k.ledState&LEDCapsLock != 0,
		ScrollLock: k.ledState&LEDScrollLock != 0,
		Compose:    k.ledState&LEDCompose != 0,
		Kana:       k.ledState&LEDKana != 0,
	}
}

func (k *Keyboard) enqueueReportLocked(report []byte) {
	if len(k.pendingReports) >= maxPendingReports {
		k.pendingReports = k.pendingReports[1:]
	}
	k.pendingReports = append(k.pendingReports, report)
}

// UpdateInputState updates the device's current input state (thread-safe).
func (k *Keyboard) UpdateInputState(state InputState) {
	kbReport := state.BuildReport()
	consumerMask := state.ConsumerMask()

	k.stateMu.Lock()
	kbChanged := !bytes.Equal(kbReport, k.lastKbReport)
	consumerChanged := consumerMask != k.lastConsumerMask
	k.inputState = state
	k.lastKbReport = kbReport
	k.lastConsumerMask = consumerMask

	notifyCount := 0
	if consumerChanged {
		k.enqueueReportLocked([]byte{ReportIDConsumer, consumerMask})
		notifyCount++
	}
	if kbChanged || !consumerChanged {
		k.enqueueReportLocked(kbReport)
		notifyCount++
	}
	k.stateMu.Unlock()

	for range notifyCount {
		usbserver.NotifyReport(k, 0x81)
	}
}

// HasPendingReport reports whether EP 1 IN has queued keyboard or consumer control reports.
func (k *Keyboard) HasPendingReport(ep uint32) bool {
	if ep != 1 {
		return false
	}
	k.stateMu.Lock()
	defer k.stateMu.Unlock()
	return len(k.pendingReports) > 0
}

func (k *Keyboard) applyLEDOutput(out []byte) {
	if len(out) == 0 {
		return
	}
	leds := out[0]
	if len(out) >= 2 && out[0] == ReportIDKeyboard {
		leds = out[1]
	}

	k.stateMu.Lock()
	k.ledState = leds
	cb := k.ledCallback
	k.stateMu.Unlock()

	if cb != nil {
		cb(LEDState{
			NumLock:    leds&LEDNumLock != 0,
			CapsLock:   leds&LEDCapsLock != 0,
			ScrollLock: leds&LEDScrollLock != 0,
			Compose:    leds&LEDCompose != 0,
			Kana:       leds&LEDKana != 0,
		})
	}
}

// HandleControl handles HID class GET_REPORT and SET_REPORT requests on EP0.
func (k *Keyboard) HandleControl(bmRequestType, bRequest uint8, wValue, wIndex, wLength uint16, out []byte) ([]byte, bool) {
	const (
		hidReqTypeIn   = 0xA1
		hidReqTypeOut  = 0x21
		hidReqGetReport = 0x01
		hidReqSetReport = 0x09
	)
	if bmRequestType == hidReqTypeIn && bRequest == hidReqGetReport {
		reportType := uint8(wValue >> 8)
		reportID := uint8(wValue & 0xFF)
		if reportType == 0x01 { // Input report
			k.stateMu.Lock()
			st := k.inputState
			k.stateMu.Unlock()
			if reportID == ReportIDConsumer {
				return st.BuildConsumerReport(), true
			}
			return st.BuildReport(), true
		}
	}
	if bmRequestType == hidReqTypeOut && bRequest == hidReqSetReport {
		reportType := uint8(wValue >> 8)
		if reportType == 0x02 { // Output report (LEDs)
			k.applyLEDOutput(out)
			return nil, true
		}
	}
	return nil, false
}

// HandleTransfer implements interrupt IN/OUT for Keyboard.
func (k *Keyboard) HandleTransfer(ctx context.Context, ep uint32, dir uint32, out []byte) []byte {
	if dir == usbip.DirIn {
		switch ep {
		case 1: // 0x81 - keyboard and consumer control input reports
			atomic.AddUint64(&k.tick, 1)
			k.stateMu.Lock()
			if len(k.pendingReports) > 0 {
				rep := k.pendingReports[0]
				k.pendingReports = k.pendingReports[1:]
				k.stateMu.Unlock()
				return rep
			}
			st := k.inputState
			k.stateMu.Unlock()
			return st.BuildReport()
		default:
			return nil
		}
	}
	if dir == usbip.DirOut && ep == 1 {
		// 0x01 - LED state from host
		k.applyLEDOutput(out)
	}
	return nil
}

// HID Report Descriptor for a full keyboard (Report ID 1) with 256-bit key bitmap,
// LED output, and a Consumer Control collection (Report ID 2) for cross-platform media/volume keys.
var reportDescriptor = hid.ReportDescriptor{
	Items: []hid.Item{
		hid.UsagePage{Page: hid.UsagePageGenericDesktop},
		hid.Usage{Usage: hid.UsageKeyboard},
		hid.Collection{
			Kind: hid.CollectionApplication,
			Items: []hid.Item{
				hid.ReportID{ID: ReportIDKeyboard},

				// Input Report: Modifiers (1 byte)
				hid.UsagePage{Page: hid.UsagePageKeyboard},
				hid.UsageMinimum{Min: 0xE0}, // Left Control
				hid.UsageMaximum{Max: 0xE7}, // Right GUI
				hid.LogicalMinimum{Min: 0},
				hid.LogicalMaximum{Max: 1},
				hid.ReportSize{Bits: 1},
				hid.ReportCount{Count: 8},
				hid.Input{Flags: hid.MainData | hid.MainVar | hid.MainAbs},

				// Input Report: Reserved byte (1 byte)
				hid.ReportSize{Bits: 8},
				hid.ReportCount{Count: 1},
				hid.Input{Flags: hid.MainConst},

				// Input Report: Key array bitmap (32 bytes = 256 bits)
				hid.UsagePage{Page: hid.UsagePageKeyboard},
				hid.UsageMinimum{Min: 0x00},
				hid.UsageMaximum{Max: 0xFF},
				hid.LogicalMinimum{Min: 0},
				hid.LogicalMaximum{Max: 1},
				hid.ReportSize{Bits: 1},
				hid.ReportCount{Count: 256},
				hid.Input{Flags: hid.MainData | hid.MainVar | hid.MainAbs},

				// Output Report: LEDs (1 byte)
				hid.UsagePage{Page: hid.UsagePageLEDs},
				hid.UsageMinimum{Min: 0x01}, // Num Lock
				hid.UsageMaximum{Max: 0x05}, // Kana
				hid.LogicalMinimum{Min: 0},
				hid.LogicalMaximum{Max: 1},
				hid.ReportSize{Bits: 1},
				hid.ReportCount{Count: 5},
				hid.Output{Flags: hid.MainData | hid.MainVar | hid.MainAbs},
				hid.ReportSize{Bits: 3},
				hid.ReportCount{Count: 1},
				hid.Output{Flags: hid.MainConst},
			},
		},
		hid.UsagePage{Page: hid.UsagePageConsumer},
		hid.Usage{Usage: hid.UsageConsumerControl},
		hid.Collection{
			Kind: hid.CollectionApplication,
			Items: []hid.Item{
				hid.ReportID{ID: ReportIDConsumer},
				hid.LogicalMinimum{Min: 0},
				hid.LogicalMaximum{Max: 1},
				hid.ReportSize{Bits: 1},
				hid.ReportCount{Count: 7},
				hid.Usage{Usage: hid.UsageConsumerMute},
				hid.Usage{Usage: hid.UsageConsumerVolumeUp},
				hid.Usage{Usage: hid.UsageConsumerVolumeDown},
				hid.Usage{Usage: hid.UsageConsumerPlayPause},
				hid.Usage{Usage: hid.UsageConsumerStop},
				hid.Usage{Usage: hid.UsageConsumerScanNextTrack},
				hid.Usage{Usage: hid.UsageConsumerScanPrevTrack},
				hid.Input{Flags: hid.MainData | hid.MainVar | hid.MainAbs},

				// 1-bit padding to byte boundary
				hid.ReportSize{Bits: 1},
				hid.ReportCount{Count: 1},
				hid.Input{Flags: hid.MainConst},
			},
		},
	},
}

// Descriptor defines the static USB descriptor for the keyboard.
var defaultDescriptor = usb.Descriptor{
	Device: usb.DeviceDescriptor{
		BcdUSB:             0x0200,
		BDeviceClass:       0x00,
		BDeviceSubClass:    0x00,
		BDeviceProtocol:    0x00,
		BMaxPacketSize0:    0x40, // 64 bytes
		IDVendor:           0x2E8A,
		IDProduct:          0x0010,
		BcdDevice:          0x0100,
		IManufacturer:      0x01,
		IProduct:           0x02,
		ISerialNumber:      0x03,
		BNumConfigurations: 0x01,
		Speed:              2, // Full speed
	},
	Interfaces: []usb.InterfaceConfig{
		{
			Descriptor: usb.InterfaceDescriptor{
				BInterfaceNumber:   0x00,
				BAlternateSetting:  0x00,
				BNumEndpoints:      0x02,
				BInterfaceClass:    0x03, // HID
				BInterfaceSubClass: 0x00, // No Subclass
				BInterfaceProtocol: 0x00, // None
				IInterface:         0x00,
			},
			HID: &usb.HIDFunction{
				Descriptor: usb.HIDDescriptor{
					BcdHID:       0x0111,
					BCountryCode: 0x00,
					Descriptors: []usb.HIDSubDescriptor{
						{Type: usb.ReportDescType}, // Length auto-filled from Report
					},
				},
				ReportDescriptor: reportDescriptor,
			},
			Endpoints: []usb.EndpointDescriptor{
				{
					BEndpointAddress: 0x81,
					BMAttributes:     0x03, // Interrupt
					WMaxPacketSize:   0x0040,
					BInterval:        0x02,
				},
				{
					BEndpointAddress: 0x01,
					BMAttributes:     0x03, // Interrupt
					WMaxPacketSize:   0x0008,
					BInterval:        0x02,
				},
			},
		},
	},
	Strings: map[uint8]string{
		0: "\u0409", // LangID: en-US (0x0409)
		1: "VIIPER",
		2: "HID Keyboard",
		3: "1337",
	},
}

func (k *Keyboard) GetDescriptor() *usb.Descriptor {
	return &k.descriptor
}

func (k *Keyboard) GetDeviceSpecificArgs() map[string]any {
	return map[string]any{}
}
