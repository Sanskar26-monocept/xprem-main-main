import { Credentials, getAuthHeaders } from './auth';
import { UploadedBuild, formatSize } from './build';
import { BuildProfile } from './buildProfile';
import Log from './log';
import { createSourceArchiveAsync } from './sourceArchive';

// What the server answers about a server-side build (handlers.BuildJobResponse).
export type BuildJob = {
  id: number;
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled';
  error?: string;
  build?: UploadedBuild;
};

type BuildJobLog = { log: string; length: number; status: BuildJob['status'] };

export type RemoteBuildInput = {
  serverUrl: string;
  appId: string;
  projectDir: string;
  profile: BuildProfile;
  // Paths of the project's files, from git.
  files: string[];
  credentials: Credentials;
  // Reported on the build's page in the dashboard.
  details: {
    message?: string;
    commitHash?: string;
    gitBranch?: string;
    gitDirty?: boolean;
    cliVersion?: string;
  };
  wait: boolean;
};

const POLL_INTERVAL_MS = 2000;
const MAX_POLL_FAILURES = 10;

const sleep = (ms: number): Promise<void> => new Promise(resolve => setTimeout(resolve, ms));

class ApiError extends Error {
  constructor(
    message: string,
    readonly status?: number
  ) {
    super(message);
  }
}

async function apiAsync<T>(
  url: string,
  credentials: Credentials,
  init: RequestInit = {}
): Promise<T> {
  let response: Response;
  try {
    response = await fetch(url, {
      ...init,
      headers: { ...getAuthHeaders(credentials), ...(init.headers as Record<string, string>) },
    });
  } catch (e: any) {
    throw new ApiError(`Could not reach ${url}: ${e.cause?.message ?? e.message}`);
  }
  if (!response.ok) {
    const text = await response.text();
    let detail = text;
    try {
      detail = JSON.parse(text).detail ?? text;
    } catch {
      // Plain-text error bodies (auth refusals) are shown as they are.
    }
    throw new ApiError(`Server answered ${response.status}: ${detail.trim()}`, response.status);
  }
  return (await response.json()) as T;
}

// runRemoteBuildAsync uploads the project, follows the server's build and
// returns the finished build; undefined when the build was only queued
// (--no-wait). It exits the process on failure, like the local build does.
export async function runRemoteBuildAsync(
  input: RemoteBuildInput
): Promise<UploadedBuild | undefined> {
  const { serverUrl, appId, profile, credentials } = input;
  const jobsUrl = `${serverUrl}/${encodeURIComponent(appId)}/buildJobs/${encodeURIComponent(
    profile.channel
  )}`;

  const { archive, count } = await createSourceArchiveAsync(input.projectDir, input.files);
  Log.log(`📦 Project archived: ${count} files, ${formatSize(archive.length)}`);
  const buildConfig = {
    profile: profile.name,
    gradleCommand: profile.gradleCommand,
    env: profile.env,
    ...input.details,
  };

  Log.log(`📤 Uploading to ${serverUrl} (profile ${profile.name}, channel ${profile.channel})...`);
  let job: BuildJob;
  try {
    job = await apiAsync<BuildJob>(jobsUrl, credentials, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/gzip',
        'X-Build-Config': Buffer.from(JSON.stringify(buildConfig)).toString('base64url'),
      },
      body: archive,
    });
  } catch (e: any) {
    Log.error(`Could not queue the build: ${e.message}`);
    process.exit(1);
  }
  Log.log(`🏗️  Build ${job.id} queued on the server.`);
  if (!input.wait) {
    Log.gray('Follow it in the dashboard (Builds), or run again without --no-wait.');
    return undefined;
  }

  // Ctrl+C stops the server build too, instead of leaving it running unseen.
  let interrupted = false;
  process.on('SIGINT', async () => {
    if (interrupted) {
      process.exit(130);
    }
    interrupted = true;
    Log.log('⏹  Canceling the server build...');
    try {
      await apiAsync(`${jobsUrl}/${job.id}/cancel`, credentials, { method: 'POST' });
    } catch (e: any) {
      Log.error(`Could not cancel: ${e.message}`);
    }
    process.exit(130);
  });

  Log.gray('Streaming the build log (Ctrl+C cancels the build):');
  let offset = 0;
  let failures = 0;
  for (;;) {
    try {
      const chunk = await apiAsync<BuildJobLog>(
        `${jobsUrl}/${job.id}/log?from=${offset}`,
        credentials
      );
      failures = 0;
      if (chunk.log) {
        process.stdout.write(chunk.log);
      }
      offset = chunk.length;
      // The status is read together with the log, so a final one means nothing is left.
      if (['succeeded', 'failed', 'canceled'].includes(chunk.status)) {
        break;
      }
    } catch (e: any) {
      // A blip must not abandon a build that keeps running on the server.
      if (e.status === 404 || ++failures > MAX_POLL_FAILURES) {
        Log.error(`Lost track of build ${job.id}: ${e.message}`);
        process.exit(1);
      }
    }
    await sleep(POLL_INTERVAL_MS);
  }

  const final = await apiAsync<BuildJob>(`${jobsUrl}/${job.id}`, credentials);
  if (final.status === 'succeeded' && final.build) {
    return final.build;
  }
  Log.error(
    final.status === 'canceled'
      ? `Build ${job.id} was canceled.`
      : `Build ${job.id} failed: ${final.error ?? 'see the log above'}`
  );
  process.exit(1);
}
