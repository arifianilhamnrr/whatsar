package wa

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"google.golang.org/protobuf/proto"
)

type DeviceProfile struct {
	Preset  string `json:"preset"`
	Version string `json:"version"`
}

type deviceIdentity struct {
	preset     string
	platform   waCompanionReg.DeviceProps_PlatformType
	clientType whatsmeow.PairClientType
	browser    string
	os         string
	version    [3]uint32
}

var deviceVersionPattern = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,3}){0,2}$`)

func resolveDeviceProfile(profile DeviceProfile) (deviceIdentity, error) {
	preset := strings.ToLower(strings.TrimSpace(profile.Preset))
	if preset == "" {
		preset = "chrome-linux"
	}

	identity := deviceIdentity{version: [3]uint32{1, 0, 0}}
	identity.preset = preset
	switch preset {
	case "safari-mac":
		identity.platform = waCompanionReg.DeviceProps_SAFARI
		identity.clientType = whatsmeow.PairClientSafari
		identity.browser, identity.os = "Safari", "Mac OS"
	case "chrome-linux":
		identity.platform = waCompanionReg.DeviceProps_CHROME
		identity.clientType = whatsmeow.PairClientChrome
		identity.browser, identity.os = "Chrome", "Linux"
	case "chrome-windows":
		identity.platform = waCompanionReg.DeviceProps_CHROME
		identity.clientType = whatsmeow.PairClientChrome
		identity.browser, identity.os = "Chrome", "Windows"
	case "firefox-linux":
		identity.platform = waCompanionReg.DeviceProps_FIREFOX
		identity.clientType = whatsmeow.PairClientFirefox
		identity.browser, identity.os = "Firefox", "Linux"
	case "firefox-windows":
		identity.platform = waCompanionReg.DeviceProps_FIREFOX
		identity.clientType = whatsmeow.PairClientFirefox
		identity.browser, identity.os = "Firefox", "Windows"
	case "edge-windows":
		identity.platform = waCompanionReg.DeviceProps_EDGE
		identity.clientType = whatsmeow.PairClientEdge
		identity.browser, identity.os = "Edge", "Windows"
	default:
		return deviceIdentity{}, fmt.Errorf("preset device tidak didukung")
	}

	if profile.Version != "" {
		if !deviceVersionPattern.MatchString(profile.Version) {
			return deviceIdentity{}, fmt.Errorf("versi device harus angka, contoh 26.5 atau 6.8.0")
		}
		for i, part := range strings.Split(profile.Version, ".") {
			value, _ := strconv.ParseUint(part, 10, 32)
			identity.version[i] = uint32(value)
		}
	}
	return identity, nil
}

func configureClientDevice(client *whatsmeow.Client, identity deviceIdentity) {
	client.QRClientType = identity.clientType
	client.GetClientPayload = func() *waWa6.ClientPayload {
		payload := proto.Clone(client.Store.GetClientPayload()).(*waWa6.ClientPayload)
		payload.UserAgent.OsVersion = proto.String(identity.versionString())
		payload.UserAgent.OsBuildNumber = proto.String(identity.versionString())
		if payload.DevicePairingData != nil {
			props := &waCompanionReg.DeviceProps{}
			if err := proto.Unmarshal(payload.DevicePairingData.DeviceProps, props); err == nil {
				props.Os = proto.String(identity.os)
				props.Version = &waCompanionReg.DeviceProps_AppVersion{
					Primary:   proto.Uint32(identity.version[0]),
					Secondary: proto.Uint32(identity.version[1]),
					Tertiary:  proto.Uint32(identity.version[2]),
				}
				props.PlatformType = identity.platform.Enum()
				payload.DevicePairingData.DeviceProps, _ = proto.Marshal(props)
			}
		}
		return payload
	}
}

func (d deviceIdentity) versionString() string {
	return fmt.Sprintf("%d.%d.%d", d.version[0], d.version[1], d.version[2])
}

func (d deviceIdentity) displayName() string {
	return fmt.Sprintf("%s (%s)", d.browser, d.os)
}

func (d deviceIdentity) profile() DeviceProfile {
	return DeviceProfile{Preset: d.preset, Version: d.versionString()}
}
