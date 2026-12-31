import { useCallback, useEffect, useRef, useState } from 'react';
import {
  AUTO_RANDOM_DELAY_MS,
  DEFAULT_CONFIG,
  PRESET_PROFILES,
  type AppConfig,
  type ParsedVitals,
  type RoiRect,
  type WorkspaceTab,
} from './engine/types';
import { parseVitalsFromLines } from './engine/vitalsParser';
import { evaluatePotionTrigger } from './engine/humanTiming';
import { Sidebar } from './components/Sidebar';
import { TopBar } from './components/TopBar';
import { ConfigView } from './components/ConfigView';
import { VisionLabView } from './components/VisionLabView';
import { DesktopExportView } from './components/DesktopExportView';

const STORAGE_KEY = 'vialguard_config_v1';

function loadSavedConfig(): AppConfig {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return DEFAULT_CONFIG;
    const parsed = JSON.parse(raw) as Partial<AppConfig> & { roi?: RoiRect };
    const lifeRule = { ...DEFAULT_CONFIG.lifeRule, ...(parsed.lifeRule ?? {}) };
    lifeRule.cooldownMaxMs = lifeRule.cooldownMinMs + AUTO_RANDOM_DELAY_MS;
    lifeRule.reactionDelayMinMs = 0;
    lifeRule.reactionDelayMaxMs = AUTO_RANDOM_DELAY_MS;

    const manaRule = { ...DEFAULT_CONFIG.manaRule, ...(parsed.manaRule ?? {}) };
    manaRule.cooldownMaxMs = manaRule.cooldownMinMs + AUTO_RANDOM_DELAY_MS;
    manaRule.reactionDelayMinMs = 0;
    manaRule.reactionDelayMaxMs = AUTO_RANDOM_DELAY_MS;

    const lifeRoi = parsed.lifeRoi
      ? { ...DEFAULT_CONFIG.lifeRoi, ...parsed.lifeRoi }
      : parsed.roi
      ? { ...DEFAULT_CONFIG.lifeRoi, ...parsed.roi }
      : DEFAULT_CONFIG.lifeRoi;

    const manaRoi = parsed.manaRoi
      ? { ...DEFAULT_CONFIG.manaRoi, ...parsed.manaRoi }
      : DEFAULT_CONFIG.manaRoi;

    return {
      ...DEFAULT_CONFIG,
      ...parsed,
      lifeRule,
      manaRule,
      lifeRoi,
      manaRoi,
      recognition: { ...DEFAULT_CONFIG.recognition, ...(parsed.recognition ?? {}) },
      updater: { ...DEFAULT_CONFIG.updater, ...(parsed.updater ?? {}) },
    };
  } catch {
    return DEFAULT_CONFIG;
  }
}

export default function App() {
  const [activeTab, setActiveTab] = useState<WorkspaceTab>('config');
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
  const [config, setConfig] = useState<AppConfig>(loadSavedConfig);

  // Live automation & simulator state (zero event logging overhead)
  const [isRunning, setIsRunning] = useState(true);
  const [isTargetFocused, setIsTargetFocused] = useState(true);
  const [combatActive, setCombatActive] = useState(false);
  const [lineOrderVariant, setLineOrderVariant] = useState(0);

  const [simLife, setSimLife] = useState(820);
  const simMaxLife = 1000;
  const [simMana, setSimMana] = useState(540);
  const simMaxMana = 800;

  const [liveVitals, setLiveVitals] = useState<ParsedVitals>({
    life: { current: 820, max: 1000, percent: 82, rawLine: 'Life: 820 / 1000', lineIndex: 0, confidence: 0.96 },
    mana: { current: 540, max: 800, percent: 67.5, rawLine: 'Mana: 540 / 800', lineIndex: 1, confidence: 0.96 },
    unmatchedLines: [],
  });
  const [lastDiffScore, setLastDiffScore] = useState(0);
  const [ocrSkippedCount, setOcrSkippedCount] = useState(0);
  const [lastTriggeredBanner, setLastTriggeredBanner] = useState<string | null>(null);

  const lifeCooldownUntilRef = useRef(0);
  const manaCooldownUntilRef = useRef(0);
  const pendingTimersRef = useRef<number[]>([]);
  const bannerTimerRef = useRef<number | null>(null);

  // Persist user configuration to localStorage
  useEffect(() => {
    try {
      window.localStorage.setItem(STORAGE_KEY, JSON.stringify(config));
    } catch {
      // Ignore storage quota errors
    }
  }, [config]);

  // Clear pending delayed potion triggers on unmount
  useEffect(() => {
    return () => {
      pendingTimersRef.current.forEach((id) => window.clearTimeout(id));
      if (bannerTimerRef.current) window.clearTimeout(bannerTimerRef.current);
    };
  }, []);

  const showBanner = useCallback((message: string) => {
    setLastTriggeredBanner(message);
    if (bannerTimerRef.current) window.clearTimeout(bannerTimerRef.current);
    bannerTimerRef.current = window.setTimeout(() => {
      setLastTriggeredBanner(null);
    }, 2400);
  }, []);

  const handleToggleRunning = useCallback(() => {
    setIsRunning((prev) => !prev);
  }, []);

  const handleToggleTargetFocus = useCallback(() => {
    setIsTargetFocused((prev) => !prev);
  }, []);

  // Global emergency stop hotkey support
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      if (e.key.toLowerCase() === config.emergencyStopKey.toLowerCase()) {
        e.preventDefault();
        handleToggleRunning();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [config.emergencyStopKey, handleToggleRunning]);

  // Optional auto-combat drain simulation
  useEffect(() => {
    if (!combatActive) return;
    const id = window.setInterval(() => {
      setSimLife((hp) => Math.max(80, hp - (95 + Math.round(Math.random() * 85))));
      setSimMana((mp) => Math.max(40, mp - (65 + Math.round(Math.random() * 65))));
    }, 1150);
    return () => window.clearInterval(id);
  }, [combatActive]);

  // Core evaluation loop triggered whenever live vitals or focus/config change
  const evaluateRulesAgainstVitals = useCallback(
    (parsed: ParsedVitals) => {
      if (!isRunning) return;
      const now = Date.now();

      const lifeDecision = evaluatePotionTrigger({
        rule: config.lifeRule,
        reading: parsed.life,
        isTargetFocused,
        pauseOnFocusLoss: config.pauseOnFocusLoss,
        nowMs: now,
        cooldownUntilMs: lifeCooldownUntilRef.current,
      });

      if (lifeDecision.shouldTrigger) {
        lifeCooldownUntilRef.current = now + lifeDecision.reactionDelayMs + lifeDecision.nextCooldownMs;
        const tId = window.setTimeout(() => {
          setSimLife((hp) => Math.min(simMaxLife, hp + 320));
          showBanner(
            `Heiltrank [${config.lifeRule.key}] gedrückt · Reaktion +${lifeDecision.reactionDelayMs}ms · Halten ${lifeDecision.keyHoldMs}ms`
          );
        }, lifeDecision.reactionDelayMs);
        pendingTimersRef.current.push(tId);
      }

      const manaDecision = evaluatePotionTrigger({
        rule: config.manaRule,
        reading: parsed.mana,
        isTargetFocused,
        pauseOnFocusLoss: config.pauseOnFocusLoss,
        nowMs: now,
        cooldownUntilMs: manaCooldownUntilRef.current,
      });

      if (manaDecision.shouldTrigger) {
        manaCooldownUntilRef.current = now + manaDecision.reactionDelayMs + manaDecision.nextCooldownMs;
        const tId = window.setTimeout(() => {
          setSimMana((mp) => Math.min(simMaxMana, mp + 280));
          showBanner(
            `Manatrank [${config.manaRule.key}] gedrückt · Reaktion +${manaDecision.reactionDelayMs}ms · Halten ${manaDecision.keyHoldMs}ms`
          );
        }, manaDecision.reactionDelayMs);
        pendingTimersRef.current.push(tId);
      }
    },
    [
      config.lifeRule,
      config.manaRule,
      config.pauseOnFocusLoss,
      isRunning,
      isTargetFocused,
      showBanner,
    ]
  );

  useEffect(() => {
    if (activeTab === 'vision') return;
    const defaultLines = [
      `Life: ${Math.round(simLife)} / ${simMaxLife}`,
      `Mana: ${Math.round(simMana)} / ${simMaxMana}`,
    ];
    const parsed = parseVitalsFromLines(defaultLines, config.recognition);
    setLiveVitals(parsed);
    evaluateRulesAgainstVitals(parsed);
  }, [activeTab, simLife, simMana, config.recognition, evaluateRulesAgainstVitals]);

  const lastLinesSignatureRef = useRef('');
  const handleFrameInspected = useCallback(
    ({ diffScore, visibleLines }: { diffScore: number; visibleLines: string[] }) => {
      const signature = visibleLines.join('|');
      const changed = signature !== lastLinesSignatureRef.current || diffScore >= config.recognition.diffThreshold;

      if (!changed) {
        setOcrSkippedCount((c) => c + 1);
        return;
      }

      lastLinesSignatureRef.current = signature;
      setLastDiffScore(diffScore);

      const parsed = parseVitalsFromLines(visibleLines, config.recognition);
      setLiveVitals(parsed);
      evaluateRulesAgainstVitals(parsed);
    },
    [config.recognition, evaluateRulesAgainstVitals]
  );

  const handleApplyPreset = (presetName: string) => {
    if (presetName === 'Standard-Profil') {
      setConfig((prev) => ({
        ...DEFAULT_CONFIG,
        targetProcess: prev.targetProcess,
        targetWindowTitle: prev.targetWindowTitle,
        lifeRoi: prev.lifeRoi,
        manaRoi: prev.manaRoi,
        updater: prev.updater,
      }));
      return;
    }
    const preset = PRESET_PROFILES[presetName];
    if (!preset) return;
    setConfig((prev) => ({
      ...prev,
      ...preset,
      lifeRule: { ...prev.lifeRule, ...(preset.lifeRule ?? {}) },
      manaRule: { ...prev.manaRule, ...(preset.manaRule ?? {}) },
    }));
  };

  const handleResetDefaults = () => {
    setConfig(DEFAULT_CONFIG);
  };

  return (
    <div className="flex h-screen w-full overflow-hidden bg-[#0B0D11] text-[#F1F4F8]">
      <Sidebar
        activeTab={activeTab}
        onSelectTab={setActiveTab}
        config={config}
        onApplyPreset={handleApplyPreset}
        onResetDefaults={handleResetDefaults}
        isRunning={isRunning}
        isTargetFocused={isTargetFocused}
        liveVitals={liveVitals}
        mobileOpen={mobileMenuOpen}
        onCloseMobile={() => setMobileMenuOpen(false)}
      />

      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <TopBar
          activeTab={activeTab}
          config={config}
          isRunning={isRunning}
          isTargetFocused={isTargetFocused}
          onToggleRunning={handleToggleRunning}
          onOpenMobileMenu={() => setMobileMenuOpen(true)}
        />

        <main className="flex-1 overflow-y-auto px-4 py-6 sm:px-6 lg:px-8">
          {activeTab === 'config' && (
            <ConfigView
              config={config}
              onUpdateConfig={setConfig}
              isTargetFocused={isTargetFocused}
              onToggleTargetFocus={handleToggleTargetFocus}
              onNavigateToVision={() => setActiveTab('vision')}
            />
          )}

          {activeTab === 'vision' && (
            <VisionLabView
              config={config}
              onUpdateConfig={setConfig}
              simLife={simLife}
              simMaxLife={simMaxLife}
              simMana={simMana}
              simMaxMana={simMaxMana}
              lineOrderVariant={lineOrderVariant}
              combatActive={combatActive}
              isRunning={isRunning}
              isTargetFocused={isTargetFocused}
              liveVitals={liveVitals}
              lastDiffScore={lastDiffScore}
              ocrSkippedCount={ocrSkippedCount}
              lastTriggeredBanner={lastTriggeredBanner}
              onDamageLife={() => setSimLife((hp) => Math.max(40, hp - 180))}
              onSpendMana={() => setSimMana((mp) => Math.max(20, mp - 160))}
              onRefillVitals={() => {
                setSimLife(simMaxLife);
                setSimMana(simMaxMana);
              }}
              onToggleCombat={() => setCombatActive((prev) => !prev)}
              onShuffleLines={() => setLineOrderVariant((v) => (v + 1) % 4)}
              onToggleTargetFocus={handleToggleTargetFocus}
              onFrameInspected={handleFrameInspected}
            />
          )}

          {activeTab === 'export' && (
            <DesktopExportView config={config} onUpdateConfig={setConfig} />
          )}
        </main>
      </div>
    </div>
  );
}
