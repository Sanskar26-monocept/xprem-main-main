// Copyright (c) 2026 Axel Marciano (Mercure Technologies). All rights reserved.
// This file is governed by the Mercure Technologies Enterprise Edition License
// (see ee/LICENSE); it is NOT covered by the MIT license of this repository.

import { lazy, Suspense } from 'react';
import { Navigate, useLocation, useParams, useSearchParams } from 'react-router';
import { Skeleton } from '@/components/ui/skeleton';
import { AdminOnlyNote } from '@/components/ui/admin-only-note';
import { useAppPermission } from '@/ee/lib/PermissionsContext';
import { FilterBar } from './FilterBar';
import { useObserveFilters } from './filters';
import { isObservePage, observePage, observePath, type ObservePage } from './navigation';
import { ProjectHeader, type ProjectTab } from '@/pages/ProjectOverview/ProjectHeader';

const DevelopDeploy = lazy(() =>
  import('@/pages/ProjectOverview/DevelopDeploy').then(module => ({
    default: module.DevelopDeploy,
  }))
);
const ActivityFeed = lazy(() =>
  import('@/pages/ProjectOverview/ActivityFeed').then(module => ({
    default: module.ActivityFeed,
  }))
);

const OverviewView = lazy(() =>
  import('./OverviewView').then(module => ({ default: module.OverviewView }))
);
const MetricsView = lazy(() =>
  import('./MetricsView').then(module => ({ default: module.MetricsView }))
);
const EventsView = lazy(() =>
  import('./EventsView').then(module => ({ default: module.EventsView }))
);
const DevicesView = lazy(() =>
  import('./DevicesView').then(module => ({ default: module.DevicesView }))
);
const IdentityAttributes = lazy(() =>
  import('./IdentityAttributes').then(module => ({ default: module.IdentityAttributes }))
);

// `page` is set by a route that names its page itself (/overview); the
// others read it from /observe/:page.
export const Observe = ({ page: fixedPage }: { page?: ObservePage }) => {
  const { page: fromPath } = useParams<{ page: string }>();
  const requested = fixedPage ?? fromPath;
  const { search } = useLocation();
  const page = observePage(requested);
  const filters = useObserveFilters(page.scopes);
  // Display gating only, the routes re-check it. 'any-member' because the
  // matching routes declare FallbackAnyMember: without an enterprise license
  // roles are not enforced, and these pages were open to every member before
  // the permissions existed. Hiding them here would contradict a server that
  // answers them.
  const allowed = useAppPermission(page.permission, 'any-member');
  // The Overview page doubles as the project's home, like EAS's: its own tab
  // switch, kept in the URL next to the filters so a reload stays on it.
  const [searchParams, setSearchParams] = useSearchParams();
  const projectTab: ProjectTab = searchParams.get('view') === 'activity' ? 'activity' : 'overview';
  const setProjectTab = (tab: ProjectTab) =>
    setSearchParams(
      current => {
        const next = new URLSearchParams(current);
        if (tab === 'activity') next.set('view', 'activity');
        else next.delete('view');
        return next;
      },
      { replace: true }
    );

  // One canonical URL per page, so the sidebar can highlight on an exact
  // match and a pasted link always points at a page that exists. The query
  // string carries the filters and must survive both redirects.
  if (requested === undefined || (!fixedPage && requested === 'overview')) {
    return <Navigate to={`${observePath('overview')}${search}`} replace />;
  }
  // The log tail is part of the event table now, and links to it are already
  // out there.
  if (requested === 'logs') return <Navigate to={`/observe/events${search}`} replace />;
  if (!isObservePage(requested)) {
    return <Navigate to={`${observePath('overview')}${search}`} replace />;
  }

  if (page.value === 'overview') {
    return (
      <div className="space-y-8">
        <ProjectHeader tab={projectTab} onTabChange={setProjectTab} />
        {projectTab === 'activity' ? (
          <Suspense fallback={<Skeleton className="h-[520px] rounded-xl" />}>
            <ActivityFeed />
          </Suspense>
        ) : (
          <>
            {/* Builds and updates answer to any viewer, telemetry to
                observe:read: the cards show whatever the tiles below do. */}
            <Suspense fallback={<Skeleton className="h-[480px] rounded-xl" />}>
              <DevelopDeploy />
            </Suspense>
            <section className="space-y-5">
              <div>
                <h2 className="font-display text-2xl font-semibold tracking-tight">
                  Devices &amp; telemetry
                </h2>
                <p className="mt-1 text-sm text-muted-foreground">{page.question}</p>
              </div>
              {!allowed && (
                <AdminOnlyNote>
                  You do not have permission to read this app telemetry. Ask an admin to grant you
                  access.
                </AdminOnlyNote>
              )}
              {allowed && <FilterBar filters={filters} showDimensions={false} />}
              {allowed && (
                <Suspense fallback={<Skeleton className="h-[520px] rounded-xl" />}>
                  <OverviewView filters={filters} />
                </Suspense>
              )}
            </section>
          </>
        )}
      </div>
    );
  }

  return (
    <div className="space-y-5">
      <header>
        <div className="flex items-center gap-2.5">
          <h1 className="font-display text-[26px] font-semibold tracking-tight">{page.label}</h1>
          {page.minimumSdk && (
            <span
              title={`Needs the expo-observe SDK ${page.minimumSdk} or later in your app`}
              className="rounded-full border border-primary/20 bg-primary/[0.07] px-2 py-0.5 font-mono text-[10px] text-primary">
              SDK {page.minimumSdk}+
            </span>
          )}
        </div>
        <p className="mt-1 text-sm text-muted-foreground">{page.question}</p>
      </header>

      {!allowed && (
        <AdminOnlyNote>
          {page.permission === 'observe:read'
            ? 'You do not have permission to read this app telemetry. Ask an admin to grant you access.'
            : 'You do not have permission to browse this app devices. Ask an admin to grant you access.'}
        </AdminOnlyNote>
      )}

      {allowed && !page.scopes.includes('none') && (
        <FilterBar filters={filters} showDimensions={page.value === 'metrics'} />
      )}

      {allowed && (
        <Suspense fallback={<Skeleton className="h-[520px] rounded-xl" />}>
          {page.value === 'metrics' && <MetricsView filters={filters} />}
          {page.value === 'events' && <EventsView filters={filters} />}
          {page.value === 'devices' && <DevicesView filters={filters} />}
          {page.value === 'attributes' && <IdentityAttributes />}
        </Suspense>
      )}
    </div>
  );
};
