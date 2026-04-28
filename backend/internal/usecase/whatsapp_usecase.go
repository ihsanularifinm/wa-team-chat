package usecase

import (
	"context"

	"github.com/zs/wa-team-chat/backend/internal/whatsapp"
)

// WhatsAppUseCase membungkus interaksi admin dengan whatsmeow Manager.
type WhatsAppUseCase struct {
	mgr *whatsapp.Manager
}

// NewWhatsAppUseCase membuat usecase baru.
func NewWhatsAppUseCase(mgr *whatsapp.Manager) *WhatsAppUseCase {
	return &WhatsAppUseCase{mgr: mgr}
}

// Connect memastikan client jalan. Idempotent.
func (u *WhatsAppUseCase) Connect(ctx context.Context) (whatsapp.Status, error) {
	if err := u.mgr.Connect(ctx); err != nil {
		return whatsapp.Status{}, err
	}
	return u.mgr.Status(), nil
}

// Status mengembalikan kondisi terkini.
func (u *WhatsAppUseCase) Status() whatsapp.Status {
	return u.mgr.Status()
}

// QR mengembalikan status + PNG data URI (siap dipakai <img src=...>).
// Bila state bukan "qr", PNG akan kosong.
func (u *WhatsAppUseCase) QR() (whatsapp.Status, string, error) {
	s := u.mgr.Status()
	if s.State != whatsapp.StateQR || s.QR == "" {
		return s, "", nil
	}
	png, err := whatsapp.EncodeQRToDataURI(s.QR)
	return s, png, err
}

// Logout men-clear session di server.
func (u *WhatsAppUseCase) Logout(ctx context.Context) error {
	return u.mgr.Logout(ctx)
}
