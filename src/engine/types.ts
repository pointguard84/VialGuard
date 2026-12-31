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

export type UpdateChannel = 'releases-exe' | 'branch-push';

export interface UpdaterConfig {
  githubRepo: string;
  branch: string;
  currentVersion: string;
  channel: UpdateChannel;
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
  roi: RoiRect;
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
    cooldownMaxMs: 1650,
    reactionDelayMinMs: 38,
    reactionDelayMaxMs: 118,
    keyHoldMinMs: 28,
    keyHoldMaxMs: 72,
  },
  manaRule: {
    enabled: true,
    key: '2',
    thresholdMode: 'percent',
    thresholdValue: 35,
    cooldownMinMs: 1400,
    cooldownMaxMs: 2100,
    reactionDelayMinMs: 45,
    reactionDelayMaxMs: 135,
    keyHoldMinMs: 30,
    keyHoldMaxMs: 76,
  },
  roi: {
    x: 24,
    y: 22,
    width: 248,
    height: 112,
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
    githubRepo: 'dein-name/vialguard',
    branch: 'main',
    currentVersion: '1.0.0',
    channel: 'releases-exe',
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
      cooldownMinMs: 650,
      cooldownMaxMs: 980,
      reactionDelayMinMs: 24,
      reactionDelayMaxMs: 78,
      keyHoldMinMs: 22,
      keyHoldMaxMs: 56,
    },
    manaRule: {
      enabled: true,
      key: '2',
      thresholdMode: 'percent',
      thresholdValue: 30,
      cooldownMinMs: 900,
      cooldownMaxMs: 1450,
      reactionDelayMinMs: 35,
      reactionDelayMaxMs: 95,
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
      cooldownMaxMs: 3300,
      reactionDelayMinMs: 65,
      reactionDelayMaxMs: 165,
      keyHoldMinMs: 34,
      keyHoldMaxMs: 85,
    },
    manaRule: {
      enabled: true,
      key: 'F2',
      thresholdMode: 'percent',
      thresholdValue: 25,
      cooldownMinMs: 3000,
      cooldownMaxMs: 4200,
      reactionDelayMinMs: 75,
      reactionDelayMaxMs: 185,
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
      cooldownMaxMs: 1600,
      reactionDelayMinMs: 35,
      reactionDelayMaxMs: 110,
      keyHoldMinMs: 26,
      keyHoldMaxMs: 68,
    },
    manaRule: {
      enabled: true,
      key: 'E',
      thresholdMode: 'absolute',
      thresholdValue: 200,
      cooldownMinMs: 1500,
      cooldownMaxMs: 2200,
      reactionDelayMinMs: 45,
      reactionDelayMaxMs: 130,
      keyHoldMinMs: 28,
      keyHoldMaxMs: 70,
    },
  },
};
