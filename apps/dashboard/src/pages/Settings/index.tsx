import { useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Activity,
  Bell,
  ImagePlus,
  Lock,
  Settings2,
  ShieldAlert,
  Smartphone,
  Trash2,
} from 'lucide-react';
import clsx from 'clsx';
import { api, describeApiError } from '@/lib/api';
import { useSelectedApp } from '@/lib/SelectedAppContext';
import { useSettings } from '@/lib/SettingsContext';
import { useAppPermission } from '@/ee/lib/PermissionsContext';
import { useToast } from '@/hooks/use-toast';
import { PageHeader } from '@/components/PageHeader';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Skeleton } from '@/components/ui/skeleton';
import { Switch } from '@/components/ui/switch';
import { DeleteDialog } from '@/components/ui/delete-dialog';
import { AdminOnlyNote } from '@/components/ui/admin-only-note';
import { AppIcon } from '@/components/AppIcon';

const ICON_SIZE = 128;
const ICON_SOURCE_MAX_BYTES = 10 * 1024 * 1024;

// Centre-crops the picked image to a square and scales it to ICON_SIZE, so a
// stored icon is a few KB whatever was uploaded. WebP when the browser can
// encode it, PNG otherwise.
const imageToIcon = async (file: File): Promise<string> => {
  const bitmap = await createImageBitmap(file);
  const side = Math.min(bitmap.width, bitmap.height);
  const canvas = document.createElement('canvas');
  canvas.width = ICON_SIZE;
  canvas.height = ICON_SIZE;
  const context = canvas.getContext('2d');
  if (!context) throw new Error('Canvas is not available in this browser');
  context.drawImage(
    bitmap,
    (bitmap.width - side) / 2,
    (bitmap.height - side) / 2,
    side,
    side,
    0,
    0,
    ICON_SIZE,
    ICON_SIZE
  );
  bitmap.close();
  const webp = canvas.toDataURL('image/webp', 0.9);
  return webp.startsWith('data:image/webp') ? webp : canvas.toDataURL('image/png');
};

// Marks a setting whose controls are laid out but not wired to the server yet.
const ComingSoon = () => (
  <span className="rounded-full border border-sky-500/25 bg-sky-500/10 px-2 py-px text-[11px] font-medium text-sky-700 dark:text-sky-300">
    Coming soon
  </span>
);

const SettingsCard = ({
  icon: Icon,
  title,
  description,
  badge,
  tone = 'default',
  children,
}: {
  icon: typeof Bell;
  title: string;
  description: string;
  badge?: React.ReactNode;
  tone?: 'default' | 'danger';
  children: React.ReactNode;
}) => (
  <section
    className={clsx(
      'overflow-hidden rounded-xl border bg-card shadow-card',
      tone === 'danger' && 'border-destructive/30'
    )}>
    <div className="flex items-start gap-3 border-b px-5 py-4">
      <span
        className={clsx(
          'flex h-8 w-8 shrink-0 items-center justify-center rounded-lg',
          tone === 'danger'
            ? 'bg-destructive/10 text-destructive'
            : 'bg-muted text-muted-foreground'
        )}>
        <Icon className="h-4 w-4" strokeWidth={1.75} />
      </span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <h2 className="text-sm font-semibold">{title}</h2>
          {badge}
        </div>
        <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">{description}</p>
      </div>
    </div>
    <div className="divide-y">{children}</div>
  </section>
);

// One labelled control inside a card: what it is on the left, the control on
// the right.
const SettingRow = ({
  label,
  description,
  disabled,
  children,
}: {
  label: string;
  description?: React.ReactNode;
  disabled?: boolean;
  children: React.ReactNode;
}) => (
  <div className="flex flex-col gap-3 px-5 py-4 sm:flex-row sm:items-center sm:justify-between sm:gap-6">
    <div className={clsx('min-w-0', disabled && 'opacity-60')}>
      <p className="text-sm font-medium">{label}</p>
      {description && (
        <p className="mt-0.5 max-w-xl text-xs leading-relaxed text-muted-foreground">
          {description}
        </p>
      )}
    </div>
    <div className="shrink-0">{children}</div>
  </div>
);

const NOTIFICATION_EVENTS = [
  {
    id: 'build-uploaded',
    label: 'A build is uploaded',
    description: 'Someone ran eoas build and the binary is ready to install.',
  },
  {
    id: 'update-published',
    label: 'An update is published',
    description: 'A new over-the-air update reached a branch.',
  },
  {
    id: 'rollout-finished',
    label: 'A rollout finishes or is rolled back',
    description: 'A staged rollout reached 100%, or someone reverted it.',
  },
  {
    id: 'build-expiring',
    label: 'A build link is about to expire',
    description: 'Two days before a shared install link stops working.',
  },
];

// Email delivery is not built yet: the server has no mail service. The
// controls show what will be configurable and stay disabled until it is.
const EmailNotificationsCard = () => (
  <SettingsCard
    icon={Bell}
    title="Email notifications"
    description="Choose which events in this app send you an email."
    badge={<ComingSoon />}>
    {NOTIFICATION_EVENTS.map(event => (
      <SettingRow key={event.id} label={event.label} description={event.description} disabled>
        <Switch
          checked={event.id === 'build-uploaded' || event.id === 'rollout-finished'}
          onCheckedChange={() => {}}
          disabled
          aria-label={event.label}
        />
      </SettingRow>
    ))}
    <div className="flex items-center gap-2 bg-muted/30 px-5 py-3 text-xs text-muted-foreground">
      <Lock className="h-3.5 w-3.5 shrink-0" strokeWidth={1.75} />
      Email delivery is not set up on this server yet, so these settings cannot be changed.
    </div>
  </SettingsCard>
);

// Builds are always public today: anyone with the install link can download
// until it expires. Requiring sign-in is designed but not built.
const InternalDistributionCard = () => (
  <SettingsCard
    icon={Smartphone}
    title="Internal distribution"
    description="Who can install this app's builds from a shared link."
    badge={<ComingSoon />}>
    <SettingRow
      label="Unauthenticated access to builds"
      description="When on, anyone with an install link can download the build until the link expires. When off, testers have to sign in to the dashboard before the download starts."
      disabled>
      <Switch
        checked
        onCheckedChange={() => {}}
        disabled
        aria-label="Unauthenticated access to builds"
      />
    </SettingRow>
  </SettingsCard>
);

export const Settings = () => {
  const { CONTROL_PLANE_ENABLED } = useSettings();
  // Display gating only: the server re-checks each permission on its route.
  const canEditApp = useAppPermission('app:rename', 'admin-only');
  const canDeleteApp = useAppPermission('app:delete', 'admin-only');
  const { selectedAppId, refreshApps } = useSelectedApp();
  const { toast } = useToast();
  const queryClient = useQueryClient();

  const [displayName, setDisplayName] = useState('');
  const [isSavingName, setIsSavingName] = useState(false);
  const [isSavingIcon, setIsSavingIcon] = useState(false);
  const iconInput = useRef<HTMLInputElement>(null);
  const [isSavingIngestion, setIsSavingIngestion] = useState(false);
  const [showDeleteDialog, setShowDeleteDialog] = useState(false);
  const [isDeleting, setIsDeleting] = useState(false);

  const appQuery = useQuery({
    queryKey: ['appDetails', selectedAppId],
    queryFn: () => api.getApp(selectedAppId!),
    enabled: !!selectedAppId,
  });
  const app = appQuery.data;

  useEffect(() => {
    setDisplayName(app?.name ?? '');
  }, [app?.name]);

  if (!selectedAppId) {
    return (
      <div className="flex min-h-[400px] flex-col items-center justify-center rounded-xl border border-dashed bg-background p-8 text-center">
        <ShieldAlert className="mb-2 h-8 w-8 text-muted-foreground" />
        <p className="text-sm font-medium text-foreground">No app selected</p>
        <p className="mt-0.5 text-xs text-muted-foreground">
          Pick an app from the selector in the sidebar.
        </p>
      </div>
    );
  }

  const appLabel = app?.name || selectedAppId;
  const trimmedName = displayName.trim();
  const nameChanged = trimmedName !== '' && trimmedName !== (app?.name ?? '');
  const ingesting = !app?.observeIngestionPaused;
  const canEdit = CONTROL_PLANE_ENABLED && canEditApp;

  const saveName = async () => {
    if (!nameChanged) return;
    setIsSavingName(true);
    try {
      await api.updateAppName(trimmedName);
      await queryClient.invalidateQueries({ queryKey: ['appDetails', selectedAppId] });
      await refreshApps();
      toast({ title: 'Display name saved' });
    } catch (error) {
      toast({ ...describeApiError(error, 'Could not rename the app'), variant: 'destructive' });
    } finally {
      setIsSavingName(false);
    }
  };

  const saveIcon = async (icon: string, successTitle: string) => {
    setIsSavingIcon(true);
    try {
      await api.updateAppIcon(icon);
      await queryClient.invalidateQueries({ queryKey: ['appDetails', selectedAppId] });
      await refreshApps();
      toast({ title: successTitle });
    } catch (error) {
      toast({
        ...describeApiError(error, 'Could not change the app icon'),
        variant: 'destructive',
      });
    } finally {
      setIsSavingIcon(false);
    }
  };

  const pickIcon = async (file: File | undefined) => {
    if (!file) return;
    if (!file.type.startsWith('image/')) {
      toast({ title: 'Choose an image file', variant: 'destructive' });
      return;
    }
    if (file.size > ICON_SOURCE_MAX_BYTES) {
      toast({
        title: 'That image is too large',
        description: 'Use one under 10 MB.',
        variant: 'destructive',
      });
      return;
    }
    let icon: string;
    try {
      icon = await imageToIcon(file);
    } catch {
      toast({ title: 'Could not read that image', variant: 'destructive' });
      return;
    }
    await saveIcon(icon, 'App icon updated');
  };

  const setIngestion = async (on: boolean) => {
    setIsSavingIngestion(true);
    try {
      await api.updateObserveIngestion(!on);
      await queryClient.invalidateQueries({ queryKey: ['appDetails', selectedAppId] });
      toast({
        title: on ? 'Observe ingestion resumed' : 'Observe ingestion paused',
        description: on
          ? 'Telemetry from this app is recorded again.'
          : 'Telemetry from this app is now discarded.',
      });
    } catch (error) {
      toast({
        ...describeApiError(error, 'Could not change Observe ingestion'),
        variant: 'destructive',
      });
    } finally {
      setIsSavingIngestion(false);
    }
  };

  const deleteApp = async () => {
    setIsDeleting(true);
    try {
      await api.deleteApp();
      toast({
        title: 'App deleted',
        description: 'The app and everything it contained were removed.',
      });
      setShowDeleteDialog(false);
      await refreshApps();
    } catch (error) {
      toast({ ...describeApiError(error, 'Could not delete the app'), variant: 'destructive' });
    } finally {
      setIsDeleting(false);
    }
  };

  return (
    <div className="w-full">
      <PageHeader
        title="Settings"
        description={
          <>
            Settings for <span className="font-medium text-foreground">{appLabel}</span>. They apply
            to this app only.
          </>
        }
      />

      <div className="max-w-3xl space-y-6">
        {CONTROL_PLANE_ENABLED && !canEditApp && !canDeleteApp && (
          <AdminOnlyNote>
            You can view these settings but not change them. Ask an admin to grant you access.
          </AdminOnlyNote>
        )}

        {appQuery.isLoading ? (
          <div className="space-y-6">
            <Skeleton className="h-40 rounded-xl" />
            <Skeleton className="h-64 rounded-xl" />
          </div>
        ) : (
          <>
            <SettingsCard
              icon={Settings2}
              title="General"
              description="How this app is named across the dashboard.">
              <div className="flex items-center gap-4 border-b px-5 py-4">
                <AppIcon
                  icon={app?.icon}
                  name={app?.name}
                  id={selectedAppId}
                  className="h-16 w-16 rounded-xl text-2xl"
                />
                <div className="min-w-0 flex-1">
                  <p className="text-sm font-medium">App icon</p>
                  <p className="text-xs text-muted-foreground">
                    {CONTROL_PLANE_ENABLED
                      ? 'Shown next to the app in the dashboard. Square images work best; PNG, JPG or WebP.'
                      : 'Stateless servers have no database to keep an icon in.'}
                  </p>
                  <div className="mt-2 flex flex-wrap gap-2">
                    <input
                      ref={iconInput}
                      type="file"
                      accept="image/png,image/jpeg,image/webp"
                      className="hidden"
                      onChange={event => {
                        void pickIcon(event.target.files?.[0]);
                        event.target.value = '';
                      }}
                    />
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={!canEdit || isSavingIcon}
                      onClick={() => iconInput.current?.click()}>
                      <ImagePlus className="mr-1.5 h-4 w-4" />
                      {isSavingIcon ? 'Saving…' : app?.icon ? 'Change icon' : 'Upload icon'}
                    </Button>
                    {app?.icon && (
                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        disabled={!canEdit || isSavingIcon}
                        onClick={() => void saveIcon('', 'App icon removed')}>
                        Remove
                      </Button>
                    )}
                  </div>
                </div>
              </div>
              <form
                className="space-y-3 px-5 py-4"
                onSubmit={event => {
                  event.preventDefault();
                  void saveName();
                }}>
                <label htmlFor="app-display-name" className="block text-sm font-medium">
                  Display name
                </label>
                <div className="flex flex-col gap-2 sm:flex-row">
                  <Input
                    id="app-display-name"
                    value={displayName}
                    maxLength={100}
                    placeholder={selectedAppId}
                    disabled={!canEdit || isSavingName}
                    onChange={event => setDisplayName(event.target.value)}
                  />
                  <Button
                    type="submit"
                    size="sm"
                    className="h-10 shrink-0"
                    disabled={!canEdit || isSavingName || !nameChanged}>
                    {isSavingName ? 'Saving…' : 'Save'}
                  </Button>
                </div>
                <p className="text-xs text-muted-foreground">
                  {CONTROL_PLANE_ENABLED
                    ? 'Shown in the app selector, page titles and build share pages. The app ID never changes.'
                    : 'Stateless servers take the name from Expo, so it cannot be changed here.'}
                </p>
              </form>
            </SettingsCard>

            <EmailNotificationsCard />

            <InternalDistributionCard />

            {CONTROL_PLANE_ENABLED && (
              <SettingsCard
                icon={Activity}
                title="Observe"
                description="Telemetry that expo-observe sends from this app's devices.">
                <SettingRow
                  label="Data ingestion"
                  description={
                    ingesting
                      ? 'Launch metrics, events and logs from this app are recorded. Turn off to stop collecting them; data already collected is kept.'
                      : 'Paused: batches from this app are accepted and discarded, so the Metrics, Events and Logs pages stop updating. Turn on to record them again.'
                  }>
                  <Switch
                    checked={ingesting}
                    onCheckedChange={setIngestion}
                    disabled={!canEdit || isSavingIngestion}
                    aria-label="Observe data ingestion"
                  />
                </SettingRow>
              </SettingsCard>
            )}

            {CONTROL_PLANE_ENABLED && canDeleteApp && (
              <SettingsCard
                icon={Trash2}
                title="Danger zone"
                description="Actions here cannot be undone."
                tone="danger">
                <SettingRow
                  label="Delete this app"
                  description="Removes the app with all of its branches, channels, builds, tokens and published updates. Devices running it stop receiving updates.">
                  <Button variant="destructive" size="sm" onClick={() => setShowDeleteDialog(true)}>
                    <Trash2 className="h-3.5 w-3.5" /> Delete app
                  </Button>
                </SettingRow>
              </SettingsCard>
            )}
          </>
        )}
      </div>

      {CONTROL_PLANE_ENABLED && canDeleteApp && (
        <DeleteDialog
          isOpen={showDeleteDialog}
          onClose={() => setShowDeleteDialog(false)}
          onConfirm={deleteApp}
          isDeleting={isDeleting}
          title="Delete app"
          resourceName={appLabel}
          descriptionText="All branches, channels, builds, tokens and published updates will be permanently deleted. Devices running this app will stop receiving OTA updates."
          confirmButtonText="Delete app"
          isDeletingButtonText="Deleting…"
        />
      )}
    </div>
  );
};
