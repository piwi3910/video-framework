# What we took from other projects

Read on 30 December 2026. We use their ideas and measurements, not their code.

| From | What we use |
| --- | --- |
| [shuohao-skills](https://github.com/eternityspring/shuohao-skills), [short-drama-production](https://github.com/suihe1/short-drama-production) | One generation is a clip of up to 15 s with 3 to 5 timed cuts. The six-part H3 prompt with a line per cut. Story, look, script and shots are separate steps with a human approval between them. What can be counted is checked in code and sent back to the model. The first picture of an episode moves. Only everyday actions |
| [Toonflow](https://github.com/HBAI-Ltd/Toonflow-app) | Which framing carries which information, feelings as visible body language, people keep their side of the picture |
| [ArcReel](https://github.com/ArcReel/ArcReel), [waoowaoo](https://github.com/waooAI/waoowaoo) | A voice is made from a description, heard first, and only then becomes the reference of a character |
| [Imagination Studio](https://github.com/Keys-Wasserman/Imagination-Studio-by-keys-Wasserman) | Sound made for the finished picture. A described voice next to its sample. Memory checked before a job loads |
| [ComfyUI-MiniMax-H3-Guide](https://github.com/ethanfel/ComfyUI-MiniMax-H3-Guide) | Sound from a locked picture with H3 itself |
| [Qwen3-TTS](https://github.com/QwenLM/Qwen3-TTS) | Design a voice, then clone it for every line |

To take over next: two takes of a cut to choose from, a head-and-shoulders picture beside the full-length one for two people in one picture (one collage per person makes the model draw extra people), and a posting kit.

## The painted look

H3 makes smooth, plastic skin by itself. Others fixed it, and we do the same:

- fal's Realism People add-on (`h3-realism-people-t2v-i2v-r2v.safetensors` in `models/loras`) at 0.75, in finals and drafts. Above 0.8 it is too much.
- Finals: 20 steps, `res_multistep` with `beta`, 768x1344. Drafts: the 8-step v1.1 speed-up at 0.85, no longer the 4-step one.
- No upscaling model by default. It makes skin oily. The export enlarges and adds light grain.
- Style text names a camera and one light and never says photorealistic. Skin wording is only added to shots with people.

## Prompt guides

Read: minimax-h3.com, buzzy.now, fal.ai and mage.space. They agree with the six sections, timed cuts, one camera move and feelings as body language that the app already uses. Added from them:

- The look comes first, before `[Shot 1]`, and starts with the kind of picture ("Live-action, cinematic").
- One take says "One continuous shot with no cuts". Exclusions are plain sentences at the end: no subtitles, text or watermarks, and no over-smoothed skin.
- Each cut shows something new. A camera move is said in plain words: shotsmith measured that "small" does nothing, and that "large" and "fast" spoil the move. The last cut says in what position it ends.
- Magic is written as something physical.
- Next to take over: the tested camera moves of loopforge0/shotsmith as a list to pick from, and shisa84/ComfyUI-H3LookSheets, which makes front and back views of a person from one photo of the face and one of the clothes.

## From our own first story

- The plain wall of reference photos turned up in close-ups. Now the prompt says that it isn't used and where everything happens, and each cut names what is behind the person and where the light comes from.
- The writer's second look at a defect knows the props. Without that it threw away good takes with a thin wand.
- After a pause in a recording, H3 can speak the next words up to a second late. When the sound model "mumbles" outside the lines, that is often where the lips are. Every phrase is now compared with the mouth and moved to it.
- A reviewer that doesn't know the plan finds what is built wrong and misses what never happened. Four approved takes of our first story had such a hole: a wand left on the table, a man who never comes in, a flame that doesn't shrink. Asked with the plan, the model finds them, but it also counts blinks. It has to say whether the story needs the thing, and to look a second time.
- A model that was asked whether shots fit together didn't notice one lit like day. Measuring the brightness did.
- Mistakes in the words show in a draft after minutes. Look for them there, not in a final after an hour.
- An agent that may change the words to get past a check will change the story. Ours turned "he walks in past her" into "she shields her eyes", and the take passed against the new text. New words are now compared with the author's, and thrown away when something no longer happens.
- Enlarged stills show faults that nobody sees in the film. A take that takes most of an hour is only refused for what a viewer would notice, and refused takes get a second look before another one is made.
- Asked whether "the wand hovers above the tiny blue flame", a model sees a wand and a flame and says yes. Split into facts, each with its opposite, it says that the flame is large and that the wand touches it.
- The text encoder of H3 ran in float32: 283 s for nine reference pictures. In bf16 it takes 12 s.
- Spark sparse attention is slower than dense attention on an R9700 with ROCm 10.1 and ComfyUI 0.50: 148 s a step at 20 % kept and 158 s at 30 %, against 131 s, for 114,000 tokens.
- The R9700s drop their memory clock to 456 to 772 of 1258 MHz while they render. That isn't what holds them back: with compute mode and the memory held at its maximum, a dense step took 132 s instead of 131, and a sparse one (30 % kept) 150 instead of 158. They are at their 300 W limit.
- Forecast Cache (threshold 0.2, at most 2 steps in a row, first 15 % and last 10 % always computed) is on for finals. The same take, seed and voice: 29:13 instead of 45:27 for 12.5 s, and 21:22 instead of about 33 min for 10.5 s, where a hand takes a wand and a door opens. Faces, fingers and lips are as good.
- About 80 % of a long render is attention, which grows with the square of the tokens. ComfyUI only scales references down to the size of the frame, so a wand on a plain wall costs as much as a face, twice (text reader and video model). References other than the first picture of a person now go in at a quarter of the frame: 109 s a step instead of 131 with nine pictures, with the same faces, clothes, scar, wand and room.
- fp8 weights aren't faster than int8 convrot on an R9700 with ComfyUI 0.50 and ROCm 10.1: 139 s a step against 131. Advice to use fp8 there is from before the int8 kernels of November.
- A picture of a room carries what stands in it. A pot and a candle stub on the table of the reference turned up in one wide cut and in none of the five other views. Places are now described and pictured bare, loose things are props that a shot names, and the comparison of the shots keeps a list of what stands where in every cut. The program compares the lists; the model only looks at one picture and answers one question. Asked for the odd things as a whole it found them in one run of two, this way in three of three.
- Two takes that look the same got other verdicts because each was asked about other facts. Every text now gets its facts once, and a take is refused only when three looks agree, one of them with the two answers swapped.
- A render of a set beside a photo of the place does nothing: the photo wins, and every view comes out with the photo's own angle. The render has to be the only picture, with an edit prompt ("Edit : turn this plain 3D render into a real photograph ... keep the exact camera angle"). That is a plate.
- A plate prompt names only what its camera sees, worked out from the geometry. The description of the whole room draws all of it into every view. Materials come from swatches cut out of the first plate: a whole plate as a sample brought its window along.
- The program measures how well a plate keeps to its set (colour changes at the edges of things against those inside them) and keeps the best of five tries.
- In the video prompt the plates replace the photo and the description of the place. "A small window on the left" in the description was enough to put the wrong plate behind a cut.
- Many mistakes start in the script. The writer once got only the names from the library, so a steel kitchen had a wooden bench. It now gets the descriptions and what every view of a set shows, and says for each cut who is in the picture, which view is behind them, and the first and the last picture. Whoever speaks without being in the picture is a voice from outside: the prompt says so, and no lips are expected.
- A script can be well made and tell the wrong story: from a brief with four facts the writer kept one, and changed whose book it was. Every script is now compared with its brief, fact by fact, and every thing in it is followed from cut to cut. What is missing, different or jumps goes back to the writer.
- "Is the letter on the bench?" is answered with yes when there are two letters, and told that the story has one, the model counts one. The description that is made without the plan does mention the second one, so it is searched for that, and a neutral look confirms it.
- A finish run that may replace approved shots once began to remake a good one: the same two takes had passed the comparison twice, and the third time the light "didn't fit". What passed with the same takes stays passed. And a cut may begin with the letter already in the hand.
- No image model leaves the rest of a picture alone: asked for a clock on a wall, the tiles elsewhere changed a little too. An edit therefore takes only the marked places from the new picture and keeps the old pixels everywhere else.
- H3 Image and Qwen-Image-2.1 on the same bakery: Qwen keeps closer to the set (H3 moved the window in one of four views), H3 has livelier light and turns a face to the side when asked, which Qwen didn't. Both edit well. 20 to 50 s against about 35 to 60 s a picture.
