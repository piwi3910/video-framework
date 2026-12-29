import { useEffect, useRef, useState } from 'react';
import type { PointerEvent as ReactPointerEvent } from 'react';
import type { Mark } from '../api/types';
import { Alert, Button, SegmentedControl } from '../azrty';
import { FormDialog } from './overlay';

export interface Marked { marks: Mark[]; picture: Blob; marked: Blob; preview: string }
/** What can be drawn on: a picture, or one moment of a video. */
export interface Drawable { url: string; video: boolean; time: number }

type Point = [number, number];
interface Stroke { shape: Mark['shape']; points: Point[] } // 0 to 1 across the picture

const RED = '#ff2d2d';
const MAX_SIDE = 1600;

function draw(context: CanvasRenderingContext2D, strokes: Stroke[], w: number, h: number) {
  context.lineWidth = Math.max(3, Math.max(w, h) / 220);
  context.strokeStyle = RED;
  context.lineCap = context.lineJoin = 'round';
  for (const { shape, points } of strokes) {
    const [a, b] = [points[0]!, points.at(-1)!];
    context.beginPath();
    if (shape === 'line') points.forEach(([x, y], i) => (i ? context.lineTo(x * w, y * h) : context.moveTo(x * w, y * h)));
    else if (shape === 'box') context.rect(a[0] * w, a[1] * h, (b[0] - a[0]) * w, (b[1] - a[1]) * h);
    else context.ellipse(((a[0] + b[0]) / 2) * w, ((a[1] + b[1]) / 2) * h, (Math.abs(b[0] - a[0]) / 2) * w, (Math.abs(b[1] - a[1]) / 2) * h, 0, 0, 2 * Math.PI);
    context.stroke();
  }
}

export function toMark({ shape, points }: Stroke): Mark {
  const at = (i: 0 | 1, pick: (...n: number[]) => number) => Math.round(1000 * Math.min(1, Math.max(0, pick(...points.map((p) => p[i])))));
  return { shape, box: [at(0, Math.min), at(1, Math.min), at(0, Math.max), at(1, Math.max)] };
}

/** Loads the picture, or the video frame at the given time, as it was when the user pressed Mark. */
async function capture({ url, video, time }: Drawable): Promise<HTMLCanvasElement> {
  let source: HTMLImageElement | HTMLVideoElement;
  let size: Point;
  if (video) {
    const el = document.createElement('video');
    el.muted = true;
    el.playsInline = true;
    el.preload = 'auto';
    el.src = url;
    await new Promise<void>((resolve, reject) => {
      el.onerror = () => reject(new Error('The video could not be opened.'));
      el.onloadeddata = () => {
        const to = Math.min(time, Math.max(0, el.duration - 0.05));
        if (Math.abs(el.currentTime - to) < 0.01) resolve();
        else { el.onseeked = () => resolve(); el.currentTime = to; }
      };
    });
    [source, size] = [el, [el.videoWidth, el.videoHeight]];
  } else {
    const el = new Image();
    el.src = url;
    await el.decode();
    [source, size] = [el, [el.naturalWidth, el.naturalHeight]];
  }
  const scale = Math.min(1, MAX_SIDE / Math.max(...size));
  const canvas = document.createElement('canvas');
  canvas.width = Math.round(size[0] * scale);
  canvas.height = Math.round(size[1] * scale);
  canvas.getContext('2d')!.drawImage(source, 0, 0, canvas.width, canvas.height);
  return canvas;
}

const toBlob = (canvas: HTMLCanvasElement) => new Promise<Blob>((resolve, reject) => canvas.toBlob((blob) => (blob ? resolve(blob) : reject(new Error('The picture could not be saved.'))), 'image/jpeg', 0.92));

export function MarkDialog({ target, onDone, onClose }: { target: Drawable; onDone: (marked: Marked) => void; onClose: () => void }) {
  const canvas = useRef<HTMLCanvasElement>(null);
  const frame = useRef<HTMLCanvasElement | null>(null);
  const [ready, setReady] = useState(false);
  const [problem, setProblem] = useState('');
  const [shape, setShape] = useState<Mark['shape']>('circle');
  const [strokes, setStrokes] = useState<Stroke[]>([]);
  const [current, setCurrent] = useState<Stroke | null>(null);

  useEffect(() => {
    let gone = false;
    capture(target).then((picture) => {
      if (gone) return;
      frame.current = picture;
      setReady(true);
    }, (error: Error) => { if (!gone) setProblem(error.message); });
    return () => { gone = true; };
  }, [target]);

  useEffect(() => {
    const [to, from] = [canvas.current, frame.current];
    if (!ready || !to || !from) return;
    if (to.width !== from.width) [to.width, to.height] = [from.width, from.height];
    const context = to.getContext('2d')!;
    context.drawImage(from, 0, 0);
    draw(context, current ? [...strokes, current] : strokes, to.width, to.height);
  }, [ready, strokes, current]);

  const at = (event: ReactPointerEvent<HTMLCanvasElement>): Point => {
    const box = event.currentTarget.getBoundingClientRect();
    return [Math.min(1, Math.max(0, (event.clientX - box.left) / box.width)), Math.min(1, Math.max(0, (event.clientY - box.top) / box.height))];
  };
  function finish() {
    if (current) {
      const { box: [x1, y1, x2, y2] } = toMark(current);
      if (Math.max(x2 - x1, y2 - y1) >= 8) setStrokes((list) => [...list, current]); // a click is not a mark
    }
    setCurrent(null);
  }

  async function submit() {
    if (!frame.current || !canvas.current) throw new Error('The picture is not ready yet.');
    onDone({ marks: strokes.map(toMark), picture: await toBlob(frame.current), marked: await toBlob(canvas.current), preview: canvas.current.toDataURL('image/jpeg', 0.7) });
  }

  return (
    <FormDialog title="Mark the picture" description="Drag over what you mean. You can make several marks." submitLabel="Add to comment" submitIcon="check" disabled={!strokes.length} onSubmit={submit} onClose={onClose}>
      <div className="st-inline st-inline--spread" onClick={(event) => event.preventDefault()}>
        <SegmentedControl aria-label="Shape" value={shape} onChange={(value) => setShape(value as Mark['shape'])} options={[{ value: 'circle', label: 'Circle' }, { value: 'box', label: 'Box' }, { value: 'line', label: 'Freehand' }]} />
        <Button type="button" size="sm" variant="ghost" icon="undo-2" disabled={!strokes.length} onClick={() => setStrokes((list) => list.slice(0, -1))}>Undo</Button>
      </div>
      {problem ? <Alert tone="bad" title="This can't be marked">{problem}</Alert> : (
        <div className="st-draw">
          {!ready && <span className="muted" role="status">Opening the picture</span>}
          <canvas
            ref={canvas} aria-label="Picture to mark" hidden={!ready}
            onPointerDown={(event) => { if (event.button) return; event.currentTarget.setPointerCapture(event.pointerId); const p = at(event); setCurrent({ shape, points: [p, p] }); }}
            onPointerMove={(event) => { if (!current) return; const p = at(event); setCurrent({ ...current, points: current.shape === 'line' ? [...current.points, p] : [current.points[0]!, p] }); }}
            onPointerUp={finish} onPointerCancel={() => setCurrent(null)}
          />
        </div>
      )}
    </FormDialog>
  );
}
