package xboxone

import (
	"encoding/binary"

	"github.com/Alia5/VIIPER/usb"
)

// MakeDescriptor returns the USB descriptor set for a wired Xbox One S
// controller speaking Microsoft's Gaming Input Protocol (GIP).
func MakeDescriptor() usb.Descriptor {
	return makeGIPUSBDescriptor(DefaultVID, DefaultPID, DefaultSerial)
}

// MakeElite2Descriptor returns the USB descriptor set for a wired Xbox Elite
// Wireless Controller Series 2 (0x045E:0x0B00) speaking GIP.
func MakeElite2Descriptor() usb.Descriptor {
	return makeGIPUSBDescriptor(DefaultVID, Elite2PID, Elite2Serial)
}

func makeGIPUSBDescriptor(vid, pid uint16, serial string) usb.Descriptor {
	return usb.Descriptor{
		Device: usb.DeviceDescriptor{
			BcdUSB:             0x0200,
			BDeviceClass:       0xFF,
			BDeviceSubClass:    0x47,
			BDeviceProtocol:    0xD0,
			BMaxPacketSize0:    0x40,
			IDVendor:           vid,
			IDProduct:          pid,
			BcdDevice:          0x0301,
			IManufacturer:      0x01,
			IProduct:           0x02,
			ISerialNumber:      0x03,
			BNumConfigurations: 0x01,
			Speed:              2, // Full speed
		},
		Configuration: usb.ConfigurationDescriptor{
			BConfigurationValue: 0x01,
			IConfiguration:      0x00,
			BMAttributes:        0xA0, // Bus powered, remote wakeup
			BMaxPower:           0xFA, // 500 mA
		},
		MicrosoftOS10: &usb.MicrosoftOS10Descriptor{
			VendorCode:      microsoftOS10VendorCode,
			InterfaceNumber: 0x00,
			CompatibleID:    microsoftOS10CompatibleID,
		},
		Interfaces: []usb.InterfaceConfig{
			// Interface 0: Vendor-specific GIP primary interface (FF/47/D0)
			{
				Descriptor: usb.InterfaceDescriptor{
					BInterfaceNumber:   0x00,
					BAlternateSetting:  0x00,
					BNumEndpoints:      0x02,
					BInterfaceClass:    0xFF,
					BInterfaceSubClass: 0x47,
					BInterfaceProtocol: 0xD0,
					IInterface:         0x00,
				},
				Endpoints: []usb.EndpointDescriptor{
					{
						BEndpointAddress: EndpointIn,
						BMAttributes:     0x03, // Interrupt
						WMaxPacketSize:   gipMaxPacketSize,
						BInterval:        4,
					},
					{
						BEndpointAddress: EndpointOut,
						BMAttributes:     0x03, // Interrupt
						WMaxPacketSize:   gipMaxPacketSize,
						BInterval:        4,
					},
				},
			},
		},
		Strings: map[uint8]string{
			0: "\u0409", // LangID: en-US (0x0409)
			1: "Microsoft",
			2: "Controller",
			3: serial,
		},
	}
}

// gipGamepadMetadata is the compiled MS-GIPUSB 198-byte binary metadata blob
// for a standard wired Xbox One gamepad on Windows PC:
//   - MetadataHeader: MajorVersion=1, MinorVersion=0, TotalLength=198 (0x00C6)
//   - SupportsDeviceFirmwareVersions: [{Major: 5, Minor: 30}]
//   - SupportedInSystemCommands:  [1, 2, 3, 4, 6, 7]
//   - SupportedOutSystemCommands: [1, 4, 5, 6, 10]
//   - PreferredTypes: ["Windows.Xbox.Input.Gamepad"]
//   - SupportedInterfaces:
//     1. Windows.Xbox.Input.IController          {9776FF56-9BFD-4581-AD45-B645BBA526D6}
//     2. Microsoft.Xbox.Input.IGamepad           {082E402C-07DF-45E1-A5AB-A3127AF197B5}
//     3. Windows.Xbox.Input.INavigationController {B8F31FE7-7386-40E9-A9F8-2F21263ACFB7}
//     4. MS-GIPUSB Windows Security Opt-Out      {7A34CE77-7DE2-45C6-8CA4-0042C08BD94A}
//   - MessageMetadata: 0x20 (14-byte gamepad input), 0x09 (9-byte 4-motor rumble)
var gipGamepadMetadata = []byte{
	0x10, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xC6, 0x00, // 0x00
	0x87, 0x00, 0x16, 0x00, 0x1B, 0x00, 0x1C, 0x00, 0x23, 0x00, 0x29, 0x00, 0x46, 0x00, 0x00, 0x00, // 0x10
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x05, 0x00, 0x1E, 0x00, 0x00, 0x06, 0x01, 0x02, 0x03, // 0x20
	0x04, 0x06, 0x07, 0x05, 0x01, 0x04, 0x05, 0x06, 0x0A, 0x01, 0x1A, 0x00, 0x57, 0x69, 0x6E, 0x64, // 0x30
	0x6F, 0x77, 0x73, 0x2E, 0x58, 0x62, 0x6F, 0x78, 0x2E, 0x49, 0x6E, 0x70, 0x75, 0x74, 0x2E, 0x47, // 0x40
	0x61, 0x6D, 0x65, 0x70, 0x61, 0x64, 0x04, 0x56, 0xFF, 0x76, 0x97, 0xFD, 0x9B, 0x81, 0x45, 0xAD, // 0x50
	0x45, 0xB6, 0x45, 0xBB, 0xA5, 0x26, 0xD6, 0x2C, 0x40, 0x2E, 0x08, 0xDF, 0x07, 0xE1, 0x45, 0xA5, // 0x60
	0xAB, 0xA3, 0x12, 0x7A, 0xF1, 0x97, 0xB5, 0xE7, 0x1F, 0xF3, 0xB8, 0x86, 0x73, 0xE9, 0x40, 0xA9, // 0x70
	0xF8, 0x2F, 0x21, 0x26, 0x3A, 0xCF, 0xB7, 0x77, 0xCE, 0x34, 0x7A, 0xE2, 0x7D, 0xC6, 0x45, 0x8C, // 0x80
	0xA4, 0x00, 0x42, 0xC0, 0x8B, 0xD9, 0x4A, 0x02, 0x17, 0x00, 0x20, 0x0E, 0x00, 0x01, 0x00, 0x10, // 0x90
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x17, // 0xA0
	0x00, 0x09, 0x09, 0x00, 0x01, 0x00, 0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // 0xB0
	0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // 0xC0
}

// Standard MS-GIPUSB interface GUIDs (little-endian binary layout).
var (
	// Windows.Xbox.Input.IController {9776FF56-9BFD-4581-AD45-B645BBA526D6}
	guidIController = [16]byte{0x56, 0xFF, 0x76, 0x97, 0xFD, 0x9B, 0x81, 0x45, 0xAD, 0x45, 0xB6, 0x45, 0xBB, 0xA5, 0x26, 0xD6}
	// Microsoft.Xbox.Input.IGamepad {082E402C-07DF-45E1-A5AB-A3127AF197B5}
	guidIGamepad = [16]byte{0x2C, 0x40, 0x2E, 0x08, 0xDF, 0x07, 0xE1, 0x45, 0xA5, 0xAB, 0xA3, 0x12, 0x7A, 0xF1, 0x97, 0xB5}
	// Windows.Xbox.Input.INavigationController {B8F31FE7-7386-40E9-A9F8-2F21263ACFB7}
	guidINavigationController = [16]byte{0xE7, 0x1F, 0xF3, 0xB8, 0x86, 0x73, 0xE9, 0x40, 0xA9, 0xF8, 0x2F, 0x21, 0x26, 0x3A, 0xCF, 0xB7}
	// MS-GIPUSB Section 5.1 Windows Security Opt-Out {7A34CE77-7DE2-45C6-8CA4-0042C08BD94A}
	guidWindowsSecurityOptOut = [16]byte{0x77, 0xCE, 0x34, 0x7A, 0xE2, 0x7D, 0xC6, 0x45, 0x8C, 0xA4, 0x00, 0x42, 0xC0, 0x8B, 0xD9, 0x4A}
	// Elite Series 2 GUIDs observed in SDL_hidapi_gip.c
	// IEliteButtons {37D19FF7-B5C6-49D1-A75E-03B24BEF8C89}
	guidIEliteButtons = [16]byte{0xF7, 0x9F, 0xD1, 0x37, 0xC6, 0xB5, 0xD1, 0x49, 0xA7, 0x5E, 0x03, 0xB2, 0x4B, 0xEF, 0x8C, 0x89}
	// IControllerProfileModeState {F758DC66-022C-48B8-A4F6-457BA80E2A5B}
	guidIControllerProfileModeState = [16]byte{0x66, 0xDC, 0x58, 0xF7, 0x2C, 0x02, 0xB8, 0x48, 0xA4, 0xF6, 0x45, 0x7B, 0xA8, 0x0E, 0x2A, 0x5B}
	// Microsoft.Xbox.Input.IProgrammableGamepad {31C1034D-B5B7-4551-9813-8769D4A0E4F9}
	guidIProgrammableGamepad = [16]byte{0x4D, 0x03, 0xC1, 0x31, 0xB7, 0xB5, 0x51, 0x45, 0x98, 0x13, 0x87, 0x69, 0xD4, 0xA0, 0xE4, 0xF9}
	// IExtendedDeviceFlags {34AD9B1E-36AD-4FB5-8AC7-17234C9F546F}
	guidIExtendedDeviceFlags = [16]byte{0x1E, 0x9B, 0xAD, 0x34, 0xAD, 0x36, 0xB5, 0x4F, 0x8A, 0xC7, 0x17, 0x23, 0x4C, 0x9F, 0x54, 0x6F}
	// Elite 2 vendor GUID 1 {88E0B694-6BD9-4416-A560-E7FAFDFA528F}
	guidElite2Vendor1 = [16]byte{0x94, 0xB6, 0xE0, 0x88, 0xD9, 0x6B, 0x16, 0x44, 0xA5, 0x60, 0xE7, 0xFA, 0xFD, 0xFA, 0x52, 0x8F}
	// Elite 2 vendor GUID 2 {EA96C8C0-B216-448B-BE80-7E5DEB0698E2}
	guidElite2Vendor2 = [16]byte{0xC0, 0xC8, 0x96, 0xEA, 0x16, 0xB2, 0x8B, 0x44, 0xBE, 0x80, 0x7E, 0x5D, 0xEB, 0x06, 0x98, 0xE2}
	// DynamicLatencyInput {87F2E56B-C3BB-49B1-8265-FFFFF37799EE}
	guidDynamicLatencyInput = [16]byte{0x6B, 0xE5, 0xF2, 0x87, 0xBB, 0xC3, 0xB1, 0x49, 0x82, 0x65, 0xFF, 0xFF, 0xF3, 0x77, 0x99, 0xEE}
	// IConsoleFunctionMap_InputReport {ECDDD2FE-D387-4294-BD96-1A712E3DC77D}
	guidIConsoleFunctionMapInput = [16]byte{0xFE, 0xD2, 0xDD, 0xEC, 0x87, 0xD3, 0x94, 0x42, 0xBD, 0x96, 0x1A, 0x71, 0x2E, 0x3D, 0xC7, 0x7D}
)

type gipMessageMeta struct {
	msgType  uint8
	length   uint16
	dataType uint16
	flags    uint16
}

const (
	gipMsgFlagReliable        uint16 = 1 << 1
	gipMsgFlagDownstream      uint16 = 1 << 3
	gipMsgFlagUpstream        uint16 = 1 << 4
	gipMsgFlagDSRequestResp   uint16 = 1 << 5
	gipDataTypeCustom         uint16 = 1
)

// buildMSMetadata compiles an MS-GIPUSB 0x04 binary metadata blob with exact section offsets.
func buildMSMetadata(fwMajor, fwMinor uint16, inCmds, outCmds []byte, interfaces [][16]byte, messages []gipMessageMeta) []byte {
	const headerLen = 16
	const devMetaFixedLen = 22

	devMeta := make([]byte, devMetaFixedLen)

	// SupportsDeviceFirmwareVersions
	fwOff := len(devMeta)
	devMeta = append(devMeta, 0x01)
	devMeta = binary.LittleEndian.AppendUint16(devMeta, fwMajor)
	devMeta = binary.LittleEndian.AppendUint16(devMeta, fwMinor)

	// SupportedAudioFormats (empty)
	audioOff := len(devMeta)
	devMeta = append(devMeta, 0x00)

	// SupportedInSystemCommands
	inOff := len(devMeta)
	devMeta = append(devMeta, uint8(len(inCmds)))
	devMeta = append(devMeta, inCmds...)

	// SupportedOutSystemCommands
	outOff := len(devMeta)
	devMeta = append(devMeta, uint8(len(outCmds)))
	devMeta = append(devMeta, outCmds...)

	// PreferredTypes: ["Windows.Xbox.Input.Gamepad"]
	const prefType = "Windows.Xbox.Input.Gamepad"
	prefOff := len(devMeta)
	devMeta = append(devMeta, 0x01)
	devMeta = binary.LittleEndian.AppendUint16(devMeta, uint16(len(prefType)))
	devMeta = append(devMeta, prefType...)

	// SupportedInterfaces
	ifaceOff := len(devMeta)
	devMeta = append(devMeta, uint8(len(interfaces)))
	for _, g := range interfaces {
		devMeta = append(devMeta, g[:]...)
	}

	binary.LittleEndian.PutUint16(devMeta[0:2], uint16(len(devMeta)))
	binary.LittleEndian.PutUint16(devMeta[2:4], uint16(fwOff))
	binary.LittleEndian.PutUint16(devMeta[4:6], uint16(audioOff))
	binary.LittleEndian.PutUint16(devMeta[6:8], uint16(inOff))
	binary.LittleEndian.PutUint16(devMeta[8:10], uint16(outOff))
	binary.LittleEndian.PutUint16(devMeta[10:12], uint16(prefOff))
	binary.LittleEndian.PutUint16(devMeta[12:14], uint16(ifaceOff))
	// devMeta[14:22] = HIDDescriptor offset (0) + reserved zeros.

	// MessageMetadata array
	msgTail := make([]byte, 0, 1+len(messages)*23)
	msgTail = append(msgTail, uint8(len(messages)))
	for _, m := range messages {
		entry := make([]byte, 23)
		binary.LittleEndian.PutUint16(entry[0:2], 23)
		entry[2] = m.msgType
		binary.LittleEndian.PutUint16(entry[3:5], m.length)
		binary.LittleEndian.PutUint16(entry[5:7], m.dataType)
		binary.LittleEndian.PutUint16(entry[7:9], m.flags)
		msgTail = append(msgTail, entry...)
	}

	totalLen := headerLen + len(devMeta) + len(msgTail)
	out := make([]byte, headerLen, totalLen)
	binary.LittleEndian.PutUint16(out[0:2], headerLen)
	binary.LittleEndian.PutUint16(out[2:4], 1) // MajorVersion = 1
	binary.LittleEndian.PutUint16(out[14:16], uint16(totalLen))
	out = append(out, devMeta...)
	out = append(out, msgTail...)
	return out
}

// buildGIPDescriptor returns the compiled MS-GIPUSB 0x04 device metadata.
func buildGIPDescriptor(elite2 bool) []byte {
	if !elite2 {
		out := make([]byte, len(gipGamepadMetadata))
		copy(out, gipGamepadMetadata)
		return out
	}
	return buildMSMetadata(
		5, 33,
		[]byte{0x01, 0x02, 0x03, 0x04, 0x06, 0x07, 0x0C, 0x1E},
		[]byte{0x01, 0x04, 0x05, 0x06, 0x0A, 0x0C, 0x1E},
		[][16]byte{
			guidIController,
			guidIGamepad,
			guidINavigationController,
			guidIEliteButtons,
			guidIControllerProfileModeState,
			guidIProgrammableGamepad,
			guidIExtendedDeviceFlags,
			guidElite2Vendor1,
			guidElite2Vendor2,
			guidIConsoleFunctionMapInput,
			guidWindowsSecurityOptOut,
		},
		[]gipMessageMeta{
			{msgType: gipCmdInput, length: gipElite2InputPayloadSize, dataType: gipDataTypeCustom, flags: gipMsgFlagUpstream},
			{msgType: gipCmdRumble, length: 9, dataType: gipDataTypeCustom, flags: gipMsgFlagDownstream},
			{msgType: gipCmdRawReport, length: 32, dataType: gipDataTypeCustom, flags: gipMsgFlagUpstream},
			{msgType: gipCmdGuideColor, length: 5, dataType: gipDataTypeCustom, flags: gipMsgFlagDownstream},
			{msgType: gipCmdEliteConfig, length: 64, dataType: gipDataTypeCustom, flags: gipMsgFlagReliable | gipMsgFlagDownstream | gipMsgFlagUpstream | gipMsgFlagDSRequestResp},
		},
	)
}

// appendLEB128 encodes a non-negative integer as unsigned LEB128.
func appendLEB128(dst []byte, v int) []byte {
	for {
		b := uint8(v & 0x7F)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		dst = append(dst, b)
		if v == 0 {
			return dst
		}
	}
}
