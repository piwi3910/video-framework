import type { AssetFile, Capability, Export, FileRole, ItemKind, JobStatus, Quality, ShotStatus, TakeStatus } from '../api/types';
import type { BadgeTone } from '../azrty';

interface KindInfo { one: string; many: string; icon: string; roles: FileRole[]; parent?: ItemKind }

const PICTURES: FileRole[] = ['front', 'side', 'back', 'full', 'detail', 'other'];

/** `parent` is the kind an item can belong to: an outfit to its character, a room to its house. */
export const KINDS: Record<ItemKind, KindInfo> = {
  character: { one: 'Character', many: 'Characters', icon: 'user', roles: PICTURES },
  voice: { one: 'Voice', many: 'Voices', icon: 'mic', roles: ['audio', 'other'], parent: 'character' },
  outfit: { one: 'Outfit', many: 'Outfits', icon: 'shirt', roles: PICTURES, parent: 'character' },
  jewellery: { one: 'Jewellery', many: 'Jewellery', icon: 'gem', roles: PICTURES, parent: 'character' },
  prop: { one: 'Prop', many: 'Props', icon: 'box', roles: PICTURES, parent: 'character' },
  place: { one: 'Place', many: 'Places', icon: 'house', roles: PICTURES, parent: 'place' },
  style: { one: 'Style', many: 'Styles', icon: 'palette', roles: PICTURES },
  sound: { one: 'Sound', many: 'Sounds', icon: 'volume-2', roles: ['audio', 'other'] },
};
export const ALL_KINDS = Object.keys(KINDS) as ItemKind[];
export const childKinds = (kind: ItemKind) => ALL_KINDS.filter((k) => KINDS[k].parent === kind);
export const isAudioKind = (kind: ItemKind) => KINDS[kind].roles.includes('audio');

export const FILE_ROLES: Record<FileRole, string> = {
  front: 'Front', side: 'Side', back: 'Back', full: 'Full', detail: 'Detail', audio: 'Audio', plate: 'View of the room', other: 'Other',
};

export const CAPABILITIES: Record<Capability, string> = {
  text: 'Text', vision: 'Vision', image: 'Image', video: 'Video', audio: 'Audio', music: 'Music', measure: 'Measure', set: 'Set',
};

/** Codes that are missing here are shown as they are. */
export const FINDINGS: Record<string, string> = {
  'F-FACE': 'Face', 'F-COUNT': 'Too many faces', 'F-WORDS': 'Spoken words', 'F-TAIL': 'Late ending', 'F-VOICE': 'Voice',
  'F-FREEZE': 'Frozen picture', 'F-BLACK': 'Black frames', 'F-CUT': 'Unplanned cut', 'F-MEDIA': 'Not measured',
  'R-PEOPLE': 'Number of people', 'R-MALFORMED': 'Malformed detail', 'R-CHANGE': 'Sudden change', 'L-RULE': 'Library rule',
  'P-VOICE': 'No voice sample', 'P-NEGATION': 'Prompt wording', 'P-REFS': 'Pictures left out', JOB: 'Failed job', YOU: 'Your reason',
};

interface StatusInfo { label: string; tone: BadgeTone; icon: string }

export const SHOT_STATUS: Record<ShotStatus, StatusInfo> = {
  draft: { label: 'Draft', tone: 'neutral', icon: 'pencil' },
  working: { label: 'Working', tone: 'info', icon: 'refresh-cw' },
  needs_you: { label: 'Needs you', tone: 'warn', icon: 'eye' },
  approved: { label: 'Approved', tone: 'good', icon: 'check' },
};
export const TAKE_STATUS: Record<TakeStatus, StatusInfo> = {
  generating: { label: 'Generating', tone: 'info', icon: 'refresh-cw' },
  reviewing: { label: 'Reviewing', tone: 'info', icon: 'eye' },
  passed: { label: 'Passed checks', tone: 'outline', icon: 'list-checks' },
  rejected: { label: 'Rejected', tone: 'bad', icon: 'x' },
  approved: { label: 'Approved', tone: 'good', icon: 'check' },
  error: { label: 'Error', tone: 'bad', icon: 'triangle-alert' },
};
export const QUALITY: Record<Quality, StatusInfo> = {
  storyboard: { label: 'Storyboard', tone: 'neutral', icon: 'image' },
  draft: { label: 'Draft', tone: 'neutral', icon: 'zap' },
  final: { label: 'Final quality', tone: 'outline', icon: 'film' },
};
export const EXPORT_STATUS: Record<Export['status'], StatusInfo> = {
  working: { label: 'Working', tone: 'info', icon: 'refresh-cw' },
  done: { label: 'Done', tone: 'good', icon: 'check' },
  error: { label: 'Not finished', tone: 'bad', icon: 'triangle-alert' },
};
export const JOB_STATUS: Record<JobStatus, StatusInfo> = {
  waiting: { label: 'Waiting', tone: 'neutral', icon: 'clock' },
  ready: { label: 'Ready', tone: 'outline', icon: 'list-ordered' },
  running: { label: 'Running', tone: 'info', icon: 'refresh-cw' },
  paused: { label: 'Paused', tone: 'warn', icon: 'pause' },
  succeeded: { label: 'Succeeded', tone: 'good', icon: 'check' },
  failed: { label: 'Failed', tone: 'bad', icon: 'triangle-alert' },
  cancelled: { label: 'Cancelled', tone: 'neutral', icon: 'x' },
};
export const ALL_JOB_STATUSES = Object.keys(JOB_STATUS) as JobStatus[];

/** The picture that stands for an item in lists. */
export function coverPicture(files: AssetFile[]): AssetFile | undefined {
  const pictures = files.filter((file) => file.mime.startsWith('image/'));
  return pictures.find((f) => f.role === 'front') ?? pictures.find((f) => f.role === 'full') ?? pictures[0];
}
