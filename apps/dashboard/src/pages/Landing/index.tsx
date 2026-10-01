import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import {
  Activity,
  ArrowRight,
  CloudDownload,
  Gauge,
  Hammer,
  HeartPulse,
  LayoutDashboard,
  LogIn,
  QrCode,
  Send,
  ShieldCheck,
  Split,
} from 'lucide-react';
import wordmark from '@/assets/xprem-wordmark.svg';
import wordmarkOnLight from '@/assets/xprem-wordmark-on-light.svg';
import { isAuthenticated } from '@/lib/auth';
import { dashboardBasename, landingPath, loginPath } from '@/lib/basename';
import './landing.css';

// The page carries <base href="/dashboard/"> for its assets, so a bare "#id"
// would resolve against /dashboard/ and leave the page. Section links name the
// page itself.
const section = (id: string) => `${landingPath()}#${id}`;

const FEATURES = [
  {
    icon: CloudDownload,
    title: 'Over-the-air updates',
    text: 'Push JavaScript updates to channels and branches, no store release needed.',
  },
  {
    icon: Split,
    title: 'Rollouts and rollbacks',
    text: 'Release to a share of devices first, and undo a bad update in one step.',
  },
  {
    icon: QrCode,
    title: 'Build distribution',
    text: 'Share test builds with an install link or a QR code testers can scan.',
  },
  {
    icon: HeartPulse,
    title: 'Update health',
    text: 'See how many devices took each update and which ones failed to launch.',
  },
  {
    icon: Activity,
    title: 'App telemetry',
    text: 'Sessions, startup times, events and errors, straight from your app.',
  },
  {
    icon: ShieldCheck,
    title: 'Self-hosted and signed',
    text: 'Code-signed updates served from your own server. Your data stays yours.',
  },
];

const STEPS = [
  {
    icon: Hammer,
    title: 'Build',
    text: 'Build your app and upload it. Testers install it from a link.',
  },
  { icon: Send, title: 'Publish', text: 'Run eoas publish to send an update to a channel.' },
  { icon: Gauge, title: 'Monitor', text: 'Watch adoption, launch failures and telemetry roll in.' },
];

// Rises into view the first time it scrolls on screen.
const Reveal = ({
  children,
  delay = 0,
  className = '',
}: {
  children: ReactNode;
  delay?: number;
  className?: string;
}) => {
  const ref = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(false);
  useEffect(() => {
    const node = ref.current;
    if (!node) return;
    if (!('IntersectionObserver' in window)) {
      setVisible(true);
      return;
    }
    const observer = new IntersectionObserver(
      entries => {
        if (entries.some(entry => entry.isIntersecting)) {
          setVisible(true);
          observer.disconnect();
        }
      },
      { rootMargin: '0px 0px -10% 0px' }
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, []);
  return (
    <div
      ref={ref}
      className={`landing-reveal ${visible ? 'is-visible' : ''} ${className}`}
      style={{ '--landing-delay': `${delay}ms` } as CSSProperties}>
      {children}
    </div>
  );
};

const Wordmark = ({ className }: { className: string }) => (
  <>
    <img src={wordmarkOnLight} alt="ReleaseX" className={`object-cover dark:hidden ${className}`} />
    <img src={wordmark} alt="ReleaseX" className={`hidden object-cover dark:block ${className}`} />
  </>
);

// A drawn impression of the dashboard, not a screenshot: an update rolling
// out, the devices taking it, and its health line. Placeholder content only.
const DashboardMock = () => (
  <div className="relative">
    <div className="absolute -inset-4 rounded-[28px] bg-primary/20 blur-2xl" aria-hidden />
    <div
      className="landing-rise relative overflow-hidden rounded-2xl border bg-card/90 shadow-elevated backdrop-blur"
      style={{ '--landing-delay': '250ms' } as CSSProperties}
      aria-hidden>
      <div className="flex items-center gap-1.5 border-b px-4 py-3">
        <span className="h-2.5 w-2.5 rounded-full bg-rose-400/80" />
        <span className="h-2.5 w-2.5 rounded-full bg-amber-400/80" />
        <span className="h-2.5 w-2.5 rounded-full bg-emerald-400/80" />
        <span className="ml-3 text-xs text-muted-foreground">Update groups</span>
      </div>
      <div className="space-y-4 p-5">
        <div className="rounded-xl border bg-background/60 p-4">
          <div className="flex items-center justify-between gap-3">
            <div className="min-w-0">
              <p className="truncate text-sm font-medium">Fix checkout button on Android</p>
              <p className="mt-0.5 text-xs text-muted-foreground">production · runtime 1.1.0</p>
            </div>
            <span className="flex shrink-0 items-center gap-1.5 rounded-full border border-emerald-400/30 bg-emerald-400/10 px-2.5 py-1 text-[11px] font-medium text-emerald-700 dark:text-emerald-300">
              <span className="landing-pulse h-1.5 w-1.5 rounded-full bg-current" />
              Rolling out
            </span>
          </div>
          <div className="mt-4 h-2 overflow-hidden rounded-full bg-secondary">
            <div className="landing-fill h-full w-[60%] rounded-full bg-gradient-to-r from-sky-400 to-primary" />
          </div>
          <div className="mt-2 flex justify-between text-[11px] text-muted-foreground">
            <span>60% of devices</span>
            <span>0 launch failures</span>
          </div>
        </div>

        <div className="grid grid-cols-3 gap-3">
          {[
            ['Devices', '1.2k'],
            ['Adoption', '84%'],
            ['Healthy', '99.8%'],
          ].map(([label, value], index) => (
            <div
              key={label}
              className="landing-rise rounded-xl border bg-background/60 p-3"
              style={{ '--landing-delay': `${500 + index * 120}ms` } as CSSProperties}>
              <p className="text-[11px] text-muted-foreground">{label}</p>
              <p className="mt-1 font-mono text-lg font-semibold tabular-nums">{value}</p>
            </div>
          ))}
        </div>

        <div className="rounded-xl border bg-background/60 p-4">
          <p className="text-[11px] text-muted-foreground">Adoption over time</p>
          <svg viewBox="0 0 300 80" className="mt-2 h-20 w-full" preserveAspectRatio="none">
            <path
              d="M0 74 C40 72 60 66 90 56 S150 30 190 22 S260 12 300 10 L300 80 L0 80 Z"
              fill="hsl(var(--primary))"
              fillOpacity={0.12}
            />
            <path
              className="landing-draw"
              pathLength={1}
              d="M0 74 C40 72 60 66 90 56 S150 30 190 22 S260 12 300 10"
              fill="none"
              stroke="hsl(var(--primary))"
              strokeWidth="2.5"
              strokeLinecap="round"
            />
          </svg>
        </div>
      </div>
    </div>
  </div>
);

// The product's front door at the server's root. Static: it asks the server
// for nothing, so it loads before anyone has signed in.
export const Landing = () => {
  const signedIn = isAuthenticated();
  const primaryHref = signedIn ? `${dashboardBasename()}/` : loginPath();
  const primaryLabel = signedIn ? 'Open dashboard' : 'Log in';
  const PrimaryIcon = signedIn ? LayoutDashboard : LogIn;

  useEffect(() => {
    document.title = 'ReleaseX · Self-hosted open source OTA updates for React Native apps';
    // Smooth section jumps, unless the reader asked for less motion.
    const root = document.documentElement;
    if (!window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      root.style.scrollBehavior = 'smooth';
    }
    return () => {
      root.style.scrollBehavior = '';
    };
  }, []);

  return (
    <div className="min-h-dvh overflow-x-hidden bg-background text-foreground">
      <header className="sticky top-0 z-30 border-b border-transparent bg-background/70 backdrop-blur-lg supports-[backdrop-filter]:bg-background/55">
        <div className="mx-auto flex h-16 max-w-6xl items-center justify-between gap-4 px-4 sm:px-6">
          <a href={section('top')} className="shrink-0" aria-label="ReleaseX home">
            <Wordmark className="h-9 w-36" />
          </a>
          <nav className="flex items-center gap-1 sm:gap-2" aria-label="Main">
            <a
              href={section('features')}
              className="hidden rounded-full px-3 py-2 text-sm text-muted-foreground hover:text-foreground sm:block">
              Features
            </a>
            <a
              href={section('how-it-works')}
              className="hidden rounded-full px-3 py-2 text-sm text-muted-foreground hover:text-foreground sm:block">
              How it works
            </a>
            <a
              href={primaryHref}
              className="ml-1 inline-flex h-10 items-center gap-2 rounded-full bg-primary px-5 text-sm font-medium text-primary-foreground shadow-card transition hover:brightness-110 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background">
              <PrimaryIcon className="h-4 w-4" />
              {primaryLabel}
            </a>
          </nav>
        </div>
      </header>

      <main id="top">
        {/* Hero */}
        <section className="relative isolate">
          <div aria-hidden className="pointer-events-none absolute inset-0 -z-10 overflow-hidden">
            <div className="landing-glow absolute -top-40 left-1/2 h-[520px] w-[820px] -translate-x-1/2 rounded-full bg-gradient-to-br from-sky-400/25 via-primary/20 to-indigo-500/20 blur-3xl" />
            <div className="absolute inset-0 bg-[radial-gradient(hsl(var(--border))_1px,transparent_1px)] [background-size:22px_22px] [mask-image:radial-gradient(ellipse_at_top,black_30%,transparent_75%)]" />
          </div>
          <div className="mx-auto grid max-w-6xl items-center gap-12 px-4 pb-20 pt-14 sm:px-6 md:pt-20 lg:grid-cols-[1.05fr_1fr] lg:gap-16 lg:pb-28">
            <div className="text-center lg:text-left">
              <p
                className="landing-rise inline-flex items-center gap-2 rounded-full border bg-card/70 px-3 py-1 text-xs text-muted-foreground backdrop-blur"
                style={{ '--landing-delay': '0ms' } as CSSProperties}>
                <span className="h-1.5 w-1.5 rounded-full bg-primary" />
                Self-hosted open source OTA updates for React Native apps
              </p>
              <h1
                className="landing-rise mt-6 font-display text-4xl font-semibold leading-[1.08] tracking-tight sm:text-5xl lg:text-6xl"
                style={{ '--landing-delay': '80ms' } as CSSProperties}>
                Ship updates to your apps,{' '}
                <span className="bg-gradient-to-r from-sky-400 to-primary bg-clip-text text-transparent">
                  on your own server.
                </span>
              </h1>
              <p
                className="landing-rise mx-auto mt-5 max-w-xl text-base text-muted-foreground sm:text-lg lg:mx-0"
                style={{ '--landing-delay': '160ms' } as CSSProperties}>
                ReleaseX brings over-the-air updates, build distribution and app health together in
                one dashboard you run yourself.
              </p>
              <div
                className="landing-rise mt-8 flex flex-col items-center justify-center gap-3 sm:flex-row lg:justify-start"
                style={{ '--landing-delay': '240ms' } as CSSProperties}>
                <a
                  href={primaryHref}
                  className="group inline-flex h-12 w-full items-center justify-center gap-2 rounded-full bg-primary px-7 text-sm font-medium text-primary-foreground shadow-elevated transition hover:brightness-110 sm:w-auto">
                  {primaryLabel}
                  <ArrowRight className="h-4 w-4 transition-transform group-hover:translate-x-0.5" />
                </a>
                <a
                  href={section('features')}
                  className="inline-flex h-12 w-full items-center justify-center rounded-full border bg-card/70 px-7 text-sm font-medium backdrop-blur transition hover:bg-accent sm:w-auto">
                  See features
                </a>
              </div>
            </div>
            <div className="mx-auto w-full max-w-lg lg:max-w-none">
              <DashboardMock />
            </div>
          </div>
        </section>

        {/* Features */}
        <section id="features" className="scroll-mt-20 border-t bg-card/30 py-20 sm:py-24">
          <div className="mx-auto max-w-6xl px-4 sm:px-6">
            <Reveal className="mx-auto max-w-2xl text-center">
              <p className="text-sm font-medium text-primary">Features</p>
              <h2 className="mt-2 font-display text-3xl font-semibold tracking-tight sm:text-4xl">
                Everything you need to release with confidence
              </h2>
            </Reveal>
            <div className="mt-12 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              {FEATURES.map(({ icon: Icon, title, text }, index) => (
                <Reveal key={title} delay={(index % 3) * 90}>
                  <article className="group h-full rounded-2xl border bg-card p-6 shadow-card transition duration-300 hover:-translate-y-1 hover:border-primary/40 hover:shadow-elevated">
                    <span className="flex h-11 w-11 items-center justify-center rounded-xl bg-primary/10 text-primary transition-colors group-hover:bg-primary group-hover:text-primary-foreground">
                      <Icon className="h-5 w-5" />
                    </span>
                    <h3 className="mt-5 font-display text-lg font-semibold">{title}</h3>
                    <p className="mt-2 text-sm leading-relaxed text-muted-foreground">{text}</p>
                  </article>
                </Reveal>
              ))}
            </div>
          </div>
        </section>

        {/* How it works */}
        <section id="how-it-works" className="scroll-mt-20 py-20 sm:py-24">
          <div className="mx-auto max-w-6xl px-4 sm:px-6">
            <Reveal className="mx-auto max-w-2xl text-center">
              <p className="text-sm font-medium text-primary">How it works</p>
              <h2 className="mt-2 font-display text-3xl font-semibold tracking-tight sm:text-4xl">
                From build to release in three steps
              </h2>
            </Reveal>
            <ol className="relative mt-14 grid gap-10 md:grid-cols-3 md:gap-6">
              {/* The line joining the steps, desktop only. */}
              <span
                aria-hidden
                className="absolute left-[16.6%] right-[16.6%] top-7 hidden h-px bg-gradient-to-r from-transparent via-border to-transparent md:block"
              />
              {STEPS.map(({ icon: Icon, title, text }, index) => (
                <Reveal key={title} delay={index * 140}>
                  <li className="relative text-center">
                    <span className="relative mx-auto flex h-14 w-14 items-center justify-center rounded-2xl border bg-card text-primary shadow-card">
                      <Icon className="h-6 w-6" />
                      <span className="absolute -right-2 -top-2 flex h-6 w-6 items-center justify-center rounded-full bg-primary text-[11px] font-semibold text-primary-foreground">
                        {index + 1}
                      </span>
                    </span>
                    <h3 className="mt-5 font-display text-lg font-semibold">{title}</h3>
                    <p className="mx-auto mt-2 max-w-xs text-sm leading-relaxed text-muted-foreground">
                      {text}
                    </p>
                  </li>
                </Reveal>
              ))}
            </ol>
          </div>
        </section>

        {/* Closing call to action */}
        <section className="px-4 pb-20 sm:px-6 sm:pb-24">
          <Reveal className="mx-auto max-w-6xl">
            <div className="relative isolate overflow-hidden rounded-3xl border bg-card px-6 py-14 text-center shadow-elevated sm:px-12">
              <div
                aria-hidden
                className="landing-glow absolute -bottom-32 left-1/2 -z-10 h-72 w-[620px] -translate-x-1/2 rounded-full bg-gradient-to-r from-sky-400/25 to-primary/25 blur-3xl"
              />
              <h2 className="font-display text-3xl font-semibold tracking-tight sm:text-4xl">
                Ready to ship?
              </h2>
              <p className="mx-auto mt-3 max-w-md text-muted-foreground">
                Sign in to publish updates, share builds and keep an eye on every release.
              </p>
              <a
                href={primaryHref}
                className="group mt-8 inline-flex h-12 items-center justify-center gap-2 rounded-full bg-primary px-7 text-sm font-medium text-primary-foreground shadow-elevated transition hover:brightness-110">
                {primaryLabel}
                <ArrowRight className="h-4 w-4 transition-transform group-hover:translate-x-0.5" />
              </a>
            </div>
          </Reveal>
        </section>
      </main>

      <footer className="border-t">
        <div className="mx-auto flex max-w-6xl flex-col items-center justify-between gap-4 px-4 py-8 text-sm text-muted-foreground sm:flex-row sm:px-6">
          <div className="flex items-center gap-3">
            <Wordmark className="h-7 w-28" />
            <span className="hidden sm:inline">Self-hosted open source OTA updates for React Native apps</span>
          </div>
          <p>© {new Date().getFullYear()} ReleaseX</p>
        </div>
      </footer>
    </div>
  );
};
