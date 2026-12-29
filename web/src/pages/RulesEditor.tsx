import { useEffect, useRef } from 'react';
import { Button, IconButton } from '../azrty';

/** A list of short sentences. Enter starts the next one. */
export function RulesEditor({ value, onChange }: { value: string[]; onChange: (rules: string[]) => void }) {
  const root = useRef<HTMLFieldSetElement>(null);
  const focusLast = useRef(false);
  useEffect(() => {
    if (!focusLast.current) return;
    focusLast.current = false;
    root.current?.querySelectorAll('input')[value.length - 1]?.focus();
  }, [value.length]);
  function add() {
    focusLast.current = true;
    onChange([...value, '']);
  }
  return (
    <fieldset className="st-rules" ref={root}>
      <legend className="az-field__label">Rules</legend>
      <span className="az-field__hint">One short sentence each, that anyone could check in a picture. For example: the scar is on the left cheek.</span>
      {value.map((rule, index) => (
        <div key={index} className="st-rules__row">
          <input
            className="az-input" aria-label={`Rule ${index + 1}`} value={rule}
            onChange={(e) => onChange(value.map((r, i) => (i === index ? e.target.value : r)))}
            onKeyDown={(e) => { if (e.key === 'Enter') { e.preventDefault(); add(); } }}
          />
          <IconButton icon="trash-2" label={`Remove rule ${index + 1}`} onClick={() => onChange(value.filter((_, i) => i !== index))} />
        </div>
      ))}
      <div><Button size="sm" variant="secondary" icon="plus" onClick={add}>Add rule</Button></div>
    </fieldset>
  );
}
