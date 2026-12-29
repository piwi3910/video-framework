import type { QueryKey } from '@tanstack/react-query';
import { useState } from 'react';
import { useNavigate } from 'react-router';
import { useAction } from '../api/hooks';
import { DropdownMenu, IconButton, Input } from '../azrty';
import { FormDialog } from './overlay';

/** An overflow menu with one entry: delete, after a confirm. */
export function DeleteMenu({ of, action, description, confirm, run, stale, done, leaveTo }: {
  /** What the menu belongs to, for screen readers. */
  of: string;
  /** Verb first, for example "Delete shot". */
  action: string;
  description: string;
  /** Text the user has to type before the button works. */
  confirm?: string;
  run: () => Promise<unknown>;
  stale: QueryKey[];
  done: string;
  /** Where to go when the page itself is about the deleted thing. */
  leaveTo?: string;
}) {
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [typed, setTyped] = useState('');
  const remove = useAction(run, { stale: [...stale, ['jobs'], ['exports']], done, shown: true });
  return (
    <>
      <DropdownMenu
        align="end"
        trigger={<IconButton icon="ellipsis" label={`More actions for ${of}`} aria-haspopup="menu" />}
        items={[{ label: action, icon: 'trash-2', danger: true, onSelect: () => { setTyped(''); setOpen(true); } }]}
      />
      {open && (
        <FormDialog
          title={action} description={description} submitLabel={action} danger disabled={confirm !== undefined && typed.trim() !== confirm}
          onSubmit={async () => {
            await remove.mutateAsync(undefined);
            if (leaveTo) void navigate(leaveTo, { replace: true, state: { deleted: true } });
          }}
          onClose={() => setOpen(false)}
        >
          {confirm !== undefined && <Input label={`Type ${confirm} to confirm`} autoComplete="off" value={typed} onChange={(e) => setTyped(e.target.value)} />}
        </FormDialog>
      )}
    </>
  );
}
