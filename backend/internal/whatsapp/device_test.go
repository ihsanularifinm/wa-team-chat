package whatsapp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxDistroName(t *testing.T) {
	cases := map[string]string{
		"PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nNAME=\"Debian GNU/Linux\"\nID=debian\n": "Debian",
		"NAME=\"Ubuntu\"\nVERSION=\"24.04\"\n":                                                 "Ubuntu",
		"NAME=\"Alpine Linux\"\n":                                                              "Alpine",
		"ID=unknown\n":                                                                         "",
	}
	dir := t.TempDir()
	for content, want := range cases {
		p := filepath.Join(dir, "os-release")
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := linuxDistroName(p); got != want {
			t.Errorf("linuxDistroName(%q) = %q, mau %q", content, got, want)
		}
	}
}

func TestApplyDeviceIdentityRejectsUnknownPlatform(t *testing.T) {
	if _, err := ApplyDeviceIdentity("auto", "NETSCAPE"); err == nil {
		t.Fatal("platform tidak dikenal harus ditolak")
	}
}
