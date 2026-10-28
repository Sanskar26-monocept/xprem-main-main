import spawnAsync from '@expo/spawn-async';
import { Command, Flags } from '@oclif/core';
import fs from 'fs-extra';
import path from 'path';

import { getAuthHeaders, retrieveCredentials } from '../lib/auth';
import {
  BuildMetadata,
  UploadedBuild,
  buildUploadUrl,
  describeBuildHost,
  findReleaseApkAsync,
  formatSize,
  listProjectFilesAsync,
  projectFilesUrl,
} from '../lib/build';
import { resolveBuildProfileAsync } from '../lib/buildProfile';
import {
  Env,
  getPrivateExpoConfigAsync,
  requireExpoAppId,
  resolveServerUrl,
} from '../lib/expoConfig';
import { fetchWithRetriesRebuildingBody } from '../lib/fetch';
import Log from '../lib/log';
import { ora } from '../lib/ora';
import { isExpoInstalled } from '../lib/package';
import { resolvePackageRunner, splitPackageRunner } from '../lib/packageRunner';
import { runRemoteBuildAsync } from '../lib/remoteBuild';
import { resolveRuntimeVersionAsync } from '../lib/runtimeVersion';
import { resolveVcsClient } from '../lib/vcs';
import { Platform, resolveWorkflowAsync } from '../lib/workflow';

export default class Build extends Command {
  static override args = {};
  static override description =
    'Build an Android APK from an eas.json build profile, on this machine or on the self-hosted server (--remote), and print a shareable install link';
  static override examples = [
    '<%= config.bin %> <%= command.id %> --profile preview --remote',
    '<%= config.bin %> <%= command.id %> --channel production',
    '<%= config.bin %> <%= command.id %> --channel staging --clean',
    '<%= config.bin %> <%= command.id %> --channel production --apk ./app-release.apk',
  ];
  static override flags = {
    profile: Flags.string({
      description:
        'Build profile of eas.json (build.<name>): its channel, env and Gradle task apply to the build. Without an eas.json the profile name is the channel.',
      default: 'production',
    }),
    channel: Flags.string({
      description:
        "Channel the binary polls for updates, overriding the profile's. Exported as RELEASE_CHANNEL while the config is resolved and the app is built, and shown on the build in the dashboard.",
      required: false,
    }),
    remote: Flags.boolean({
      description:
        'Build on the server instead of this machine: the project is uploaded and the server runs Gradle (needs BUILD_SERVER_ENABLED on the server)',
      default: false,
    }),
    'no-wait': Flags.boolean({
      description: 'With --remote: queue the build and return without following it',
      default: false,
    }),
    platform: Flags.string({
      description: 'Only android is supported',
      options: ['android'],
      default: 'android',
    }),
    apk: Flags.string({
      description: 'Upload this existing APK instead of building one',
      required: false,
    }),
    clean: Flags.boolean({
      description:
        'Regenerate the android/ directory with `expo prebuild --clean` before building. Without it, prebuild only runs when android/ does not exist yet.',
      default: false,
    }),
    message: Flags.string({
      char: 'm',
      description: 'A short note shown on the install page. Defaults to the latest commit message.',
      required: false,
    }),
    serverUrl: Flags.string({
      description:
        'URL of the self-hosted update server. Defaults to updates.url from your Expo config, minus a trailing /manifest',
      required: false,
    }),
    packageRunner: Flags.string({
      description:
        'Package runner used to spawn the Expo CLI (npx, bunx, "pnpm exec"). Can also be set via EOAS_PACKAGE_RUNNER.',
      required: false,
    }),
  };

  public async run(): Promise<void> {
    const { flags } = await this.parse(Build);
    const credentials = retrieveCredentials();
    // Builds live on the control plane, which only accepts its own API keys.
    if (!credentials.token || !process.env.EOO_TOKEN) {
      Log.error(
        'EOO_TOKEN is not set. Create an API token in the dashboard (API tokens) and export it as EOO_TOKEN.'
      );
      process.exit(1);
    }
    const projectDir = process.cwd();
    if (!isExpoInstalled(projectDir)) {
      Log.error('Expo is not installed in this project. Please install Expo first.');
      process.exit(1);
    }
    const profile = await resolveBuildProfileAsync(projectDir, flags.profile).catch(e => {
      Log.error(e.message);
      process.exit(1);
    });
    if (flags.channel) {
      profile.channel = flags.channel;
    }
    const channel = profile.channel;
    const packageRunner = resolvePackageRunner(flags.packageRunner, projectDir);
    // RELEASE_CHANNEL is what a dynamic config reads to bake the channel
    // header into the binary; it must be the same for every step below.
    const env = { ...(process.env as Env), ...profile.env, RELEASE_CHANNEL: channel };

    const config = await getPrivateExpoConfigAsync(projectDir, { env, packageRunner });
    const serverUrl = await resolveServerUrl(config, flags.serverUrl).catch(e => {
      Log.error(e.message);
      process.exit(1);
    });
    const appId = requireExpoAppId(config);
    const vcsClient = resolveVcsClient(false);

    const runtimeVersion = (
      await resolveRuntimeVersionAsync({
        exp: config,
        platform: 'android',
        workflow: await resolveWorkflowAsync(projectDir, Platform.ANDROID, vcsClient),
        projectDir,
        env,
      })
    )?.runtimeVersion;

    if (flags.remote) {
      await this.buildOnServerAsync({
        flags,
        profile,
        serverUrl,
        appId,
        projectDir,
        credentials,
        vcsClient,
      });
      return;
    }

    let apkPath: string;
    let buildDurationMs: number | undefined;
    if (flags.apk) {
      apkPath = path.resolve(flags.apk);
      if (!(await fs.pathExists(apkPath))) {
        Log.error(`APK not found: ${apkPath}`);
        process.exit(1);
      }
    } else {
      const buildStart = Date.now();
      await this.buildReleaseApkAsync(
        projectDir,
        packageRunner,
        env,
        flags.clean,
        profile.gradleCommand
      );
      buildDurationMs = Date.now() - buildStart;
      const found = await findReleaseApkAsync(projectDir);
      if (!found) {
        Log.error(
          'The build finished but no APK was found in android/app/build/outputs/apk/release.'
        );
        process.exit(1);
      }
      apkPath = found;
    }

    const commitHash = await vcsClient.getCommitHashAsync().catch(() => undefined);
    let message = flags.message;
    if (!message && vcsClient.canGetLastCommitMessage()) {
      message = (await vcsClient.getLastCommitMessageAsync().catch(() => null)) ?? undefined;
    }
    const metadata: BuildMetadata = {
      channel,
      runtimeVersion: runtimeVersion ?? undefined,
      appVersion: config.version,
      versionCode: config.android?.versionCode?.toString(),
      message,
      commitHash,
      fileName: path.basename(apkPath),
      buildProfile: profile.name,
      gitBranch: (await vcsClient.getBranchNameAsync().catch(() => null)) ?? undefined,
      gitDirty: await vcsClient.hasUncommittedChangesAsync().catch(() => undefined),
      sdkVersion: config.sdkVersion,
      cliVersion: `eoas ${this.config.version}`,
      buildHost: describeBuildHost(),
      buildDurationMs,
    };

    const { size } = await fs.stat(apkPath);
    const uploadSpinner = ora(`📤 Uploading ${metadata.fileName} (${formatSize(size)})...`).start();
    const build = await this.uploadAsync(serverUrl, appId, apkPath, size, metadata, credentials);
    if (!build) {
      uploadSpinner.fail('❌ Upload failed');
      process.exit(1);
    }
    uploadSpinner.succeed('✅ Build uploaded');
    await this.sendProjectFilesAsync(serverUrl, appId, channel, build.id, projectDir, credentials);

    this.printBuild(build);
  }

  private printBuild(build: UploadedBuild): void {
    Log.newLine();
    Log.log(`📱 Install link (share it with testers): ${build.shareUrl}`);
    Log.log(`⬇️  Direct APK download: ${build.downloadUrl}`);
    if (build.expiresAt) {
      Log.log(`⏳ Link expires: ${new Date(build.expiresAt).toLocaleString()}`);
    }
    Log.gray(
      'Anyone with the link can install the build until it expires. Delete it from the dashboard (Builds) to revoke the link sooner.'
    );
  }

  // The server unpacks the uploaded project, runs Gradle and stores the APK as
  // a regular build; this follows its log until it is done.
  private async buildOnServerAsync(input: {
    flags: { 'no-wait': boolean; message?: string };
    profile: Awaited<ReturnType<typeof resolveBuildProfileAsync>>;
    serverUrl: string;
    appId: string;
    projectDir: string;
    credentials: ReturnType<typeof retrieveCredentials>;
    vcsClient: ReturnType<typeof resolveVcsClient>;
  }): Promise<void> {
    const { flags, profile, projectDir, vcsClient } = input;
    const files = await listProjectFilesAsync(projectDir);
    if (!files) {
      Log.error('Server builds upload the project through git: run this inside a git checkout.');
      process.exit(1);
    }
    let message = flags.message;
    if (!message && vcsClient.canGetLastCommitMessage()) {
      message = (await vcsClient.getLastCommitMessageAsync().catch(() => null)) ?? undefined;
    }
    const build = await runRemoteBuildAsync({
      serverUrl: input.serverUrl,
      appId: input.appId,
      projectDir,
      profile,
      files: files.filter(file => file !== '.env.xprem'),
      credentials: input.credentials,
      details: {
        message,
        commitHash: await vcsClient.getCommitHashAsync().catch(() => undefined),
        gitBranch: (await vcsClient.getBranchNameAsync().catch(() => null)) ?? undefined,
        gitDirty: await vcsClient.hasUncommittedChangesAsync().catch(() => undefined),
        cliVersion: `eoas ${this.config.version}`,
      },
      wait: !flags['no-wait'],
    });
    if (build) {
      Log.log('✅ Build ready');
      this.printBuild(build);
    }
  }

  // Sent after the upload, so a failure here never costs the build itself.
  private async sendProjectFilesAsync(
    serverUrl: string,
    appId: string,
    channel: string,
    buildId: number,
    projectDir: string,
    credentials: ReturnType<typeof retrieveCredentials>
  ): Promise<void> {
    const files = await listProjectFilesAsync(projectDir);
    if (!files) {
      Log.gray('Project files not listed: this is not a git checkout.');
      return;
    }
    try {
      const response = await fetchWithRetriesRebuildingBody(
        projectFilesUrl(serverUrl, appId, channel, buildId),
        () => ({
          method: 'POST',
          headers: { ...getAuthHeaders(credentials), 'Content-Type': 'application/json' },
          body: JSON.stringify({ files }),
        })
      );
      if (response.status === 404 || response.status === 405) {
        Log.gray('Project files not listed: the server does not support it yet.');
      } else if (!response.ok) {
        Log.gray(`Project files not listed: the server answered ${response.status}.`);
      } else {
        Log.log(`📂 Project files listed on the build's page: ${files.length}`);
      }
    } catch (e: any) {
      Log.gray(`Project files not listed: ${e.message}`);
    }
  }

  private async buildReleaseApkAsync(
    projectDir: string,
    packageRunner: string,
    env: Env,
    clean: boolean,
    gradleCommand: string
  ): Promise<void> {
    const androidDir = path.join(projectDir, 'android');
    if (clean || !(await fs.pathExists(androidDir))) {
      Log.log(`🧱 Generating native project (expo prebuild${clean ? ' --clean' : ''})...`);
      const [runnerCommand, runnerArgs] = splitPackageRunner(packageRunner);
      try {
        await spawnAsync(
          runnerCommand,
          [
            ...runnerArgs,
            'expo',
            'prebuild',
            '--platform',
            'android',
            '--no-install',
            ...(clean ? ['--clean'] : []),
          ],
          { cwd: projectDir, env, stdio: 'inherit', shell: process.platform === 'win32' }
        );
      } catch (e) {
        Log.error(`expo prebuild failed: ${e}`);
        process.exit(1);
      }
    }

    Log.log(`🏗️  Building the APK (gradlew ${gradleCommand}), this can take a few minutes...`);
    const gradlew = process.platform === 'win32' ? 'gradlew.bat' : './gradlew';
    try {
      // A .bat can only be spawned through a shell on current Node versions.
      await spawnAsync(gradlew, [gradleCommand], {
        cwd: androidDir,
        env,
        stdio: 'inherit',
        shell: process.platform === 'win32',
      });
    } catch (e) {
      Log.error(`Gradle build failed: ${e}`);
      process.exit(1);
    }
  }

  private async uploadAsync(
    serverUrl: string,
    appId: string,
    apkPath: string,
    size: number,
    metadata: BuildMetadata,
    credentials: ReturnType<typeof retrieveCredentials>
  ): Promise<UploadedBuild | null> {
    try {
      // The body is a one-shot stream, so each retry reopens the file.
      const response = await fetchWithRetriesRebuildingBody(
        buildUploadUrl(serverUrl, appId, metadata),
        () => ({
          method: 'POST',
          headers: {
            ...getAuthHeaders(credentials),
            'Content-Type': 'application/vnd.android.package-archive',
            'Content-Length': String(size),
          },
          body: fs.createReadStream(apkPath),
        })
      );
      if (!response.ok) {
        const text = await response.text();
        let detail = text;
        try {
          detail = JSON.parse(text).detail ?? text;
        } catch {
          // Plain-text error bodies (auth refusals) are shown as they are.
        }
        Log.error(`Server answered ${response.status}: ${detail.trim()}`);
        return null;
      }
      return (await response.json()) as UploadedBuild;
    } catch (e: any) {
      Log.error(`Could not reach ${serverUrl}: ${e.message}`);
      return null;
    }
  }
}
