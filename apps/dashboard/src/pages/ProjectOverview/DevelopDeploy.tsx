import { useMemo } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router';
import { ArrowUpRight, Box, Layers } from 'lucide-react';
import { api, type BuildRecord } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { formatRelativeTimestamp, formatTimestamp } from '@/lib/utils';
import { Skeleton } from '@/components/ui/skeleton';
import { availabilityOf, describeVersion } from '@/pages/Builds/format';
import { byNewest, groupUpdates, isDevelopmentBuild, shortCommit } from './data';
import { BranchRef, CardEmpty, CommitRef, OverviewCard, PlatformMark } from './parts';

const ROWS_PER_CARD = 3;
// Enough updates to still fill three groups when each publish targets both platforms.
const UPDATES_TO_GROUP = 30;

const rowClass = 'block border-t px-5 py-3 first:border-t-0 hover:bg-accent/40';

const RowMeta = ({ children }: { children: React.ReactNode }) => (
  <div className="mt-1 flex min-w-0 items-center gap-3 text-sm text-muted-foreground">
    {children}
  </div>
);

const TimeAgo = ({ value }: { value: string }) => (
  <span className="whitespace-nowrap" title={formatTimestamp(value) ?? undefined}>
    {formatRelativeTimestamp(value)}
  </span>
);

const EmptyLink = ({ to, children }: { to: string; children: React.ReactNode }) => (
  <Link
    to={to}
    className="inline-flex items-center gap-1.5 rounded-full bg-secondary px-4 py-2 text-sm font-medium hover:bg-accent">
    {children}
    <ArrowUpRight className="h-4 w-4" />
  </Link>
);

const BuildRows = ({ builds }: { builds: BuildRecord[] }) => (
  <div>
    {builds.map(build => (
      <Link key={build.id} to={`/builds/${build.id}`} className={rowClass}>
        <div className="flex min-w-0 items-center gap-2 font-medium">
          <PlatformMark platform={build.platform} />
          <span className="truncate">
            {build.platform === 'ios' ? 'iOS' : 'Android'} build {describeVersion(build)}
          </span>
          {availabilityOf(build) === 'expired' && (
            <span className="shrink-0 rounded-full border px-2 py-0.5 text-[11px] font-normal text-muted-foreground">
              Expired
            </span>
          )}
        </div>
        <RowMeta>
          <TimeAgo value={build.createdAt} />
          <CommitRef commit={shortCommit(build.commitHash)} dirty={build.gitDirty} />
          <BranchRef branch={build.gitBranch} />
        </RowMeta>
      </Link>
    ))}
  </div>
);

const LoadingRows = () => (
  <div className="space-y-3 p-5">
    {[0, 1, 2].map(row => (
      <Skeleton key={row} className="h-10 rounded-lg" />
    ))}
  </div>
);

// "Develop & deploy" from the EAS project overview, limited to what xprem
// runs: builds split by profile, and the latest publishes. Submissions,
// workflows and hosting have no counterpart here, so they have no card.
export const DevelopDeploy = () => {
  const { selectedAppId } = useSelectedApp();
  const buildsQuery = useQuery({
    queryKey: ['builds', selectedAppId],
    queryFn: () => api.getBuilds(),
    enabled: !!selectedAppId,
  });
  const updatesQuery = useQuery({
    queryKey: ['overview', 'updates', selectedAppId],
    queryFn: () => api.getUpdateFeed({ limit: UPDATES_TO_GROUP }),
    enabled: !!selectedAppId,
  });

  const { development, production } = useMemo(() => {
    const builds = [...(buildsQuery.data ?? [])].sort(byNewest);
    return {
      development: builds.filter(isDevelopmentBuild).slice(0, ROWS_PER_CARD),
      production: builds.filter(build => !isDevelopmentBuild(build)).slice(0, ROWS_PER_CARD),
    };
  }, [buildsQuery.data]);
  const groups = useMemo(
    () => groupUpdates(updatesQuery.data?.items ?? []).slice(0, ROWS_PER_CARD),
    [updatesQuery.data]
  );

  const buildCard = (title: string, builds: BuildRecord[], empty: string) => (
    <OverviewCard
      icon={Box}
      title={title}
      action={
        builds.length > 0 && (
          <Link
            to="/builds"
            className="text-sm font-medium text-muted-foreground hover:text-foreground">
            View all
          </Link>
        )
      }>
      {buildsQuery.isLoading ? (
        <LoadingRows />
      ) : buildsQuery.isError ? (
        <CardEmpty icon={Box} title="Builds could not be loaded" />
      ) : builds.length > 0 ? (
        <BuildRows builds={builds} />
      ) : (
        <CardEmpty
          icon={Box}
          title={empty}
          action={<EmptyLink to="/builds">Go to Builds</EmptyLink>}
        />
      )}
    </OverviewCard>
  );

  return (
    <section className="space-y-4">
      <h2 className="font-display text-2xl font-semibold tracking-tight">Develop &amp; deploy</h2>
      <div className="grid gap-4 lg:grid-cols-2">
        {buildCard('Development builds', development, 'No development builds yet')}
        {buildCard('Production builds', production, 'No production builds yet')}
        <div className="lg:col-span-2">
          <OverviewCard
            icon={Layers}
            title="Updates"
            action={
              <Link
                to="/updates"
                className="text-sm font-medium text-muted-foreground hover:text-foreground">
                View all
              </Link>
            }>
            {updatesQuery.isLoading ? (
              <LoadingRows />
            ) : updatesQuery.isError ? (
              <CardEmpty icon={Layers} title="Updates could not be loaded" />
            ) : groups.length > 0 ? (
              <div>
                {groups.map(group => (
                  <Link key={group.key} to={group.path} className={rowClass}>
                    <div className="flex min-w-0 items-center gap-2 font-medium">
                      {group.platforms.map(platform => (
                        <PlatformMark key={platform} platform={platform} />
                      ))}
                      <span className="truncate">{group.title}</span>
                    </div>
                    <RowMeta>
                      <TimeAgo value={group.createdAt} />
                      <CommitRef commit={shortCommit(group.commitHash)} />
                      <BranchRef branch={group.branch} />
                    </RowMeta>
                  </Link>
                ))}
              </div>
            ) : (
              <CardEmpty
                icon={Layers}
                title="No updates yet"
                action={<EmptyLink to="/updates">Go to Update groups</EmptyLink>}
              />
            )}
          </OverviewCard>
        </div>
      </div>
    </section>
  );
};
