import type { PotionRule, TriggerDecision, VitalReading } from './types';
import { evaluateThreshold } from './vitalsParser';

export type RandomSource = () => number;

/**
 * Generates a human-like sample inside [min, max] using a truncated Gaussian
 * (Box-Muller transform). Human reaction times cluster naturally near the center
 * with occasional slightly faster or slower responses, avoiding robotic uniform distributions.
 */
export function sampleTruncatedGaussian(
  min: number,
  max: number,
  rng: RandomSource = Math.random
): number {
  const low = Math.min(min, max);
  const high = Math.max(min, max);
  if (high - low <= 0.0001) {
    return Math.round(low);
  }

  const mean = (low + high) / 2;
  const stdDev = (high - low) / 4.2;

  // Box-Muller with safe epsilon to avoid Math.log(0)
  const u1 = Math.max(1e-7, rng());
  const u2 = rng();
  const z = Math.sqrt(-2.0 * Math.log(u1)) * Math.cos(2.0 * Math.PI * u2);
  const sample = mean + z * stdDev;

  return Math.round(Math.min(high, Math.max(low, sample)));
}

/**
 * Generates a preview distribution of N realistic human intervals for visualization.
 */
export function generateTimingSamples(
  min: number,
  max: number,
  count: number,
  rng: RandomSource = Math.random
): number[] {
  const samples: number[] = [];
  for (let i = 0; i < count; i++) {
    samples.push(sampleTruncatedGaussian(min, max, rng));
  }
  return samples;
}

/**
 * Evaluates whether a potion should be triggered right now, respecting:
 * - Foreground window focus lock (instant pause when target app loses focus)
 * - Rule enabled toggle
 * - Active randomized cooldown window
 * - Threshold crossing
 */
export function evaluatePotionTrigger(params: {
  rule: PotionRule;
  reading: VitalReading | null;
  isTargetFocused: boolean;
  pauseOnFocusLoss: boolean;
  nowMs: number;
  cooldownUntilMs: number;
  rng?: RandomSource;
}): TriggerDecision {
  const {
    rule,
    reading,
    isTargetFocused,
    pauseOnFocusLoss,
    nowMs,
    cooldownUntilMs,
    rng = Math.random,
  } = params;

  if (pauseOnFocusLoss && !isTargetFocused) {
    return {
      shouldTrigger: false,
      reason: 'not-focused',
      reactionDelayMs: 0,
      keyHoldMs: 0,
      nextCooldownMs: 0,
    };
  }

  if (!rule.enabled) {
    return {
      shouldTrigger: false,
      reason: 'disabled',
      reactionDelayMs: 0,
      keyHoldMs: 0,
      nextCooldownMs: 0,
    };
  }

  if (!reading) {
    return {
      shouldTrigger: false,
      reason: 'no-reading',
      reactionDelayMs: 0,
      keyHoldMs: 0,
      nextCooldownMs: 0,
    };
  }

  if (nowMs < cooldownUntilMs) {
    return {
      shouldTrigger: false,
      reason: 'on-cooldown',
      reactionDelayMs: 0,
      keyHoldMs: 0,
      nextCooldownMs: 0,
    };
  }

  const below = evaluateThreshold(
    reading.current,
    reading.max,
    rule.thresholdMode,
    rule.thresholdValue
  );

  if (!below) {
    return {
      shouldTrigger: false,
      reason: 'above-threshold',
      reactionDelayMs: 0,
      keyHoldMs: 0,
      nextCooldownMs: 0,
    };
  }

  const reactionDelayMs = sampleTruncatedGaussian(
    rule.reactionDelayMinMs,
    rule.reactionDelayMaxMs,
    rng
  );
  const keyHoldMs = sampleTruncatedGaussian(rule.keyHoldMinMs, rule.keyHoldMaxMs, rng);
  const nextCooldownMs = sampleTruncatedGaussian(
    rule.cooldownMinMs,
    rule.cooldownMaxMs,
    rng
  );

  return {
    shouldTrigger: true,
    reason: 'triggered',
    reactionDelayMs,
    keyHoldMs,
    nextCooldownMs,
  };
}
