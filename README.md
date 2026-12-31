# video-framework

Makes AI short dramas on your own hardware. Agents write, render and review each shot, a job queue runs them in parallel, and a project library keeps characters, clothes, jewellery and places the same in every episode.

## Run it

Needs Go 1.27, Node 22 and `ffmpeg` with `ffprobe` and libx264.

```sh
make run        # then open http://127.0.0.1:8080
```

It starts with a practice model that needs no GPU, so you can try everything first. The practice model makes placeholder pictures and fails the first take on purpose, to show the repair step.

There is no login. The server listens on 127.0.0.1 only; put your own access control in front before you change `-addr`.

## From an idea to a post

1. Make a project and an episode, and choose **Plan from an idea**. The writer makes an outline with a secret and turning points, a script editor criticises it, and the library gets drafts of people, clothes, voices, places and props with first pictures.
2. Look at the drafts in the library. **Make sheet** adds the missing views, **Make voice** another voice. Approve what you like.
3. **Write shots** in each scene. A shot is one clip with several cuts. Change them by hand, pick a camera move, or tell an agent in the panel on the right what you want.
4. **Run episode** as storyboard, then as draft, and at last as final. Ask for several takes when you want a choice. Approve one take of every shot.
5. Or press **Finish episode** and let the studio do the rest: it makes and checks every shot, compares them with each other, repairs what is wrong, and checks the finished film. By hand: **Compose** music, **Export** the episode, and make its **Posting kit**: titles, texts, hashtags and covers.

## Use real models

Under **Agents and models**:

1. Add a pool for each GPU or server. Slots are how many jobs it takes at once: 1 for a video model.
2. Add the models.
3. Point each agent to a model. A project can override this.

| Agent | Needs | Tested with |
| --- | --- | --- |
| Renderer | `comfyui`, model `h3-full` (20 steps with the Realism People add-on, best), or `h3-reference-video` (8 steps, quicker) | MiniMax H3, Radeon AI PRO R9700 |
| Casting | `comfyui`, model `h3-image` | MiniMax H3 Image, same card |
| Casting (choice) | `comfyui`, model `qwen-image` | Qwen-Image-2.1, makes and edits pictures, up to 10 references |
| Draft renderer | `comfyui`, model `h3-draft` (8 steps, small) | Same card |
| Sound | `comfyui`, model `h3-foley` | Same card. Makes the sound from the finished picture |
| Composer | `comfyui`, model `ace-music`, capability Music | ACE Music v1 Flash, same card |
| Voice | `openai`, Qwen3-TTS Base in vLLM-Omni | DGX Spark |
| Voice designer | `openai`, Qwen3-TTS VoiceDesign in vLLM-Omni | DGX Spark |
| Checker | `checks`, the service in `checks/` | CPU, about 5 s for a 5 s take on 2 cores |
| Set renderer | `sets`, the service in `sets/` | Blender 5.3.1 on 2 CPU cores: about 25 s for a full still, 30 s for a 5 s clip |
| Writer, Reviewer, Rule checker, Repair, Chat, Set builder | `openai`, any vLLM server; vision for all but the writer and repair | Qwen4-35B-A3B FP8, DGX Spark |

The base URL of an `openai` model includes `/v1`. To switch off the thinking of Qwen 4, set its options to `{"request": {"reasoning_effort": "none"}}`; for Qwen 3 it is `{"request": {"chat_template_kwargs": {"enable_thinking": false}}}`.

### Measure every take

The checker compares faces, spoken words and voices with the library and the script. It needs no GPU, about 2 GB of memory, and 1 GB of disk for models, which the image build downloads.

```sh
docker build -t studio-checks checks
docker run -d --name studio-checks --restart unless-stopped -p 127.0.0.1:8090:8090 studio-checks
```

Then add a model with the adapter `checks`, the address `http://127.0.0.1:8090` and the capability Measure, and point the Checker to it. Until you do, takes are reviewed but not measured. The service has no login, so keep its port private.

### Give places a 3D set

A set is a simple 3D copy of a place, stored as data with the place in the library. Every shot that uses it gets the same room, furniture and camera positions. The set builder writes it from the description and pictures of the place, and Blender renders it on the CPU, without a screen or a GPU.

```sh
docker build -t studio-sets sets
docker run -d --name studio-sets --restart unless-stopped -p 127.0.0.1:8091:8091 studio-sets
```

Then add a model with the adapter `sets`, the address `http://127.0.0.1:8091` and the capability Set, and point the Set renderer to it. Point the Set builder to a vision model. The service has no login, so keep its port private.

On the page of a place, choose **Build set** and approve the version. In a shot that uses the place, choose a camera and where people stand under **Staging**. [`sets/examples/kitchen.json`](sets/examples/kitchen.json) shows the format.

Another ComfyUI model needs only a new file in `workflows/`.

## Finish an episode

Approve a take of every shot, then choose **Export episode** on the episode page. The video is in `data/projects/<name>/episodes`, and the page has a player and a download link.

**Captions** are in the picture unless you switch them off. An `.srt` file with the same words lies next to the video, for YouTube. The times come from the Voice agent's recording, or from the words the Checker heard. The font, Noto Sans Bold, has Latin, Greek and Cyrillic letters. Lines in other scripts get no captions.

**Music**: choose **Compose** on the episode page. The Chat agent's model reads the story and your brief, and the Composer makes an instrumental track. The first track is used by itself. With several, choose one. Exports keep it quiet, and quieter still while someone speaks.

For the Composer, put `ace_music_v1_flash_int8_convrot.safetensors` (6.9 GB, from [Comfy-Org/ACE-Music-V1-Flash](https://huggingface.co/Comfy-Org/ACE-Music-V1-Flash)) in ComfyUI's `models/checkpoints`. Add a model with the adapter `comfyui`, the model `ace-music` and the capability Music, and point the Composer to it.

Deleted projects, episodes, shots and items leave their files in `data/trash`. Empty that folder yourself when you need the space.

## Where things are

| Path | What |
| --- | --- |
| `internal/pipeline` | what each agent does, the prompt builder and the pass/fail rules |
| `internal/pipeline/export.go` | joins the shots of an episode with ffmpeg |
| `internal/pipeline/captions.go`, `fonts` | captions and their font |
| `internal/pipeline/music.go` | composing music, and mixing it under an episode |
| `internal/queue`, `internal/store/jobs.go` | running jobs, and choosing the next one |
| `internal/adapter` | model servers |
| `checks` | Python service that measures faces, words, voices, freezes, black frames and cuts |
| `sets` | Python service that builds sets in Blender and renders stills, depth and clips |
| `internal/store` | database, library versions, project folders |
| `internal/api` | HTTP API |
| `web` | React GUI |
| `data/projects/<name>` | everything that belongs to one project |

[Architecture](docs/ARCHITECTURE.md) · [API](docs/API.md)

## Test

```sh
make test
```

The checks service has its own tests. Without the two variables they skip the models and the real takes.

```sh
cd checks
pip install -r requirements-dev.txt
CHECKS_MODELS=models CHECKS_MEDIA=/path/to/example/takes pytest
```

So does the sets service. They render for real, in about 15 s.

```sh
cd sets
pip install -r requirements-dev.txt
pytest
```

Backups: start the server with `-backup` and a folder on another disk. See [BACKUP](docs/BACKUP.md). What we took from other projects is in [LEARNED](docs/LEARNED.md).
