package netguard

import (
	"net"
	"testing"
)

func TestValidateURL(t *testing.T) {
	cases := []struct {
		url          string
		allowPrivate bool
		wantErr      bool
	}{
		{"https://example.com/hook", false, false},
		{"http://127.0.0.1:8080/hook", false, true},
		{"http://localhost:8080/hook", false, true},
		{"http://192.168.1.10/hook", false, true},
		{"http://169.254.169.254/latest/meta-data/", false, true},
		{"http://127.0.0.1:8080/hook", true, false},
		{"http://192.168.1.10/hook", true, false},
		{"http://169.254.169.254/latest/meta-data/", true, true}, // metadata always blocked
		{"ftp://example.com/file", true, true},
	}
	for _, c := range cases {
		err := ValidateURL(c.url, c.allowPrivate)
		if (err != nil) != c.wantErr {
			t.Errorf("ValidateURL(%q, allowPrivate=%v) err=%v, wantErr=%v", c.url, c.allowPrivate, err, c.wantErr)
		}
	}
}

func TestCheckIP(t *testing.T) {
	if err := CheckIP(net.ParseIP("8.8.8.8"), false); err != nil {
		t.Fatalf("public IP should pass: %v", err)
	}
	if err := CheckIP(net.ParseIP("10.0.0.1"), false); err == nil {
		t.Fatal("private IP should be blocked when allowPrivate=false")
	}
	if err := CheckIP(net.ParseIP("10.0.0.1"), true); err != nil {
		t.Fatalf("private IP should pass when allowPrivate=true: %v", err)
	}
	if err := CheckIP(net.ParseIP("169.254.169.254"), true); err == nil {
		t.Fatal("cloud metadata IP must always be blocked")
	}
}
