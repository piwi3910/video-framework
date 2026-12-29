import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router';
import { api } from '../api/client';
import { useAction, useAgents, useModels } from '../api/hooks';
import { keys } from '../api/keys';
import type { Agent, AgentOverride, ID, Model } from '../api/types';
import { Button, SettingsSection, Switch, Textarea } from '../azrty';
import { ErrorNote, Load, UnsavedGuard, useDraft } from '../ui/common';
import { ModelPicker } from './ModelPicker';

function OverrideCard({ projectId, agent, override, models }: { projectId: ID; agent: Agent; override: AgentOverride | undefined; models: Model[] }) {
  const draft = useDraft({ model_id: override?.model_id ?? null, instructions: override?.instructions ?? null });
  const save = useAction((body: Pick<AgentOverride, 'model_id' | 'instructions'>) => api.setProjectAgent(projectId, agent.role, body), {
    stale: [keys.projectAgents(projectId)], done: `${agent.name} saved for this project`, shown: true,
  });
  const { value, dirty } = draft;
  const studioModel = models.find((model) => model.id === agent.model_id)?.name ?? 'no model';
  const own = value.instructions !== null;
  return (
    <SettingsSection
      form title={agent.name} description={agent.description}
      footerNote={dirty ? 'Not saved yet' : override && (override.model_id || override.instructions !== null) ? 'This project has its own settings' : 'Uses the studio settings'}
      footer={
        <>
          {dirty && <Button variant="ghost" onClick={draft.reset}>Discard</Button>}
          <Button variant="secondary" icon="save" aria-label={`Save ${agent.name}`} disabled={!dirty || save.isPending} onClick={() => save.mutate({ model_id: value.model_id, instructions: value.instructions }, { onSuccess: draft.reset })}>Save</Button>
        </>
      }
    >
      <UnsavedGuard dirty={dirty} />
      <ModelPicker needs={agent.needs} models={models} value={value.model_id} emptyLabel={`Studio setting (${studioModel})`} onChange={(model_id) => draft.set({ model_id })} />
      {agent.needs !== 'measure' && agent.needs !== 'set' && (
        <>
          <Switch label="Own instructions" hint="Replaces the studio instructions in this project" checked={own} onChange={(e) => draft.set({ instructions: e.target.checked ? agent.instructions : null })} />
          {own ? <Textarea label="Instructions" rows={7} mono value={value.instructions ?? ''} onChange={(e) => draft.set({ instructions: e.target.value })} />
            : <details className="st-details"><summary>Studio instructions</summary><p className="st-text st-pre">{agent.instructions || 'None'}</p></details>}
        </>
      )}
      {save.isError && <ErrorNote error={save.error} title="The agent was not saved" />}
    </SettingsSection>
  );
}

export function ProjectAgents({ projectId }: { projectId: ID }) {
  const agents = useAgents();
  const models = useModels();
  const overrides = useQuery({ queryKey: keys.projectAgents(projectId), queryFn: () => api.projectAgents(projectId) });
  return (
    <>
      <p className="st-text muted">Agents use the studio settings unless you change them here. <Link to="/agents">Open studio settings</Link></p>
      <Load query={agents}>
        {(list) => (
          <Load query={models}>
            {(modelList) => (
              <Load query={overrides}>
                {(own) => <div className="st-grid st-grid--agents">{list.map((agent) => <OverrideCard key={agent.role} projectId={projectId} agent={agent} override={own.find((o) => o.role === agent.role)} models={modelList} />)}</div>}
              </Load>
            )}
          </Load>
        )}
      </Load>
    </>
  );
}
