package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/piwi3910/video-framework/internal/domain"
)

func scanPool(scan func(...any) error) (p domain.Pool, err error) {
	var m sql.NullString
	err = scan(&p.ID, &p.Name, &p.Slots, &m, &p.Running, &p.Problem)
	p.LoadedModelID = ptr(m)
	return
}

const poolSQL = `SELECT id, name, slots, loaded_model_id, (SELECT COUNT(*) FROM jobs j WHERE j.pool_id=pools.id AND j.status='running'), problem FROM pools`

func (t *T) Pools() ([]domain.Pool, error) { return all(t, scanPool, poolSQL+` ORDER BY name`) }

func (t *T) Pool(id string) (domain.Pool, error) {
	p, err := scanPool(t.tx.QueryRow(poolSQL+` WHERE id=?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return p, err
}

func (t *T) SavePool(p domain.Pool) (domain.Pool, error) {
	if strings.TrimSpace(p.Name) == "" {
		return p, domain.Bad("A pool needs a name.")
	}
	if p.Slots < 1 || p.Slots > 64 {
		return p, domain.Bad("A pool has 1 to 64 slots.")
	}
	var c int
	if err := t.one(`SELECT COUNT(*) FROM pools WHERE name=? AND id<>?`, []any{p.Name, p.ID}, &c); err != nil {
		return p, err
	}
	if c > 0 {
		return p, domain.Bad("A pool called %q already exists.", p.Name)
	}
	if p.ID == "" {
		p.ID = NewID()
	}
	if err := t.exec(`INSERT INTO pools(id, name, slots, problem) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name, slots=excluded.slots, problem=excluded.problem`, p.ID, p.Name, p.Slots, p.Problem); err != nil {
		return p, err
	}
	t.Emit("queue", p.ID, "")
	return t.Pool(p.ID)
}

func (t *T) DeletePool(id string) error {
	if _, err := t.Pool(id); err != nil {
		return err
	}
	var c int
	if err := t.one(`SELECT COUNT(*) FROM models WHERE pool_id=?1 OR EXISTS (SELECT 1 FROM json_each(replicas) WHERE json_extract(value, '$.pool_id')=?1)`, []any{id}, &c); err != nil {
		return err
	}
	if c > 0 {
		return domain.Busy("Move or delete the models in this pool first.")
	}
	t.Emit("queue", id, "")
	return t.exec(`DELETE FROM pools WHERE id=?`, id)
}

const modelCols = `id, name, adapter, base_url, model, capabilities, pool_id, options, enabled, replicas`

func scanModel(scan func(...any) error) (m domain.Model, err error) {
	var caps, opts, reps string
	if err = scan(&m.ID, &m.Name, &m.Adapter, &m.BaseURL, &m.Model, &caps, &m.PoolID, &opts, &m.Enabled, &reps); err != nil {
		return
	}
	if err = json.Unmarshal([]byte(caps), &m.Capabilities); err != nil {
		return
	}
	if err = json.Unmarshal([]byte(opts), &m.Options); err != nil {
		return
	}
	err = json.Unmarshal([]byte(reps), &m.Replicas)
	return
}

func (t *T) Models() ([]domain.Model, error) {
	return all(t, scanModel, `SELECT `+modelCols+` FROM models ORDER BY name`)
}

func (t *T) Model(id string) (domain.Model, error) {
	m, err := scanModel(t.tx.QueryRow(`SELECT `+modelCols+` FROM models WHERE id=?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		err = domain.ErrNotFound
	}
	return m, err
}

func (t *T) SaveModel(m domain.Model) (domain.Model, error) {
	if strings.TrimSpace(m.Name) == "" {
		return m, domain.Bad("A model needs a name.")
	}
	if len(m.Capabilities) == 0 {
		return m, domain.Bad("Say what the model can do: text, vision, image, video, audio, music, measure or set.")
	}
	for _, c := range m.Capabilities {
		if !slices.Contains(domain.Capabilities, c) {
			return m, domain.Bad("Unknown capability %q.", c)
		}
	}
	m.BaseURL = strings.TrimRight(m.BaseURL, "/")
	m.Replicas = slices.Clone(m.Replicas)
	if m.Replicas == nil {
		m.Replicas = []domain.Replica{}
	}
	for i := range m.Replicas {
		m.Replicas[i].BaseURL = strings.TrimRight(m.Replicas[i].BaseURL, "/")
	}
	seen := map[string]bool{}
	for _, r := range m.Places() {
		if m.Adapter != "fake" && !strings.HasPrefix(r.BaseURL, "http://") && !strings.HasPrefix(r.BaseURL, "https://") {
			return m, domain.Bad("Each place a model runs needs a base URL that starts with http:// or https://.")
		}
		if _, err := t.Pool(r.PoolID); err != nil {
			return m, domain.Bad("Choose the pool for each place this model runs.")
		}
		if seen[r.PoolID] {
			return m, domain.Bad("A model can be in each pool only once.")
		}
		seen[r.PoolID] = true
	}
	for k := range m.Options {
		if l := strings.ToLower(k); l == "api_key" || l == "token" || l == "password" {
			return m, domain.Bad("Keys aren't stored here. Set api_key_env to the name of an environment variable on the server.")
		}
	}
	if m.Options == nil {
		m.Options = map[string]any{}
	}
	var c int
	if err := t.one(`SELECT COUNT(*) FROM models WHERE name=? AND id<>?`, []any{m.Name, m.ID}, &c); err != nil {
		return m, err
	}
	if c > 0 {
		return m, domain.Bad("A model called %q already exists.", m.Name)
	}
	if m.ID != "" { // an agent must not lose the capability it relies on
		agents, err := t.agentsUsing(m.ID)
		if err != nil {
			return m, err
		}
		for _, r := range agents {
			if need := AgentDefaults[r].Needs; !slices.Contains(m.Capabilities, need) {
				return m, domain.Busy("The %s agent uses this model for %s. Point the agent to another model first.", AgentDefaults[r].Name, need)
			}
		}
	} else {
		m.ID = NewID()
	}
	err := t.exec(`INSERT INTO models(`+modelCols+`) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name, adapter=excluded.adapter, base_url=excluded.base_url, model=excluded.model, capabilities=excluded.capabilities, pool_id=excluded.pool_id, options=excluded.options, enabled=excluded.enabled, replicas=excluded.replicas`,
		m.ID, m.Name, m.Adapter, m.BaseURL, m.Model, toJSON(m.Capabilities), m.PoolID, toJSON(m.Options), m.Enabled, toJSON(m.Replicas))
	if err != nil {
		return m, err
	}
	t.Emit("model", m.ID, "")
	return t.Model(m.ID)
}

func (t *T) agentsUsing(modelID string) ([]string, error) {
	return all(t, scanID, `SELECT role FROM agents WHERE model_id=? UNION SELECT role FROM overrides WHERE model_id=?`, modelID, modelID)
}

func (t *T) DeleteModel(id string) error {
	if _, err := t.Model(id); err != nil {
		return err
	}
	used, err := t.agentsUsing(id)
	if err != nil {
		return err
	}
	if len(used) > 0 {
		return domain.Busy("The %s agent uses this model. Point it to another model first.", AgentDefaults[used[0]].Name)
	}
	var c int
	if err := t.one(`SELECT COUNT(*) FROM jobs WHERE model_id=? AND status='running'`, []any{id}, &c); err != nil {
		return err
	}
	if c > 0 {
		return domain.Busy("A job is running on this model.")
	}
	if err := t.exec(`UPDATE pools SET loaded_model_id=NULL WHERE loaded_model_id=?`, id); err != nil {
		return err
	}
	t.Emit("model", id, "")
	return t.exec(`DELETE FROM models WHERE id=?`, id)
}

// AgentDefaults is the fixed part of each agent. What it uses and what it is told are settings.
var AgentDefaults = map[string]domain.Agent{
	domain.RoleWriter: {Name: "Writer", Needs: domain.CapText, MaxAttempts: 3, Description: "Turns a brief into shots that use items from the library.",
		Instructions: "You plan shots for a short drama. Each shot is one continuous take with one clear action and at most one spoken line per person. Describe only what the camera sees and hears. State what is present and never what is absent. Use physical actions, not feelings held back or avoided. Use library items by their exact names and never describe their looks again. Framing is the shot size and angle, such as medium shot at eye level. Camera is only how the camera moves, or that it holds still. Give each spoken line time to be said."},
	domain.RoleCasting: {Name: "Casting", Needs: domain.CapImage, MaxAttempts: 2, Description: "Makes reference pictures for library items.",
		Instructions: "A real photograph, not a render: full-frame camera, 85mm lens, f/5.6, true white balance, no retouching, light grain. Soft light from one side with weak fill, plain light grey background, natural texture."},
	domain.RolePictureEditor: {Name: "Picture editor", Needs: domain.CapImage, MaxAttempts: 2, Description: "Changes one thing in a picture that is there already, and keeps the rest. Without a model, the Casting agent's model does it.",
		Instructions: ""},
	domain.RoleRenderer: {Name: "Renderer", Needs: domain.CapVideo, MaxAttempts: 2, Description: "Renders a take from the shot and its reference pictures.",
		Instructions: ""},
	domain.RoleDrafter: {Name: "Draft renderer", Needs: domain.CapVideo, MaxAttempts: 2, Description: "Renders small, quick clips to try a story. They go before finals in the queue.",
		Instructions: ""},
	domain.RoleVoice: {Name: "Voice", Needs: domain.CapAudio, MaxAttempts: 3, Description: "Speaks the lines in each character's voice before the picture is made, so lips follow a clean recording. Without a model, the renderer makes the voices itself.",
		Instructions: ""},
	domain.RoleVoiceDesign: {Name: "Voice designer", Needs: domain.CapAudio, MaxAttempts: 3, Description: "Makes a voice from its description in the library. You hear it first; the Voice agent then copies it for every line. Without a model, you upload a sound file for each voice.",
		Instructions: ""},
	domain.RoleSound: {Name: "Sound", Needs: domain.CapAudio, MaxAttempts: 2, Description: "Watches a finished final take and makes the sound of everything that moves in it. Recorded lines are laid over it. Without a model, speaking shots only have the voice.",
		Instructions: ""},
	domain.RoleUpscaler: {Name: "Upscaler", Needs: domain.CapVideo, MaxAttempts: 2, Description: "Brings an approved take to full export size. Without a model, the export enlarges it without adding detail.",
		Instructions: ""},
	domain.RoleComposer: {Name: "Composer", Needs: domain.CapMusic, MaxAttempts: 2, Description: "Makes background music for an episode. The Chat agent's model reads the story and writes the order for the music with these instructions. Without a model, episodes have no music.",
		Instructions: "You order background music for a short drama from a composer. The music lies under dialogue, so keep it restrained: few instruments, a slow or steady pulse, no lead melody that fights with voices, and nothing bright in the range of speech. Follow the story: say how the mood moves from the first scene to the last, and let the music hold back where people talk. One style, one tempo and one key for the whole track. Name real instruments and playing styles, never artists, songs or feelings alone. The user's brief decides when it differs from this."},
	domain.RoleReviewer: {Name: "Reviewer", Needs: domain.CapVision, MaxAttempts: 3, Description: "Describes a finished take without knowing what was asked for.",
		Instructions: "Describe only what is visible in these frames of one film shot. Count every person, including anyone partly visible, blurred or seen from behind at the edge. Look at hands, faces, clothes, clocks, watches and text for anything malformed. Compare the frames in order and report anything that appears, vanishes or changes shape."},
	domain.RoleRuleChecker: {Name: "Rule checker", Needs: domain.CapVision, MaxAttempts: 3, Description: "Checks a take against the rules of the library items it uses.",
		Instructions: "For each statement, say whether the frames show it: yes, no or cannot_tell. Say what you see before you answer. If the relevant part is out of frame or unclear, answer cannot_tell."},
	domain.RoleChecker: {Name: "Checker", Needs: domain.CapMeasure, MaxAttempts: 2, Description: "Measures faces, spoken words, voices, freezes, black frames and cuts. It takes no instructions. Without a model, takes are not measured.",
		Instructions: ""},
	domain.RoleRepair: {Name: "Repair", Needs: domain.CapText, MaxAttempts: 2, Description: "Chooses the one change to make for the next take.",
		Instructions: "A take was rejected. Choose the single change most likely to fix the most serious finding. Change exactly one field. State what should be visible and never what should be absent. If the wording is already clear, change only the seed."},
	domain.RoleChat: {Name: "Chat", Needs: domain.CapVision, MaxAttempts: 2, Description: "The model you talk to in the panel on the right. It speaks for the agent you choose there.",
		Instructions: "Answer in the user's language, in at most four short sentences. Propose a change whenever the comment asks for one, and change only what the comment is about. Ask one question if the comment can be read in two ways. Say plainly when you disagree or when something will not work on screen."},
	domain.RoleSetBuilder: {Name: "Set builder", Needs: domain.CapVision, MaxAttempts: 2, Description: "Turns the description and pictures of a place into a 3D set that shots can use again and again.",
		Instructions: "You build film sets as data. Turn the description and the pictures of one place into a set. Use real sizes in metres: a worktop is 0.9 high, a table 0.75, a seat 0.45, a door 2.05, a normal room 2.4 to 2.8. The camera looks from the front wall (y = 0) to the back wall, so put what matters most on the back wall. Furniture against the back wall has y = depth minus half its own depth. Keep every object inside the room and off the others, and leave free floor to walk. Put things at the height they stand on, such as a sink at 0.9 on a worktop. A sink already has its tap. A counter already has its lower cupboards: its color is that of the doors, and its accent that of the worktop. Copy colours from the pictures. Include the landmarks that make the place recognisable, and don't make it symmetrical. Name everything in plain words. Give 3 to 6 marks on free floor or on seats, and 3 to 5 cameras: one wide, one medium of the main spot, one from the other side, and one that moves. A camera may stand outside the room behind the front wall. When a sun is needed, let it shine from outside through a window."},
	domain.RoleSetRenderer: {Name: "Set renderer", Needs: domain.CapSet, MaxAttempts: 2, Description: "Renders 3D sets with Blender on the CPU. It takes no instructions. Without a model, places have no sets.",
		Instructions: ""},
}

var AgentOrder = []string{domain.RoleWriter, domain.RoleCasting, domain.RolePictureEditor, domain.RoleVoiceDesign, domain.RoleVoice, domain.RoleSound, domain.RoleDrafter, domain.RoleRenderer, domain.RoleReviewer, domain.RoleRuleChecker, domain.RoleChecker, domain.RoleRepair, domain.RoleUpscaler, domain.RoleSetBuilder, domain.RoleSetRenderer, domain.RoleComposer, domain.RoleChat}

func (t *T) Agent(role string) (domain.Agent, error) {
	a, ok := AgentDefaults[role]
	if !ok {
		return a, domain.ErrNotFound
	}
	a.Role = role
	var m sql.NullString
	err := t.one(`SELECT model_id, instructions, max_attempts FROM agents WHERE role=?`, []any{role}, &m, &a.Instructions, &a.MaxAttempts)
	if errors.Is(err, domain.ErrNotFound) {
		err = nil
	}
	a.ModelID = ptr(m)
	return a, err
}

func (t *T) Agents() ([]domain.Agent, error) {
	out := []domain.Agent{}
	for _, r := range AgentOrder {
		a, err := t.Agent(r)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (t *T) checkAgentModel(role string, id *string) error {
	if id == nil {
		return nil
	}
	m, err := t.Model(*id)
	if err != nil {
		return domain.Bad("That model doesn't exist.")
	}
	if need := AgentDefaults[role].Needs; !slices.Contains(m.Capabilities, need) {
		return domain.Bad("The %s agent needs a model that can do %s. %s can't.", AgentDefaults[role].Name, need, m.Name)
	}
	return nil
}

func (t *T) SaveAgent(a domain.Agent) (domain.Agent, error) {
	if err := t.checkAgentModel(a.Role, a.ModelID); err != nil {
		return a, err
	}
	if a.MaxAttempts < 1 || a.MaxAttempts > 10 {
		return a, domain.Bad("An agent tries 1 to 10 times.")
	}
	if err := t.exec(`INSERT INTO agents(role, model_id, instructions, max_attempts) VALUES(?,?,?,?) ON CONFLICT(role) DO UPDATE SET model_id=excluded.model_id, instructions=excluded.instructions, max_attempts=excluded.max_attempts`, a.Role, a.ModelID, a.Instructions, a.MaxAttempts); err != nil {
		return a, err
	}
	t.Emit("agent", a.Role, "")
	return t.Agent(a.Role)
}

func (t *T) Overrides(projectID string) ([]domain.AgentOverride, error) {
	if _, err := t.Project(projectID); err != nil {
		return nil, err
	}
	return all(t, func(scan func(...any) error) (o domain.AgentOverride, err error) {
		var m, i sql.NullString
		err = scan(&o.Role, &m, &i)
		o.ModelID, o.Instructions = ptr(m), ptr(i)
		return
	}, `SELECT role, model_id, instructions FROM overrides WHERE project_id=? ORDER BY role`, projectID)
}

func (t *T) SaveOverride(projectID string, o domain.AgentOverride) error {
	if _, ok := AgentDefaults[o.Role]; !ok {
		return domain.ErrNotFound
	}
	if _, err := t.Project(projectID); err != nil {
		return err
	}
	if err := t.checkAgentModel(o.Role, o.ModelID); err != nil {
		return err
	}
	t.Emit("agent", o.Role, projectID)
	if o.ModelID == nil && o.Instructions == nil {
		return t.exec(`DELETE FROM overrides WHERE project_id=? AND role=?`, projectID, o.Role)
	}
	return t.exec(`INSERT INTO overrides(project_id, role, model_id, instructions) VALUES(?,?,?,?) ON CONFLICT(project_id, role) DO UPDATE SET model_id=excluded.model_id, instructions=excluded.instructions`, projectID, o.Role, o.ModelID, o.Instructions)
}

// AgentFor is the agent as one project sees it.
func (t *T) AgentFor(projectID, role string) (domain.Agent, error) {
	a, err := t.Agent(role)
	if err != nil {
		return a, err
	}
	os, err := t.Overrides(projectID)
	if err != nil {
		return a, err
	}
	for _, o := range os {
		if o.Role != role {
			continue
		}
		if o.ModelID != nil {
			a.ModelID = o.ModelID
		}
		if o.Instructions != nil {
			a.Instructions = *o.Instructions
		}
	}
	return a, nil
}

// Seed gives a new studio a model that needs no GPU, so everything can be tried at once.
func (t *T) Seed() error {
	var done int
	if err := t.one(`SELECT COUNT(*) FROM settings WHERE k='seeded'`, nil, &done); err != nil || done > 0 {
		return err
	}
	p, err := t.SavePool(domain.Pool{Name: "Practice", Slots: 2})
	if err != nil {
		return err
	}
	m, err := t.SaveModel(domain.Model{Name: "Practice model", Adapter: "fake", Model: "practice", Capabilities: slices.Clone(domain.Capabilities), PoolID: p.ID, Enabled: true, Options: map[string]any{"delay_ms": 1500, "fail_first_take": true}})
	if err != nil {
		return err
	}
	for _, r := range AgentOrder {
		a, err := t.Agent(r)
		if err != nil {
			return err
		}
		a.ModelID = &m.ID
		if _, err := t.SaveAgent(a); err != nil {
			return err
		}
	}
	return t.exec(`INSERT INTO settings(k, v) VALUES('seeded','1')`)
}
