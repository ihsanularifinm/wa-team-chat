package wahacompat

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"syscall"
)

// maxPortTries: berapa port berikutnya dicoba bila port awal terpakai.
const maxPortTries = 20

// ListenFrom membuka listener TCP mulai dari port, naik satu per satu bila
// port sudah dipakai program lain. Mengembalikan listener dan port terpakai.
func ListenFrom(host string, port int) (net.Listener, int, error) {
	var lastErr error
	for p := port; p < port+maxPortTries; p++ {
		ln, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(p)))
		if err == nil {
			return ln, p, nil
		}
		lastErr = err
		if !isAddrInUse(err) {
			return nil, 0, err
		}
	}
	return nil, 0, fmt.Errorf("port %d-%d terpakai semua: %w", port, port+maxPortTries-1, lastErr)
}

func isAddrInUse(err error) bool {
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	// Windows: WSAEADDRINUSE (10048) dan WSAEACCES (10013, port dipesan sistem).
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == 10048 || errno == 10013
	}
	return false
}
