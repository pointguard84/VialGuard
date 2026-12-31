import React, { useCallback, useEffect, useRef, useState } from 'react';
import {
  Crosshair,
  Monitor,
  Shuffle,
  Flame,
  Zap,
  HeartPulse,
  ShieldOff,
  ShieldCheck,
  Swords,
} from 'lucide-react';
import type {
  AppConfig,
  ParsedVitals,
  PreprocessMode,
  RoiRect,
  SceneBackground,
} from '../engine/types';
import { computeRegionDiffScore, preprocessForOcr } from '../engine/imagePipeline';

export interface HudLineItem {
  id: string;
  text: string;
  y: number;
  height: number;
}

interface VisionLabViewProps {
  config: AppConfig;
  onUpdateConfig: (updater: (prev: AppConfig) => AppConfig) => void;
  simLife: number;
  simMaxLife: number;
  simMana: number;
  simMaxMana: number;
  lineOrderVariant: number;
  combatActive: boolean;
  isRunning: boolean;
  isTargetFocused: boolean;
  liveVitals: ParsedVitals;
  lastDiffScore: number;
  ocrSkippedCount: number;
  lastTriggeredBanner: string | null;
  onDamageLife: () => void;
  onSpendMana: () => void;
  onRefillVitals: () => void;
  onToggleCombat: () => void;
  onShuffleLines: () => void;
  onToggleTargetFocus: () => void;
  onFrameInspected: (params: {
    diffScore: number;
    visibleLines: string[];
  }) => void;
}

const CANVAS_W = 640;
const CANVAS_H = 360;

const BACKGROUND_OPTIONS: Array<{ id: SceneBackground; label: string }> = [
  { id: 'dark-dungeon', label: 'Dungeon' },
  { id: 'bright-snow', label: 'Schnee (Hell)' },
  { id: 'lava-combat', label: 'Lava & Kampf' },
  { id: 'forest-dappled', label: 'Wald' },
  { id: 'noisy-ui', label: 'Unruhiges HUD' },
];

const PREPROCESS_OPTIONS: Array<{ id: PreprocessMode; label: string; desc: string }> = [
  {
    id: 'adaptive-contrast',
    label: 'Adaptiver Kontrast',
    desc: 'Lokaler Mittelwert-Filter für wechselnde helle und dunkle Hintergründe.',
  },
  {
    id: 'luma-isolation',
    label: 'Luminanz-Isolation',
    desc: 'Filtert bunte Zaubereffekte heraus und isoliert neutrale HUD-Schrift.',
  },
  {
    id: 'morphological-outline',
    label: 'Morphologische Kontur',
    desc: 'Top-Hat Hintergrund-Subtraktion für dünne oder umrandete Schriften.',
  },
  {
    id: 'high-contrast-binary',
    label: 'Binär (Hochkontrast)',
    desc: 'Minimaler Rechenaufwand bei gleichmäßigem UI-Hintergrund.',
  },
];

function buildDynamicHudLines(
  life: number,
  maxLife: number,
  mana: number,
  maxMana: number,
  variant: number
): HudLineItem[] {
  const hpInt = Math.round(life);
  const mpInt = Math.round(mana);
  const hpPct = Math.round((hpInt / maxLife) * 100);
  const mpPct = Math.round((mpInt / maxMana) * 100);

  const layouts: string[][] = [
    [`Life: ${hpInt} / ${maxLife}`, `Mana: ${mpInt} / ${maxMana}`, 'Ausdauer: 94%'],
    ['FPS: 144  Ping: 19ms', `Mana: ${mpInt} / ${maxMana}`, `Leben: ${hpInt} / ${maxLife}`],
    ['Level 54  Schild aktiv', `HP ${hpInt}/${maxLife}`, 'Buff: Hast (8s)', `MP ${mpInt}/${maxMana}`],
    [`MP: ${mpPct}%`, 'Zone: Frostgipfel', `HP: ${hpPct}%`],
  ];

  const chosen = layouts[variant % layouts.length];
  const baseY = variant % 2 === 0 ? 44 : 52;
  const rowGap = 24;

  return chosen.map((text, idx) => ({
    id: `row-${idx}`,
    text,
    y: baseY + idx * rowGap,
    height: 18,
  }));
}

function drawSimulatedScene(
  ctx: CanvasRenderingContext2D,
  bg: SceneBackground,
  tick: number,
  hudLines: HudLineItem[]
) {
  ctx.clearRect(0, 0, CANVAS_W, CANVAS_H);

  // 1. Render challenging varying background behind the HUD text
  if (bg === 'dark-dungeon') {
    const grad = ctx.createLinearGradient(0, 0, CANVAS_W, CANVAS_H);
    grad.addColorStop(0, '#12151E');
    grad.addColorStop(0.55, '#191D2B');
    grad.addColorStop(1, '#0C0E14');
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, CANVAS_W, CANVAS_H);

    // Subtle stone bricks & torch flicker
    ctx.strokeStyle = 'rgba(255,255,255,0.035)';
    ctx.lineWidth = 1;
    for (let y = 0; y < CANVAS_H; y += 36) {
      ctx.beginPath();
      ctx.moveTo(0, y);
      ctx.lineTo(CANVAS_W, y);
      ctx.stroke();
    }
    const flicker = 0.08 + Math.sin(tick * 0.25) * 0.025;
    const torch = ctx.createRadialGradient(480, 120, 10, 480, 120, 240);
    torch.addColorStop(0, `rgba(245, 158, 11, ${flicker * 2.2})`);
    torch.addColorStop(1, 'rgba(245, 158, 11, 0)');
    ctx.fillStyle = torch;
    ctx.fillRect(0, 0, CANVAS_W, CANVAS_H);
  } else if (bg === 'bright-snow') {
    const grad = ctx.createLinearGradient(0, 0, CANVAS_W, CANVAS_H);
    grad.addColorStop(0, '#E8EEF5');
    grad.addColorStop(0.6, '#D5E0EC');
    grad.addColorStop(1, '#BCCAD9');
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, CANVAS_W, CANVAS_H);

    // Drifting snow highlights
    ctx.fillStyle = 'rgba(255, 255, 255, 0.7)';
    for (let i = 0; i < 28; i++) {
      const sx = ((i * 53 + tick * 2.2) % (CANVAS_W + 20)) - 10;
      const sy = ((i * 31 + tick * 1.4) % (CANVAS_H + 20)) - 10;
      ctx.fillRect(sx, sy, 3, 3);
    }
  } else if (bg === 'lava-combat') {
    const grad = ctx.createLinearGradient(0, 0, CANVAS_W, CANVAS_H);
    grad.addColorStop(0, '#2B1010');
    grad.addColorStop(0.45, '#6B1F14');
    grad.addColorStop(1, '#1A0A0A');
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, CANVAS_W, CANVAS_H);

    // Glowing magma veins & spell sparks behind text
    for (let i = 0; i < 6; i++) {
      const cx = 80 + i * 105 + Math.sin(tick * 0.12 + i) * 18;
      const cy = 60 + (i % 3) * 90 + Math.cos(tick * 0.15 + i) * 12;
      const glow = ctx.createRadialGradient(cx, cy, 4, cx, cy, 70);
      glow.addColorStop(0, 'rgba(251, 146, 60, 0.55)');
      glow.addColorStop(1, 'rgba(239, 68, 68, 0)');
      ctx.fillStyle = glow;
      ctx.fillRect(cx - 70, cy - 70, 140, 140);
    }
  } else if (bg === 'forest-dappled') {
    const grad = ctx.createLinearGradient(0, 0, CANVAS_W, CANVAS_H);
    grad.addColorStop(0, '#13261C');
    grad.addColorStop(0.5, '#25422F');
    grad.addColorStop(1, '#0F1C15');
    ctx.fillStyle = grad;
    ctx.fillRect(0, 0, CANVAS_W, CANVAS_H);

    // Dappled sun patches passing behind HUD
    for (let i = 0; i < 10; i++) {
      const x = ((i * 89 + tick * 0.8) % (CANVAS_W + 60)) - 30;
      const y = (i * 47) % CANVAS_H;
      ctx.fillStyle = 'rgba(187, 247, 208, 0.14)';
      ctx.beginPath();
      ctx.arc(x, y, 28 + (i % 3) * 10, 0, Math.PI * 2);
      ctx.fill();
    }
  } else {
    // noisy-ui: alternating high-contrast stripes and minimap clutter
    ctx.fillStyle = '#181C24';
    ctx.fillRect(0, 0, CANVAS_W, CANVAS_H);
    for (let x = 0; x < CANVAS_W; x += 24) {
      ctx.fillStyle = (x / 24) % 2 === 0 ? 'rgba(255,255,255,0.06)' : 'rgba(59,130,246,0.06)';
      ctx.fillRect(x, 0, 12, CANVAS_H);
    }
    ctx.strokeStyle = 'rgba(255,255,255,0.09)';
    ctx.strokeRect(20, 20, 250, 120);
  }

  // 2. Subtle mock world elements on right side so viewport looks like a real game frame
  ctx.fillStyle = bg === 'bright-snow' ? 'rgba(15, 23, 42, 0.12)' : 'rgba(255, 255, 255, 0.05)';
  ctx.fillRect(CANVAS_W - 134, 18, 116, 86);
  ctx.strokeStyle = bg === 'bright-snow' ? 'rgba(15, 23, 42, 0.25)' : 'rgba(255, 255, 255, 0.12)';
  ctx.strokeRect(CANVAS_W - 134, 18, 116, 86);
  ctx.font = '11px "JetBrains Mono", monospace';
  ctx.fillStyle = bg === 'bright-snow' ? '#1E293B' : '#94A0B4';
  ctx.fillText('Minimap', CANVAS_W - 122, 36);

  // Action bar mockup at bottom center
  const barX = (CANVAS_W - 220) / 2;
  const barY = CANVAS_H - 46;
  ctx.fillStyle = 'rgba(11, 13, 17, 0.72)';
  ctx.fillRect(barX, barY, 220, 32);
  ctx.strokeStyle = 'rgba(255,255,255,0.16)';
  ctx.strokeRect(barX, barY, 220, 32);
  for (let slot = 0; slot < 6; slot++) {
    ctx.strokeRect(barX + 6 + slot * 35, barY + 4, 28, 24);
    ctx.fillStyle = '#CBD5E1';
    ctx.font = '10px "JetBrains Mono", monospace';
    ctx.fillText(String(slot + 1), barX + 10 + slot * 35, barY + 15);
  }

  // 3. Render HUD text lines (varying order/format) on top of the active background
  ctx.font = '600 15px "JetBrains Mono", monospace';
  ctx.textBaseline = 'top';

  for (const item of hudLines) {
    if (bg === 'bright-snow') {
      // Dark high-contrast HUD font on bright snow background
      ctx.fillStyle = '#0F172A';
      ctx.fillText(item.text, 34, item.y);
    } else {
      // Crisp white HUD text with subtle dark shadow on dark/lava/forest backgrounds
      ctx.fillStyle = 'rgba(0, 0, 0, 0.75)';
      ctx.fillText(item.text, 35, item.y + 1);
      ctx.fillStyle = '#F8FAFC';
      ctx.fillText(item.text, 34, item.y);
    }
  }
}

export const VisionLabView: React.FC<VisionLabViewProps> = ({
  config,
  onUpdateConfig,
  simLife,
  simMaxLife,
  simMana,
  simMaxMana,
  lineOrderVariant,
  combatActive,
  isRunning,
  isTargetFocused,
  liveVitals,
  lastDiffScore,
  ocrSkippedCount,
  lastTriggeredBanner,
  onDamageLife,
  onSpendMana,
  onRefillVitals,
  onToggleCombat,
  onShuffleLines,
  onToggleTargetFocus,
  onFrameInspected,
}) => {
  const [sourceMode, setSourceMode] = useState<'simulator' | 'screen'>('simulator');
  const [sceneBg, setSceneBg] = useState<SceneBackground>('dark-dungeon');
  const [screenError, setScreenError] = useState<string | null>(null);
  const [isDraggingRoi, setIsDraggingRoi] = useState(false);

  const mainCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const ocrCanvasRef = useRef<HTMLCanvasElement | null>(null);
  const videoRef = useRef<HTMLVideoElement | null>(null);
  const streamRef = useRef<MediaStream | null>(null);
  const prevRoiPixelsRef = useRef<Uint8ClampedArray | null>(null);
  const dragStartRef = useRef<{ x: number; y: number } | null>(null);
  const tickRef = useRef(0);

  // Store latest dynamic values in refs so the canvas render loop never tears down
  const stateRef = useRef({
    config,
    simLife,
    simMaxLife,
    simMana,
    simMaxMana,
    lineOrderVariant,
    sceneBg,
    sourceMode,
    onFrameInspected,
  });
  stateRef.current = {
    config,
    simLife,
    simMaxLife,
    simMana,
    simMaxMana,
    lineOrderVariant,
    sceneBg,
    sourceMode,
    onFrameInspected,
  };

  const stopScreenCapture = useCallback(() => {
    if (streamRef.current) {
      streamRef.current.getTracks().forEach((t) => t.stop());
      streamRef.current = null;
    }
    if (videoRef.current) {
      videoRef.current.srcObject = null;
    }
  }, []);

  const startScreenCapture = async () => {
    setScreenError(null);
    if (!navigator.mediaDevices || !navigator.mediaDevices.getDisplayMedia) {
      setScreenError('Bildschirmfreigabe wird in diesem Browser nicht unterstützt. Nutze den Simulator oder die Desktop-App.');
      setSourceMode('simulator');
      return;
    }
    try {
      const stream = await navigator.mediaDevices.getDisplayMedia({
        video: { frameRate: 30 },
        audio: false,
      });
      streamRef.current = stream;
      if (videoRef.current) {
        videoRef.current.srcObject = stream;
        await videoRef.current.play();
      }
      stream.getVideoTracks()[0]?.addEventListener('ended', () => {
        setSourceMode('simulator');
      });
      setSourceMode('screen');
    } catch {
      setScreenError('Fensterfreigabe abgebrochen. Der Spiel-Simulator bleibt aktiv.');
      setSourceMode('simulator');
    }
  };

  useEffect(() => {
    return () => stopScreenCapture();
  }, [stopScreenCapture]);

  // Lightweight 15 FPS capture & real pixel preprocessing loop
  useEffect(() => {
    const timer = window.setInterval(() => {
      const canvas = mainCanvasRef.current;
      const ocrCanvas = ocrCanvasRef.current;
      if (!canvas) return;
      const ctx = canvas.getContext('2d', { willReadFrequently: true });
      if (!ctx) return;

      const cur = stateRef.current;
      tickRef.current += 1;

      const hudLines = buildDynamicHudLines(
        cur.simLife,
        cur.simMaxLife,
        cur.simMana,
        cur.simMaxMana,
        cur.lineOrderVariant
      );

      if (cur.sourceMode === 'screen' && videoRef.current && videoRef.current.readyState >= 2) {
        ctx.drawImage(videoRef.current, 0, 0, CANVAS_W, CANVAS_H);
      } else {
        drawSimulatedScene(ctx, cur.sceneBg, tickRef.current, hudLines);
      }

      // Extract ROI pixel patch before drawing overlay markers
      const roi = cur.config.roi;
      const rx = Math.max(0, Math.min(CANVAS_W - 16, Math.round(roi.x)));
      const ry = Math.max(0, Math.min(CANVAS_H - 16, Math.round(roi.y)));
      const rw = Math.max(16, Math.min(CANVAS_W - rx, Math.round(roi.width)));
      const rh = Math.max(16, Math.min(CANVAS_H - ry, Math.round(roi.height)));

      const roiImage = ctx.getImageData(rx, ry, rw, rh);
      const diffScore = computeRegionDiffScore(prevRoiPixelsRef.current, roiImage.data);
      prevRoiPixelsRef.current = new Uint8ClampedArray(roiImage.data);

      // Run real adaptive contrast preprocessing on the ROI patch and render into Inspector canvas
      if (ocrCanvas) {
        if (ocrCanvas.width !== rw || ocrCanvas.height !== rh) {
          ocrCanvas.width = rw;
          ocrCanvas.height = rh;
        }
        const ocrCtx = ocrCanvas.getContext('2d');
        if (ocrCtx) {
          const processed = preprocessForOcr(
            roiImage.data,
            rw,
            rh,
            cur.config.recognition.preprocessMode
          );
          const outImg = new ImageData(processed, rw, rh);
          ocrCtx.putImageData(outImg, 0, 0);
        }
      }

      // Determine which simulated HUD lines fall meaningfully inside the user's defined ROI box
      const visibleLines: string[] = [];
      if (cur.sourceMode === 'simulator') {
        for (const line of hudLines) {
          const lineCenterY = line.y + line.height / 2;
          const overlapsX = rx <= 145 && rx + rw >= 75;
          const overlapsY = lineCenterY >= ry && lineCenterY <= ry + rh;
          if (overlapsX && overlapsY) {
            visibleLines.push(line.text);
          }
        }
      }

      // Draw crisp interactive ROI frame overlay on main viewport
      ctx.save();
      ctx.strokeStyle = '#3B82F6';
      ctx.lineWidth = 2;
      ctx.strokeRect(rx + 0.5, ry + 0.5, rw - 1, rh - 1);

      // Subtle dark mask outside ROI so reading window stands out cleanly
      ctx.fillStyle = 'rgba(59, 130, 246, 0.08)';
      ctx.fillRect(rx, ry, rw, rh);

      // Corner ticks
      const c = 8;
      ctx.strokeStyle = '#F8FAFC';
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.moveTo(rx, ry + c);
      ctx.lineTo(rx, ry);
      ctx.lineTo(rx + c, ry);
      ctx.moveTo(rx + rw - c, ry);
      ctx.lineTo(rx + rw, ry);
      ctx.lineTo(rx + rw, ry + c);
      ctx.moveTo(rx, ry + rh - c);
      ctx.lineTo(rx, ry + rh);
      ctx.lineTo(rx + c, ry + rh);
      ctx.moveTo(rx + rw - c, ry + rh);
      ctx.lineTo(rx + rw, ry + rh);
      ctx.lineTo(rx + rw, ry + rh - c);
      ctx.stroke();

      // Label above or below ROI
      const labelY = ry > 22 ? ry - 18 : ry + rh + 4;
      ctx.fillStyle = 'rgba(11, 13, 17, 0.86)';
      ctx.fillRect(rx, labelY, 152, 16);
      ctx.fillStyle = '#E2E8F0';
      ctx.font = '11px "JetBrains Mono", monospace';
      ctx.textBaseline = 'top';
      ctx.fillText(`ROI ${rx},${ry} · ${rw}×${rh}`, rx + 5, labelY + 2);
      ctx.restore();

      cur.onFrameInspected({ diffScore, visibleLines });
    }, 68);

    return () => window.clearInterval(timer);
  }, []);

  // Mouse drag handlers to draw custom ROI directly on the canvas
  const getCanvasCoords = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const scaleX = CANVAS_W / rect.width;
    const scaleY = CANVAS_H / rect.height;
    return {
      x: Math.max(0, Math.min(CANVAS_W, Math.round((e.clientX - rect.left) * scaleX))),
      y: Math.max(0, Math.min(CANVAS_H, Math.round((e.clientY - rect.top) * scaleY))),
    };
  };

  const handlePointerDown = (e: React.PointerEvent<HTMLCanvasElement>) => {
    const pt = getCanvasCoords(e);
    dragStartRef.current = pt;
    setIsDraggingRoi(true);
    e.currentTarget.setPointerCapture(e.pointerId);
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!isDraggingRoi || !dragStartRef.current) return;
    const pt = getCanvasCoords(e);
    const start = dragStartRef.current;
    const nextRoi: RoiRect = {
      x: Math.min(start.x, pt.x),
      y: Math.min(start.y, pt.y),
      width: Math.max(32, Math.abs(pt.x - start.x)),
      height: Math.max(24, Math.abs(pt.y - start.y)),
    };
    onUpdateConfig((prev) => ({ ...prev, roi: nextRoi }));
  };

  const handlePointerUp = (e: React.PointerEvent<HTMLCanvasElement>) => {
    if (!isDraggingRoi) return;
    setIsDraggingRoi(false);
    dragStartRef.current = null;
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }
  };

  const setRoiField = (field: keyof RoiRect, val: number) => {
    if (!Number.isFinite(val)) return;
    onUpdateConfig((prev) => ({
      ...prev,
      roi: {
        ...prev.roi,
        [field]: Math.max(field === 'width' || field === 'height' ? 24 : 0, Math.round(val)),
      },
    }));
  };

  const lifePct = liveVitals.life?.percent ?? 0;
  const manaPct = liveVitals.mana?.percent ?? 0;
  const lifeThresholdPct =
    config.lifeRule.thresholdMode === 'percent'
      ? config.lifeRule.thresholdValue
      : Math.min(100, (config.lifeRule.thresholdValue / simMaxLife) * 100);
  const manaThresholdPct =
    config.manaRule.thresholdMode === 'percent'
      ? config.manaRule.thresholdValue
      : Math.min(100, (config.manaRule.thresholdValue / simMaxMana) * 100);

  return (
    <div className="mx-auto max-w-[1140px] space-y-5">
      {/* Hidden video element for optional real screen capture */}
      <video ref={videoRef} className="hidden" muted playsInline />

      {/* Top Toolbar: Source, Background stress-test, Line Shuffle, Focus Toggle */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-white/[0.08] bg-[#12151C] px-4 py-3">
        <div className="flex flex-wrap items-center gap-3">
          {/* Capture Source Switch */}
          <div className="inline-flex rounded-lg border border-white/[0.06] bg-[#0B0D11] p-0.5">
            <button
              type="button"
              onClick={() => {
                stopScreenCapture();
                setSourceMode('simulator');
              }}
              className={`rounded-md px-3 py-1.5 text-[12.5px] font-medium transition-colors whitespace-nowrap ${
                sourceMode === 'simulator'
                  ? 'bg-white/[0.1] text-[#F1F4F8]'
                  : 'text-[#94A0B4] hover:text-[#E2E8F0]'
              }`}
            >
              Spiel-Simulator
            </button>
            <button
              type="button"
              onClick={startScreenCapture}
              className={`inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-[12.5px] font-medium transition-colors whitespace-nowrap ${
                sourceMode === 'screen'
                  ? 'bg-white/[0.1] text-[#F1F4F8]'
                  : 'text-[#94A0B4] hover:text-[#E2E8F0]'
              }`}
            >
              <Monitor className="h-3.5 w-3.5" />
              <span>Echter Bildschirm</span>
            </button>
          </div>

          {/* Background stress-test buttons */}
          {sourceMode === 'simulator' && (
            <div className="flex flex-wrap items-center gap-1">
              {BACKGROUND_OPTIONS.map((bg) => (
                <button
                  key={bg.id}
                  type="button"
                  onClick={() => setSceneBg(bg.id)}
                  className={`rounded-md px-2.5 py-1.5 text-[12px] font-medium transition-colors whitespace-nowrap ${
                    sceneBg === bg.id
                      ? 'bg-[#2563EB]/20 text-[#93C5FD]'
                      : 'text-[#94A0B4] hover:bg-white/[0.05] hover:text-[#E2E8F0]'
                  }`}
                >
                  {bg.label}
                </button>
              ))}
            </div>
          )}
        </div>

        {/* Right Quick Controls */}
        <div className="flex flex-wrap items-center gap-2">
          {sourceMode === 'simulator' && (
            <button
              type="button"
              onClick={onShuffleLines}
              className="inline-flex items-center gap-1.5 rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3 py-1.5 text-[12.5px] font-medium text-[#E2E8F0] transition-colors hover:border-white/[0.2] whitespace-nowrap"
            >
              <Shuffle className="h-3.5 w-3.5 text-[#94A0B4]" />
              <span>Zeilen variieren</span>
            </button>
          )}
          <button
            type="button"
            onClick={onToggleTargetFocus}
            className={`inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-[12.5px] font-medium transition-colors whitespace-nowrap ${
              isTargetFocused
                ? 'border-white/[0.1] bg-[#0B0D11] text-[#E2E8F0] hover:border-white/[0.2]'
                : 'border-[#F59E0B]/40 bg-[#F59E0B]/10 text-[#FBBF24]'
            }`}
          >
            {isTargetFocused ? (
              <>
                <ShieldCheck className="h-3.5 w-3.5 text-[#10B981]" />
                <span>Fokus: {config.targetProcess || 'Spiel'}</span>
              </>
            ) : (
              <>
                <ShieldOff className="h-3.5 w-3.5 text-[#F59E0B]" />
                <span>Fokus: Browser (Pausiert)</span>
              </>
            )}
          </button>
        </div>
      </div>

      {screenError && (
        <div
          role="alert"
          className="rounded-lg border border-[#F59E0B]/30 bg-[#F59E0B]/10 px-4 py-2.5 text-[13px] text-[#FCD34D]"
        >
          {screenError}
        </div>
      )}

      {/* Main 2-Column Interactive ROI Workbench */}
      <div className="grid grid-cols-1 items-stretch gap-6 lg:grid-cols-12">
        {/* Left: Interactive Game Viewport & ROI Drag Selection */}
        <section
          aria-labelledby="roi-canvas-heading"
          className="flex flex-col justify-between rounded-xl border border-white/[0.08] bg-[#12151C] p-5 lg:col-span-7"
        >
          <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Crosshair className="h-4 w-4 text-[#94A0B4]" />
                <h2 id="roi-canvas-heading" className="font-display text-[15px] font-semibold text-[#F1F4F8]">
                  Lesefenster (ROI) mit Maus aufziehen
                </h2>
              </div>
              <button
                type="button"
                onClick={() =>
                  onUpdateConfig((prev) => ({
                    ...prev,
                    roi: { x: 24, y: 22, width: 248, height: 112 },
                  }))
                }
                className="text-[12px] text-[#94A0B4] transition-colors hover:text-[#F1F4F8]"
              >
                Auf HUD ausrichten
              </button>
            </div>

            {/* Interactive Canvas Surface */}
            <div className="relative overflow-hidden rounded-lg border border-white/[0.1] bg-[#0B0D11]">
              <canvas
                ref={mainCanvasRef}
                width={CANVAS_W}
                height={CANVAS_H}
                data-testid="roi-viewport-canvas"
                onPointerDown={handlePointerDown}
                onPointerMove={handlePointerMove}
                onPointerUp={handlePointerUp}
                className="block aspect-video w-full cursor-crosshair select-none touch-none"
              />
              {isRunning && config.pauseOnFocusLoss && !isTargetFocused && (
                <div className="pointer-events-none absolute inset-x-0 bottom-0 bg-[#0B0D11]/85 px-3.5 py-2 text-[12px] font-medium text-[#FBBF24]">
                  Automatisch pausiert — Ziel-App ({config.targetProcess}) ist nicht im Vordergrund.
                </div>
              )}
              {lastTriggeredBanner && isTargetFocused && (
                <div className="pointer-events-none absolute inset-x-0 bottom-0 bg-[#0B0D11]/88 px-3.5 py-2 font-mono text-[12px] text-[#34D399]">
                  {lastTriggeredBanner}
                </div>
              )}
            </div>
            <p className="text-[12px] text-[#94A0B4]">
              Ziehe mit gedrückter Maustaste ein Rechteck über deine Lebens- und Mana-Zeilen. Die Koordinaten werden direkt in die Desktop-App übernommen.
            </p>
          </div>

          {/* Interactive Combat & Vitals Simulation Controls */}
          <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-white/[0.06] pt-4">
            <div className="flex flex-wrap items-center gap-2">
              <button
                type="button"
                onClick={onDamageLife}
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#E5484D]/30 bg-[#E5484D]/10 px-2.5 py-1.5 text-[12px] font-medium text-[#FCA5A5] transition-colors hover:bg-[#E5484D]/20 whitespace-nowrap"
              >
                <Flame className="h-3.5 w-3.5" />
                <span>Schaden (-180)</span>
              </button>
              <button
                type="button"
                onClick={onSpendMana}
                className="inline-flex items-center gap-1.5 rounded-lg border border-[#3B82F6]/30 bg-[#3B82F6]/10 px-2.5 py-1.5 text-[12px] font-medium text-[#93C5FD] transition-colors hover:bg-[#3B82F6]/20 whitespace-nowrap"
              >
                <Zap className="h-3.5 w-3.5" />
                <span>Zauber (-160)</span>
              </button>
              <button
                type="button"
                onClick={onRefillVitals}
                className="inline-flex items-center gap-1.5 rounded-lg border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5 text-[12px] font-medium text-[#CBD5E1] transition-colors hover:border-white/[0.2] whitespace-nowrap"
              >
                <HeartPulse className="h-3.5 w-3.5" />
                <span>Auffüllen</span>
              </button>
            </div>

            <button
              type="button"
              onClick={onToggleCombat}
              className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-[12px] font-medium transition-colors whitespace-nowrap ${
                combatActive
                  ? 'border-[#F59E0B]/40 bg-[#F59E0B]/15 text-[#FCD34D]'
                  : 'border-white/[0.1] bg-[#0B0D11] text-[#CBD5E1] hover:border-white/[0.2]'
              }`}
            >
              <Swords className="h-3.5 w-3.5" />
              <span>{combatActive ? 'Kampf stoppen' : 'Auto-Kampf'}</span>
            </button>
          </div>
        </section>

        {/* Right: Adaptive OCR Filter Output + Live Vitals Extraction */}
        <section
          aria-labelledby="ocr-inspector-heading"
          className="flex flex-col justify-between space-y-5 rounded-xl border border-white/[0.08] bg-[#12151C] p-5 lg:col-span-5"
        >
          <div className="space-y-4">
            <div className="flex items-center justify-between">
              <h2 id="ocr-inspector-heading" className="font-display text-[15px] font-semibold text-[#F1F4F8]">
                Adaptive Texterkennung (Live)
              </h2>
              <span className="font-mono text-[11.5px] text-[#94A0B4] tabular-nums">
                Diff {lastDiffScore.toFixed(1)} · Skip {ocrSkippedCount}
              </span>
            </div>

            {/* Live Preprocessed OCR Canvas */}
            <div className="space-y-2">
              <div className="flex items-center justify-between text-[12px] text-[#94A0B4]">
                <span>Bereinigter Ausschnitt (Hintergrund entfernt)</span>
                <span className="font-mono tabular-nums">
                  {config.roi.width}×{config.roi.height}px
                </span>
              </div>
              <div className="flex h-[108px] items-center justify-center overflow-hidden rounded-lg border border-white/[0.1] bg-[#F8FAFC] p-1">
                <canvas
                  ref={ocrCanvasRef}
                  data-testid="ocr-preview-canvas"
                  className="max-h-full max-w-full object-contain"
                />
              </div>
            </div>

            {/* Filter strategy selector */}
            <div className="space-y-1.5">
              <label htmlFor="preprocess-mode-select" className="block text-[12px] font-medium text-[#CBD5E1]">
                Hintergrund-Filter (OpenCV Pipeline)
              </label>
              <select
                id="preprocess-mode-select"
                value={config.recognition.preprocessMode}
                onChange={(e) =>
                  onUpdateConfig((prev) => ({
                    ...prev,
                    recognition: {
                      ...prev.recognition,
                      preprocessMode: e.target.value as PreprocessMode,
                    },
                  }))
                }
                className="w-full rounded-lg border border-white/[0.1] bg-[#0B0D11] px-3 py-2 text-[13px] text-[#F1F4F8] focus:border-[#3B82F6]"
              >
                {PREPROCESS_OPTIONS.map((opt) => (
                  <option key={opt.id} value={opt.id}>
                    {opt.label}
                  </option>
                ))}
              </select>
              <p className="text-[11.5px] text-[#94A0B4]">
                {PREPROCESS_OPTIONS.find((o) => o.id === config.recognition.preprocessMode)?.desc}
              </p>
            </div>

            {/* Live Parsed Vitals with Threshold Marker */}
            <div className="space-y-3 border-t border-white/[0.06] pt-4">
              {/* Life reading */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-[12.5px]">
                  <span className="font-medium text-[#E2E8F0]">
                    Leben{' '}
                    <span className="font-normal text-[#94A0B4]">
                      {liveVitals.life ? `· Zeile ${liveVitals.life.lineIndex + 1}` : '· nicht im ROI'}
                    </span>
                  </span>
                  <span className="font-mono text-[#F1F4F8] tabular-nums">
                    {liveVitals.life
                      ? `${Math.round(liveVitals.life.current)}${
                          liveVitals.life.max ? ` / ${Math.round(liveVitals.life.max)}` : ''
                        } (${liveVitals.life.percent ?? 0}%)`
                      : 'Keine Zeile erkannt'}
                  </span>
                </div>
                <div className="relative h-2 w-full overflow-hidden rounded-full bg-white/[0.08]">
                  <div
                    className="h-full rounded-full bg-[#E5484D] transition-all duration-150"
                    style={{ width: `${Math.min(100, Math.max(0, lifePct))}%` }}
                  />
                  <div
                    className="absolute inset-y-0 w-0.5 bg-white"
                    style={{ left: `${Math.min(99, Math.max(1, lifeThresholdPct))}%` }}
                    title={`Heiltrank-Schwellwert: ${config.lifeRule.thresholdValue}`}
                  />
                </div>
              </div>

              {/* Mana reading */}
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-[12.5px]">
                  <span className="font-medium text-[#E2E8F0]">
                    Mana{' '}
                    <span className="font-normal text-[#94A0B4]">
                      {liveVitals.mana ? `· Zeile ${liveVitals.mana.lineIndex + 1}` : '· nicht im ROI'}
                    </span>
                  </span>
                  <span className="font-mono text-[#F1F4F8] tabular-nums">
                    {liveVitals.mana
                      ? `${Math.round(liveVitals.mana.current)}${
                          liveVitals.mana.max ? ` / ${Math.round(liveVitals.mana.max)}` : ''
                        } (${liveVitals.mana.percent ?? 0}%)`
                      : 'Keine Zeile erkannt'}
                  </span>
                </div>
                <div className="relative h-2 w-full overflow-hidden rounded-full bg-white/[0.08]">
                  <div
                    className="h-full rounded-full bg-[#3B82F6] transition-all duration-150"
                    style={{ width: `${Math.min(100, Math.max(0, manaPct))}%` }}
                  />
                  <div
                    className="absolute inset-y-0 w-0.5 bg-white"
                    style={{ left: `${Math.min(99, Math.max(1, manaThresholdPct))}%` }}
                    title={`Manatrank-Schwellwert: ${config.manaRule.thresholdValue}`}
                  />
                </div>
              </div>
            </div>
          </div>

          {/* Fine ROI Coordinates & Keyword Matching */}
          <div className="space-y-3 border-t border-white/[0.06] pt-4">
            <div className="grid grid-cols-4 gap-2">
              {(['x', 'y', 'width', 'height'] as const).map((field) => {
                const labels: Record<keyof RoiRect, string> = {
                  x: 'X',
                  y: 'Y',
                  width: 'Breite',
                  height: 'Höhe',
                };
                return (
                  <label key={field} className="space-y-1">
                    <span className="block text-[11px] text-[#94A0B4]">{labels[field]}</span>
                    <input
                      type="number"
                      value={config.roi[field]}
                      onChange={(e) => setRoiField(field, Number(e.target.value))}
                      className="w-full rounded-md border border-white/[0.1] bg-[#0B0D11] px-2 py-1.5 font-mono text-[12px] text-[#F1F4F8] tabular-nums focus:border-[#3B82F6]"
                    />
                  </label>
                );
              })}
            </div>

            <div className="space-y-2">
              <label className="flex items-center gap-2.5">
                <span className="w-24 shrink-0 text-[11.5px] text-[#94A0B4]">Zeilen Leben</span>
                <input
                  type="text"
                  value={config.recognition.lifeKeywords.join(', ')}
                  onChange={(e) =>
                    onUpdateConfig((prev) => ({
                      ...prev,
                      recognition: {
                        ...prev.recognition,
                        lifeKeywords: e.target.value
                          .split(',')
                          .map((s) => s.trim())
                          .filter(Boolean),
                      },
                    }))
                  }
                  className="w-full rounded-md border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5 font-mono text-[11.5px] text-[#E2E8F0] focus:border-[#3B82F6]"
                />
              </label>
              <label className="flex items-center gap-2.5">
                <span className="w-24 shrink-0 text-[11.5px] text-[#94A0B4]">Zeilen Mana</span>
                <input
                  type="text"
                  value={config.recognition.manaKeywords.join(', ')}
                  onChange={(e) =>
                    onUpdateConfig((prev) => ({
                      ...prev,
                      recognition: {
                        ...prev.recognition,
                        manaKeywords: e.target.value
                          .split(',')
                          .map((s) => s.trim())
                          .filter(Boolean),
                      },
                    }))
                  }
                  className="w-full rounded-md border border-white/[0.1] bg-[#0B0D11] px-2.5 py-1.5 font-mono text-[11.5px] text-[#E2E8F0] focus:border-[#3B82F6]"
                />
              </label>
            </div>
          </div>
        </section>
      </div>
    </div>
  );
};
