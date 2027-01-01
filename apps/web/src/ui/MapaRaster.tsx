import { Crosshair, Minus, Plus, WifiSlash } from "@phosphor-icons/react";
import { useCallback, useLayoutEffect, useMemo, useRef, useState } from "react";
import { agruparPinos, ZAGRUPA, type PinoNaTela } from "./mapa-agrupar";
import type { MapaProps, PontoMapa } from "./mapa-tipos";
import { emCss } from "../lib/tamanho-tela";
import "./mapa.css";
import { useReiniciarAoTrocar } from "../lib/useReiniciarAoTrocar";

// MapaRaster: o mapa de peças raster (LX-05), mantido como plano B do mapa vetorial (MAPA-01, Mapa.tsx) quando não há PMTiles configurado
// ou o aparelho não tem WebGL. Mapa simples sobre as peças do OpenStreetMap (LX-05): sem biblioteca de mapa, para não pesar. O servidor diz de onde vêm as peças
// (NITROUS_TILES_URL: o OpenStreetMap hoje, um servidor próprio depois) e qual crédito mostrar. Só desenha o que o app precisa:
// pinos numerados, o trajeto entre eles, «você está aqui», o raio de um ponto, arrastar, ampliar e clicar para marcar um ponto.
// As peças públicas pedem crédito visível e uso moderado: carregam só as que estão na tela (nunca pré-carregamos nem guardamos o mapa).


const TILE = 256;
const ZMIN = 3;
const ZMAX = 18;

const mundoX = (lng: number, z: number) => ((lng + 180) / 360) * TILE * 2 ** z;
const mundoY = (lat: number, z: number) => {
  const s = Math.sin((Math.max(-85.05, Math.min(85.05, lat)) * Math.PI) / 180);
  return (0.5 - Math.log((1 + s) / (1 - s)) / (4 * Math.PI)) * TILE * 2 ** z;
};
const lngDe = (x: number, z: number) => (x / (TILE * 2 ** z)) * 360 - 180;
const latDe = (y: number, z: number) => {
  const n = Math.PI - (2 * Math.PI * y) / (TILE * 2 ** z);
  return (180 / Math.PI) * Math.atan(0.5 * (Math.exp(n) - Math.exp(-n)));
};
/** Metros por pixel na latitude dada, no zoom dado. */
const mPorPx = (lat: number, z: number) => (156543.03392 * Math.cos((lat * Math.PI) / 180)) / 2 ** z;

function enquadrar(pts: PontoMapa[], w: number, h: number): { c: PontoMapa; z: number } {
  if (pts.length === 0) return { c: { lat: -12.9714, lng: -38.5014 }, z: 12 };
  if (pts.length === 1) return { c: pts[0]!, z: 16 };
  for (let z = ZMAX - 1; z >= ZMIN; z--) {
    const xs = pts.map((p) => mundoX(p.lng, z));
    const ys = pts.map((p) => mundoY(p.lat, z));
    const lx = Math.max(...xs) - Math.min(...xs);
    const ly = Math.max(...ys) - Math.min(...ys);
    if (lx <= w - 90 && ly <= h - 90) {
      const cx = (Math.max(...xs) + Math.min(...xs)) / 2;
      const cy = (Math.max(...ys) + Math.min(...ys)) / 2;
      return { c: { lat: latDe(cy, z), lng: lngDe(cx, z) }, z };
    }
  }
  return { c: pts[0]!, z: ZMIN };
}


export function MapaRaster({ pinos = [], trajeto = true, eu, raio, altura = 240, tilesUrl, atribuicao, rotulo = "Mapa da rota", aoClicar, aoTocarPino, agrupar, aoCentralizarEu }: MapaProps) {
  const caixa = useRef<HTMLDivElement>(null);
  const [tam, setTam] = useState({ w: 320, h: altura });
  const [vista, setVista] = useState<{ c: PontoMapa; z: number } | null>(null);
  const arrasto = useRef<{ x: number; y: number; moveu: boolean; id: number } | null>(null);
  const [semPecas, setSemPecas] = useState(0);

  useLayoutEffect(() => {
    const el = caixa.current;
    if (!el) return;
    const ler = () => setTam({ w: el.clientWidth || 320, h: el.clientHeight || altura });
    ler();
    const ro = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(ler);
    ro?.observe(el);
    return () => ro?.disconnect();
  }, [altura]);

  // o enquadramento recomeça quando muda o conjunto de pontos (não a cada pino que muda de cor)
  const chavePontos = pinos.map((p) => `${p.id}:${p.lat.toFixed(5)},${p.lng.toFixed(5)}`).join("|");
  const enq = useMemo(() => enquadrar(pinos, tam.w, tam.h), [chavePontos, tam.w, tam.h]); // eslint-disable-line react-hooks/exhaustive-deps -- chavePontos resume os pinos (o vetor vem novo a cada render)
  const v = vista ?? enq;
  useReiniciarAoTrocar(chavePontos, () => { setVista(null); });
  useReiniciarAoTrocar([tilesUrl, vista?.z, enq.z], () => { setSemPecas(0); });

  const cx = mundoX(v.c.lng, v.z);
  const cy = mundoY(v.c.lat, v.z);
  const x0 = cx - tam.w / 2;
  const y0 = cy - tam.h / 2;
  const nx = 2 ** v.z;
  const pecas: { k: string; x: number; y: number; src: string }[] = [];
  for (let ty = Math.floor(y0 / TILE); ty <= Math.floor((y0 + tam.h) / TILE); ty++) {
    if (ty < 0 || ty >= nx) continue;
    for (let tx = Math.floor(x0 / TILE); tx <= Math.floor((x0 + tam.w) / TILE); tx++) {
      const x = ((tx % nx) + nx) % nx;
      pecas.push({ k: `${v.z}/${tx}/${ty}`, x: tx * TILE - x0, y: ty * TILE - y0, src: tilesUrl.replace("{z}", String(v.z)).replace("{x}", String(x)).replace("{y}", String(ty)) });
    }
  }
  const aoPx = (p: PontoMapa) => ({ x: mundoX(p.lng, v.z) - x0, y: mundoY(p.lat, v.z) - y0 });

  const mover = useCallback((dx: number, dy: number) => {
    setVista((atual) => {
      const b = atual ?? enq;
      return { z: b.z, c: { lat: latDe(mundoY(b.c.lat, b.z) - dy, b.z), lng: lngDe(mundoX(b.c.lng, b.z) - dx, b.z) } };
    });
  }, [enq]);
  const zoom = (d: number) => setVista((atual) => {
    const b = atual ?? enq;
    return { c: b.c, z: Math.max(ZMIN, Math.min(ZMAX, b.z + d)) };
  });
  const centralizar = () => (eu ? setVista({ c: eu, z: Math.max(v.z, 16) }) : undefined);

  // Agrupamento (CRM-G06): no zoom afastado, pinos vizinhos viram um grupo com a contagem (mapa-agrupar.ts, o mesmo do mapa vetorial).
  const { soltos, grupos } = useMemo(() => {
    const visiveis: PinoNaTela[] = [];
    pinos.forEach((p, i) => {
      const q = { x: mundoX(p.lng, v.z) - x0, y: mundoY(p.lat, v.z) - y0 };
      if (q.x < -30 || q.y < -40 || q.x > tam.w + 30 || q.y > tam.h + 30) return;
      visiveis.push({ p, i, q });
    });
    return agruparPinos(visiveis, !!agrupar && v.z < ZAGRUPA);
  }, [pinos, agrupar, v.z, x0, y0, tam.w, tam.h]);
  const rastro = trajeto && pinos.length > 1 ? pinos.map((p) => { const q = aoPx(p); return `${q.x},${q.y}`; }).join(" ") : "";
  const euPx = eu ? aoPx(eu) : null;
  const raioPx = raio ? { ...aoPx(raio), r: raio.m / mPorPx(raio.lat, v.z) } : null;

  return (
    <div
      ref={caixa}
      className={`mapa${aoClicar ? " clicavel" : ""}`}
      style={{ height: altura }}
      role="group"
      aria-label={rotulo}
      data-testid="mapa"
      data-zoom={v.z}
      onPointerDown={(e) => {
        if ((e.target as HTMLElement).closest("button, a")) return;
        arrasto.current = { x: e.clientX, y: e.clientY, moveu: false, id: e.pointerId };
        e.currentTarget.setPointerCapture(e.pointerId);
      }}
      onPointerMove={(e) => {
        const a = arrasto.current;
        if (!a) return;
        const dx = e.clientX - a.x;
        const dy = e.clientY - a.y;
        if (!a.moveu && Math.hypot(dx, dy) < 5) return;
        a.moveu = true;
        a.x = e.clientX;
        a.y = e.clientY;
        mover(emCss(dx), emCss(dy)); // A-01: o ponteiro vem em px da tela; o mapa é desenhado em px de CSS
      }}
      onPointerUp={(e) => {
        const a = arrasto.current;
        arrasto.current = null;
        if (!a || a.moveu || !aoClicar) return;
        const r = e.currentTarget.getBoundingClientRect();
        aoClicar({ lat: latDe(y0 + emCss(e.clientY - r.top), v.z), lng: lngDe(x0 + emCss(e.clientX - r.left), v.z) });
      }}
      onPointerCancel={() => (arrasto.current = null)}
    >
      <div className="mapa-pecas" aria-hidden="true">
        {pecas.map((p) => (
          <img key={p.k} src={p.src} alt="" width={TILE} height={TILE} draggable={false} decoding="async" referrerPolicy="origin" style={{ transform: `translate(${p.x}px, ${p.y}px)` }} onError={() => setSemPecas((n) => n + 1)} />
        ))}
      </div>
      <svg className="mapa-sv" width={tam.w} height={tam.h} aria-hidden="true">
        {raioPx && <circle className="mapa-raio" cx={raioPx.x} cy={raioPx.y} r={Math.max(4, raioPx.r)} />}
        {rastro && <polyline className="mapa-trajeto" points={rastro} />}
      </svg>
      {soltos.map(({ p, i, q }) => (
        <button key={p.id} type="button" className={`mapa-pino ${p.tom ?? ""}${p.sel ? " sel" : ""}`} style={{ transform: `translate(${q.x}px, ${q.y}px) rotate(-45deg)` }} aria-label={p.titulo ?? `Parada ${p.rotulo ?? i + 1}`} aria-pressed={p.sel === undefined ? undefined : p.sel} onClick={() => aoTocarPino?.(p.id)} tabIndex={aoTocarPino ? 0 : -1}>
          <span>{p.rotulo ?? i + 1}</span>
        </button>
      ))}
      {grupos.map((g) => (
        <button key={`g${g.k}`} type="button" className="mapa-grupo" style={{ transform: `translate(${g.x}px, ${g.y}px)` }} aria-label={`${g.n} pontos juntos: aproximar`} data-testid="mapa-grupo" onClick={() => setVista({ c: { lat: g.lat, lng: g.lng }, z: Math.min(ZMAX, v.z + 2) })}>
          {g.n}
        </button>
      ))}
      {euPx && <span className="mapa-eu" style={{ transform: `translate(${euPx.x}px, ${euPx.y}px)` }} title="Você" role="img" aria-label="Você está aqui" />}
      {semPecas >= Math.max(1, pecas.length - 1) && (
        <div className="mapa-off" role="status">
          <WifiSlash className="ic" />
          <span>Mapa indisponível sem conexão. A lista e o check-in continuam disponíveis.</span>
        </div>
      )}
      <div className="mapa-ctl">
        <button type="button" aria-label="Aproximar" onClick={() => zoom(1)}><Plus className="ic" /></button>
        <button type="button" aria-label="Afastar" onClick={() => zoom(-1)}><Minus className="ic" /></button>
        {aoCentralizarEu && (
          <button type="button" aria-label="Centralizar na minha posição" onClick={() => { aoCentralizarEu(); centralizar(); }}><Crosshair className="ic" /></button>
        )}
      </div>
      <span className="mapa-attr">{atribuicao}</span>
    </div>
  );
}
