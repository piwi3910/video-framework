import { useQuery } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { Link, useParams } from 'react-router';
import { api } from '../api/client';
import type { ItemPatch, RunOptions } from '../api/client';
import { useAction, useItems, useProject } from '../api/hooks';
import { keys } from '../api/keys';
import type { AssetFile, FileRole, ID, LibraryItem, Mark } from '../api/types';
import { Accordion, Alert, Badge, Button, EmptyState, IconButton, Input, Select, Textarea } from '../azrty';
import { ErrorNote, Load, Media, Page, Section, UnsavedGuard, useDraft } from '../ui/common';
import { ago, fileSize, plural } from '../ui/format';
import { childKinds, FILE_ROLES, isAudioKind, KINDS } from '../ui/labels';
import { DeleteMenu } from '../ui/delete';
import { MarkButton } from '../ui/chat';
import { MarkDialog } from '../ui/annotate';
import { FormDialog } from '../ui/overlay';
import { NOW, ScheduleFields, toRunOptions } from '../ui/schedule';
import { isActive, JobChain } from './jobs';
import { ItemCard, NewItemDialog, VersionBadge } from './Library';
import { RulesEditor } from './RulesEditor';
import { SetSection } from './SetSection';

const nextNumber = (item: LibraryItem) => item.latest.number + 1;

function VersionNotice({ item }: { item: LibraryItem }) {
  const { latest, approved } = item;
  if (latest.status === 'approved') {
    return (
      <Alert tone="info" icon="lock" title={`Version ${latest.number} is approved and locked`}>
        It never changes, so shots that use it stay the same. If you change the text or the files, a new draft starts: version {nextNumber(item)}.
      </Alert>
    );
  }
  return (
    <Alert tone="info" icon="pencil" title={`Version ${latest.number} is a draft`}>
      {approved
        ? `Shots keep using version ${approved.number} until you approve this draft. Approving locks it.`
        : 'Shots can only use approved versions. Approve this draft when it is right. Approving locks it, and later changes start a new draft.'}
    </Alert>
  );
}

function Details({ item, onDirty }: { item: LibraryItem; onDirty: (dirty: boolean) => void }) {
  const items = useItems(item.project_id);
  const { latest } = item;
  const draft = useDraft({ name: item.name, parent_id: item.parent_id, description: latest.description, rules: latest.rules, note: latest.note });
  const save = useAction((patch: ItemPatch) => api.updateItem(item.id, patch), {
    stale: [keys.item(item.id), keys.items(item.project_id)], shown: true,
    done: (saved) => (saved.latest.number > latest.number ? `Draft version ${saved.latest.number} started` : 'Item saved'),
  });
  const { value, changes, dirty } = draft;
  const startsDraft = latest.status === 'approved' && (changes.description !== undefined || changes.rules !== undefined || changes.note !== undefined);
  const parentKind = KINDS[item.kind].parent;
  const parents = (items.data ?? []).filter((other) => other.kind === parentKind && other.id !== item.id);
  useEffect(() => onDirty(dirty), [dirty, onDirty]);

  function submit() {
    const patch: ItemPatch = { ...changes };
    if (patch.rules) patch.rules = patch.rules.map((rule) => rule.trim()).filter(Boolean);
    save.mutate(patch, { onSuccess: draft.reset });
  }

  return (
    <Section title="Description and rules">
      <form className="az-card st-card st-form" onSubmit={(e) => { e.preventDefault(); submit(); }}>
        <div className="st-pair">
          <Input label="Name" required value={value.name} onChange={(e) => draft.set({ name: e.target.value })} />
          {parentKind && (
            <Select
              label="Belongs to" value={value.parent_id ?? ''} onChange={(e) => draft.set({ parent_id: e.target.value || null })}
              options={[{ value: '', label: 'Nothing, it stands alone' }, ...parents.map((other) => ({ value: other.id, label: other.name }))]}
            />
          )}
        </div>
        <Textarea label="Description" rows={6} hint="Agents use this text word for word, so write what must be seen or heard." value={value.description} onChange={(e) => draft.set({ description: e.target.value })} />
        <RulesEditor value={value.rules} onChange={(rules) => draft.set({ rules })} />
        <Input label="Version note" hint="Optional. What changed and why" value={value.note} onChange={(e) => draft.set({ note: e.target.value })} />
        {save.isError && <ErrorNote error={save.error} title="The item was not saved" />}
        <div className="st-actions">
          <Button type="submit" icon="save" disabled={!dirty || save.isPending}>{startsDraft ? `Start draft ${nextNumber(item)}` : 'Save'}</Button>
          {dirty && <Button variant="ghost" onClick={draft.reset}>Discard</Button>}
          {dirty && <span className="muted">Not saved yet</span>}
        </div>
      </form>
    </Section>
  );
}

function RoleSlot({ item, role, files, onDelete }: { item: LibraryItem; role: FileRole; files: AssetFile[]; onDelete: (file: AssetFile) => void }) {
  const input = useRef<HTMLInputElement>(null);
  const upload = useAction((file: File) => api.uploadFile(item.id, role, file), { stale: [keys.item(item.id), keys.items(item.project_id)], done: 'File added' });
  const [editing, setEditing] = useState<AssetFile | null>(null);
  const accept = role === 'audio' ? 'audio/*' : role === 'other' ? undefined : 'image/*';
  return (
    <li className="az-card st-role">
      <div className="st-role__head">
        <h3 className="az-field__label">{FILE_ROLES[role]}</h3>
        <Button size="sm" variant="secondary" icon="upload" disabled={upload.isPending} aria-label={`Upload ${FILE_ROLES[role].toLowerCase()} file`} onClick={() => input.current?.click()}>
          {upload.isPending ? 'Uploading' : 'Upload'}
        </Button>
        <input
          ref={input} type="file" hidden accept={accept} data-testid={`upload-${role}`}
          onChange={(e) => { const file = e.target.files?.[0]; e.target.value = ''; if (file) upload.mutate(file); }}
        />
      </div>
      {files.length === 0 && <Media file={null} alt="" icon={role === 'audio' ? 'volume-2' : 'image'} empty="No file" />}
      {files.map((file) => (
        <figure key={file.id} className="st-file">
          <Media file={file} alt={`${FILE_ROLES[role]} of ${item.name}`} controls />
          <figcaption>
            <span className="st-file__name mono" title={file.name}>{file.name}</span>
            <span className="muted">{fileSize(file.size)}</span>
            {file.mime.startsWith('image/') && <Button size="sm" variant="secondary" icon="sparkles" aria-label={`Edit ${file.name}`} onClick={() => setEditing(file)}>Edit</Button>}
            <MarkButton file={file} label={file.name} />
            <IconButton icon="trash-2" label={`Delete ${file.name}`} onClick={() => onDelete(file)} />
          </figcaption>
        </figure>
      ))}
      {editing && <EditDialog item={item} file={editing} onClose={() => setEditing(null)} />}
    </li>
  );
}

/** Changes one thing in a picture. With marks, everything outside them stays the same to the pixel. */
function EditDialog({ item, file, onClose }: { item: LibraryItem; file: AssetFile; onClose: () => void }) {
  const [note, setNote] = useState('');
  const [marks, setMarks] = useState<Mark[]>([]);
  const [preview, setPreview] = useState('');
  const [marking, setMarking] = useState(false);
  const edit = useAction(() => api.editPicture(item.id, file.id, { note: note.trim(), marks }), { stale: [['jobs'], keys.queue], done: 'Edit queued', shown: true });
  if (marking) {
    return <MarkDialog target={{ url: file.url, video: false, time: 0 }} onClose={() => setMarking(false)} onDone={(m) => { setMarks(m.marks); setPreview(m.preview); setMarking(false); }} />;
  }
  return (
    <FormDialog title="Edit picture" submitLabel="Edit" submitIcon="sparkles" disabled={!note.trim()} onSubmit={() => edit.mutateAsync(undefined)} onClose={onClose}
      description="Changes this picture and keeps the rest. The new picture is used first, and the old one stays beside it until you delete it.">
      <Textarea label="What should change" rows={3} required value={note} onChange={(e) => setNote(e.target.value)} />
      <div className="st-inline">
        <Button type="button" size="sm" variant="secondary" icon="pencil" onClick={() => setMarking(true)}>{marks.length ? 'Mark again' : 'Mark the place'}</Button>
        <span className="muted">{marks.length ? `${plural(marks.length, 'mark')}. Nothing outside changes` : 'Optional. With a mark, nothing outside it changes'}</span>
      </div>
      <img src={preview || file.url} alt="The picture to edit" style={{ maxHeight: 320, objectFit: 'contain' }} />
    </FormDialog>
  );
}

function GenerateDialog({ item, onClose }: { item: LibraryItem; onClose: () => void }) {
  const [role, setRole] = useState<FileRole>('front');
  const [prompt, setPrompt] = useState('');
  const [schedule, setSchedule] = useState(NOW);
  const generate = useAction((options: RunOptions) => api.generatePicture(item.id, { role, ...(prompt.trim() ? { prompt: prompt.trim() } : {}), ...options }), {
    stale: [['jobs'], keys.queue], done: 'Picture queued', shown: true,
  });
  return (
    <FormDialog
      title="Generate picture" submitLabel={schedule.later ? 'Schedule' : 'Generate'} submitIcon="sparkles"
      description={`The casting agent makes a picture from the description and adds it to ${item.latest.status === 'approved' ? `a new draft, version ${nextNumber(item)}` : `draft version ${item.latest.number}`}.`}
      onSubmit={() => generate.mutateAsync(toRunOptions(schedule))} onClose={onClose}
    >
      <Select label="View" value={role} onChange={(e) => setRole(e.target.value as FileRole)} options={KINDS[item.kind].roles.map((r) => ({ value: r, label: FILE_ROLES[r] }))} />
      <Textarea label="Extra instructions" rows={3} hint="Optional. The description is always used" value={prompt} onChange={(e) => setPrompt(e.target.value)} />
      <ScheduleFields value={schedule} onChange={setSchedule} />
    </FormDialog>
  );
}

/** Makes a voice from the description. The words go into the rules of the item, so the copy gets close to it. */
function VoiceDialog({ item, onClose }: { item: LibraryItem; onClose: () => void }) {
  const [prompt, setPrompt] = useState('');
  const make = useAction(() => api.generatePicture(item.id, { role: 'audio', ...(prompt.trim() ? { prompt: prompt.trim() } : {}) }), { stale: [['jobs'], keys.queue], done: 'Voice queued', shown: true });
  return (
    <FormDialog title="Make voice" submitLabel="Make voice" submitIcon="sparkles" description="The voice designer makes a voice from the description of this item. Listen to it, and make another one if it doesn't fit. Each one is different." onSubmit={() => make.mutateAsync(undefined)} onClose={onClose}>
      <Textarea label="What it says" rows={3} maxLength={400} hint="Optional. About ten seconds in the mood of the character works best" value={prompt} onChange={(e) => setPrompt(e.target.value)} />
    </FormDialog>
  );
}

const SHEETS: Partial<Record<LibraryItem['kind'], string>> = { character: 'Front, side and back', outfit: 'Front, back and detail', prop: 'Whole and detail' };

function Files({ item }: { item: LibraryItem }) {
  const [deleting, setDeleting] = useState<AssetFile | null>(null);
  const [generating, setGenerating] = useState(false);
  const remove = useAction((fileId: ID) => api.deleteFile(item.id, fileId), { stale: [keys.item(item.id), keys.items(item.project_id)], done: 'File deleted', shown: true });
  // The API has no item filter for jobs, so pick this item's jobs out of the project's newest ones.
  const filter = { item_id: item.id, limit: 200 };
  const jobs = useQuery({ queryKey: keys.jobs(filter), queryFn: () => api.jobs(filter) });
  const own = (jobs.data ?? []).filter((job) => job.item_id === item.id && job.type !== 'set_build');
  const shown = own.filter((job, index) => isActive(job) || (index === 0 && job.status === 'failed'));

  const [voicing, setVoicing] = useState(false);
  const sheet = useAction(() => api.makeSheet(item.id), { stale: [['jobs'], keys.queue], done: 'The missing views are queued' });

  const roles = [...KINDS[item.kind].roles];
  for (const file of item.latest.files) if (!roles.includes(file.role)) roles.push(file.role);
  return (
    <Section
      title="Files" meta={<span>Version {item.latest.number}</span>}
      actions={(
        <>
          {item.kind === 'voice' && <Button variant="secondary" icon="sparkles" onClick={() => setVoicing(true)}>Make voice</Button>}
          {SHEETS[item.kind] && <Button variant="secondary" icon="layout-grid" title={`${SHEETS[item.kind]}, each made from the pictures before it`} disabled={sheet.isPending || !item.latest.description} onClick={() => sheet.mutate(undefined)}>Make sheet</Button>}
          {!isAudioKind(item.kind) && <Button variant="secondary" icon="sparkles" onClick={() => setGenerating(true)}>Generate picture</Button>}
        </>
      )}
    >
      {jobs.isError && <ErrorNote error={jobs.error} title="Picture jobs could not be loaded" onRetry={() => void jobs.refetch()} />}
      {shown.length > 0 && <JobChain jobs={shown} />}
      <ul className="st-grid st-grid--roles">
        {roles.map((role) => <RoleSlot key={role} item={item} role={role} files={item.latest.files.filter((file) => file.role === role)} onDelete={setDeleting} />)}
      </ul>
      {voicing && <VoiceDialog item={item} onClose={() => setVoicing(false)} />}
      {generating && <GenerateDialog item={item} onClose={() => setGenerating(false)} />}
      {deleting && (
        <FormDialog
          title="Delete this file" submitLabel="Delete file" danger onSubmit={() => remove.mutateAsync(deleting.id)} onClose={() => setDeleting(null)}
          description={item.latest.status === 'approved'
            ? `${deleting.name} stays in approved version ${item.latest.number}. It is left out of a new draft, version ${nextNumber(item)}.`
            : `${deleting.name} is removed from draft version ${item.latest.number}.`}
        />
      )}
    </Section>
  );
}

function Children({ item }: { item: LibraryItem }) {
  const items = useItems(item.project_id);
  const [adding, setAdding] = useState(false);
  const kinds = childKinds(item.kind);
  if (kinds.length === 0) return null;
  const what = item.kind === 'place' ? 'Rooms and areas' : 'Outfits, jewellery, props and voice';
  const add = <Button variant="secondary" icon="plus" onClick={() => setAdding(true)}>{item.kind === 'place' ? 'Add room' : 'Add item'}</Button>;
  return (
    <Section title={what} actions={add}>
      <Load query={items}>
        {(list) => {
          const own = list.filter((other) => other.parent_id === item.id);
          return own.length === 0
            ? <EmptyState icon={item.kind === 'place' ? 'house' : 'shirt'} title={`Nothing belongs to ${item.name} yet`} description={item.kind === 'place' ? 'Add each room as its own item, so shots can pin exactly the room they play in.' : 'Add what this character wears, carries and sounds like as separate items, so shots can pin them.'} />
            : <ul className="st-grid st-grid--tiles">{own.map((child) => <ItemCard key={child.id} item={child} />)}</ul>;
        }}
      </Load>
      {adding && <NewItemDialog projectId={item.project_id} kinds={kinds} parent={item} onClose={() => setAdding(false)} />}
    </Section>
  );
}

function History({ item }: { item: LibraryItem }) {
  const versions = useQuery({ queryKey: keys.itemVersions(item.id), queryFn: () => api.itemVersions(item.id) });
  return (
    <Section title="Version history">
      <Load query={versions}>
        {(list) => (
          <Accordion
            multiple
            items={list.map((version) => ({
              id: version.id,
              title: <span className="st-inline">Version {version.number} {version.status === 'approved' ? <Badge tone="good" icon="lock">Approved</Badge> : <Badge icon="pencil">Draft</Badge>}</span>,
              meta: ago(version.created_at),
              content: (
                <div className="st-stack">
                  {version.note && <p className="st-text">{version.note}</p>}
                  <p className="st-text">{version.description || 'No description'}</p>
                  {version.rules.length > 0 && <ul className="st-bullets">{version.rules.map((rule, index) => <li key={index}>{rule}</li>)}</ul>}
                  {version.files.length > 0 && (
                    <ul className="st-thumbs">
                      {version.files.map((file) => <li key={file.id}><Media file={file} alt={`${FILE_ROLES[file.role]}, version ${version.number}`} /><span className="muted">{FILE_ROLES[file.role]}</span></li>)}
                    </ul>
                  )}
                </div>
              ),
            }))}
          />
        )}
      </Load>
    </Section>
  );
}

function ApproveDialog({ item, onClose }: { item: LibraryItem; onClose: () => void }) {
  const approve = useAction(() => api.approveItem(item.id), {
    stale: [keys.item(item.id), keys.items(item.project_id), ['shots'], ['scenes']], done: `Version ${item.latest.number} approved`, shown: true,
  });
  return (
    <FormDialog
      title={`Approve version ${item.latest.number}`} submitLabel="Approve version" submitIcon="check" onSubmit={() => approve.mutateAsync(undefined)} onClose={onClose}
      description={`This locks the description, rules and files of version ${item.latest.number}. New shots use it. Later changes start a new draft.${item.approved ? ` Shots that use version ${item.approved.number} keep it until you update them.` : ''}`}
    />
  );
}

export default function Item() {
  const { itemId = '' } = useParams();
  return <ItemPage key={itemId} id={itemId} />;
}

function ItemPage({ id }: { id: ID }) {
  const { projectId = '' } = useParams();
  const query = useQuery({ queryKey: keys.item(id), queryFn: () => api.item(id) });
  const project = useProject(projectId);
  const items = useItems(projectId);
  const [approving, setApproving] = useState(false);
  const [textDirty, setTextDirty] = useState(false);
  const [setDirty, setSetDirty] = useState(false);
  const dirty = textDirty || setDirty;
  const item = query.data;
  const parent = items.data?.find((other) => other.id === item?.parent_id);
  const blocked = !item ? '' : dirty ? 'Save your changes before approving' : !item.latest.description.trim() ? 'Add a description before approving' : '';
  return (
    <Page
      title={item?.name ?? 'Library item'}
      crumbs={[<Link to="/projects">Projects</Link>, <Link to={`/projects/${projectId}`}>{project.data?.name ?? 'Project'}</Link>, <Link to={`/projects/${projectId}/library`}>Library</Link>, item?.name ?? 'Item']}
      meta={item && (
        <>
          <span>{KINDS[item.kind].one}</span>
          {parent && <span>Belongs to <Link to={`/projects/${projectId}/library/${parent.id}`}>{parent.name}</Link></span>}
          <VersionBadge item={item} />
          <span>Used by {plural(item.used_by_shots, 'shot')}</span>
        </>
      )}
      actions={item && (
        <>
          {item.latest.status === 'draft' && blocked && <span className="muted">{blocked}</span>}
          {item.latest.status === 'draft' && <Button icon="check" disabled={blocked !== ''} onClick={() => setApproving(true)}>Approve version</Button>}
          <DeleteMenu
            of={item.name} action="Delete item" description={`Deletes ${item.name} with all its versions. The files move to the trash folder on the server. An item that a shot uses can't be deleted.`}
            run={() => api.deleteItem(item.id)} stale={[keys.items(projectId)]} done={`${item.name} deleted`} leaveTo={`/projects/${projectId}/library`}
          />
        </>
      )}
    >
      <Load query={query}>
        {(data) => (
          <>
            <VersionNotice item={data} />
            <Files item={data} />
            <Details item={data} onDirty={setTextDirty} />
            {data.kind === 'place' && <SetSection item={data} onDirty={setSetDirty} />}
            <Children item={data} />
            <History item={data} />
            {approving && <ApproveDialog item={data} onClose={() => setApproving(false)} />}
          </>
        )}
      </Load>
      <UnsavedGuard dirty={dirty} />
    </Page>
  );
}
