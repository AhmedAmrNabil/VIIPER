package xboxone

// Button bitmasks for Xbox One controller (XInput compatible).
const (
	ButtonDPadUp    = 0x0001
	ButtonDPadDown  = 0x0002
	ButtonDPadLeft  = 0x0004
	ButtonDPadRight = 0x0008
	ButtonStart     = 0x0010 // Menu
	ButtonBack      = 0x0020 // View
	ButtonLThumb    = 0x0040 // Left stick click
	ButtonRThumb    = 0x0080 // Right stick click
	ButtonLShoulder = 0x0100 // Left bumper (LB)
	ButtonRShoulder = 0x0200 // Right bumper (RB)
	ButtonGuide     = 0x0400 // Xbox/Guide button (emitted via GIP 0x07)
	ButtonA         = 0x1000
	ButtonB         = 0x2000
	ButtonX         = 0x4000
	ButtonY         = 0x8000

	// Elite Series 2 rear paddles (upper 16 bits of InputState.Buttons).
	ButtonPaddle1 = 0x00010000 // P1: Right Upper (GIP paddle bit 0)
	ButtonPaddle2 = 0x00020000 // P2: Right Lower (GIP paddle bit 1)
	ButtonPaddle3 = 0x00040000 // P3: Left Upper  (GIP paddle bit 2)
	ButtonPaddle4 = 0x00080000 // P4: Left Lower  (GIP paddle bit 3)
)

// USB identity and endpoint constants for Xbox One S (Model 1708) and Elite Series 2.
const (
	DefaultVID     = 0x045E // Microsoft Corporation
	DefaultPID     = 0x02EA // Xbox One S Controller
	Elite2PID      = 0x0B00 // Xbox Elite Wireless Controller Series 2
	DefaultSerial  = "3032363030303030303030303031"
	Elite2Serial   = "3032363030303030303030303032"
	EndpointIn     = 0x81 // Interrupt IN (GIP host-bound)
	EndpointOut    = 0x02 // Interrupt OUT (GIP device-bound)
	InputWireSize  = 20
	RumbleWireSize = 4

	gipDeviceIDDefault uint64 = 0x0000FFFB56495001
	gipDeviceIDElite2  uint64 = 0x0000FFFB56495002
)

// Microsoft OS 1.0 descriptor parameters for Windows inbox xboxgip.sys binding.
const (
	microsoftOS10VendorCode   = 0x90
	microsoftOS10CompatibleID = "XGIP10"
)

// GIP command IDs (MS-GIPUSB).
const (
	gipCmdAck          uint8 = 0x01
	gipCmdAnnounce     uint8 = 0x02
	gipCmdStatus       uint8 = 0x03
	gipCmdIdentify     uint8 = 0x04
	gipCmdPower        uint8 = 0x05
	gipCmdAuthenticate uint8 = 0x06
	gipCmdVirtualKey   uint8 = 0x07
	gipCmdRumble       uint8 = 0x09
	gipCmdLED          uint8 = 0x0A
	gipCmdFirmware     uint8 = 0x0C
	gipCmdRawReport    uint8 = 0x0C
	gipCmdGuideColor   uint8 = 0x0E
	gipCmdExtended     uint8 = 0x1E
	gipCmdInput        uint8 = 0x20
	gipCmdEliteConfig  uint8 = 0x4D
)

// GIP header option flags.
const (
	gipOptAck        uint8 = 0x10
	gipOptInternal   uint8 = 0x20
	gipOptChunkStart uint8 = 0x40
	gipOptChunk      uint8 = 0x80
)

// GIP power states (payload[0] of command 0x05).
const (
	gipPowerOn      uint8 = 0x00
	gipPowerStandby uint8 = 0x01
	gipPowerOff     uint8 = 0x04
	gipPowerQuiesce uint8 = 0x05
	gipPowerReset   uint8 = 0x07
)

// GIP gamepad button bits inside the 16-bit button field of command 0x20.
const (
	gipBtnMenu    uint16 = 1 << 2
	gipBtnView    uint16 = 1 << 3
	gipBtnA       uint16 = 1 << 4
	gipBtnB       uint16 = 1 << 5
	gipBtnX       uint16 = 1 << 6
	gipBtnY       uint16 = 1 << 7
	gipBtnDPadU   uint16 = 1 << 8
	gipBtnDPadD   uint16 = 1 << 9
	gipBtnDPadL   uint16 = 1 << 10
	gipBtnDPadR   uint16 = 1 << 11
	gipBtnBumperL uint16 = 1 << 12
	gipBtnBumperR uint16 = 1 << 13
	gipBtnStickL  uint16 = 1 << 14
	gipBtnStickR  uint16 = 1 << 15
)

// GIP rumble motor enable bitmask (payload[1] of command 0x09).
const (
	gipMotorRight        uint8 = 1 << 0
	gipMotorLeft         uint8 = 1 << 1
	gipMotorRightTrigger uint8 = 1 << 2
	gipMotorLeftTrigger  uint8 = 1 << 3
)

// Virtual keycode reported for the Xbox Guide button (VK_LWIN).
const gipVirtualKeyGuide uint8 = 0x5B

// GIP LED modes (payload[1] of command 0x0A).
const (
	LEDModeOff         uint8 = 0x00
	LEDModeOn          uint8 = 0x01
	LEDModeBlinkFast   uint8 = 0x02
	LEDModeBlinkNormal uint8 = 0x03
	LEDModeBlinkSlow   uint8 = 0x04
	LEDModeFadeSlow    uint8 = 0x05
	LEDModeFadeFast    uint8 = 0x06
)

// GIP battery types (bits 2-3 of Status 0x03 payload[0]).
const (
	BatteryTypeWired     uint8 = 0x00 // Wired / USB powered (no battery)
	BatteryTypeStandard  uint8 = 0x01 // Standard disposable (Alkaline)
	BatteryTypeChargeKit uint8 = 0x02 // Rechargeable battery pack / Play & Charge kit
	BatteryTypeUnknown   uint8 = 0x03
)

// GIP battery levels (bits 0-1 of Status 0x03 payload[0]).
const (
	BatteryLevelEmpty  uint8 = 0x00
	BatteryLevelLow    uint8 = 0x01
	BatteryLevelMedium uint8 = 0x02
	BatteryLevelFull   uint8 = 0x03
)

// GIP Status 0x03 payload[0] flag bits.
const (
	gipStatusCharging  uint8 = 0x10
	gipStatusConnected uint8 = 0x80
)

const (
	gipHeaderSize             = 4
	gipInputPayloadSize       = 14
	gipInputReportSize        = gipHeaderSize + gipInputPayloadSize
	gipElite2InputPayloadSize = 47 // Elite Series 2 fw 5.17+ input payload (paddles @ [14], profile @ [20])
	gipElite2InputReportSize  = gipHeaderSize + gipElite2InputPayloadSize
	gipElite2PaddleOffset     = 14
	gipRumblePayloadSize      = 9
	gipRumblePacketSize       = gipHeaderSize + gipRumblePayloadSize
	gipLEDPayloadSize         = 3
	gipGuideColorPayloadSize  = 5
	gipMaxPacketSize          = 64
)
