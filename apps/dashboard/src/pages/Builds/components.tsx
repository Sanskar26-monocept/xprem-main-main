import { CircleX, Clock } from 'lucide-react';
import type { BuildRecord } from '@/lib/api';
import { formatRelativeTimestamp, formatTimestamp } from '@/lib/utils';
import { availabilityOf, PLATFORMS } from './format';

// "Expires in 13 days" or "Expired": the second half of a build's meta line.
export const ExpiryLabel = ({ build }: { build: BuildRecord }) => {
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
export const PlatformIcon = ({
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
