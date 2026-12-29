import { Link, Navigate, isRouteErrorResponse, useRouteError } from 'react-router';
import type { RouteObject } from 'react-router';
import { Alert, EmptyState } from './azrty';
import Agents from './pages/Agents';
import Episode from './pages/Episode';
import Item from './pages/Item';
import Project from './pages/Project';
import Projects from './pages/Projects';
import Queue from './pages/Queue';
import Shot from './pages/Shot';
import { Page } from './ui/common';
import { Shell } from './ui/shell';

function NotFound() {
  return (
    <Page title="Page not found" crumbs={['Page not found']}>
      <EmptyState icon="circle-help" title="There is no page here" description="The link may be old, or mistyped." action={<Link to="/projects">Show projects</Link>} />
    </Page>
  );
}

function Crash() {
  const error = useRouteError();
  const message = error instanceof Error ? error.message : isRouteErrorResponse(error) ? error.statusText : String(error);
  return <main className="st-page"><Alert tone="bad" title="This page stopped working" action={<a href="/">Reload the studio</a>}>{message}</Alert></main>;
}

export const routes: RouteObject[] = [
  {
    element: <Shell />,
    errorElement: <Crash />,
    children: [
      { index: true, element: <Navigate to="/projects" replace /> },
      { path: 'projects', element: <Projects /> },
      { path: 'projects/:projectId', element: <Navigate to="episodes" replace /> },
      { path: 'projects/:projectId/episodes', element: <Project tab="episodes" /> },
      { path: 'projects/:projectId/library', element: <Project tab="library" /> },
      { path: 'projects/:projectId/agents', element: <Project tab="agents" /> },
      { path: 'projects/:projectId/library/:itemId', element: <Item /> },
      { path: 'projects/:projectId/episodes/:episodeId', element: <Episode /> },
      { path: 'projects/:projectId/shots/:shotId', element: <Shot /> },
      { path: 'queue', element: <Queue /> },
      { path: 'agents', element: <Agents tab="agents" /> },
      { path: 'agents/models', element: <Agents tab="models" /> },
      { path: 'agents/pools', element: <Agents tab="pools" /> },
      { path: '*', element: <NotFound /> },
    ],
  },
];
