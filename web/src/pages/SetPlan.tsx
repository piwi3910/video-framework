import type { SetCamera, SetCode, SetPoint } from '../api/types';

const long = (width: number, height: number) => Math.max(width, height);

/** Half the horizontal angle of view. The longer side of the picture is 36 mm, as in the renders. */
function halfView(lens: number, aspect: string) {
  const [w = 16, h = 9] = aspect.split(':').map(Number);
  return Math.atan((18 * w) / long(w, h) / lens);
}

/** The set from above, drawn to scale with the back wall on top. */
export function SetPlan({ set, camera, aspect, label }: { set: SetCode; camera?: SetCamera | undefined; aspect: string; label: string }) {
  const { width, depth, walls = ['back', 'front', 'left', 'right'] } = set.room;
  const cameras = camera && !set.cameras.includes(camera) ? [...set.cameras, camera] : set.cameras;
  const points = cameras.flatMap((c) => (c.move ? [c.at, c.move.at] : [c.at]));
  const left = Math.min(0, ...points.map((p) => p[0])) - 0.5;
  const right = Math.max(width, ...points.map((p) => p[0])) + 0.5;
  const front = Math.min(0, ...points.map((p) => p[1])) - 0.5;
  const back = Math.max(depth, ...points.map((p) => p[1])) + 0.5;
  const text = Math.max(right - left, back - front) / 38; // the same size on screen for every room
  const y = (value: number) => depth - value;
  const wall = { back: [0, depth, width, depth], front: [0, 0, width, 0], left: [0, 0, 0, depth], right: [width, 0, width, depth] } as const;
  const along = (o: SetCode['openings'][number]) => {
    const [a, b] = [o.center - o.width / 2, o.center + o.width / 2];
    return { back: [a, depth, b, depth], front: [a, 0, b, 0], left: [0, a, 0, b], right: [width, a, width, b] }[o.wall] as [number, number, number, number];
  };
  const line = ([x1, y1, x2, y2]: readonly [number, number, number, number]) => ({ x1, y1: y(y1), x2, y2: y(y2) });

  function view(c: SetCamera) {
    const angle = Math.atan2(c.look_at[1] - c.at[1], c.look_at[0] - c.at[0]);
    const reach = Math.min(Math.hypot(c.look_at[0] - c.at[0], c.look_at[1] - c.at[1]), long(width, depth));
    const edge = (side: number) => {
      const half = halfView(c.lens, aspect);
      return `${c.at[0] + (Math.cos(angle + side * half) / Math.cos(half)) * reach} ${y(c.at[1] + (Math.sin(angle + side * half) / Math.cos(half)) * reach)}`;
    };
    return `M${c.at[0]} ${y(c.at[1])} L${edge(1)} L${edge(-1)} Z`;
  }
  const dot = (p: SetPoint) => ({ cx: p[0], cy: y(p[1]) });

  return (
    <svg className="st-plan" viewBox={`${left} ${depth - back} ${right - left} ${back - front}`} role="img" aria-label={label} fontSize={text}>
      <rect x={0} y={0} width={width} height={depth} fill={set.room.floor_color} opacity={0.35} />
      {[...set.objects].sort((a, b) => a.at[2] + a.size[2] - (b.at[2] + b.size[2])).map((o) => {
        const [w, d] = o.size;
        const round = o.shape === 'cylinder' || o.shape === 'sphere' || o.shape === 'bowl' || o.shape === 'lamp';
        return (
          <g key={o.name}>
            <g transform={`translate(${o.at[0]} ${y(o.at[1])}) rotate(${-(o.turn ?? 0)})`}>
              <title>{`${o.name}, ${w} x ${d} x ${o.size[2]} m`}</title>
              {round ? <ellipse rx={w / 2} ry={d / 2} fill={o.color} className="st-plan__object" /> : <rect x={-w / 2} y={-d / 2} width={w} height={d} fill={o.color} className="st-plan__object" />}
            </g>
          </g>
        );
      })}
      {walls.map((side) => <line key={side} {...line(wall[side])} className="st-plan__wall" />)}
      {set.openings.map((o) => <line key={o.name} {...line(along(o))} className={o.kind === 'door' || o.kind === 'opening' ? 'st-plan__door' : 'st-plan__window'}><title>{o.name}</title></line>)}
      {camera && <path d={view(camera)} className="st-plan__view" />}
      {cameras.map((c, index) => (
        <g key={`c${index}`} className={c === camera ? 'st-plan__camera st-plan__camera--on' : 'st-plan__camera'}>
          {c.move && <line {...line([c.at[0], c.at[1], c.move.at[0], c.move.at[1]])} />}
          <circle {...dot(c.at)} r={text * 0.4} />
          <text x={c.at[0] + text * 0.6} y={y(c.at[1]) + text * 0.35}>{c.name ?? 'own camera'}</text>
        </g>
      ))}
      {set.marks.map((m) => {
        const turn = Math.atan2(-(m.look_at[1] - m.at[1]), m.look_at[0] - m.at[0]);
        return (
          <g key={m.name} className="st-plan__mark">
            <circle cx={m.at[0]} cy={y(m.at[1])} r={text * 0.45} />
            <line x1={m.at[0]} y1={y(m.at[1])} x2={m.at[0] + Math.cos(turn) * text * 1.1} y2={y(m.at[1]) + Math.sin(turn) * text * 1.1} />
            <text x={m.at[0]} y={y(m.at[1]) - text * 0.7} textAnchor="middle">{m.name}</text>
          </g>
        );
      })}
    </svg>
  );
}
