package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"time"
)

const interval = 5 * time.Second
const timeout = 2 * time.Second

func endpoint(s string) error {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return fmt.Errorf("expected host:port: %w", err)
	}
	if host == "" {
		return errors.New("host is required (use 0.0.0.0 explicitly for all IPv4 interfaces)")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	return nil
}

func options(args []string, output io.Writer) (string, string, error) {
	f := flag.NewFlagSet("NordControlHealth", flag.ContinueOnError)
	f.SetOutput(output)
	backend := f.String("backend", "127.0.0.1:25566", "Minecraft Java backend host:port")
	listen := f.String("listen", "", "required indicator bind host:port; external binding must be explicit")
	f.Usage = func() {
		fmt.Fprintln(output, "Usage: NordControlHealth-win-x64.exe --backend 127.0.0.1:25566 --listen 0.0.0.0:25568")
		f.PrintDefaults()
	}
	if err := f.Parse(args); err != nil {
		return "", "", err
	}
	if f.NArg() != 0 {
		return "", "", errors.New("unexpected positional arguments")
	}
	for name, value := range map[string]string{"backend": *backend, "listen": *listen} {
		if err := endpoint(value); err != nil {
			return "", "", fmt.Errorf("--%s: %w", name, err)
		}
	}
	return *backend, *listen, nil
}

func varint(n int) []byte {
	var out []byte
	for {
		b := byte(n & 127)
		n >>= 7
		if n != 0 {
			b |= 128
		}
		out = append(out, b)
		if n == 0 {
			return out
		}
	}
}
func readVarint(r io.Reader) (int, error) {
	n := 0
	for i := 0; i < 5; i++ {
		var b [1]byte
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 0, err
		}
		if i == 4 && b[0] > 7 {
			return 0, errors.New("invalid VarInt")
		}
		n |= int(b[0]&127) << (7 * i)
		if b[0]&128 == 0 {
			return n, nil
		}
	}
	return 0, errors.New("oversized VarInt")
}
func writePacket(w io.Writer, data []byte) error {
	packet := append(varint(len(data)), data...)
	_, err := io.Copy(w, bytes.NewReader(packet))
	return err
}

// probe applies one deadline to DNS, connect, writes and the complete status response.
func probe(parent context.Context, address string) error {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return err
	}
	defer c.Close()
	deadline, _ := ctx.Deadline()
	if err = c.SetDeadline(deadline); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	host, port, _ := net.SplitHostPort(address)
	p, _ := strconv.Atoi(port)
	handshake := append([]byte{0}, varint(767)...)
	handshake = append(handshake, varint(len(host))...)
	handshake = append(handshake, host...)
	handshake = binary.BigEndian.AppendUint16(handshake, uint16(p))
	handshake = append(handshake, 1)
	if err = writePacket(c, handshake); err != nil {
		return err
	}
	if err = writePacket(c, []byte{0}); err != nil {
		return err
	}
	size, err := readVarint(c)
	if err != nil {
		return err
	}
	if size < 3 || size > 1024*1024 {
		return errors.New("invalid status packet size")
	}
	data := make([]byte, size)
	if _, err = io.ReadFull(c, data); err != nil {
		return err
	}
	r := bytes.NewReader(data)
	id, err := readVarint(r)
	if err != nil || id != 0 {
		return errors.New("invalid status packet ID")
	}
	length, err := readVarint(r)
	if err != nil || length != r.Len() {
		return errors.New("invalid status JSON length")
	}
	raw := make([]byte, length)
	io.ReadFull(r, raw)
	var status struct {
		Version *struct {
			Name     *string `json:"name"`
			Protocol *int    `json:"protocol"`
		} `json:"version"`
		Players *struct {
			Max    *int `json:"max"`
			Online *int `json:"online"`
		} `json:"players"`
		Description json.RawMessage `json:"description"`
	}
	if err = json.Unmarshal(raw, &status); err != nil {
		return fmt.Errorf("invalid status JSON: %w", err)
	}
	if status.Version == nil || status.Version.Name == nil || status.Version.Protocol == nil || status.Players == nil || status.Players.Max == nil || status.Players.Online == nil || len(status.Description) == 0 || bytes.Equal(status.Description, []byte("null")) {
		return errors.New("missing Minecraft status fields")
	}
	return nil
}

type indicator struct {
	listener net.Listener
	done     chan error
}

func (s *indicator) open(address string) error {
	l, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("cannot open indicator %s (check whether the port is occupied): %w", address, err)
	}
	s.listener = l
	s.done = make(chan error, 1)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				s.done <- err
				return
			}
			c.Close()
		}
	}()
	return nil
}
func (s *indicator) close() {
	if s.listener != nil {
		s.listener.Close()
		s.listener = nil
		<-s.done
		s.done = nil
	}
}

func run(ctx context.Context, backend, listen string, logger *log.Logger) error {
	if err := checkIndicatorAddress(listen); err != nil {
		return err
	}
	s := &indicator{}
	defer s.close()
	logger.Print("indicator CLOSED; waiting for valid Minecraft status")
	failures := 0
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		err := probe(ctx, backend)
		if ctx.Err() != nil {
			return nil
		}
		if err == nil {
			failures = 0
			if s.listener == nil {
				if err = s.open(listen); err != nil {
					return err
				}
				logger.Print("indicator OPEN; backend healthy")
			}
		} else {
			failures++
			logger.Printf("backend check failed (%d consecutive): %v", failures, err)
			if failures >= 2 && s.listener != nil {
				s.close()
				logger.Print("indicator CLOSED; two consecutive backend failures")
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case err := <-s.done:
			s.listener.Close()
			s.listener = nil
			s.done = nil
			return fmt.Errorf("indicator accept failed: %w", err)
		case <-ticker.C:
		}
	}
}
func main() {
	backend, listen, err := options(os.Args[1:], os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err != nil {
		log.Print(err)
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err = run(ctx, backend, listen, log.Default()); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
