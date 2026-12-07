// Hue and saturation for the Sound + Light's light. The speaker reports its
// color as a hue and a saturation, each from 0 to 1 (this reads them as HSV;
// see the speaker package), so the page works in those and draws them as RGB
// for the swatch and the slider tracks.

// What the Default button sets: a hue, a saturation and a brightness, picked by
// eye on the light itself (hue 35 degrees, saturation 88%, brightness 75%). To
// change it, set the bars to taste and put the three numbers here.
export const DEFAULT_COLOR = { hueDeg: 35, satPct: 88, briPct: 75 }

// hsvToCss turns a hue (0 to 360 degrees), saturation (0 to 100) and value
// (0 to 100) into a CSS rgb() color
export function hsvToCss(hueDeg: number, satPct: number, valPct = 100): string {
  const h = (((hueDeg % 360) + 360) % 360) / 60
  const s = Math.min(Math.max(satPct, 0), 100) / 100
  const v = Math.min(Math.max(valPct, 0), 100) / 100
  const c = v * s
  const x = c * (1 - Math.abs((h % 2) - 1))
  const m = v - c
  const [r, g, b] =
    h < 1 ? [c, x, 0] : h < 2 ? [x, c, 0] : h < 3 ? [0, c, x] : h < 4 ? [0, x, c] : h < 5 ? [x, 0, c] : [c, 0, x]
  const to255 = (n: number) => Math.round((n + m) * 255)
  return `rgb(${to255(r)} ${to255(g)} ${to255(b)})`
}

// The rainbow behind the hue slider, at full saturation and value
export const HUE_GRADIENT = `linear-gradient(to right, ${[0, 60, 120, 180, 240, 300, 360]
  .map((deg) => hsvToCss(deg, 100))
  .join(', ')})`

// The saturation slider's track: white up to the full color of a hue
export const saturationGradient = (hueDeg: number) =>
  `linear-gradient(to right, ${hsvToCss(hueDeg, 0)}, ${hsvToCss(hueDeg, 100)})`

// The brightness slider's track: dark up to the color at the current hue and
// saturation
export const brightnessGradient = (hueDeg: number, satPct: number) =>
  `linear-gradient(to right, ${hsvToCss(hueDeg, satPct, 0)}, ${hsvToCss(hueDeg, satPct, 100)})`
