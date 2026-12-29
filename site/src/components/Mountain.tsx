import { type RefObject, useEffect, useRef } from "react";
import { reducedMotion, useTheme } from "../hooks";

const CELL_W = 10;
const CELL_H = 18;
/** A rocha é feita do que se digita num banco. */
const ROCK =
  "select * from tribes where id = 12 ; begin ; insert into tablets values (1, 2) ; commit ; join camps on tribe_id ; group by elder ; order by name ; rollback ; ";
const TABLES = ["[orders]", "[users]", "[tribes]", "[tablets]", "[elders]"];
const TOP = 96;

/** A crista: x de -1 a 1, altura de 0 (cume) a 1 (vale). O cume fica à direita, como no ícone. */
const RIDGE: [x: number, y: number][] = [
  [-1.02, 0.44], [-0.9, 0.3], [-0.84, 0.36], [-0.74, 0.62], [-0.68, 0.6], [-0.56, 0.93], [-0.46, 0.99], [-0.36, 0.95], [-0.2, 1.03], [0, 1.04], [0.22, 1.03], [0.32, 0.97], [0.4, 0.98],
  [0.5, 0.8], [0.55, 0.76], [0.63, 0.4], [0.67, 0.36], [0.75, 0], [0.81, 0.17], [0.87, 0.14], [1.02, 0.5],
];
const PEAK = 0.75;

const ease = (x: number) => 1 - (1 - x) ** 3;
const hash = (a: number, b: number) => {
  const s = Math.sin(a * 127.1 + b * 311.7) * 43758.5453;
  return s - Math.floor(s);
};

function ridge(x: number) {
  const i = Math.max(1, RIDGE.findIndex(([px]) => px >= x));
  const [[ax, ay], [bx, by]] = [RIDGE[i - 1], RIDGE[i]];
  const slope = (by - ay) / (bx - ax);
  return { y: ay + slope * (x - ax), up: slope < 0, flat: Math.abs(slope) < 0.8 };
}

function rock(col: number, row: number, depth: number, up: boolean, flat: boolean): [layer: number, char: string] | null {
  if (depth < 1) return [2, flat ? "_" : up ? "/" : "\\"];
  const h = hash(col, row);
  // Veios diagonais: a face da luz é cheia, a da sombra é rala.
  const vein = Math.sin(col * 0.21 + row * (up ? 0.5 : -0.5)) + Math.sin(col * 0.07 - row * 0.19) * 0.9;
  if (vein > (up ? 0.9 : 0.1)) return [1, ROCK[(col + row * 41) % ROCK.length]];
  if (vein > -0.6) return [0, h > 0.5 ? ":" : up ? "/" : "\\"];
  return h > 0.8 ? [0, "."] : null;
}

/** O monte que se ergue, com nuvem e raio no cume e as tabelas descendo.
 *  Move ao carregar, com o scroll e com o mouse; depois assenta. */
export function Mountain({ text }: { text: RefObject<HTMLElement | null> }) {
  const ref = useRef<HTMLCanvasElement>(null);
  const kick = useRef<(energy: number) => void>(() => {});
  const { theme } = useTheme();

  useEffect(() => {
    const canvas = ref.current;
    const ctx = canvas?.getContext("2d");
    if (!canvas || !ctx) return;
    const still = reducedMotion();
    let frame = 0;
    let last = 0;
    let t = 4;
    let open = still ? 1 : 0;
    let energy = still ? 0 : 1.6;
    let nextBolt = 5.2;

    const draw = () => {
      const { clientWidth: w, clientHeight: h } = canvas;
      const css = getComputedStyle(canvas);
      const inks = [
        [css.color, 0.3],
        [css.color, 0.62],
        [css.getPropertyValue("--text"), 0.85],
      ] as const;
      const box = text.current;
      const foot = box ? box.offsetTop + box.offsetHeight + 24 : 640;
      // No celular o texto ocupa a largura toda: o monte começa abaixo dele.
      const top = w < 900 ? foot + 6 : TOP;
      const base = w < 900 ? foot + 190 : foot;
      const rise = (1 - ease(open)) * (h - top);
      const at = (x: number) => {
        const r = ridge(x);
        return { ...r, y: top + r.y * (base - top) + rise };
      };
      // Quem é posto depois cobre: nuvem sobre rocha, raio sobre nuvem.
      const cells = new Map<number, [layer: number, char: string]>();
      const put = (layer: number, char: string, col: number, row: number) => cells.set(row * 1000 + col, [layer, char]);

      const cols = Math.ceil(w / CELL_W);
      const rows = Math.ceil(h / CELL_H);
      for (let c = 0; c < cols; c++) {
        const { y, up, flat } = at(((c + 0.5) * CELL_W * 2) / w - 1);
        const first = y / CELL_H;
        for (let r = Math.max(0, Math.floor(first)); r < rows; r++) {
          const hit = rock(c, r, r - Math.floor(first), up, flat);
          if (hit && hit[1] !== " ") put(hit[0], hit[1], c, r);
        }
      }

      const px = Math.round((((PEAK + 1) / 2) * w) / CELL_W);
      const py = Math.round(at(PEAK).y / CELL_H);
      if (w >= 900 && open > 0.6) {
        // Nuvem: três faixas que deslizam em volta do cume.
        for (let c = -16; c <= 16; c++)
          for (let r = 1; r <= 4; r++) {
            const edge = Math.abs(c + Math.sin(t * 0.5 + r * 1.7) * 3) / (15 - Math.abs(r - 2.4) * 3.4);
            if (edge < 1 && hash(Math.floor(c + t * 1.2), r) > edge * 0.75) put(r % 2, "~", px + c, py + r + 1);
          }
        // Raio: fica aceso por pouco tempo e muda de caminho a cada vez.
        const since = t - nextBolt;
        if (since > 0 && since < 0.45) {
          let c = px + 5;
          for (let r = 0; r <= py; r++) {
            const step = hash(r, Math.floor(nextBolt * 10)) > (c > px ? 0.25 : 0.7) ? -1 : 1;
            put(2, step < 0 ? "/" : "\\", c, r);
            c += step;
          }
        }
        // As tabelas descem do cume até o vale.
        TABLES.forEach((name, i) => {
          const p = (t * 0.035 + i / TABLES.length) % 1;
          const x = PEAK - 0.03 - p * 0.33;
          const row = Math.floor(at(x).y / CELL_H) - 1;
          const col = Math.round((((x + 1) / 2) * w) / CELL_W) - name.length;
          // Some antes de encostar no texto do meio.
          if (col * CELL_W >= w / 2 + 310) [...name].forEach((char, k) => put(2, char, col + k, row));
        });
      }

      ctx.clearRect(0, 0, w, h);
      ctx.font = '500 15px "IBM Plex Mono", monospace';
      inks.forEach(([color, alpha], layer) => {
        ctx.fillStyle = color;
        ctx.globalAlpha = alpha;
        for (const [at, [l, char]] of cells) if (l === layer) ctx.fillText(char, (at % 1000) * CELL_W, Math.floor(at / 1000) * CELL_H + 14);
      });
    };

    const tick = (now: number) => {
      const dt = Math.min(0.05, (now - last) / 1000);
      // 30 quadros por segundo bastam para texto.
      if (dt >= 0.03) {
        last = now;
        t += dt * (0.4 + energy);
        open = Math.min(1, open + dt / 2.2);
        energy *= 1 - dt * 0.7;
        if (t > nextBolt + 0.45) nextBolt = t + 2.5 + hash(Math.floor(t), 7) * 3;
        draw();
      }
      const lit = t > nextBolt && t < nextBolt + 0.45;
      frame = open < 1 || energy > 0.04 || lit ? requestAnimationFrame(tick) : 0;
    };

    const push = (amount: number) => {
      if (still) return draw();
      energy = Math.min(1.8, energy + amount);
      if (!frame) {
        last = performance.now();
        frame = requestAnimationFrame(tick);
      }
    };
    kick.current = push;

    const resize = () => {
      const dpr = Math.min(2, devicePixelRatio);
      canvas.width = canvas.clientWidth * dpr;
      canvas.height = canvas.clientHeight * dpr;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      draw();
      push(0.1);
    };
    const onScroll = () => scrollY < canvas.clientHeight && push(0.12);
    const onMove = () => scrollY < canvas.clientHeight && push(0.04);
    const ro = new ResizeObserver(resize);
    ro.observe(canvas);
    addEventListener("scroll", onScroll, { passive: true });
    addEventListener("pointermove", onMove, { passive: true });
    document.fonts.ready.then(() => push(0.1));
    return () => {
      cancelAnimationFrame(frame);
      ro.disconnect();
      removeEventListener("scroll", onScroll);
      removeEventListener("pointermove", onMove);
    };
  }, [text]);

  useEffect(() => kick.current(0.2), [theme]);

  return <canvas ref={ref} aria-hidden="true" className="ridge-fade absolute inset-0 size-full text-accent" />;
}
