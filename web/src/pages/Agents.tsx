import { useState } from 'react';
import { useNavigate } from 'react-router';
import { api } from '../api/client';
import type { ModelInput, PoolInput } from '../api/client';
import { useAction, useAgents, useModels, usePools } from '../api/hooks';
import { keys } from '../api/keys';
import type { Agent, Capability, Model, Pool, Replica } from '../api/types';
import { Alert, Badge, Button, Checkbox, EmptyState, IconButton, Input, Meter, Select, SettingsSection, Switch, Tabs, Textarea } from '../azrty';
import { ErrorNote, Load, Page, UnsavedGuard, useDraft } from '../ui/common';
import { DASH, duration, plural } from '../ui/format';
import { CAPABILITIES } from '../ui/labels';
import { FormDialog } from '../ui/overlay';
import { ModelPicker } from './ModelPicker';

function AgentCard({ agent, models }: { agent: Agent; models: Model[] }) {
  const draft = useDraft({ model_id: agent.model_id, instructions: agent.instructions, max_attempts: String(agent.max_attempts) });
  const { value, changes, dirty } = draft;
  const save = useAction(
    () => {
      const max_attempts = Number(value.max_attempts);
      if (!Number.isInteger(max_attempts) || max_attempts < 1) throw new Error('Attempts must be a whole number of 1 or more.');
      return api.updateAgent(agent.role, {
        ...(changes.model_id !== undefined ? { model_id: changes.model_id } : {}),
        ...(changes.instructions !== undefined ? { instructions: changes.instructions } : {}),
        ...(changes.max_attempts !== undefined ? { max_attempts } : {}),
      });
    },
    { stale: [keys.agents], done: `${agent.name} saved`, shown: true },
  );
  return (
    <SettingsSection
      form title={agent.name} description={agent.description}
      footerNote={dirty ? 'Not saved yet' : undefined}
      footer={
        <>
          {dirty && <Button variant="ghost" onClick={draft.reset}>Discard</Button>}
          <Button variant="secondary" icon="save" aria-label={`Save ${agent.name}`} disabled={!dirty || save.isPending} onClick={() => save.mutate(undefined, { onSuccess: draft.reset })}>Save</Button>
        </>
      }
    >
      <UnsavedGuard dirty={dirty} />
      <div className="st-pair">
        <ModelPicker needs={agent.needs} models={models} value={value.model_id} emptyLabel="No model" onChange={(model_id) => draft.set({ model_id })} />
        <Input label="Attempts" type="number" min={1} step={1} hint="How often a failed job is tried" value={value.max_attempts} onChange={(e) => draft.set({ max_attempts: e.target.value })} />
      </div>
      {agent.needs !== 'measure' && agent.needs !== 'set' && <Textarea label="Instructions" rows={8} mono value={value.instructions} onChange={(e) => draft.set({ instructions: e.target.value })} />}
      {save.isError && <ErrorNote error={save.error} title="The agent was not saved" />}
    </SettingsSection>
  );
}

function AgentsTab() {
  const agents = useAgents();
  const models = useModels();
  return (
    <Load query={agents}>
      {(list) => (
        <Load query={models}>
          {(modelList) => (
            <>
              {modelList.length === 0 && <Alert tone="warn" title="No models yet">Agents need a model to work. Add one under Models.</Alert>}
              {list.length === 0
                ? <EmptyState icon="bot" title="No agents" description="The server did not list any agents. Restart it to create the standard ones." />
                : <div className="st-grid st-grid--agents">{list.map((agent) => <AgentCard key={agent.role} agent={agent} models={modelList} />)}</div>}
            </>
          )}
        </Load>
      )}
    </Load>
  );
}

const ADAPTERS: { value: Model['adapter']; label: string; hint: string }[] = [
  { value: 'openai', label: 'OpenAI API (vLLM and similar)', hint: 'For example http://127.0.0.1:8000/v1' },
  { value: 'comfyui', label: 'ComfyUI', hint: 'For example http://127.0.0.1:8188' },
  { value: 'checks', label: 'Checks service', hint: 'For example http://127.0.0.1:8090' },
  { value: 'sets', label: 'Sets service (Blender)', hint: 'For example http://127.0.0.1:8091' },
  { value: 'fake', label: 'Fake, needs no GPU', hint: 'Not used by the fake adapter' },
];

function ModelDialog({ model, pools, onClose }: { model?: Model; pools: Pool[]; onClose: () => void }) {
  const [form, setForm] = useState({
    name: model?.name ?? '', adapter: model?.adapter ?? ('openai' as Model['adapter']), base_url: model?.base_url ?? '', model: model?.model ?? '',
    capabilities: model?.capabilities ?? ([] as Capability[]), pool_id: model?.pool_id ?? pools[0]?.id ?? '', enabled: model?.enabled ?? true,
    options: JSON.stringify(model?.options ?? {}, null, 2), replicas: model?.replicas ?? [],
  });
  const set = (patch: Partial<typeof form>) => setForm({ ...form, ...patch });
  const spare = pools.find((pool) => pool.id !== form.pool_id && !form.replicas.some((replica) => replica.pool_id === pool.id));
  const save = useAction((body: ModelInput) => (model ? api.updateModel(model.id, body) : api.createModel(body)), { stale: [keys.models], done: model ? 'Model saved' : 'Model added', shown: true });

  async function submit() {
    if (form.capabilities.length === 0) throw new Error('Choose at least one thing this model can do.');
    let options: unknown;
    try { options = JSON.parse(form.options.trim() || '{}'); } catch { throw new Error('Options must be valid JSON.'); }
    if (typeof options !== 'object' || options === null || Array.isArray(options)) throw new Error('Options must be a JSON object, for example {"temperature": 0.7}.');
    await save.mutateAsync({ ...form, options: options as Record<string, unknown> });
  }

  return (
    <FormDialog title={model ? 'Edit model' : 'New model'} submitLabel={model ? 'Save' : 'Add model'} onSubmit={submit} onClose={onClose} disabled={pools.length === 0}>
      {pools.length === 0 && <Alert tone="warn" title="Add a pool first">A model runs in a pool, which limits how many jobs it takes at once.</Alert>}
      <Input label="Name" required value={form.name} onChange={(e) => set({ name: e.target.value })} />
      <Select label="Adapter" value={form.adapter} options={ADAPTERS} onChange={(e) => set({ adapter: e.target.value as Model['adapter'] })} />
      <Input label="Address" mono required={form.adapter !== 'fake'} hint={ADAPTERS.find((a) => a.value === form.adapter)!.hint} value={form.base_url} onChange={(e) => set({ base_url: e.target.value })} />
      <Input label="Model id" mono hint="The name the server knows it by" value={form.model} onChange={(e) => set({ model: e.target.value })} />
      <fieldset className="st-rules">
        <legend className="az-field__label">Can do</legend>
        <div className="st-chips st-chips--wide">
          {(Object.keys(CAPABILITIES) as Capability[]).map((capability) => (
            <Checkbox
              key={capability} label={CAPABILITIES[capability]} checked={form.capabilities.includes(capability)}
              onChange={(e) => set({ capabilities: e.target.checked ? [...form.capabilities, capability] : form.capabilities.filter((c) => c !== capability) })}
            />
          ))}
        </div>
      </fieldset>
      <Select label="Pool" value={form.pool_id} options={pools.map((pool) => ({ value: pool.id, label: pool.name }))} onChange={(e) => set({ pool_id: e.target.value })} />
      <fieldset className="st-rules">
        <legend className="az-field__label">More places it runs</legend>
        <p className="muted">The queue uses whichever place is free, so several jobs run at once.</p>
        {form.replicas.map((replica, index) => {
          const change = (patch: Partial<Replica>) => set({ replicas: form.replicas.map((r, i) => (i === index ? { ...r, ...patch } : r)) });
          return (
            <div key={index} className="st-inline">
              <Input label={`Address ${index + 2}`} mono required={form.adapter !== 'fake'} value={replica.base_url} onChange={(e) => change({ base_url: e.target.value })} />
              <Select label={`Pool ${index + 2}`} value={replica.pool_id} options={pools.map((pool) => ({ value: pool.id, label: pool.name }))} onChange={(e) => change({ pool_id: e.target.value })} />
              <IconButton type="button" icon="trash-2" label={`Remove place ${index + 2}`} onClick={() => set({ replicas: form.replicas.filter((_, i) => i !== index) })} />
            </div>
          );
        })}
        {spare && <div><Button type="button" size="sm" variant="secondary" icon="plus" onClick={() => set({ replicas: [...form.replicas, { pool_id: spare.id, base_url: '' }] })}>Add place</Button></div>}
      </fieldset>
      <Textarea label="Options" mono rows={5} hint="JSON. Never put a key here: set api_key_env to the name of an environment variable on the server." value={form.options} onChange={(e) => set({ options: e.target.value })} />
      <Switch label="Enabled" hint="Agents can only use enabled models" checked={form.enabled} onChange={(e) => set({ enabled: e.target.checked })} />
    </FormDialog>
  );
}

function ModelCard({ model, pools, onEdit, onDelete }: { model: Model; pools: Pool[]; onEdit: () => void; onDelete: () => void }) {
  const places = [{ pool_id: model.pool_id, base_url: model.base_url }, ...model.replicas];
  const test = useAction(() => api.testModel(model.id), { stale: [], shown: true });
  return (
    <li className="az-card st-card">
      <div className="st-inline st-inline--spread"><h3 className="st-card__title">{model.name}</h3>{model.enabled ? <Badge tone="good" icon="check">Enabled</Badge> : <Badge>Turned off</Badge>}</div>
      <div className="st-chips">{model.capabilities.map((c) => <Badge key={c} tone="outline">{CAPABILITIES[c]}</Badge>)}</div>
      <dl className="az-props st-props">
        <dt>Adapter</dt><dd className="az-props__mono">{model.adapter}</dd>
        <dt>Address</dt><dd className="az-props__mono">{places.map((place) => <div key={place.pool_id}>{place.base_url || DASH}</div>)}</dd>
        <dt>Model id</dt><dd className="az-props__mono">{model.model || DASH}</dd>
        <dt>{places.length > 1 ? 'Pools' : 'Pool'}</dt><dd>{places.map((place) => pools.find((pool) => pool.id === place.pool_id)?.name ?? DASH).join(', ')}</dd>
      </dl>
      {test.isError && <ErrorNote error={test.error} title="The test could not run" />}
      {test.data && <Alert tone={test.data.ok ? 'good' : 'bad'} title={test.data.ok ? `Answered in ${duration(test.data.ms)}` : 'The model did not answer as expected'}>{test.data.detail}</Alert>}
      <div className="st-actions st-tile__foot">
        <Button size="sm" variant="secondary" icon="flask-conical" aria-label={`Test ${model.name}`} disabled={test.isPending} onClick={() => test.mutate(undefined)}>{test.isPending ? 'Testing' : 'Test'}</Button>
        <Button size="sm" variant="secondary" icon="pencil" aria-label={`Edit ${model.name}`} onClick={onEdit}>Edit</Button>
        <Button size="sm" variant="ghost" icon="trash-2" aria-label={`Delete ${model.name}`} onClick={onDelete}>Delete</Button>
      </div>
    </li>
  );
}

function ModelsTab() {
  const models = useModels();
  const pools = usePools();
  const agents = useAgents();
  const [editing, setEditing] = useState<Model | 'new' | null>(null);
  const [deleting, setDeleting] = useState<Model | null>(null);
  const remove = useAction((id: string) => api.deleteModel(id), { stale: [keys.models, keys.agents], done: 'Model deleted', shown: true });
  const users = (agents.data ?? []).filter((agent) => agent.model_id === deleting?.id).map((agent) => agent.name);
  const add = <Button icon="plus" onClick={() => setEditing('new')}>New model</Button>;
  return (
    <Load query={models}>
      {(list) => (
        <Load query={pools}>
          {(poolList) => (
            <>
              {list.length === 0
                ? <EmptyState icon="cpu" title="No models yet" description="Add a model that runs on your machine. To try the studio without a GPU, use the fake adapter." action={add} />
                : <><div className="st-actions">{add}</div><ul className="st-grid st-grid--models">{list.map((model) => <ModelCard key={model.id} model={model} pools={poolList} onEdit={() => setEditing(model)} onDelete={() => setDeleting(model)} />)}</ul></>}
              {editing && <ModelDialog {...(editing === 'new' ? {} : { model: editing })} pools={poolList} onClose={() => setEditing(null)} />}
              {deleting && (
                <FormDialog
                  title={`Delete ${deleting.name}`} description={users.length ? `Used by: ${users.join(', ')}. Choose another model for them afterwards.` : 'No studio agent uses this model.'}
                  submitLabel="Delete model" danger onSubmit={() => remove.mutateAsync(deleting.id)} onClose={() => setDeleting(null)}
                />
              )}
            </>
          )}
        </Load>
      )}
    </Load>
  );
}

function PoolDialog({ pool, onClose }: { pool?: Pool; onClose: () => void }) {
  const [name, setName] = useState(pool?.name ?? '');
  const [slots, setSlots] = useState(String(pool?.slots ?? 1));
  const save = useAction((body: PoolInput) => (pool ? api.updatePool(pool.id, body) : api.createPool(body)), { stale: [keys.pools, keys.queue], done: pool ? 'Pool saved' : 'Pool added', shown: true });
  return (
    <FormDialog title={pool ? 'Edit pool' : 'New pool'} submitLabel={pool ? 'Save' : 'Add pool'} description="A pool is a place where work runs, such as one GPU." onSubmit={() => save.mutateAsync({ name, slots: Number(slots) })} onClose={onClose}>
      <Input label="Name" required value={name} onChange={(e) => setName(e.target.value)} />
      <Input label="Slots" type="number" min={1} step={1} required hint="How many jobs it takes at once" value={slots} onChange={(e) => setSlots(e.target.value)} />
    </FormDialog>
  );
}

function PoolsTab() {
  const pools = usePools();
  const models = useModels();
  const [editing, setEditing] = useState<Pool | 'new' | null>(null);
  const [deleting, setDeleting] = useState<Pool | null>(null);
  const remove = useAction((id: string) => api.deletePool(id), { stale: [keys.pools, keys.queue], done: 'Pool deleted', shown: true });
  const modelsIn = (pool: Pool) => (models.data ?? []).filter((model) => model.pool_id === pool.id || model.replicas.some((replica) => replica.pool_id === pool.id));
  const add = <Button icon="plus" onClick={() => setEditing('new')}>New pool</Button>;
  return (
    <>
      <Load query={pools}>
        {(list) => list.length === 0
          ? <EmptyState icon="server" title="No pools yet" description="Add one for each GPU or machine. Its slots limit how many jobs run at once." action={add} />
          : (
            <>
              <div className="st-actions">{add}</div>
              <ul className="st-grid st-grid--pools">
                {list.map((pool) => (
                  <li key={pool.id} className="az-card st-card">
                    <h3 className="st-card__title">{pool.name}</h3>
                    <Meter value={pool.running} max={Math.max(pool.slots, 1)} label="Slots in use" valueLabel={`${pool.running} of ${pool.slots}`} />
                    <span className="st-meta">{models.data ? plural(modelsIn(pool).length, 'model') : DASH}</span>
                    <div className="st-actions st-tile__foot">
                      <Button size="sm" variant="secondary" icon="pencil" aria-label={`Edit ${pool.name}`} onClick={() => setEditing(pool)}>Edit</Button>
                      <Button size="sm" variant="ghost" icon="trash-2" aria-label={`Delete ${pool.name}`} onClick={() => setDeleting(pool)}>Delete</Button>
                    </div>
                  </li>
                ))}
              </ul>
            </>
          )}
      </Load>
      {editing && <PoolDialog {...(editing === 'new' ? {} : { pool: editing })} onClose={() => setEditing(null)} />}
      {deleting && (
        <FormDialog
          title={`Delete ${deleting.name}`} submitLabel="Delete pool" danger onSubmit={() => remove.mutateAsync(deleting.id)} onClose={() => setDeleting(null)}
          description={modelsIn(deleting).length ? `${plural(modelsIn(deleting).length, 'model')} in this pool: ${modelsIn(deleting).map((m) => m.name).join(', ')}.` : 'No model uses this pool.'}
        />
      )}
    </>
  );
}

const TABS = [{ id: 'agents', label: 'Agents' }, { id: 'models', label: 'Models' }, { id: 'pools', label: 'Pools' }];

export default function Agents({ tab }: { tab: 'agents' | 'models' | 'pools' }) {
  const navigate = useNavigate();
  return (
    <Page title="Agents and models" crumbs={['Agents and models']}>
      <Tabs items={TABS} value={tab} onChange={(id) => void navigate(id === 'agents' ? '/agents' : `/agents/${id}`)} />
      {tab === 'agents' && <AgentsTab />}
      {tab === 'models' && <ModelsTab />}
      {tab === 'pools' && <PoolsTab />}
    </Page>
  );
}
