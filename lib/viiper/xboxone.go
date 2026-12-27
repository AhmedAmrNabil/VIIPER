package main

/*
#include <stdint.h>
#include <stdlib.h>

typedef uintptr_t USBServerHandle;

typedef uintptr_t XboxOneDeviceHandle;

#define XBOXONE_BUTTON_DPAD_UP     0x0001u
#define XBOXONE_BUTTON_DPAD_DOWN   0x0002u
#define XBOXONE_BUTTON_DPAD_LEFT   0x0004u
#define XBOXONE_BUTTON_DPAD_RIGHT  0x0008u
#define XBOXONE_BUTTON_START       0x0010u
#define XBOXONE_BUTTON_BACK        0x0020u
#define XBOXONE_BUTTON_LTHUMB      0x0040u
#define XBOXONE_BUTTON_RTHUMB      0x0080u
#define XBOXONE_BUTTON_LSHOULDER   0x0100u
#define XBOXONE_BUTTON_RSHOULDER   0x0200u
#define XBOXONE_BUTTON_GUIDE       0x0400u
#define XBOXONE_BUTTON_A           0x1000u
#define XBOXONE_BUTTON_B           0x2000u
#define XBOXONE_BUTTON_X           0x4000u
#define XBOXONE_BUTTON_Y           0x8000u
#define XBOXONE_BUTTON_PADDLE1     0x00010000u
#define XBOXONE_BUTTON_PADDLE2     0x00020000u
#define XBOXONE_BUTTON_PADDLE3     0x00040000u
#define XBOXONE_BUTTON_PADDLE4     0x00080000u

typedef struct {
	// Button bitfield (lower 16 bits standard, bits 16-19 Elite 2 paddles; see XBOXONE_BUTTON_* defines)
	uint32_t Buttons;
	// Triggers: 0-255 (scaled to 10-bit 0-1023 on the GIP wire)
	uint8_t LT;
	uint8_t RT;
	// Sticks: signed 16-bit little endian values
	int16_t LX;
	int16_t LY;
	int16_t RX;
	int16_t RY;
	uint8_t Reserved[6];
} XboxOneDeviceState;

#define XBOXONE_LED_MODE_OFF          0x00u
#define XBOXONE_LED_MODE_ON           0x01u
#define XBOXONE_LED_MODE_BLINK_FAST   0x02u
#define XBOXONE_LED_MODE_BLINK_NORMAL 0x03u
#define XBOXONE_LED_MODE_BLINK_SLOW   0x04u
#define XBOXONE_LED_MODE_FADE_SLOW    0x05u
#define XBOXONE_LED_MODE_FADE_FAST    0x06u

#define XBOXONE_BATTERY_TYPE_WIRED      0x00u
#define XBOXONE_BATTERY_TYPE_STANDARD   0x01u
#define XBOXONE_BATTERY_TYPE_CHARGE_KIT 0x02u
#define XBOXONE_BATTERY_TYPE_UNKNOWN    0x03u

#define XBOXONE_BATTERY_LEVEL_EMPTY     0x00u
#define XBOXONE_BATTERY_LEVEL_LOW       0x01u
#define XBOXONE_BATTERY_LEVEL_MEDIUM    0x02u
#define XBOXONE_BATTERY_LEVEL_FULL      0x03u

typedef void (*XboxOneRumbleCallback)(XboxOneDeviceHandle handle, uint8_t leftMotor, uint8_t rightMotor, uint8_t leftTrigger, uint8_t rightTrigger);

static void viiper_call_xboxone_rumble(XboxOneRumbleCallback fn, XboxOneDeviceHandle handle, uint8_t left, uint8_t right, uint8_t leftTrigger, uint8_t rightTrigger) {
	fn(handle, left, right, leftTrigger, rightTrigger);
}

typedef void (*XboxOneLEDCallback)(XboxOneDeviceHandle handle, uint8_t mode, uint8_t brightness);

static void viiper_call_xboxone_led(XboxOneLEDCallback fn, XboxOneDeviceHandle handle, uint8_t mode, uint8_t brightness) {
	fn(handle, mode, brightness);
}

typedef void (*XboxOneGuideColorCallback)(XboxOneDeviceHandle handle, uint8_t white, uint8_t red, uint8_t green, uint8_t blue);

static void viiper_call_xboxone_guide_color(XboxOneGuideColorCallback fn, XboxOneDeviceHandle handle, uint8_t white, uint8_t red, uint8_t green, uint8_t blue) {
	fn(handle, white, red, green, blue);
}

*/
import "C"
import (
	"context"
	"fmt"
	"log/slog"
	"runtime/cgo"
	"slices"

	"github.com/Alia5/VIIPER/device"
	"github.com/Alia5/VIIPER/device/xboxone"
	"github.com/Alia5/VIIPER/internal/server/api"
)

// CreateXboxOne creates a new Xbox One S (0x045E:0x02EA, GIP) device on the bus with the given ID on the server associated with the given handle.
// @param serverHandle Handle to the USB server.
// @param outDeviceHandle Output parameter for the created device handle.
// @param busID ID of the bus to add the device to.
// @param autoAttachLocalhost If true, the device will be automatically attached to a USBIP-Client/Driver running on THIS machine.
// @param idVendor Optional USB vendor ID to set on the device (0 = default 0x045E).
// @param idProduct Optional USB product ID to set on the device (0 = default 0x02EA).
//
//export CreateXboxOne
func CreateXboxOne(
	serverHandle C.USBServerHandle,
	outDeviceHandle *C.XboxOneDeviceHandle,
	busID uint32,
	autoAttachLocalhost bool,
	idVendor uint16,
	idProduct uint16,
) bool {
	return createXboxOneDevice(serverHandle, outDeviceHandle, busID, autoAttachLocalhost, idVendor, idProduct, false)
}

// CreateXboxElite2 creates a new Xbox Elite Wireless Controller Series 2 (0x045E:0x0B00, GIP) device on the bus.
// The returned handle works with SetXboxOneDeviceState, SetXboxOneRumbleCallback, SetXboxOneLEDCallback, SetXboxOneBattery, and RemoveXboxOne.
// @param serverHandle Handle to the USB server.
// @param outDeviceHandle Output parameter for the created device handle.
// @param busID ID of the bus to add the device to.
// @param autoAttachLocalhost If true, the device will be automatically attached to a USBIP-Client/Driver running on THIS machine.
// @param idVendor Optional USB vendor ID to set on the device (0 = default 0x045E).
// @param idProduct Optional USB product ID to set on the device (0 = default 0x0B00).
//
//export CreateXboxElite2
func CreateXboxElite2(
	serverHandle C.USBServerHandle,
	outDeviceHandle *C.XboxOneDeviceHandle,
	busID uint32,
	autoAttachLocalhost bool,
	idVendor uint16,
	idProduct uint16,
) bool {
	return createXboxOneDevice(serverHandle, outDeviceHandle, busID, autoAttachLocalhost, idVendor, idProduct, true)
}

func createXboxOneDevice(
	serverHandle C.USBServerHandle,
	outDeviceHandle *C.XboxOneDeviceHandle,
	busID uint32,
	autoAttachLocalhost bool,
	idVendor uint16,
	idProduct uint16,
	elite2 bool,
) bool {
	sh := cgo.Handle(serverHandle)
	shw, ok := sh.Value().(*usbServerHandleWrapper)
	if !ok {
		return false
	}
	bus := shw.s.GetBus(busID)
	if bus == nil {
		return false
	}

	opts := &device.CreateOptions{}
	if idVendor != 0 {
		opts.IDVendor = &idVendor
	}
	if idProduct != 0 {
		opts.IDProduct = &idProduct
	}

	ctx, cancel := context.WithCancel(context.Background())
	var (
		d   *xboxone.XboxOne
		err error
	)
	if elite2 {
		d, err = xboxone.NewElite2(ctx, opts)
	} else {
		d, err = xboxone.New(ctx, opts)
	}
	if err != nil {
		cancel()
		return false
	}
	devCtx, err := bus.Add(d, cancel)
	if err != nil {
		cancel()
		return false
	}
	exportMeta := device.GetDeviceMeta(devCtx)
	if exportMeta == nil {
		return false
	}

	if autoAttachLocalhost {
		err := api.AttachLocalhostClient(
			context.Background(),
			exportMeta,
			shw.s.GetListenPort(),
			true,
			slog.Default(),
		)
		if err != nil {
			slog.Error("failed to auto-attach localhost client", "error", err)
			return false
		}
	}

	handleWrapper := &deviceHandleWrapper{
		device:     d,
		exportMeta: exportMeta,
		usbServer:  shw,
	}
	*outDeviceHandle = C.XboxOneDeviceHandle(cgo.NewHandle(handleWrapper))

	shw.mtx.Lock()
	defer shw.mtx.Unlock()
	shw.deviceHandles[busID] = append(shw.deviceHandles[busID], deviceHandle(*outDeviceHandle))
	return true
}

// SetXboxOneDeviceState updates the input state of the Xbox One device associated with the given handle.
// @param handle Handle to the Xbox One device to update.
// @param state New input state to set on the device.
//
//export SetXboxOneDeviceState
func SetXboxOneDeviceState(handle C.XboxOneDeviceHandle, state C.XboxOneDeviceState) bool {
	dh := cgo.Handle(handle)
	dhw, ok := dh.Value().(*deviceHandleWrapper)
	if !ok {
		return false
	}
	xboxonedevice, ok := dhw.device.(*xboxone.XboxOne)
	if !ok {
		return false
	}
	deviceState := xboxone.InputState{
		Buttons: uint32(state.Buttons),
		LT:      uint8(state.LT),
		RT:      uint8(state.RT),
		LX:      int16(state.LX),
		LY:      int16(state.LY),
		RX:      int16(state.RX),
		RY:      int16(state.RY),
	}
	for i, v := range state.Reserved {
		deviceState.Reserved[i] = byte(v)
	}

	xboxonedevice.UpdateInputState(deviceState)
	return true
}

// RemoveXboxOne removes the Xbox One device associated with the given handle from the server.
// @param handle Handle to the Xbox One device to remove.
//
//export RemoveXboxOne
func RemoveXboxOne(handle C.XboxOneDeviceHandle) bool {
	dh := cgo.Handle(handle)
	dhw, ok := dh.Value().(*deviceHandleWrapper)
	if !ok {
		return false
	}
	if err := dhw.usbServer.s.RemoveDeviceByID(dhw.exportMeta.BusID, fmt.Sprintf("%d", dhw.exportMeta.DevID)); err != nil {
		return false
	}

	shw := dhw.usbServer
	busID := dhw.exportMeta.BusID

	shw.mtx.Lock()
	defer shw.mtx.Unlock()
	shw.deviceHandles[busID] = slices.DeleteFunc(shw.deviceHandles[busID], func(h deviceHandle) bool {
		return h == deviceHandle(handle)
	})
	dh.Delete()

	return true
}

// SetXboxOneRumbleCallback sets a callback to be invoked when the host sends 4-motor GIP rumble commands to the device.
// @param handle Handle to the Xbox One device.
// @param callback Callback function receiving the device handle and left/right grip and left/right trigger motor intensities (0-255). Pass NULL to clear.
//
//export SetXboxOneRumbleCallback
func SetXboxOneRumbleCallback(handle C.XboxOneDeviceHandle, cb C.XboxOneRumbleCallback) bool {
	dh := cgo.Handle(handle)
	dhw, ok := dh.Value().(*deviceHandleWrapper)
	if !ok {
		return false
	}
	xboxonedevice, ok := dhw.device.(*xboxone.XboxOne)
	if !ok {
		return false
	}
	if cb == nil {
		xboxonedevice.SetRumbleCallback(nil)
		return true
	}
	xboxonedevice.SetRumbleCallback(func(rumble xboxone.XOneRumbleState) {
		C.viiper_call_xboxone_rumble(cb, handle,
			C.uint8_t(rumble.LeftMotor),
			C.uint8_t(rumble.RightMotor),
			C.uint8_t(rumble.LeftTrigger),
			C.uint8_t(rumble.RightTrigger),
		)
	})
	return true
}

// SetXboxOneLEDCallback sets a callback to be invoked when the host sends GIP 0x0A Guide LED commands.
// @param handle Handle to the Xbox One device.
// @param callback Callback receiving the device handle, LED mode (XBOXONE_LED_MODE_*), and brightness (0-50 nits). Pass NULL to clear.
//
//export SetXboxOneLEDCallback
func SetXboxOneLEDCallback(handle C.XboxOneDeviceHandle, cb C.XboxOneLEDCallback) bool {
	dh := cgo.Handle(handle)
	dhw, ok := dh.Value().(*deviceHandleWrapper)
	if !ok {
		return false
	}
	xboxonedevice, ok := dhw.device.(*xboxone.XboxOne)
	if !ok {
		return false
	}
	if cb == nil {
		xboxonedevice.SetLEDCallback(nil)
		return true
	}
	xboxonedevice.SetLEDCallback(func(led xboxone.XOneLEDState) {
		C.viiper_call_xboxone_led(cb, handle, C.uint8_t(led.Mode), C.uint8_t(led.Brightness))
	})
	return true
}

// SetXboxOneGuideColorCallback sets a callback to be invoked when the host sends GIP 0x0E Guide RGB color commands (Elite Series 2).
// @param handle Handle to the Xbox One / Elite Series 2 device.
// @param callback Callback receiving the device handle and white/red/green/blue channel intensities (0-255). Pass NULL to clear.
//
//export SetXboxOneGuideColorCallback
func SetXboxOneGuideColorCallback(handle C.XboxOneDeviceHandle, cb C.XboxOneGuideColorCallback) bool {
	dh := cgo.Handle(handle)
	dhw, ok := dh.Value().(*deviceHandleWrapper)
	if !ok {
		return false
	}
	xboxonedevice, ok := dhw.device.(*xboxone.XboxOne)
	if !ok {
		return false
	}
	if cb == nil {
		xboxonedevice.SetGuideColorCallback(nil)
		return true
	}
	xboxonedevice.SetGuideColorCallback(func(c xboxone.XOneGuideColorState) {
		C.viiper_call_xboxone_guide_color(cb, handle, C.uint8_t(c.White), C.uint8_t(c.Red), C.uint8_t(c.Green), C.uint8_t(c.Blue))
	})
	return true
}

// SetXboxOneBattery updates the battery status reported to the host via GIP 0x03 Status packets.
// @param handle Handle to the Xbox One device.
// @param batteryType Battery type (XBOXONE_BATTERY_TYPE_*).
// @param batteryLevel Discrete battery level (XBOXONE_BATTERY_LEVEL_*).
// @param charging True if the battery is actively charging.
//
//export SetXboxOneBattery
func SetXboxOneBattery(handle C.XboxOneDeviceHandle, batteryType uint8, batteryLevel uint8, charging bool) bool {
	dh := cgo.Handle(handle)
	dhw, ok := dh.Value().(*deviceHandleWrapper)
	if !ok {
		return false
	}
	xboxonedevice, ok := dhw.device.(*xboxone.XboxOne)
	if !ok {
		return false
	}
	xboxonedevice.SetBattery(xboxone.XOneBatteryState{
		Type:     batteryType,
		Level:    batteryLevel,
		Charging: charging,
	})
	return true
}
