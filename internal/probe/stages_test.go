package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTCPShowsLookupAndConnectOfAHostName(t *testing.T) {
	_, addr := listener(t)
	res, err := NewTCP().Run(context.Background(), "localhost", tcpOpts(portOf(addr)))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.RTTs) == 0 {
		t.Fatalf("no answered connection: %+v", res)
	}
	if _, ok := res.Stages[StageLookup]; !ok {
		t.Errorf("stages = %v, want a lookup stage for a host name", res.Stages)
	}
	if _, ok := res.Stages[StageConnect]; !ok { // a connection to this machine can be too quick for the clock to see
		t.Errorf("stages = %v, want a connect stage", res.Stages)
	}
	var sum time.Duration
	for _, d := range res.Stages {
		sum += d
	}
	var most time.Duration
	for _, d := range res.RTTs {
		if d > most {
			most = d
		}
	}
	if sum > most+5*time.Millisecond {
		t.Errorf("the stages add up to %v, more than the slowest connection %v", sum, most)
	}
}

func TestTCPToAnIPAddressHasNoLookupStage(t *testing.T) {
	_, addr := listener(t)
	res, err := NewTCP().Run(context.Background(), "127.0.0.1", tcpOpts(portOf(addr)))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.Stages[StageLookup]; ok {
		t.Errorf("stages = %v, an IP address needs no lookup", res.Stages)
	}
	if _, ok := res.Stages[StageConnect]; !ok {
		t.Errorf("stages = %v, want a connect stage", res.Stages)
	}
}

func TestTotalLeavesTheLookupOutWhenAsked(t *testing.T) {
	stages := Timings{StageLookup: 30 * time.Millisecond, StageConnect: 10 * time.Millisecond}
	if got := (Options{}).total(40*time.Millisecond, stages); got != 40*time.Millisecond {
		t.Errorf("total = %v, want the whole 40ms", got)
	}
	if got := (Options{ExcludeLookup: true}).total(40*time.Millisecond, stages); got != 10*time.Millisecond {
		t.Errorf("total = %v, want 10ms without the lookup", got)
	}
	if got := (Options{ExcludeLookup: true}).total(20*time.Millisecond, stages); got != 0 {
		t.Errorf("total = %v, a lookup longer than the total leaves 0", got)
	}
}

func TestHTTPStagesAddUpToTheMeasuredTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(40 * time.Millisecond)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	host, o := target(t, srv, nil)
	_ = host
	res := run(t, "localhost", o)
	if len(res.RTTs) != 1 {
		t.Fatalf("result = %+v, want one answer", res)
	}
	if res.Stages[StageWork] < 30*time.Millisecond {
		t.Errorf("stages = %v, the server waited 40ms, which belongs to the work stage", res.Stages)
	}
	if _, ok := res.Stages[StageLookup]; !ok {
		t.Errorf("stages = %v, want a lookup stage for a host name", res.Stages)
	}
	var sum time.Duration
	for _, d := range res.Stages {
		sum += d
	}
	if d := sum - res.RTTs[0]; d > time.Millisecond || d < -time.Millisecond {
		t.Errorf("the stages add up to %v, the measured time is %v", sum, res.RTTs[0])
	}
}

func TestHTTPTLSIsItsOwnStage(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	host, o := target(t, srv, func(r *HTTPRequest) { r.VerifyCertificate = false })
	res := run(t, host, o)
	if res.Stages[StageTLS] <= 0 {
		t.Errorf("stages = %v, want a tls stage for an HTTPS request", res.Stages)
	}
}

func TestExcludingTheLookupShortensTheHTTPTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	host, o := target(t, srv, nil)
	_ = host
	o.ExcludeLookup = true
	res := run(t, "localhost", o)
	if len(res.RTTs) != 1 {
		t.Fatalf("result = %+v", res)
	}
	var sum time.Duration
	for stage, d := range res.Stages {
		if stage != StageLookup {
			sum += d
		}
	}
	if d := sum - res.RTTs[0]; d > time.Millisecond || d < -time.Millisecond {
		t.Errorf("the time %v should equal the stages without the lookup, %v", res.RTTs[0], sum)
	}
}

func TestStageMediansTakeTheMiddleOfEveryStage(t *testing.T) {
	got := stageMedians([]Timings{
		{StageConnect: 10 * time.Millisecond, StageTLS: 30 * time.Millisecond},
		{StageConnect: 20 * time.Millisecond},
		{StageConnect: 90 * time.Millisecond, StageTLS: 50 * time.Millisecond},
	})
	if got[StageConnect] != 20*time.Millisecond {
		t.Errorf("connect = %v, want 20ms", got[StageConnect])
	}
	if got[StageTLS] != 40*time.Millisecond {
		t.Errorf("tls = %v, want the mean of the two middle values, 40ms", got[StageTLS])
	}
	if stageMedians(nil) != nil {
		t.Error("no attempts should give no stages")
	}
}
