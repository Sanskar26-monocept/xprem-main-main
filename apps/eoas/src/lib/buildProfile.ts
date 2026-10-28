import fs from 'fs-extra';
import path from 'path';

// A build profile of eas.json, flattened: what a build of one channel needs.
export type BuildProfile = {
  name: string;
  // The channel the binary polls for updates; defaults to the profile name.
  channel: string;
  // Exposed to the build (config resolution and Gradle) and nothing else.
  env: Record<string, string>;
  // The Gradle task of the app module, e.g. assembleRelease.
  gradleCommand: string;
};

type RawProfile = {
  extends?: string;
  channel?: string;
  env?: Record<string, string>;
  android?: { buildType?: string; gradleCommand?: string };
};

const GRADLE_TASK = /^assemble[A-Z][A-Za-z0-9]*$/;

// resolveBuildProfileAsync reads `build.<name>` of eas.json, following
// `extends`. Without an eas.json (or without a production profile) the profile
// name simply is the channel, which is how `--channel` always behaved.
export async function resolveBuildProfileAsync(
  projectDir: string,
  name: string
): Promise<BuildProfile> {
  const easPath = path.join(projectDir, 'eas.json');
  let profiles: Record<string, RawProfile> = {};
  if (await fs.pathExists(easPath)) {
    try {
      profiles = (await fs.readJson(easPath)).build ?? {};
    } catch (e: any) {
      throw new Error(`eas.json is not valid JSON: ${e.message}`);
    }
  }

  if (!profiles[name]) {
    if (name === 'production' || !Object.keys(profiles).length) {
      return { name, channel: name, env: {}, gradleCommand: 'assembleRelease' };
    }
    throw new Error(
      `Build profile "${name}" is not defined in eas.json. Available: ${Object.keys(profiles).join(
        ', '
      )}.`
    );
  }

  const flatten = (profileName: string, seen: string[]): RawProfile => {
    const profile = profiles[profileName];
    if (!profile) {
      throw new Error(`Build profile "${profileName}" is not defined in eas.json.`);
    }
    if (seen.includes(profileName)) {
      throw new Error(`eas.json: profile "${profileName}" extends itself.`);
    }
    const parent = profile.extends ? flatten(profile.extends, [...seen, profileName]) : {};
    return {
      ...parent,
      ...profile,
      env: { ...parent.env, ...profile.env },
      android: { ...parent.android, ...profile.android },
    };
  };

  const profile = flatten(name, []);
  const buildType = profile.android?.buildType;
  if (buildType && buildType !== 'apk') {
    throw new Error(
      `Profile "${name}": android.buildType "${buildType}" is not supported, only "apk".`
    );
  }
  // EAS spells the task ":app:assembleRelease"; Gradle runs it from android/.
  const gradleCommand = (profile.android?.gradleCommand ?? 'assembleRelease').replace(/^:app:/, '');
  if (!GRADLE_TASK.test(gradleCommand)) {
    throw new Error(
      `Profile "${name}": android.gradleCommand must be an assemble task such as :app:assembleRelease.`
    );
  }
  return {
    name,
    channel: profile.channel ?? name,
    env: profile.env ?? {},
    gradleCommand,
  };
}
