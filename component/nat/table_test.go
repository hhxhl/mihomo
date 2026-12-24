package nat

import (
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

func TestLocalConnConcurrentOpen(t *testing.T) {
	for _, fail := range []bool{false, true} {
		table := New()
		table.mapping.Store("client", &entry{})
		var opens atomic.Int32
		want := new(net.UDPConn)
		var wantErr error
		if fail {
			want = nil
			wantErr = errors.New("open failed")
		}
		open := func() (*net.UDPConn, error) {
			opens.Add(1)
			return want, wantErr
		}
		const callers = 32
		start := make(chan struct{})
		done := make(chan bool, callers)
		for i := 0; i < callers; i++ {
			go func() {
				<-start
				conn, err := table.GetOrCreateLocalConn("client", "remote", open)
				done <- conn == want && err == wantErr
			}()
		}
		close(start)
		deadline := time.After(5 * time.Second)
		for i := 0; i < callers; i++ {
			select {
			case ok := <-done:
				if !ok {
					t.Fatal("wrong result")
				}
			case <-deadline:
				t.Fatal("blocked waiter")
			}
		}
		if !fail && opens.Load() != 1 {
			t.Fatal("duplicate socket")
		}
		if fail {
			conn, err := table.GetOrCreateLocalConn("client", "remote", func() (*net.UDPConn, error) {
				return new(net.UDPConn), nil
			})
			if err != nil || conn == nil {
				t.Fatal("retry failed", err)
			}
		}
	}
}

func TestLocalConnEntryReplaced(t *testing.T) {
	table := New()
	table.mapping.Store("client", &entry{})
	conn, err := table.GetOrCreateLocalConn("client", "remote", func() (*net.UDPConn, error) {
		table.mapping.Store("client", &entry{})
		return new(net.UDPConn), nil
	})
	if conn != nil || err != errEntryGone || table.GetForLocalConn("client", "remote") != nil {
		t.Fatal("socket leaked into replacement entry")
	}
}
