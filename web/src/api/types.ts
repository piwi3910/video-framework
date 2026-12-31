// The API contract. The Go structs in internal/domain mirror these types.
export type ID = string;
export type Time = string; // RFC 3339, UTC

export interface Project { id: ID; slug: string; name: string; description: string; style: string; aspect: string; language: string; created_at: Time; updated_at: Time }

export type ItemKind = 'character' | 'voice' | 'outfit' | 'jewellery' | 'prop' | 'place' | 'style' | 'sound';
export type FileRole = 'front' | 'side' | 'back' | 'full' | 'detail' | 'audio' | 'plate' | 'other';
export interface AssetFile { id: ID; role: FileRole; name: string; mime: string; size: number; sha256: string; url: string }
/** Approved versions never change. Editing an approved item starts a new draft. */
export interface ItemVersion { id: ID; item_id: ID; number: number; status: 'draft' | 'approved'; description: string; rules: string[]; files: AssetFile[]; note: string; created_at: Time; /** only a place has one */ set: SetCode | null }
/** parent_id links an outfit to its character, or a room to its house. */
export interface LibraryItem { id: ID; project_id: ID; kind: ItemKind; name: string; parent_id: ID | null; latest: ItemVersion; approved: ItemVersion | null; version_count: number; used_by_shots: number; created_at: Time }

export interface Episode { id: ID; project_id: ID; number: number; title: string; synopsis: string }
export interface Scene { id: ID; episode_id: ID; number: number; title: string; description: string }

export interface DialogueLine { speaker_item_id: ID; line: string; manner: string; /** from 1, when the shot has cuts */ cut?: number }
export interface Cut { seconds: number; framing: string; camera: string; action: string; /** a camera of the set of the place that has a picture */ view?: string; /** the people in the picture */ seen?: ID[] }
export interface ShotSpec { action: string; framing: string; camera: string; dialogue: DialogueLine[]; sound: string; duration_s: number; /** used while a pinned place has a set */ staging?: Staging | null; /** empty for one camera position */ cuts?: Cut[] }
/** Shots pin an exact item version, so a finished episode never changes by itself. */
export interface ShotRef { item_id: ID; version_id: ID; item_name: string; kind: ItemKind; version_number: number; outdated: boolean }
export type ShotStatus = 'draft' | 'working' | 'needs_you' | 'approved';
export interface Shot { id: ID; scene_id: ID; episode_id: ID; number: number; title: string; spec: ShotSpec; refs: ShotRef[]; status: ShotStatus; approved_take_id: ID | null; latest_take: Take | null; take_count: number }

export interface Finding { code: string; severity: 'fail' | 'warn'; detail: string; source: string }
export type TakeStatus = 'generating' | 'reviewing' | 'passed' | 'rejected' | 'approved' | 'error';
export interface Take { id: ID; shot_id: ID; number: number; status: TakeStatus; prompt: string; seed: number; change: string; media: AssetFile | null; findings: Finding[]; created_at: Time; quality: Quality; voice: AssetFile | null; sound: AssetFile | null; upscaled: AssetFile | null }
/** storyboard is one picture, draft a small quick clip. Only a final take can be approved. */
export type Quality = 'storyboard' | 'draft' | 'final';

export interface ExportShot { shot_id: ID; take_id: ID; title: string; start_s: number; duration_s: number }
/** One finished video of an episode. Its takes are fixed when it is queued; `job_id` is the job that makes it. `missing` has the titles of shots that were left out. `outdated` means that a new export would use other takes or other music. `uncaptioned` has the titles of shots whose lines got no captions, `subtitles` is the .srt file, and `music_id` is empty without music. */
export interface Export { id: ID; episode_id: ID; job_id: ID; number: number; status: 'working' | 'done' | 'error'; include_unapproved: boolean; shots: ExportShot[]; missing: string[]; captions: boolean; uncaptioned: string[]; subtitles: AssetFile | null; music_id: ID; duration_s: number; media: AssetFile | null; error: string; outdated: boolean; created_at: Time }
/** Background music for an episode. Exports use the chosen track. `job_id` is the job that renders it, and `caption` is what the music model was asked for. */
export interface Music { id: ID; episode_id: ID; job_id: ID; number: number; status: 'working' | 'done' | 'error'; brief: string; caption: string; seconds: number; media: AssetFile | null; chosen: boolean; error: string; created_at: Time }

/** Output of a `check` job. The practice model leaves `measured` empty. Likeness: 1 is identical. */
export interface Measured {
  frames: number; seconds: number; faces_most: number; frames_sampled: number; frames_with_face: number;
  people: { name: string; face_median: number | null; face_worst: number | null; frames_seen: number }[];
  heard: string; /** for captions */ words?: { word: string; start: number; end: number }[]; speech_ends: number | null;
  /** line is null when one person says every line */
  voices: { name: string; line: number | null; score: number | null; seconds: number }[];
  longest_freeze: number; hard_cuts: number; darkest: number; took_s: number;
}
export interface CheckOutput { measured: Partial<Measured>; findings: Omit<Finding, 'source'>[] }

export type JobStatus = 'waiting' | 'ready' | 'running' | 'paused' | 'succeeded' | 'failed' | 'cancelled';
export interface Job { id: ID; project_id: ID; shot_id: ID | null; take_id: ID | null; item_id: ID | null; type: string; agent: AgentRole | null; title: string; status: JobStatus; /** higher runs first */ priority: number; run_after: Time | null; attempts: number; max_attempts: number; depends_on: ID[]; model_id: ID | null; model_name: string; pool_id: ID | null; /** 0 to 1 */ progress: number; error: string; input: unknown; output: unknown; created_at: Time; started_at: Time | null; finished_at: Time | null }

export type Capability = 'text' | 'vision' | 'image' | 'video' | 'audio' | 'music' | 'measure' | 'set';
/** A place work runs. slots = how many jobs it takes at once. */
export interface Posting { episode_id: ID; titles: string[]; description: string; tiktok: string; instagram: string; hashtags: string[]; cover_text: string; cover: AssetFile | null; titled: AssetFile | null; created_at: Time }
export interface PostingState { posting: Posting | null; job: Job | null }
export interface Backup { on: boolean; running: boolean; at: Time | null; files: number; bytes: number; error: string }
export interface Move { name: string; group: string; use: string; framing: string; camera: string; action?: string; seconds: number }
export interface Pool { id: ID; name: string; slots: number; running: number; loaded_model_id: ID | null; problem?: string }
export interface Model { id: ID; name: string; adapter: 'openai' | 'comfyui' | 'checks' | 'sets' | 'fake'; base_url: string; model: string; capabilities: Capability[]; pool_id: ID; options: Record<string, unknown>; enabled: boolean; /** further places the same model runs */ replicas: Replica[] }
export interface Replica { pool_id: ID; base_url: string }

export type AgentRole = 'writer' | 'casting' | 'picture_editor' | 'renderer' | 'reviewer' | 'rule_checker' | 'checker' | 'repair' | 'drafter' | 'chat' | 'voice' | 'sound' | 'upscaler' | 'set_builder' | 'set_renderer' | 'composer';
export interface Agent { role: AgentRole; name: string; description: string; needs: Capability; model_id: ID | null; instructions: string; max_attempts: number }
/** null = inherit the studio-wide setting. */
export interface AgentOverride { role: AgentRole; model_id: ID | null; instructions: string | null }

export interface QueueState { paused: boolean; counts: Record<JobStatus, number>; pools: Pool[] }
export interface ChangeEvent { type: 'project' | 'item' | 'episode' | 'scene' | 'shot' | 'take' | 'export' | 'music' | 'job' | 'queue' | 'model' | 'agent' | 'message'; id: ID; project_id: ID | null }
export interface ApiError { error: { code: string; message: string } }

export type ChatTarget = 'episode' | 'shot' | 'item';
/** Box in thousandths of the picture: left, top, right, bottom. */
export interface Mark { shape: 'circle' | 'box' | 'line'; box: [number, number, number, number] }
/** Something an agent proposes. It happens when the user applies the message. */
export interface Change { op: string; label: string; before: string; after: string; shot_id?: ID }
export interface Message {
  id: ID; project_id: ID; agent: AgentRole; target: ChatTarget; target_id: ID; author: 'you' | 'agent'; text: string; marked: AssetFile | null; marks: Mark[]; changes: Change[];
  state: 'thinking' | 'done' | 'proposed' | 'applied' | 'error'; error: string; job_id: ID | null; created_at: Time;
}

/** Metres: x from the left wall to the right, y from the front wall to the back, z up. */
export type SetPoint = [number, number, number];
export type SetWall = 'back' | 'front' | 'left' | 'right';
export interface SetCamera { name?: string; at: SetPoint; look_at: SetPoint; lens: number; /** where a moving camera ends */ move?: { at: SetPoint; look_at: SetPoint } }
/** The 3D set of a place. sets/schema.json has the full format. */
export interface SetCode {
  room: { width: number; depth: number; height: number; wall_color: string; floor_color: string; ceiling_color: string; walls?: SetWall[]; ceiling?: boolean };
  openings: { name: string; kind: 'window' | 'sash_window' | 'door' | 'opening'; wall: SetWall; center: number; bottom: number; width: number; height: number; color?: string }[];
  objects: { name: string; shape: string; at: SetPoint; size: SetPoint; turn?: number; color: string; accent?: string; parts?: { shape: string; at: SetPoint; size: SetPoint; color: string }[] }[];
  lights: { name: string; kind: 'sun' | 'lamp'; at: SetPoint; look_at?: SetPoint; color: string; strength: number }[];
  marks: { name: string; at: [number, number]; look_at: [number, number]; pose: 'stand' | 'sit'; seat?: number }[];
  cameras: SetCamera[];
}
/** facing: empty for the mark's own direction, `camera`, the item id of another actor, or a name in the set. path: marks to walk to, for motion. */
export interface StagedActor { item_id: ID; mark: string; facing: string; height?: number; path?: string[] }
/** camera names one of the set, or is empty with a custom_camera. motion guides the take with a clip instead of a still. */
export interface Staging { camera: string; custom_camera?: SetCamera | null; actors: StagedActor[]; motion: boolean }

export interface FinishNote { shot_id: ID; shot: string; found: string; did: string; at: Time }
export interface Finish { episode_id: ID; status: 'working' | 'done' | 'stopped'; step: string; replace_approved: boolean; fixed: FinishNote[]; open: FinishNote[]; export_id: ID; started_at: Time; updated_at: Time }
export interface FinishState { finish: Finish | null }
