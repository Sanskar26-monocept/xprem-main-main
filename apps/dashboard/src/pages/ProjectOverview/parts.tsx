import type { ReactNode } from 'react';
import { GitBranch, GitCommitHorizontal } from 'lucide-react';
import apple from '@/assets/apple.svg';
import android from '@/assets/android.svg';

const PLATFORM_MARKS: Record<string, { src: string; label: string }> = {
  android: { src: android, label: 'Android' },
  ios: { src: apple, label: 'iOS' },
};

// Height only: the Apple mark is 814x1000, so forcing it square stretches it.
export const PlatformMark = ({
  platform,
  className = 'h-4',
}: {
  platform: string;
  className?: string;
}) => {
  const mark = PLATFORM_MARKS[platform];
  if (!mark) return <span className="text-xs text-muted-foreground">{platform}</span>;
  return (
    <img
      src={mark.src}
      title={mark.label}
      alt={mark.label}
      className={`w-auto shrink-0 brightness-0 opacity-80 dark:invert ${className}`}
    />
  );
};

export const CommitRef = ({ commit, dirty }: { commit?: string; dirty?: boolean }) =>
  commit ? (
    <span
      className="inline-flex items-center gap-1 font-mono"
      title={dirty ? 'Built with uncommitted changes' : undefined}>
      <GitCommitHorizontal className="h-3.5 w-3.5" />
      {commit}
      {dirty ? '*' : ''}
    </span>
  ) : null;

export const BranchRef = ({ branch }: { branch?: string }) =>
  branch ? (
    <span className="inline-flex min-w-0 items-center gap-1">
      <GitBranch className="h-3.5 w-3.5 shrink-0" />
      <span className="truncate">{branch}</span>
    </span>
  ) : null;

// One of the EAS overview's cards: a titled header, then rows or an empty state.
export const OverviewCard = ({
  icon: Icon,
  title,
  action,
  children,
}: {
  icon: typeof GitBranch;
  title: string;
  action?: ReactNode;
  children: ReactNode;
}) => (
  <section className="flex min-h-[220px] flex-col overflow-hidden rounded-2xl border bg-card shadow-card">
    <div className="flex items-center justify-between gap-3 border-b px-5 py-3.5">
      <h3 className="flex items-center gap-2 text-sm font-medium text-muted-foreground">
        <Icon className="h-4 w-4" />
        {title}
      </h3>
      {action}
    </div>
    {children}
  </section>
);

export const CardEmpty = ({
  icon: Icon,
  title,
  action,
}: {
  icon: typeof GitBranch;
  title: string;
  action?: ReactNode;
}) => (
  <div className="flex flex-1 flex-col items-center justify-center gap-3 px-5 py-8 text-center">
    <span className="flex h-12 w-12 items-center justify-center rounded-full border border-dashed text-muted-foreground">
      <Icon className="h-5 w-5" />
    </span>
    <p className="text-sm font-semibold">{title}</p>
    {action}
  </div>
);
