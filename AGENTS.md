# VIIPER — Agent Guide (`AGENTS.md`)

## 1. Project Overview

**VIIPER** (Virtual Input/IP Peripheral Emulation) is a Go virtual USB device server and embeddable C-shared library (`libVIIPER`) that exposes emulated USB HID and vendor-specific controllers over the **USB/IP** protocol (`usbip-win2` on Windows, `vhci-hcd` on Linux).

### Fork & Branch Topology
- **Fork (`origin`):** `git@github.com:AhmedAmrNabil/VIIPER.git`
- **Upstream (`upstream`):** `https://github.com/Alia5/VIIPER`
- **Active branch:** `feat/xboxone` (rebased onto `upstream/main`)
- **Primary downstream consumer:** `FlydigiTool` (`cross-platform` branch), which embeds `VIIPER` as a git submodule (`FlydigiTool/VIIPER`) and calls `libVIIPER` in-process via C# P/Invoke.

---

## 2. Repository Structure & Architecture

| Path | Responsibility |
|---|---|
| `usb/` | USB device/config/interface/endpoint descriptors, string encoding, Microsoft OS 1.0 (`0xEE` / `XGIP10`) descriptor responses. |
| `usbip/` | USB/IP wire protocol (`OP_REQ_DEVLIST`, `OP_REQ_IMPORT`, `CMD_SUBMIT`, `RET_SUBMIT`, `CMD_UNLINK`, `RET_UNLINK`). |
| `virtualbus/` | Virtual USB bus managing attached `usb.Device` instances and their lifecycle contexts. |
| `internal/server/usb/` | USB/IP TCP server, non-blocking URB stream loop, `NotifyReport(dev, ep)`, and batching writer (`WriteBatchFlushInterval`). |
| `internal/server/api/` | VIIPER management/stream API, `StartFeedbackWriter` (non-blocking s2c feedback), and OS-specific localhost auto-attach (`autoattach_windows.go` uses native `usbip-win2` IOCTLs; Linux uses `vhci-hcd`). |
| `internal/registry/devices.go` | Blank imports registering all device handlers (`xbox360`, `xboxone`, `dualshock4`, `dualsense`, `ns2pro`, `keyboard`, `mouse`). |
| `device/<name>/` | Per-device USB descriptors, report encoders/decoders, protocol state machines, and stream handlers. |
| `lib/viiper/` | C-shared library (`cgo`) exports for `libVIIPER.dll` / `libVIIPER.so`, plus `lib/viiper/postbuild/` which injects Go doc comments into `dist/libVIIPER/libVIIPER.h`. |
| `clients/` | Language bindings (`cpp`, `csharp`, `rust`, `typescript`) maintained directly (upstream removed `codegen`). *Note:* `xboxone`/`xboxelite2` are currently exported via `lib/viiper/xboxone.go` (C ABI) and not yet mirrored into `clients/*`. |
| `cmd/viiper/` & `tui/` | Standalone CLI/server binary and TUI. |

### Fork Additions Beyond Upstream
1. **`device/xboxone/` + `lib/viiper/xboxone.go`**: Native Microsoft GIP emulation for both **Xbox One S (`xboxone`, `045E:02EA`)** and **Xbox Elite Wireless Controller Series 2 (`xboxelite2`, `045E:0B00`)**.
2. **`device/keyboard/`**: Multi-collection HID descriptor adding a Consumer Control Top-Level Collection (Usage Page `0x0C`, Report ID `2`) for cross-platform media & volume keys (`Mute`, `VolumeUp`, `VolumeDown`, `MediaPlayPause`, `MediaStop`, `MediaNext`, `MediaPrevious`).
3. **`usb.QueuedReportDevice` (`usb/device.go` + `internal/server/usb/server.go`)**: Optional device interface (`HasPendingReport(ep uint32) bool`) allowing devices that multiplex reliable control/event packets with coalescable input snapshots on the same IN endpoint (`XboxOne`, `XboxElite2`, `Keyboard`) to bypass `server.go`'s lossy `ReportBuffer` ring eviction.

---

## 3. `device/xboxone/` — MS-GIPUSB Protocol Invariants (CRITICAL)

Both `"xboxone"` (`New`) and `"xboxelite2"` (`NewElite2`) live in `device/xboxone/` and share the GIP state machine while maintaining distinct USB/GIP identities. **Keep `XboxOne` (Series S) and `XboxElite2` behavior cleanly separated.**

### Device Matrix
| Device | Type Name | VID:PID | Firmware | GIP `0x20` Input Size | Extras |
|---|---|---|---|---|---|
| **Xbox One S** | `xboxone` | `0x045E:0x02EA` | `5.30.0.0` | 18 bytes (14B payload) | 4-motor WGI trigger rumble, `0x03` battery, `0x0A` Guide LED, works in Xbox Accessories via Windows remapping |
| **Xbox Elite Series 2** | `xboxelite2` | `0x045E:0x0B00` | `5.33.0.0` | 51 bytes (47B payload) | Everything above + `0x0E` Guide RGB color + 4 raw paddles (`payload[14]` = `pkt[18]`, profile slot `0` at `payload[20]` = `pkt[24]`) |

### Non-Negotiable Windows `xboxgip.sys` / `dc1-controller.sys` Rules
Verified live against Windows inbox `dc1-controller.sys` + `xboxgip.sys` -> `xinputhid.sys` and SDL3/Steam:

1. **USB & Microsoft OS 1.0 Descriptor (`descriptor.go`)**:
   - Device & Interface 0: Class `0xFF`, SubClass `0x47`, Protocol `0xD0`; Interrupt IN `0x81`, Interrupt OUT `0x02`, max packet size `64`.
   - Microsoft OS 1.0 string `0xEE` (vendor code `0x90`) returning CompatibleID `"XGIP10"` is mandatory so Windows binds `dc1-controller.sys` / `xboxgip.sys` natively.
2. **GIP `0x02` Hello Device Announce (`device.go`)**:
   - 8-byte `DeviceID` (bytes `[4:12]`, LE) **must** have MSB `0x0000FFFB` (`0x0000FFFBxxxxxxxx`) or `xboxgip.sys` silently ignores it.
   - Bytes `[26:32]` must declare RF Protocol `1.0`, Security Protocol `1.0`, and GIP Version `1.0`.
   - Firmware `Major`/`Minor` in `0x02` Hello **must** match `SupportsDeviceFirmwareVersions` in `0x04` Metadata. **Whenever you change `0x04` Metadata, bump the firmware minor version** so Windows invalidates its cached GIP metadata.
   - Do **not** flood `NotifyReport` with input states while `poweredOn == false`, or `0x02` announce delivery stalls.
3. **GIP `0x04` Device Metadata & Security Opt-Out (`descriptor.go`)**:
   - Chunked into `<= 58`-byte payloads with LEB128 total-length (first chunk, opts `0xE0`) / offset (subsequent chunks, opts `0xA0`) followed by a trailing zero-length terminator chunk (`len = 0`).
   - **Must** include the MS-GIPUSB Section 5.1 **Windows Security Opt-Out GUID** `{7A34CE77-7DE2-45C6-8CA4-0042C08BD94A}` in `SupportedInterfaces` so `0x06` Authenticate completes with a 2-byte `{0x01, 0x00}` response instead of hardware crypto challenges.
   - **Do not** include `guidDynamicLatencyInput` unless handling `0x0D` packets (Windows sends `0x0D` every 500 ms if advertised).
   - For `XboxElite2`, `MessageMetadata` must declare `0x20` with length `47` (matching `BuildElite2Report`), `0x09` len `9`, `0x0C` len `32`, `0x0E` len `5`, and `0x4D` len `64`.
4. **Control Queue Priority & `QueuedReportDevice` (`device.go`, `internal/server/usb/server.go`)**:
   - All GIP control/event packets (`0x01` ACK, `0x03` Status/Battery, `0x04` Metadata chunks, `0x06` Auth, `0x07` Guide Virtual Key `0x5B`, `0x0C` Firmware, `0x1E` Extended Serial) go into `ctrlQueue` and are drained **before** `0x20` input reports.
   - `XboxOne` implements `usb.QueuedReportDevice` (`HasPendingReport(ep)`): `server.go` skips eager `ReportBuffer` (default 16) pre-buffering on `NotifyReport` and immediately completes incoming IN URBs whenever `ctrlQueue` is non-empty, `!announced`, or `inputDirty` is set. Without this, 1000 Hz host input updates outpace Windows `xboxgip.sys`'s 4 ms (250 Hz) interrupt polling and evict edge-triggered `0x07` Guide down/up packets from `in.reports` (causing missed clicks or stuck-held Guide) while adding up to 16 frames of stale `0x20` lag.
   - Normal `0x20` updates are coalesced via `inputDirty` (idle duplicate `UpdateInputState` calls do not wake `NotifyReport`), and `guideDown` is guarded under `protoMu` (reset on `gipPowerReset`) to prevent press/release reordering.
   - **API design decision:** Keep `ButtonGuide` inside unified `InputState.Buttons` (`SetXboxOneDeviceState`) rather than splitting out a separate `SendXboxOneGuide(bool)` C export — GIP still multiplexes `0x07` and `0x20` on EP `0x81`, so `ctrlQueue` + `QueuedReportDevice` are required either way, and keeping edge-detection inside `device/xboxone` preserves parity across `libVIIPER` and TCP stream clients.
5. **Elite Series 2 Paddles (`inputstate.go`)**:
   - `InputState.Buttons` upper bits `ButtonPaddle1..4` (`0x00010000`–`0x00080000`) map to `pkt[18]` (`payload[14]`) bits `0x01`, `0x02`, `0x04`, `0x08`.
   - `pkt[24]` (`payload[20]`) and `pkt[19]` (`payload[15]`) stay `0x00` (profile slot `0` = unmapped default) so SDL3/Steam and Linux `xpad.c` expose raw paddle inputs rather than muting them.
6. **Per-Instance Identity Deduplication (`device.go`)**:
   - `allocateIdentity` / `releaseIdentity` assign unique `(deviceID, USB serial)` pairs for concurrent `XboxOne` (odd IDs starting `0x0000FFFB56495001`) and `XboxElite2` (even IDs starting `0x0000FFFB56495002`) instances, releasing the slot when `ctx.Done()` fires in `announceLoop()`. This prevents Windows PnP and `xboxgip.sys` collisions when multiple virtual controllers run simultaneously.
7. **Rumble, LED, Battery & Deferred `0x4D`**:
   - `0x09` Rumble: respects per-motor mask (`0x01`=R, `0x02`=L, `0x04`=RT, `0x08`=LT), clears masked motors when `duration == 0`, scales GIP `0..100` to `0..255`, and clears active rumble on `0x05` Standby/Off/Quiesce/Reset.
   - `0x0A` LED: delivers `(mode, brightness)` callback.
   - `0x0E` Guide Color (Elite 2): delivers `(white, red, green, blue)` callback.
   - `0x03` Battery: `SetBattery(XOneBatteryState)` updates status byte (`0x80 | charging<<4 | type<<2 | level`) and emits `0x03` immediately on change when powered on.
   - `0x4D` Elite 2 Config (Xbox Accessories): currently logged and ACKed if `gipOptAck` is set; full profile read/write responses are intentionally deferred.

---

## 4. `device/keyboard/` — Multi-Collection HID & Consumer Control Invariants

- **Why Consumer Control (`0x0C`) is required:** On Windows, `kbdhid.sys` leaves Usage Page `0x07` `0x7F`/`0x80`/`0x81` (`Mute`/`VolumeUp`/`VolumeDown`) unassigned and ignores the reserved `0xE8`–`0xFF` range (`MediaPlayPause`/`MediaStop`/`MediaNext`/`MediaPrevious`). On Linux, `hid-input` also mis-maps Page `0x07` `0xEC` to `KEY_EJECTCD` instead of `KEY_PREVIOUSSONG`.
- **Single-interface multi-TLC design (Report IDs `1` & `2`):**
  - The keyboard keeps a **single HID interface** (Interface 0, EP `0x81` IN / `0x01` OUT) with two Top-Level Collections:
    - **Report ID `1`** (`ReportIDKeyboard`): Usage Page `0x01`/`0x06` Keyboard — 35-byte input report (`[0x01, Modifiers, 0x00, KeyBitmap[32]]`) and 2-byte LED output report (`[0x01, leds]`).
    - **Report ID `2`** (`ReportIDConsumer`): Usage Page `0x0C`/`0x01` Consumer Control — 2-byte input report (`[0x02, bitmask]`) mapping bits 0–6 to Mute (`0xE2`), Volume Increment (`0xE9`), Volume Decrement (`0xEA`), Play/Pause (`0xCD`), Stop (`0xB7`), Scan Next Track (`0xB5`), and Scan Previous Track (`0xB6`), plus 1 padding bit.
  - **Why not a 2-interface USB composite device:** Windows caches `Service = HidUsb` per `VID/PID/Serial` (`USB\VID_2E8A&PID_0010\1337`); switching an existing single-interface device to 2 interfaces (`usbccgp`) without changing PID/Serial or uninstalling from Device Manager causes Windows to ignore Interface 1. With multi-TLC on Interface 0, `hidclass.sys` re-parses the HID report descriptor on every attach and cleanly enumerates both `HID Keyboard Device` (`COL01`) and `HID-compliant consumer control device` (`COL02`).
- **Transparent C ABI compatibility & masking:** `KeyboardDeviceState` (Modifiers + 32-byte `KeyBitmap`) is unchanged (`KB_KEY_MEDIA_*` macros added to `lib/viiper/keyboard.go`). `BuildConsumerReport()` extracts the 7 media/volume bits from `KeyBitmap`, and `BuildReport()` **masks those 7 bits out** of the Usage Page `0x07` bitmap so Linux does not emit duplicate or wrong keycodes.
- **Queueing & control transfers:** `Keyboard` implements `usb.QueuedReportDevice` (`pendingReports` FIFO, capped at 32) so rapid press/release transitions on Report IDs `1` and `2` are never evicted by `server.go`'s ring buffer, and implements `usb.ControlDevice` for EP0 `GET_REPORT`/`SET_REPORT` (LED output handling accepts both 2-byte `[0x01, leds]` and 1-byte `[leds]`).

---

## 5. Build, Test & `libVIIPER` Exports

### Running Tests
```powershell
# Fast targeted tests with race detector
go test -race -count=1 -v ./device/xboxone/... ./device/keyboard/... ./internal/server/usb/...

# Full suite (requires licenses.txt generated first via `just licenses`)
just test
```
> **Gotchas:**
> - Building `cmd/viiper` or running `go test ./...` requires `internal/install/bundle/licenses.txt` (`//go:embed`). Run `just licenses` first if it's missing.
> - On Windows, `device/ns2pro`'s `TestBuildReport05` can fail sporadically due to coarse Windows timer tick granularity (0 delta between consecutive monotonic timestamps); this is unrelated to `xboxone`/`keyboard` changes.

### Building `libVIIPER`
- **Via `just`** (handles version info, `gendef`, `postbuild`, and licenses):
  ```sh
  just build-libVIIPER Release
  ```
- **Direct Windows build (PowerShell 5.1, fast iteration):**
  ```powershell
  $env:CGO_ENABLED='1'
  go build -buildmode=c-shared -trimpath -o dist\libVIIPER\libVIIPER.dll ./lib/viiper
  gendef - dist\libVIIPER\libVIIPER.dll | Set-Content -Encoding ascii dist\libVIIPER\libVIIPER.def
  go run ./lib/viiper/postbuild
  ```
- **Direct Linux build:**
  ```sh
  CGO_ENABLED=1 go build -buildmode=c-shared -trimpath -o dist/libVIIPER/libVIIPER.so ./lib/viiper
  go run ./lib/viiper/postbuild
  ```

### `lib/viiper/xboxone.go` C ABI Exports
- `CreateXboxOne(server, outHandle, busID, autoAttach, vid, pid)`
- `CreateXboxElite2(server, outHandle, busID, autoAttach, vid, pid)`
- `SetXboxOneDeviceState(handle, state)` — `XboxOneDeviceState` (`Buttons` u32 with `XBOXONE_BUTTON_*` + `XBOXONE_BUTTON_PADDLE1..4`, `LT`/`RT` u8, `LX`/`LY`/`RX`/`RY` i16)
- `RemoveXboxOne(handle)`
- `SetXboxOneRumbleCallback(handle, cb)` — `(handle, left, right, leftTrigger, rightTrigger)`
- `SetXboxOneLEDCallback(handle, cb)` — `(handle, mode, brightness)`
- `SetXboxOneGuideColorCallback(handle, cb)` — `(handle, white, red, green, blue)`
- `SetXboxOneBattery(handle, batteryType, batteryLevel, charging)`

### Downstream Sync (`FlydigiTool`)
When `lib/viiper/*.go` or `device/*` changes:
1. Rebuild `dist/libVIIPER/libVIIPER.{dll,so,h,def}`.
2. Copy updated `libVIIPER.{dll,h}` into `../libVIIPER/` and update P/Invoke declarations in `../libVIIPER/libVIIPER.cs` if C signatures/constants changed.
3. Commit and push `VIIPER` (`feat/xboxone`) before updating the submodule pointer and `flake.lock` in `FlydigiTool`.

---

## 6. Conventions & Guardrails

- Always use `t.Context()` (not `context.Background()`) in `device/xboxone` unit tests so `announceLoop()` goroutines exit cleanly and release allocated GIP identities.
- Keep `HandleTransfer` strictly non-blocking; signal EP1 IN readiness via `usbserver.NotifyReport(x, EndpointIn)`.
- Run `go test -race ./device/xboxone/...` before committing any protocol or concurrency change.
- On Windows, note that `justfile` invokes `pwsh` in `generate-versioninfo` / `build-libVIIPER`; if only Windows PowerShell 5.1 is installed, use the direct `go build` commands above.
