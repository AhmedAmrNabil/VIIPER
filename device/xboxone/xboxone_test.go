package xboxone_test

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	viiperTesting "github.com/Alia5/VIIPER/_testing"
	"github.com/Alia5/VIIPER/device/xboxone"
	"github.com/Alia5/VIIPER/internal/server/api"
	"github.com/Alia5/VIIPER/internal/server/api/handler"
	"github.com/Alia5/VIIPER/usb"
	"github.com/Alia5/VIIPER/usbip"
	"github.com/Alia5/VIIPER/viiperclient"
	"github.com/Alia5/VIIPER/virtualbus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	_ "github.com/Alia5/VIIPER/internal/registry" // Register devices
)

func TestDescriptorAndMicrosoftOS10(t *testing.T) {
	desc := xboxone.MakeDescriptor()

	assert.Equal(t, uint16(xboxone.DefaultVID), desc.Device.IDVendor)
	assert.Equal(t, uint16(xboxone.DefaultPID), desc.Device.IDProduct)
	assert.Equal(t, uint8(0xFF), desc.Device.BDeviceClass)
	assert.Equal(t, uint8(0x47), desc.Device.BDeviceSubClass)
	assert.Equal(t, uint8(0xD0), desc.Device.BDeviceProtocol)
	assert.Equal(t, uint8(0x40), desc.Device.BMaxPacketSize0)

	require.Len(t, desc.Interfaces, 1)
	iface := desc.Interfaces[0]
	assert.Equal(t, uint8(0xFF), iface.Descriptor.BInterfaceClass)
	assert.Equal(t, uint8(0x47), iface.Descriptor.BInterfaceSubClass)
	assert.Equal(t, uint8(0xD0), iface.Descriptor.BInterfaceProtocol)
	require.Len(t, iface.Endpoints, 2)
	assert.Equal(t, uint8(xboxone.EndpointIn), iface.Endpoints[0].BEndpointAddress)
	assert.Equal(t, uint8(xboxone.EndpointOut), iface.Endpoints[1].BEndpointAddress)

	require.NotNil(t, desc.MicrosoftOS10)
	assert.Equal(t, uint8(0x90), desc.MicrosoftOS10.VendorCode)
	assert.Equal(t, uint8(0x00), desc.MicrosoftOS10.InterfaceNumber)
	assert.Equal(t, "XGIP10", desc.MicrosoftOS10.CompatibleID)

	compat, ok := desc.MicrosoftOS10.ControlResponse(0, 0x0004)
	require.True(t, ok)
	require.Len(t, compat, 40)
	assert.Equal(t, uint32(40), binary.LittleEndian.Uint32(compat[0:4]))
	assert.Equal(t, uint16(0x0100), binary.LittleEndian.Uint16(compat[4:6]))
	assert.Equal(t, uint16(0x0004), binary.LittleEndian.Uint16(compat[6:8]))
	assert.Equal(t, byte(0x01), compat[8])
	assert.Equal(t, byte(0x00), compat[16])
	assert.Equal(t, []byte("XGIP10\x00\x00"), compat[18:26])
}

func TestBuildReport(t *testing.T) {
	cases := []struct {
		name           string
		input          xboxone.InputState
		seq            uint8
		expectedReport []byte
	}{
		{
			name:  "neutral",
			input: xboxone.InputState{},
			seq:   1,
			expectedReport: []byte{
				0x20, 0x00, 0x01, 0x0E,
				0x00, 0x00, // buttons
				0x00, 0x00, // LT
				0x00, 0x00, // RT
				0x00, 0x00, // LX
				0x00, 0x00, // LY
				0x00, 0x00, // RX
				0x00, 0x00, // RY
			},
		},
		{
			name: "face and menu/view buttons",
			input: xboxone.InputState{
				Buttons: xboxone.ButtonStart | xboxone.ButtonBack | xboxone.ButtonA | xboxone.ButtonB | xboxone.ButtonX | xboxone.ButtonY,
			},
			seq: 2,
			expectedReport: []byte{
				0x20, 0x00, 0x02, 0x0E,
				0xFC, 0x00, // bits 2..7
				0x00, 0x00,
				0x00, 0x00,
				0x00, 0x00,
				0x00, 0x00,
				0x00, 0x00,
				0x00, 0x00,
			},
		},
		{
			name: "dpad bumpers and sticks",
			input: xboxone.InputState{
				Buttons: xboxone.ButtonDPadUp | xboxone.ButtonDPadDown | xboxone.ButtonDPadLeft | xboxone.ButtonDPadRight |
					xboxone.ButtonLShoulder | xboxone.ButtonRShoulder | xboxone.ButtonLThumb | xboxone.ButtonRThumb,
			},
			seq: 3,
			expectedReport: []byte{
				0x20, 0x00, 0x03, 0x0E,
				0x00, 0xFF, // bits 8..15
				0x00, 0x00,
				0x00, 0x00,
				0x00, 0x00,
				0x00, 0x00,
				0x00, 0x00,
				0x00, 0x00,
			},
		},
		{
			name: "triggers and signed axes",
			input: xboxone.InputState{
				LT: 255,    // -> 1023 (0x03FF)
				RT: 128,    // -> 513  (0x0201)
				LX: -32768, // 0x8000
				LY: 32767,  // 0x7FFF
				RX: 1234,   // 0x04D2
				RY: -4321,  // 0xEF1F
			},
			seq: 42,
			expectedReport: []byte{
				0x20, 0x00, 0x2A, 0x0E,
				0x00, 0x00,
				0xFF, 0x03, // LT = 1023
				0x01, 0x02, // RT = 513
				0x00, 0x80, // LX = -32768
				0xFF, 0x7F, // LY = 32767
				0xD2, 0x04, // RX = 1234
				0x1F, 0xEF, // RY = -4321
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expectedReport, tc.input.BuildReport(tc.seq))
		})
	}
}

func TestBinaryMarshaling(t *testing.T) {
	in := xboxone.InputState{
		Buttons: xboxone.ButtonA | xboxone.ButtonGuide | xboxone.ButtonDPadLeft,
		LT:      200,
		RT:      100,
		LX:      -12345,
		LY:      23456,
		RX:      -32768,
		RY:      32767,
	}
	raw, err := in.MarshalBinary()
	require.NoError(t, err)
	require.Len(t, raw, xboxone.InputWireSize)

	var decoded xboxone.InputState
	require.NoError(t, decoded.UnmarshalBinary(raw))
	assert.Equal(t, in, decoded)

	rumble := xboxone.XOneRumbleState{
		LeftMotor:    0x80,
		RightMotor:   0xFF,
		LeftTrigger:  0x40,
		RightTrigger: 0xC0,
	}
	rRaw, err := rumble.MarshalBinary()
	require.NoError(t, err)
	require.Len(t, rRaw, xboxone.RumbleWireSize)

	var rDecoded xboxone.XOneRumbleState
	require.NoError(t, rDecoded.UnmarshalBinary(rRaw))
	assert.Equal(t, rumble, rDecoded)
}

func TestGIPHandshakeAndGuideButton(t *testing.T) {
	dev, err := xboxone.New(t.Context(), nil)
	require.NoError(t, err)

	// 1. Initial IN transfer returns GIP 0x02 Hello Device (Announce)
	announce := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, announce, 32)
	assert.Equal(t, byte(0x02), announce[0])
	assert.Equal(t, byte(0x20), announce[1])
	assert.Equal(t, byte(1), announce[2])
	assert.Equal(t, byte(0x1C), announce[3])
	// DeviceID MSB must be 0x0000FFFB per MS-GIPUSB
	assert.Equal(t, uint32(0x0000FFFB), binary.LittleEndian.Uint32(announce[8:12]))
	assert.Equal(t, uint16(xboxone.DefaultVID), binary.LittleEndian.Uint16(announce[12:14]))
	assert.Equal(t, uint16(xboxone.DefaultPID), binary.LittleEndian.Uint16(announce[14:16]))
	// Firmware Major=5, Minor=30; RF/Security/GIP protocol versions = 1.0
	assert.Equal(t, uint16(5), binary.LittleEndian.Uint16(announce[16:18]))
	assert.Equal(t, uint16(30), binary.LittleEndian.Uint16(announce[18:20]))
	assert.Equal(t, []byte{0x01, 0x00, 0x01, 0x00, 0x01, 0x00}, announce[26:32])

	// 2. Host requests GIP 0x04 Identify (198-byte MS-GIPUSB metadata = 4 chunks + terminator)
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{0x04, 0x20, 0x01, 0x00})
	var chunks [][]byte
	for {
		pkt := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
		require.NotEmpty(t, pkt)
		assert.Equal(t, byte(0x04), pkt[0])
		chunks = append(chunks, pkt)
		if pkt[3] == 0x00 {
			break
		}
		require.Less(t, len(chunks), 10, "expected terminator chunk")
	}
	require.Len(t, chunks, 5) // 4 data chunks (58+58+58+24 = 198B) + 1 zero-length terminator
	assert.Equal(t, byte(0xE0), chunks[0][1]) // internal | chunkStart | chunk
	assert.Equal(t, byte(0xA0), chunks[1][1]) // internal | chunk
	assert.Equal(t, byte(0xA0), chunks[2][1])
	assert.Equal(t, byte(0xA0), chunks[3][1])
	assert.Equal(t, byte(0x00), chunks[4][3]) // zero-length terminator chunk

	// 3. Host sends GIP 0x05 Power On with ACK requested (0x30 = internal | ack)
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{0x05, 0x30, 0x02, 0x01, 0x00})
	ack := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, ack, 13)
	assert.Equal(t, byte(0x01), ack[0]) // GIP_CMD_ACK
	assert.Equal(t, byte(0x20), ack[1])
	assert.Equal(t, byte(0x02), ack[2]) // mirrors seq
	assert.Equal(t, byte(0x05), ack[5]) // innerCmd = Power

	// Power On also enqueues a GIP 0x03 Status packet (connected, wired)
	status := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, status, 8)
	assert.Equal(t, byte(0x03), status[0])
	assert.Equal(t, byte(0x20), status[1])
	assert.Equal(t, byte(0x80), status[4])

	// Host sends GIP 0x06 Security Opt-Out confirmation
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{0x06, 0x20, 0x01, 0x02, 0x01, 0x00})
	sec := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	assert.Equal(t, []byte{0x06, 0x20, 0x01, 0x02, 0x01, 0x00}, sec)

	// 4. Device now streams GIP 0x20 Input Reports
	dev.UpdateInputState(xboxone.InputState{Buttons: xboxone.ButtonA})
	report := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, report, 18)
	assert.Equal(t, byte(0x20), report[0])
	assert.Equal(t, uint16(1<<4), binary.LittleEndian.Uint16(report[4:6]))

	// 5. Pressing Guide button emits GIP 0x07 Virtual Key (pressed = 1, key = 0x5B)
	dev.UpdateInputState(xboxone.InputState{Buttons: xboxone.ButtonGuide})
	guideDown := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, guideDown, 6)
	assert.Equal(t, byte(0x07), guideDown[0])
	assert.Equal(t, byte(0x02), guideDown[3])
	assert.Equal(t, byte(0x01), guideDown[4])
	assert.Equal(t, byte(0x5B), guideDown[5])

	// Releasing Guide button emits GIP 0x07 Virtual Key (pressed = 0, key = 0x5B)
	dev.UpdateInputState(xboxone.InputState{})
	guideUp := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, guideUp, 6)
	assert.Equal(t, byte(0x07), guideUp[0])
	assert.Equal(t, byte(0x00), guideUp[4])
	assert.Equal(t, byte(0x5B), guideUp[5])
}

func TestGIPRumbleDecoding(t *testing.T) {
	dev, err := xboxone.New(t.Context(), nil)
	require.NoError(t, err)

	var got xboxone.XOneRumbleState
	called := 0
	clearCb := dev.SetRumbleCallback(func(r xboxone.XOneRumbleState) {
		got = r
		called++
	})
	defer clearCb()

	// All 4 motors at varying GIP intensities (0-100):
	// motors=0x0F, LT=100(255), RT=50(128), L=25(64), R=100(255), duration=0xFF
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{
		0x09, 0x00, 0x01, 0x09,
		0x00, 0x0F, 100, 50, 25, 100, 0xFF, 0x00, 0x00,
	})
	require.Equal(t, 1, called)
	assert.Equal(t, xboxone.XOneRumbleState{
		LeftMotor:    64,
		RightMotor:   255,
		LeftTrigger:  255,
		RightTrigger: 128,
	}, got)

	// Partial update: triggers only (mask=0x0C), grip motors should remain intact
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{
		0x09, 0x00, 0x02, 0x09,
		0x00, 0x0C, 0, 100, 0, 0, 0xFF, 0x00, 0x00,
	})
	require.Equal(t, 2, called)
	assert.Equal(t, xboxone.XOneRumbleState{
		LeftMotor:    64,
		RightMotor:   255,
		LeftTrigger:  0,
		RightTrigger: 255,
	}, got)

	// Stop all motors via duration=0 with mask=0x0F
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{
		0x09, 0x00, 0x03, 0x09,
		0x00, 0x0F, 100, 100, 100, 100, 0x00, 0x00, 0x00,
	})
	require.Equal(t, 3, called)
	assert.Equal(t, xboxone.XOneRumbleState{}, got)

	// Quiesce (0x05 payload 0x05) clears active rumble
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{
		0x09, 0x00, 0x04, 0x09,
		0x00, 0x0F, 100, 100, 100, 100, 0xFF, 0x00, 0x00,
	})
	require.Equal(t, 4, called)
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{0x05, 0x20, 0x05, 0x01, 0x05})
	require.Equal(t, 5, called)
	assert.Equal(t, xboxone.XOneRumbleState{}, got)
}

func TestGIPLEDDecoding(t *testing.T) {
	dev, err := xboxone.New(t.Context(), nil)
	require.NoError(t, err)

	var got xboxone.XOneLEDState
	called := 0
	dev.SetLEDCallback(func(led xboxone.XOneLEDState) {
		got = led
		called++
	})
	defer dev.SetLEDCallback(nil)

	// Solid white at default 20 nits (0x14)
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{
		0x0A, 0x20, 0x01, 0x03, 0x00, xboxone.LEDModeOn, 20,
	})
	require.Equal(t, 1, called)
	assert.Equal(t, xboxone.XOneLEDState{Mode: xboxone.LEDModeOn, Brightness: 20}, got)

	// Blink normal at 35 nits
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{
		0x0A, 0x20, 0x02, 0x03, 0x00, xboxone.LEDModeBlinkNormal, 35,
	})
	require.Equal(t, 2, called)
	assert.Equal(t, xboxone.XOneLEDState{Mode: xboxone.LEDModeBlinkNormal, Brightness: 35}, got)
}

func TestStreamInputAndTriggerRumble(t *testing.T) {
	s := viiperTesting.NewTestServer(t)
	defer s.UsbServer.Close() //nolint:errcheck
	defer s.ApiServer.Close() //nolint:errcheck

	r := s.ApiServer.Router()
	r.Register("bus/{id}/add", handler.BusDeviceAdd(s.UsbServer, s.ApiServer))
	r.RegisterStream("bus/{busId}/{deviceid}", api.DeviceStreamHandler(s.UsbServer))

	require.NoError(t, s.ApiServer.Start())

	b, err := virtualbus.NewWithBusID(1)
	require.NoError(t, err)
	defer b.Close() //nolint:errcheck
	require.NoError(t, s.UsbServer.AddBus(b))

	client := viiperclient.New(s.ApiServer.Addr())
	stream, _, err := client.AddDeviceAndConnect(context.Background(), b.BusID(), xboxone.TypeName, nil)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck

	usbipClient := viiperTesting.NewUsbIpClient(t, s.UsbServer.Addr())
	devs, err := usbipClient.ListDevices()
	require.NoError(t, err)
	require.Len(t, devs, 1)
	imp, err := usbipClient.AttachDevice(devs[0].BusID)
	require.NoError(t, err)
	defer imp.Conn.Close() //nolint:errcheck

	// Verify Microsoft OS 1.0 String 0xEE and XGIP10 Compatible ID over USB/IP EP0
	msOSString, err := controlIn(imp.Conn, [8]byte{0x80, 0x06, 0xEE, 0x03, 0x00, 0x00, 0x12, 0x00})
	require.NoError(t, err)
	assert.Equal(t, []byte{
		0x12, 0x03,
		'M', 0x00, 'S', 0x00, 'F', 0x00, 'T', 0x00,
		'1', 0x00, '0', 0x00, '0', 0x00, 0x90, 0x00,
	}, msOSString)

	compatID, err := controlIn(imp.Conn, [8]byte{0xC0, 0x90, 0x00, 0x00, 0x04, 0x00, 0x28, 0x00})
	require.NoError(t, err)
	require.Len(t, compatID, 40)
	assert.Equal(t, []byte("XGIP10\x00\x00"), compatID[18:26])

	productString, err := controlIn(imp.Conn, [8]byte{0x80, 0x06, 0x02, 0x03, 0x00, 0x00, 0x40, 0x00})
	require.NoError(t, err)
	assert.Equal(t, usb.EncodeStringDescriptor("Controller"), productString)

	// Read GIP 0x02 Announce, then send GIP 0x05 Power On on EP 2 OUT
	announce, err := usbipClient.ReadInputReport(imp.Conn)
	require.NoError(t, err)
	require.Len(t, announce, 32)
	assert.Equal(t, byte(0x02), announce[0])

	require.NoError(t, usbipClient.Submit(imp.Conn, usbip.DirOut, 2, []byte{0x05, 0x20, 0x01, 0x01, 0x00}, nil))

	// Write input state over VIIPER stream and verify GIP 0x20 report over USB/IP
	state := xboxone.InputState{
		Buttons: xboxone.ButtonA | xboxone.ButtonRShoulder | xboxone.ButtonDPadUp,
		LT:      255,
		RT:      0,
		LX:      1234,
		LY:      -4321,
		RX:      32767,
		RY:      -32768,
	}
	require.NoError(t, stream.WriteBinary(&state))

	expected := state.BuildReport(0)
	got := pollInputIgnoringSeq(t, usbipClient, imp.Conn, expected, 750*time.Millisecond)
	require.Len(t, got, 18)
	got[2] = 0
	assert.Equal(t, expected, got)

	// Submit GIP 0x09 4-motor rumble on EP 2 OUT and verify 4-byte XOneRumbleState on stream
	rumblePkt := []byte{
		0x09, 0x00, 0x02, 0x09,
		0x00, 0x0F, 100, 50, 50, 100, 0xFF, 0x00, 0x00,
	}
	require.NoError(t, usbipClient.Submit(imp.Conn, usbip.DirOut, 2, rumblePkt, nil))

	var rBuf [xboxone.RumbleWireSize]byte
	_ = stream.SetReadDeadline(time.Now().Add(750 * time.Millisecond))
	_, err = io.ReadFull(stream, rBuf[:])
	require.NoError(t, err)

	var gotRumble xboxone.XOneRumbleState
	require.NoError(t, gotRumble.UnmarshalBinary(rBuf[:]))
	assert.Equal(t, xboxone.XOneRumbleState{
		LeftMotor:    128,
		RightMotor:   255,
		LeftTrigger:  255,
		RightTrigger: 128,
	}, gotRumble)
}

func controlIn(conn net.Conn, setup [8]byte) ([]byte, error) {
	cmd := usbip.CmdSubmit{
		Basic:             usbip.HeaderBasic{Command: usbip.CmdSubmitCode, Seqnum: 0xC001, Devid: 0, Dir: usbip.DirIn, Ep: 0},
		TransferBufferLen: uint32(binary.LittleEndian.Uint16(setup[6:8])),
		Setup:             setup,
	}
	_ = conn.SetDeadline(time.Now().Add(750 * time.Millisecond))
	defer conn.SetDeadline(time.Time{}) //nolint:errcheck
	if err := cmd.Write(conn); err != nil {
		return nil, err
	}

	var retHdr [48]byte
	if err := usbip.ReadExactly(conn, retHdr[:]); err != nil {
		return nil, err
	}
	if gotCmd := binary.BigEndian.Uint32(retHdr[0:4]); gotCmd != usbip.RetSubmitCode {
		return nil, fmt.Errorf("unexpected ret cmd %x", gotCmd)
	}
	if status := int32(binary.BigEndian.Uint32(retHdr[20:24])); status != 0 {
		return nil, fmt.Errorf("ret status %d", status)
	}
	actual := binary.BigEndian.Uint32(retHdr[24:28])
	data := make([]byte, int(actual))
	if actual > 0 {
		if err := usbip.ReadExactly(conn, data); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func pollInputIgnoringSeq(t *testing.T, client *viiperTesting.TestUsbIpClient, conn net.Conn, want []byte, timeout time.Duration) []byte {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for {
		got, err := client.ReadInputReport(conn)
		require.NoError(t, err)
		if len(got) == len(want) {
			g := append([]byte(nil), got...)
			w := append([]byte(nil), want...)
			g[2] = 0
			w[2] = 0
			if assert.ObjectsAreEqual(w, g) {
				return got
			}
		}
		if time.Now().After(deadline) {
			return got
		}
		time.Sleep(1 * time.Millisecond)
	}
}

func TestGuideButtonNotDroppedUnderHighRateInput(t *testing.T) {
	s := viiperTesting.NewTestServer(t)
	defer s.UsbServer.Close() //nolint:errcheck
	defer s.ApiServer.Close() //nolint:errcheck

	r := s.ApiServer.Router()
	r.Register("bus/{id}/add", handler.BusDeviceAdd(s.UsbServer, s.ApiServer))
	r.RegisterStream("bus/{busId}/{deviceid}", api.DeviceStreamHandler(s.UsbServer))

	require.NoError(t, s.ApiServer.Start())

	b, err := virtualbus.NewWithBusID(1)
	require.NoError(t, err)
	defer b.Close() //nolint:errcheck
	require.NoError(t, s.UsbServer.AddBus(b))

	client := viiperclient.New(s.ApiServer.Addr())
	stream, _, err := client.AddDeviceAndConnect(context.Background(), b.BusID(), xboxone.TypeName, nil)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck

	usbipClient := viiperTesting.NewUsbIpClient(t, s.UsbServer.Addr())
	devs, err := usbipClient.ListDevices()
	require.NoError(t, err)
	require.Len(t, devs, 1)
	imp, err := usbipClient.AttachDevice(devs[0].BusID)
	require.NoError(t, err)
	defer imp.Conn.Close() //nolint:errcheck

	// Complete GIP Announce -> Power On
	announce, err := usbipClient.ReadInputReport(imp.Conn)
	require.NoError(t, err)
	require.Equal(t, byte(0x02), announce[0])
	require.NoError(t, usbipClient.Submit(imp.Conn, usbip.DirOut, 2, []byte{0x05, 0x20, 0x01, 0x01, 0x00}, nil))
	status, err := usbipClient.ReadInputReport(imp.Conn)
	require.NoError(t, err)
	require.Equal(t, byte(0x03), status[0])

	// Burst 100 changing input reports (simulating 1000Hz stick updates, far larger than
	// ReportBuffer=16) with 5 Guide press/release cycles interleaved BEFORE the host reads EP1 IN.
	const clicks = 5
	for i := range clicks {
		for j := range 10 {
			st := xboxone.InputState{LX: int16(i*100 + j)}
			require.NoError(t, stream.WriteBinary(&st))
		}
		down := xboxone.InputState{Buttons: xboxone.ButtonGuide, LX: int16(i*100 + 10)}
		require.NoError(t, stream.WriteBinary(&down))
		for j := range 10 {
			st := xboxone.InputState{Buttons: xboxone.ButtonGuide, LX: int16(i*100 + 11 + j)}
			require.NoError(t, stream.WriteBinary(&st))
		}
		up := xboxone.InputState{LX: int16(i*100 + 21)}
		require.NoError(t, stream.WriteBinary(&up))
	}
	// Trailing burst of 40 more stick updates that previously evicted Guide packets from ReportBuffer.
	for j := range 40 {
		st := xboxone.InputState{LX: int16(1000 + j)}
		require.NoError(t, stream.WriteBinary(&st))
	}

	// Give the API stream handler a moment to apply all writes.
	time.Sleep(50 * time.Millisecond)

	// Drain packets and verify all 5 Guide DOWN/UP pairs arrive in exact alternating order.
	var guideEvents []byte
	deadline := time.Now().Add(1 * time.Second)
	for len(guideEvents) < clicks*2 && time.Now().Before(deadline) {
		pkt, err := usbipClient.ReadInputReport(imp.Conn)
		require.NoError(t, err)
		if len(pkt) == 6 && pkt[0] == 0x07 && pkt[5] == 0x5B {
			guideEvents = append(guideEvents, pkt[4])
		}
	}

	expected := []byte{1, 0, 1, 0, 1, 0, 1, 0, 1, 0}
	assert.Equal(t, expected, guideEvents, "every Guide press and release must be delivered without eviction")
}

func TestBatteryStatusPacket(t *testing.T) {
	dev, err := xboxone.New(t.Context(), nil)
	require.NoError(t, err)

	// Read initial 0x02 Announce to mark device announced.
	announce := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, announce, 32)
	require.Equal(t, byte(0x02), announce[0])

	// Setting battery before Power On updates the initial 0x03 Status packet.
	dev.SetBattery(xboxone.XOneBatteryState{
		Type:     xboxone.BatteryTypeChargeKit,
		Level:    xboxone.BatteryLevelMedium,
		Charging: false,
	})
	// Power On
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{0x05, 0x20, 0x01, 0x01, 0x00})
	status := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, status, 8)
	assert.Equal(t, byte(0x03), status[0])
	assert.Equal(t, byte(0x20), status[1])
	assert.Equal(t, byte(0x04), status[3])
	// 0x80 (connected) | (2 << 2) (ChargeKit) | 2 (Medium) = 0x8A
	assert.Equal(t, byte(0x8A), status[4])

	// Duplicate battery state does not enqueue redundant 0x03 packets.
	dev.SetBattery(xboxone.XOneBatteryState{
		Type:     xboxone.BatteryTypeChargeKit,
		Level:    xboxone.BatteryLevelMedium,
		Charging: false,
	})
	assert.False(t, dev.HasPendingReport(1))

	// Transitioning to charging immediately enqueues a new 0x03 Status packet.
	dev.SetBattery(xboxone.XOneBatteryState{
		Type:     xboxone.BatteryTypeChargeKit,
		Level:    xboxone.BatteryLevelFull,
		Charging: true,
	})
	assert.True(t, dev.HasPendingReport(1))
	status2 := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, status2, 8)
	assert.Equal(t, byte(0x03), status2[0])
	// 0x80 (connected) | 0x10 (charging) | (2 << 2) (ChargeKit) | 3 (Full) = 0x9B
	assert.Equal(t, byte(0x9B), status2[4])
}

func TestElite2DescriptorAndHandshake(t *testing.T) {
	dev, err := xboxone.NewElite2(t.Context(), nil)
	require.NoError(t, err)

	desc := dev.GetDescriptor()
	assert.Equal(t, uint16(xboxone.DefaultVID), desc.Device.IDVendor)
	assert.Equal(t, uint16(xboxone.Elite2PID), desc.Device.IDProduct)
	assert.Equal(t, xboxone.Elite2Serial, desc.Strings[3])

	announce := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, announce, 32)
	assert.Equal(t, byte(0x02), announce[0])
	assert.Equal(t, uint16(xboxone.Elite2PID), binary.LittleEndian.Uint16(announce[14:16]))
	assert.Equal(t, uint16(5), binary.LittleEndian.Uint16(announce[16:18]))
	assert.Equal(t, uint16(33), binary.LittleEndian.Uint16(announce[18:20]))

	// Request 0x04 metadata and verify chunking terminates cleanly
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{0x04, 0x20, 0x01, 0x00})
	var chunks [][]byte
	for {
		pkt := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
		require.NotEmpty(t, pkt)
		assert.Equal(t, byte(0x04), pkt[0])
		chunks = append(chunks, pkt)
		if pkt[3] == 0x00 {
			break
		}
		require.Less(t, len(chunks), 20)
	}
	require.GreaterOrEqual(t, len(chunks), 6)
	assert.Equal(t, byte(0xE0), chunks[0][1])
	assert.Equal(t, byte(0x00), chunks[len(chunks)-1][3])

	// GIP 0x0E Guide RGB color command invokes callback with (white, r, g, b)
	var gotColor xboxone.XOneGuideColorState
	colorCalled := 0
	dev.SetGuideColorCallback(func(c xboxone.XOneGuideColorState) {
		gotColor = c
		colorCalled++
	})
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{0x0E, 0x00, 0x00, 0x05, 0x00, 0x10, 0x00, 0xFF, 0x80})
	require.Equal(t, 1, colorCalled)
	assert.Equal(t, xboxone.XOneGuideColorState{White: 0x10, Red: 0x00, Green: 0xFF, Blue: 0x80}, gotColor)

	// Power On and verify 51-byte Elite 2 GIP 0x20 report encodes paddles at payload[14] (byte 18) with profile 0 at payload[20] (byte 24)
	dev.HandleTransfer(context.Background(), 2, usbip.DirOut, []byte{0x05, 0x20, 0x02, 0x01, 0x00})
	status := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Equal(t, byte(0x03), status[0])

	dev.UpdateInputState(xboxone.InputState{
		Buttons: xboxone.ButtonA | xboxone.ButtonPaddle1 | xboxone.ButtonPaddle3 | xboxone.ButtonPaddle4,
	})
	rep := dev.HandleTransfer(context.Background(), 1, usbip.DirIn, nil)
	require.Len(t, rep, 51)
	assert.Equal(t, byte(0x20), rep[0])
	assert.Equal(t, byte(47), rep[3])
	assert.Equal(t, uint16(1<<4), binary.LittleEndian.Uint16(rep[4:6])) // ButtonA
	assert.Equal(t, byte(0x01|0x04|0x08), rep[18])                      // P1 | P3 | P4
	assert.Equal(t, byte(0x00), rep[24])                                // profile slot 0
}

func TestDeduplicatesSerialAndDeviceID(t *testing.T) {
	ctx1, cancel1 := context.WithCancel(t.Context())
	defer cancel1()
	dev1, err := xboxone.NewElite2(ctx1, nil)
	require.NoError(t, err)

	ctx2, cancel2 := context.WithCancel(t.Context())
	defer cancel2()
	dev2, err := xboxone.NewElite2(ctx2, nil)
	require.NoError(t, err)

	serial1 := dev1.GetDescriptor().Strings[3]
	serial2 := dev2.GetDescriptor().Strings[3]
	assert.Equal(t, xboxone.Elite2Serial, serial1)
	assert.NotEqual(t, serial1, serial2)

	ann1 := dev1.HandleTransfer(t.Context(), 1, usbip.DirIn, nil)
	ann2 := dev2.HandleTransfer(t.Context(), 1, usbip.DirIn, nil)
	require.Len(t, ann1, 32)
	require.Len(t, ann2, 32)
	id1 := binary.LittleEndian.Uint64(ann1[4:12])
	id2 := binary.LittleEndian.Uint64(ann2[4:12])
	assert.NotEqual(t, id1, id2)

	// Canceling dev1 releases its slot so a new Elite 2 reuses the primary identity.
	cancel1()
	require.Eventually(t, func() bool {
		ctx3, cancel3 := context.WithCancel(t.Context())
		defer cancel3()
		dev3, err := xboxone.NewElite2(ctx3, nil)
		if err != nil {
			return false
		}
		return dev3.GetDescriptor().Strings[3] == xboxone.Elite2Serial
	}, time.Second, 10*time.Millisecond)
}
