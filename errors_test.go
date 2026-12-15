package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"syscall"
	"testing"
	"time"
)

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestHandleRequestError(t *testing.T) {
	req, _ := http.NewRequest("GET", "http://host.example:8080/", nil)
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	cases := []struct {
		name string
		err  error
		ctx  context.Context
		want int
	}{
		{"deadline", errors.New("x"), expired, 28},
		{"dns", &net.DNSError{Err: "no such host", Name: "host.example"}, context.Background(), 6},
		{"refused errno", fmt.Errorf("dial: %w", syscall.ECONNREFUSED), context.Background(), 7},
		{"refused windows text", errors.New("No connection could be made because the target machine actively refused it"), context.Background(), 7},
		{"net timeout", timeoutErr{}, context.Background(), 28},
		{"redirects", errors.New("maximum (3) redirects followed"), context.Background(), 47},
		{"tls", errors.New("remote error: tls: handshake failure"), context.Background(), 60},
		{"certificate", errors.New("x509: certificate signed by unknown authority"), context.Background(), 60},
		{"other", errors.New("boom"), context.Background(), 1},
	}
	for _, c := range cases {
		if got := HandleRequestError(c.err, req, c.ctx, Options{Silent: true}); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}
