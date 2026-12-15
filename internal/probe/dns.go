package probe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/miekg/dns"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

// DNSTypes lists the record types a DNS check can ask for.
var DNSTypes = []string{"A", "AAAA", "MX", "TXT", "CNAME", "NS", "SOA", "SRV", "PTR"}

// resolvConfPath is the file with the system resolvers; tests point it elsewhere.
var resolvConfPath = "/etc/resolv.conf"

type dnsProbe struct{}

// NewDNS returns the probe of DNS checks. A round sends Count queries one after the other to one DNS server; the
// time of a query is the time until its answer arrives (a truncated UDP answer is asked again over TCP and both
// count). An answer counts when its code is NOERROR, it holds at least one record and, if the check names an
// expected value, one of the records contains it; everything else is lost, with the reason in Result.Note.
func NewDNS() Probe { return dnsProbe{} }

// Run implements Probe.
func (dnsProbe) Run(ctx context.Context, address string, o Options) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	q := o.DNS
	if q == nil {
		return Result{}, apperr.New("no_dns_query", "The DNS check has no query to send.", "Open the check and save it again.")
	}
	qtype, err := queryType(q.Type)
	if err != nil {
		return Result{}, err
	}
	name := q.Name
	if name == "" {
		if _, perr := netip.ParseAddr(address); perr == nil {
			return Result{}, apperr.New("dns_name_missing", fmt.Sprintf("The DNS check of %s has no name to ask for.", address),
				"Enter the name to look up in the check.")
		}
		name = address
	}
	server, err := chooseServer(address, q)
	if err != nil {
		return Result{}, err
	}
	if err := checkSourceAddress(o.SourceAddress); err != nil {
		return Result{}, err
	}
	base, err := GuardedDialer(o.Guard, o.IPVersion, o.SourceAddress, o.Timeout)
	if err != nil {
		return Result{}, err
	}
	udpDialer, tcpDialer := *base, *base
	if o.SourceAddress != "" {
		ip := net.ParseIP(o.SourceAddress)
		udpDialer.LocalAddr, tcpDialer.LocalAddr = &net.UDPAddr{IP: ip}, &net.TCPAddr{IP: ip}
	}
	udp := &dns.Client{Net: dnsNetwork("udp", o.IPVersion), Timeout: o.Timeout, Dialer: &udpDialer}
	tcp := &dns.Client{Net: dnsNetwork("tcp", o.IPVersion), Timeout: o.Timeout, Dialer: &tcpDialer}

	msg := new(dns.Msg)
	msg.SetQuestion(dns.Fqdn(name), qtype)
	msg.RecursionDesired = true

	res := Result{Sent: o.Count}
	for i := 0; i < o.Count; i++ {
		if i > 0 {
			if err := sleep(ctx, o.PacketInterval); err != nil {
				return Result{}, err
			}
		}
		start := time.Now()
		reply, _, err := udp.ExchangeContext(ctx, msg.Copy(), server)
		if err == nil && reply.Truncated {
			reply, _, err = tcp.ExchangeContext(ctx, msg.Copy(), server)
		}
		took := time.Since(start)
		if ctx.Err() != nil {
			return Result{}, ctx.Err()
		}
		if err != nil {
			res.Note = describeDNSError(err, o.Timeout)
			continue
		}
		if why := judgeAnswer(reply, q.Expect); why != "" {
			res.Note = why
			continue
		}
		res.RTTs = append(res.RTTs, took)
	}
	return res, nil
}

func queryType(text string) (uint16, error) {
	upper := strings.ToUpper(strings.TrimSpace(text))
	for _, t := range DNSTypes {
		if t == upper {
			return dns.StringToType[t], nil
		}
	}
	return 0, apperr.New("invalid_setting", fmt.Sprintf("The record type %q is not available.", text),
		fmt.Sprintf("Use one of: %s.", strings.Join(DNSTypes, ", ")))
}

func dnsNetwork(proto string, ipVersion int) string {
	switch ipVersion {
	case 4:
		return proto + "4"
	case 6:
		return proto + "6"
	}
	return proto
}

// chooseServer picks the DNS server to ask: the one named in the check, else the host itself when its address is an
// IP address, else the resolver of the setting probe.dns.resolver, else the first resolver of the system.
func chooseServer(address string, q *DNSQuery) (string, error) {
	switch {
	case q.Server != "":
		return withDNSPort(q.Server), nil
	case isIP(address):
		return withDNSPort(address), nil
	case q.Resolver != "":
		return withDNSPort(q.Resolver), nil
	}
	conf, err := dns.ClientConfigFromFile(resolvConfPath)
	if err != nil || len(conf.Servers) == 0 {
		return "", apperr.New("no_dns_resolver", fmt.Sprintf("No DNS server is known for asking about %s.", address),
			"Name a server in the check, or set the setting probe.dns.resolver to the address of a DNS server.")
	}
	return net.JoinHostPort(conf.Servers[0], conf.Port), nil
}

func isIP(s string) bool {
	_, err := netip.ParseAddr(s)
	return err == nil
}

func withDNSPort(server string) string {
	if _, _, err := net.SplitHostPort(server); err == nil {
		return server
	}
	return net.JoinHostPort(strings.Trim(server, "[]"), "53")
}

// judgeAnswer returns the reason why an answer does not count, or "" when it does.
func judgeAnswer(reply *dns.Msg, expect string) string {
	if reply.Rcode != dns.RcodeSuccess {
		return fmt.Sprintf("The server answered %s.", dns.RcodeToString[reply.Rcode])
	}
	if len(reply.Answer) == 0 {
		return "The answer is empty: the server knows no record of that type for the name."
	}
	if expect == "" {
		return ""
	}
	want := strings.ToLower(expect)
	for _, rr := range reply.Answer {
		data := strings.TrimPrefix(rr.String(), rr.Header().String())
		if strings.Contains(strings.ToLower(data), want) {
			return ""
		}
	}
	return fmt.Sprintf("The answer does not contain %s.", expect)
}

func describeDNSError(err error, timeout time.Duration) string {
	var ae *apperr.Error
	var ne net.Error
	switch {
	case errors.As(err, &ae):
		return ae.Message
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return fmt.Sprintf("No answer within %s.", seconds(timeout))
	case isRefused(err):
		return "The DNS server refused the connection."
	}
	return "The query failed: " + strings.TrimSuffix(err.Error(), ".") + "."
}
