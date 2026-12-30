# Architecture

Local AI video production: agents do the steps, a queue runs them, a library keeps everything consistent.

## Rules

1. **Shots point to library items.** Characters, outfits, jewellery, props, places and voices are described once, in the project library. A shot pins exact approved versions.
2. **Agents and models are separate.** An agent is a role with instructions. Which model it uses is a setting, studio-wide or per project.
3. **Nothing approves its own work.** The reviewer never sees the prompt. It describes what is there, and plain code compares that with the shot. Only a person approves a take.
4. **One change per retry, three takes at most.** Then the shot is marked `needs_you`.
5. **A project is one folder.** `projects/<slug>/` has its files and a readable `project.json` with the library, episodes, shots and exports.

## Flow of one shot

`prompt` (code) → `render` (renderer) → `review` (reviewer, blind) + `rules` (rule_checker) + `check` (checker, measures) → `decide` (code) → person approves

A failed `decide` starts a new take through `repair`, which picks one change. If the only failures are wrong words, a wrong voice or a freeze, the wording was fine, so only the seed changes and no model is asked. Nothing in this flow is hidden: each step is a job with its input and output stored.

## Measured checks

The `check` job sends the take, the script, the characters' pictures and the voice samples to the service in `checks/`. The service compares faces (YuNet and SFace), words (Whisper) and voices (WeSpeaker), and looks for freezes, black frames and cuts. Before the sound is laid under a take, the service also compares each phrase of the recording with the lips (MediaPipe), and a phrase that the mouth says later moves there, with its captions. It uses the CPU only and does one check at a time. Codes and limits are in [API](API.md#checks-service).

A project whose checker has no model gets no `check` job, and its takes are only reviewed.

## Sets

A set is JSON: a room, openings, furniture from presets and plain shapes, lights, named marks for people and named cameras. The model never writes code that runs. `sets/setcode.py` checks the JSON against `sets/schema.json` and the geometry (nothing through a wall, no camera in a cupboard), and `sets/render.py` builds it. The set belongs to an item version, so a shot that pins the version keeps its set.

A shot with a `staging`, whose pinned place has a set, gets a `set_render` job before the render. Its picture goes to the video model as the last reference picture. The prompt says that only the layout and the camera angle count, and that the plain surfaces and mannequins are stand-ins. With `motion` the job makes a clip of the same size and number of frames as the take, which goes in as `<Video 1>` instead.

Stills use Cycles with real light, and clips use Workbench, which is flat but over 50 times faster. Rendered files are named after a hash of the request, in `projects/<slug>/sets`. They can be deleted at any time while no take is working.

## Export

One `export` job (plain code, ffmpeg) turns the approved takes of an episode into one video, hard cuts only.

1. Each take becomes a segment with the project's frame size, 24 fps and 48 kHz stereo, and an exact number of frames and samples, so picture and sound can't drift apart. The sound is measured, then set to -16 LUFS (peaks at -1.5 dBTP) with a 20 ms fade at both ends. A clip below -40 LUFS keeps its level: raising it would only raise noise. Stills from the practice model last as long as their shot.
2. Captions are drawn while a segment is made, so the picture is still encoded only once. A line is split into phrases of up to four words, spread over its time by the number of characters. A phrase that would show for less than 0.35 s joins its neighbour. In an upright video the text stays above the bottom fifth and off the right edge, where the apps put their buttons.
3. The segments are joined without encoding the picture again (H.264 CRF 16), and the sound is encoded once (AAC 256k).
4. A chosen track is cut or looped to the length of the episode and set to -30 LUFS. The sound of shots with lines pushes it down by about 8 dB while someone speaks (attack 80 ms, release 500 ms). The voices set the level of the mix at -16 LUFS. Measured over a whole episode with long pauses, the number can be up to 3 LU lower, because quiet music then counts too. A limiter at four times the sample rate keeps true peaks under -1.5 dBTP. An episode without any sound gets its music at -16 LUFS.

It works in `data/tmp`, which is emptied at every start. An interrupted export starts from the beginning. An export's status is read from its job, so the two can't disagree.

## Music

A track belongs to an episode and takes two jobs. `score` uses the Chat agent's model with the Composer's instructions to choose style, instruments, tempo, key and mood from the story and the user's brief. Code writes the caption from that, so "instrumental, no vocals" is always in it. `music` renders the caption. A track's status is read from its second job. An export fixes its track when it is queued, like its takes.

## Deleting

Rows go in one transaction, together with the finished jobs that point at them. After the commit the files move to `data/trash/<time>/` under the path they had. A file that several item versions share stays until the last one is gone. To free the space, empty that folder by hand.

## Queue

A job is `waiting` until its dependencies succeed, then `ready`. The scheduler starts ready jobs by priority, then age, when `run_after` has passed and the model's pool has a free slot. Among equal priorities it prefers the model a pool already has loaded, because loading a video model takes minutes. State is in SQLite: jobs that were running when the server stopped go back to `ready`.

## Adapters

`openai` (vLLM and similar), `comfyui` (workflow file plus bindings, see `workflows/`), `checks` (the measuring service), `sets` (the Blender service), `fake` (no GPU, for tests and trying the GUI).

## Known limits

There is no login, so the server listens on 127.0.0.1 unless told otherwise. A card that stops answering is taken out of use and its job moves to another one; nothing restarts the machine by itself.

Sets:

- The reference clip has not been tried on a real ComfyUI server yet, so `motion` is off unless a shot asks for it.
- Previews don't go through the queue. The service renders one thing at a time, so they wait for a running clip.

Checks:

- Any difference in words fails a take. A name that Whisper spells another way, such as Eva and Ava, fails every take, and then a person has to approve it.
- The speaker model learned from English voices, and its limits were set on women's voices. Other languages use the multilingual Whisper model, which has not been tried on real takes.
- Numbers can't be compared as words in a few languages, such as Chinese.
