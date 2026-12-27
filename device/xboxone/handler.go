package xboxone

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"

	"github.com/Alia5/VIIPER/device"
	"github.com/Alia5/VIIPER/internal/server/api"
	"github.com/Alia5/VIIPER/usb"
	"github.com/Alia5/VIIPER/viiperclient"
)

var TypeName = viiperclient.DeviceType[viiperclient.NoOptions]{
	Name: "xboxone",
}

var Elite2TypeName = viiperclient.DeviceType[viiperclient.NoOptions]{
	Name: "xboxelite2",
}

func init() {
	api.RegisterDevice(TypeName.Name, &handler{elite2: false})
	api.RegisterDevice(Elite2TypeName.Name, &handler{elite2: true})
}

type handler struct {
	elite2 bool
}

func (h *handler) CreateDevice(ctx context.Context, o *device.CreateOptions) (usb.Device, error) {
	if h.elite2 {
		return NewElite2(ctx, o)
	}
	return New(ctx, o)
}

func (h *handler) StreamHandler() api.StreamHandlerFunc {
	return func(conn net.Conn, devPtr *usb.Device, logger *slog.Logger) error {
		if devPtr == nil || *devPtr == nil {
			return fmt.Errorf("nil device")
		}
		xdev, ok := (*devPtr).(*XboxOne)
		if !ok {
			return fmt.Errorf("device is not xboxone")
		}

		enqueue, stopFeedback := api.StartFeedbackWriter(xdev.ctx, conn, logger)
		defer stopFeedback()
		clearOutputCallback := xdev.SetOutputCallback(func(feedback XOneRumbleState) {
			data, err := feedback.MarshalBinary()
			if err != nil {
				logger.Error("failed to marshal rumble", "error", err)
				return
			}
			enqueue(data)
		})
		defer clearOutputCallback()

		buf := make([]byte, InputWireSize)
		for {
			if _, err := io.ReadFull(conn, buf); err != nil {
				if err == io.EOF {
					logger.Info("client disconnected")
					return nil
				}
				return fmt.Errorf("read input state: %w", err)
			}

			var state InputState
			if err := state.UnmarshalBinary(buf); err != nil {
				return fmt.Errorf("unmarshal input state: %w", err)
			}
			xdev.UpdateInputState(state)
		}
	}
}

func (h *handler) UpdateMetaState(meta string, dev *usb.Device) error {
	return nil
}
