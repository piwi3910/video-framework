# video-framework

Makes AI short dramas on your own hardware. Agents write, render and review each shot, a job queue runs them in parallel, and a project library keeps characters, clothes, jewellery and places the same in every episode.

## Run it

Needs Go 1.27, Node 22 and `ffmpeg` with `ffprobe` and libx264.

```sh
make run        # then open http://127.0.0.1:8080
```

It starts with a practice model that needs no GPU, so you can try everything first. The practice model makes placeholder pictures and fails the first take on purpose, to show the repair step.

There is no login. The server listens on 127.0.0.1 only; put your own access control in front before you change `-addr`.

## Use real models

Under **Agents and models**:

1. Add a pool for each GPU or server. Slots are how many jobs it takes at once: 1 for a video model.
2. Add the models.
3. Point each agent to a model. A project can override this.

| Agent | Needs | Tested with |
| --- | --- | --- |
| Renderer | `comfyui`, model `h3-reference-video` | MiniMax H3, Radeon AI PRO R9700 |
| Casting | `comfyui`, model `h3-image` | MiniMax H3 Image, same card |
| Writer, Reviewer, Rule checker, Repair | `openai`, any vLLM server; vision for the two checkers | Qwen3.6-35B |

The base URL of an `openai` model includes `/v1`. To switch off a Qwen model's thinking, set its options to `{"request": {"chat_template_kwargs": {"enable_thinking": false}}}`.

Another ComfyUI model needs only a new file in `workflows/`.

## Finish an episode

Approve a take of every shot, then choose **Export episode** on the episode page. The video is in `data/projects/<name>/episodes`, and the page has a player and a download link.

Deleted projects, episodes, shots and items leave their files in `data/trash`. Empty that folder yourself when you need the space.

## Where things are

| Path | What |
| --- | --- |
| `internal/pipeline` | what each agent does, the prompt builder and the pass/fail rules |
| `internal/pipeline/export.go` | joins the shots of an episode with ffmpeg |
| `internal/queue`, `internal/store/jobs.go` | running jobs, and choosing the next one |
| `internal/adapter` | model servers |
| `internal/store` | database, library versions, project folders |
| `internal/api` | HTTP API |
| `web` | React GUI |
| `data/projects/<name>` | everything that belongs to one project |

[Architecture](docs/ARCHITECTURE.md) · [API](docs/API.md)

## Test

```sh
make test
```
