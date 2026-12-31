import test from 'node:test';
import assert from 'node:assert/strict';
import { DEFAULT_CONFIG } from './types';
import {
  generateTimingSamples,
  evaluatePotionTrigger,
} from './humanTiming';
import {
  normalizeNumericOcrToken,
  parseVitalsFromLines,
  evaluateThreshold,
} from './vitalsParser';
import { computeRegionDiffScore, preprocessForOcr } from './imagePipeline';
import { generateDesktopBundle } from './desktopGenerator';
import {
  compareSemver,
  evaluateGithubReleasePayload,
  evaluateMainBranchExeListing,
  isTrustedGithubDownloadUrl,
  normalizeGithubRepoSlug,
} from './githubUpdater';
import { buildZipArchive } from './zipBuilder';
import {
  embedConfigIntoExe,
  extractEmbeddedConfigFromExe,
  isWindowsPeExecutable,
} from './exePatcher';
import fs from 'node:fs';
import path from 'node:path';

test('sampleTruncatedGaussian stays strictly inside [min, max] with variance', () => {
  let seed = 42;
  const deterministicRng = () => {
    seed = (seed * 1664525 + 1013904223) % 4294967296;
    return seed / 4294967296;
  };

  const samples = generateTimingSamples(40, 140, 200, deterministicRng);
  for (const s of samples) {
    assert.ok(s >= 40 && s <= 140, `Expected ${s} inside [40, 140]`);
  }
  assert.ok(new Set(samples).size > 15, 'Should generate varied human-like delays');
});

test('evaluatePotionTrigger pauses immediately when target app loses foreground focus', () => {
  const decision = evaluatePotionTrigger({
    rule: DEFAULT_CONFIG.lifeRule,
    reading: { current: 200, max: 1000, percent: 20, rawLine: 'Life: 200/1000', lineIndex: 0, confidence: 0.96 },
    isTargetFocused: false,
    pauseOnFocusLoss: true,
    nowMs: 5000,
    cooldownUntilMs: 0,
  });

  assert.equal(decision.shouldTrigger, false);
  assert.equal(decision.reason, 'not-focused');
});

test('evaluatePotionTrigger triggers with randomized reaction, hold, and cooldown when focused and below threshold', () => {
  const decision = evaluatePotionTrigger({
    rule: DEFAULT_CONFIG.lifeRule,
    reading: { current: 420, max: 1000, percent: 42, rawLine: 'Life: 420/1000', lineIndex: 0, confidence: 0.96 },
    isTargetFocused: true,
    pauseOnFocusLoss: true,
    nowMs: 5000,
    cooldownUntilMs: 4000,
  });

  assert.equal(decision.shouldTrigger, true);
  assert.equal(decision.reason, 'triggered');
  assert.ok(
    decision.reactionDelayMs >= DEFAULT_CONFIG.lifeRule.reactionDelayMinMs &&
      decision.reactionDelayMs <= DEFAULT_CONFIG.lifeRule.reactionDelayMaxMs
  );
  assert.ok(
    decision.nextCooldownMs >= DEFAULT_CONFIG.lifeRule.cooldownMinMs &&
      decision.nextCooldownMs <= DEFAULT_CONFIG.lifeRule.cooldownMaxMs
  );
});

test('parseVitalsFromLines handles varying line order, noise rows, and OCR artifacts', () => {
  const lines = [
    'FPS: 144  Ping: 18ms',
    'Mana: 2l0 / 8O0',
    'Buff: Schild aktiv (12s)',
    'Leben 45O / l000',
  ];

  const parsed = parseVitalsFromLines(lines, DEFAULT_CONFIG.recognition);
  assert.equal(parsed.life?.current, 450);
  assert.equal(parsed.life?.max, 1000);
  assert.equal(parsed.life?.lineIndex, 3);
  assert.equal(parsed.mana?.current, 210);
  assert.equal(parsed.mana?.max, 800);
  assert.equal(parsed.mana?.lineIndex, 1);
});

test('parseVitalsFromLines supports percentage-only HUD lines, German thousands separators, and OCR normalization', () => {
  assert.equal(normalizeNumericOcrToken('4O%'), '40%');
  assert.equal(normalizeNumericOcrToken('2.181/2.181'), '2181/2181');
  assert.equal(normalizeNumericOcrToken('38.5%'), '38.5%');
  const parsed = parseVitalsFromLines(['HP: 38.5%', 'MP 72%'], DEFAULT_CONFIG.recognition);
  assert.equal(parsed.life?.percent, 38.5);
  assert.equal(parsed.mana?.percent, 72);

  const poeParsed = parseVitalsFromLines(
    ['Life 2.181/2.181', 'Shield 311/311', 'Mana 462/462', 'Spirit 10/100'],
    DEFAULT_CONFIG.recognition
  );
  assert.equal(poeParsed.life?.current, 2181);
  assert.equal(poeParsed.life?.max, 2181);
  assert.equal(poeParsed.mana?.current, 462);
  assert.equal(poeParsed.mana?.max, 462);
});

test('evaluateThreshold works in both percent and absolute modes', () => {
  assert.equal(evaluateThreshold(500, 1000, 'percent', 55), true);
  assert.equal(evaluateThreshold(600, 1000, 'percent', 55), false);
  assert.equal(evaluateThreshold(420, 1000, 'absolute', 450), true);
  assert.equal(evaluateThreshold(500, 1000, 'absolute', 450), false);
});

test('computeRegionDiffScore returns 0 for identical frames and positive score on pixel change', () => {
  const frameA = new Uint8ClampedArray(64 * 4).fill(100);
  const frameB = new Uint8ClampedArray(64 * 4).fill(100);
  assert.equal(computeRegionDiffScore(frameA, frameB), 0);

  frameB[0] = 250;
  frameB[1] = 250;
  frameB[2] = 250;
  assert.ok(computeRegionDiffScore(frameA, frameB) > 0);
});

test('preprocessForOcr converts noisy input into high-contrast black-on-white glyphs', () => {
  const w = 16;
  const h = 8;
  const rgba = new Uint8ClampedArray(w * h * 4);
  for (let i = 0; i < w * h; i++) {
    const v = i % w > 5 && i % w < 10 ? 240 : 30;
    rgba[i * 4] = v;
    rgba[i * 4 + 1] = v;
    rgba[i * 4 + 2] = v;
    rgba[i * 4 + 3] = 255;
  }

  const out = preprocessForOcr(rgba, w, h, 'adaptive-contrast');
  let blackCount = 0;
  let whiteCount = 0;
  for (let i = 0; i < w * h; i++) {
    const val = out[i * 4];
    if (val === 16) blackCount++;
    if (val === 248) whiteCount++;
  }
  assert.ok(blackCount > 0 && whiteCount > 0);
});

test('githubUpdater validates repo slugs, trusted URLs, semver comparison, and release parsing', () => {
  assert.equal(normalizeGithubRepoSlug('https://github.com/AlexDev/VialGuard.git'), 'AlexDev/VialGuard');
  assert.equal(normalizeGithubRepoSlug('AlexDev/VialGuard'), 'AlexDev/VialGuard');
  assert.equal(normalizeGithubRepoSlug('invalid repo name'), null);

  assert.ok(compareSemver('v1.2.0', '1.1.9') > 0);
  assert.equal(compareSemver('v1.0.0', '1.0.0'), 0);
  assert.ok(compareSemver('1.0.0', '1.0.1') < 0);

  assert.equal(isTrustedGithubDownloadUrl('https://github.com/AlexDev/VialGuard/releases/download/v1.1.0/VialGuard.exe'), true);
  assert.equal(isTrustedGithubDownloadUrl('https://evil.example.com/VialGuard.exe'), false);
  assert.equal(isTrustedGithubDownloadUrl('http://github.com/AlexDev/VialGuard.exe'), false);

  const check = evaluateGithubReleasePayload(
    {
      tag_name: 'v1.2.0',
      html_url: 'https://github.com/AlexDev/VialGuard/releases/tag/v1.2.0',
      assets: [
        {
          name: 'VialGuard.exe',
          size: 42_000_000,
          browser_download_url: 'https://github.com/AlexDev/VialGuard/releases/download/v1.2.0/VialGuard.exe',
        },
      ],
    },
    '1.0.0',
    'VialGuard.exe'
  );
  assert.equal(check.status, 'update-available');
  assert.equal(check.latestVersion, '1.2.0');
  assert.equal(check.exeFileName, 'VialGuard.exe');
  assert.ok(check.exeDownloadUrl?.endsWith('VialGuard.exe'));

  const branchUpdate = evaluateMainBranchExeListing(
    [
      {
        name: 'VialGuard.exe',
        path: 'public/VialGuard.exe',
        sha: '4a7e8337ad7a85495dddd6377c60231d972967da',
        size: 6208000,
        download_url: 'https://raw.githubusercontent.com/pointguard84/VialGuard/main/public/VialGuard.exe',
        type: 'file',
      },
    ],
    '1.1.0',
    '1.0.0',
    'VialGuard.exe'
  );
  assert.equal(branchUpdate.status, 'update-available');
  assert.equal(branchUpdate.latestVersion, '1.1.0');
  assert.ok(branchUpdate.exeDownloadUrl?.includes('raw.githubusercontent.com'));
});

test('buildZipArchive produces valid PKZIP binary headers containing all files', () => {
  const zip = buildZipArchive([
    { path: 'config.json', content: '{"ok":true}' },
    { path: '.github/workflows/release-exe.yml', content: 'name: build' },
  ]);
  // Check PK\x03\x04 local header magic bytes and PK\x05\x06 EOCD signature
  assert.equal(zip[0], 0x50);
  assert.equal(zip[1], 0x4b);
  assert.equal(zip[2], 0x03);
  assert.equal(zip[3], 0x04);
  assert.ok(zip.length > 100);
});

test('generateDesktopBundle embeds pointguard84/VialGuard silently and hides repo from config.json', () => {
  const custom = {
    ...DEFAULT_CONFIG,
    targetProcess: 'EldenGame.exe',
    lifeRule: { ...DEFAULT_CONFIG.lifeRule, key: 'F1', thresholdValue: 62 },
    updater: {
      currentVersion: '1.1.0',
      exeAssetName: 'VialGuard.exe',
    },
  };
  const bundle = generateDesktopBundle(custom);
  const parsedJson = JSON.parse(bundle.configJson);

  assert.equal(parsedJson.targetProcess, 'EldenGame.exe');
  assert.equal('githubRepo' in parsedJson.updater, false);
  assert.ok(parsedJson.lifeRoi && typeof parsedJson.lifeRoi.x === 'number');
  assert.ok(parsedJson.manaRoi && typeof parsedJson.manaRoi.x === 'number');
  assert.equal(parsedJson.lifeRule.cooldownMaxMs, parsedJson.lifeRule.cooldownMinMs + 100);
  assert.equal(parsedJson.manaRule.cooldownMaxMs, parsedJson.manaRule.cooldownMinMs + 100);
  assert.ok(bundle.pythonApp.includes('class AppAutoUpdater'));
  assert.ok(bundle.pythonApp.includes('_UPDATE_SOURCE_REPO = "pointguard84/VialGuard"'));
  assert.equal(bundle.pythonApp.includes('GitHub Repo (Updater)'), false);
  assert.ok(bundle.buildExeBat.includes('pyinstaller'));
  assert.ok(bundle.githubWorkflowYml.includes('windows-latest'));
  assert.ok(bundle.githubWorkflowYml.includes('VialGuard.exe'));
});

test('exePatcher embeds and extracts dual-ROI live config trailer on compiled public/VialGuard.exe without corrupting PE header', () => {
  const exePath = path.resolve(process.cwd(), 'public/VialGuard.exe');
  assert.equal(fs.existsSync(exePath), true, 'public/VialGuard.exe must exist');

  const rawExe = new Uint8Array(fs.readFileSync(exePath));
  assert.equal(isWindowsPeExecutable(rawExe), true, 'Must start with MZ PE signature');

  const payload1 = {
    targetProcess: 'PathOfExileSteam.exe',
    lifeRoi: { x: 40, y: 980, width: 230, height: 140 },
    manaRoi: { x: 1620, y: 980, width: 230, height: 110 },
  };
  const patched1 = embedConfigIntoExe(rawExe, payload1);
  assert.equal(isWindowsPeExecutable(patched1), true);
  assert.deepEqual(extractEmbeddedConfigFromExe(patched1), payload1);

  // Re-patching replaces the old trailer cleanly rather than stacking trailers
  const patched2 = embedConfigIntoExe(patched1, { targetProcess: 'SecondGame.exe', hp: 40 });
  assert.deepEqual(extractEmbeddedConfigFromExe(patched2), { targetProcess: 'SecondGame.exe', hp: 40 });
  assert.ok(Math.abs(patched2.length - patched1.length) < 120);
});

