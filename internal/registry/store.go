package registry

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/Reaccionador2Jeje/CheeseX/internal/scheduler"
)

var ErrNotFound = errors.New("provider not found")

type Provider struct {
	scheduler.Node
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type record struct {
	Provider  Provider `json:"provider"`
	TokenHash string   `json:"token_hash"`
}

type diskState struct {
	Providers map[string]record `json:"providers"`
}

type Store struct {
	mu sync.RWMutex
	path string
	state diskState
}

func Open(path string) (*Store, error) {
	if path == "" { return nil, errors.New("registry path is required") }
	s := &Store{path:path, state:diskState{Providers:map[string]record{}}}
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) { return nil, err }
	if err == nil {
		if err := json.Unmarshal(data, &s.state); err != nil { return nil, err }
		if s.state.Providers == nil { s.state.Providers = map[string]record{} }
	}
	return s, nil
}

func (s *Store) Enroll(name string, capacity scheduler.Node) (Provider, string, error) {
	if name == "" || capacity.CPUTotal < 1 || capacity.CPUAvailable < 1 || capacity.CPUAvailable > capacity.CPUTotal || capacity.MemoryTotalMB < 1 || capacity.MemoryFreeMB < 1 || capacity.MemoryFreeMB > capacity.MemoryTotalMB {
		return Provider{}, "", errors.New("provider name and positive CPU/memory capacity are required")
	}
	id, err := randomToken(16); if err != nil { return Provider{}, "", err }
	token, err := randomToken(32); if err != nil { return Provider{}, "", err }
	now := time.Now().UTC()
	provider := Provider{Node:scheduler.Node{ID:id, Online:true, Enrolled:true, CPUTotal:capacity.CPUTotal, CPUAvailable:capacity.CPUAvailable, MemoryTotalMB:capacity.MemoryTotalMB, MemoryFreeMB:capacity.MemoryFreeMB, UpdatedAt:now}, Name:name, CreatedAt:now}
	s.mu.Lock(); defer s.mu.Unlock()
	s.state.Providers[id] = record{Provider:provider, TokenHash:hash(token)}
	if err := s.persistLocked(); err != nil { delete(s.state.Providers,id); return Provider{}, "", err }
	return provider, token, nil
}

func (s *Store) Heartbeat(id, token string, capacity scheduler.Node) (Provider, error) {
	s.mu.Lock(); defer s.mu.Unlock()
	entry, ok := s.state.Providers[id]; if !ok { return Provider{}, ErrNotFound }
	if token == "" || !equalHash(entry.TokenHash, hash(token)) { return Provider{}, errors.New("invalid provider token") }
	if capacity.CPUTotal < 1 || capacity.CPUAvailable < 1 || capacity.MemoryTotalMB < 1 || capacity.MemoryFreeMB < 1 || capacity.CPUAvailable > capacity.CPUTotal || capacity.MemoryFreeMB > capacity.MemoryTotalMB {
		return Provider{}, errors.New("invalid provider capacity")
	}
	entry.Provider.CPUTotal = capacity.CPUTotal
	entry.Provider.CPUAvailable = capacity.CPUAvailable
	entry.Provider.MemoryTotalMB = capacity.MemoryTotalMB
	entry.Provider.MemoryFreeMB = capacity.MemoryFreeMB
	entry.Provider.Online = true
	entry.Provider.UpdatedAt = time.Now().UTC()
	s.state.Providers[id] = entry
	if err := s.persistLocked(); err != nil { return Provider{}, err }
	return entry.Provider, nil
}

func (s *Store) List() []Provider {
	s.mu.RLock(); defer s.mu.RUnlock()
	now := time.Now()
	out := make([]Provider, 0, len(s.state.Providers))
	for _, entry := range s.state.Providers {
		p := entry.Provider
		p.Online = !p.UpdatedAt.IsZero() && now.Sub(p.UpdatedAt) <= 90*time.Second
		out = append(out,p)
	}
	sort.Slice(out,func(i,j int)bool{return out[i].ID<out[j].ID})
	return out
}

func (s *Store) SchedulerNodes() []scheduler.Node {
	providers:=s.List()
	out:=make([]scheduler.Node,0,len(providers))
	for _,p:=range providers { out=append(out,p.Node) }
	return out
}

func (s *Store) persistLocked() error {
	if err:=os.MkdirAll(filepath.Dir(s.path),0700); err!=nil{return err}
	data,err:=json.MarshalIndent(s.state,"","  "); if err!=nil{return err}
	tmp,err:=os.CreateTemp(filepath.Dir(s.path),".registry-*.tmp"); if err!=nil{return err}
	name:=tmp.Name()
	defer os.Remove(name)
	if _,err=tmp.Write(data); err!=nil {tmp.Close();return err}
	if err=tmp.Sync(); err!=nil {tmp.Close();return err}
	if err=tmp.Close(); err!=nil{return err}
	return os.Rename(name,s.path)
}

func randomToken(n int)(string,error){ b:=make([]byte,n);if _,err:=rand.Read(b);err!=nil{return "",err};return hex.EncodeToString(b),nil }
func hash(token string)string{sum:=sha256.Sum256([]byte(token));return hex.EncodeToString(sum[:])}
func equalHash(a,b string)bool{if len(a)!=len(b){return false};var diff byte;for i:=range a{diff|=a[i]^b[i]};return diff==0}
