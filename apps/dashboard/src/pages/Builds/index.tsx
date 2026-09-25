import { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { CircleCheck, CircleX, Clock, Copy, Download, ExternalLink, Trash2 } from 'lucide-react';
import { api, BuildRecord, describeApiError } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { useSettings } from '@/lib/SettingsContext';
import { formatRelativeTimestamp, formatTimestamp } from '@/lib/utils';
import { useToast } from '@/hooks/use-toast';
import { Button } from '@/components/ui/button';
import { Badge } from '@/components/ui/badge';
import { PageHeader } from '@/components/PageHeader';
import { DataTable } from '@/components/DataTable';
import { DeleteDialog } from '@/components/ui/delete-dialog';
import { GitCommitLink } from '@/components/GitCommitLink';
import { useAppPermission } from '@/ee/lib/PermissionsContext';
import apple from '@/assets/apple.svg';
import android from '@/assets/android.svg';

const BUILD_COMMAND = 'eoas build --channel production';

type PlatformFilter = 'all' | BuildRecord['platform'];

const PLATFORMS = {
  android: { label: 'Android', icon: android },
  ios: { label: 'iOS', icon: apple },
} as const;

const formatSize = (bytes: number) =>
  bytes >= 1 << 20 ? `${(bytes / (1 << 20)).toFixed(1)} MB` : `${Math.ceil(bytes / 1024)} KB`;

const describeVersion = (build: BuildRecord) => {
  if (!build.appVersion) return build.fileName;
  return build.versionCode ? `${build.appVersion} (${build.versionCode})` : build.appVersion;
};

// Links in their last two days are flagged so testers can be sent a new build
// before the old one stops installing.
const EXPIRING_SOON_MS = 2 * 24 * 60 * 60 * 1000;

type Availability = 'available' | 'expiring' | 'expired' | 'unknown';

// The page can stay open past a build's expiry, so the server's flag is
// rechecked against the clock. A server from before build expiry sends no
// expiresAt; its links never expire, but claiming "Available" would imply
// a deadline the page cannot show.
const availabilityOf = (build: BuildRecord): Availability => {
  if (!build.expiresAt) return 'unknown';
  const remaining = new Date(build.expiresAt).getTime() - Date.now();
  if (build.expired || remaining <= 0) return 'expired';
  return remaining <= EXPIRING_SOON_MS ? 'expiring' : 'available';
};

// The status mark leading each row, like the one on an EAS build.
const STATUS = {
  available: {
    label: 'Available',
    icon: CircleCheck,
    className: 'text-emerald-600 dark:text-emerald-400',
  },
  expiring: { label: 'Expires soon', icon: Clock, className: 'text-amber-600 dark:text-amber-400' },
  expired: { label: 'Expired', icon: CircleX, className: 'text-muted-foreground' },
  unknown: { label: 'Uploaded', icon: CircleCheck, className: 'text-muted-foreground' },
} as const;

// "Expires in 13 days" or "Expired": the second half of a row's meta line.
const ExpiryLabel = ({ build }: { build: BuildRecord }) => {
  const state = availabilityOf(build);
  if (state === 'unknown') return null;
  const expired = state === 'expired';
  const Icon = expired ? CircleX : Clock;
  return (
    <span
      className={`flex items-center gap-1 whitespace-nowrap ${
        state === 'expiring' ? 'text-amber-600 dark:text-amber-400' : ''
      }`}
      title={formatTimestamp(build.expiresAt, true) ?? undefined}>
      <Icon className="h-3.5 w-3.5" />
      {expired ? 'Expired' : `Expires ${formatRelativeTimestamp(build.expiresAt)}`}
    </span>
  );
};

// Height only: the Apple mark is 814x1000, so forcing it square stretches it.
const PlatformIcon = ({
  platform,
  className,
}: {
  platform: BuildRecord['platform'];
  className: string;
}) => (
  <img
    src={PLATFORMS[platform].icon}
    className={`w-auto brightness-0 dark:invert ${className}`}
    alt={PLATFORMS[platform].label}
  />
);

export const Builds = () => {
  // Display gating only: the server re-checks the permission on its route.
  const canDeleteBuilds = useAppPermission('update:publish', 'admin-only');
  const { selectedAppId } = useSelectedApp();
  const { CONTROL_PLANE_ENABLED } = useSettings();
  const { toast } = useToast();
  const queryClient = useQueryClient();
  const [buildToDelete, setBuildToDelete] = useState<BuildRecord | null>(null);
  const [isDeleting, setIsDeleting] = useState(false);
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

  const handleDelete = async () => {
    if (!buildToDelete) return;
    setIsDeleting(true);
    try {
      await api.deleteBuild(buildToDelete.id);
      queryClient.invalidateQueries({ queryKey: ['builds', selectedAppId] });
      toast({
        title: 'Build deleted',
        description: 'Its share link no longer works.',
      });
      setBuildToDelete(null);
    } catch (error) {
      toast({ ...describeApiError(error, 'Delete failed'), variant: 'destructive' });
    } finally {
      setIsDeleting(false);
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
            in your Expo project to build and upload a new one.
          </>
        }
      />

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
                      <span className="whitespace-nowrap font-medium">
                        {PLATFORMS[build.platform].label} build
                      </span>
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
                    {build.message && (
                      <div className="mt-0.5 max-w-md truncate text-xs text-muted-foreground/70">
                        {build.message}
                      </div>
                    )}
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
          {
            header: 'Share',
            id: 'share',
            cell: ({ row }: { row: { original: BuildRecord } }) =>
              availabilityOf(row.original) === 'expired' ? (
                <span className="whitespace-nowrap text-xs text-muted-foreground/70">
                  Link no longer works
                </span>
              ) : (
                <div className="flex items-center gap-1">
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => copy(row.original.shareUrl, 'Install link')}>
                    <Copy className="h-3.5 w-3.5" /> Copy link
                  </Button>
                  <Button variant="ghost" size="sm" className="h-8 w-8 p-0" asChild>
                    <a
                      href={row.original.shareUrl}
                      target="_blank"
                      rel="noreferrer"
                      title="Open install page">
                      <ExternalLink className="h-3.5 w-3.5" />
                    </a>
                  </Button>
                  <Button variant="ghost" size="sm" className="h-8 w-8 p-0" asChild>
                    <a href={row.original.downloadUrl} rel="noreferrer" title="Download APK">
                      <Download className="h-3.5 w-3.5" />
                    </a>
                  </Button>
                </div>
              ),
          },
          ...(canDeleteBuilds
            ? [
                {
                  header: '',
                  id: 'actions',
                  cell: ({ row }: { row: { original: BuildRecord } }) => (
                    <div className="text-right">
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => setBuildToDelete(row.original)}
                        className="h-8 w-8 p-0 text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                        title="Delete build">
                        <Trash2 />
                      </Button>
                    </div>
                  ),
                },
              ]
            : []),
        ]}
        data={visibleBuilds}
        emptyMessage={
          platformFilter === 'all'
            ? `No builds yet. Run "${BUILD_COMMAND}" to upload a release APK.`
            : `No ${PLATFORMS[platformFilter].label} builds yet.`
        }
      />

      <DeleteDialog
        isOpen={!!buildToDelete}
        onClose={() => setBuildToDelete(null)}
        onConfirm={handleDelete}
        isDeleting={isDeleting}
        title="Delete build"
        resourceName={buildToDelete ? describeVersion(buildToDelete) : undefined}
        descriptionText="Its install link stops working immediately for everyone it was shared with. Devices that already installed the APK are not affected."
        confirmButtonText="Delete build"
        isDeletingButtonText="Deleting…"
      />
    </div>
  );
};
