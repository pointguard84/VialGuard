import React from 'react';
import { Menu, Play, Square } from 'lucide-react';
import type { AppConfig, WorkspaceTab } from '../engine/types';

interface TopBarProps {
  activeTab: WorkspaceTab;
  config: AppConfig;
  isRunning: boolean;
  isTargetFocused: boolean;
  onToggleRunning: () => void;
  onOpenMobileMenu: () => void;
}

const TAB_TITLES: Record<WorkspaceTab, string> = {
  config: 'Übersicht & Regeln',
  vision: 'Lesefenster & Erkennung',
  export: 'Desktop-App & Updates',
};

export const TopBar: React.FC<TopBarProps> = ({
  activeTab,
  config,
  isRunning,
  isTargetFocused,
  onToggleRunning,
  onOpenMobileMenu,
}) => {
  const effectivePaused = isRunning && config.pauseOnFocusLoss && !isTargetFocused;

  return (
    <header className="flex h-14 shrink-0 items-center justify-between gap-4 border-b border-white/[0.07] bg-[#0B0D11] px-4 sm:px-6 lg:gap-8">
      {/* Zone 1: Breadcrumb */}
      <div className="flex min-w-0 items-center gap-3">
        <button
          type="button"
          onClick={onOpenMobileMenu}
          aria-label="Menü öffnen"
          className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-[#94A0B4] hover:bg-white/[0.06] hover:text-[#F1F4F8] lg:hidden"
        >
          <Menu className="h-4 w-4" />
        </button>
        <div className="flex min-w-0 items-center gap-2 text-[13.5px]">
          <span className="hidden text-[#94A0B4] sm:inline whitespace-nowrap shrink-0">
            VialGuard
          </span>
          <span className="hidden text-[#4B5563] sm:inline" aria-hidden="true">
            /
          </span>
          <h1 className="truncate font-display text-[14.5px] font-semibold text-[#F1F4F8]">
            {TAB_TITLES[activeTab]}
          </h1>
        </div>
      </div>

      {/* Zone 2: Quiet unboxed context metadata */}
      <div className="hidden min-w-0 items-center gap-2.5 text-[12.5px] text-[#94A0B4] md:flex">
        <span className="truncate max-w-[200px]">{config.targetProcess || 'Kein Ziel gesetzt'}</span>
        <span aria-hidden="true">·</span>
        <span className="whitespace-nowrap shrink-0">
          {!isRunning
            ? 'Bereit'
            : effectivePaused
            ? 'Pausiert (Fokus verloren)'
            : 'Aktiv im Vordergrund'}
        </span>
      </div>

      {/* Zone 3: Single Primary Action */}
      <div className="flex shrink-0 items-center">
        <button
          type="button"
          onClick={onToggleRunning}
          className={`inline-flex items-center gap-2 rounded-lg px-4 py-2 text-[13px] font-medium transition-colors whitespace-nowrap shrink-0 ${
            isRunning
              ? 'bg-[#DC2626] text-white hover:bg-[#B91C1C]'
              : 'bg-[#2563EB] text-white hover:bg-[#1D4ED8]'
          }`}
        >
          {isRunning ? (
            <>
              <Square className="h-3.5 w-3.5 fill-current" />
              <span>Stoppen</span>
            </>
          ) : (
            <>
              <Play className="h-3.5 w-3.5 fill-current" />
              <span>Überwachung starten</span>
            </>
          )}
        </button>
      </div>
    </header>
  );
};
