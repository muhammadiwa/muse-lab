package application

import (
	"strings"
	"testing"
)

func TestClassifyRoomFile(t *testing.T) {
	png := append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, []byte("rest")...)
	jpg := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F'}
	gif := []byte("GIF89a\x01\x00\x01\x00")
	pdf := []byte("%PDF-1.7\nhello")
	txt := []byte("brief produk biasa")

	cases := []struct {
		name    string
		data    []byte
		mime    string
		ext     string
		wantErr bool
	}{
		{"png", png, "image/png", ".png", false},
		{"jpg", jpg, "image/jpeg", ".jpg", false},
		{"gif", gif, "image/gif", ".gif", false},
		{"pdf", pdf, "application/pdf", ".pdf", false},
		{"txt", txt, "text/plain", ".txt", false},
		{"empty", nil, "", "", true},
		{"exe mz header", []byte{0x4d, 0x5a, 0x90, 0x00, 0x03}, "", "", true},
		{"html page", []byte("<!DOCTYPE html><html><body>x</body></html>"), "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mime, ext, err := classifyRoomFile(tc.data)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("classify accepted %s as %q", tc.name, mime)
				}
				return
			}
			if err != nil {
				t.Fatalf("classify %s: %v", tc.name, err)
			}
			if mime != tc.mime || ext != tc.ext {
				t.Fatalf("classify %s = (%q, %q), want (%q, %q)", tc.name, mime, ext, tc.mime, tc.ext)
			}
		})
	}
}

func TestSanitizeRoomFileName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"../../etc/passwd", "passwd"},
		{"..\\..\\evil.txt", "evil.txt"},
		{"C:\\fakepath\\report.pdf", "report.pdf"},
		{"mixed/seps\\name.txt", "name.txt"},
		{"", "file"},
		{"   ", "file"},
		{".", "file"},
		{"..", "file"},
		{"\\", "file"},
		{"a\x00b\x1fc.txt", "abc.txt"},
		{"normal name.md", "normal name.md"},
	}
	for _, tc := range cases {
		if got := sanitizeRoomFileName(tc.in); got != tc.want {
			t.Errorf("sanitize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	long := strings.Repeat("é", 200)
	if got := sanitizeRoomFileName(long); len([]rune(got)) != 120 {
		t.Errorf("long name runes = %d, want 120", len([]rune(got)))
	}
}
