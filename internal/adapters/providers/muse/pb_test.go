package muse

import "testing"

func TestPBCodecRoundTrip(t *testing.T) {
	encoded := (&pbWriter{}).
		uint(1, 42).
		string(2, "/chat/stream").
		bool(5, true).
		bytes(6, []byte{0x00, 0x01, 0xff}).
		finish()
	fields, err := pbDecode(encoded)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := pbUint(fields, 1, 0); got != 42 {
		t.Fatalf("field1 = %d, want 42", got)
	}
	if got := string(pbBytes(fields, 2)); got != "/chat/stream" {
		t.Fatalf("field2 = %q", got)
	}
	if got := pbUint(fields, 5, 0); got != 1 {
		t.Fatalf("field5 = %d, want 1", got)
	}
	if got := pbBytes(fields, 6); len(got) != 3 || got[2] != 0xff {
		t.Fatalf("field6 = %v", got)
	}
	if _, err := pbDecode([]byte{0x0a, 0x05, 0x01}); err == nil {
		t.Fatal("truncated bytes decoded without error")
	}
}

func TestResolveNoiseWSURL(t *testing.T) {
	cases := map[string]string{
		"https://us-east.metaaivm.com":          "wss://us-east.metaaivm.com/v1/noise",
		"gw2.metaaivm.com:8443":                 "wss://gw2.metaaivm.com:8443/v1/noise",
		"wss://hatch.metaaivm.com/v1/noise?x=1": "wss://hatch.metaaivm.com/v1/noise",
		"vm-123.internal":                       defaultNoiseWS,
		"10.0.0.5:8080":                         defaultNoiseWS,
		"":                                      defaultNoiseWS,
	}
	for in, want := range cases {
		if got := resolveNoiseWSURL(in); got != want {
			t.Errorf("resolveNoiseWSURL(%q) = %q, want %q", in, got, want)
		}
	}
}
