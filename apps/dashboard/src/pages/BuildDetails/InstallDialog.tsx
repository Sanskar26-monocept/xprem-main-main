import { useState } from 'react';
import { QRCodeSVG } from 'qrcode.react';
import { Check, ChevronRight, Copy, Smartphone } from 'lucide-react';
import type { BuildRecord } from '@/lib/api';
import { formatTimestamp } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { availabilityOf } from '@/pages/Builds/format';

const ANDROID_STEPS = [
  'Open the install link on the Android device: scan the code above, or send it the link below.',
  'Tap “Download APK” on the page that opens.',
  'Open the downloaded file from the notification or the Downloads app.',
  'If Android asks, allow your browser to install unknown apps, then go back and tap “Install”.',
  'If a build of the app signed with a different key is already installed, uninstall it first.',
];

// "Install on a test device": the build's install link as a QR code to scan,
// how to install an APK, and the link itself to send, like EAS's dialog.
const InstallDialog = ({
  build,
  open,
  onOpenChange,
}: {
  build: BuildRecord;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) => {
  const [copied, setCopied] = useState(false);
  const [showSteps, setShowSteps] = useState(false);
  const expires = build.expiresAt ? formatTimestamp(build.expiresAt) : null;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-[560px]">
        <DialogHeader>
          <DialogTitle className="text-xl">Install on a test device</DialogTitle>
          <DialogDescription className="pt-1 text-left">
            Anyone with the install link can install this build on an Android device
            {expires ? ` until the link expires on ${expires}` : ''}.
          </DialogDescription>
        </DialogHeader>

        <div className="space-y-6 pt-2">
          <section className="space-y-3">
            <div>
              <h3 className="text-sm font-semibold">Scan this code with a device</h3>
              <p className="text-sm text-muted-foreground">
                Open the Camera app and point it at this code. Then tap the link that appears.
              </p>
            </div>
            <div className="flex justify-center">
              {/* White and padded in both themes: scanners need the quiet zone. */}
              <div className="rounded-xl border bg-white p-4">
                <QRCodeSVG value={build.shareUrl} size={208} level="M" marginSize={0} />
              </div>
            </div>
          </section>

          <section className="overflow-hidden rounded-xl border">
            <button
              type="button"
              aria-expanded={showSteps}
              onClick={() => setShowSteps(value => !value)}
              className="flex w-full items-center gap-2 px-4 py-3 text-left text-sm font-medium hover:bg-accent/50">
              <ChevronRight
                className={`h-4 w-4 shrink-0 transition-transform ${showSteps ? 'rotate-90' : ''}`}
              />
              How to install this build on Android
            </button>
            {showSteps && (
              <ol className="list-decimal space-y-1.5 border-t px-4 py-3 pl-9 text-sm text-muted-foreground">
                {ANDROID_STEPS.map(step => (
                  <li key={step}>{step}</li>
                ))}
              </ol>
            )}
          </section>

          <section className="space-y-3">
            <div>
              <h3 className="text-sm font-semibold">Send a link to a device</h3>
              <p className="text-sm text-muted-foreground">
                Send and open the URL below to install it on a device.
              </p>
            </div>
            <div className="flex items-stretch overflow-hidden rounded-full border">
              <input
                readOnly
                value={build.shareUrl}
                aria-label="Install link"
                onFocus={event => event.currentTarget.select()}
                className="min-w-0 flex-1 bg-transparent px-4 py-2.5 font-mono text-xs text-primary outline-none"
              />
              <button
                type="button"
                title="Copy install link"
                className="flex w-12 shrink-0 items-center justify-center border-l text-muted-foreground hover:bg-accent hover:text-foreground"
                onClick={async () => {
                  try {
                    await navigator.clipboard.writeText(build.shareUrl);
                    setCopied(true);
                    setTimeout(() => setCopied(false), 1500);
                  } catch {
                    setCopied(false);
                  }
                }}>
                {copied ? (
                  <Check className="h-4 w-4 text-emerald-700 dark:text-emerald-300" />
                ) : (
                  <Copy className="h-4 w-4" />
                )}
                <span className="sr-only">Copy install link</span>
              </button>
            </div>
          </section>
        </div>
      </DialogContent>
    </Dialog>
  );
};

// The artifact card's main action, kept out of the ⋮ menu.
export const InstallButton = ({ build }: { build: BuildRecord }) => {
  const [open, setOpen] = useState(false);
  const expired = availabilityOf(build) === 'expired';
  return (
    <>
      <Button
        size="sm"
        className="h-9 gap-1.5 rounded-full px-4"
        disabled={expired}
        title={expired ? "This build's link has expired" : 'Install on a test device'}
        onClick={() => setOpen(true)}>
        <Smartphone className="h-4 w-4" />
        {expired ? 'Link expired' : 'Install'}
      </Button>
      {!expired && <InstallDialog build={build} open={open} onOpenChange={setOpen} />}
    </>
  );
};
