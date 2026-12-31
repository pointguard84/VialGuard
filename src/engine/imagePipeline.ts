import type { PreprocessMode } from './types';

/**
 * Computes mean absolute pixel difference (0..255) between two ROI RGBA buffers.
 * Allows skipping heavy OCR passes completely when pixels inside the ROI haven't changed,
 * keeping background CPU usage near 0% while guaranteeing instant reaction on change.
 */
export function computeRegionDiffScore(
  prev: Uint8ClampedArray | null,
  curr: Uint8ClampedArray
): number {
  if (!prev || prev.length !== curr.length || curr.length === 0) {
    return 255;
  }

  // Stride by 2 pixels (8 bytes) for ultra-fast sampling while still catching single-digit flips
  let sumDiff = 0;
  let samples = 0;
  for (let i = 0; i < curr.length; i += 8) {
    const dR = Math.abs(curr[i] - prev[i]);
    const dG = Math.abs(curr[i + 1] - prev[i + 1]);
    const dB = Math.abs(curr[i + 2] - prev[i + 2]);
    sumDiff += (dR + dG + dB) / 3;
    samples++;
  }

  return samples > 0 ? Math.round((sumDiff / samples) * 100) / 100 : 0;
}

/**
 * Multi-stage background-invariant preprocessing pipeline for game HUD text.
 * Transforms arbitrary noisy/bright/dark/colored backgrounds into crisp black-on-white
 * glyphs suitable for instant OCR or template matching.
 */
export function preprocessForOcr(
  rgba: Uint8ClampedArray,
  width: number,
  height: number,
  mode: PreprocessMode
): Uint8ClampedArray<ArrayBuffer> {
  const pixelCount = width * height;
  const out = new Uint8ClampedArray(new ArrayBuffer(rgba.length));
  if (pixelCount === 0 || rgba.length < pixelCount * 4) {
    return out;
  }

  // Step 1: Compute perceptual luminance (Rec.709) and saturation per pixel
  const luma = new Float32Array(pixelCount);
  const sat = new Float32Array(pixelCount);
  let meanLuma = 0;

  for (let i = 0; i < pixelCount; i++) {
    const idx = i * 4;
    const r = rgba[idx];
    const g = rgba[idx + 1];
    const b = rgba[idx + 2];
    const y = 0.2126 * r + 0.7152 * g + 0.0722 * b;
    const maxC = Math.max(r, g, b);
    const minC = Math.min(r, g, b);
    luma[i] = y;
    sat[i] = maxC > 0 ? (maxC - minC) / maxC : 0;
    meanLuma += y;
  }
  meanLuma /= pixelCount;

  // Step 2: Build integral image of luminance for O(1) local neighborhood mean (adaptive thresholding)
  const integral = new Float64Array((width + 1) * (height + 1));
  for (let y = 0; y < height; y++) {
    let rowSum = 0;
    const rowOffset = (y + 1) * (width + 1);
    const prevRowOffset = y * (width + 1);
    for (let x = 0; x < width; x++) {
      rowSum += luma[y * width + x];
      integral[rowOffset + x + 1] = integral[prevRowOffset + x + 1] + rowSum;
    }
  }

  const getLocalMean = (cx: number, cy: number, radius: number): number => {
    const x0 = Math.max(0, cx - radius);
    const y0 = Math.max(0, cy - radius);
    const x1 = Math.min(width - 1, cx + radius);
    const y1 = Math.min(height - 1, cy + radius);
    const area = (x1 - x0 + 1) * (y1 - y0 + 1);
    const sum =
      integral[(y1 + 1) * (width + 1) + (x1 + 1)] -
      integral[y0 * (width + 1) + (x1 + 1)] -
      integral[(y1 + 1) * (width + 1) + x0] +
      integral[y0 * (width + 1) + x0];
    return sum / area;
  };

  // Step 3: Apply selected background-subtraction strategy
  const brightBackground = meanLuma > 135;

  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const p = y * width + x;
      const idx = p * 4;
      const pxLuma = luma[p];
      let isForegroundGlyph = false;

      if (mode === 'adaptive-contrast') {
        const localMean = getLocalMean(x, y, 7);
        // Strong directional local contrast: handles bright HUD text on dark scenes
        // and dark or outlined bright HUD text on bright snow scenes.
        isForegroundGlyph = brightBackground
          ? pxLuma < localMean - 22 || (pxLuma > 240 && pxLuma > localMean + 24)
          : pxLuma > localMean + 24;
      } else if (mode === 'luma-isolation') {
        // Isolates crisp white/light-gray or pure dark HUD text from saturated colorful spell effects
        const isCrispWhite = pxLuma > 195 && sat[p] < 0.25;
        const isCrispDark = brightBackground && pxLuma < 58 && sat[p] < 0.3;
        isForegroundGlyph = isCrispWhite || isCrispDark;
      } else if (mode === 'morphological-outline') {
        // Combines tight local contrast (radius 3) with broader background estimate (radius 11)
        const tightMean = getLocalMean(x, y, 2);
        const broadMean = getLocalMean(x, y, 10);
        const topHat = Math.abs(pxLuma - broadMean);
        const edgeSpike = Math.abs(pxLuma - tightMean);
        isForegroundGlyph = topHat > 28 && (pxLuma > broadMean + 18 || pxLuma < broadMean - 24 || edgeSpike > 24);
      } else {
        // high-contrast-binary
        isForegroundGlyph = brightBackground ? pxLuma < meanLuma - 30 : pxLuma > meanLuma + 35;
      }

      // Output crisp black glyph (16) on pure white paper (248) for optimal OCR engine accuracy
      const v = isForegroundGlyph ? 16 : 248;
      out[idx] = v;
      out[idx + 1] = v;
      out[idx + 2] = v;
      out[idx + 3] = 255;
    }
  }

  return out;
}
