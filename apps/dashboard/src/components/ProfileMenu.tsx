import { useEffect, useRef, useState } from 'react';
import { Link } from 'react-router';
import {
  Check,
  ChevronRight,
  CircleUser,
  Contrast,
  EllipsisVertical,
  Globe,
  LogOut,
  Monitor,
  Moon,
  Sun,
} from 'lucide-react';
import clsx from 'clsx';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { useCurrentUser } from '@/lib/CurrentUserContext';
import { landingPath } from '@/lib/basename';
import { ThemePreference, useTheme } from '@/lib/theme';

const themeOptions: Array<{ value: ThemePreference; label: string; icon: typeof Sun }> = [
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
  { value: 'system', label: 'System', icon: Monitor },
];

const itemClass =
  'flex w-full items-center gap-3 rounded-lg px-3 py-2.5 text-left text-sm text-foreground/90 outline-none transition-colors hover:bg-accent focus-visible:bg-accent';

// Accounts carry only an email, so the name shown is its local part and the
// avatar its first letter.
const displayName = (email: string) => email.split('@')[0] || email;

// The theme choice as a flyout beside the menu, opened by hovering or
// clicking its row. A short grace period lets the pointer cross the gap
// between the row and the flyout without it closing.
const ThemeSubmenu = () => {
  const { preference, setPreference } = useTheme();
  const [open, setOpen] = useState(false);
  const closeTimer = useRef<number | undefined>(undefined);
  const cancelClose = () => window.clearTimeout(closeTimer.current);
  const scheduleClose = () => {
    cancelClose();
    closeTimer.current = window.setTimeout(() => setOpen(false), 150);
  };
  useEffect(() => cancelClose, []);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className={clsx(itemClass, open && 'bg-accent')}
          onMouseEnter={() => {
            cancelClose();
            setOpen(true);
          }}
          onMouseLeave={scheduleClose}>
          <Contrast className="h-4 w-4 text-muted-foreground" strokeWidth={1.75} />
          <span className="flex-1">Theme</span>
          <ChevronRight className="h-4 w-4 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent
        side="right"
        align="start"
        sideOffset={10}
        className="w-44 rounded-xl p-1.5"
        onMouseEnter={cancelClose}
        onMouseLeave={scheduleClose}
        onOpenAutoFocus={event => event.preventDefault()}>
        {themeOptions.map(option => {
          const active = preference === option.value;
          return (
            <button
              key={option.value}
              type="button"
              aria-pressed={active}
              onClick={() => setPreference(option.value)}
              className={itemClass}>
              <option.icon className="h-4 w-4 text-muted-foreground" strokeWidth={1.75} />
              <span className="flex-1">{option.label}</span>
              {active && <Check className="h-4 w-4 text-primary" />}
            </button>
          );
        })}
      </PopoverContent>
    </Popover>
  );
};

// The account entry at the foot of the sidebar: who is signed in, and a menu
// for the things that belong to the person rather than to an app.
export const ProfileMenu = ({ onNavigate }: { onNavigate?: () => void }) => {
  const { user, isAdmin } = useCurrentUser();
  const [open, setOpen] = useState(false);
  const email = user?.email ?? '';
  const name = email ? displayName(email) : 'Account';
  const close = () => {
    setOpen(false);
    onNavigate?.();
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          title={email || undefined}
          className={clsx(
            'flex w-full items-center gap-3 rounded-xl border px-2.5 py-2 text-left transition-colors',
            open
              ? 'border-border bg-accent'
              : 'border-transparent hover:border-border hover:bg-accent/70'
          )}>
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-primary/15 text-sm font-semibold uppercase text-primary">
            {name.charAt(0)}
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-sm font-medium text-foreground">{name}</span>
            <span className="block truncate text-xs text-muted-foreground">
              {isAdmin ? 'Admin' : 'Member'}
            </span>
          </span>
          <EllipsisVertical className="h-4 w-4 shrink-0 text-muted-foreground" />
        </button>
      </PopoverTrigger>
      <PopoverContent
        side="top"
        align="start"
        sideOffset={8}
        className="w-[var(--radix-popover-trigger-width)] min-w-56 rounded-2xl p-1.5">
        {email && (
          <div className="border-b px-3 pb-2.5 pt-1.5">
            <p className="truncate text-sm font-medium">{name}</p>
            <p className="truncate text-xs text-muted-foreground">{email}</p>
          </div>
        )}
        <div className="space-y-0.5 pt-1.5">
          {/* The landing page lives outside the dashboard's router. */}
          <a href={landingPath()} className={itemClass} onClick={close}>
            <Globe className="h-4 w-4 text-muted-foreground" strokeWidth={1.75} />
            <span>Homepage</span>
          </a>
          <ThemeSubmenu />
          <Link to="/account" className={itemClass} onClick={close}>
            <CircleUser className="h-4 w-4 text-muted-foreground" strokeWidth={1.75} />
            <span>My account</span>
          </Link>
          <Link
            to="/logout"
            onClick={close}
            className={clsx(
              itemClass,
              'text-red-600 hover:bg-red-500/10 focus-visible:bg-red-500/10 dark:text-red-400'
            )}>
            <LogOut className="h-4 w-4" strokeWidth={1.75} />
            <span>Log out</span>
          </Link>
        </div>
      </PopoverContent>
    </Popover>
  );
};
