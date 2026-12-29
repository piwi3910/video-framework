# Architecture

Local AI video production: agents do the steps, a queue runs them, a library keeps everything consistent.

## Rules

1. **Shots point to library items.** Characters, outfits, jewellery, props, places and voices are described once, in the project library. A shot pins exact approved versions.
2. **Agents and models are separate.** An agent is a role with instructions. Which model it uses is a setting, studio-wide or per project.
3. **Nothing approves its own work.** The reviewer never sees the prompt. It describes what is there, and plain code compares that with the shot. Only a person approves a take.
4. **One change per retry, three takes at most.** Then the shot is marked `needs_you`.
5. **A project is one folder.** `projects/<slug>/` has its files and a readable `project.json`.

## Flow of one shot

`prompt` (code) → `render` (renderer) → `review` (reviewer, blind) + `rules` (rule_checker) + `check` (checker, measures) → `decide` (code) → person approves

A failed `decide` starts a new take through `repair`, which picks one change. If the only failures are wrong words, a wrong voice or a freeze, the wording was fine, so only the seed changes and no model is asked. Nothing in this flow is hidden: each step is a job with its input and output stored.

## Measured checks

The `check` job sends the take, the script, the characters' pictures and the voice samples to the service in `checks/`. The service compares faces (YuNet and SFace), words (Whisper) and voices (WeSpeaker), and looks for freezes, black frames and cuts. It uses the CPU only and does one check at a time. Codes and limits are in [API](API.md#checks-service).

A project whose checker has no model gets no `check` job, and its takes are only reviewed.

## Queue

A job is `waiting` until its dependencies succeed, then `ready`. The scheduler starts ready jobs by priority, then age, when `run_after` has passed and the model's pool has a free slot. Among equal priorities it prefers the model a pool already has loaded, because loading a video model takes minutes. State is in SQLite: jobs that were running when the server stopped go back to `ready`.

## Adapters

`openai` (vLLM and similar), `comfyui` (workflow file plus bindings, see `workflows/`), `checks` (the measuring service), `fake` (no GPU, for tests and trying the GUI).

## Known limits

There is no login, so the server listens on 127.0.0.1 unless told otherwise.

Checks:

- Any difference in words fails a take. A name that Whisper spells another way, such as Eva and Ava, fails every take, and then a person has to approve it.
- The speaker model learned from English voices, and its limits were set on women's voices. Other languages use the multilingual Whisper model, which has not been tried on real takes.
- Numbers can't be compared as words in a few languages, such as Chinese.
