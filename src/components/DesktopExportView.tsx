import React, { useMemo, useState } from 'react';
import {
  Check,
  CheckCircle2,
  Copy,
  Download,
  RefreshCw,
  FolderArchive,
  ArrowUpCircle,
  AlertCircle,
} from 'lucide-react';
import { FIXED_GITHUB_REPO, type AppConfig } from '../engine/types';
import { buildUserConfigPayload, generateDesktopBundle } from '../engine/desktopGenerator';
import {
  checkGithubLatestRelease,
  type GithubReleaseCheck,
} from '../engine/githubUpdater';
import { buildZipArchive } from '../engine/zipBuilder';
import { embedConfigIntoExe, isWindowsPeExecutable } from '../engine/exePatcher';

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
      'Optionaler Python-Quellcode (DXCam + OpenCV + RapidOCR + Win32 Fokus-Hook + integrierter 1-Klick-Updater)',
  },
  {
    key: 'githubWorkflowYml',
    filename: 'release-exe.yml',
    zipPath: '.github/workflows/release-exe.yml',
    summary:
      'Automatischer Windows-Build-Workflow: erzeugt bei jedem Push eine neue VialGuard.exe als Release',
  },
  {
    key: 'buildExeBat',
    filename: 'build_exe.bat',
    zipPath: 'build_exe.bat',
    summary:
      'Lokaler Windows-Compiler für eigene Anpassungen (erstellt dist\\VialGuard.exe ohne Konsolenfenster)',
  },
  {
    key: 'configJson',
    filename: 'config.json',
    zipPath: 'config.json',
    summary:
      'Live synchronisierte Einstellungen: Ziel-App, Schwellwerte, Tasten, Zufalls-Intervalle und Lesefenster',
  },
  {
    key: 'requirementsTxt',
    filename: 'requirements.txt',
    zipPath: 'requirements.txt',
    summary: 'Abhängigkeiten für optionale lokale Python-Builds',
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
  const [selectedFile, setSelectedFile] = useState<ExportFileKey>('configJson');
  const [copied, setCopied] = useState(false);
  const [checking, setChecking] = useState(false);
  const [downloadingExe, setDownloadingExe] = useState(false);
  const [releaseCheck, setReleaseCheck] = useState<GithubReleaseCheck | null>(null);
  const [exeNotice, setExeNotice] = useState<{ kind: 'success' | 'error'; text: string } | null>(null);

  const bundle = useMemo(() => generateDesktopBundle(config), [config]);
  const activeMeta = EXPORT_FILES.find((f) => f.key === selectedFile) ?? EXPORT_FILES[0];
  const activeContent = bundle[selectedFile];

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
    triggerBinaryDownload('VialGuard-Quellcode-Paket.zip', zipBytes, 'application/zip');
  };

  const handleCheckUpdate = async () => {
    setChecking(true);
    setExeNotice(null);
    const result = await checkGithubLatestRelease(
      FIXED_GITHUB_REPO,
      config.updater.currentVersion,
      config.updater.exeAssetName
    );
    setReleaseCheck(result);
    setChecking(false);
  };

  const handleExeDownloadClick = async () => {
    setExeNotice(null);
    setDownloadingExe(true);
    const fileName = (config.updater.exeAssetName.trim() || 'VialGuard.exe').replace(
      /[^A-Za-z0-9_.-]/g,
      ''
    );

    try {
      const response = await fetch('/VialGuard.exe', { cache: 'no-store' });
      if (!response.ok) {
        throw new Error(`HTTP ${response.status}`);
      }
      const rawBuffer = await response.arrayBuffer();
      const rawBytes = new Uint8Array(rawBuffer);
      if (!isWindowsPeExecutable(rawBytes)) {
        throw new Error('Ungültige Windows-Programmdatei');
      }

      const liveConfigPayload = buildUserConfigPayload(config);
      const configuredExe = embedConfigIntoExe(rawBytes, liveConfigPayload);

      triggerBinaryDownload(
        fileName.toLowerCase().endsWith('.exe') ? fileName : `${fileName}.exe`,
        configuredExe,
        'application/vnd.microsoft.portable-executable'
      );

      setExeNotice({
        kind: 'success',
        text: `${fileName} (${formatMegabytes(configuredExe.byteLength)}) mit deinen aktuellen Einstellungen heruntergeladen — direkt startbar unter Windows 10/11 (ohne Installation).`,
      });
    } catch {
      setExeNotice({
        kind: 'error',
        text: 'Die VialGuard.exe konnte nicht geladen werden. Bitte versuche es erneut.',
      });
    } finally {
      setDownloadingExe(false);
    }
  };

  return (
    <div className="mx-auto max-w-[1140px] space-y-6">
      {/* Primary Direct EXE Download & Silent Updater */}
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
              Fertige Windows Desktop-App (.exe) & Auto-Updater
            </h2>
            <p className="text-[13px] text-[#94A0B4]">
              Eigenständige 64-Bit Windows-Anwendung ohne Installation und ohne Logging — übernimmt deine aktuellen Einstellungen automatisch.
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2.5 shrink-0">
            <button
              type="button"
              onClick={handleDownloadBuilderZip}
              className="inline-flex items-center gap-2 rounded-lg border border-white/[0.12] bg-[#0B0D11] px-3.5 py-2 text-[13px] font-medium text-[#E2E8F0] transition-colors hover:border-white/[0.22] whitespace-nowrap shrink-0"
            >
              <FolderArchive className="h-4 w-4 text-[#94A0B4]" />
              <span>Quellcode (.zip)</span>
            </button>
            <button
              type="button"
              onClick={handleExeDownloadClick}
              disabled={downloadingExe}
              className="inline-flex items-center gap-2 rounded-lg bg-[#2563EB] px-4 py-2 text-[13px] font-medium text-white transition-colors hover:bg-[#1D4ED8] disabled:opacity-60 whitespace-nowrap shrink-0"
            >
              <Download className="h-4 w-4" />
              <span>
                {downloadingExe
                  ? 'Bereite .exe vor…'
                  : `${config.updater.exeAssetName || 'VialGuard.exe'} herunterladen`}
              </span>
            </button>
          </div>
        </div>

        {exeNotice && (
          <div
            role="status"
            className={`mt-4 flex items-start gap-2.5 rounded-lg border px-4 py-3 text-[12.5px] leading-relaxed ${
              exeNotice.kind === 'success'
                ? 'border-[#10B981]/30 bg-[#10B981]/10 text-[#A7F3D0]'
                : 'border-[#F59E0B]/30 bg-[#F59E0B]/10 text-[#FDE68A]'
            }`}
          >
            {exeNotice.kind === 'success' ? (
              <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-[#10B981]" />
            ) : (
              <AlertCircle className="mt-0.5 h-4 w-4 shrink-0 text-[#F59E0B]" />
            )}
            <span>{exeNotice.text}</span>
          </div>
        )}

        {/* Clean user-facing update bar (repository completely hidden) */}
        <div className="mt-5 flex flex-col justify-between gap-4 border-b border-white/[0.06] pb-5 sm:flex-row sm:items-center">
          <div className="flex flex-wrap items-center gap-4">
            <label className="flex items-center gap-2.5 text-[13px] text-[#CBD5E1]">
              <span>Installierte Version</span>
              <input
                type="text"
                aria-label="Installierte App-Version"
                value={config.updater.currentVersion}
                onChange={(e) =>
                  onUpdateConfig((prev) => ({
                    ...prev,
                    updater: { ...prev.updater, currentVersion: e.target.value },
                  }))
                }
                className="h-9 w-24 rounded-lg border border-white/[0.1] bg-[#0B0D11] px-2.5 font-mono text-[13px] text-[#F1F4F8] tabular-nums focus:border-[#3B82F6]"
              />
            </label>

            {releaseCheck && (
              <div className="flex items-center gap-2 text-[12.5px]">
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
            )}
          </div>

          <div className="flex items-center gap-2 shrink-0">
            {releaseCheck?.exeDownloadUrl && (
              <a
                href={releaseCheck.exeDownloadUrl}
                download={releaseCheck.exeFileName ?? config.updater.exeAssetName}
                rel="noopener noreferrer"
                className="inline-flex items-center gap-1.5 rounded-lg bg-[#10B981] px-3 py-2 text-[12.5px] font-medium text-[#062418] transition-colors hover:bg-[#34D399] whitespace-nowrap"
              >
                <Download className="h-3.5 w-3.5" />
                <span>v{releaseCheck.latestVersion} laden</span>
              </a>
            )}
            <button
              type="button"
              onClick={handleCheckUpdate}
              disabled={checking}
              className="inline-flex items-center gap-2 rounded-lg border border-white/[0.12] bg-[#0B0D11] px-3.5 py-2 text-[12.5px] font-medium text-[#F1F4F8] transition-colors hover:border-white/[0.22] disabled:opacity-60 whitespace-nowrap"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${checking ? 'animate-spin' : ''}`} />
              <span>{checking ? 'Prüfe…' : 'Nach Updates suchen'}</span>
            </button>
          </div>
        </div>

        {/* 3 crisp steps */}
        <div className="mt-5 grid grid-cols-1 gap-5 md:grid-cols-3">
          <div className="space-y-1">
            <div className="text-[13px] font-semibold text-[#F1F4F8]">
              01. Fertige .exe direkt herunterladen
            </div>
            <p className="text-[12.5px] leading-relaxed text-[#94A0B4]">
              Ein Klick auf <span className="font-mono text-[#CBD5E1]">VialGuard.exe herunterladen</span> liefert sofort die fertige Windows-App — inklusive deiner aktuellen Tasten, Schwellwerte und Lesefenster.
            </p>
          </div>
          <div className="space-y-1">
            <div className="text-[13px] font-semibold text-[#F1F4F8]">
              02. Doppelklick ohne Installation
            </div>
            <p className="text-[12.5px] leading-relaxed text-[#94A0B4]">
              Starte die <span className="font-mono text-[#CBD5E1]">VialGuard.exe</span> direkt auf Windows 10/11 — keine Python-Installation, kein Konsolenfenster, keine Log-Dateien.
            </p>
          </div>
          <div className="space-y-1">
            <div className="text-[13px] font-semibold text-[#F1F4F8]">
              03. 1-Klick-Update in der Desktop-App
            </div>
            <p className="text-[12.5px] leading-relaxed text-[#94A0B4]">
              Ein Klick auf „Nach Updates suchen“ in der Desktop-App prüft still im Hintergrund, verifiziert neue Versionen per SHA256 und startet direkt aktualisiert neu.
            </p>
          </div>
        </div>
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
