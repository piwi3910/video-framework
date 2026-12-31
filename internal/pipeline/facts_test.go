package pipeline

import (
	"encoding/json"
	"testing"
)

func TestThingsThatJump(t *testing.T) {
	var a factList
	if err := json.Unmarshal([]byte(`{"things":[{"thing":"The letter","jump":"Shot 1 ends with it in her hand, shot 2 begins with it on the table"},{"thing":"cup","jump":"None"},{"thing":"lamp","jump":""}]}`), &a); err != nil {
		t.Fatal(err)
	}
	if got := a.jumps(); len(got) != 1 || got[0] != "The letter jumps: Shot 1 ends with it in her hand, shot 2 begins with it on the table." {
		t.Errorf("%q", got)
	}
}
