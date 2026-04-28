package whatsapp

import (
	"encoding/base64"
	"fmt"

	qrcode "github.com/skip2/go-qrcode"
)

// EncodeQRToDataURI mengubah string QR (yang diemit whatsmeow) menjadi
// data-URI PNG base64 yang siap di-embed di tag <img src="..."> oleh frontend.
func EncodeQRToDataURI(qrText string) (string, error) {
	if qrText == "" {
		return "", nil
	}
	png, err := qrcode.Encode(qrText, qrcode.Medium, 256)
	if err != nil {
		return "", fmt.Errorf("encode qr png: %w", err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), nil
}
