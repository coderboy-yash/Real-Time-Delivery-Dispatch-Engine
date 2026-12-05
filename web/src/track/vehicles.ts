// Vehicle icons for the tracking map: side views, drawn FACING LEFT; the
// map mirrors them when the partner heads east. A platform-supplied PNG at
// /embed/vehicles/<vehicle>.png (or scooter.png for any two-wheeler)
// replaces the built-in drawing — also facing left, transparent background.

export type Vehicle = "scooter" | "bike" | "bicycle" | "car";

const wheel = (cx: number) =>
  `<circle cx='${cx}' cy='82' r='11' fill='#1c1917'/><circle cx='${cx}' cy='82' r='5' fill='#d6d3d1'/>`;

function scooter(box: string, body: string): string {
  return `<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 120 100'>
  <ellipse cx='60' cy='93' rx='46' ry='4' fill='rgba(0,0,0,.2)'/>
  <rect x='76' y='28' width='30' height='27' rx='3' fill='${box}'/>
  <rect x='76' y='28' width='30' height='7' rx='2' fill='#fff' opacity='.35'/>
  <path d='M66 61 L58 35 Q56 30 50 31 L45 33 Q41 35 42 40 L48 61 Z' fill='#f59e0b'/>
  <path d='M50 38 L33 46 L35 50 L52 44 Z' fill='#f59e0b'/>
  <path d='M64 60 L46 63 L39 79 L45 81 L52 69 L66 68 Z' fill='#1e3a8a'/>
  <circle cx='47' cy='21' r='11' fill='#292524'/>
  <path d='M38 15 a11 11 0 0 0 -6 9 h10 z' fill='#bae6fd' opacity='.9'/>
  <path d='M100 75 Q98 62 80 62 L48 62 Q40 62 36 70 L34 77 L98 80 Z' fill='${body}'/>
  <path d='M36 77 L28 44 L23 44 L28 79 Z' fill='${body}'/>
  <rect x='20' y='41' width='13' height='4' rx='2' fill='#1c1917'/>
  <circle cx='24' cy='50' r='3' fill='#fde68a'/>
  ${wheel(28)}${wheel(92)}
</svg>`;
}

function bicycle(accent: string): string {
  return `<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 120 100'>
  <ellipse cx='60' cy='93' rx='46' ry='4' fill='rgba(0,0,0,.2)'/>
  <rect x='72' y='30' width='28' height='25' rx='3' fill='${accent}'/>
  <circle cx='28' cy='80' r='13' fill='none' stroke='#1c1917' stroke-width='4'/>
  <circle cx='92' cy='80' r='13' fill='none' stroke='#1c1917' stroke-width='4'/>
  <path d='M28 80 L48 58 L80 58 L92 80 M48 58 L60 80 L80 58 M44 50 L48 58 M78 52 L80 58' stroke='#475569' stroke-width='4' fill='none' stroke-linecap='round'/>
  <path d='M64 58 L56 34 Q54 29 48 30 L44 32 Q40 34 41 39 L46 58 Z' fill='#f59e0b'/>
  <path d='M48 37 L36 47 L38 50 L51 43 Z' fill='#f59e0b'/>
  <path d='M60 57 L48 60 L56 78 L61 76 L56 66 L64 64 Z' fill='#1e3a8a'/>
  <circle cx='46' cy='20' r='10' fill='#292524'/>
</svg>`;
}

function car(accent: string): string {
  return `<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 120 100'>
  <ellipse cx='60' cy='93' rx='50' ry='4' fill='rgba(0,0,0,.2)'/>
  <path d='M8 74 L10 60 Q12 54 22 52 L38 50 L50 36 Q54 32 62 32 L88 32 Q96 32 100 40 L106 52 Q114 54 114 62 L114 74 Z' fill='${accent}'/>
  <path d='M54 39 Q57 36 62 36 L74 36 L74 50 L44 50 Z' fill='#e0f2fe'/>
  <path d='M78 36 L88 36 Q93 36 96 42 L100 50 L78 50 Z' fill='#e0f2fe'/>
  <rect x='10' y='60' width='6' height='4' rx='1' fill='#fde68a'/>
  ${wheel(30).replaceAll("82", "78")}${wheel(92).replaceAll("82", "78")}
</svg>`;
}

/** The built-in drawing for a vehicle, in the platform's accent colour. */
export function vehicleSVG(v: string, accent: string): string {
  switch (v) {
    case "bicycle":
      return bicycle(accent);
    case "car":
      return car(accent);
    case "bike":
      return scooter(accent, "#334155");
    default:
      return scooter("#f59e0b", accent); // the platform's colour, amber delivery box
  }
}

async function loadImage(src: string): Promise<HTMLImageElement> {
  const img = new Image();
  img.src = src;
  await img.decode();
  return img;
}

/** Facing-left and facing-right bitmaps for the map, 2× for sharpness. */
export async function vehicleImages(v: string, accent: string): Promise<{ left: ImageData; right: ImageData }> {
  let img: HTMLImageElement | null = null;
  for (const name of [v, v === "car" || v === "bicycle" ? "" : "scooter"].filter(Boolean)) {
    try {
      img = await loadImage(`/embed/vehicles/${name}.png`);
      break;
    } catch {
      // not supplied: try the next, then the built-in drawing
    }
  }
  img ??= await loadImage("data:image/svg+xml;charset=utf-8," + encodeURIComponent(vehicleSVG(v, accent)));

  const H = 96; // device pixels; shown at 48 px
  const W = Math.round((img.naturalWidth / img.naturalHeight) * H) || Math.round(H * 1.2);
  const draw = (mirror: boolean) => {
    const c = document.createElement("canvas");
    c.width = W;
    c.height = H;
    const ctx = c.getContext("2d")!;
    if (mirror) {
      ctx.translate(W, 0);
      ctx.scale(-1, 1);
    }
    ctx.drawImage(img!, 0, 0, W, H);
    return ctx.getImageData(0, 0, W, H);
  };
  return { left: draw(false), right: draw(true) };
}
