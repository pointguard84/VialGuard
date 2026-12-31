export interface GithubReleaseCheck {
  status: 'up-to-date' | 'update-available' | 'no-release' | 'invalid-repo' | 'error';
  currentVersion: string;
  latestVersion: string | null;
  exeDownloadUrl: string | null;
  exeFileName: string | null;
  exeSizeBytes: number | null;
  releaseUrl: string | null;
  publishedAt: string | null;
  message: string;
}

const REPO_SLUG_REGEX = /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/;

/**
 * Validates and normalizes a GitHub repository input (accepts "owner/repo" or full github.com URL).
 */
export function normalizeGithubRepoSlug(input: string): string | null {
  const trimmed = input.trim().replace(/\.git$/i, '').replace(/\/+$/, '');
  const urlMatch = trimmed.match(/^https?:\/\/(?:www\.)?github\.com\/([^/\s]+\/[^/\s]+)/i);
  const candidate = urlMatch ? urlMatch[1] : trimmed;
  return REPO_SLUG_REGEX.test(candidate) ? candidate : null;
}

/**
 * Compares two semantic version strings (e.g. "v1.2.0" vs "1.1.9").
 * Returns > 0 if a > b, < 0 if a < b, 0 if equal.
 */
export function compareSemver(a: string, b: string): number {
  const parse = (v: string) =>
    v
      .trim()
      .replace(/^v/i, '')
      .split('.')
      .map((part) => {
        const n = Number.parseInt(part.replace(/[^0-9].*$/, ''), 10);
        return Number.isFinite(n) ? n : 0;
      });

  const pa = parse(a);
  const pb = parse(b);
  const len = Math.max(pa.length, pb.length, 3);
  for (let i = 0; i < len; i++) {
    const diff = (pa[i] ?? 0) - (pb[i] ?? 0);
    if (diff !== 0) return diff;
  }
  return 0;
}

/**
 * Validates that an update download URL points strictly to HTTPS GitHub hosts.
 */
export function isTrustedGithubDownloadUrl(url: string): boolean {
  try {
    const parsed = new URL(url);
    if (parsed.protocol !== 'https:') return false;
    const host = parsed.hostname.toLowerCase();
    return (
      host === 'github.com' ||
      host.endsWith('.githubusercontent.com') ||
      host === 'api.github.com'
    );
  } catch {
    return false;
  }
}

interface RawGithubAsset {
  name?: string;
  browser_download_url?: string;
  size?: number;
}

interface RawGithubRelease {
  tag_name?: string;
  html_url?: string;
  published_at?: string;
  assets?: RawGithubAsset[];
}

/**
 * Pure parser for a GitHub Releases API response payload.
 */
export function evaluateGithubReleasePayload(
  payload: RawGithubRelease,
  currentVersion: string,
  preferredExeName: string
): GithubReleaseCheck {
  const latestVersion = (payload.tag_name ?? '').trim().replace(/^v/i, '') || null;
  const assets = Array.isArray(payload.assets) ? payload.assets : [];

  const targetLower = preferredExeName.trim().toLowerCase();
  const exeAsset =
    assets.find((a) => (a.name ?? '').toLowerCase() === targetLower) ??
    assets.find((a) => (a.name ?? '').toLowerCase().endsWith('.exe')) ??
    null;

  const rawUrl = exeAsset?.browser_download_url ?? null;
  const exeDownloadUrl = rawUrl && isTrustedGithubDownloadUrl(rawUrl) ? rawUrl : null;
  const hasNewer = latestVersion !== null && compareSemver(latestVersion, currentVersion) > 0;

  if (!latestVersion) {
    return {
      status: 'no-release',
      currentVersion,
      latestVersion: null,
      exeDownloadUrl: null,
      exeFileName: null,
      exeSizeBytes: null,
      releaseUrl: payload.html_url ?? null,
      publishedAt: null,
      message: 'Noch kein GitHub-Release gefunden.',
    };
  }

  return {
    status: hasNewer ? 'update-available' : 'up-to-date',
    currentVersion,
    latestVersion,
    exeDownloadUrl,
    exeFileName: exeAsset?.name ?? null,
    exeSizeBytes: typeof exeAsset?.size === 'number' ? exeAsset.size : null,
    releaseUrl: payload.html_url ?? null,
    publishedAt: payload.published_at ?? null,
    message: hasNewer
      ? `Neue Version v${latestVersion} auf GitHub verfügbar.`
      : `Aktuell (v${latestVersion} ist installiert).`,
  };
}

/**
 * Checks the real GitHub Releases API for the user's configured repository.
 */
export async function checkGithubLatestRelease(
  repoInput: string,
  currentVersion: string,
  preferredExeName: string
): Promise<GithubReleaseCheck> {
  const slug = normalizeGithubRepoSlug(repoInput);
  if (!slug) {
    return {
      status: 'invalid-repo',
      currentVersion,
      latestVersion: null,
      exeDownloadUrl: null,
      exeFileName: null,
      exeSizeBytes: null,
      releaseUrl: null,
      publishedAt: null,
      message: 'Ungültiges Format. Bitte „benutzer/repository“ angeben.',
    };
  }

  try {
    const res = await fetch(`https://api.github.com/repos/${slug}/releases/latest`, {
      headers: { Accept: 'application/vnd.github+json' },
    });

    if (res.status === 404) {
      return {
        status: 'no-release',
        currentVersion,
        latestVersion: null,
        exeDownloadUrl: null,
        exeFileName: null,
        exeSizeBytes: null,
        releaseUrl: `https://github.com/${slug}/releases`,
        publishedAt: null,
        message: `Kein Release unter ${slug} gefunden. Pushe den enthaltenen GitHub-Workflow, um automatisch eine fertige .exe zu bauen.`,
      };
    }

    if (!res.ok) {
      return {
        status: 'error',
        currentVersion,
        latestVersion: null,
        exeDownloadUrl: null,
        exeFileName: null,
        exeSizeBytes: null,
        releaseUrl: null,
        publishedAt: null,
        message: `GitHub API antwortete mit Status ${res.status}.`,
      };
    }

    const data = (await res.json()) as RawGithubRelease;
    return evaluateGithubReleasePayload(data, currentVersion, preferredExeName);
  } catch {
    return {
      status: 'error',
      currentVersion,
      latestVersion: null,
      exeDownloadUrl: null,
      exeFileName: null,
      exeSizeBytes: null,
      releaseUrl: null,
      publishedAt: null,
      message: 'Verbindung zu GitHub fehlgeschlagen. Prüfe Repository-Name und Netzwerk.',
    };
  }
}
