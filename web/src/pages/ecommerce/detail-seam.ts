// Seamless vertical join between two adjacent detail-page screens.
// Supports three seam regimes without ever extruding foreground columns:
// 1. Clean background <-> Clean background: 100% midpoint S-curve convergence
//    across both sides while protecting nearby text/foreground via color distance.
// 2. Full-bleed photo <-> Clean background: softly feathers ONLY the photo edge
//    into the clean backdrop color (100% convergence at the cut, zero streaks on
//    the clean backdrop side).
// 3. Full-bleed photo <-> Full-bleed photo: gentle horizontally-blurred mist
//    dissolve toward a smooth shared tone so no harsh guillotine line remains.
export function matchDetailEdge(data: Uint8ClampedArray, width: number, half: number) {
    if (width < 4 || half < 2) return;
    const stride = width * 4;
    const vInset1 = Math.min(half - 1, Math.max(1, Math.round(width / 240)));
    const vInset2 = Math.min(half - 1, Math.max(2, Math.round(width / 80)));
    const hInset = Math.min(width - 1, Math.max(2, Math.round(width / 160)));
    const smoothR = Math.min(Math.floor(width / 6), Math.max(6, Math.round(width / 45)));

    const chanDiff = (i1: number, i2: number) =>
        Math.max(Math.abs(data[i1] - data[i2]), Math.abs(data[i1 + 1] - data[i2 + 1]), Math.abs(data[i1 + 2] - data[i2 + 2]));

    const analyzeSide = (edgeY: number, dir: -1 | 1) => {
        const smooth = new Uint8Array(width);
        let smoothCount = 0;
        let opaqueCount = 0;
        for (let x = 0; x < width; x++) {
            const idx = edgeY * stride + x * 4;
            if (data[idx + 3] !== 255) continue;
            opaqueCount++;
            const vGrad = Math.max(
                chanDiff(idx, (edgeY + dir * vInset1) * stride + x * 4),
                chanDiff(idx, (edgeY + dir * vInset2) * stride + x * 4),
            );
            const xl = Math.max(0, x - hInset);
            const xr = Math.min(width - 1, x + hInset);
            const hGrad = Math.max(
                chanDiff(idx, edgeY * stride + xl * 4),
                chanDiff(idx, edgeY * stride + xr * 4),
            );
            if (Math.max(vGrad, hGrad * 1.35) < 22) {
                smooth[x] = 1;
                smoothCount++;
            }
        }
        // Measure global horizontal coherence across 32 bins to distinguish a
        // smooth studio backdrop/gradient from a soft-focus full-bleed photo
        // (e.g., clothing/bags/skin crossing the bottom border).
        const bins = Math.min(32, Math.max(4, Math.floor(width / 8)));
        const binR = new Float32Array(bins);
        const binG = new Float32Array(bins);
        const binB = new Float32Array(bins);
        const binHas = new Uint8Array(bins);
        for (let b = 0; b < bins; b++) {
            const x0 = Math.floor((b * width) / bins);
            const x1 = Math.max(x0 + 1, Math.floor(((b + 1) * width) / bins));
            let r = 0, g = 0, bl = 0, c = 0;
            for (let x = x0; x < x1; x++) {
                const idx = edgeY * stride + x * 4;
                if (data[idx + 3] !== 255) continue;
                r += data[idx];
                g += data[idx + 1];
                bl += data[idx + 2];
                c++;
            }
            if (c > 0) {
                binR[b] = r / c;
                binG[b] = g / c;
                binB[b] = bl / c;
                binHas[b] = 1;
            }
        }
        let first = -1, last = -1, prev = -1;
        let tv = 0;
        let maxJump = 0;
        for (let b = 0; b < bins; b++) {
            if (!binHas[b]) continue;
            if (first < 0) first = b;
            last = b;
            if (prev >= 0) {
                const step = Math.max(Math.abs(binR[b] - binR[prev]), Math.abs(binG[b] - binG[prev]), Math.abs(binB[b] - binB[prev]));
                tv += step;
                if (step > maxJump) maxJump = step;
            }
            prev = b;
        }
        const net = first >= 0 && last >= 0 ? Math.max(Math.abs(binR[last] - binR[first]), Math.abs(binG[last] - binG[first]), Math.abs(binB[last] - binB[first])) : 0;
        const excessTV = Math.max(0, tv - net);
        const smoothRatio = opaqueCount ? smoothCount / opaqueCount : 0;
        const isClean = smoothRatio >= 0.78 && excessTV <= 95 && maxJump <= 18;
        return { smooth, smoothRatio, opaqueCount, excessTV, maxJump, isClean };
    };

    const buildSmoothProfile = (edgeY: number, mask: Uint8Array | null, radius: number) => {
        const out = new Float32Array(width * 3);
        let fallbackR = 240, fallbackG = 240, fallbackB = 240;
        let fbCount = 0;
        for (let x = 0; x < width; x++) {
            if (mask && !mask[x]) continue;
            const idx = edgeY * stride + x * 4;
            if (data[idx + 3] !== 255) continue;
            fallbackR += data[idx];
            fallbackG += data[idx + 1];
            fallbackB += data[idx + 2];
            fbCount++;
        }
        if (fbCount > 0) {
            fallbackR = (fallbackR - 240) / fbCount;
            fallbackG = (fallbackG - 240) / fbCount;
            fallbackB = (fallbackB - 240) / fbCount;
        }
        for (let x = 0; x < width; x++) {
            const left = Math.max(0, x - radius);
            const right = Math.min(width - 1, x + radius);
            let r = 0, g = 0, b = 0, count = 0;
            for (let k = left; k <= right; k++) {
                if (mask && !mask[k]) continue;
                const idx = edgeY * stride + k * 4;
                if (data[idx + 3] !== 255) continue;
                r += data[idx];
                g += data[idx + 1];
                b += data[idx + 2];
                count++;
            }
            if (count === 0) {
                // Fall back to wider scan across all opaque pixels on this row if needed.
                for (let k = left; k <= right; k++) {
                    const idx = edgeY * stride + k * 4;
                    if (data[idx + 3] !== 255) continue;
                    r += data[idx];
                    g += data[idx + 1];
                    b += data[idx + 2];
                    count++;
                }
            }
            if (count > 0) {
                out[x * 3] = r / count;
                out[x * 3 + 1] = g / count;
                out[x * 3 + 2] = b / count;
            } else {
                out[x * 3] = fallbackR;
                out[x * 3 + 1] = fallbackG;
                out[x * 3 + 2] = fallbackB;
            }
        }
        return out;
    };

    const featherSideToward = (edgeY: number, dir: -1 | 1, target: Float32Array, fadeH: number, power = 1.65) => {
        const rows = Math.min(half, Math.max(2, fadeH));
        for (let x = 0; x < width; x++) {
            const tr = target[x * 3], tg = target[x * 3 + 1], tb = target[x * 3 + 2];
            for (let d = 0; d < rows; d++) {
                const y = edgeY + dir * d;
                if (y < 0 || y >= half * 2) break;
                const idx = y * stride + x * 4;
                if (data[idx + 3] !== 255) continue;
                const u = 1 - d / rows;
                const alpha = d === 0 ? 1 : Math.pow(u, power);
                data[idx] = Math.max(0, Math.min(255, Math.round(data[idx] * (1 - alpha) + tr * alpha)));
                data[idx + 1] = Math.max(0, Math.min(255, Math.round(data[idx + 1] * (1 - alpha) + tg * alpha)));
                data[idx + 2] = Math.max(0, Math.min(255, Math.round(data[idx + 2] * (1 - alpha) + tb * alpha)));
            }
        }
    };

    const topEdge = analyzeSide(half - 1, -1);
    const botEdge = analyzeSide(half, 1);
    if (!topEdge.opaqueCount || !botEdge.opaqueCount) return;

    const topClean = topEdge.isClean;
    const botClean = botEdge.isClean;

    // Mode 1: Clean background <-> Clean background (including warm-to-cool gradients).
    if (topClean && botClean) {
        const topBg = buildSmoothProfile(half - 1, topEdge.smooth, smoothR);
        const botBg = buildSmoothProfile(half, botEdge.smooth, smoothR);
        for (let x = 0; x < width; x++) {
            const top = (half - 1) * stride + x * 4;
            const bottom = top + stride;
            if (data[top + 3] !== 255 || data[bottom + 3] !== 255) continue;
            const d0 = (botBg[x * 3] - topBg[x * 3]) / 2;
            const d1 = (botBg[x * 3 + 1] - topBg[x * 3 + 1]) / 2;
            const d2 = (botBg[x * 3 + 2] - topBg[x * 3 + 2]) / 2;
            const mismatch = Math.max(Math.abs(d0), Math.abs(d1), Math.abs(d2)) * 2;
            if (mismatch <= 1.2) continue;

            // If a tiny foreground sliver pokes into one side while the other is
            // clean background, dissolve ONLY that sliver into the smooth midpoint.
            const topIsBg = topEdge.smooth[x] === 1 && Math.max(Math.abs(data[top] - topBg[x * 3]), Math.abs(data[top + 1] - topBg[x * 3 + 1]), Math.abs(data[top + 2] - topBg[x * 3 + 2])) <= 28;
            const botIsBg = botEdge.smooth[x] === 1 && Math.max(Math.abs(data[bottom] - botBg[x * 3]), Math.abs(data[bottom + 1] - botBg[x * 3 + 1]), Math.abs(data[bottom + 2] - botBg[x * 3 + 2])) <= 28;

            const reach = Math.min(half, Math.max(8, Math.round(width * (0.065 + Math.min(1, mismatch / 80) * 0.045))));
            const mid0 = (topBg[x * 3] + botBg[x * 3]) / 2;
            const mid1 = (topBg[x * 3 + 1] + botBg[x * 3 + 1]) / 2;
            const mid2 = (topBg[x * 3 + 2] + botBg[x * 3 + 2]) / 2;

            for (let d = 0; d < reach; d++) {
                const t = (1 - d / reach) / 2;
                // Exact 1.0 convergence at d=0 so no hard seam step ever survives.
                const weight = d === 0 ? 1 : 2 * t * t * (3 - 2 * t);

                // Upper side
                const iu = top - d * stride;
                if (topIsBg) {
                    const distU = Math.max(Math.abs(data[iu] - topBg[x * 3]), Math.abs(data[iu + 1] - topBg[x * 3 + 1]), Math.abs(data[iu + 2] - topBg[x * 3 + 2]));
                    const guardU = Math.max(0, Math.min(1, (32 - distU) / 18));
                    const mixU = weight * guardU;
                    if (mixU > 0) {
                        data[iu] = Math.max(0, Math.min(255, Math.round(data[iu] + mixU * d0)));
                        data[iu + 1] = Math.max(0, Math.min(255, Math.round(data[iu + 1] + mixU * d1)));
                        data[iu + 2] = Math.max(0, Math.min(255, Math.round(data[iu + 2] + mixU * d2)));
                    }
                } else if (botIsBg) {
                    const u = 1 - d / reach;
                    const a = d === 0 ? 1 : u * u;
                    data[iu] = Math.max(0, Math.min(255, Math.round(data[iu] * (1 - a) + mid0 * a)));
                    data[iu + 1] = Math.max(0, Math.min(255, Math.round(data[iu + 1] * (1 - a) + mid1 * a)));
                    data[iu + 2] = Math.max(0, Math.min(255, Math.round(data[iu + 2] * (1 - a) + mid2 * a)));
                }

                // Lower side
                const il = bottom + d * stride;
                if (botIsBg) {
                    const distL = Math.max(Math.abs(data[il] - botBg[x * 3]), Math.abs(data[il + 1] - botBg[x * 3 + 1]), Math.abs(data[il + 2] - botBg[x * 3 + 2]));
                    const guardL = Math.max(0, Math.min(1, (32 - distL) / 18));
                    const mixL = weight * guardL;
                    if (mixL > 0) {
                        data[il] = Math.max(0, Math.min(255, Math.round(data[il] - mixL * d0)));
                        data[il + 1] = Math.max(0, Math.min(255, Math.round(data[il + 1] - mixL * d1)));
                        data[il + 2] = Math.max(0, Math.min(255, Math.round(data[il + 2] - mixL * d2)));
                    }
                } else if (topIsBg) {
                    const u = 1 - d / reach;
                    const a = d === 0 ? 1 : u * u;
                    data[il] = Math.max(0, Math.min(255, Math.round(data[il] * (1 - a) + mid0 * a)));
                    data[il + 1] = Math.max(0, Math.min(255, Math.round(data[il + 1] * (1 - a) + mid1 * a)));
                    data[il + 2] = Math.max(0, Math.min(255, Math.round(data[il + 2] * (1 - a) + mid2 * a)));
                }
            }
        }
        return;
    }

    // Mode 2a: Full-bleed photo on top <-> Clean backdrop on bottom.
    // Feather ONLY the upper photo into the lower clean backdrop (zero streaks below).
    if (botClean && !topClean) {
        const botBg = buildSmoothProfile(half, botEdge.smooth, smoothR);
        const fadeH = Math.min(half, Math.max(12, Math.round(width * 0.105)));
        featherSideToward(half - 1, -1, botBg, fadeH, 2.15);
        return;
    }

    // Mode 2b: Clean backdrop on top <-> Full-bleed photo on bottom.
    // Feather ONLY the lower photo into the upper clean backdrop (zero streaks above).
    if (topClean && !botClean) {
        const topBg = buildSmoothProfile(half - 1, topEdge.smooth, smoothR);
        const fadeH = Math.min(half, Math.max(12, Math.round(width * 0.105)));
        featherSideToward(half, 1, topBg, fadeH, 2.15);
        return;
    }

    // Mode 3: Full-bleed photo <-> Full-bleed photo.
    // Softly dissolve both edges toward a heavily horizontally blurred shared tone.
    const wideR = Math.min(Math.floor(width / 3), Math.max(16, Math.round(width / 14)));
    const topSmooth = buildSmoothProfile(half - 1, null, wideR);
    const botSmooth = buildSmoothProfile(half, null, wideR);
    const shared = new Float32Array(width * 3);
    for (let i = 0; i < width * 3; i++) shared[i] = (topSmooth[i] + botSmooth[i]) / 2;
    const fadeH = Math.min(half, Math.max(8, Math.round(width * 0.075)));
    featherSideToward(half - 1, -1, shared, fadeH, 2.1);
    featherSideToward(half, 1, shared, fadeH, 2.1);
}

type Source = ImageBitmap | HTMLImageElement;
export function paintDetailJoin(canvas: HTMLCanvasElement, above: Source, below: Source, width: number) {
    const size = (im: Source) => ("naturalWidth" in im ? [im.naturalWidth, im.naturalHeight] : [im.width, im.height]);
    const [aw, ah] = size(above), [bw, bh] = size(below);
    if (!aw || !bw || !width) return false;
    const half = Math.min(Math.max(4, Math.ceil(width * 0.115) + 1), Math.floor((ah * width) / aw / 2), Math.floor((bh * width) / bw / 2));
    if (half < 2) return false;
    canvas.width = width;
    canvas.height = half * 2;
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    if (!ctx) return false;
    ctx.imageSmoothingEnabled = true;
    ctx.imageSmoothingQuality = "high";
    ctx.drawImage(above, 0, ah - (half * aw) / width, aw, (half * aw) / width, 0, 0, width, half);
    ctx.drawImage(below, 0, 0, bw, (half * bw) / width, 0, half, width, half);
    const pixels = ctx.getImageData(0, 0, width, half * 2);
    matchDetailEdge(pixels.data, width, half);
    ctx.putImageData(pixels, 0, 0);
    return true;
}
