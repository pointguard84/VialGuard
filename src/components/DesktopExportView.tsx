import React, { useMemo, useState } from 'react';
import {
  Check,
  Copy,
  Download,
  RefreshCw,
  FolderArchive,
  ArrowUpCircle,
  AlertCircle,
} from 'lucide-react';
import type { AppConfig, UpdateChannel } from '../engine/types';
import { generateDesktopBundle } from '../engine/desktopGenerator';
import {
  checkGithubLatestRelease,
  normalizeGithubRepoSlug,
  type GithubReleaseCheck,
} from '../engine/githubUpdater';
import { buildZipArchive } from '../engine/zipBuilder';

interface DesktopExportViewProps {
  config: AppConfig;
  onUpdateConfig: (updater: (prev: AppConfig) => AppConfig) => void;
}

type ExportFileKey =
  | 'pythonApp'
  | 'githubWorkflowYml'
  | 'buildExeBat'
  | 'configJson'
  | 'requirementsTxt';

const EXPORT_FILES: Array<{
  key: ExportFileKey;
  filename: string;
  zipPath: string;
  summary: string;
}> = [
  {
    key: 'pythonApp',
    filename: 'vialguard_app.py',
    zipPath: 'vialguard_app.py',
    summary:
      'Log-freie Windows Desktop-App (DXCam + OpenCV + RapidOCR + Win32 Fokus-Hook + 1-Klick GitHub Auto-Updater)',
  },
  {
    key: 'githubWorkflowYml',
    filename: 'release-exe.yml',
    zipPath: '.github/workflows/release-exe.yml',
    summary:
      'GitHub Action: baut bei jedem Git-Push automatisch eine fertige VialGuard.exe auf Windows und veröffentlicht sie als Release',
  },
  {
    key: 'buildExeBat',
    filename: 'build_exe.bat',
    zipPath: 'build_exe.bat',
    summary:
      'Lokaler 1-Klick Windows-Compiler (erstellt dist\\VialGuard.exe ohne Konsolenfenster per PyInstaller)',
  },
  {
    key: 'configJson',
    filename: 'config.json',
    zipPath: 'config.json',
    summary:
      'Live synchronisierte Einstellungen: Ziel-App, Schwellwerte, Tasten, Zufalls-Intervalle, ROI und GitHub-Updater',
  },
  {
    key: 'requirementsTxt',
    filename: 'requirements.txt',
    zipPath: 'requirements.txt',
    summary: 'Abhängigkeiten für den lokalen oder GitHub-Actions Windows-Build',
  },
];

function triggerTextDownload(filename: string, content: string) {
  const blob = new Blob([content], { type: 'text/plain;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

function triggerBinaryDownload(filename: string, bytes: Uint8Array<ArrayBuffer>, mime: string) {
  const blob = new Blob([bytes], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

function formatMegabytes(bytes: number | null): string {
  if (!bytes || bytes <= 0) return '';
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

export const DesktopExportView: React.FC<DesktopExportViewProps> = ({
  config,
  onUpdateConfig,
}) => {
  const [selectedFile, setSelectedFile] = useState<ExportFileKey>('pythonApp');
  const [copied, setCopied] = useState(false);
  const [checking, setChecking] = useState(false);
  const [releaseCheck, setReleaseCheck] = useState<GithubReleaseCheck | null>(null);
  const [exeNotice, setExeNotice] = useState<string | null>(null);

  const bundle = useMemo(() => generateDesktopBundle(config), [config]);
  const activeMeta = EXPORT_FILES.find((f) => f.key === selectedFile) ?? EXPORT_FILES[0];
  const activeContent = bundle[selectedFile];
  const normalizedSlug = normalizeGithubRepoSlug(config.updater.githubRepo);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(activeContent);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      setCopied(false);
    }
  };

  const handleDownloadBuilderZip = () => {
    const zipBytes = buildZipArchive(
      EXPORT_FILES.map((f) => ({
        path: f.zipPath,
        content: bundle[f.key],
      }))
    );
    triggerBinaryDownload('VialGuard-Windows-EXE-Builder.zip', zipBytes, 'application/zip');
  };

  const handleCheckGithubUpdate = async () => {
    setChecking(true);
    setExeNotice(null);
    const result = await checkGithubLatestRelease(
      config.updater.githubRepo,
      config.updater.currentVersion,
      config.updater.exeAssetName
    );
    setReleaseCheck(result);
    setChecking(false);
  };

  const handleExeDownloadClick = async () => {
    setExeNotice(null);

    // 1. If we already found a real published .exe on the user's GitHub Release, download it directly!
    if (releaseCheck?.exeDownloadUrl) {
      const a = document.createElement('a');
      a.href = releaseCheck.exeDownloadUrl;
      a.download = releaseCheck.exeFileName ?? config.updater.exeAssetName;
      a.rel = 'noopener noreferrer';
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      return;
    }

    // 2. Otherwise check GitHub Releases live right now before falling back to the 1-click Windows EXE Builder ZIP
    if (normalizedSlug && normalizedSlug !== 'dein-name/vialguard') {
      setChecking(true);
      const check = await checkGithubLatestRelease(
        config.updater.githubRepo,
        config.updater.currentVersion,
        config.updater.exeAssetName
      );
      setReleaseCheck(check);
      setChecking(false);

      if (check.exeDownloadUrl) {
        const a = document.createElement('a');
        a.href = check.exeDownloadUrl;
        a.download = check.exeFileName ?? config.updater.exeAssetName;
        a.rel = 'noopener noreferrer';
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        return;
      }
    }

    // 3. No compiled Windows .exe exists on GitHub yet -> download the 1-click Windows Builder ZIP
    handleDownloadBuilderZip();
    setExeNotice(
      'Windows-.exe-Binaries können nicht direkt im Browser kompiliert werden. Das fertige Builder-Paket (VialGuard-Windows-EXE-Builder.zip) wurde heruntergeladen: Entpacken und build_exe.bat doppelklicken — oder nach GitHub pushen, damit GitHub Actions deine VialGuard.exe automatisch erzeugt.'
    );
  };

  const setUpdaterField = <K extends keyof AppConfig['updater']>(
    field: K,
    value: AppConfig['updater'][K]
  ) => {
    onUpdateConfig((prev) => ({
      ...prev,
      updater: { ...prev.updater, [field]: value },
    }));
  };

  return (
    <div className="mx-auto max-w-[1140px] space-y-6">
      {/* Primary EXE Download & Build Pipeline */}
      <section
        aria-labelledby="exe-download-heading"
        className="rounded-xl border border-white/[0.08] bg-[#12151C] p-6"
      >
        <div className="flex flex-col justify-between gap-4 border-b border-white/[0.06] pb-5 md:flex-row md:items-center">
          <div className="space-y-1">
            <h2
              id="exe-download-heading"
              className="font-display text-[16px] font-semibold text-[#F1F4F8]"
            >
              Windows Desktop-App (.exe) & 1-Klick-Build
            </h2>
            <p className="text-[13px] text-[#94A0B4]">
              Eigenständige Windows-Anwendung ohne Logging-Ballast — lädt deine kompilierte .exe direkt aus GitHub Releases oder als fertiges 1-Klick Windows-Build-Paket.
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2.5 shrink-0">
            <button
              type="button"
              onClick={handleDownloadBuilderZip}
              className="inline-flex items-center gap-2 rounded-lg border border-white/[0.12] bg-[#0B0D11] px-3.5 py-2 text-[13px] font-medium text-[#E2E8F0] transition-colors hover:border-white/[0.22] whitespace-nowrap shrink-0"
            >
              <FolderArchive className="h-4 w-4 text-[#94A0B4]" />
              <span>EXE-Builder (.zip)</span>
            </button>
            <button
              type="button"
              onClick={handleExeDownloadClick}
              disabled={checking}
              className="inline-flex items-center gap-2 rounded-lg bg-[#2563EB] px-4 py-2 text-[13px] font-medium text-white transition-colors hover:bg-[#1D4ED8] disabled:opacity-60 whitespace-nowrap shrink-0"
            >
              <Download className="h-4 w-4" />
              <span>
                {releaseCheck?.exeDownloadUrl
                  ? `${releaseCheck.exeFileName ?? config.updater.exeAssetName} herunterladen`
                  : `${config.updater.exeAssetName || 'VialGuard.exe'} herunterladen`}
              </span>
            </button>
          </div>
        </div>

        {exeNotice && (
          <div
            role="status"
            className="mt-4 flex items-start gap-2.5 rounded-lg border border-[#3B82F6]/30 bg-[#3B82F6]/10 px-4 py-3 text-[12.5px] leading-relaxed text-[#BFDBFE]"
          >
            <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-[#60A5FA]" />
            <span>{exeNotice}</span>
          </div>
        )}

        {/* 3 crisp steps for EXE + automatic GitHub build */}
        <div className="mt-5 grid grid-cols-1 gap-5 md:grid-cols-3">
          <div className="space-y-1">
            <div className="text-[13px] font-semibold text-[#F1F4F8]">
              01. Lokal zur .exe kompilieren
            </div>
            <p className="text-[12.5px] leading-relaxed text-[#94A0B4]">
              Entpacke die ZIP und starte <span className="font-mono text-[#CBD5E1]">build_exe.bat</span>. PyInstaller erzeugt in einem Durchlauf deine eigenständige <span className="font-mono text-[#CBD5E1]">dist\VialGuard.exe</span>.
            </p>
          </div>
          <div className="space-y-1">
            <div className="text-[13px] font-semibold text-[#F1F4F8]">
              02. Automatischer .exe-Build bei GitHub Push
            </div>
            <p className="text-[12.5px] leading-relaxed text-[#94A0B4]">
              Die enthaltene <span className="font-mono text-[#CBD5E1]">.github/workflows/release-exe.yml</span> kompiliert bei jedem Push automatisch eine neue <span className="font-mono text-[#CBD5E1]">VialGuard.exe</span> auf Windows inkl. SHA256-Prüfsumme.
            </p>
          </div>
          <div className="space-y-1">
            <div className="text-[13px] font-semibold text-[#F1F4F8]">
              03. Per Knopfdruck updaten
            </div>
            <p className="text-[12.5px] leading-relaxed text-[#94A0B4]">
              In der Desktop-App genügt ein Klick auf „GitHub Update“: Die neue .exe wird verifiziert, atomar ausgetauscht und sofort neu gestartet.
            </p>
          </div>
        </div>
      </section>

      {/* GitHub Auto-Updater Configuration & Live Check */}
      <section
        aria-labelledby="github-updater-heading"
        className="rounded-xl border border-white/[0.08] bg-[#12151C] p-6"
      >
        <div className="flex flex-col justify-between gap-4 border-b border-white/[0.06] pb-4 md:flex-row md:items-center">
          <div className="space-y-1">
            <h2
              id="github-updater-heading"
              className="font-display text-[16px] font-semibold text-[#F1F4F8]"
            >
              GitHub Auto-Updater
            </h2>
            <p className="text-[13px] text-[#94A0B4]">
              Verbinde dein GitHub-Repository, damit die Desktop-App per Knopfdruck automatisch aktualisiert wird, sobald du eine neue Version pushst.
            </p>
          </div>

          <button
            type="button"
            onClick={handleCheckGithubUpdate}
            disabled={checking}
            className="inline-flex items-center gap-2 rounded-lg border border-white/[0.12] bg-[#0B0D11] px-3.5 py-2 text-[12.5px] font-medium text-[#F1F4F8] transition-colors hover:border-white/[0.22] disabled:opacity-60 whitespace-nowrap shrink-0"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${checking ? 'animate-spin' : ''}`} />
            <span>{checking ? 'Prüfe GitHub…' : 'Jetzt auf GitHub prüfen'}</span>
          </button>
        </div>

        <div className="mt-5 grid grid-cols-1 gap-4 md:grid-cols-12">
          <div className="space-y-1.5 md:col-span-5">
            <label htmlFor="github-repo-input" className="block text-[12.5px] font-medium text-[#CBD5E1]">
              GitHub Repository (Benutzer/Repo)
            </label>
            <input
              id="github-repo-input"
              type="text"
              value={config.updater.githubRepo}
              onChange={(e) => setUpdaterField('githubRepo', e.target.value)}
              placeholder="z. B. mein-name/vialguard"
              className="h-10 w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3 font-mono text-[13px] text-[#F1F4F8] placeholder:text-[#4B5563] focus:border-[#3B82F6]"
            />
            {!normalizedSlug && config.updater.githubRepo.trim().length > 0 && (
              <p className="text-[11.5px] text-[#F59E0B]">
                Bitte im Format benutzer/repository angeben.
              </p>
            )}
          </div>

          <div className="space-y-1.5 md:col-span-2">
            <label htmlFor="app-version-input" className="block text-[12.5px] font-medium text-[#CBD5E1]">
              App-Version
            </label>
            <input
              id="app-version-input"
              type="text"
              value={config.updater.currentVersion}
              onChange={(e) => setUpdaterField('currentVersion', e.target.value)}
              placeholder="1.0.0"
              className="h-10 w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3 font-mono text-[13px] text-[#F1F4F8] tabular-nums focus:border-[#3B82F6]"
            />
          </div>

          <div className="space-y-1.5 md:col-span-2">
            <label htmlFor="github-branch-input" className="block text-[12.5px] font-medium text-[#CBD5E1]">
              Branch
            </label>
            <input
              id="github-branch-input"
              type="text"
              value={config.updater.branch}
              onChange={(e) => setUpdaterField('branch', e.target.value)}
              placeholder="main"
              className="h-10 w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3 font-mono text-[13px] text-[#F1F4F8] focus:border-[#3B82F6]"
            />
          </div>

          <div className="space-y-1.5 md:col-span-3">
            <span className="block text-[12.5px] font-medium text-[#CBD5E1]">Update-Kanal</span>
            <div className="inline-flex h-10 w-full rounded-lg border border-white/[0.08] bg-[#0B0D11] p-1">
              {(
                [
                  { id: 'releases-exe', label: 'Release .exe' },
                  { id: 'branch-push', label: 'Branch-Push' },
                ] as Array<{ id: UpdateChannel; label: string }>
              ).map((opt) => (
                <button
                  key={opt.id}
                  type="button"
                  onClick={() => setUpdaterField('channel', opt.id)}
                  className={`flex-1 rounded-md px-2 text-[12px] font-medium transition-colors whitespace-nowrap ${
                    config.updater.channel === opt.id
                      ? 'bg-white/[0.1] text-[#F1F4F8]'
                      : 'text-[#94A0B4] hover:text-[#E2E8F0]'
                  }`}
                >
                  {opt.label}
                </button>
              ))}
            </div>
          </div>
        </div>

        {/* Live GitHub Release Check Result */}
        {releaseCheck && (
          <div className="mt-4 flex flex-wrap items-center justify-between gap-3 border-t border-white/[0.06] pt-4 text-[12.5px]">
            <div className="flex items-center gap-2">
              <ArrowUpCircle
                className={`h-4 w-4 shrink-0 ${
                  releaseCheck.status === 'update-available'
                    ? 'text-[#10B981]'
                    : releaseCheck.status === 'up-to-date'
                    ? 'text-[#60A5FA]'
                    : 'text-[#F59E0B]'
                }`}
              />
              <span className="text-[#E2E8F0]">{releaseCheck.message}</span>
              {releaseCheck.exeSizeBytes && (
                <span className="font-mono text-[#94A0B4] tabular-nums">
                  · {formatMegabytes(releaseCheck.exeSizeBytes)}
                </span>
              )}
            </div>

            {releaseCheck.exeDownloadUrl && (
              <a
                href={releaseCheck.exeDownloadUrl}
                download={releaseCheck.exeFileName ?? config.updater.exeAssetName}
                rel="noopener noreferrer"
                className="inline-flex items-center gap-1.5 rounded-lg bg-[#10B981] px-3 py-1.5 text-[12px] font-medium text-[#062418] transition-colors hover:bg-[#34D399] whitespace-nowrap"
              >
                <Download className="h-3.5 w-3.5" />
                <span>v{releaseCheck.latestVersion} .exe laden</span>
              </a>
            )}
          </div>
        )}
      </section>

      {/* Synchronized Source & Workflow Viewer */}
      <section className="overflow-hidden rounded-xl border border-white/[0.08] bg-[#12151C]">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-white/[0.07] px-4 py-3">
          <div role="tablist" aria-label="Export-Dateien" className="flex flex-wrap items-center gap-1">
            {EXPORT_FILES.map((file) => {
              const active = selectedFile === file.key;
              return (
                <button
                  key={file.key}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setSelectedFile(file.key)}
                  className={`rounded-md px-3 py-1.5 font-mono text-[12px] font-medium transition-colors whitespace-nowrap ${
                    active
                      ? 'bg-white/[0.1] text-[#F1F4F8]'
                      : 'text-[#94A0B4] hover:text-[#E2E8F0]'
                  }`}
                >
                  {file.filename}
                </button>
              );
            })}
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={handleCopy}
              className="inline-flex items-center gap-1.5 rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3 py-1.5 text-[12px] font-medium text-[#E2E8F0] transition-colors hover:border-white/[0.2] whitespace-nowrap"
            >
              {copied ? <Check className="h-3.5 w-3.5 text-[#10B981]" /> : <Copy className="h-3.5 w-3.5" />}
              <span>{copied ? 'Kopiert' : 'Kopieren'}</span>
            </button>
            <button
              type="button"
              onClick={() => triggerTextDownload(activeMeta.filename, activeContent)}
              className="inline-flex items-center gap-1.5 rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3 py-1.5 text-[12px] font-medium text-[#E2E8F0] transition-colors hover:border-white/[0.2] whitespace-nowrap"
            >
              <Download className="h-3.5 w-3.5" />
              <span>{activeMeta.filename} laden</span>
            </button>
          </div>
        </div>

        <div className="border-b border-white/[0.05] bg-[#0E1117] px-4 py-2 text-[12px] text-[#94A0B4]">
          {activeMeta.summary}
        </div>

        <pre className="max-h-[440px] overflow-auto bg-[#0B0D11] p-4 font-mono text-[12px] leading-relaxed text-[#CBD5E1]">
          <code>{activeContent}</code>
        </pre>
      </section>
    </div>
  );
};
