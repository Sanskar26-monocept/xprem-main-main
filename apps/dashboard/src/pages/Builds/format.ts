import { CircleCheck, CircleX, Clock } from 'lucide-react';
import type { BuildRecord } from '@/lib/api';
import apple from '@/assets/apple.svg';
import android from '@/assets/android.svg';

export const PLATFORMS = {
  android: { label: 'Android', icon: android },
  ios: { label: 'iOS', icon: apple },
} as const;

export const formatSize = (bytes: number) =>
  bytes >= 1 << 20 ? `${(bytes / (1 << 20)).toFixed(1)} MB` : `${Math.ceil(bytes / 1024)} KB`;

export const describeVersion = (build: BuildRecord) => {
  if (!build.appVersion) return build.fileName;
  return build.versionCode ? `${build.appVersion} (${build.versionCode})` : build.appVersion;
};

// "18m 57s", the way EAS prints a build time.
export const formatDuration = (ms: number) => {
  const seconds = Math.round(ms / 1000);
  if (seconds < 60) return `${seconds}s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ${seconds % 60}s`;
  return `${Math.floor(minutes / 60)}h ${minutes % 60}m`;
};

// Links in their last two days are flagged so testers can be sent a new build
// before the old one stops installing.
const EXPIRING_SOON_MS = 2 * 24 * 60 * 60 * 1000;

export type Availability = 'available' | 'expiring' | 'expired' | 'unknown';

// The page can stay open past a build's expiry, so the server's flag is
// rechecked against the clock. A server from before build expiry sends no
// expiresAt; its links never expire, but claiming "Available" would imply
// a deadline the page cannot show.
export const availabilityOf = (build: BuildRecord): Availability => {
  if (!build.expiresAt) return 'unknown';
  const remaining = new Date(build.expiresAt).getTime() - Date.now();
  if (build.expired || remaining <= 0) return 'expired';
  return remaining <= EXPIRING_SOON_MS ? 'expiring' : 'available';
};

// The status mark leading a build, like the one on an EAS build.
export const STATUS = {
  available: {
    label: 'Available',
    icon: CircleCheck,
    className: 'text-emerald-600 dark:text-emerald-400',
  },
  expiring: { label: 'Expires soon', icon: Clock, className: 'text-amber-600 dark:text-amber-400' },
  expired: { label: 'Expired', icon: CircleX, className: 'text-muted-foreground' },
  unknown: { label: 'Uploaded', icon: CircleCheck, className: 'text-muted-foreground' },
} as const;
