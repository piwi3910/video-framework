# API

JSON over HTTP under `/api`. Types: [`web/src/api/types.ts`](../web/src/api/types.ts).
Lists return plain arrays. Creates return 201 and the object. Deletes return 204.
Errors return `ApiError`: 400 bad input, 404 not found, 409 not allowed in the current state.
PATCH changes only the fields sent.

| Method and path | Body | Returns |
| --- | --- | --- |
| GET, POST `/projects` | name, description?, style?, aspect?, language? | Project |
| GET, PATCH `/projects/{id}` | same fields | Project |
| GET `/projects/{id}/items?kind=` | | LibraryItem[] |
| POST `/projects/{id}/items` | kind, name, parent_id?, description?, rules? | LibraryItem (version 1, draft) |
| GET, PATCH `/items/{id}` | name?, parent_id?, description?, rules?, note? | LibraryItem. A content change to an approved item starts a new draft that copies its files |
| GET `/items/{id}/versions` | | ItemVersion[], newest first |
| POST `/items/{id}/files` | multipart: `file`, `role` | LibraryItem |
| DELETE `/items/{id}/files/{fileId}` | | LibraryItem |
| POST `/items/{id}/approve` | | LibraryItem. 409 without a description |
| POST `/items/{id}/generate` | role, prompt?, priority?, run_after? | Job. The casting agent makes a reference picture and adds it to the draft |
| GET, POST `/projects/{id}/episodes` | title, synopsis? | Episode |
| GET, PATCH `/episodes/{id}` | title?, synopsis? | Episode |
| GET, POST `/episodes/{id}/scenes` | title, description? | Scene |
| GET, PATCH `/scenes/{id}` | title?, description? | Scene |
| POST `/scenes/{id}/write` | brief, shots?, priority?, run_after? | Job. The writer adds draft shots |
| GET, POST `/scenes/{id}/shots` | title, spec?, item_ids? | Shot |
| GET, PATCH `/shots/{id}` | title?, spec?, item_ids? | Shot. Items new to the shot are pinned at their approved version; the others keep the version they have. 409 while the shot is working |
| POST `/shots/{id}/update-refs` | | Shot, re-pinned to the newest approved versions |
| POST `/shots/{id}/run` | priority?, run_after? | Job[]. 409 while the shot is working |
| POST `/scenes/{id}/run` | priority?, run_after? | Job[] for every draft or needs_you shot |
| GET `/shots/{id}/takes` | | Take[], newest first |
| POST `/takes/{id}/approve` | | Shot. 409 while the shot is working, as for reject |
| POST `/takes/{id}/reject` | reason | Job[]. Starts a new take that changes one thing |
| GET `/jobs?project_id=&shot_id=&item_id=&status=&limit=` | | Job[], newest first |
| GET `/jobs/{id}` | | Job |
| PATCH `/jobs/{id}` | priority?, run_after? | Job. Only while waiting, ready or paused |
| POST `/jobs/{id}/{pause,resume,cancel,retry}` | | Job. Cancel also cancels the jobs that depend on it |
| GET `/queue` | | QueueState |
| POST `/queue/{pause,resume}` | | QueueState. Running jobs finish |
| GET, POST `/pools`; PATCH, DELETE `/pools/{id}` | name, slots | Pool |
| GET, POST `/models`; PATCH, DELETE `/models/{id}` | Model fields except id | Model |
| POST `/models/{id}/test` | | `{ok, detail, ms}` |
| GET `/agents`; PATCH `/agents/{role}` | model_id?, instructions?, max_attempts? | Agent |
| GET `/projects/{id}/agents` | | AgentOverride[] |
| PUT `/projects/{id}/agents/{role}` | model_id, instructions (null = inherit) | AgentOverride |
| GET `/files/{id}` | | the file, with range support |
| GET `/events` | | Server-sent events; `data:` is a ChangeEvent. Refetch what changed |

A take's `check` job, if the project has a checker, has a `CheckOutput` as its `output`: the measured numbers and what they led to. Its findings are also on the take, with source `checker`.

An agent only accepts a model with the capability it `needs` (400 otherwise).
API keys are never sent or stored: `options.api_key_env` names an environment variable on the server.

## Checks service

The `checks` adapter talks to the service in [`checks`](../checks). Another service can take its place if it answers the same way.

`GET /health` returns `{"ok": true, "checks": ["faces", ...]}` once the models are loaded.

`POST /check` is multipart, with a `Content-Length`:

| Field | What |
| --- | --- |
| `video` | the take |
| `spec` | `{"people": [{"name", "faces": 2, "voice": true}], "lines": [{"person": 0, "text"}], "language": "English"}`. `faces` is how many pictures follow, `person` is an index in `people`, and lines are in shot order |
| `face_<i>_<n>` | picture `n` of person `i`, both from 0 |
| `voice_<i>` | voice sample of person `i` |

It returns `{"measured": {...}, "findings": [{"code", "severity", "detail"}]}`. Errors are `{"error"}`: 400 bad form or spec, 411 no length, 413 too large, 422 a file that can't be read.

| Code | Fails when | Warns when |
| --- | --- | --- |
| `F-FACE` | the median likeness to the pictures is under 0.363 | the face is never recognisable, or no picture shows one |
| `F-COUNT` | more faces are visible at once than the shot has people | |
| `F-WORDS` | the words differ from the script, or somebody speaks in a shot without lines | |
| `F-TAIL` | | speech ends under 0.2 s before the clip does |
| `F-VOICE` | likeness to the sample is under 0.25 | it is 0.25 to 0.35, or the sample is too short |
| `F-FREEZE` | over 12 frames in a row are identical, the last second aside | |
| `F-BLACK` | a frame is black | |
| `F-CUT` | the picture cuts | |

The adapter itself adds `F-MEDIA`, a warning, when the take is one of the practice model's stills.
