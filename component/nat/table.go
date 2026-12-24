package nat

import (
	"errors"
	"net"

	"github.com/metacubex/mihomo/common/xsync"
	C "github.com/metacubex/mihomo/constant"
	"golang.org/x/sync/singleflight"
)

type Table struct {
	mapping xsync.Map[string, *entry]
}

type entry struct {
	PacketSender    C.PacketSender
	LocalUDPConnMap xsync.Map[string, *net.UDPConn]
	localCreates    singleflight.Group
}

func (t *Table) GetOrCreate(key string, maker func() C.PacketSender) (C.PacketSender, bool) {
	item, loaded := t.mapping.LoadOrStoreFn(key, func() *entry {
		return &entry{
			PacketSender: maker(),
		}
	})
	return item.PacketSender, loaded
}

func (t *Table) Delete(key string) {
	t.mapping.Delete(key)
}

func (t *Table) GetForLocalConn(lAddr, rAddr string) *net.UDPConn {
	entry, exist := t.getEntry(lAddr)
	if !exist {
		return nil
	}
	item, exist := entry.LocalUDPConnMap.Load(rAddr)
	if !exist {
		return nil
	}
	return item
}

func (t *Table) AddForLocalConn(lAddr, rAddr string, conn *net.UDPConn) bool {
	entry, exist := t.getEntry(lAddr)
	if !exist {
		return false
	}
	entry.LocalUDPConnMap.Store(rAddr, conn)
	return true
}

func (t *Table) RangeForLocalConn(lAddr string, f func(key string, value *net.UDPConn) bool) {
	entry, exist := t.getEntry(lAddr)
	if !exist {
		return
	}
	entry.LocalUDPConnMap.Range(f)
}

var errEntryGone = errors.New("local UDP NAT entry no longer exists")

// GetOrCreateLocalConn shares one in-flight open per remote within this NAT
// entry. Failed opens are not cached, and a replacement entry never joins one.
func (t *Table) GetOrCreateLocalConn(lAddr, rAddr string, create func() (*net.UDPConn, error)) (*net.UDPConn, error) {
	e, ok := t.getEntry(lAddr)
	if !ok {
		return nil, errEntryGone
	}
	if conn, ok := e.LocalUDPConnMap.Load(rAddr); ok {
		return conn, nil
	}
	result, err, _ := e.localCreates.Do(rAddr, func() (any, error) {
		// A previous flight may have completed after the fast-path lookup.
		if conn, ok := e.LocalUDPConnMap.Load(rAddr); ok {
			return conn, nil
		}
		conn, err := create()
		if err != nil {
			return nil, err
		}
		e.LocalUDPConnMap.Store(rAddr, conn)
		if current, _ := t.getEntry(lAddr); current != e {
			e.LocalUDPConnMap.Delete(rAddr)
			_ = conn.Close()
			return nil, errEntryGone
		}
		return conn, nil
	})
	if err != nil {
		return nil, err
	}
	return result.(*net.UDPConn), nil
}

func (t *Table) DeleteForLocalConn(lAddr, key string) {
	entry, loaded := t.getEntry(lAddr)
	if !loaded {
		return
	}
	entry.LocalUDPConnMap.Delete(key)
}

func (t *Table) getEntry(key string) (*entry, bool) {
	return t.mapping.Load(key)
}

// New return *Cache
func New() *Table {
	return &Table{}
}
