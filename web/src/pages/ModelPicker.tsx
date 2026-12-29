import type { Capability, ID, Model } from '../api/types';
import { Select } from '../azrty';
import { CAPABILITIES } from '../ui/labels';

/** Models an agent may use: enabled, and with the capability it needs. */
export const modelsFor = (needs: Capability, models: Model[]) => models.filter((model) => model.enabled && model.capabilities.includes(needs));

export function ModelPicker({ label = 'Model', needs, models, value, emptyLabel, onChange }: {
  label?: string;
  needs: Capability;
  models: Model[];
  value: ID | null;
  /** Text for "no model chosen here". */
  emptyLabel: string;
  onChange: (id: ID | null) => void;
}) {
  const fitting = modelsFor(needs, models);
  const current = models.find((model) => model.id === value);
  const stillFits = value === null || fitting.some((model) => model.id === value);
  return (
    <Select
      label={label} value={value ?? ''} onChange={(e) => onChange(e.target.value || null)}
      {...(!stillFits ? { error: current ? `${current.name} is turned off or cannot do ${CAPABILITIES[needs].toLowerCase()}. Choose another model.` : 'This model no longer exists. Choose another one.' } : {})}
      hint={fitting.length === 0 ? `No model can do ${CAPABILITIES[needs].toLowerCase()} yet. Add one under Models.` : `Shows models that can do ${CAPABILITIES[needs].toLowerCase()}`}
      options={[
        { value: '', label: emptyLabel },
        ...fitting.map((model) => ({ value: model.id, label: model.name })),
        ...(!stillFits && value !== null ? [{ value, label: `${current?.name ?? value} (not available)` }] : []),
      ]}
    />
  );
}
