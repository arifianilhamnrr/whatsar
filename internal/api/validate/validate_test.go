package validate

import "testing"

func TestSessionID(t *testing.T) {
	if err := SessionID(""); err == nil {
		t.Fatal("expected error for empty")
	}
	if err := SessionID("not-uuid"); err == nil {
		t.Fatal("expected error for invalid uuid")
	}
	if err := SessionID("a19b1da6-465a-406b-bdf9-7ee15f56068f"); err != nil {
		t.Fatalf("valid uuid: %v", err)
	}
}

func TestRecipient(t *testing.T) {
	cases := []struct {
		in    string
		valid bool
	}{
		{"6281234567890", true},
		{"+6281234567890", true},
		{"120363123456789012@g.us", true},
		{"628123456789-1601234567@g.us", true},
		{"08xxx", false},
		{"", false},
	}
	for _, c := range cases {
		err := Recipient(c.in)
		if c.valid && err != nil {
			t.Errorf("%q: %v", c.in, err)
		}
		if !c.valid && err == nil {
			t.Errorf("%q: expected error", c.in)
		}
	}
}

func TestPairingPhone(t *testing.T) {
	for _, phone := range []string{"628123456789", "+628123456789"} {
		if err := PairingPhone(phone); err != nil {
			t.Errorf("%q: %v", phone, err)
		}
	}
	for _, phone := range []string{"08123456789", "62812 345", "123", ""} {
		if err := PairingPhone(phone); err == nil {
			t.Errorf("%q: expected error", phone)
		}
	}
}

func TestMessageTypeAndCoordinates(t *testing.T) {
	for _, tpe := range []string{"text", "image", "document", "video", "audio", "location", ""} {
		if _, err := MessageType(tpe); err != nil {
			t.Errorf("%q: %v", tpe, err)
		}
	}
	if _, err := MessageType("poll"); err == nil {
		t.Fatal("unsupported type should fail")
	}

	lat, lng := -6.2, 106.8
	if err := Coordinates(&lat, &lng); err != nil {
		t.Fatalf("valid coords failed: %v", err)
	}
	badLat := 95.0
	if err := Coordinates(&badLat, &lng); err == nil {
		t.Fatal("out-of-range latitude should fail")
	}
}

func TestFilenameAndWebhookEvents(t *testing.T) {
	if err := Filename("Invoice (Final) #1.pdf"); err != nil {
		t.Fatalf("friendly filename should pass: %v", err)
	}
	if err := Filename("../secret.txt"); err == nil {
		t.Fatal("traversal filename should fail")
	}
	if err := WebhookEvents([]string{"message.in", "message.status", "session.connected", "session.disconnected"}); err != nil {
		t.Fatalf("supported events should pass: %v", err)
	}
	if err := WebhookEvents([]string{"invalid.event"}); err == nil {
		t.Fatal("invalid event should fail")
	}
}

func TestHTTPURL(t *testing.T) {
	if err := HTTPURL("https://example.com/a.pdf"); err != nil {
		t.Fatal(err)
	}
	if err := HTTPURL("ftp://x.com"); err == nil {
		t.Fatal("ftp should fail")
	}
}

func TestPagination(t *testing.T) {
	l, o, err := Pagination(0, 0)
	if err != nil || l != DefaultListLimit || o != 0 {
		t.Fatalf("defaults: %d %d %v", l, o, err)
	}
	if _, _, err := Pagination(500, 0); err == nil {
		t.Fatal("limit too high")
	}
}
