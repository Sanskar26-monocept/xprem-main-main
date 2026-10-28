import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link, useNavigate } from 'react-router';
import { api, BuildRecord } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { useSettings } from '@/lib/SettingsContext';
import { formatRelativeTimestamp, formatTimestamp } from '@/lib/utils';
import { useToast } from '@/hooks/use-toast';
import { Badge } from '@/components/ui/badge';
import { PageHeader } from '@/components/PageHeader';
import { DataTable } from '@/components/DataTable';
import { GitCommitLink } from '@/components/GitCommitLink';
import { availabilityOf, describeVersion, formatSize, PLATFORMS, STATUS } from './format';
import { ExpiryLabel, PlatformIcon } from './components';
import { ServerBuilds } from './ServerBuilds';

const BUILD_COMMAND = 'eoas build --remote --profile production';

type PlatformFilter = 'all' | BuildRecord['platform'];

export const Builds = () => {
  const { selectedAppId } = useSelectedApp();
  const { CONTROL_PLANE_ENABLED } = useSettings();
  const { toast } = useToast();
  const navigate = useNavigate();
  const [platformFilter, setPlatformFilter] = useState<PlatformFilter>('all');

  const buildsQuery = useQuery({
    queryKey: ['builds', selectedAppId],
    queryFn: () => api.getBuilds(),
    enabled: !!selectedAppId,
  });
  // The app's repository URL turns a commit hash into a link to the commit.
  const appDetailsQuery = useQuery({
    queryKey: ['appDetails', selectedAppId],
    queryFn: () => api.getApp(selectedAppId!),
    enabled: !!selectedAppId && CONTROL_PLANE_ENABLED,
  });

  const builds = buildsQuery.data ?? [];
  const visibleBuilds =
    platformFilter === 'all' ? builds : builds.filter(build => build.platform === platformFilter);
  const countFor = (filter: PlatformFilter) =>
    filter === 'all' ? builds.length : builds.filter(build => build.platform === filter).length;

  const copy = async (text: string, what: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast({ title: 'Copied', description: `${what} copied to your clipboard.` });
    } catch {
      toast({ title: 'Copy failed', description: text, variant: 'destructive' });
    }
  };

  return (
    <div className="w-full">
      <PageHeader
        title="Builds"
        description={
          <>
            Release APKs uploaded from the CLI, each with a public install link you can share with
            testers until it expires (15 days after upload by default). Run{' '}
            <button
              type="button"
              onClick={() => copy(BUILD_COMMAND, 'Command')}
              className="rounded border bg-muted px-1.5 py-0.5 font-mono text-xs text-foreground hover:bg-accent"
              title="Copy command">
              {BUILD_COMMAND}
            </button>{' '}
            in your Expo project to build on this server (one profile per channel, from eas.json), or
            drop --remote to build on your machine and upload the APK.
          </>
        }
      />

      <ServerBuilds />

      {builds.length > 0 && (
        <div className="mb-3 flex w-fit rounded-lg border bg-muted/40 p-1">
          {(['all', 'android', 'ios'] as const).map(option => {
            const selected = platformFilter === option;
            return (
              <button
                key={option}
                type="button"
                aria-pressed={selected}
                onClick={() => setPlatformFilter(option)}
                className={`flex h-8 items-center gap-1.5 rounded-md px-3 text-xs transition ${
                  selected
                    ? 'bg-card font-medium text-foreground shadow-card'
                    : 'text-muted-foreground hover:text-foreground'
                }`}>
                {option !== 'all' && <PlatformIcon platform={option} className="h-3.5" />}
                {option === 'all' ? 'All' : PLATFORMS[option].label}
                <span className="text-muted-foreground/70">{countFor(option)}</span>
              </button>
            );
          })}
        </div>
      )}

      <DataTable
        loading={buildsQuery.isLoading}
        columns={[
          {
            header: 'Build',
            id: 'build',
            cell: ({ row }: { row: { original: BuildRecord } }) => {
              const build = row.original;
              const status = STATUS[availabilityOf(build)];
              return (
                <div className="flex min-w-0 items-center gap-3">
                  <status.icon
                    className={`h-6 w-6 shrink-0 ${status.className}`}
                    aria-label={status.label}
                  />
                  <div className="min-w-0">
                    <div className="flex items-center gap-2" title={build.fileName}>
                      <PlatformIcon platform={build.platform} className="h-3.5" />
                      <Link
                        to={`/builds/${build.id}`}
                        className="whitespace-nowrap font-medium hover:underline">
                        {PLATFORMS[build.platform].label} build
                      </Link>
                      {build.appVersion && (
                        <span className="whitespace-nowrap font-mono text-xs text-muted-foreground">
                          v{describeVersion(build)}
                        </span>
                      )}
                    </div>
                    <div className="mt-0.5 flex items-center gap-3 text-xs text-muted-foreground">
                      <span
                        className="whitespace-nowrap"
                        title={formatTimestamp(build.createdAt, true) ?? undefined}>
                        {formatRelativeTimestamp(build.createdAt)}
                      </span>
                      <ExpiryLabel build={build} />
                    </div>
                  </div>
                </div>
              );
            },
          },
          {
            header: 'Git ref',
            accessorKey: 'commitHash',
            cell: ({ row }: { row: { original: BuildRecord } }) =>
              row.original.commitHash ? (
                <GitCommitLink
                  commitHash={row.original.commitHash}
                  gitUrl={appDetailsQuery.data?.gitUrl}
                />
              ) : (
                <span className="text-muted-foreground/60">—</span>
              ),
          },
          {
            header: 'Channel',
            accessorKey: 'channel',
            cell: ({ row }: { row: { original: BuildRecord } }) => (
              <Badge variant="outline">{row.original.channel}</Badge>
            ),
          },
          {
            header: 'Runtime',
            accessorKey: 'runtimeVersion',
            cell: ({ row }: { row: { original: BuildRecord } }) => (
              <span className="font-mono text-xs text-muted-foreground">
                {row.original.runtimeVersion || '—'}
              </span>
            ),
          },
          {
            header: 'Size',
            accessorKey: 'size',
            cell: ({ row }: { row: { original: BuildRecord } }) => (
              <span className="whitespace-nowrap text-muted-foreground">
                {formatSize(row.original.size)}
              </span>
            ),
          },
          {
            header: 'Uploaded',
            accessorKey: 'createdAt',
            cell: ({ row }: { row: { original: BuildRecord } }) => (
              <div>
                <div
                  className="whitespace-nowrap text-muted-foreground"
                  title={formatTimestamp(row.original.createdAt, true) ?? undefined}>
                  {formatRelativeTimestamp(row.original.createdAt) ?? '—'}
                </div>
                {row.original.uploadedBy && (
                  <div className="text-xs text-muted-foreground/70">
                    by {row.original.uploadedBy}
                  </div>
                )}
              </div>
            ),
          },
        ]}
        data={visibleBuilds}
        onRowClick={build => navigate(`/builds/${build.id}`)}
        emptyMessage={
          platformFilter === 'all'
            ? `No builds yet. Run "${BUILD_COMMAND}" to upload a release APK.`
            : `No ${PLATFORMS[platformFilter].label} builds yet.`
        }
      />
    </div>
  );
};
