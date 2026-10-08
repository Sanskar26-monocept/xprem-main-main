import clsx from 'clsx';

// An app's icon: the uploaded image, or a tile with the first letter of its
// name for apps that have none. The tile's colour comes from the app's id, so
// each app keeps its own colour across the dashboard.
const TILE_COLORS = [
  'bg-blue-500/15 text-blue-700 dark:text-blue-300',
  'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
  'bg-amber-500/15 text-amber-700 dark:text-amber-300',
  'bg-violet-500/15 text-violet-700 dark:text-violet-300',
  'bg-rose-500/15 text-rose-700 dark:text-rose-300',
  'bg-cyan-500/15 text-cyan-700 dark:text-cyan-300',
];

const colorFor = (seed: string) => {
  let hash = 0;
  for (const char of seed) hash = (hash * 31 + char.charCodeAt(0)) >>> 0;
  return TILE_COLORS[hash % TILE_COLORS.length];
};

export const AppIcon = ({
  icon,
  name,
  id,
  className,
}: {
  icon?: string;
  name?: string;
  id: string;
  className?: string;
}) => {
  const label = name || id;
  if (icon) {
    return (
      <img
        src={icon}
        alt=""
        className={clsx('shrink-0 rounded-md bg-muted object-cover', className ?? 'h-5 w-5')}
      />
    );
  }
  return (
    <span
      aria-hidden="true"
      className={clsx(
        'flex shrink-0 items-center justify-center rounded-md text-[0.7em] font-semibold uppercase',
        colorFor(id),
        className ?? 'h-5 w-5'
      )}>
      {label.charAt(0)}
    </span>
  );
};
