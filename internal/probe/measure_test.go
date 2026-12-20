package probe

import (
	"encoding/binary"
	"testing"
	"time"
)

// Measures how many answers the one reader of a socket can take in:
//
//	go test ./internal/probe -run '^$' -bench HandleReply
func BenchmarkHandleReply(b *testing.B) {
	s := &socket{replyType: 0, rounds: map[uint64]*pingRound{}}
	for id := range uint64(20000) {
		r := newPingRound(20, time.Hour)
		for i := range r.sentAt {
			r.sentAt[i] = time.Now()
		}
		s.rounds[id] = r
	}
	packet := make([]byte, 64)
	now := time.Now()
	b.ResetTimer()
	for i := range b.N {
		binary.BigEndian.PutUint16(packet[6:8], uint16(i%20))
		binary.BigEndian.PutUint64(packet[16:], uint64(i%20000))
		s.handle(packet, now)
	}
}
