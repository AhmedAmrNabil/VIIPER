// Package xboxone provides an Xbox One controller device implementation using
// Microsoft's Gaming Input Protocol (GIP) over USB.
package xboxone

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Alia5/VIIPER/device"
	usbserver "github.com/Alia5/VIIPER/internal/server/usb"
	"github.com/Alia5/VIIPER/usb"
	"github.com/Alia5/VIIPER/usbip"
)

const announceRetryInterval = 250 * time.Millisecond

var (

	activeIdentityMu sync.Mutex
	activeDeviceIDs  = map[uint64]struct{}{}
)

func allocateIdentity(elite2 bool) (uint64, string) {
	baseID := gipDeviceIDDefault
	baseSerial := DefaultSerial
	if elite2 {
		baseID = gipDeviceIDElite2
		baseSerial = Elite2Serial
	}

	activeIdentityMu.Lock()
	defer activeIdentityMu.Unlock()

	for i := uint64(0); i < 128; i++ {
		candID := baseID + i*2
		if _, used := activeDeviceIDs[candID]; !used {
			activeDeviceIDs[candID] = struct{}{}
			if i == 0 {
				return candID, baseSerial
			}
			// Keep the 28-char serial format while making each concurrent instance unique.
			suffix := uint8(candID & 0xFF)
			return candID, fmt.Sprintf("%s%02X", baseSerial[:len(baseSerial)-2], suffix)
		}
	}
	return baseID, baseSerial
}

func releaseIdentity(devID uint64) {
	activeIdentityMu.Lock()
	delete(activeDeviceIDs, devID)
	activeIdentityMu.Unlock()
}

// XboxOne emulates a wired Xbox One S controller via the GIP USB protocol.
type XboxOne struct {
	device.OutputCallback[XOneRumbleState]

	ctx        context.Context
	descriptor usb.Descriptor
	elite2     bool
	deviceID   uint64

	stateMu    sync.Mutex
	inputState InputState
	inputDirty bool

	rumbleMu    sync.Mutex
	rumbleState XOneRumbleState

	ledMu              sync.Mutex
	ledCallback        func(XOneLEDState)
	guideColorCallback func(XOneGuideColorState)

	protoMu      sync.Mutex
	poweredOn    bool
	announced    bool
	guideDown    bool
	batteryState XOneBatteryState
	lastAnnounce time.Time
	seq          uint8
	ctrlQueue    [][]byte
}

// New returns a new Xbox One S (0x045E:0x02EA) device.
func New(ctx context.Context, o *device.CreateOptions) (*XboxOne, error) {
	return newController(ctx, o, false)
}

// NewElite2 returns a new Xbox Elite Wireless Controller Series 2 (0x045E:0x0B00) device.
func NewElite2(ctx context.Context, o *device.CreateOptions) (*XboxOne, error) {
	return newController(ctx, o, true)
}

func newController(ctx context.Context, o *device.CreateOptions, elite2 bool) (*XboxOne, error) {
	devID, serial := allocateIdentity(elite2)
	desc := MakeDescriptor()
	if elite2 {
		desc = MakeElite2Descriptor()
	}
	desc.Strings[3] = serial

	d := &XboxOne{
		ctx:        ctx,
		descriptor: desc,
		elite2:     elite2,
		deviceID:   devID,
		inputState: *NewInputState(),
	}
	if o != nil {
		if o.IDVendor != nil {
			d.descriptor.Device.IDVendor = *o.IDVendor
		}
		if o.IDProduct != nil {
			d.descriptor.Device.IDProduct = *o.IDProduct
		}
	}
	if ctx != nil {
		go d.announceLoop()
	} else {
		releaseIdentity(devID)
	}
	return d, nil
}

// announceLoop periodically nudges EP 1 IN while the controller is awaiting
// GIP initialization from the host so 0x02 Device Arrival packets are reliably
// retried even when no input reports are flowing yet.
func (x *XboxOne) announceLoop() {
	defer releaseIdentity(x.deviceID)
	ticker := time.NewTicker(announceRetryInterval)
	defer ticker.Stop()
	for {
		select {
		case <-x.ctx.Done():
			return
		case <-ticker.C:
			x.protoMu.Lock()
			powered := x.poweredOn
			hasCtrl := len(x.ctrlQueue) > 0
			x.protoMu.Unlock()
			if !powered || hasCtrl {
				usbserver.NotifyReport(x, EndpointIn)
			}
		}
	}
}

// SetRumbleCallback sets a callback invoked when GIP rumble commands arrive.
// The returned function clears the callback if no newer callback replaced it.
func (x *XboxOne) SetRumbleCallback(f func(XOneRumbleState)) func() {
	return x.SetOutputCallback(f)
}

// SetLEDCallback sets a callback invoked when GIP 0x0A LED commands arrive.
func (x *XboxOne) SetLEDCallback(f func(XOneLEDState)) {
	x.ledMu.Lock()
	x.ledCallback = f
	x.ledMu.Unlock()
}

// SetGuideColorCallback sets a callback invoked when GIP 0x0E Guide RGB color commands arrive.
func (x *XboxOne) SetGuideColorCallback(f func(XOneGuideColorState)) {
	x.ledMu.Lock()
	x.guideColorCallback = f
	x.ledMu.Unlock()
}

// SetBattery updates the controller's battery state and, if powered on and the
// encoded GIP 0x03 status byte changed, immediately queues a GIP 0x03 Status packet.
func (x *XboxOne) SetBattery(state XOneBatteryState) {
	x.protoMu.Lock()
	prevByte := x.batteryState.StatusByte()
	x.batteryState = state
	newByte := x.batteryState.StatusByte()
	shouldEmit := x.poweredOn && newByte != prevByte
	if shouldEmit {
		x.enqueueCtrlLocked(x.buildStatusPacketLocked())
	}
	x.protoMu.Unlock()

	if shouldEmit {
		usbserver.NotifyReport(x, EndpointIn)
	}
}

// UpdateInputState updates the device's current input state (thread-safe).
func (x *XboxOne) UpdateInputState(state InputState) {
	x.stateMu.Lock()
	prev := x.inputState
	x.inputState = state
	inputChanged := (state.Buttons&^ButtonGuide) != (prev.Buttons&^ButtonGuide) ||
		state.LT != prev.LT || state.RT != prev.RT ||
		state.LX != prev.LX || state.LY != prev.LY ||
		state.RX != prev.RX || state.RY != prev.RY
	if inputChanged {
		x.inputDirty = true
	}
	x.stateMu.Unlock()

	x.protoMu.Lock()
	powered := x.poweredOn
	newGuide := state.Buttons&ButtonGuide != 0
	guideChanged := newGuide != x.guideDown
	x.guideDown = newGuide
	if guideChanged && powered {
		x.enqueueCtrlLocked(x.buildGuidePacketLocked(newGuide))
	}
	x.protoMu.Unlock()

	if powered && (guideChanged || inputChanged) {
		usbserver.NotifyReport(x, EndpointIn)
	}
}

// HasPendingReport reports whether EP 1 IN has a queued GIP control/event packet
// (such as a Guide button press/release) or a newly updated input report ready
// for immediate delivery.
func (x *XboxOne) HasPendingReport(ep uint32) bool {
	if ep != 1 {
		return false
	}
	x.protoMu.Lock()
	hasCtrl := len(x.ctrlQueue) > 0 || !x.announced
	powered := x.poweredOn
	x.protoMu.Unlock()
	if hasCtrl {
		return true
	}
	if !powered {
		return false
	}
	x.stateMu.Lock()
	dirty := x.inputDirty
	x.stateMu.Unlock()
	return dirty
}

// HandleTransfer implements non-blocking interrupt IN/OUT transfers for GIP.
func (x *XboxOne) HandleTransfer(_ context.Context, ep uint32, dir uint32, out []byte) []byte {
	switch {
	case dir == usbip.DirIn && ep == 1:
		return x.handleInterruptIn()
	case dir == usbip.DirOut && (ep == 2 || ep == 1):
		x.handleInterruptOut(out)
		return nil
	default:
		return nil
	}
}

func (x *XboxOne) GetDescriptor() *usb.Descriptor {
	return &x.descriptor
}

func (x *XboxOne) GetDeviceSpecificArgs() map[string]any {
	return nil
}

func (x *XboxOne) handleInterruptIn() []byte {
	if pkt := x.popCtrl(); pkt != nil {
		slog.Debug("xboxone GIP IN ctrl", "cmd", pkt[0], "len", len(pkt), "hex", hex.EncodeToString(pkt))
		return pkt
	}

	x.protoMu.Lock()
	powered := x.poweredOn
	if !powered {
		if !x.announced || time.Since(x.lastAnnounce) >= announceRetryInterval {
			x.announced = true
			x.lastAnnounce = time.Now()
			pkt := x.buildAnnouncePacketLocked()
			x.protoMu.Unlock()
			slog.Debug("xboxone GIP IN announce", "len", len(pkt), "hex", hex.EncodeToString(pkt))
			return pkt
		}
		x.protoMu.Unlock()
		return nil
	}
	x.protoMu.Unlock()

	return x.nextInputReport()
}

func (x *XboxOne) handleInterruptOut(out []byte) {
	if len(out) < gipHeaderSize {
		slog.Debug("xboxone GIP OUT short", "len", len(out), "hex", hex.EncodeToString(out))
		return
	}
	cmd := out[0]
	opts := out[1]
	seq := out[2]
	payloadLen := int(out[3])
	if cmd != gipCmdRumble {
		if x.elite2 {
			slog.Info("xboxelite2 GIP OUT",
				"cmd", fmt.Sprintf("0x%02x", cmd),
				"opts", fmt.Sprintf("0x%02x", opts),
				"seq", seq,
				"plen", payloadLen,
				"hex", hex.EncodeToString(out),
			)
		} else {
			slog.Debug("xboxone GIP OUT", "cmd", cmd, "opts", opts, "seq", seq, "plen", payloadLen, "hex", hex.EncodeToString(out))
		}
	}
	payload := out[gipHeaderSize:]
	if payloadLen > len(payload) {
		payloadLen = len(payload)
	}
	payload = payload[:payloadLen]

	notifyCount := 0
	clearRumble := false

	if cmd != gipCmdAck && (opts&gipOptAck) != 0 {
		x.protoMu.Lock()
		x.enqueueCtrlLocked(buildAckPacket(seq, cmd, opts, uint16(payloadLen)))
		x.protoMu.Unlock()
		notifyCount++
	}

	switch cmd {
	case gipCmdAck:
		// Host acknowledged a device packet.
	case gipCmdIdentify:
		x.protoMu.Lock()
		before := len(x.ctrlQueue)
		x.enqueueDescriptorLocked()
		notifyCount += len(x.ctrlQueue) - before
		x.protoMu.Unlock()
	case gipCmdPower:
		if len(payload) >= 1 {
			x.protoMu.Lock()
			switch payload[0] {
			case gipPowerOn:
				x.poweredOn = true
				x.enqueueCtrlLocked(x.buildStatusPacketLocked())
				notifyCount += 2
			case gipPowerStandby, gipPowerOff:
				x.poweredOn = false
				clearRumble = true
			case gipPowerQuiesce:
				clearRumble = true
			case gipPowerReset:
				x.poweredOn = false
				x.announced = false
				x.guideDown = false
				clearRumble = true
				notifyCount++
			}
			x.protoMu.Unlock()
		}
	case gipCmdAuthenticate:
		x.protoMu.Lock()
		x.enqueueCtrlLocked([]byte{gipCmdAuthenticate, gipOptInternal, seq, 0x02, 0x01, 0x00})
		x.protoMu.Unlock()
		notifyCount++
	case gipCmdLED:
		x.handleLEDPacket(payload)
	case gipCmdGuideColor:
		x.handleGuideColorPacket(payload)
	case gipCmdFirmware:
		if (opts&gipOptInternal) != 0 && len(payload) >= 2 && payload[0] == 0x01 {
			fwMinor := uint16(30)
			if x.elite2 {
				fwMinor = 33
			}
			resp := make([]byte, gipHeaderSize+14)
			resp[0] = gipCmdFirmware
			resp[1] = gipOptInternal
			resp[2] = seq
			resp[3] = 14
			resp[4] = 0x01
			resp[5] = payload[1]
			binary.LittleEndian.PutUint16(resp[10:12], 5)
			binary.LittleEndian.PutUint16(resp[12:14], fwMinor)
			x.protoMu.Lock()
			x.enqueueCtrlLocked(resp)
			x.protoMu.Unlock()
			notifyCount++
		}
	case gipCmdExtended:
		if (opts&gipOptInternal) != 0 && len(payload) >= 1 && payload[0] == 0x04 {
			serial := x.descriptor.Strings[3]
			if len(serial) > 14 {
				serial = serial[:14]
			}
			resp := make([]byte, gipHeaderSize+2+len(serial))
			resp[0] = gipCmdExtended
			resp[1] = gipOptInternal
			resp[2] = seq
			resp[3] = uint8(2 + len(serial))
			resp[4] = 0x04 // GIP_EXTCMD_GET_SERIAL_NUMBER
			resp[5] = 0x00 // GIP_EXTENDED_STATUS_OK
			copy(resp[6:], serial)
			x.protoMu.Lock()
			x.enqueueCtrlLocked(resp)
			x.protoMu.Unlock()
			notifyCount++
		}
	case gipCmdRumble:
		x.handleRumblePacket(payload)
	}

	if clearRumble {
		x.rumbleMu.Lock()
		wasActive := x.rumbleState != (XOneRumbleState{})
		x.rumbleState = XOneRumbleState{}
		x.rumbleMu.Unlock()
		if wasActive {
			x.EmitOutput(XOneRumbleState{})
		}
	}

	for range notifyCount {
		usbserver.NotifyReport(x, EndpointIn)
	}
}

func (x *XboxOne) handleLEDPacket(payload []byte) {
	if len(payload) < gipLEDPayloadSize || payload[0] != 0x00 {
		return
	}
	state := XOneLEDState{
		Mode:       payload[1],
		Brightness: payload[2],
	}
	x.ledMu.Lock()
	cb := x.ledCallback
	x.ledMu.Unlock()
	if cb != nil {
		cb(state)
	}
}

func (x *XboxOne) handleGuideColorPacket(payload []byte) {
	if len(payload) < gipGuideColorPayloadSize {
		return
	}
	state := XOneGuideColorState{
		White: payload[1],
		Red:   payload[2],
		Green: payload[3],
		Blue:  payload[4],
	}
	x.ledMu.Lock()
	cb := x.guideColorCallback
	x.ledMu.Unlock()
	if cb != nil {
		cb(state)
	}
}

func (x *XboxOne) handleRumblePacket(payload []byte) {
	if len(payload) < gipRumblePayloadSize {
		return
	}
	motors := payload[1]
	ltRaw := payload[2]
	rtRaw := payload[3]
	leftRaw := payload[4]
	rightRaw := payload[5]
	duration := payload[6]

	x.rumbleMu.Lock()
	state := x.rumbleState
	if motors == 0 {
		state = XOneRumbleState{}
	} else {
		if motors&gipMotorLeftTrigger != 0 {
			if duration == 0 {
				state.LeftTrigger = 0
			} else {
				state.LeftTrigger = scaleGIPMotor(ltRaw)
			}
		}
		if motors&gipMotorRightTrigger != 0 {
			if duration == 0 {
				state.RightTrigger = 0
			} else {
				state.RightTrigger = scaleGIPMotor(rtRaw)
			}
		}
		if motors&gipMotorLeft != 0 {
			if duration == 0 {
				state.LeftMotor = 0
			} else {
				state.LeftMotor = scaleGIPMotor(leftRaw)
			}
		}
		if motors&gipMotorRight != 0 {
			if duration == 0 {
				state.RightMotor = 0
			} else {
				state.RightMotor = scaleGIPMotor(rightRaw)
			}
		}
	}
	x.rumbleState = state
	x.rumbleMu.Unlock()

	x.EmitOutput(state)
}

func (x *XboxOne) nextInputReport() []byte {
	x.stateMu.Lock()
	st := x.inputState
	x.inputDirty = false
	x.stateMu.Unlock()

	x.protoMu.Lock()
	seq := x.nextSeqLocked()
	x.protoMu.Unlock()

	if x.elite2 {
		return st.BuildElite2Report(seq)
	}
	return st.BuildReport(seq)
}

func (x *XboxOne) nextSeqLocked() uint8 {
	x.seq++
	if x.seq == 0 {
		x.seq = 1
	}
	return x.seq
}

func (x *XboxOne) enqueueCtrlLocked(pkt []byte) {
	x.ctrlQueue = append(x.ctrlQueue, pkt)
}

func (x *XboxOne) popCtrl() []byte {
	x.protoMu.Lock()
	defer x.protoMu.Unlock()
	if len(x.ctrlQueue) == 0 {
		return nil
	}
	pkt := x.ctrlQueue[0]
	x.ctrlQueue = x.ctrlQueue[1:]
	return pkt
}

// buildAnnouncePacketLocked builds the 32-byte MS-GIPUSB 0x02 Hello Device packet.
func (x *XboxOne) buildAnnouncePacketLocked() []byte {
	const payloadLen = 28
	pkt := make([]byte, gipHeaderSize+payloadLen)
	pkt[0] = gipCmdAnnounce
	pkt[1] = gipOptInternal
	pkt[2] = x.nextSeqLocked()
	pkt[3] = payloadLen

	// [4:12]: 8-byte Primary Device ID (LE uint64: 0x0000FFFBxxxxxxxx).
	// MS-GIPUSB requires MSB bytes 0x00, 0x00, 0xFF, 0xFB or the host ignores Hello.
	binary.LittleEndian.PutUint64(pkt[4:12], x.deviceID)
	// [12:14]: Vendor ID, [14:16]: Product ID
	binary.LittleEndian.PutUint16(pkt[12:14], x.descriptor.Device.IDVendor)
	binary.LittleEndian.PutUint16(pkt[14:16], x.descriptor.Device.IDProduct)
	// [16:24]: Firmware version (Major=5, Minor=30 for One S / 33 for Elite 2)
	// Major/Minor must match SupportsDeviceFirmwareVersions in metadata.
	fwMinor := uint16(30)
	if x.elite2 {
		fwMinor = 33
	}
	binary.LittleEndian.PutUint16(pkt[16:18], 5)
	binary.LittleEndian.PutUint16(pkt[18:20], fwMinor)
	binary.LittleEndian.PutUint16(pkt[20:22], 0)
	binary.LittleEndian.PutUint16(pkt[22:24], 0)
	// [24:26]: Hardware version (Major=1, Minor=0)
	pkt[24] = 0x01
	pkt[25] = 0x00
	// [26:28]: RF Protocol version (Major=1, Minor=0)
	pkt[26] = 0x01
	pkt[27] = 0x00
	// [28:30]: Security Protocol version (Major=1, Minor=0)
	pkt[28] = 0x01
	pkt[29] = 0x00
	// [30:32]: GIP version (Major=1, Minor=0)
	pkt[30] = 0x01
	pkt[31] = 0x00

	return pkt
}

// buildStatusPacketLocked builds an 8-byte MS-GIPUSB 0x03 Status Device packet.
func (x *XboxOne) buildStatusPacketLocked() []byte {
	return []byte{
		gipCmdStatus,
		gipOptInternal,
		x.nextSeqLocked(),
		0x04,
		x.batteryState.StatusByte(),
		0x00,
		0x00,
		0x00,
	}
}

// buildGuidePacketLocked builds a GIP 0x07 Virtual Key packet for the Guide button.
func (x *XboxOne) buildGuidePacketLocked(pressed bool) []byte {
	state := uint8(0x00)
	if pressed {
		state = 0x01
	}
	return []byte{
		gipCmdVirtualKey,
		gipOptInternal,
		x.nextSeqLocked(),
		0x02,
		state,
		gipVirtualKeyGuide,
	}
}

// buildAckPacket builds a 13-byte GIP 0x01 Acknowledge packet.
func buildAckPacket(seq, innerCmd, innerOpts uint8, bytesReceived uint16) []byte {
	const payloadLen = 9
	pkt := make([]byte, gipHeaderSize+payloadLen)
	pkt[0] = gipCmdAck
	pkt[1] = gipOptInternal
	pkt[2] = seq
	pkt[3] = payloadLen
	pkt[4] = 0x00
	pkt[5] = innerCmd
	pkt[6] = innerOpts
	binary.LittleEndian.PutUint16(pkt[7:9], bytesReceived)
	binary.LittleEndian.PutUint16(pkt[9:11], 0x0000)
	binary.LittleEndian.PutUint16(pkt[11:13], 0x0000)
	return pkt
}

// enqueueDescriptorLocked splits the GIP 0x04 device descriptor into <=64-byte
// GIP chunk packets and queues them on ctrlQueue.
func (x *XboxOne) enqueueDescriptorLocked() {
	desc := buildGIPDescriptor(x.elite2)
	if len(desc)+gipHeaderSize <= gipMaxPacketSize {
		pkt := make([]byte, gipHeaderSize+len(desc))
		pkt[0] = gipCmdIdentify
		pkt[1] = gipOptInternal
		pkt[2] = x.nextSeqLocked()
		pkt[3] = uint8(len(desc))
		copy(pkt[gipHeaderSize:], desc)
		x.enqueueCtrlLocked(pkt)
		return
	}

	const maxChunkData = 58
	offset := 0
	first := true
	for offset < len(desc) {
		end := offset + maxChunkData
		if end > len(desc) {
			end = len(desc)
		}
		chunk := desc[offset:end]

		opts := gipOptInternal | gipOptChunk
		chunkMeta := offset
		if first {
			opts |= gipOptChunkStart
			chunkMeta = len(desc)
			first = false
		}

		pkt := make([]byte, 0, gipHeaderSize+2+len(chunk))
		pkt = append(pkt, gipCmdIdentify, opts, x.nextSeqLocked(), uint8(len(chunk)))
		pkt = appendLEB128(pkt, chunkMeta)
		pkt = append(pkt, chunk...)
		x.enqueueCtrlLocked(pkt)

		offset = end
	}

	// Trailing zero-length chunk signals completion of chunked transfer.
	term := make([]byte, 0, gipHeaderSize+2)
	term = append(term, gipCmdIdentify, gipOptInternal|gipOptChunk, x.nextSeqLocked(), 0x00)
	term = appendLEB128(term, len(desc))
	x.enqueueCtrlLocked(term)
}
