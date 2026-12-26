package keyboard

import (
	"io"
)

// InputState represents the keyboard state used to build a report.
// Internally uses a 256-bit bitmap for N-key rollover support.
// viiper:wire keyboard c2s modifiers:u8 count:u8 keys:u8*count
type InputState struct {
	Modifiers uint8     // bit 0-7: LCtrl, LShift, LAlt, LGui, RCtrl, RShift, RAlt, RGui
	KeyBitmap [32]uint8 // 256 bits for HID usage codes 0x00-0xFF
}

// NewInputState returns a keyboard input state in its neutral/resting state.
func NewInputState() *InputState { return &InputState{} }

// LEDState represents the state of keyboard LEDs controlled by the host.
// viiper:wire keyboard s2c leds:u8
type LEDState struct {
	NumLock    bool
	CapsLock   bool
	ScrollLock bool
	Compose    bool
	Kana       bool
}

// UnmarshalBinary decodes a 1-byte LED bitmask into LEDState.
// Bits are defined by LEDNumLock, LEDCapsLock, LEDScrollLock, LEDCompose, LEDKana.
func (ls *LEDState) UnmarshalBinary(data []byte) error {
	if len(data) < 1 {
		return io.ErrUnexpectedEOF
	}
	b := data[0]
	ls.NumLock = b&LEDNumLock != 0
	ls.CapsLock = b&LEDCapsLock != 0
	ls.ScrollLock = b&LEDScrollLock != 0
	ls.Compose = b&LEDCompose != 0
	ls.Kana = b&LEDKana != 0
	return nil
}

// Report IDs for the multi-collection HID keyboard descriptor.
const (
	ReportIDKeyboard uint8 = 1
	ReportIDConsumer uint8 = 2
)

// Consumer Control report bitmasks (Report ID 2, byte 1).
const (
	ConsumerBitMute       uint8 = 1 << 0 // Usage 0xE2: Mute
	ConsumerBitVolumeUp   uint8 = 1 << 1 // Usage 0xE9: Volume Increment
	ConsumerBitVolumeDown uint8 = 1 << 2 // Usage 0xEA: Volume Decrement
	ConsumerBitPlayPause  uint8 = 1 << 3 // Usage 0xCD: Play/Pause
	ConsumerBitStop       uint8 = 1 << 4 // Usage 0xB7: Stop
	ConsumerBitNextTrack  uint8 = 1 << 5 // Usage 0xB5: Scan Next Track
	ConsumerBitPrevTrack  uint8 = 1 << 6 // Usage 0xB6: Scan Previous Track
)

var consumerKeyMap = []struct {
	usage uint8
	bit   uint8
}{
	{KeyMute, ConsumerBitMute},
	{KeyVolumeUp, ConsumerBitVolumeUp},
	{KeyVolumeDown, ConsumerBitVolumeDown},
	{KeyMediaPlayPause, ConsumerBitPlayPause},
	{KeyMediaStop, ConsumerBitStop},
	{KeyMediaNext, ConsumerBitNextTrack},
	{KeyMediaPrevious, ConsumerBitPrevTrack},
}

// ConsumerMask extracts the HID Consumer Control bitmask from the key bitmap.
func (kb *InputState) ConsumerMask() uint8 {
	var mask uint8
	for _, entry := range consumerKeyMap {
		if kb.KeyBitmap[entry.usage/8]&(1<<(entry.usage%8)) != 0 {
			mask |= entry.bit
		}
	}
	return mask
}

// BuildReport encodes an InputState into the 35-byte HID keyboard input report (Report ID 1).
// Media/volume keys that are routed through the Consumer Control collection (Report ID 2)
// are cleared from the Usage Page 0x07 bitmap to prevent duplicate or incorrect OS events.
//
// Report layout (35 bytes):
//
//	Byte 0: Report ID (0x01)
//	Byte 1: Modifiers (8 bits)
//	Byte 2: Reserved (0x00)
//	Bytes 3-34: Key bitmap (256 bits, 32 bytes)
func (kb *InputState) BuildReport() []byte {
	b := make([]byte, 35)
	b[0] = ReportIDKeyboard
	b[1] = kb.Modifiers
	b[2] = 0x00 // Reserved
	copy(b[3:35], kb.KeyBitmap[:])
	for _, entry := range consumerKeyMap {
		b[3+int(entry.usage/8)] &^= 1 << (entry.usage % 8)
	}
	return b
}

// BuildConsumerReport encodes the media/volume keys of InputState into the 2-byte
// HID Consumer Control input report (Report ID 2).
//
// Report layout (2 bytes):
//
//	Byte 0: Report ID (0x02)
//	Byte 1: Consumer Control button bitmask
func (kb *InputState) BuildConsumerReport() []byte {
	return []byte{ReportIDConsumer, kb.ConsumerMask()}
}

// MarshalBinary encodes InputState to variable-length wire format.
//
// Wire format:
//
//	Byte 0: Modifiers
//	Byte 1: Key count
//	Bytes 2+: Key codes (HID usage codes of pressed keys)
func (kb *InputState) MarshalBinary() ([]byte, error) {
	var keys []uint8
	for i := 0; i < 256; i++ {
		byteIdx := i / 8
		bitIdx := uint(i % 8)
		if kb.KeyBitmap[byteIdx]&(1<<bitIdx) != 0 {
			keys = append(keys, uint8(i))
		}
	}

	b := make([]byte, 2+len(keys))
	b[0] = kb.Modifiers
	b[1] = uint8(len(keys))
	copy(b[2:], keys)
	return b, nil
}

// UnmarshalBinary decodes variable-length wire format into InputState.
//
// Wire format:
//
//	Byte 0: Modifiers
//	Byte 1: Key count
//	Bytes 2+: Key codes (HID usage codes of pressed keys)
func (kb *InputState) UnmarshalBinary(data []byte) error {
	if len(data) < 2 {
		return io.ErrUnexpectedEOF
	}

	kb.Modifiers = data[0]
	keyCount := int(data[1])

	if len(data) < 2+keyCount {
		return io.ErrUnexpectedEOF
	}

	for i := range kb.KeyBitmap {
		kb.KeyBitmap[i] = 0
	}

	for i := 0; i < keyCount; i++ {
		keyCode := data[2+i]
		byteIdx := keyCode / 8
		bitIdx := uint(keyCode % 8)
		kb.KeyBitmap[byteIdx] |= 1 << bitIdx
	}

	return nil
}
