package web

import (
	"crypto/rand"
	"encoding/base64"
	"io"
	"sync"
	"time"

	"github.com/Florian-Laluque/FreeBSDLeNAS/ui/internal/bastille"
)

type job struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Status   string    `json:"status"` // running | done | error
	Output   string    `json:"output"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitempty"`

	buf *bastille.OutputBuffer
	mu  sync.Mutex
}

type jobView struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Status   string    `json:"status"`
	Output   string    `json:"output"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitempty"`
}

func (j *job) snapshot() jobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	return jobView{
		ID: j.ID, Kind: j.Kind, Status: j.Status, Error: j.Error,
		Output: j.buf.String(), Started: j.Started, Finished: j.Finished,
	}
}

type jobManager struct {
	mu   sync.Mutex
	jobs map[string]*job
	max  int
}

func newJobManager() *jobManager {
	return &jobManager{jobs: map[string]*job{}, max: 32}
}

func (m *jobManager) purgeLocked() {
	for id, j := range m.jobs {
		j.mu.Lock()
		done := j.Status != "running"
		finished := j.Finished
		j.mu.Unlock()
		if done && time.Since(finished) > time.Hour {
			delete(m.jobs, id)
		}
	}
}

// Start lance une tâche longue (bootstrap, etc.) et renvoie son identifiant.
func (m *jobManager) Start(kind string, fn func(io.Writer) error) string {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	id := base64.RawURLEncoding.EncodeToString(buf)
	j := &job{ID: id, Kind: kind, Status: "running", Started: time.Now(), buf: &bastille.OutputBuffer{}}
	m.mu.Lock()
	m.purgeLocked()
	if len(m.jobs) >= m.max {
		// Retire le plus ancien terminé.
		for oid, old := range m.jobs {
			old.mu.Lock()
			done := old.Status != "running"
			old.mu.Unlock()
			if done {
				delete(m.jobs, oid)
				break
			}
		}
	}
	m.jobs[id] = j
	m.mu.Unlock()

	go func() {
		err := fn(j.buf)
		j.mu.Lock()
		defer j.mu.Unlock()
		j.Finished = time.Now()
		if err != nil {
			j.Status = "error"
			j.Error = err.Error()
		} else {
			j.Status = "done"
		}
	}()
	return id
}

func (m *jobManager) Get(id string) (jobView, bool) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return jobView{}, false
	}
	return j.snapshot(), true
}
