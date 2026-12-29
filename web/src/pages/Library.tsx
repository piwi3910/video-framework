import { useState } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router';
import { api } from '../api/client';
import type { ItemInput } from '../api/client';
import { useAction, useItems } from '../api/hooks';
import { keys } from '../api/keys';
import type { ID, ItemKind, LibraryItem } from '../api/types';
import { Badge, Button, EmptyState, Input, SegmentedControl, Select, Textarea } from '../azrty';
import { Load, Media } from '../ui/common';
import { plural } from '../ui/format';
import { ALL_KINDS, coverPicture, KINDS } from '../ui/labels';
import { FormDialog } from '../ui/overlay';
import { RulesEditor } from './RulesEditor';

export function VersionBadge({ item }: { item: LibraryItem }) {
  const { latest, approved } = item;
  return (
    <>
      <span>Version {latest.number}</span>
      {latest.status === 'approved' ? <Badge tone="good" icon="lock">Approved</Badge> : <Badge icon="pencil">Draft</Badge>}
      {latest.status === 'draft' && approved && <span>Shots use version {approved.number}</span>}
    </>
  );
}

export function ItemCard({ item }: { item: LibraryItem }) {
  const kind = KINDS[item.kind];
  return (
    <li className="az-card st-tile st-card--link">
      <Media file={coverPicture(item.latest.files)} alt={`Reference picture of ${item.name}`} icon={kind.icon} empty={item.latest.files.length ? undefined : 'No files yet'} />
      <div className="st-tile__body">
        <span className="st-meta">{kind.one}</span>
        <Link className="st-cover-link" to={`/projects/${item.project_id}/library/${item.id}`}>{item.name}</Link>
        <div className="st-meta"><VersionBadge item={item} /></div>
        <span className="st-meta">Used by {plural(item.used_by_shots, 'shot')}</span>
      </div>
    </li>
  );
}

export function NewItemDialog({ projectId, kinds, parent, onClose }: { projectId: ID; kinds: ItemKind[]; parent?: LibraryItem; onClose: () => void }) {
  const navigate = useNavigate();
  const items = useItems(projectId);
  const [form, setForm] = useState({ kind: kinds[0]!, name: '', parent_id: parent?.id ?? '', description: '', rules: [] as string[] });
  const set = (patch: Partial<typeof form>) => setForm({ ...form, ...patch });
  const parentKind = KINDS[form.kind].parent;
  const parents = (items.data ?? []).filter((item) => item.kind === parentKind);
  const create = useAction((body: ItemInput) => api.createItem(projectId, body), { stale: [keys.items(projectId)], done: 'Item added', shown: true });

  async function submit() {
    const item = await create.mutateAsync({
      kind: form.kind, name: form.name.trim(), description: form.description,
      rules: form.rules.map((rule) => rule.trim()).filter(Boolean),
      ...(form.parent_id ? { parent_id: form.parent_id } : {}),
    });
    void navigate(`/projects/${projectId}/library/${item.id}`);
  }

  return (
    <FormDialog title={parent ? `New item for ${parent.name}` : 'New library item'} description="Describe it once here. Every shot that pins it uses the same description and files." submitLabel="Add item" onSubmit={submit} onClose={onClose}>
      <Select label="Kind" value={form.kind} options={kinds.map((kind) => ({ value: kind, label: KINDS[kind].one }))} onChange={(e) => set({ kind: e.target.value as ItemKind, parent_id: parent?.id ?? '' })} />
      <Input label="Name" required value={form.name} onChange={(e) => set({ name: e.target.value })} />
      {!parent && parentKind && (
        <Select
          label="Belongs to" value={form.parent_id} onChange={(e) => set({ parent_id: e.target.value })}
          options={[{ value: '', label: 'Nothing, it stands alone' }, ...parents.map((item) => ({ value: item.id, label: item.name }))]}
        />
      )}
      <Textarea label="Description" rows={4} hint="Needed before you can approve it" value={form.description} onChange={(e) => set({ description: e.target.value })} />
      <RulesEditor value={form.rules} onChange={(rules) => set({ rules })} />
    </FormDialog>
  );
}

export function Library({ projectId }: { projectId: ID }) {
  const items = useItems(projectId);
  const [params, setParams] = useSearchParams();
  const [adding, setAdding] = useState(false);
  const kind = ALL_KINDS.find((k) => k === params.get('kind'));
  const add = <Button icon="plus" onClick={() => setAdding(true)}>New item</Button>;
  // A new item starts with the kind that is being looked at.
  const kinds = kind ? [kind, ...ALL_KINDS.filter((k) => k !== kind)] : ALL_KINDS;
  return (
    <>
      <Load query={items}>
        {(list) => list.length === 0 ? (
          <EmptyState icon="library" title="The library is empty" description="Add the characters, places and props of this production. Shots point to them, so they look the same everywhere." action={add} />
        ) : (
          <>
            <div className="st-filters">
              <div className="st-scroll">
                <SegmentedControl
                  aria-label="Filter by kind" value={kind ?? 'all'}
                  options={[{ value: 'all', label: `All ${list.length}` }, ...ALL_KINDS.map((k) => ({ value: k, label: `${KINDS[k].many} ${list.filter((item) => item.kind === k).length}` }))]}
                  onChange={(value) => setParams(value === 'all' ? {} : { kind: value }, { replace: true })}
                />
              </div>
              {add}
            </div>
            {kind && !list.some((item) => item.kind === kind)
              ? <EmptyState icon={KINDS[kind].icon} title={`No ${KINDS[kind].many.toLowerCase()} yet`} description="Add one, or choose another kind above." action={add} />
              : <ul className="st-grid st-grid--tiles">{list.filter((item) => !kind || item.kind === kind).map((item) => <ItemCard key={item.id} item={item} />)}</ul>}
          </>
        )}
      </Load>
      {adding && <NewItemDialog projectId={projectId} kinds={kinds} onClose={() => setAdding(false)} />}
    </>
  );
}
