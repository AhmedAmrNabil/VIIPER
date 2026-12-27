package xboxone

import (
	"encoding/binary"
	"io"
)

// InputState represents the controller state used to build a GIP input report.
// Values follow XInput's convention, matching the xbox360 package.
// viiper:wire xboxone c2s buttons:u32 lt:u8 rt:u8 lx:i16 ly:i16 rx:i16 ry:i16 reserved:u8*6
type InputState struct {
	// Button bitfield (lower 16 bits used; see Button* constants).
	Buttons uint32
	// Triggers: 0-255 (scaled to 10-bit 0-1023 on the GIP wire).
	LT, RT uint8
	// Sticks: signed 16-bit little-endian values (-32768 to 32767).
	LX, LY   int16
	RX, RY   int16
	Reserved [6]byte
}

// NewInputState returns an Xbox One input state in its neutral/resting state.
func NewInputState() *InputState { return &InputState{} }

// BuildReport encodes InputState into the 18-byte GIP 0x20 gamepad input report.
// Layout (indices in the returned slice):
//
//	 0: 0x20      - GIP Input Report Command
//	 1: 0x00      - Options / Flags
//	 2: seq       - Sequence counter (1-255; 0x00 is reserved in GIP)
//	 3: 0x0E      - Payload length (14 bytes)
//	 4-5: Buttons (little-endian uint16, GIP button bit layout)
//	 6-7: LT      (little-endian uint16, 10-bit: 0-1023)
//	 8-9: RT      (little-endian uint16, 10-bit: 0-1023)
//	10-11: LX     (little-endian int16)
//	12-13: LY     (little-endian int16)
//	14-15: RX     (little-endian int16)
//	16-17: RY     (little-endian int16)
//
// Note: ButtonGuide is reported asynchronously via GIP command 0x07 rather than
// inside command 0x20.
func (x *InputState) BuildReport(seq uint8) []byte {
	b := make([]byte, gipInputReportSize)
	b[0] = gipCmdInput
	b[1] = 0x00
	b[2] = seq
	b[3] = gipInputPayloadSize

	var buttons uint16
	if x.Buttons&ButtonStart != 0 {
		buttons |= gipBtnMenu
	}
	if x.Buttons&ButtonBack != 0 {
		buttons |= gipBtnView
	}
	if x.Buttons&ButtonA != 0 {
		buttons |= gipBtnA
	}
	if x.Buttons&ButtonB != 0 {
		buttons |= gipBtnB
	}
	if x.Buttons&ButtonX != 0 {
		buttons |= gipBtnX
	}
	if x.Buttons&ButtonY != 0 {
		buttons |= gipBtnY
	}
	if x.Buttons&ButtonDPadUp != 0 {
		buttons |= gipBtnDPadU
	}
	if x.Buttons&ButtonDPadDown != 0 {
		buttons |= gipBtnDPadD
	}
	if x.Buttons&ButtonDPadLeft != 0 {
		buttons |= gipBtnDPadL
	}
	if x.Buttons&ButtonDPadRight != 0 {
		buttons |= gipBtnDPadR
	}
	if x.Buttons&ButtonLShoulder != 0 {
		buttons |= gipBtnBumperL
	}
	if x.Buttons&ButtonRShoulder != 0 {
		buttons |= gipBtnBumperR
	}
	if x.Buttons&ButtonLThumb != 0 {
		buttons |= gipBtnStickL
	}
	if x.Buttons&ButtonRThumb != 0 {
		buttons |= gipBtnStickR
	}
	binary.LittleEndian.PutUint16(b[4:6], buttons)

	// Scale 8-bit triggers (0-255) to GIP 10-bit triggers (0-1023).
	lt10 := uint16(uint32(x.LT) * 1023 / 255)
	rt10 := uint16(uint32(x.RT) * 1023 / 255)
	binary.LittleEndian.PutUint16(b[6:8], lt10)
	binary.LittleEndian.PutUint16(b[8:10], rt10)

	binary.LittleEndian.PutUint16(b[10:12], uint16(x.LX))
	binary.LittleEndian.PutUint16(b[12:14], uint16(x.LY))
	binary.LittleEndian.PutUint16(b[14:16], uint16(x.RX))
	binary.LittleEndian.PutUint16(b[16:18], uint16(x.RY))

	return b
}

// BuildElite2Report encodes InputState into the 51-byte GIP 0x20 gamepad input
// report used by Xbox Elite Series 2 controllers on firmware 5.17+ (47-byte payload):
//   - [4:18]:  standard 14-byte gamepad payload (buttons, LT, RT, sticks)
//   - [18]:    payload[14] rear paddles bitmask (0x01=P1, 0x02=P2, 0x04=P3, 0x08=P4)
//   - [24]:    payload[20] active profile slot (0 = unmapped default, exposing raw paddles)
func (x *InputState) BuildElite2Report(seq uint8) []byte {
	base := x.BuildReport(seq)
	b := make([]byte, gipElite2InputReportSize)
	copy(b, base)
	b[3] = gipElite2InputPayloadSize

	var paddles uint8
	if x.Buttons&ButtonPaddle1 != 0 {
		paddles |= 0x01
	}
	if x.Buttons&ButtonPaddle2 != 0 {
		paddles |= 0x02
	}
	if x.Buttons&ButtonPaddle3 != 0 {
		paddles |= 0x04
	}
	if x.Buttons&ButtonPaddle4 != 0 {
		paddles |= 0x08
	}
	b[gipHeaderSize+gipElite2PaddleOffset] = paddles
	return b
}

// MarshalBinary encodes InputState to 20 bytes.
func (x *InputState) MarshalBinary() ([]byte, error) {
	b := make([]byte, InputWireSize)
	binary.LittleEndian.PutUint32(b[0:4], x.Buttons)
	b[4] = x.LT
	b[5] = x.RT
	binary.LittleEndian.PutUint16(b[6:8], uint16(x.LX))
	binary.LittleEndian.PutUint16(b[8:10], uint16(x.LY))
	binary.LittleEndian.PutUint16(b[10:12], uint16(x.RX))
	binary.LittleEndian.PutUint16(b[12:14], uint16(x.RY))
	copy(b[14:20], x.Reserved[:])
	return b, nil
}

// UnmarshalBinary decodes 20 bytes into InputState.
func (x *InputState) UnmarshalBinary(data []byte) error {
	if len(data) < InputWireSize {
		return io.ErrUnexpectedEOF
	}
	x.Buttons = binary.LittleEndian.Uint32(data[0:4])
	x.LT = data[4]
	x.RT = data[5]
	x.LX = int16(binary.LittleEndian.Uint16(data[6:8]))
	x.LY = int16(binary.LittleEndian.Uint16(data[8:10]))
	x.RX = int16(binary.LittleEndian.Uint16(data[10:12]))
	x.RY = int16(binary.LittleEndian.Uint16(data[12:14]))
	copy(x.Reserved[:], data[14:20])
	return nil
}

// XOneRumbleState is the wire format for 4-motor rumble commands sent from
// device to client. GIP native motor values (0-100) are scaled to 0-255 for
// consistency with other VIIPER controllers.
// Total size: 4 bytes (fixed).
//
// viiper:wire xboxone s2c left:u8 right:u8 leftTrigger:u8 rightTrigger:u8
type XOneRumbleState struct {
	LeftMotor    uint8
	RightMotor   uint8
	LeftTrigger  uint8
	RightTrigger uint8
}

// MarshalBinary encodes XOneRumbleState to 4 bytes.
func (r *XOneRumbleState) MarshalBinary() ([]byte, error) {
	return []byte{r.LeftMotor, r.RightMotor, r.LeftTrigger, r.RightTrigger}, nil
}

// UnmarshalBinary decodes 4 bytes into XOneRumbleState.
func (r *XOneRumbleState) UnmarshalBinary(data []byte) error {
	if len(data) < RumbleWireSize {
		return io.ErrUnexpectedEOF
	}
	r.LeftMotor = data[0]
	r.RightMotor = data[1]
	r.LeftTrigger = data[2]
	r.RightTrigger = data[3]
	return nil
}

// XOneLEDState represents a GIP 0x0A Guide button LED command from the host.
type XOneLEDState struct {
	Mode       uint8 // LEDMode* (0=Off, 1=On, 2=BlinkFast, 3=BlinkNormal, 4=BlinkSlow, 5=FadeSlow, 6=FadeFast)
	Brightness uint8 // GIP brightness in nits (typically 0-50; 20 is standard default)
}

// XOneGuideColorState represents a GIP 0x0E Guide button RGB color command (Elite Series 2).
type XOneGuideColorState struct {
	White uint8 // Additive white intensity (0-255)
	Red   uint8 // Red channel (0-255)
	Green uint8 // Green channel (0-255)
	Blue  uint8 // Blue channel (0-255)
}

// XOneBatteryState represents the battery status reported via GIP 0x03 Status.
type XOneBatteryState struct {
	Type     uint8 // BatteryType* (0=Wired, 1=Standard, 2=ChargeKit, 3=Unknown)
	Level    uint8 // BatteryLevel* (0=Empty, 1=Low, 2=Medium, 3=Full)
	Charging bool  // True if actively charging
}

// StatusByte encodes XOneBatteryState into GIP 0x03 Status payload[0].
func (b XOneBatteryState) StatusByte() uint8 {
	v := gipStatusConnected | ((b.Type & 0x03) << 2) | (b.Level & 0x03)
	if b.Charging {
		v |= gipStatusCharging
	}
	return v
}

// scaleGIPMotor converts a GIP motor intensity (0-100) to 0-255.
func scaleGIPMotor(v uint8) uint8 {
	if v >= 100 {
		return 255
	}
	return uint8((uint16(v)*255 + 50) / 100)
}
