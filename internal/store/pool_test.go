package store

import (
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestABrokenPoolGetsNoJobs(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	err = s.Do(t.Context(), func(t2 *T) error {
		p, err := t2.CreateProject(domain.Project{Name: "P"})
		if err != nil {
			return err
		}
		a, _ := t2.SavePool(domain.Pool{Name: "A", Slots: 1})
		b, _ := t2.SavePool(domain.Pool{Name: "B", Slots: 1})
		m, err := t2.SaveModel(domain.Model{Name: "M", Adapter: "comfyui", BaseURL: "http://a", Model: "h3-image", Capabilities: []string{"image"}, PoolID: a.ID, Enabled: true, Replicas: []domain.Replica{{PoolID: b.ID, BaseURL: "http://b"}}})
		if err != nil {
			return err
		}
		if err = t2.exec(`INSERT INTO agents(role, model_id, instructions, max_attempts) VALUES(?,?,?,?)`, domain.RoleCasting, m.ID, "", 2); err != nil {
			return err
		}
		if _, err = t2.Enqueue(NewJob{ProjectID: p.ID, Type: "reference", Agent: domain.RoleCasting, Title: "x"}); err != nil {
			return err
		}
		j, err := t2.Claim()
		if err != nil {
			return err
		}
		first := *j.PoolID
		if err = t2.Progress(j.ID, 0.5, "r1"); err != nil {
			return err
		}
		if err = t2.PoolDown(*j, "the graphics card stopped answering"); err != nil {
			return err
		}
		if j, err = t2.Claim(); err != nil {
			return err
		}
		if j == nil || *j.PoolID == first || j.Attempts != 1 || j.ExternalID != "" {
			t.Fatalf("the job must start afresh on the other card: %+v", j)
		}
		down, _ := t2.Pool(first)
		if down.Problem == "" {
			t.Fatal("the card must be marked")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
