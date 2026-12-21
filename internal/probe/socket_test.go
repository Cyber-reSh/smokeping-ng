package probe

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func socketOpts(port int, x SocketExchange) Options {
	x.Port = port
	if x.Protocol == "" {
		x.Protocol = SocketTCP
	}
	if x.MaxReadBytes == 0 {
		x.MaxReadBytes = 64 << 10
	}
	return Options{Count: 2, Timeout: time.Second, Socket: &x}
}

// echoServer answers every line with PONG after delay; banner is sent first when set.
func echoServer(t *testing.T, banner string, delay time.Duration) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				if banner != "" {
					_, _ = c.Write([]byte(banner))
				}
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					time.Sleep(delay)
					if strings.HasPrefix(line, "PING") {
						_, _ = c.Write([]byte("+PONG\r\n"))
					} else {
						_, _ = c.Write([]byte("-ERR unknown\r\n"))
					}
				}
			}(c)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestSocketTextNotation(t *testing.T) {
	got, err := ParseSocketText(`PING\r\n\x00\x7f\\ \t`)
	if err != nil || string(got) != "PING\r\n\x00\x7f\\ \t" {
		t.Fatalf("got %q, %v", got, err)
	}
	for _, bad := range []string{`abc\`, `\x1`, `\xZZ`, `\q`} {
		if _, err := ParseSocketText(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestSocketConnectionOnly(t *testing.T) {
	port := echoServer(t, "", 0)
	res, err := NewSocket().Run(context.Background(), "127.0.0.1", socketOpts(port, SocketExchange{}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("%+v, %v", res, err)
	}
	if _, ok := res.Stages[StageWork]; ok {
		t.Error("a connection only has no work stage")
	}
}

func TestSocketWaitsForTheBanner(t *testing.T) {
	port := echoServer(t, "220 hello\r\n", 0)
	res, err := NewSocket().Run(context.Background(), "127.0.0.1", socketOpts(port, SocketExchange{Expect: "220"}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("%+v, %v", res, err)
	}
	if _, ok := res.Stages[StageGreeting]; !ok {
		t.Errorf("a banner is the greeting stage, got %v", res.Stages)
	}
	res, _ = NewSocket().Run(context.Background(), "127.0.0.1", socketOpts(port, SocketExchange{Expect: "SSH-2.0"}))
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "does not contain the expected text") || !strings.Contains(res.Note, "220 hello") {
		t.Errorf("a banner without the text is lost and shows its start, got %+v", res)
	}
}

func TestSocketSendsAndMeasuresTheAnswer(t *testing.T) {
	port := echoServer(t, "", 50*time.Millisecond)
	res, err := NewSocket().Run(context.Background(), "127.0.0.1", socketOpts(port, SocketExchange{Send: `PING\r\n`, Expect: "+PONG"}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("%+v, %v", res, err)
	}
	if res.Stages[StageWork] < 40*time.Millisecond {
		t.Errorf("the work stage must carry the wait for the answer, got %v", res.Stages)
	}
	res, _ = NewSocket().Run(context.Background(), "127.0.0.1", socketOpts(port, SocketExchange{Send: `NOPE\r\n`, Expect: "+PONG"}))
	if len(res.RTTs) != 0 || !strings.Contains(res.Note, "-ERR unknown") {
		t.Errorf("a wrong answer is lost and shown, got %+v", res)
	}
}

func TestSocketNoAnswerIsLost(t *testing.T) {
	port := echoServer(t, "", 0)
	o := socketOpts(port, SocketExchange{Send: "no newline", Expect: "x"})
	o.Count, o.Timeout = 1, 300*time.Millisecond
	res, err := NewSocket().Run(context.Background(), "127.0.0.1", o)
	if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "No answer within") {
		t.Fatalf("%+v, %v", res, err)
	}
}

func TestSocketUDP(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if string(buf[:n]) == "ping" {
				_, _ = pc.WriteTo([]byte("pong"), addr)
			}
		}
	}()
	port := pc.LocalAddr().(*net.UDPAddr).Port
	res, err := NewSocket().Run(context.Background(), "127.0.0.1", socketOpts(port, SocketExchange{Protocol: SocketUDP, Send: "ping", Expect: "pong"}))
	if err != nil || len(res.RTTs) != 2 {
		t.Fatalf("udp: %+v, %v", res, err)
	}
	o := socketOpts(port, SocketExchange{Protocol: SocketUDP, Send: "other", Expect: "pong"})
	o.Count, o.Timeout = 1, 300*time.Millisecond
	if res, _ := NewSocket().Run(context.Background(), "127.0.0.1", o); len(res.RTTs) != 0 || res.Note == "" {
		t.Errorf("an unanswered datagram is lost with a note, got %+v", res)
	}
	if _, err := NewSocket().Run(context.Background(), "127.0.0.1", socketOpts(port, SocketExchange{Protocol: SocketUDP})); err == nil {
		t.Error("a UDP check without a text to send must be refused")
	}
}

func TestSocketSetupIsChecked(t *testing.T) {
	for name, o := range map[string]Options{
		"nothing":  {Count: 1, Timeout: time.Second},
		"port":     {Count: 1, Timeout: time.Second, Socket: &SocketExchange{Protocol: "tcp", MaxReadBytes: 1}},
		"protocol": {Count: 1, Timeout: time.Second, Socket: &SocketExchange{Protocol: "sctp", Port: 1, MaxReadBytes: 1}},
		"escape":   {Count: 1, Timeout: time.Second, Socket: &SocketExchange{Protocol: "tcp", Port: 1, Send: `\q`, MaxReadBytes: 1}},
		"long":     {Count: 1, Timeout: time.Second, Socket: &SocketExchange{Protocol: "tcp", Port: 1, Send: strings.Repeat("a", MaxSocketSend+1), MaxReadBytes: 1}},
		"read":     {Count: 1, Timeout: time.Second, Socket: &SocketExchange{Protocol: "tcp", Port: 1}},
	} {
		if _, err := NewSocket().Run(context.Background(), "127.0.0.1", o); err == nil {
			t.Errorf("%s: the check must not run", name)
		}
	}
}

func TestSocketReadsAtMostTheLimit(t *testing.T) {
	port := echoServer(t, strings.Repeat("a", 5000), 0)
	o := socketOpts(port, SocketExchange{Expect: "b", MaxReadBytes: 1024})
	o.Count, o.Timeout = 1, 500*time.Millisecond
	res, _ := NewSocket().Run(context.Background(), "127.0.0.1", o)
	if len(res.RTTs) != 0 || res.Note == "" {
		t.Errorf("the text beyond the limit must not be found, got %+v", res)
	}
}

func TestTheNewChecksStayInsideTheAllowedNetworks(t *testing.T) {
	guard, err := NetworkGuard([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	port := echoServer(t, "hello\r\n", 0)
	for name, run := range map[string]func() (Result, error){
		"socket": func() (Result, error) {
			o := socketOpts(port, SocketExchange{})
			o.Guard = guard
			return NewSocket().Run(context.Background(), "127.0.0.1", o)
		},
		"tls": func() (Result, error) {
			o := tlsOpts(port, TLSHandshake{})
			o.Guard = guard
			return NewTLS().Run(context.Background(), "127.0.0.1", o)
		},
		"ssh": func() (Result, error) {
			o := sshOpts(port, MailLogin{Depth: DepthReady})
			o.Guard = guard
			return NewSSH().Run(context.Background(), "127.0.0.1", o)
		},
		"sftp": func() (Result, error) {
			o := sshOpts(port, MailLogin{Depth: DepthReady})
			o.Guard = guard
			return NewSFTP().Run(context.Background(), "127.0.0.1", o)
		},
	} {
		res, err := run()
		if err != nil || len(res.RTTs) != 0 || !strings.Contains(res.Note, "outside the networks") {
			t.Errorf("%s: want a lost round that names the networks, got %+v, %v", name, res, err)
		}
	}
}
