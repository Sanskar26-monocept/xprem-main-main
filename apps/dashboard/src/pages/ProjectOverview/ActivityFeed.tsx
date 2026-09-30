import { useMemo, useState } from 'react';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { useNavigate } from 'react-router';
import { Activity, Box, Cpu, Layers } from 'lucide-react';
import { api, type BuildRecord } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { formatTimestamp } from '@/lib/utils';
import { shortRuntimeVersion } from '@/lib/update-format';
import { Button } from '@/components/ui/button';
import { Skeleton } from '@/components/ui/skeleton';
import { ApiError } from '@/components/APIError';
import { availabilityOf, describeVersion } from '@/pages/Builds/format';
import { byNewest, groupUpdates, platformNames, shortCommit, type PublishedGroup } from './data';
import { BranchRef, CardEmpty, CommitRef, PlatformMark } from './parts';

const UPDATES_PAGE_SIZE = 100;
const ENTRIES_PER_PAGE = 20;

type Entry =
  | { kind: 'update'; key: string; createdAt: string; group: PublishedGroup }
  | { kind: 'build'; key: string; createdAt: string; build: BuildRecord };

const headClass = 'px-5 py-3 text-left text-sm font-normal text-muted-foreground';
const cellClass = 'px-5 py-4 text-sm';

// The table under one timeline entry, rounded like EAS's.
const EntryTable = ({
  columns,
  children,
  onOpen,
}: {
  columns: string[];
  children: React.ReactNode;
  onOpen: () => void;
}) => (
  <div className="overflow-x-auto rounded-2xl border bg-card">
    <table className="w-full min-w-[640px]">
      <thead>
        <tr className="border-b">
          {columns.map(column => (
            <th key={column} className={headClass}>
              {column}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        <tr className="cursor-pointer hover:bg-accent/40" onClick={onOpen}>
          {children}
        </tr>
      </tbody>
    </table>
  </div>
);

const UpdateEntry = ({ group, onOpen }: { group: PublishedGroup; onOpen: () => void }) => (
  <EntryTable columns={['Update', 'Commit', 'Platforms', 'Runtime', 'Branch']} onOpen={onOpen}>
    <td className={`${cellClass} max-w-[320px] truncate font-medium`} title={group.title}>
      {group.title}
    </td>
    <td className={cellClass}>
      <CommitRef commit={shortCommit(group.commitHash)} />
    </td>
    <td className={cellClass}>
      <span className="flex items-center gap-2">
        {group.platforms.map(platform => (
          <PlatformMark key={platform} platform={platform} className="h-[18px]" />
        ))}
      </span>
    </td>
    <td className={cellClass}>
      <span className="inline-flex items-center gap-1.5">
        <Cpu className="h-4 w-4 text-muted-foreground" />
        {shortRuntimeVersion(group.runtimeVersion)}
      </span>
    </td>
    <td className={cellClass}>
      <BranchRef branch={group.branch} />
    </td>
  </EntryTable>
);

const BuildEntry = ({ build, onOpen }: { build: BuildRecord; onOpen: () => void }) => (
  <EntryTable
    columns={['Build', 'Version', 'Profile', 'Commit', 'Branch', 'Channel']}
    onOpen={onOpen}>
    <td className={`${cellClass} font-medium`}>
      <span className="flex items-center gap-2">
        <PlatformMark platform={build.platform} className="h-[18px]" />#{build.id}
        {availabilityOf(build) === 'expired' && (
          <span className="rounded-full border px-2 py-0.5 text-[11px] font-normal text-muted-foreground">
            Expired
          </span>
        )}
      </span>
    </td>
    <td className={cellClass}>{describeVersion(build)}</td>
    <td className={cellClass}>{build.buildProfile ?? '—'}</td>
    <td className={cellClass}>
      {shortCommit(build.commitHash) ? (
        <CommitRef commit={shortCommit(build.commitHash)} dirty={build.gitDirty} />
      ) : (
        '—'
      )}
    </td>
    <td className={cellClass}>{build.gitBranch ? <BranchRef branch={build.gitBranch} /> : '—'}</td>
    <td className={cellClass}>{build.channel}</td>
  </EntryTable>
);

// Everything published or uploaded for the app, newest first, as on the EAS
// Activity tab. xprem records neither who published an update nor who
// uploaded a build, so an entry says what happened rather than who did it.
export const ActivityFeed = () => {
  const { selectedAppId } = useSelectedApp();
  const navigate = useNavigate();
  const [shown, setShown] = useState(ENTRIES_PER_PAGE);

  const buildsQuery = useQuery({
    queryKey: ['builds', selectedAppId],
    queryFn: () => api.getBuilds(),
    enabled: !!selectedAppId,
  });
  const updatesQuery = useInfiniteQuery({
    queryKey: ['activity', 'updates', selectedAppId],
    queryFn: ({ pageParam }) =>
      api.getUpdateFeed({ limit: UPDATES_PAGE_SIZE, cursor: pageParam || undefined }),
    initialPageParam: '',
    getNextPageParam: page => page.nextCursor || undefined,
    enabled: !!selectedAppId,
  });

  const entries = useMemo(() => {
    const updates = updatesQuery.data?.pages.flatMap(page => page.items) ?? [];
    // Builds all arrive at once, updates a page at a time. Past the oldest
    // update loaded so far, an older update may still be unfetched, so builds
    // from there on wait for the next page rather than jump the queue.
    const oldestLoaded = updatesQuery.hasNextPage
      ? updates[updates.length - 1]?.createdAt
      : undefined;
    const cutoff = oldestLoaded ? new Date(oldestLoaded).getTime() : -Infinity;
    const all: Entry[] = [
      ...groupUpdates(updates).map(group => ({
        kind: 'update' as const,
        key: group.key,
        createdAt: group.createdAt,
        group,
      })),
      ...(buildsQuery.data ?? [])
        .filter(build => new Date(build.createdAt).getTime() >= cutoff)
        .map(build => ({
          kind: 'build' as const,
          key: `build:${build.id}`,
          createdAt: build.createdAt,
          build,
        })),
    ];
    return all.sort(byNewest);
  }, [buildsQuery.data, updatesQuery.data, updatesQuery.hasNextPage]);

  const loading = buildsQuery.isLoading || updatesQuery.isLoading;
  const error = buildsQuery.error ?? updatesQuery.error;
  const visible = entries.slice(0, shown);
  const more = entries.length > shown || updatesQuery.hasNextPage;

  const loadMore = () => {
    setShown(count => count + ENTRIES_PER_PAGE);
    if (entries.length <= shown + ENTRIES_PER_PAGE && updatesQuery.hasNextPage) {
      void updatesQuery.fetchNextPage();
    }
  };

  if (loading) {
    return (
      <div className="space-y-6">
        {[0, 1, 2].map(row => (
          <Skeleton key={row} className="h-36 rounded-2xl" />
        ))}
      </div>
    );
  }
  if (error) return <ApiError error={error} />;
  if (entries.length === 0) {
    return (
      <div className="rounded-2xl border bg-card">
        <CardEmpty icon={Activity} title="No activity yet" />
      </div>
    );
  }

  return (
    <div>
      <ol className="relative">
        {/* The timeline's spine, behind the entry icons. */}
        <span aria-hidden className="absolute bottom-0 left-5 top-5 w-px bg-border" />
        {visible.map(entry => {
          const Icon = entry.kind === 'update' ? Layers : Box;
          const headline =
            entry.kind === 'update'
              ? `An update was published for ${platformNames(entry.group.platforms)}`
              : `${platformNames([entry.build.platform])} build uploaded`;
          return (
            <li key={entry.key} className="relative pb-8 pl-16 last:pb-0">
              <span className="absolute left-0 top-0 flex h-10 w-10 items-center justify-center rounded-full border bg-card text-muted-foreground">
                <Icon className="h-4 w-4" />
              </span>
              <div className="mb-3 flex flex-wrap items-center justify-between gap-2 pt-2">
                <p className="text-sm font-medium">{headline}</p>
                <time dateTime={entry.createdAt} className="text-sm text-muted-foreground">
                  {formatTimestamp(entry.createdAt)}
                </time>
              </div>
              {entry.kind === 'update' ? (
                <UpdateEntry group={entry.group} onOpen={() => navigate(entry.group.path)} />
              ) : (
                <BuildEntry
                  build={entry.build}
                  onOpen={() => navigate(`/builds/${entry.build.id}`)}
                />
              )}
            </li>
          );
        })}
      </ol>
      {more && (
        <div className="mt-6 flex justify-center">
          <Button
            variant="outline"
            className="rounded-full"
            disabled={updatesQuery.isFetchingNextPage}
            onClick={loadMore}>
            {updatesQuery.isFetchingNextPage ? 'Loading…' : 'Load more'}
          </Button>
        </div>
      )}
    </div>
  );
};
