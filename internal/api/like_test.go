package api

import (
	"testing"

	"github.com/piwi3910/video-framework/internal/domain"
)

func TestATakeIsRepeatedWithAnotherModel(t *testing.T) {
	e := start(t, t.TempDir())
	e.practice(M{})
	s := e.story()
	do[any](e, "POST", "/shots/"+s.shot.ID+"/run", M{}, 201)
	eventually(t, "the shot needs you", func() bool { return e.shot(s.shot.ID).Status == domain.ShotNeedsYou })
	old := e.takes(s.shot.ID)[0]
	m := do[domain.Model](e, "POST", "/models", M{"name": "Trial", "adapter": "fake", "model": "x", "capabilities": []string{"video"}, "pool_id": do[[]domain.Model](e, "GET", "/models", nil, 200)[0].PoolID, "enabled": true}, 201)
	trial := do[domain.Shot](e, "POST", "/scenes/"+s.scene.ID+"/shots", M{"title": "Trial", "item_ids": []string{s.character.ID}, "spec": M{"action": "x"}}, 201)
	do[any](e, "POST", "/shots/"+trial.ID+"/like", M{"take_id": old.ID, "model_id": "nothing"}, 404)
	do[any](e, "POST", "/shots/"+trial.ID+"/like", M{"take_id": old.ID, "model_id": m.ID}, 201)
	eventually(t, "the trial is done", func() bool { return e.shot(trial.ID).Status == domain.ShotNeedsYou })
	k := e.takes(trial.ID)[0]
	if k.Seed != old.Seed || k.Spec.Action != old.Spec.Action || k.Prompt != old.Prompt {
		t.Errorf("not the same take: %+v", k)
	}
	for _, j := range do[[]domain.Job](e, "GET", "/jobs?shot_id="+trial.ID, nil, 200) {
		if (j.ModelName == "Trial") != (j.Type == "render") {
			t.Errorf("%s ran on %q", j.Type, j.ModelName)
		}
	}
}
