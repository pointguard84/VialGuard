import type { ParsedVitals, RecognitionConfig, ThresholdMode, VitalReading } from './types';

/**
 * Corrects common OCR character confusions inside numeric segments
 * caused by complex, textured, or brightly lit game backgrounds.
 */
export function normalizeNumericOcrToken(raw: string): string {
  let out = raw
    .replace(/[OoQq]/g, '0')
    .replace(/[Il|!]/g, '1')
    .replace(/[Ss]/g, '5')
    .replace(/[Bb]/g, '8')
    .replace(/[Zz]/g, '2');

  // Strip German/US thousands separators like 2.181 or 12,450 while keeping decimals like 38.5%
  for (let i = 0; i < 3; i++) {
    const next = out.replace(/(\d)[.,](\d{3})(?=$|[^0-9])/g, '$1$2');
    if (next === out) break;
    out = next;
  }

  return out.replace(/[,]/g, '.');
}

interface ExtractedNumberPair {
  current: number;
  max: number | null;
  percent: number | null;
  confidence: number;
}

/**
 * Extracts either a ratio (e.g. "420 / 1000"), a percentage ("62%"),
 * or a standalone numeric value from a cleaned line.
 */
export function extractNumericFromLine(
  line: string,
  ocrNoiseCorrection: boolean
): ExtractedNumberPair | null {
  // Strip leading label text so OCR correction only touches value tokens
  const valuePartMatch = line.match(/[:=\-\s]+([0-9OoQqIl|!SsBbZz.,\s/%]+)$/);
  const candidate = valuePartMatch ? valuePartMatch[1] : line;
  const cleaned = ocrNoiseCorrection ? normalizeNumericOcrToken(candidate) : candidate;

  // 1. Check ratio format: current / max (e.g. "480 / 1000" or "480/1000")
  const ratioMatch = cleaned.match(/(\d+(?:\.\d+)?)\s*\/\s*(\d+(?:\.\d+)?)/);
  if (ratioMatch) {
    const current = Number.parseFloat(ratioMatch[1]);
    const max = Number.parseFloat(ratioMatch[2]);
    if (Number.isFinite(current) && Number.isFinite(max) && max > 0) {
      const clampedCurrent = Math.max(0, Math.min(current, max * 1.5));
      const percent = Math.round(Math.min(100, Math.max(0, (clampedCurrent / max) * 100)) * 10) / 10;
      return { current: clampedCurrent, max, percent, confidence: 0.96 };
    }
  }

  // 2. Check explicit percentage format: "42%" or "42.5 %"
  const pctMatch = cleaned.match(/(\d+(?:\.\d+)?)\s*%/);
  if (pctMatch) {
    const pct = Number.parseFloat(pctMatch[1]);
    if (Number.isFinite(pct) && pct >= 0 && pct <= 100) {
      return { current: pct, max: 100, percent: pct, confidence: 0.93 };
    }
  }

  // 3. Standalone number fallback (e.g. "HP 650")
  const singleMatch = cleaned.match(/(\d+(?:\.\d+)?)/);
  if (singleMatch) {
    const val = Number.parseFloat(singleMatch[1]);
    if (Number.isFinite(val)) {
      return { current: val, max: null, percent: null, confidence: 0.84 };
    }
  }

  return null;
}

function matchesAnyKeyword(lowerLine: string, keywords: string[]): boolean {
  return keywords.some((kw) => {
    const normalized = kw.trim().toLowerCase();
    if (!normalized) return false;
    // Word boundary match or start-of-token prefix so "hp" matches "HP:" or "HP 100"
    const escaped = normalized.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const regex = new RegExp(`(^|[^a-zäöüß])${escaped}([^a-zäöüß]|$)`, 'i');
    return regex.test(lowerLine);
  });
}

/**
 * Parses HP (Life) and Mana from arbitrary multi-line OCR output.
 * Explicitly resilient to varying line positions, swapped order,
 * extra HUD lines (FPS, Level, Buffs), and noisy backgrounds.
 */
export function parseVitalsFromLines(
  lines: string[],
  config: RecognitionConfig
): ParsedVitals {
  let life: VitalReading | null = null;
  let mana: VitalReading | null = null;
  const unmatchedLines: string[] = [];
  const unlabeledCandidates: Array<{ line: string; index: number; parsed: ExtractedNumberPair }> = [];

  for (let i = 0; i < lines.length; i++) {
    const rawLine = lines[i].trim();
    if (!rawLine) continue;

    const lower = rawLine.toLowerCase();
    const isLife = matchesAnyKeyword(lower, config.lifeKeywords);
    const isMana = matchesAnyKeyword(lower, config.manaKeywords);

    if (isLife && !life) {
      const parsed = extractNumericFromLine(rawLine, config.ocrNoiseCorrection);
      if (parsed) {
        life = { ...parsed, rawLine, lineIndex: i };
        continue;
      }
    }

    if (isMana && !mana) {
      const parsed = extractNumericFromLine(rawLine, config.ocrNoiseCorrection);
      if (parsed) {
        mana = { ...parsed, rawLine, lineIndex: i };
        continue;
      }
    }

    // Keep track of ratio/percent lines without labels in case OCR clipped the keyword
    const fallbackParsed = extractNumericFromLine(rawLine, config.ocrNoiseCorrection);
    if (fallbackParsed && (fallbackParsed.max !== null || rawLine.includes('%'))) {
      unlabeledCandidates.push({ line: rawLine, index: i, parsed: fallbackParsed });
    } else {
      unmatchedLines.push(rawLine);
    }
  }

  // Secondary positional fallback only if keywords weren't found and we have clean ratio lines
  if (!life && !mana && unlabeledCandidates.length >= 2) {
    life = {
      ...unlabeledCandidates[0].parsed,
      confidence: Math.min(unlabeledCandidates[0].parsed.confidence, 0.72),
      rawLine: unlabeledCandidates[0].line,
      lineIndex: unlabeledCandidates[0].index,
    };
    mana = {
      ...unlabeledCandidates[1].parsed,
      confidence: Math.min(unlabeledCandidates[1].parsed.confidence, 0.72),
      rawLine: unlabeledCandidates[1].line,
      lineIndex: unlabeledCandidates[1].index,
    };
  } else {
    for (const candidate of unlabeledCandidates) {
      unmatchedLines.push(candidate.line);
    }
  }

  return { life, mana, unmatchedLines };
}

/**
 * Checks whether the current vital reading has fallen below the user's configured threshold.
 */
export function evaluateThreshold(
  current: number,
  max: number | null,
  mode: ThresholdMode,
  threshold: number
): boolean {
  if (!Number.isFinite(current) || !Number.isFinite(threshold)) {
    return false;
  }

  if (mode === 'absolute') {
    return current <= threshold;
  }

  // Percent mode
  if (max !== null && max > 0) {
    const pct = (current / max) * 100;
    return pct <= threshold;
  }

  // If max is null, assume current itself represents a 0-100 percentage only if <= 100
  if (current >= 0 && current <= 100) {
    return current <= threshold;
  }

  return false;
}
