// © 2026 NetApp Inc., and its contributors

package lock

import (
	"strings"
	"sync"
)

type Map struct {
	m sync.Map
}

func New() *Map {
	return &Map{}
}

func (m *Map) getOrCreate(system string) *sync.RWMutex {
	v, _ := m.m.LoadOrStore(strings.ToLower(system), &sync.RWMutex{})
	return v.(*sync.RWMutex)
}

func (m *Map) RLock(system string) {
	if system == "" {
		return
	}
	m.getOrCreate(system).RLock()
}

func (m *Map) RUnlock(system string) {
	if system == "" {
		return
	}
	m.getOrCreate(system).RUnlock()
}

func (m *Map) TryLock(system string) bool {
	if system == "" {
		return true
	}
	return m.getOrCreate(system).TryLock()
}

func (m *Map) Unlock(system string) {
	if system == "" {
		return
	}
	m.getOrCreate(system).Unlock()
}
