package importer

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/brightcolor/smokeping-ng/internal/apperr"
)

var opts = Options{MaxEntries: 100, PingProbes: []string{"FPing", "FPing6", "FPingContinuous"}}

func names(r Result) []string {
	var out []string
	for _, e := range r.Entries {
		out = append(out, strings.Join(append(append([]string{}, e.Path...), e.Name), "/")+"="+e.Address)
	}
	return out
}

func mustParse(t *testing.T, text, format string, o Options) Result {
	t.Helper()
	r, err := Parse(text, format, o)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return r
}

func issuesAt(r Result, line int) []string {
	var out []string
	for _, i := range r.Issues {
		if i.Line == line {
			out = append(out, i.Level+": "+i.Text)
		}
	}
	return out
}

func TestPlainListOneHostPerLine(t *testing.T) {
	r := mustParse(t, "# my hosts\n\n1.1.1.1\nExample.COM\nhttps://api.example.de/health\n[2001:db8::1]\n", "", opts)
	want := []string{"1.1.1.1=1.1.1.1", "example.com=example.com", "api.example.de=api.example.de", "2001:db8::1=2001:db8::1"}
	if got := names(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if r.Format != FormatList {
		t.Errorf("format = %q", r.Format)
	}
	if r.Entries[0].Line != 3 {
		t.Errorf("line of the first host = %d, want 3", r.Entries[0].Line)
	}
}

func TestPlainListWithNamesAndFolders(t *testing.T) {
	text := "name;address\nCore router;10.0.0.1\nOffices / Berlin;Gateway;10.1.0.1\nOffices/Berlin;Switch;10.1.0.2\n"
	r := mustParse(t, text, "list", opts)
	want := []string{"Core router=10.0.0.1", "Offices/Berlin/Gateway=10.1.0.1", "Offices/Berlin/Switch=10.1.0.2"}
	if got := names(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if !reflect.DeepEqual(r.Entries[1].Path, []string{"Offices", "Berlin"}) {
		t.Errorf("path = %v", r.Entries[1].Path)
	}
}

func TestPlainListSeparators(t *testing.T) {
	for _, sep := range []string{"\t", ";", ","} {
		r := mustParse(t, "Router"+sep+"10.0.0.1", "list", opts)
		if got := names(r); len(got) != 1 || got[0] != "Router=10.0.0.1" {
			t.Errorf("separator %q: got %v", sep, got)
		}
	}
}

func TestPlainListReportsBadLinesAndKeepsTheRest(t *testing.T) {
	r := mustParse(t, "10.0.0.1\nnot a host!\na;b;c;d\nok.example.org\n", "list", opts)
	if got := names(r); len(got) != 2 {
		t.Fatalf("good lines lost: %v", got)
	}
	if got := issuesAt(r, 2); len(got) != 1 || !strings.Contains(got[0], "is not a host name") {
		t.Errorf("line 2: %v", got)
	}
	if got := issuesAt(r, 3); len(got) != 1 || !strings.Contains(got[0], "4 columns") {
		t.Errorf("line 3: %v", got)
	}
}

func TestDuplicateNamesInOneFolderAreRefusedButNotAcrossFolders(t *testing.T) {
	r := mustParse(t, "A;Router;10.0.0.1\nA;router;10.0.0.2\nB;Router;10.0.0.3\n", "list", opts)
	if got := names(r); len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	if got := issuesAt(r, 2); len(got) != 1 || !strings.Contains(got[0], "used twice") || !strings.Contains(got[0], "line 1") {
		t.Errorf("line 2: %v", got)
	}
}

func TestAddressesOutsideTheAllowedNetworksAreRefused(t *testing.T) {
	o := opts
	o.AllowedNetworks = []string{"10.0.0.0/8"}
	r := mustParse(t, "10.1.1.1\n192.0.2.1\nexample.org\n", "list", o)
	if got := names(r); !reflect.DeepEqual(got, []string{"10.1.1.1=10.1.1.1", "example.org=example.org"}) {
		t.Fatalf("got %v", got)
	}
	if got := issuesAt(r, 2); len(got) != 1 || !strings.Contains(got[0], "target.allowed_networks") {
		t.Errorf("line 2: %v", got)
	}
}

func TestLimitsAndEmptyText(t *testing.T) {
	var lines []string
	for i := 1; i <= 6; i++ {
		lines = append(lines, fmt.Sprintf("10.0.0.%d", i))
	}
	o := opts
	o.MaxEntries = 5
	_, err := Parse(strings.Join(lines, "\n"), "", o)
	var ae *apperr.Error
	if e, ok := err.(*apperr.Error); ok {
		ae = e
	}
	if ae == nil || ae.Code != "too_many_entries" || !strings.Contains(ae.Message, "6 hosts") || !strings.Contains(ae.Hint, "import.max_entries") {
		t.Fatalf("err = %v", err)
	}
	o.MaxEntries = 6
	if _, err := Parse(strings.Join(lines, "\n"), "", o); err != nil {
		t.Fatalf("exactly at the limit must pass: %v", err)
	}
	if r, err := Parse("# only a comment\n", "list", opts); err != nil || len(r.Entries) != 0 {
		t.Fatalf("a text with only comments gives no hosts and no error: %v %v", r, err)
	}
	if _, err := Parse(" \n\t\n", "", opts); err == nil {
		t.Fatal("blank text must fail with an explanation")
	}
	if _, err := Parse("10.0.0.1", "csv", opts); err == nil || !strings.Contains(err.Error(), "Use auto, list or smokeping") {
		t.Fatalf("unknown format: %v", err)
	}
}

func TestLineEndingsOfWindowsAreRead(t *testing.T) {
	r := mustParse(t, "10.0.0.1\r\n10.0.0.2\r\n", "", opts)
	if len(r.Entries) != 2 {
		t.Fatalf("got %v", names(r))
	}
}

const smokepingConfig = `
*** General ***
owner = Me
*** Database ***
step     = 300
pings    = 20
*** Probes ***
+ FPing
binary = /usr/bin/fping
*** Targets ***
probe = FPing
menu = Top
title = Network

+ Offices
menu = Our offices
title = Offices

++ Berlin
menu = Berlin

+++ Gateway
menu = Berlin gateway
host = gw.berlin.example.org

+++ Switch
host = 10.1.0.2

++ Hamburg
host = hh.example.org

+ Services
menu = Services
probe = DNS

++ Resolver
host = 9.9.9.9

+ Lines
menu = Lines
host = /Offices/Berlin/Gateway /Offices/Hamburg
`

func TestSmokePingConfigurationBecomesFoldersAndHosts(t *testing.T) {
	r := mustParse(t, smokepingConfig, "", opts)
	if r.Format != FormatSmokePing {
		t.Fatalf("format = %q, want smokeping", r.Format)
	}
	want := []string{
		"Our offices/Berlin/Berlin gateway=gw.berlin.example.org",
		"Our offices/Berlin/Switch=10.1.0.2",
		"Our offices/Hamburg=hh.example.org",
	}
	if got := names(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestSmokePingHostsOfOtherProbesAndMultiHostsAreLeftOutWithARemark(t *testing.T) {
	r := mustParse(t, smokepingConfig, "smokeping", opts)
	var warnings []string
	for _, i := range r.Issues {
		if i.Level == LevelWarning {
			warnings = append(warnings, i.Text)
		}
	}
	joined := strings.Join(warnings, "\n")
	if !strings.Contains(joined, `"Resolver" is measured with the probe DNS`) {
		t.Errorf("no remark about the DNS probe: %v", warnings)
	}
	if !strings.Contains(joined, `"Lines" combines several targets`) {
		t.Errorf("no remark about the multi-host: %v", warnings)
	}
}

func TestSmokePingProbeListComesFromTheOptions(t *testing.T) {
	o := opts
	o.PingProbes = []string{"DNS"}
	r := mustParse(t, "*** Targets ***\nprobe = DNS\n+ Resolver\nhost = 9.9.9.9\n+ Other\nprobe = FPing\nhost = 1.1.1.1\n", "", o)
	if got := names(r); !reflect.DeepEqual(got, []string{"Resolver=9.9.9.9"}) {
		t.Fatalf("got %v", got)
	}
}

func TestSmokePingNotesNameTheStepAndPingsThatAreNotTakenOver(t *testing.T) {
	r := mustParse(t, smokepingConfig, "", opts)
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "step 300 s and 20 pings") {
		t.Fatalf("notes = %v", r.Notes)
	}
}

func TestSmokePingContinuationLinesAndComments(t *testing.T) {
	text := "*** Targets ***\n# comment\n+ A\nmenu = Long \\\n  name\nhost = \\\n  a.example.org\n"
	r := mustParse(t, text, "", opts)
	if got := names(r); !reflect.DeepEqual(got, []string{"Long name=a.example.org"}) {
		t.Fatalf("got %v", got)
	}
}

func TestSmokePingBadHostAndSkippedLevelAreReported(t *testing.T) {
	r := mustParse(t, "*** Targets ***\n+ A\n+++ Deep\nhost = bad!host\n+ B\nhost = 10.0.0.1\n", "", opts)
	if got := names(r); !reflect.DeepEqual(got, []string{"B=10.0.0.1"}) {
		t.Fatalf("got %v", got)
	}
	if len(issuesAt(r, 3)) != 1 || !strings.Contains(issuesAt(r, 3)[0], "skips a level") {
		t.Errorf("line 3: %v", issuesAt(r, 3))
	}
	if len(issuesAt(r, 4)) != 1 || !strings.Contains(issuesAt(r, 4)[0], "error:") {
		t.Errorf("line 4: %v", issuesAt(r, 4))
	}
}

func TestSmokePingHostWithSubsectionsKeepsTheHostAndSaysSo(t *testing.T) {
	r := mustParse(t, "*** Targets ***\n+ A\nhost = a.example.org\n++ Child\nhost = c.example.org\n", "", opts)
	if got := names(r); !reflect.DeepEqual(got, []string{"A=a.example.org"}) {
		t.Fatalf("got %v", got)
	}
	if len(issuesAt(r, 2)) != 1 {
		t.Errorf("issues = %v", r.Issues)
	}
}

func TestFormatDetection(t *testing.T) {
	if DetectFormat("10.0.0.1\nexample.org") != FormatList {
		t.Error("a plain list must stay a list")
	}
	if DetectFormat("+ Top\nhost = x.example.org") != FormatSmokePing {
		t.Error("a plus section means SmokePing")
	}
	if DetectFormat("*** Targets ***") != FormatSmokePing {
		t.Error("a section heading means SmokePing")
	}
}
