package whatsapp

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strings"

	"go.mau.fi/whatsmeow/proto/waCompanionReg"
	"go.mau.fi/whatsmeow/store"
)

// ApplyDeviceIdentity mengatur nama perangkat yang tampil di HP pada menu
// "Perangkat tertaut", mis. platform "CHROME" + os "Windows" tampil sebagai
// "Chrome (Windows)". Bawaan whatsmeow tampil sebagai "whatsmeow".
//
// osName "auto" (atau kosong) mendeteksi OS mesin yang menjalankan backend,
// mis. "Debian" di LXC/Docker Debian, "Ubuntu", "Windows". Server tidak
// memakai browser sungguhan, jadi platform tetap dipilih lewat konfigurasi.
//
// Hanya berlaku saat pairing (scan QR). Perangkat yang sudah tertaut tetap
// memakai nama lama sampai logout lalu scan ulang. Mengembalikan nama OS
// yang dipakai (untuk log).
func ApplyDeviceIdentity(osName, platform string) (string, error) {
	platform = strings.ToUpper(strings.TrimSpace(platform))
	v, ok := waCompanionReg.DeviceProps_PlatformType_value[platform]
	if !ok {
		return "", fmt.Errorf("WHATSAPP_DEVICE_PLATFORM tidak dikenal: %q (contoh: CHROME, FIREFOX, EDGE, SAFARI, DESKTOP)", platform)
	}
	osName = strings.TrimSpace(osName)
	if osName == "" || strings.EqualFold(osName, "auto") {
		osName = DetectOSName()
	}
	store.SetOSInfo(osName, [3]uint32{10, 0, 0})
	store.DeviceProps.PlatformType = waCompanionReg.DeviceProps_PlatformType(v).Enum()
	return osName, nil
}

// DetectOSName menebak nama OS yang ramah dibaca untuk mesin ini.
func DetectOSName() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "Mac OS"
	case "linux":
		if name := linuxDistroName("/etc/os-release"); name != "" {
			return name
		}
		return "Linux"
	}
	return runtime.GOOS
}

// linuxDistroName membaca NAME dari os-release dan memendekkannya:
// "Debian GNU/Linux" -> "Debian", "Ubuntu" -> "Ubuntu".
func linuxDistroName(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok || k != "NAME" {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		v = strings.TrimSuffix(v, " GNU/Linux")
		v = strings.TrimSuffix(v, " Linux")
		return strings.TrimSpace(v)
	}
	return ""
}
