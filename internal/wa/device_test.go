package wa

import "testing"

func TestResolveDeviceProfile(t *testing.T) {
	profile, err := resolveDeviceProfile(DeviceProfile{Preset: "safari-mac", Version: "26.5"})
	if err != nil {
		t.Fatal(err)
	}
	if profile.displayName() != "Safari (Mac OS)" {
		t.Fatalf("unexpected display name: %s", profile.displayName())
	}
	if profile.versionString() != "26.5.0" {
		t.Fatalf("unexpected version: %s", profile.versionString())
	}

	if _, err := resolveDeviceProfile(DeviceProfile{Preset: "unknown"}); err == nil {
		t.Fatal("unknown preset should fail")
	}
	if _, err := resolveDeviceProfile(DeviceProfile{Preset: "chrome-linux", Version: "custom"}); err == nil {
		t.Fatal("invalid version should fail")
	}
}
