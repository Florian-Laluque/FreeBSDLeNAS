package web

import (
	"fmt"
	"io"
	"testing"
	"time"
)

func TestJobManagerRun(t *testing.T) {
	m := newJobManager()
	id := m.Start("test", func(w io.Writer) error {
		fmt.Fprint(w, "hello")
		return nil
	})
	if id == "" {
		t.Fatal("identifiant de job vide")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		j, ok := m.Get(id)
		if !ok {
			t.Fatal("job introuvable")
		}
		if j.Status == "done" {
			if j.Output != "hello" {
				t.Fatalf("sortie=%q", j.Output)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("job non terminé: %+v", j)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
