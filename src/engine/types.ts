export type ThresholdMode = 'percent' | 'absolute';

export type PreprocessMode =
  | 'adaptive-contrast'
  | 'luma-isolation'
  | 'morphological-outline'
  | 'high-contrast-binary';

export type SceneBackground =
  | 'dark-dungeon'
  | 'bright-snow'
  | 'lava-combat'
  | 'forest-dappled'
  | 'noisy-ui';

export type WorkspaceTab = 'config' | 'vision' | 'export';

export type RoiTarget = 'life' | 'mana';

export const FIXED_GITHUB_REPO = 'pointguard84/VialGuard';
export const AUTO_RANDOM_DELAY_MS = 100;

export interface UpdaterConfig {
  currentVersion: string;
  exeAssetName: string;
}

export interface PotionRule {
  enabled: boolean;
  key: string;
  thresholdMode: ThresholdMode;
  thresholdValue: number;
  cooldownMinMs: number;
  cooldownMaxMs: number;
  reactionDelayMinMs: number;
  reactionDelayMaxMs: number;
  keyHoldMinMs: number;
  keyHoldMaxMs: number;
}

export interface RoiRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface RecognitionConfig {
  preprocessMode: PreprocessMode;
  lifeKeywords: string[];
  manaKeywords: string[];
  diffThreshold: number;
  pollIntervalMs: number;
  allowSwappedOrder: boolean;
  ocrNoiseCorrection: boolean;
}

export interface AppConfig {
  profileName: string;
  targetProcess: string;
  targetWindowTitle: string;
  pauseOnFocusLoss: boolean;
  emergencyStopKey: string;
  lifeRule: PotionRule;
  manaRule: PotionRule;
  lifeRoi: RoiRect;
  manaRoi: RoiRect;
  recognition: RecognitionConfig;
  updater: UpdaterConfig;
}

export interface VitalReading {
  current: number;
  max: number | null;
  percent: number | null;
  rawLine: string;
  lineIndex: number;
  confidence: number;
}

export interface ParsedVitals {
  life: VitalReading | null;
  mana: VitalReading | null;
  unmatchedLines: string[];
}

export interface TriggerDecision {
  shouldTrigger: boolean;
  reason: 'triggered' | 'disabled' | 'above-threshold' | 'on-cooldown' | 'not-focused' | 'no-reading';
  reactionDelayMs: number;
  keyHoldMs: number;
  nextCooldownMs: number;
}

export const DEFAULT_CONFIG: AppConfig = {
  profileName: 'Standard-Profil',
  targetProcess: 'MeinSpiel.exe',
  targetWindowTitle: 'Mein Spiel',
  pauseOnFocusLoss: true,
  emergencyStopKey: 'F12',
  lifeRule: {
    enabled: true,
    key: '1',
    thresholdMode: 'percent',
    thresholdValue: 55,
    cooldownMinMs: 1150,
    cooldownMaxMs: 1150 + AUTO_RANDOM_DELAY_MS,
    reactionDelayMinMs: 0,
    reactionDelayMaxMs: AUTO_RANDOM_DELAY_MS,
    keyHoldMinMs: 28,
    keyHoldMaxMs: 72,
  },
  manaRule: {
    enabled: true,
    key: '2',
    thresholdMode: 'percent',
    thresholdValue: 35,
    cooldownMinMs: 1400,
    cooldownMaxMs: 1400 + AUTO_RANDOM_DELAY_MS,
    reactionDelayMinMs: 0,
    reactionDelayMaxMs: AUTO_RANDOM_DELAY_MS,
    keyHoldMinMs: 30,
    keyHoldMaxMs: 76,
  },
  lifeRoi: {
    x: 22,
    y: 26,
    width: 226,
    height: 102,
  },
  manaRoi: {
    x: 392,
    y: 26,
    width: 226,
    height: 102,
  },
  recognition: {
    preprocessMode: 'adaptive-contrast',
    lifeKeywords: ['life', 'leben', 'hp', 'lp', 'health'],
    manaKeywords: ['mana', 'mp', 'magicka', 'sp'],
    diffThreshold: 2.5,
    pollIntervalMs: 25,
    allowSwappedOrder: true,
    ocrNoiseCorrection: true,
  },
  updater: {
    currentVersion: '1.2.0',
    exeAssetName: 'VialGuard.exe',
  },
};

export const PRESET_PROFILES: Record<string, Partial<AppConfig>> = {
  'ARPG Schnell (Hoher Schaden)': {
    profileName: 'ARPG Schnell (Hoher Schaden)',
    lifeRule: {
      enabled: true,
      key: '1',
      thresholdMode: 'percent',
      thresholdValue: 65,
      cooldownMinMs: 400,
      cooldownMaxMs: 400 + AUTO_RANDOM_DELAY_MS,
      reactionDelayMinMs: 0,
      reactionDelayMaxMs: AUTO_RANDOM_DELAY_MS,
      keyHoldMinMs: 22,
      keyHoldMaxMs: 56,
    },
    manaRule: {
      enabled: true,
      key: '2',
      thresholdMode: 'percent',
      thresholdValue: 30,
      cooldownMinMs: 900,
      cooldownMaxMs: 900 + AUTO_RANDOM_DELAY_MS,
      reactionDelayMinMs: 0,
      reactionDelayMaxMs: AUTO_RANDOM_DELAY_MS,
      keyHoldMinMs: 24,
      keyHoldMaxMs: 62,
    },
  },
  'MMO Entspannt (Boss-Kampf)': {
    profileName: 'MMO Entspannt (Boss-Kampf)',
    lifeRule: {
      enabled: true,
      key: 'F1',
      thresholdMode: 'percent',
      thresholdValue: 45,
      cooldownMinMs: 2400,
      cooldownMaxMs: 2400 + AUTO_RANDOM_DELAY_MS,
      reactionDelayMinMs: 0,
      reactionDelayMaxMs: AUTO_RANDOM_DELAY_MS,
      keyHoldMinMs: 34,
      keyHoldMaxMs: 85,
    },
    manaRule: {
      enabled: true,
      key: 'F2',
      thresholdMode: 'percent',
      thresholdValue: 25,
      cooldownMinMs: 3000,
      cooldownMaxMs: 3000 + AUTO_RANDOM_DELAY_MS,
      reactionDelayMinMs: 0,
      reactionDelayMaxMs: AUTO_RANDOM_DELAY_MS,
      keyHoldMinMs: 34,
      keyHoldMaxMs: 85,
    },
  },
  'Absolutwerte (Feste Lebenspunkte)': {
    profileName: 'Absolutwerte (Feste Lebenspunkte)',
    lifeRule: {
      enabled: true,
      key: 'Q',
      thresholdMode: 'absolute',
      thresholdValue: 450,
      cooldownMinMs: 1100,
      cooldownMaxMs: 1100 + AUTO_RANDOM_DELAY_MS,
      reactionDelayMinMs: 0,
      reactionDelayMaxMs: AUTO_RANDOM_DELAY_MS,
      keyHoldMinMs: 26,
      keyHoldMaxMs: 68,
    },
    manaRule: {
      enabled: true,
      key: 'E',
      thresholdMode: 'absolute',
      thresholdValue: 200,
      cooldownMinMs: 1500,
      cooldownMaxMs: 1500 + AUTO_RANDOM_DELAY_MS,
      reactionDelayMinMs: 0,
      reactionDelayMaxMs: AUTO_RANDOM_DELAY_MS,
      keyHoldMinMs: 28,
      keyHoldMaxMs: 70,
    },
  },
};
