import { useState } from 'react';
import type { RunOptions } from '../api/client';
import type { Quality } from '../api/types';
import { Input, SegmentedControl, Select } from '../azrty';
import { FormDialog } from './overlay';

export interface Schedule { later: boolean; at: string; priority: string }
export const NOW: Schedule = { later: false, at: '', priority: '' };

/** Throws with a message for the user when the choice cannot be sent. */
export function toRunOptions({ later, at, priority }: Schedule): RunOptions {
  const options: RunOptions = {};
  if (priority.trim() !== '') {
    const value = Number(priority);
    if (!Number.isInteger(value)) throw new Error('Priority must be a whole number.');
    options.priority = value;
  }
  if (later) {
    const time = new Date(at);
    if (!at || Number.isNaN(time.getTime())) throw new Error('Choose a date and time, or run it now.');
    if (time.getTime() <= Date.now()) throw new Error('Choose a time in the future, or run it now.');
    options.run_after = time.toISOString();
  }
  return options;
}

export function ScheduleFields({ value, onChange, nowHint = 'Starts as soon as a model slot is free.' }: { value: Schedule; onChange: (value: Schedule) => void; nowHint?: string }) {
  return (
    <>
      <div className="st-field">
        <span className="az-field__label">When</span>
        {/* The design system's buttons have no type, so inside a form a click would submit it. */}
        <div onClick={(event) => event.preventDefault()}>
          <SegmentedControl
            aria-label="When to run"
            options={[{ value: 'now', label: 'Run now' }, { value: 'later', label: 'At a set time' }]}
            value={value.later ? 'later' : 'now'}
            onChange={(choice) => onChange({ ...value, later: choice === 'later' })}
          />
        </div>
        {!value.later && <span className="az-field__hint">{nowHint}</span>}
      </div>
      {value.later && (
        <Input label="Not before" type="datetime-local" required hint="Your local time" value={value.at} onChange={(e) => onChange({ ...value, at: e.target.value })} />
      )}
      <Input
        label="Priority" type="number" step={1} inputMode="numeric" placeholder="Default"
        hint="Higher numbers run first. Leave empty for the default."
        value={value.priority} onChange={(e) => onChange({ ...value, priority: e.target.value })}
      />
    </>
  );
}

const QUALITY_HINT: Record<Quality, string> = {
  storyboard: 'One picture per shot, in seconds. Good for trying the story.',
  draft: 'A small clip with voice and movement. Goes before finals in the queue.',
  final: 'Full size with all checks. Tries again with one change if a check fails, at most three times.',
};

export function RunDialog({ title, description, submitLabel = 'Run', quality: first = 'final', onRun, onClose }: {
  title: string; description?: string; quality?: Quality; submitLabel?: string; onRun: (options: RunOptions) => Promise<unknown>; onClose: () => void;
}) {
  const [schedule, setSchedule] = useState(NOW);
  const [quality, setQuality] = useState<Quality>(first);
  const [takes, setTakes] = useState('1');
  return (
    <FormDialog
      title={title} {...(description ? { description } : {})}
      submitLabel={schedule.later ? 'Schedule' : submitLabel} submitIcon={schedule.later ? 'calendar-clock' : 'play'}
      onSubmit={() => onRun({ ...toRunOptions(schedule), quality, ...(takes === '1' ? {} : { takes: Number(takes) }) })} onClose={onClose}
    >
      <div className="st-field">
        <span className="az-field__label">Quality</span>
        <div onClick={(event) => event.preventDefault()}>
          <SegmentedControl
            aria-label="Quality" value={quality} onChange={(choice) => setQuality(choice as Quality)}
            options={[{ value: 'storyboard', label: 'Storyboard' }, { value: 'draft', label: 'Draft' }, { value: 'final', label: 'Final' }]}
          />
        </div>
        <span className="az-field__hint">{QUALITY_HINT[quality]}</span>
      </div>
      <Select
        label="Takes of each shot" hint={takes === '1' ? 'One take' : 'Different takes to choose from. They are not repaired by themselves.'}
        options={[{ value: '1', label: '1' }, { value: '2', label: '2 to choose from' }, { value: '3', label: '3 to choose from' }, { value: '4', label: '4 to choose from' }]}
        value={takes} onChange={(e) => setTakes(e.target.value)}
      />
      <ScheduleFields value={schedule} onChange={setSchedule} />
    </FormDialog>
  );
}
