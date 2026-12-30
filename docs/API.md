# API

JSON over HTTP under `/api`. Types: [`web/src/api/types.ts`](../web/src/api/types.ts).
Lists return plain arrays. Creates return 201 and the object. Deletes return 204.
Errors return `ApiError`: 400 bad input, 404 not found, 409 not allowed in the current state.
PATCH changes only the fields sent.

| Method and path | Body | Returns |
| --- | --- | --- |
| GET, POST `/projects` | name, description?, style?, aspect? (`9:16` by default, `16:9` or `1:1`), language? | Project |
| GET, PATCH `/projects/{id}` | same fields | Project |
| DELETE `/projects/{id}?confirm=<slug>` | | 204. 400 unless `confirm` is the project's slug |
| GET `/projects/{id}/items?kind=` | | LibraryItem[] |
| POST `/projects/{id}/items` | kind, name, parent_id?, description?, rules? | LibraryItem (version 1, draft) |
| GET, PATCH `/items/{id}` | name?, parent_id?, description?, rules?, note? | LibraryItem. A content change to an approved item starts a new draft that copies its files |
| DELETE `/items/{id}` | | 204. 409 while a shot pins it or other items belong to it |
| GET `/items/{id}/versions` | | ItemVersion[], newest first |
| POST `/items/{id}/files` | multipart: `file`, `role` | LibraryItem |
| DELETE `/items/{id}/files/{fileId}` | | LibraryItem |
| POST `/items/{id}/approve` | | LibraryItem. 409 without a description |
| POST `/items/{id}/generate` | role, prompt?, priority?, run_after? | Job. The casting agent makes a reference picture and adds it to the draft |
| POST `/items/{id}/set/build` | note?, priority?, run_after? | Job. The set builder makes the 3D set of a place. With a note it changes the set that is there |
| PUT `/items/{id}/set` | set (null removes it) | LibraryItem. 400 with the reason when the sets service refuses it. An approved item gets a new draft |
| POST `/items/{id}/set/preview` | camera, version_id? | AssetFile, at half size. Answers when it is rendered |
| POST `/shots/{id}/staging/preview` | staging | AssetFile, as above. The staging doesn't have to be saved |
| GET `/projects/{id}/set-files/{name}` | | a rendered still or clip |
| GET, POST `/projects/{id}/episodes` | title, synopsis? | Episode |
| GET, PATCH `/episodes/{id}` | title?, synopsis? | Episode |
| DELETE `/episodes/{id}` | | 204, with its scenes, shots, takes and exports |
| GET `/episodes/{id}/exports` | | Export[], newest first |
| POST `/episodes/{id}/exports` | include_unapproved?, captions?, music?, priority?, run_after? | Export, and one job of type `export`. 409 while a shot has no approved take. With `include_unapproved` those shots use their newest take with a video, and shots without one are listed in `missing`. `captions` is true by default. `music` is true by default when a track is chosen, and asking for it without one gives 409 |
| GET `/episodes/{id}/music` | | Music[], newest first |
| POST `/episodes/{id}/music` | brief?, seconds? (10 to 600, by default the planned length of the episode and 2 s more), priority?, run_after? | Music, and two jobs, `score` and `music`. 409 while the Composer or Chat agent has no model |
| POST `/music/{id}/choose` | | Music. Exports use this track from now on |
| DELETE `/music/{id}` | | 204. 409 while its jobs or an export that uses it aren't finished |
| GET, POST `/episodes/{id}/scenes` | title, description? | Scene |
| GET, PATCH `/scenes/{id}` | title?, description? | Scene |
| DELETE `/scenes/{id}` | | 204, with its shots and takes |
| POST `/episodes/{id}/plan` | idea, seconds? (15 to 180, usually 60) | Job. The writer turns the idea into scenes and into library drafts of characters, clothes, voices, places and props, each with a first picture. 409 when the episode has scenes |
| POST `/scenes/{id}/write` | brief, shots?, priority?, run_after? | Job. The writer adds draft shots |
| GET, POST `/scenes/{id}/shots` | title, spec?, item_ids? | Shot |
| GET, PATCH `/shots/{id}` | title?, spec?, item_ids? | Shot. Items new to the shot are pinned at their approved version; the others keep the version they have. 409 while the shot is working |
| DELETE `/shots/{id}` | | 204, with its takes, also an approved one |
| POST `/shots/{id}/update-refs` | | Shot, re-pinned to the newest approved versions |
| POST `/shots/{id}/run` | priority?, run_after?, quality?, takes? (1 to 4, to choose from) | Job[]. 409 while the shot is working |
| POST `/scenes/{id}/run` | priority?, run_after? | Job[] for every draft or needs_you shot |
| GET `/shots/{id}/takes` | | Take[], newest first |
| DELETE `/takes/{id}` | | 204. 409 for the approved take |
| POST `/takes/{id}/approve` | | Shot. 409 while the shot is working, as for reject |
| POST `/takes/{id}/sound` | | Job. Makes the sound of a finished final take again. The picture stays as it is |
| POST `/takes/{id}/reject` | reason | Job[]. Starts a new take that changes one thing |
| GET `/jobs?project_id=&shot_id=&item_id=&status=&limit=` | | Job[], newest first |
| GET `/jobs/{id}` | | Job |
| PATCH `/jobs/{id}` | priority?, run_after? | Job. Only while waiting, ready or paused |
| POST `/jobs/{id}/{pause,resume,cancel,retry}` | | Job. Cancel also cancels the jobs that depend on it |
| GET `/queue` | | QueueState |
| POST `/queue/{pause,resume}` | | QueueState. Running jobs finish |
| POST `/items/{id}/generate` with `role` `audio` | prompt: the words | Job. Makes a voice from the description of a voice item |
| POST `/items/{id}/sheet` | | Jobs for the views that are missing, each made from the ones before |
| GET `/moves` | | Camera moves and effects with wording that works |
| GET, POST `/episodes/{id}/posting` | | `{posting, job}`; texts and covers for YouTube, TikTok and Instagram |
| GET, POST `/backup`; GET `/backup/db`, `/backup/files` | | The last backup; POST starts one now |
| GET, POST `/pools`; PATCH, DELETE `/pools/{id}` | name, slots, problem | Pool. `problem` says why a card gets no jobs; set it to "" to use the card again |
| GET, POST `/models`; PATCH, DELETE `/models/{id}` | Model fields except id | Model |
| POST `/models/{id}/test` | | `{ok, detail, ms}` |
| GET `/agents`; PATCH `/agents/{role}` | model_id?, instructions?, max_attempts? | Agent |
| GET `/projects/{id}/agents` | | AgentOverride[] |
| PUT `/projects/{id}/agents/{role}` | model_id, instructions (null = inherit) | AgentOverride |
| GET `/files/{id}` | | the file, with range support |
| GET `/events` | | Server-sent events; `data:` is a ChangeEvent. Refetch what changed |

An export fixes its takes when it is queued. Its `status` follows its job (`job_id`): cancel, retry and progress go through `/jobs`.
`duration_s` and the shots' times are planned until it is done. `outdated` means that the same export would now use other takes, or that another track was chosen; it is only worked out for exports up to and including the newest finished one.

`subtitles` is the `.srt` file. `uncaptioned` lists shots whose lines have no captions, and the job's output has the reasons under `without_captions` and the levels of the mix under `music`.

Every DELETE answers 409 with the reason while something that isn't finished (a job or an export) still needs what is being deleted.
It also deletes the finished jobs of what is gone. Media moves to `trash/<time>/` in the data folder; nothing empties that folder.

A take's `check` job, if the project has a checker, has a `CheckOutput` as its `output`: the measured numbers and what they led to. Its findings are also on the take, with source `checker`.

An agent only accepts a model with the capability it `needs` (400 otherwise).
API keys are never sent or stored: `options.api_key_env` names an environment variable on the server.

## Checks service

The `checks` adapter talks to the service in [`checks`](../checks). Another service can take its place if it answers the same way.

`POST /lips` takes `video`, `speech` (the recorded lines) and `spec` (`{"cuts": [0, 4]}`) and returns `{"phrases": [{"start", "end", "to", "open", "off"}]}`: when each phrase is said in the recording, where the lips say it, and `off` when the mouth stays closed and nothing near fits. That becomes `F-LIPS`.

`GET /health` returns `{"ok": true, "checks": ["faces", ...]}` once the models are loaded.

`POST /check` is multipart, with a `Content-Length`:

| Field | What |
| --- | --- |
| `video` | the take |
| `spec` | `{"people": [{"name", "faces": 2, "voice": true}], "lines": [{"person": 0, "text"}], "language": "English"}`. `faces` is how many pictures follow, `person` is an index in `people`, and lines are in shot order |
| `face_<i>_<n>` | picture `n` of person `i`, both from 0 |
| `voice_<i>` | voice sample of person `i` |

It returns `{"measured": {...}, "findings": [{"code", "severity", "detail"}]}`. `measured.words` is `[{"word", "start", "end"}]`, in seconds, and gives captions their times when a take has no recorded voice. Errors are `{"error"}`: 400 bad form or spec, 411 no length, 413 too large, 422 a file that can't be read.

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

## Sets service

The `sets` adapter talks to the service in [`sets`](../sets). Errors are `{"error"}`: 400 for a set or request with a mistake, 413 over 1 MB, 500 when Blender fails.

| Request | Body | Answer |
| --- | --- | --- |
| GET `/health` | | `{"ok": true, "renders": [...]}` |
| GET `/schema` | | the JSON Schema of a set, for a language model to fill |
| POST `/check` | `set` | `{"ok": true}` |
| POST `/fit` | `set` | the set with small mistakes repaired: what sticks out is moved back into the room |
| POST `/still` | `set`, `camera` (a name or a camera), `width`, `height`, `actors`?, `pass`? (`color`, `depth`) | PNG. In a depth picture near is white |
| POST `/clip` | the same with `frames` (17k+5, at most 362), without `pass` | MP4 at 24 fps, without sound |

An actor is `{"name", "mark", "color", "facing"?, "height"?, "path"?}`. `facing` is `camera`, another actor, or something in the set. `path` lists the marks to walk to.

A shot's `staging` is in its `spec`: `{"camera", "custom_camera"?, "actors": [{"item_id", "mark", "facing", "height"?, "path"?}], "motion"}`. It is ignored while no pinned place has a set. A run answers 400 when the staging names something that the set doesn't have, and 409 when the Set renderer has no model.

## Talking to agents

| Request | Body | Answer |
|---|---|---|
| GET `/projects/{id}/chat/{agent}/{targetId}` | | Message[], oldest first. The target is an episode, a shot or a library item |
| POST `/projects/{id}/chat` | form: `agent`, `target` (`episode`, `shot`, `item`), `target_id`, `text`, `marks`?, `picture`?, `marked`? | the comment and an answer that is still `thinking`. `marked` is the picture with the user's marks drawn on it |
| POST `/messages/{id}/apply` | `quality`? | Message. Does everything the message proposes, or nothing. With a quality, every shot that changed gets a new take |
| POST `/episodes/{id}/run` | `quality`, `priority`?, `run_after`? | Job[]. Skips shots that already have an unchanged take of this quality |

The Chat agent's model answers for all agents. Runs take a `quality`: `storyboard` is a still by the casting model, `draft` a small clip by the draft renderer, `final` the full render with all checks. Storyboards and drafts get priority 10. Only a final take can be approved.

## Finishing an episode

| Request | Body | Answer |
|---|---|---|
| POST `/episodes/{id}/finish` | `replace_approved`? | Finish. 409 while it works already, or when an agent has no model |
| GET `/episodes/{id}/finish` | | `{finish}`, or null when it never started |
| POST `/episodes/{id}/finish/stop` | | Finish. Jobs that run end, and nothing new starts |
| POST `/takes/{id}/watch` | | Job. Compares a finished take with its text once more |
| POST `/episodes/{id}/continuity` | `takes`? | Job. Compares shots with each other |

A Finish has `status` (`working`, `done`, `stopped`), `step`, `fixed` (found and repaired) and `open` (still wrong after every try). The loop:

1. Drafts. Each is compared with its text (`watch`): what happens is first described without the text, then compared, and a miss that the story needs gets a second look. A shot with a mistake is reworded and drafted again, at most 3 times. Then all shots are compared with each other (`continuity`): clothes, faces, things and rooms by the reviewer, brightness by measuring.
2. Finals, with the same checks and all the others. At most 2 runs of 3 takes per shot. Good ones are approved. A shot that doesn't fit to its neighbours is made again once.
3. Music, export, and the check of the finished file (`film_check`): words, whether they are heard where the lips say them, lines at least 8 dB above the rest, captions, size, length and peaks. Bad sound is made again, at most twice.
4. The posting kit.

Takes that the user approved are only replaced with `replace_approved`. `W-ACTION` and `W-LOOK` fail a final when the story needs what is missing. `W-LIGHT` only warns, because light is judged by comparing shots.

## Voices

If the Voice agent has a model and every speaker has a voice sample, a `voice` job speaks the lines before the render. The lips follow that recording, and the take keeps its sound. The shot gets longer when the lines need it. A rule on the voice item that starts with `The sample says:` gives the words of the sample, which makes the copy closer.

If the Sound agent has a model, a final take gets a `sound` job after the render. The model watches the finished picture, so a sound starts when its cause is seen. Other sound is muted while a recorded line is spoken, because the model mumbles along with moving lips. The take's video is replaced by one with this sound.

If the Upscaler agent has a model, approving a take queues an `upscale` job. The take keeps its own file and gets `upscaled` beside it, which exports use. An export waits for upscaling that is under way.

## Cuts

A shot can hold 2 to 6 `cuts` in its `spec`: `[{"seconds", "framing", "camera", "action"}]`. The model makes them in one clip, so faces, light and room stay the same. `duration_s` is then their sum, `action` sums the shot up, and a dialogue line says its `cut` (from 1). When lines need more time, the voice step moves the cuts and the prompt follows.
