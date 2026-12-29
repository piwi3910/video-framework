import { useQuery } from '@tanstack/react-query';
import { createContext, use, useEffect, useMemo, useState } from 'react';
import type { ReactNode } from 'react';
import { NavLink, Outlet, ScrollRestoration, useLocation } from 'react-router';
import { api } from '../api/client';
import { useLiveUpdates } from '../api/events';
import type { LiveState } from '../api/events';
import { keys } from '../api/keys';
import { Icon, IconButton, Logo, Topbar } from '../azrty';
import { ChatProvider, useChat } from './chat';
import { Toasts } from './toast';

const ShellContext = createContext<{ topbar: (crumbs: ReactNode[]) => ReactNode }>({ topbar: () => null });
export const useShell = () => use(ShellContext);

const LIVE_LABEL: Record<LiveState, string> = { connecting: 'Connecting', live: 'Live', reconnecting: 'Reconnecting' };

function useTheme() {
  const [theme, setTheme] = useState(() => (document.documentElement.dataset.theme === 'light' ? 'light' : 'dark'));
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try { localStorage.setItem('studio-theme', theme); } catch { /* private mode: the choice lasts for this visit */ }
  }, [theme]);
  return [theme, () => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))] as const;
}

function ChatToggle() {
  const { place, open, toggle } = useChat();
  if (!place) return null;
  return <IconButton icon="message-square" label={open ? 'Hide chat' : 'Talk to an agent'} aria-expanded={open} onClick={toggle} />;
}

export function Shell() {
  const live = useLiveUpdates();
  const [theme, toggleTheme] = useTheme();
  const [menuOpen, setMenuOpen] = useState(false);
  const { pathname } = useLocation();
  const queue = useQuery({ queryKey: keys.queue, queryFn: api.queue });

  useEffect(() => setMenuOpen(false), [pathname]);
  useEffect(() => {
    if (!menuOpen) return;
    const before = document.activeElement as HTMLElement | null;
    document.querySelector<HTMLElement>('#sidebar button')?.focus();
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') setMenuOpen(false); };
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
      before?.focus();
    };
  }, [menuOpen]);

  const context = useMemo(() => ({
    topbar: (crumbs: ReactNode[]) => (
      <div className="st-topbar">
        <span className="st-menu-button">
          <IconButton icon="menu" label="Open menu" aria-expanded={menuOpen} aria-controls="sidebar" onClick={() => setMenuOpen(true)} />
        </span>
        <Topbar live={false} crumbs={crumbs}>
          <span className={`st-live st-live--${live}`} role="status">
            {live === 'reconnecting' ? <Icon name="wifi-off" size={13} /> : <span className="az-dot" />}
            <span className="st-live__label">{LIVE_LABEL[live]}</span>
          </span>
          <ChatToggle />
          <IconButton icon={theme === 'dark' ? 'sun' : 'moon'} label={theme === 'dark' ? 'Use light theme' : 'Use dark theme'} onClick={toggleTheme} />
        </Topbar>
      </div>
    ),
  }), [live, theme, menuOpen, toggleTheme]);

  const links = [
    { to: '/projects', label: 'Projects', icon: 'folder' },
    { to: '/queue', label: 'Queue', icon: 'list-ordered', badge: queue.data?.paused ? 'Paused' : undefined },
    { to: '/agents', label: 'Agents and models', icon: 'bot' },
  ];

  return (
    <ShellContext value={context}>
      <a className="st-skip" href="#content">Skip to content</a>
      <ChatProvider>{(panel) => (
      <div className="st-shell">
        {menuOpen && <div className="st-scrim" onClick={() => setMenuOpen(false)} />}
        <aside id="sidebar" className={`az-sidebar st-sidebar${menuOpen ? ' st-sidebar--open' : ''}`}>
          <div className="st-brand">
            <Logo variant="mark" size={28} />
            <span>Azrty Studio</span>
            <span className="st-menu-button"><IconButton icon="x" label="Close menu" onClick={() => setMenuOpen(false)} /></span>
          </div>
          <nav className="az-nav st-nav" aria-label="Main">
            {links.map((link) => (
              <NavLink key={link.to} to={link.to} className={({ isActive }) => `az-nav__item${isActive ? ' az-nav__item--active' : ''}`}>
                <Icon name={link.icon} size={17} />
                <span>{link.label}</span>
                {link.badge && <span className="az-nav__badge">{link.badge}</span>}
              </NavLink>
            ))}
          </nav>
        </aside>
        <div className="st-main"><Outlet /></div>
        {panel}
      </div>
      )}</ChatProvider>
      <Toasts />
      <ScrollRestoration />
    </ShellContext>
  );
}
