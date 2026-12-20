// Draws Vicent's logo options (docs/brand/README.md): node docs/brand/build.mjs
// Every file comes from one cube, so the options differ only in their mark.
// The words are Inter (SIL Open Font License), as outlines, so the logotype
// looks the same on every computer.
import { mkdirSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const INK = "#1c0a13";
const CORAL = "#fb923c";
const PINK = "#f472b6";
const PEACH = "#ffd9bd";
const CREAM = "#fff7f1";
const n = (v) => +v.toFixed(2);
const pt = (p) => `${n(p[0])},${n(p[1])}`;
const poly = (ps, attrs) => `<polygon points="${ps.map(pt).join(" ")}" ${attrs}/>`;
const mix = (a, b, f) => [a[0] + (b[0] - a[0]) * f, a[1] + (b[1] - a[1]) * f];

/** The isometric cube around (cx, cy) with edge e: its seven points. */
function cube(cx, cy, e) {
  const dx = (e * Math.sqrt(3)) / 2;
  return { T: [cx, cy - e], UR: [cx + dx, cy - e / 2], LR: [cx + dx, cy + e / 2], B: [cx, cy + e], LL: [cx - dx, cy + e / 2], UL: [cx - dx, cy - e / 2], C: [cx, cy] };
}

// --- the three marks: each answers the SVG of a cube around (cx, cy)

const marks = {
  // A. The corner facing you is cut away: the facet is a V, for Vicent and
  // for the cut every edit is.
  facet: {
    name: "Facet",
    color(cx, cy, e, cut = 0.46) {
      const c = cube(cx, cy, e);
      const s = `stroke="${INK}" stroke-width="${n(e * 0.062)}" stroke-linejoin="round"`;
      const [p1, p2, p3] = [mix(c.C, c.UL, cut), mix(c.C, c.UR, cut), mix(c.C, c.B, cut)];
      return (
        poly([c.T, c.UR, p2, p1, c.UL], `fill="${PEACH}" ${s}`) +
        poly([c.UL, p1, p3, c.B, c.LL], `fill="${CORAL}" ${s}`) +
        poly([c.UR, c.LR, c.B, p3, p2], `fill="${PINK}" ${s}`) +
        poly([p1, p2, p3], `fill="${CREAM}" ${s}`)
      );
    },
    mono(cx, cy, e, cut = 0.46) {
      const c = cube(cx, cy, e);
      const s = `fill="none" stroke="currentColor" stroke-width="${n(e * 0.07)}" stroke-linejoin="round" stroke-linecap="round"`;
      const [p1, p2, p3] = [mix(c.C, c.UL, cut), mix(c.C, c.UR, cut), mix(c.C, c.B, cut)];
      const line = (a, b) => `<path d="M${pt(a)} L${pt(b)}" ${s}/>`;
      return poly([c.T, c.UR, c.LR, c.B, c.LL, c.UL], s) + line(c.UL, p1) + line(c.UR, p2) + line(c.B, p3) + poly([p1, p2, p3], `fill="currentColor" stroke="currentColor" stroke-width="${n(e * 0.07)}" stroke-linejoin="round"`);
    },
  },
  // B. One face turns into a palette: three swatches, peach to pink.
  swatch: {
    name: "Swatch",
    color(cx, cy, e) {
      const c = cube(cx, cy, e);
      const s = `stroke="${INK}" stroke-width="${n(e * 0.062)}" stroke-linejoin="round"`;
      const thin = `stroke="${INK}" stroke-width="${n(e * 0.04)}" stroke-linejoin="round"`;
      const top = (f) => mix(c.C, c.UR, f);
      const bot = (f) => mix(c.B, c.LR, f);
      return (
        poly([c.T, c.UR, c.C, c.UL], `fill="${CREAM}" ${s}`) +
        poly([c.UL, c.C, c.B, c.LL], `fill="#e8588f" ${s}`) +
        [PEACH, CORAL, PINK].map((fill, i) => poly([top(i / 3), top((i + 1) / 3), bot((i + 1) / 3), bot(i / 3)], `fill="${fill}" ${thin}`)).join("") +
        poly([c.T, c.UR, c.LR, c.B, c.LL, c.UL], `fill="none" ${s}`) +
        `<path d="M${pt(c.UL)} L${pt(c.C)} L${pt(c.UR)} M${pt(c.C)} L${pt(c.B)}" fill="none" ${s}/>`
      );
    },
    mono(cx, cy, e) {
      const c = cube(cx, cy, e);
      const s = `fill="none" stroke="currentColor" stroke-width="${n(e * 0.07)}" stroke-linejoin="round" stroke-linecap="round"`;
      const top = (f) => mix(c.C, c.UR, f);
      const bot = (f) => mix(c.B, c.LR, f);
      return (
        poly([top(1 / 3), top(2 / 3), bot(2 / 3), bot(1 / 3)], `fill="currentColor"`) +
        poly([c.T, c.UR, c.LR, c.B, c.LL, c.UL], s) +
        `<path d="M${pt(c.UL)} L${pt(c.C)} L${pt(c.UR)} M${pt(c.C)} L${pt(c.B)}" ${s}/>`
      );
    },
  },
  // C. Saltbe's own salt cube, with one stroke of paint across it.
  stroke: {
    name: "Stroke",
    path(cx, cy, e) {
      return `M${n(cx - 0.98 * e)},${n(cy + 0.62 * e)} C${n(cx - 0.3 * e)},${n(cy + 0.95 * e)} ${n(cx + 0.05 * e)},${n(cy - 0.5 * e)} ${n(cx + 0.98 * e)},${n(cy - 0.5 * e)}`;
    },
    color(cx, cy, e, _cut, id = "paint") {
      const c = cube(cx, cy, e);
      const s = `stroke="${INK}" stroke-width="${n(e * 0.062)}" stroke-linejoin="round"`;
      const d = this.path(cx, cy, e);
      return (
        `<defs><linearGradient id="${id}" gradientUnits="userSpaceOnUse" x1="${n(cx - e)}" y1="${n(cy + e)}" x2="${n(cx + e)}" y2="${n(cy - e)}"><stop offset="0" stop-color="${CORAL}"/><stop offset="1" stop-color="${PINK}"/></linearGradient></defs>` +
        poly([c.T, c.UR, c.C, c.UL], `fill="#f4fafd" ${s}`) +
        poly([c.UL, c.C, c.B, c.LL], `fill="#dceffa" ${s}`) +
        poly([c.C, c.UR, c.LR, c.B], `fill="#94a7b6" ${s}`) +
        `<path d="${d}" fill="none" stroke="${INK}" stroke-width="${n(e * 0.42)}" stroke-linecap="round"/>` +
        `<path d="${d}" fill="none" stroke="url(#${id})" stroke-width="${n(e * 0.3)}" stroke-linecap="round"/>`
      );
    },
    mono(cx, cy, e) {
      const c = cube(cx, cy, e);
      const s = `fill="none" stroke="currentColor" stroke-width="${n(e * 0.07)}" stroke-linejoin="round" stroke-linecap="round"`;
      return (
        poly([c.T, c.UR, c.LR, c.B, c.LL, c.UL], s) +
        `<path d="M${pt(c.UL)} L${pt(c.C)} L${pt(c.UR)} M${pt(c.C)} L${pt(c.B)}" ${s}/>` +
        `<path d="${this.path(cx, cy, e)}" fill="none" stroke="currentColor" stroke-width="${n(e * 0.3)}" stroke-linecap="round"/>`
      );
    },
  },
};

// --- the files of an option

const svg = (w, h, body, extra = "") => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${w} ${h}" ${extra}>${body}</svg>\n`;

/** The dark rounded square of the family (corner 22%), in Vicent's own plum. */
const tile = (size, id) =>
  `<defs><radialGradient id="${id}" cx="35%" cy="28%" r="85%"><stop offset="0" stop-color="#3b1530"/><stop offset="1" stop-color="#0e0509"/></radialGradient></defs>` +
  `<rect width="${size}" height="${size}" rx="${n(size * 0.22)}" fill="url(#${id})"/>`;

const WORDS = {"saltbe": {"d": "M26.81 1.12Q20.90 1.12 16.28-0.59Q11.67-2.29 8.72-5.64Q5.76-8.98 4.79-13.82L14.89-15.92Q16.02-11.67 19.09-9.62Q22.17-7.57 26.90-7.57Q32.08-7.57 35.16-9.74Q38.23-11.91 38.23-14.94Q38.23-17.58 36.35-19.29Q34.47-21 30.57-21.83L21.39-23.93Q13.77-25.63 10.06-29.39Q6.35-33.15 6.35-39.01Q6.35-43.90 9.08-47.56Q11.82-51.22 16.55-53.25Q21.29-55.27 27.49-55.27Q33.40-55.27 37.60-53.56Q41.80-51.86 44.41-48.78Q47.02-45.70 48.14-41.65L38.53-39.55Q37.50-42.43 34.96-44.60Q32.42-46.78 27.59-46.78Q23.14-46.78 20.17-44.78Q17.19-42.77 17.19-39.70Q17.19-36.96 19.17-35.28Q21.14-33.59 25.63-32.57L34.42-30.62Q41.99-28.91 45.65-25.24Q49.32-21.58 49.32-15.87Q49.32-10.89 46.46-7.06Q43.60-3.22 38.55-1.05Q33.50 1.12 26.81 1.12M74.37 1.22Q69.19 1.22 64.99-0.71Q60.79-2.64 58.35-6.35Q55.91-10.06 55.91-15.43Q55.91-20.07 57.69-23.05Q59.47-26.03 62.53-27.78Q65.58-29.54 69.31-30.42Q73.05-31.30 76.91-31.74Q81.74-32.32 84.77-32.69Q87.79-33.06 89.24-33.91Q90.68-34.77 90.68-36.67L90.68-36.96Q90.68-40.04 89.50-42.14Q88.33-44.24 86.01-45.39Q83.69-46.53 80.23-46.53Q76.66-46.53 74.10-45.43Q71.54-44.34 69.95-42.63Q68.36-40.92 67.58-39.06L57.47-41.70Q59.33-46.58 62.79-49.56Q66.26-52.54 70.75-53.91Q75.25-55.27 80.03-55.27Q83.35-55.27 87.06-54.49Q90.77-53.71 94.04-51.66Q97.32-49.61 99.37-45.90Q101.42-42.19 101.42-36.23L101.42 0L91.02 0L91.02-7.47L90.48-7.47Q89.41-5.37 87.31-3.37Q85.21-1.37 82.01-0.07Q78.81 1.22 74.37 1.22M76.76-7.42Q81.15-7.42 84.28-9.13Q87.40-10.84 89.06-13.67Q90.72-16.50 90.72-19.68L90.72-26.66Q90.14-26.07 88.50-25.61Q86.87-25.15 84.77-24.78Q82.67-24.41 80.71-24.17Q78.76-23.93 77.49-23.78Q74.46-23.39 71.95-22.46Q69.44-21.53 67.95-19.82Q66.46-18.12 66.46-15.28Q66.46-12.70 67.80-10.94Q69.14-9.18 71.44-8.30Q73.73-7.42 76.76-7.42M113.87-72.75L124.61-72.75L124.61 0L113.87 0L113.87-72.75M150.98-54.59L161.87-54.59L161.87-45.85L150.98-45.85L150.98-14.75Q150.98-11.47 152.37-9.94Q153.77-8.40 156.94-8.40Q157.77-8.40 159.14-8.59Q160.50-8.79 161.48-8.98L163.38-0.39Q161.68 0.20 159.72 0.46Q157.77 0.73 155.87 0.73Q148.44 0.73 144.34-3.10Q140.24-6.93 140.24-13.87L140.24-45.85L132.28-45.85L132.28-54.59L140.24-54.59L140.24-67.58L150.98-67.58L150.98-54.59M197.76 1.07Q192.83 1.07 189.68-0.61Q186.53-2.29 184.75-4.54Q182.97-6.79 181.99-8.54L181.11-8.54L181.11 0L170.66 0L170.66-72.75L181.40-72.75L181.40-45.70L181.99-45.70Q182.97-47.41 184.70-49.66Q186.43-51.90 189.53-53.59Q192.63-55.27 197.76-55.27Q204.30-55.27 209.46-51.95Q214.61-48.63 217.59-42.33Q220.56-36.04 220.56-27.15Q220.56-18.36 217.63-12.04Q214.71-5.71 209.55-2.32Q204.40 1.07 197.76 1.07M195.37-8.06Q200.06-8.06 203.23-10.60Q206.40-13.13 207.99-17.48Q209.58-21.83 209.58-27.25Q209.58-32.62 207.99-36.89Q206.40-41.16 203.25-43.65Q200.11-46.14 195.37-46.14Q190.78-46.14 187.61-43.77Q184.43-41.41 182.82-37.18Q181.21-32.96 181.21-27.25Q181.21-21.58 182.84-17.26Q184.48-12.94 187.65-10.50Q190.83-8.06 195.37-8.06M254.01 1.12Q245.96 1.12 240.10-2.34Q234.24-5.81 231.09-12.11Q227.94-18.41 227.94-26.90Q227.94-35.30 231.04-41.70Q234.14-48.10 239.80-51.68Q245.47-55.27 253.09-55.27Q257.77-55.27 262.12-53.74Q266.46-52.20 269.93-48.93Q273.40-45.65 275.42-40.45Q277.45-35.25 277.45-27.83L277.45-24.02L238.73-24.02Q238.93-19.09 240.68-15.62Q242.59-11.72 246.05-9.74Q249.52-7.76 254.11-7.76Q257.14-7.76 259.58-8.62Q262.02-9.47 263.80-11.21Q265.59-12.94 266.51-15.48L276.62-13.09Q275.30-8.89 272.20-5.66Q269.10-2.44 264.49-0.66Q259.87 1.12 254.01 1.12M238.78-32.03L266.81-32.03Q266.46-35.45 265.34-38.28Q263.78-42.09 260.73-44.24Q257.68-46.39 253.09-46.39Q248.54-46.39 245.32-44.19Q242.10-41.99 240.44-38.43Q239.02-35.45 238.78-32.03", "width": 279.99}, "vicent": {"d": "M38.28 0L21.63 0L1.51-54.59L17.09-54.59L26.27-26.27Q27.93-20.95 29.20-15.53Q29.64-13.43 30.13-11.28Q30.62-13.43 31.10-15.53Q32.32-20.95 33.98-26.27L43.07-54.59L58.45-54.59L38.28 0M78.86 0L64.21 0L64.21-54.59L78.86-54.59L78.86 0M71.54-61.72Q68.21-61.72 65.87-63.92Q63.53-66.11 63.53-69.24Q63.53-72.36 65.87-74.56Q68.21-76.76 71.54-76.76Q74.86-76.76 77.22-74.58Q79.59-72.41 79.59-69.24Q79.59-66.11 77.22-63.92Q74.86-61.72 71.54-61.72M113.72 1.07Q105.47 1.07 99.49-2.47Q93.51-6.01 90.26-12.33Q87.02-18.65 87.02-27.05Q87.02-35.55 90.26-41.87Q93.51-48.19 99.49-51.73Q105.47-55.27 113.72-55.27Q118.56-55.27 122.66-54Q126.76-52.73 129.94-50.39Q133.11-48.05 135.16-44.68Q137.21-41.31 137.99-37.11L124.37-34.57Q123.93-36.72 123-38.40Q122.07-40.09 120.76-41.28Q119.44-42.48 117.70-43.12Q115.97-43.75 113.87-43.75Q109.96-43.75 107.30-41.65Q104.64-39.55 103.30-35.79Q101.96-32.03 101.96-27.10Q101.96-22.27 103.30-18.51Q104.64-14.75 107.30-12.60Q109.96-10.45 113.87-10.45Q115.97-10.45 117.73-11.11Q119.49-11.77 120.85-13.01Q122.22-14.26 123.15-16.02Q124.08-17.77 124.47-19.97L138.09-17.48Q137.31-13.13 135.26-9.74Q133.21-6.35 130.03-3.91Q126.86-1.46 122.73-0.20Q118.61 1.07 113.72 1.07M170.81 1.07Q162.46 1.07 156.40-2.34Q150.35-5.76 147.10-12.06Q143.85-18.36 143.85-27Q143.85-35.45 147.08-41.80Q150.30-48.14 156.21-51.71Q162.12-55.27 170.07-55.27Q175.45-55.27 180.08-53.56Q184.72-51.86 188.24-48.41Q191.75-44.97 193.73-39.79Q195.71-34.62 195.71-27.59L195.71-23.49L158.36-23.49Q158.50-19.34 159.97-16.41Q161.53-13.18 164.39-11.57Q167.24-9.96 171.05-9.96Q173.64-9.96 175.74-10.69Q177.84-11.43 179.33-12.87Q180.82-14.31 181.60-16.41L194.88-13.92Q193.56-9.42 190.29-6.03Q187.02-2.64 182.11-0.78Q177.20 1.07 170.81 1.07M158.45-32.67L181.60-32.67Q181.30-35.40 180.43-37.65Q179.11-40.77 176.54-42.50Q173.98-44.24 170.22-44.24Q166.41-44.24 163.75-42.48Q161.09-40.72 159.72-37.74Q158.70-35.45 158.45-32.67M218.37-31.59L218.37 0L203.72 0L203.72-54.59L217.54-54.59L217.73-43.31Q219.83-48.49 223.45-51.56Q227.79-55.27 234.72-55.27Q240.39-55.27 244.61-52.81Q248.84-50.34 251.16-45.73Q253.47-41.11 253.47-34.72L253.47 0L238.83 0L238.83-32.18Q238.83-37.26 236.21-40.14Q233.60-43.02 228.96-43.02Q225.89-43.02 223.47-41.67Q221.05-40.33 219.71-37.79Q218.37-35.25 218.37-31.59M280.87-54.59L291.07-54.59L291.07-43.41L280.87-43.41L280.87-15.97Q280.87-13.38 282.02-12.13Q283.16-10.89 285.85-10.89Q286.68-10.89 288.19-11.11Q289.71-11.33 290.49-11.52L292.59-0.54Q290.15 0.20 287.73 0.49Q285.31 0.78 283.12 0.78Q274.91 0.78 270.57-3.22Q266.22-7.23 266.22-14.70L266.22-43.41L258.70-43.41L258.70-54.59L266.22-54.59L266.22-67.58L280.87-67.58", "width": 292.35}};

function logo(mark, ink = "currentColor") {
  const k = 0.64; // the words' size: 64 units
  const gap = 18;
  const x1 = 124;
  const x2 = x1 + WORDS.saltbe.width * k + gap;
  const width = Math.ceil(x2 + WORDS.vicent.width * k + 10);
  return svg(
    width,
    120,
    `<title>saltbe vicent</title>${mark.color(60, 60, 49, undefined, "paint-logo")}` +
      `<g fill="${ink}"><path opacity=".62" transform="translate(${x1} 83) scale(${k})" d="${WORDS.saltbe.d}"/><path transform="translate(${n(x2)} 83) scale(${k})" d="${WORDS.vicent.d}"/></g>`,
    `role="img"`,
  );
}

const files = (mark) => ({
  // The app's icon: legible from 16 px to 512 px.
  "icon.svg": svg(512, 512, `<title>Vicent</title>${tile(512, "tile")}${mark.color(256, 262, 142)}`, `role="img"`),
  // The cube alone, for a page that has its own background.
  "mark.svg": svg(512, 512, `<title>Vicent</title>${mark.color(256, 256, 216)}`, `role="img"`),
  // One color: takes the color of the text around it.
  "mono.svg": svg(512, 512, `<title>Vicent</title>${mark.mono(256, 256, 214)}`, `role="img"`),
  // The browser tab: the cube larger in its tile, its lines heavier.
  "favicon.svg": svg(64, 64, `${tile(64, "tile")}${mark.color(32, 32.6, 21.5, 0.5).replaceAll(/stroke-width="[\d.]+"/g, 'stroke-width="2.3"')}`),
  // The logotype, as Saltbe writes its products: the words take the color of
  // the text around them when the file is put inline; as an image they are
  // black, so there is one with light words for dark backgrounds.
  "logo.svg": logo(mark),
  "logo-on-dark.svg": logo(mark, "#fafafa"),
});

for (const [id, mark] of Object.entries(marks)) {
  const dir = join(here, id);
  mkdirSync(dir, { recursive: true });
  for (const [name, text] of Object.entries(files(mark))) writeFileSync(join(dir, name), text);
}
console.log("wrote", Object.keys(marks).join(", "));
