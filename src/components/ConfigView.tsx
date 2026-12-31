import React, { useEffect, useMemo, useState } from 'react';
import { Keyboard, RefreshCw, ShieldAlert } from 'lucide-react';
import type { AppConfig, PotionRule, ThresholdMode } from '../engine/types';
import { generateTimingSamples } from '../engine/humanTiming';

interface ConfigViewProps {
  config: AppConfig;
  onUpdateConfig: (updater: (prev: AppConfig) => AppConfig) => void;
  isTargetFocused: boolean;
  onToggleTargetFocus: () => void;
  onNavigateToVision: () => void;
}

const COMMON_PROCESSES = [
  { proc: 'MeinSpiel.exe', title: 'Mein Spiel' },
  { proc: 'GameClient.exe', title: 'Game Client' },
  { proc: 'RPG.exe', title: 'RPG' },
];

interface KeyCaptureButtonProps {
  label: string;
  value: string;
  onChange: (newKey: string) => void;
}

const KeyCaptureButton: React.FC<KeyCaptureButtonProps> = ({ label, value, onChange }) => {
  const [capturing, setCapturing] = useState(false);

  useEffect(() => {
    if (!capturing) return;
    const handleKeyDown = (e: KeyboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      if (e.key === 'Escape') {
        setCapturing(false);
        return;
      }
      const keyLabel =
        e.key === ' '
          ? 'Space'
          : e.key.length === 1
          ? e.key.toUpperCase()
          : e.key;
      onChange(keyLabel);
      setCapturing(false);
    };

    window.addEventListener('keydown', handleKeyDown, { capture: true });
    return () => window.removeEventListener('keydown', handleKeyDown, { capture: true });
  }, [capturing, onChange]);

  return (
    <button
      type="button"
      onClick={() => setCapturing((prev) => !prev)}
      aria-label={`${label}: aktuell ${value}. Klicken zum Ändern`}
      className={`inline-flex h-10 min-w-[132px] items-center justify-between gap-2 rounded-lg border px-3.5 text-[13px] font-medium transition-colors whitespace-nowrap ${
        capturing
          ? 'border-[#3B82F6] bg-[#3B82F6]/15 text-[#F1F4F8]'
          : 'border-white/[0.1] bg-[#0B0D11] text-[#F1F4F8] hover:border-white/[0.2]'
      }`}
    >
      <span className="flex items-center gap-2">
        <Keyboard className="h-3.5 w-3.5 text-[#94A0B4]" />
        <span className="font-mono">{capturing ? 'Taste drücken…' : value}</span>
      </span>
      {!capturing && <span className="text-[11px] text-[#94A0B4]">Ändern</span>}
    </button>
  );
};

interface PotionRulePanelProps {
  idPrefix: string;
  title: string;
  subtitle: string;
  rule: PotionRule;
  onChange: (next: PotionRule) => void;
}

const PotionRulePanel: React.FC<PotionRulePanelProps> = ({
  idPrefix,
  title,
  subtitle,
  rule,
  onChange,
}) => {
  const [sampleSeed, setSampleSeed] = useState(0);

  const previewCooldowns = useMemo(() => {
    void sampleSeed;
    return generateTimingSamples(rule.cooldownMinMs, rule.cooldownMaxMs, 5);
  }, [rule.cooldownMinMs, rule.cooldownMaxMs, sampleSeed]);

  const previewReactions = useMemo(() => {
    void sampleSeed;
    return generateTimingSamples(rule.reactionDelayMinMs, rule.reactionDelayMaxMs, 5);
  }, [rule.reactionDelayMinMs, rule.reactionDelayMaxMs, sampleSeed]);

  const setField = <K extends keyof PotionRule>(key: K, val: PotionRule[K]) => {
    onChange({ ...rule, [key]: val });
  };

  const handleModeChange = (mode: ThresholdMode) => {
    if (mode === rule.thresholdMode) return;
    const nextVal =
      mode === 'percent'
        ? Math.min(95, Math.max(5, Math.round(rule.thresholdValue > 100 ? 50 : rule.thresholdValue)))
        : rule.thresholdValue <= 100
        ? rule.thresholdValue * 10
        : rule.thresholdValue;
    onChange({ ...rule, thresholdMode: mode, thresholdValue: nextVal });
  };

  const maxSlider = rule.thresholdMode === 'percent' ? 95 : 2500;
  const minSlider = rule.thresholdMode === 'percent' ? 5 : 20;
  const stepSlider = rule.thresholdMode === 'percent' ? 1 : 10;

  return (
    <section
      aria-labelledby={`${idPrefix}-heading`}
      className="flex flex-col justify-between rounded-xl border border-white/[0.08] bg-[#12151C] p-6"
    >
      <div className="space-y-6">
        {/* Header with toggle */}
        <div className="flex items-start justify-between gap-4 border-b border-white/[0.06] pb-4">
          <div className="space-y-1">
            <h2
              id={`${idPrefix}-heading`}
              className="font-display text-[16px] font-semibold text-[#F1F4F8]"
            >
              {title}
            </h2>
            <p className="text-[12.5px] text-[#94A0B4]">{subtitle}</p>
          </div>
          <label className="inline-flex cursor-pointer items-center gap-2.5 shrink-0">
            <span className="text-[12px] text-[#94A0B4]">{rule.enabled ? 'Aktiv' : 'Aus'}</span>
            <input
              type="checkbox"
              checked={rule.enabled}
              onChange={(e) => setField('enabled', e.target.checked)}
              aria-label={`${title} aktivieren`}
              className="peer sr-only"
            />
            <span
              className={`relative inline-flex h-5 w-9 items-center rounded-full transition-colors peer-focus-visible:ring-2 peer-focus-visible:ring-[#3B82F6] peer-focus-visible:ring-offset-2 peer-focus-visible:ring-offset-[#12151C] ${
                rule.enabled ? 'bg-[#2563EB]' : 'bg-white/[0.12]'
              }`}
            >
              <span
                className={`inline-block h-3.5 w-3.5 transform rounded-full bg-white transition-transform ${
                  rule.enabled ? 'translate-x-[18px]' : 'translate-x-[3px]'
                }`}
              />
            </span>
          </label>
        </div>

        {/* Threshold setting */}
        <div className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <label
              htmlFor={`${idPrefix}-threshold-input`}
              className="text-[13px] font-medium text-[#E2E8F0]"
            >
              Auslöse-Schwellwert
            </label>
            <div className="inline-flex rounded-lg bg-[#0B0D11] p-0.5 border border-white/[0.06]">
              <button
                type="button"
                onClick={() => handleModeChange('percent')}
                className={`rounded-md px-2.5 py-1 text-[12px] font-medium transition-colors whitespace-nowrap ${
                  rule.thresholdMode === 'percent'
                    ? 'bg-white/[0.1] text-[#F1F4F8]'
                    : 'text-[#94A0B4] hover:text-[#E2E8F0]'
                }`}
              >
                Prozent %
              </button>
              <button
                type="button"
                onClick={() => handleModeChange('absolute')}
                className={`rounded-md px-2.5 py-1 text-[12px] font-medium transition-colors whitespace-nowrap ${
                  rule.thresholdMode === 'absolute'
                    ? 'bg-white/[0.1] text-[#F1F4F8]'
                    : 'text-[#94A0B4] hover:text-[#E2E8F0]'
                }`}
              >
                Absolutwert
              </button>
            </div>
          </div>

          <div className="flex items-center gap-4">
            <input
              type="range"
              min={minSlider}
              max={maxSlider}
              step={stepSlider}
              value={Math.min(maxSlider, Math.max(minSlider, rule.thresholdValue))}
              onChange={(e) => setField('thresholdValue', Number(e.target.value))}
              aria-label={`${title} Schwellwert Schieberegler`}
              className="flex-1"
            />
            <div className="flex items-center gap-1.5 rounded-lg border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5">
              <input
                id={`${idPrefix}-threshold-input`}
                type="number"
                min={1}
                max={rule.thresholdMode === 'percent' ? 99 : 999999}
                value={rule.thresholdValue}
                onChange={(e) => {
                  const parsed = Number(e.target.value);
                  if (Number.isFinite(parsed) && parsed >= 0) {
                    setField('thresholdValue', parsed);
                  }
                }}
                className="w-16 bg-transparent text-right font-mono text-[13.5px] font-medium text-[#F1F4F8] tabular-nums"
              />
              <span className="font-mono text-[12px] text-[#94A0B4]">
                {rule.thresholdMode === 'percent' ? '%' : 'Pkt'}
              </span>
            </div>
          </div>
        </div>

        {/* Keybind row */}
        <div className="flex items-center justify-between gap-4 border-t border-white/[0.06] pt-4">
          <div>
            <div className="text-[13px] font-medium text-[#E2E8F0]">Tastenbelegung</div>
            <div className="text-[12px] text-[#94A0B4]">
              Taste, die automatisch gedrückt wird
            </div>
          </div>
          <KeyCaptureButton
            label={`${title} Taste`}
            value={rule.key}
            onChange={(nextKey) => setField('key', nextKey)}
          />
        </div>

        {/* Humanized randomized timing controls */}
        <div className="space-y-4 border-t border-white/[0.06] pt-4">
          <div className="flex items-center justify-between">
            <span className="text-[13px] font-medium text-[#E2E8F0]">
              Zufällige Zeitabstände (Menschliches Profil)
            </span>
            <button
              type="button"
              onClick={() => setSampleSeed((s) => s + 1)}
              className="inline-flex items-center gap-1.5 text-[12px] text-[#94A0B4] transition-colors hover:text-[#F1F4F8]"
            >
              <RefreshCw className="h-3 w-3" />
              <span>Neu würfeln</span>
            </button>
          </div>

          <div className="grid grid-cols-1 gap-3.5 sm:grid-cols-3">
            {/* Cooldown */}
            <div className="space-y-1.5">
              <span className="block text-[12px] text-[#94A0B4]">Cooldown (ms)</span>
              <div className="flex items-center gap-1.5">
                <input
                  type="number"
                  min={100}
                  max={60000}
                  step={50}
                  aria-label={`${title} Cooldown Minimum in ms`}
                  value={rule.cooldownMinMs}
                  onChange={(e) => setField('cooldownMinMs', Math.max(100, Number(e.target.value) || 100))}
                  className="w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5 font-mono text-[12.5px] text-[#F1F4F8] tabular-nums focus:border-[#3B82F6]"
                />
                <span className="text-[#4B5563]">–</span>
                <input
                  type="number"
                  min={100}
                  max={60000}
                  step={50}
                  aria-label={`${title} Cooldown Maximum in ms`}
                  value={rule.cooldownMaxMs}
                  onChange={(e) => setField('cooldownMaxMs', Math.max(100, Number(e.target.value) || 100))}
                  className="w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5 font-mono text-[12.5px] text-[#F1F4F8] tabular-nums focus:border-[#3B82F6]"
                />
              </div>
            </div>

            {/* Reaction delay */}
            <div className="space-y-1.5">
              <span className="block text-[12px] text-[#94A0B4]">Reaktions-Jitter (ms)</span>
              <div className="flex items-center gap-1.5">
                <input
                  type="number"
                  min={0}
                  max={2000}
                  step={5}
                  aria-label={`${title} Reaktionsverzögerung Minimum in ms`}
                  value={rule.reactionDelayMinMs}
                  onChange={(e) => setField('reactionDelayMinMs', Math.max(0, Number(e.target.value) || 0))}
                  className="w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5 font-mono text-[12.5px] text-[#F1F4F8] tabular-nums focus:border-[#3B82F6]"
                />
                <span className="text-[#4B5563]">–</span>
                <input
                  type="number"
                  min={0}
                  max={2000}
                  step={5}
                  aria-label={`${title} Reaktionsverzögerung Maximum in ms`}
                  value={rule.reactionDelayMaxMs}
                  onChange={(e) => setField('reactionDelayMaxMs', Math.max(0, Number(e.target.value) || 0))}
                  className="w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5 font-mono text-[12.5px] text-[#F1F4F8] tabular-nums focus:border-[#3B82F6]"
                />
              </div>
            </div>

            {/* Key hold duration */}
            <div className="space-y-1.5">
              <span className="block text-[12px] text-[#94A0B4]">Haltedauer (ms)</span>
              <div className="flex items-center gap-1.5">
                <input
                  type="number"
                  min={10}
                  max={500}
                  step={2}
                  aria-label={`${title} Tasten-Haltedauer Minimum in ms`}
                  value={rule.keyHoldMinMs}
                  onChange={(e) => setField('keyHoldMinMs', Math.max(10, Number(e.target.value) || 10))}
                  className="w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5 font-mono text-[12.5px] text-[#F1F4F8] tabular-nums focus:border-[#3B82F6]"
                />
                <span className="text-[#4B5563]">–</span>
                <input
                  type="number"
                  min={10}
                  max={500}
                  step={2}
                  aria-label={`${title} Tasten-Haltedauer Maximum in ms`}
                  value={rule.keyHoldMaxMs}
                  onChange={(e) => setField('keyHoldMaxMs', Math.max(10, Number(e.target.value) || 10))}
                  className="w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5 font-mono text-[12.5px] text-[#F1F4F8] tabular-nums focus:border-[#3B82F6]"
                />
              </div>
            </div>
          </div>

          {/* Unboxed human sample preview */}
          <div className="space-y-1 pt-1 text-[12px] text-[#94A0B4]">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span>Beispiel-Cooldowns (Gauß-Verteilung):</span>
              <span className="font-mono text-[#CBD5E1] tabular-nums">
                {previewCooldowns.map((v) => `${(v / 1000).toFixed(2)}s`).join(' · ')}
              </span>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span>Beispiel-Reaktionszeiten:</span>
              <span className="font-mono text-[#CBD5E1] tabular-nums">
                {previewReactions.map((v) => `+${v}ms`).join(' · ')}
              </span>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
};

export const ConfigView: React.FC<ConfigViewProps> = ({
  config,
  onUpdateConfig,
  isTargetFocused,
  onToggleTargetFocus,
  onNavigateToVision,
}) => {
  return (
    <div className="mx-auto max-w-[1140px] space-y-6">
      {/* Section 1: Target App & Instant Foreground Pause */}
      <section
        aria-labelledby="target-app-heading"
        className="rounded-xl border border-white/[0.08] bg-[#12151C] p-6"
      >
        <div className="flex flex-col justify-between gap-4 border-b border-white/[0.06] pb-4 sm:flex-row sm:items-center">
          <div className="space-y-1">
            <h2 id="target-app-heading" className="font-display text-[16px] font-semibold text-[#F1F4F8]">
              Zielanwendung & automatischer Fokus-Schutz
            </h2>
            <p className="text-[13px] text-[#94A0B4]">
              Die Automatik pausiert verzögerungsfrei, sobald ein anderes Fenster im Vordergrund ist.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-3">
            <button
              type="button"
              onClick={onToggleTargetFocus}
              className="rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3.5 py-2 text-[12.5px] font-medium text-[#E2E8F0] transition-colors hover:border-white/[0.2] whitespace-nowrap"
            >
              {isTargetFocused ? 'Fokusverlust testen (Alt+Tab)' : 'Spiel wieder fokussieren'}
            </button>
            <button
              type="button"
              onClick={onNavigateToVision}
              className="rounded-lg border border-white/[0.1] bg-white/[0.05] px-3.5 py-2 text-[12.5px] font-medium text-[#F1F4F8] transition-colors hover:bg-white/[0.1] whitespace-nowrap"
            >
              Lesefenster definieren
            </button>
          </div>
        </div>

        <div className="mt-5 grid grid-cols-1 gap-5 md:grid-cols-3">
          <div className="space-y-1.5">
            <label htmlFor="target-process-input" className="block text-[12.5px] font-medium text-[#CBD5E1]">
              Ziel-Prozess (.exe)
            </label>
            <input
              id="target-process-input"
              type="text"
              value={config.targetProcess}
              onChange={(e) =>
                onUpdateConfig((prev) => ({ ...prev, targetProcess: e.target.value }))
              }
              placeholder="z. B. MeinSpiel.exe"
              className="h-10 w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3 font-mono text-[13px] text-[#F1F4F8] placeholder:text-[#4B5563] focus:border-[#3B82F6]"
            />
            <div className="flex flex-wrap items-center gap-1.5 pt-1 text-[11.5px] text-[#94A0B4]">
              <span>Schnellwahl:</span>
              {COMMON_PROCESSES.map((item, idx) => (
                <React.Fragment key={item.proc}>
                  {idx > 0 && <span aria-hidden="true">·</span>}
                  <button
                    type="button"
                    onClick={() =>
                      onUpdateConfig((prev) => ({
                        ...prev,
                        targetProcess: item.proc,
                        targetWindowTitle: item.title,
                      }))
                    }
                    className="text-[#94A0B4] underline-offset-4 transition-colors hover:text-[#F1F4F8] hover:underline whitespace-nowrap"
                  >
                    {item.proc}
                  </button>
                </React.Fragment>
              ))}
            </div>
          </div>

          <div className="space-y-1.5">
            <label htmlFor="target-title-input" className="block text-[12.5px] font-medium text-[#CBD5E1]">
              Fenstertitel (optional)
            </label>
            <input
              id="target-title-input"
              type="text"
              value={config.targetWindowTitle}
              onChange={(e) =>
                onUpdateConfig((prev) => ({ ...prev, targetWindowTitle: e.target.value }))
              }
              placeholder="z. B. Mein Spiel"
              className="h-10 w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3 text-[13px] text-[#F1F4F8] placeholder:text-[#4B5563] focus:border-[#3B82F6]"
            />
            <p className="pt-1 text-[11.5px] text-[#94A0B4]">
              Greift zusätzlich, falls mehrere Instanzen laufen.
            </p>
          </div>

          <div className="space-y-1.5">
            <span className="block text-[12.5px] font-medium text-[#CBD5E1]">
              Not-Aus Hotkey & Fokus-Regel
            </span>
            <div className="flex items-center justify-between gap-3">
              <KeyCaptureButton
                label="Not-Aus Taste"
                value={config.emergencyStopKey}
                onChange={(key) =>
                  onUpdateConfig((prev) => ({ ...prev, emergencyStopKey: key }))
                }
              />
              <label className="inline-flex cursor-pointer items-center gap-2 text-[12.5px] text-[#CBD5E1]">
                <input
                  type="checkbox"
                  checked={config.pauseOnFocusLoss}
                  onChange={(e) =>
                    onUpdateConfig((prev) => ({ ...prev, pauseOnFocusLoss: e.target.checked }))
                  }
                  className="h-4 w-4 rounded border-white/20 bg-[#0B0D11] accent-[#2563EB]"
                />
                <span>Auto-Pause</span>
              </label>
            </div>
            <div className="flex items-center gap-1.5 pt-1 text-[11.5px]">
              <ShieldAlert
                className={`h-3.5 w-3.5 shrink-0 ${
                  isTargetFocused ? 'text-[#10B981]' : 'text-[#F59E0B]'
                }`}
              />
              <span className={isTargetFocused ? 'text-[#94A0B4]' : 'text-[#F59E0B]'}>
                {isTargetFocused
                  ? `Aktiv fokussiert: ${config.targetProcess || 'Ziel-App'}`
                  : 'Simulierter Fokusverlust aktiv — Tränke sind sofort pausiert'}
              </span>
            </div>
          </div>
        </div>
      </section>

      {/* Section 2: Potion Rules (2-column balanced layout) */}
      <div className="grid grid-cols-1 items-stretch gap-6 lg:grid-cols-2">
        <PotionRulePanel
          idPrefix="life"
          title="Heiltrank (Leben / HP)"
          subtitle="Reagiert sofort bei Abfall unter den eingestellten Lebens-Schwellwert."
          rule={config.lifeRule}
          onChange={(nextRule) =>
            onUpdateConfig((prev) => ({ ...prev, lifeRule: nextRule }))
          }
        />

        <PotionRulePanel
          idPrefix="mana"
          title="Manatrank (Mana / MP)"
          subtitle="Hält deinen Manavorrat stabil mit unabhängigen zufälligen Abständen."
          rule={config.manaRule}
          onChange={(nextRule) =>
            onUpdateConfig((prev) => ({ ...prev, manaRule: nextRule }))
          }
        />
      </div>
    </div>
  );
};
