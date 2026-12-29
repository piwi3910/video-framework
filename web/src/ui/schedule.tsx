import { useState } from 'react';
import type { RunOptions } from '../api/client';
import { Input, SegmentedControl } from '../azrty';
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

export function RunDialog({ title, description, submitLabel = 'Run', onRun, onClose }: {
  title: string; description?: string; submitLabel?: string; onRun: (options: RunOptions) => Promise<unknown>; onClose: () => void;
}) {
  const [schedule, setSchedule] = useState(NOW);
  return (
    <FormDialog
      title={title} {...(description ? { description } : {})}
      submitLabel={schedule.later ? 'Schedule' : submitLabel} submitIcon={schedule.later ? 'calendar-clock' : 'play'}
      onSubmit={() => onRun(toRunOptions(schedule))} onClose={onClose}
    >
      <ScheduleFields value={schedule} onChange={setSchedule} />
    </FormDialog>
  );
}
