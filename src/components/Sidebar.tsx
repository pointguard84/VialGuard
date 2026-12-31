import React from 'react';
import {
  Sliders,
  ScanEye,
  Download,
  RotateCcw,
  X,
} from 'lucide-react';
import type { AppConfig, ParsedVitals, WorkspaceTab } from '../engine/types';
import { PRESET_PROFILES } from '../engine/types';

interface SidebarProps {
  activeTab: WorkspaceTab;
  onSelectTab: (tab: WorkspaceTab) => void;
  config: AppConfig;
  onApplyPreset: (presetName: string) => void;
  onResetDefaults: () => void;
  isRunning: boolean;
  isTargetFocused: boolean;
  liveVitals: ParsedVitals;
  mobileOpen: boolean;
  onCloseMobile: () => void;
}

const NAV_ITEMS: Array<{ id: WorkspaceTab; label: string; icon: React.ComponentType<{ className?: string }> }> = [
  { id: 'config', label: 'Übersicht & Regeln', icon: Sliders },
  { id: 'vision', label: 'Lesefenster & Erkennung', icon: ScanEye },
  { id: 'export', label: 'Desktop-App & Updates', icon: Download },
];

export const Sidebar: React.FC<SidebarProps> = ({
  activeTab,
  onSelectTab,
  config,
  onApplyPreset,
  onResetDefaults,
  isRunning,
  isTargetFocused,
  liveVitals,
  mobileOpen,
  onCloseMobile,
}) => {
  const effectivePaused = isRunning && config.pauseOnFocusLoss && !isTargetFocused;

  const sidebarContent = (
    <aside className="flex h-full w-[252px] shrink-0 flex-col border-r border-white/[0.07] bg-[#0E1117]">
      {/* Brand header — icon + clean wordmark */}
      <div className="flex h-14 items-center justify-between border-b border-white/[0.07] px-5">
        <div className="flex items-center gap-2.5 min-w-0">
          <img
            src="/vialguard-icon.png"
            alt="VialGuard Icon"
            className="h-7 w-7 rounded-md shrink-0 object-cover"
          />
          <span className="font-display text-[17px] font-semibold tracking-tight text-[#F1F4F8] whitespace-nowrap shrink-0">
            VialGuard
          </span>
        </div>
        <button
          type="button"
          onClick={onCloseMobile}
          aria-label="Navigation schließen"
          className="flex h-8 w-8 items-center justify-center rounded-md text-[#94A0B4] hover:bg-white/[0.06] hover:text-[#F1F4F8] lg:hidden"
        >
          <X className="h-4 w-4" />
        </button>
      </div>

      {/* Primary Workspace Navigation */}
      <nav aria-label="Hauptnavigation" className="flex-1 space-y-1 px-3 py-4">
        {NAV_ITEMS.map((item) => {
          const Icon = item.icon;
          const active = activeTab === item.id;
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => {
                onSelectTab(item.id);
                onCloseMobile();
              }}
              aria-current={active ? 'page' : undefined}
              className={`flex w-full items-center justify-between rounded-lg px-3 py-2.5 text-left text-[13.5px] font-medium transition-colors whitespace-nowrap ${
                active
                  ? 'bg-white/[0.08] text-[#F1F4F8]'
                  : 'text-[#94A0B4] hover:bg-white/[0.04] hover:text-[#E2E8F0]'
              }`}
            >
              <span className="flex items-center gap-2.5 truncate">
                <Icon className="h-4 w-4 shrink-0 opacity-85" />
                <span className="truncate">{item.label}</span>
              </span>
            </button>
          );
        })}
      </nav>

      {/* Profile Selector & Live Summary */}
      <div className="space-y-4 border-t border-white/[0.07] px-4 py-4">
        <div className="space-y-1.5">
          <div className="flex items-center justify-between">
            <label htmlFor="profile-preset-select" className="text-[12px] font-medium text-[#94A0B4]">
              Profil-Vorlage
            </label>
            <button
              type="button"
              onClick={onResetDefaults}
              aria-label="Auf Standardwerte zurücksetzen"
              className="inline-flex items-center gap-1 text-[11.5px] text-[#94A0B4] transition-colors hover:text-[#F1F4F8]"
            >
              <RotateCcw className="h-3 w-3" />
              <span>Reset</span>
            </button>
          </div>
          <select
            id="profile-preset-select"
            value={config.profileName}
            onChange={(e) => onApplyPreset(e.target.value)}
            className="w-full rounded-lg border border-white/[0.09] bg-[#141821] px-2.5 py-2 text-[12.5px] text-[#E2E8F0] transition-colors hover:border-white/[0.16] focus:border-[#3B82F6]"
          >
            <option value="Standard-Profil">Standard-Profil</option>
            {Object.keys(PRESET_PROFILES).map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
        </div>

        {/* Clean unboxed live state summary */}
        <div className="space-y-2 border-t border-white/[0.06] pt-3.5 text-[12px]">
          <div className="flex items-center justify-between">
            <span className="text-[#94A0B4]">Status</span>
            <span
              className={`font-medium ${
                !isRunning
                  ? 'text-[#94A0B4]'
                  : effectivePaused
                  ? 'text-[#F59E0B]'
                  : 'text-[#10B981]'
              }`}
            >
              {!isRunning ? 'Gestoppt' : effectivePaused ? 'Pausiert (Fokus)' : 'Überwacht'}
            </span>
          </div>
          <div className="flex items-center justify-between">
            <span className="text-[#94A0B4]">Leben</span>
            <span className="font-mono text-[#F1F4F8] tabular-nums">
              {liveVitals.life
                ? `${Math.round(liveVitals.life.current)}${
                    liveVitals.life.max ? ` / ${Math.round(liveVitals.life.max)}` : ''
                  }`
                : '—'}
            </span>
          </div>
          <div className="flex items-center justify-between">
            <span className="text-[#94A0B4]">Mana</span>
            <span className="font-mono text-[#F1F4F8] tabular-nums">
              {liveVitals.mana
                ? `${Math.round(liveVitals.mana.current)}${
                    liveVitals.mana.max ? ` / ${Math.round(liveVitals.mana.max)}` : ''
                  }`
                : '—'}
            </span>
          </div>
          <div className="flex items-center justify-between">
            <span className="text-[#94A0B4]">Life-Fenster</span>
            <span className="font-mono text-[#94A0B4] tabular-nums">
              {config.lifeRoi.width}×{config.lifeRoi.height} px
            </span>
          </div>
          <div className="flex items-center justify-between">
            <span className="text-[#94A0B4]">Mana-Fenster</span>
            <span className="font-mono text-[#94A0B4] tabular-nums">
              {config.manaRoi.width}×{config.manaRoi.height} px
            </span>
          </div>
        </div>
      </div>
    </aside>
  );

  return (
    <>
      {/* Desktop persistent sidebar */}
      <div className="hidden h-full lg:block">{sidebarContent}</div>

      {/* Mobile slide-over drawer */}
      {mobileOpen && (
        <div className="fixed inset-0 z-40 flex lg:hidden">
          <div
            className="fixed inset-0 bg-black/60 backdrop-blur-[1px]"
            onClick={onCloseMobile}
            aria-hidden="true"
          />
          <div className="relative z-10 h-full">{sidebarContent}</div>
        </div>
      )}
    </>
  );
};
