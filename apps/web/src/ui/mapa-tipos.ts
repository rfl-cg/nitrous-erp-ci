export type PinoMapa = {
  id: string;
  lat: number;
  lng: number;
  rotulo?: string;
  tom?: "feito" | "agora" | "cont" | "novo" | "risco" | "buraco";
  titulo?: string;
  /** Marcado (ex.: escolhido para agendar). */
  sel?: boolean;
  /** Horário previsto de chegada («09:40»), desenhado ao lado do pino no mapa vetorial (MAPA-01). */
  eta?: string;
};
export type PontoMapa = { lat: number; lng: number };

export type MapaProps = {
  pinos?: PinoMapa[];
  /** Liga os pinos na ordem em que vêm. */
  trajeto?: boolean;
  /** Geometria real do trajeto (pelas ruas); sem ela o trajeto liga os pinos em linha reta. Só o mapa vetorial a desenha. */
  linha?: PontoMapa[];
  /** Onde a pessoa está agora (só aparece na tela: nunca é enviado). */
  eu?: PontoMapa | null;
  /** Um círculo (em metros) ao redor de um ponto: o raio do check-in. */
  raio?: (PontoMapa & { m: number }) | null;
  altura?: number;
  /** Modelo do endereço das peças raster, com {z}/{x}/{y} (vem de /rotas-visita/config). Usado quando não há PMTiles. */
  tilesUrl: string;
  atribuicao: string;
  /** Endereço do arquivo PMTiles do Brasil (NITROUS_PMTILES_URL, vem de /rotas-visita/config). Vazio = mapa raster como sempre. */
  pmtilesUrl?: string;
  rotulo?: string;
  /** Clicar no mapa (sem arrastar) devolve o ponto: marcar a posição de um cliente. */
  aoClicar?: (p: PontoMapa) => void;
  aoTocarPino?: (id: string) => void;
  /** Agrupa pinos vizinhos num círculo com a contagem quando o zoom está afastado (CRM-G06); tocar no grupo aproxima. */
  agrupar?: boolean;
  /** Mostra o botão «Centralizar em mim» (a tela pede a posição). */
  aoCentralizarEu?: () => void;
};
