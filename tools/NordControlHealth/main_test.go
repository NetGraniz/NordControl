package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const validStatus = `{"version":{"name":"Test","protocol":767},"players":{"max":20,"online":0},"description":{"text":"Test server"}}`

func stub(t *testing.T, mode *atomic.Int32) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(3 * time.Second))
				switch mode.Load() {
				case 0:
					time.Sleep(2500 * time.Millisecond)
				case 1:
					for i := 0; i < 2; i++ {
						n, err := readVarint(c)
						if err != nil {
							return
						}
						if n > 4096 {
							return
						}
						if _, err = io.CopyN(io.Discard, c, int64(n)); err != nil {
							return
						}
					}
					body := append([]byte{0}, varint(len(validStatus))...)
					body = append(body, validStatus...)
					writePacket(c, body)
				case 2:
					writePacket(c, []byte{0, 2, '{', '}'})
				}
			}()
		}
	}()
	return l
}
func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := l.Addr().String()
	l.Close()
	return a
}
func reachable(address string) bool {
	c, err := net.DialTimeout("tcp", address, 200*time.Millisecond)
	if err != nil {
		return false
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(time.Second))
	var b [1]byte
	n, _ := c.Read(b[:])
	return n == 0
}
func await(t *testing.T, address string, want bool, limit time.Duration) {
	t.Helper()
	end := time.Now().Add(limit)
	for time.Now().Before(end) {
		if reachable(address) == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("indicator %s: want open=%v", address, want)
}

func TestOptions(t *testing.T) {
	for _, args := range [][]string{nil, {"--listen", ":25568"}, {"--listen", "127.0.0.1:0"}, {"--listen", "127.0.0.1:65536"}, {"--listen", "127.0.0.1:abc"}, {"--listen", "127.0.0.1:25568", "--backend", "bad"}, {"--listen", "127.0.0.1:25568", "extra"}} {
		if _, _, err := options(args, io.Discard); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
	b, l, err := options([]string{"--backend", "127.0.0.1:31234", "--listen", "127.0.0.1:31235"}, io.Discard)
	if err != nil || b != "127.0.0.1:31234" || l != "127.0.0.1:31235" {
		t.Fatal(b, l, err)
	}
	var out bytes.Buffer
	options([]string{"--help"}, &out)
	if !strings.Contains(out.String(), "--listen") {
		t.Fatal("missing help")
	}
}
func TestProbe(t *testing.T) {
	var mode atomic.Int32
	l := stub(t, &mode)
	for _, tc := range []struct {
		mode int32
		ok   bool
	}{{1, true}, {2, false}, {0, false}} {
		mode.Store(tc.mode)
		start := time.Now()
		err := probe(context.Background(), l.Addr().String())
		if (err == nil) != tc.ok {
			t.Fatalf("mode %d: %v", tc.mode, err)
		}
		if time.Since(start) > 2500*time.Millisecond {
			t.Fatal("timeout exceeded")
		}
	}
	if err := probe(context.Background(), freeAddress(t)); err == nil {
		t.Fatal("offline backend accepted")
	}
}
func TestMalformedVarint(t *testing.T) {
	for _, b := range [][]byte{{255, 255, 255, 255, 255}, {128}, {255, 255, 255, 255, 15}} {
		if _, err := readVarint(bytes.NewReader(b)); err == nil {
			t.Fatal("invalid VarInt accepted")
		}
	}
}
func TestOccupiedIndicator(t *testing.T) {
	var mode atomic.Int32
	mode.Store(1)
	backend := stub(t, &mode)
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	err = run(context.Background(), backend.Addr().String(), occupied.Addr().String(), log.New(io.Discard, "", 0))
	if err == nil || !strings.Contains(err.Error(), "occupied") {
		t.Fatal(err)
	}
}

// Set HEALTH_EXE to test the actual release executable, including exit codes.
func TestExecutableLifecycle(t *testing.T) {
	binary := os.Getenv("HEALTH_EXE")
	if binary == "" {
		t.Skip("set HEALTH_EXE to run executable integration tests")
	}
	var mode atomic.Int32
	backend := stub(t, &mode)
	address := freeAddress(t)
	cmd := exec.Command(binary, "--backend", backend.Addr().String(), "--listen", address)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	time.Sleep(2500 * time.Millisecond)
	if reachable(address) {
		t.Fatal("TCP-only backend opened indicator")
	}
	mode.Store(1)
	await(t, address, true, 8*time.Second)
	mode.Store(0)
	time.Sleep(5500 * time.Millisecond)
	if !reachable(address) {
		t.Fatal("closed before two failed checks")
	}
	await(t, address, false, 9*time.Second)
	mode.Store(1)
	await(t, address, true, 8*time.Second)
	// Stop the backend entirely; the indicator must close again.
	backend.Close()
	await(t, address, false, 12*time.Second)
	t.Log("TCP-only startup, valid status opening, first-failure tolerance, two-failure closure, recovery, offline closure; custom ports")
}
func TestExecutableErrors(t *testing.T) {
	binary := os.Getenv("HEALTH_EXE")
	if binary == "" {
		t.Skip("set HEALTH_EXE")
	}
	for _, args := range [][]string{nil, {"--listen", "invalid"}} {
		if err := exec.Command(binary, args...).Run(); err == nil {
			t.Fatalf("expected nonzero exit: %v", args)
		}
	}
	out, err := exec.Command(binary, "--help").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Usage:") {
		t.Fatal(string(out), err)
	}
	var mode atomic.Int32
	mode.Store(1)
	backend := stub(t, &mode)
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err = exec.CommandContext(ctx, binary, "--backend", backend.Addr().String(), "--listen", occupied.Addr().String()).CombinedOutput()
	if err == nil || ctx.Err() != nil || !strings.Contains(string(out), "occupied") {
		t.Fatal(fmt.Sprintf("%s: %v", out, err))
	}
	out, err = exec.CommandContext(ctx, binary, "--backend", freeAddress(t), "--listen", occupied.Addr().String()).CombinedOutput()
	if err == nil || ctx.Err() != nil || !strings.Contains(string(out), "occupied") {
		t.Fatalf("occupied indicator with offline backend: %s: %v", out, err)
	}
}

func TestExecutableOfflineStartup(t *testing.T) {
	binary := os.Getenv("HEALTH_EXE")
	if binary == "" {
		t.Skip("set HEALTH_EXE")
	}
	address := freeAddress(t)
	cmd := exec.Command(binary, "--backend", freeAddress(t), "--listen", address)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	time.Sleep(600 * time.Millisecond)
	if reachable(address) {
		t.Fatal("offline backend opened indicator on startup")
	}
}
