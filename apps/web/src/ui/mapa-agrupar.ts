import type { PinoMapa } from "./mapa-tipos";

/** Abaixo deste zoom (escala de peças de 256 px), com `agrupar`, os pinos vizinhos viram grupos (CRM-G06). */
export const ZAGRUPA = 15;
const CELULA = 48;

export type PinoNaTela = { p: PinoMapa; i: number; q: { x: number; y: number } };
export type GrupoMapa = { k: string; n: number; x: number; y: number; lat: number; lng: number };

/**
 * Agrupamento do mapa (CRM-G06), comum aos dois motores (raster e vetorial): os pinos que caem na mesma célula de 48 px viram um grupo no
 * centro deles. Sem `agrupa`, todo pino visível sai solto (como sempre). Quem desenha calcula a posição `q` em pixels de cada pino.
 */
export function agruparPinos(visiveis: PinoNaTela[], agrupa: boolean): { soltos: PinoNaTela[]; grupos: GrupoMapa[] } {
  const soltos: PinoNaTela[] = [];
  const celulas = new Map<string, PinoNaTela[]>();
  for (const x of visiveis) {
    if (!agrupa) {
      soltos.push(x);
      continue;
    }
    const k = `${Math.floor(x.q.x / CELULA)}:${Math.floor(x.q.y / CELULA)}`;
    const l = celulas.get(k);
    if (l) l.push(x);
    else celulas.set(k, [x]);
  }
  const grupos: GrupoMapa[] = [];
  celulas.forEach((l, k) => {
    if (l.length === 1) {
      soltos.push(l[0]!);
      return;
    }
    let sx = 0, sy = 0, sla = 0, sln = 0;
    for (const e of l) {
      sx += e.q.x;
      sy += e.q.y;
      sla += e.p.lat;
      sln += e.p.lng;
    }
    grupos.push({ k, n: l.length, x: sx / l.length, y: sy / l.length, lat: sla / l.length, lng: sln / l.length });
  });
  return { soltos, grupos };
}
