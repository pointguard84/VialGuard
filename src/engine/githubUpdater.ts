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

interface RawGithubContentEntry {
  name?: string;
  path?: string;
  sha?: string;
  size?: number;
  download_url?: string | null;
  type?: string;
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
      message: 'Noch keine neue Version veröffentlicht.',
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
      ? `Neue Version v${latestVersion} verfügbar.`
      : `Bereits aktuell (v${latestVersion}).`,
  };
}

/**
 * Evaluates a main-branch public/ directory listing (used when updates are pushed directly to main).
 */
export function evaluateMainBranchExeListing(
  entries: RawGithubContentEntry[],
  remoteVersion: string | null,
  currentVersion: string,
  preferredExeName: string
): GithubReleaseCheck {
  const targetLower = preferredExeName.trim().toLowerCase();
  const exeEntry =
    entries.find((e) => e.type === 'file' && (e.name ?? '').toLowerCase() === targetLower) ??
    entries.find((e) => e.type === 'file' && (e.name ?? '').toLowerCase().endsWith('.exe')) ??
    null;

  if (!exeEntry) {
    return {
      status: 'no-release',
      currentVersion,
      latestVersion: null,
      exeDownloadUrl: null,
      exeFileName: null,
      exeSizeBytes: null,
      releaseUrl: null,
      publishedAt: null,
      message: 'Aktuell ist noch keine neue Version veröffentlicht.',
    };
  }

  const rawUrl = exeEntry.download_url ?? null;
  const exeDownloadUrl = rawUrl && isTrustedGithubDownloadUrl(rawUrl) ? rawUrl : null;
  const cleanRemote = remoteVersion?.trim().replace(/^v/i, '') || null;
  const shortSha = (exeEntry.sha ?? '').slice(0, 7);
  const latestLabel = cleanRemote || (shortSha ? `Build ${shortSha}` : currentVersion);
  const hasNewer = cleanRemote !== null && compareSemver(cleanRemote, currentVersion) > 0;

  return {
    status: hasNewer ? 'update-available' : 'up-to-date',
    currentVersion,
    latestVersion: latestLabel,
    exeDownloadUrl,
    exeFileName: exeEntry.name ?? preferredExeName,
    exeSizeBytes: typeof exeEntry.size === 'number' ? exeEntry.size : null,
    releaseUrl: null,
    publishedAt: null,
    message: hasNewer
      ? `Neue Version v${latestLabel} verfügbar.`
      : `Bereits aktuell (v${currentVersion.replace(/^v/i, '')}).`,
  };
}

/**
 * Checks GitHub Releases first and automatically falls back to public/VialGuard.exe on main
 * so pushes to main work immediately without requiring manual GitHub Release tags.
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
      message: 'Update-Quelle ungültig.',
    };
  }

  try {
    const res = await fetch(`https://api.github.com/repos/${slug}/releases?per_page=1`, {
      headers: { Accept: 'application/vnd.github+json' },
    });

    if (res.ok) {
      const releases = (await res.json()) as RawGithubRelease[];
      if (Array.isArray(releases) && releases.length > 0) {
        const evaluated = evaluateGithubReleasePayload(releases[0], currentVersion, preferredExeName);
        if (evaluated.status === 'update-available' || evaluated.exeDownloadUrl) {
          return evaluated;
        }
      }
    }

    // Fallback: inspect public/ directory on main branch (works immediately after pushing to main)
    const dirRes = await fetch(`https://api.github.com/repos/${slug}/contents/public?ref=main`, {
      headers: { Accept: 'application/vnd.github+json' },
    });

    if (dirRes.ok) {
      const entries = (await dirRes.json()) as RawGithubContentEntry[];
      let remoteVersion: string | null = null;
      try {
        const verRes = await fetch(
          `https://raw.githubusercontent.com/${slug}/main/desktop-go/config.go`
        );
        if (verRes.ok) {
          const src = await verRes.text();
          const m = src.match(/AppVersion\s*=\s*"([^"]+)"/);
          if (m && m[1]) {
            remoteVersion = m[1].trim();
          }
        }
      } catch {
        // Optional version lookup failed; fall back gracefully
      }
      return evaluateMainBranchExeListing(
        Array.isArray(entries) ? entries : [],
        remoteVersion,
        currentVersion,
        preferredExeName
      );
    }

    if (res.status === 404 && dirRes.status === 404) {
      return {
        status: 'no-release',
        currentVersion,
        latestVersion: null,
        exeDownloadUrl: null,
        exeFileName: null,
        exeSizeBytes: null,
        releaseUrl: null,
        publishedAt: null,
        message: 'Aktuell ist noch keine neue Version veröffentlicht.',
      };
    }

    return {
      status: 'error',
      currentVersion,
      latestVersion: null,
      exeDownloadUrl: null,
      exeFileName: null,
      exeSizeBytes: null,
      releaseUrl: null,
      publishedAt: null,
      message: 'Update-Prüfung momentan nicht verfügbar. Bitte später erneut versuchen.',
    };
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
      message: 'Update-Server nicht erreichbar. Bitte Netzwerkverbindung prüfen.',
    };
  }
}
