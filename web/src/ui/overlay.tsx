import { useEffect, useId, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { Alert, Button, Drawer, Modal } from '../azrty';

const FOCUSABLE = 'a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), summary, [tabindex="0"]';

/** Portals an overlay, moves focus into it, keeps Tab inside, and gives focus back on close. */
function Overlay({ onClose, closeOnBackdrop, children }: { onClose: () => void; closeOnBackdrop: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null);
  const close = useRef(onClose);
  useEffect(() => { close.current = onClose; });

  useEffect(() => {
    const root = ref.current!;
    const before = document.activeElement as HTMLElement | null;
    const focusable = () => [...root.querySelectorAll<HTMLElement>(FOCUSABLE)];
    const field = root.querySelector<HTMLElement>('input:not(:disabled), select:not(:disabled), textarea:not(:disabled)');
    (field ?? focusable()[0])?.focus();

    function onKey(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        event.stopPropagation(); // only the top overlay closes
        close.current();
      } else if (event.key === 'Tab') {
        const list = focusable();
        const first = list[0];
        const last = list.at(-1);
        if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
        else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus(); }
      }
    }
    root.addEventListener('keydown', onKey);
    const overflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      root.removeEventListener('keydown', onKey);
      document.body.style.overflow = overflow;
      before?.focus();
    };
  }, []);

  return createPortal(
    <div
      ref={ref}
      onClickCapture={(event) => {
        // A stray click must not throw away what was typed.
        if (!closeOnBackdrop && (event.target as HTMLElement).classList.contains('az-backdrop')) event.stopPropagation();
      }}
    >
      {children}
    </div>,
    document.body,
  );
}

export function SideDrawer({ title, description, footer, onClose, children }: {
  title: string; description?: ReactNode; footer?: ReactNode; onClose: () => void; children: ReactNode;
}) {
  return (
    <Overlay onClose={onClose} closeOnBackdrop>
      <Drawer title={title} description={description} footer={footer} onClose={onClose} width={560}>{children}</Drawer>
    </Overlay>
  );
}

/**
 * A dialog with a form. `onSubmit` may return a promise: the dialog closes when it resolves,
 * and shows the error message when it rejects.
 */
export function FormDialog({ title, description, submitLabel, submitIcon, danger, disabled, onSubmit, onClose, children }: {
  title: string;
  description?: ReactNode;
  submitLabel: string;
  submitIcon?: string;
  danger?: boolean;
  disabled?: boolean;
  onSubmit: () => unknown;
  onClose: () => void;
  children?: ReactNode;
}) {
  const formId = useId();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  async function submit() {
    setBusy(true);
    setError('');
    try {
      await onSubmit();
      onClose();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason));
      setBusy(false);
    }
  }

  return (
    <Overlay onClose={onClose} closeOnBackdrop={false}>
      <Modal
        title={title}
        {...(description ? { description } : {})}
        onClose={onClose}
        actions={
          <>
            <Button variant="secondary" onClick={onClose}>Cancel</Button>
            <Button type="submit" form={formId} variant={danger ? 'danger' : 'primary'} disabled={busy || disabled} {...(submitIcon ? { icon: submitIcon } : {})}>
              {submitLabel}
            </Button>
          </>
        }
      >
        <form id={formId} className="st-form" onSubmit={(event) => { event.preventDefault(); void submit(); }}>
          {children}
          {error && <Alert tone="bad" title="That did not work">{error}</Alert>}
        </form>
      </Modal>
    </Overlay>
  );
}
