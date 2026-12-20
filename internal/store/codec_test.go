package store

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestRoundTripTimesSurviveStoringInBothForms(t *testing.T) {
	for _, in := range [][]float64{{}, {0}, {1.234}, {0.001, 12.5, 12.501, 900.25}, {3, 2, 1}} {
		got := decodeRTTs(encodeRTTs(in))
		if len(got) != len(in) {
			t.Fatalf("%v came back as %v", in, got)
		}
		for i := range in {
			if math.Abs(got[i]-in[i]) > 0.0005 {
				t.Errorf("%v came back as %v", in, got)
			}
		}
		if b := encodeRTTs(in); len(in) > 0 && len(b)%4 == 0 {
			t.Errorf("%v: the compact form must not have a length of the old one", in)
		}
	}
	old := binary.LittleEndian.AppendUint32(nil, math.Float32bits(7.5))
	if got := decodeRTTs(old); len(got) != 1 || got[0] != 7.5 {
		t.Errorf("a row of an older version came back as %v", got)
	}
}
