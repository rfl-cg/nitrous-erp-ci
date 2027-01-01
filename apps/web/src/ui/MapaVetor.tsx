import { Crosshair, Minus, Plus } from "@phosphor-icons/react";
import maplibregl from "maplibre-gl";
import { Protocol } from "pmtiles";
import { useEffect, useRef, useState } from "react";
import { agruparPinos, ZAGRUPA } from "./mapa-agrupar";
import { estiloVetor, type DadosGeo, type DadosMapa, type TemaMapa } from "./mapa-estilo";
import type { MapaProps, PinoMapa, PontoMapa } from "./mapa-tipos";
import { reduzMovimento } from "../lib/midia";
import { assinarTamanho, zoomAtual } from "../lib/tamanho-tela";
import "maplibre-gl/dist/maplibre-gl.css";
import "./mapa.css";

// Mapa vetorial (MAPA-01): MapLibre GL sobre um arquivo PMTiles do Brasil (NITROUS_PMTILES_URL, no R2) com o estilo do Nitrous
// (claro e escuro, como o app). Mesma API do mapa raster; este arquivo só é baixado quando há PMTiles (import dinâmico em Mapa.tsx).
// Bibliotecas: maplibre-gl, pmtiles e @protomaps/basemaps (BSD-3-Clause); fontes (Noto Sans, OFL) e sprites em /mapa. Veja THIRD_PARTY_NOTICES.md.

// o protocolo pmtiles:// é global do MapLibre: registra uma vez só
let protocoloPronto = false;
function registrarProtocolo() {
  if (protocoloPronto) return;
  maplibregl.addProtocol("pmtiles", new Protocol().tile);
  protocoloPronto = true;
}

const CENTRO_PADRAO: [number, number] = [-38.5014, -12.9714];
/** Com o «Tamanho da tela» (A-01, `zoom` no <html>) o canvas é esticado pelo navegador: o MapLibre desenha na resolução ampliada para não borrar. O ponteiro ele já corrige sozinho. */
const razaoPixel = () => (window.devicePixelRatio || 1) * zoomAtual();
const temaAtual = (): TemaMapa => (document.documentElement.dataset.theme === "dark" ? "dark" : "light");

const vazio = (): DadosGeo => ({ type: "FeatureCollection", features: [] });

function circulo(c: PontoMapa & { m: number }): DadosGeo {
  const dLat = c.m / 111320;
  const dLng = c.m / (111320 * Math.max(0.01, Math.cos((c.lat * Math.PI) / 180)));
  const anel: [number, number][] = [];
  for (let i = 0; i <= 64; i++) {
    const a = (i / 64) * 2 * Math.PI;
    anel.push([c.lng + dLng * Math.cos(a), c.lat + dLat * Math.sin(a)]);
  }
  return { type: "FeatureCollection", features: [{ type: "Feature", properties: {}, geometry: { type: "Polygon", coordinates: [anel] } }] };
}

function elementoPino(p: PinoMapa, i: number, aoTocar: (id: string) => void, interativo: boolean): HTMLElement {
  const raiz = document.createElement("div");
  raiz.className = "mapa-pino-w";
  const b = document.createElement("button");
  b.type = "button";
  b.className = `mapa-pino ${p.tom ?? ""}${p.sel ? " sel" : ""}`;
  b.setAttribute("aria-label", p.titulo ?? `Parada ${p.rotulo ?? i + 1}`);
  if (p.sel !== undefined) b.setAttribute("aria-pressed", String(p.sel));
  b.tabIndex = interativo ? 0 : -1;
  const n = document.createElement("span");
  n.textContent = p.rotulo ?? String(i + 1);
  b.appendChild(n);
  b.addEventListener("click", (e) => {
    e.stopPropagation();
    aoTocar(p.id);
  });
  raiz.appendChild(b);
  if (p.eta) {
    const chip = document.createElement("span");
    chip.className = "mapa-eta";
    chip.textContent = p.eta;
    raiz.appendChild(chip);
  }
  return raiz;
}

/** Grupo de pinos vizinhos (CRM-G06): círculo com a contagem; tocar aproxima. */
function elementoGrupo(n: number, aoTocar: () => void): HTMLElement {
  const raiz = document.createElement("div");
  raiz.className = "mapa-pino-w";
  const b = document.createElement("button");
  b.type = "button";
  b.className = "mapa-grupo";
  b.setAttribute("aria-label", `${n} pontos juntos: aproximar`);
  b.setAttribute("data-testid", "mapa-grupo");
  b.textContent = String(n);
  b.addEventListener("click", (e) => {
    e.stopPropagation();
    aoTocar();
  });
  raiz.appendChild(b);
  return raiz;
}

export type MapaVetorProps = MapaProps & { /** Chamado se o mapa vetorial não abrir (sem WebGL, PMTiles fora do ar): a tela volta ao mapa raster. */ aoFalhar: () => void };

export default function MapaVetor({ pinos = [], trajeto = true, linha, eu, raio, altura = 240, pmtilesUrl = "", rotulo = "Mapa da rota", aoClicar, aoTocarPino, agrupar, aoCentralizarEu, aoFalhar }: MapaVetorProps) {
  const caixa = useRef<HTMLDivElement>(null);
  const mapaRef = useRef<maplibregl.Map | null>(null);
  const marcadores = useRef<maplibregl.Marker[]>([]);
  const euMarcador = useRef<maplibregl.Marker | null>(null);
  const pronto = useRef(false);
  const [tema, setTema] = useState<TemaMapa>(temaAtual);
  const [vistaRev, setVistaRev] = useState(0); // muda quando o mapa para de mexer: o agrupamento depende do zoom e do enquadramento
  // o que o mapa precisa ler sem ser recriado
  const clique = useRef<{ lat: number; lng: number } | null>(null);
  const vivo = useRef({ pinos, trajeto, linha, eu, raio, aoClicar, aoTocarPino, aoFalhar });
  vivo.current = { pinos, trajeto, linha, eu, raio, aoClicar, aoTocarPino, aoFalhar };

  // o tema do app (data-theme no <html>) troca o estilo do mapa
  useEffect(() => {
    const obs = new MutationObserver(() => setTema(temaAtual()));
    obs.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    return () => obs.disconnect();
  }, []);

  const dadosAtuais = (): DadosMapa => {
    const v = vivo.current;
    const pontos = v.linha && v.linha.length > 1 ? v.linha : v.trajeto && v.pinos.length > 1 ? v.pinos : [];
    return {
      trajeto: pontos.length > 1 ? { type: "Feature", properties: {}, geometry: { type: "LineString", coordinates: pontos.map((p) => [p.lng, p.lat]) } } : vazio(),
      raio: v.raio ? circulo(v.raio) : vazio(),
    };
  };
  const desenharDados = () => {
    const m = mapaRef.current;
    if (!m) return;
    const d = dadosAtuais();
    (m.getSource("trajeto") as maplibregl.GeoJSONSource | undefined)?.setData(d.trajeto);
    (m.getSource("raio") as maplibregl.GeoJSONSource | undefined)?.setData(d.raio);
  };

  // criação do mapa (uma vez por arquivo PMTiles)
  useEffect(() => {
    const el = caixa.current;
    if (!el) return;
    let falhou = false;
    const falhar = () => {
      if (falhou) return;
      falhou = true;
      vivo.current.aoFalhar();
    };
    let mapa: maplibregl.Map;
    try {
      registrarProtocolo();
      const reduzir = reduzMovimento();
      mapa = new maplibregl.Map({
        container: el,
        style: estiloVetor(temaAtual(), pmtilesUrl, window.location.origin, dadosAtuais()),
        center: CENTRO_PADRAO,
        zoom: 11,
        minZoom: 2,
        maxZoom: 19,
        fadeDuration: reduzir ? 0 : 150,
        pixelRatio: razaoPixel(),
        attributionControl: { compact: false },
        cooperativeGestures: true, // a página continua rolando com um dedo (celular) e sem Ctrl (computador)
        dragRotate: false,
        pitchWithRotate: false,
        touchPitch: false,
        maxPitch: 0,
        locale: {
          "CooperativeGesturesHandler.WindowsHelpText": "Use Ctrl + rolagem para ampliar o mapa",
          "CooperativeGesturesHandler.MacHelpText": "Use ⌘ + rolagem para ampliar o mapa",
          "CooperativeGesturesHandler.MobileHelpText": "Use dois dedos para mover o mapa",
          "AttributionControl.ToggleAttribution": "Mostrar créditos do mapa",
          "AttributionControl.MapFeedback": "Feedback do mapa",
        },
      });
    } catch {
      falhar(); // sem WebGL
      return;
    }
    mapaRef.current = mapa;
    const pararTamanho = assinarTamanho(() => mapa.setPixelRatio(razaoPixel()));
    mapa.touchZoomRotate.disableRotation();
    pronto.current = false;
    mapa.on("style.load", desenharDados);
    mapa.on("load", () => {
      pronto.current = true;
      desenharDados();
      enquadrar(false);
    });
    mapa.on("error", (e) => {
      // PMTiles que não abre ou WebGL que falha antes de o mapa existir: volta ao raster (erro de fonte ou de peça solta não conta)
      if (!pronto.current && /pmtiles|webgl/i.test(String(e?.error?.message ?? ""))) falhar();
    });
    // mapa que não termina de carregar (rede lenta, arquivo travado): depois de 8 s a tela volta ao raster
    const limite = window.setTimeout(() => {
      if (!pronto.current) falhar();
    }, 8000);
    mapa.on("moveend", () => setVistaRev((n) => n + 1));
    const ajustarZoom = () => el.parentElement?.setAttribute("data-zoom", String(Math.round(mapa.getZoom()) + 1)); // mesma escala do mapa raster (peças de 256 px)
    mapa.on("zoomend", ajustarZoom);
    mapa.on("load", ajustarZoom);
    mapa.on("click", (e) => {
      const alvo = e.originalEvent?.target as HTMLElement | null;
      if (alvo?.closest(".mapa-pino, .mapa-grupo, .mapa-ctl")) return;
      if (!vivo.current.aoClicar) return;
      clique.current = { lat: e.lngLat.lat, lng: e.lngLat.lng };
      vivo.current.aoClicar(clique.current);
    });
    return () => {
      window.clearTimeout(limite);
      pararTamanho();
      marcadores.current.forEach((m) => m.remove());
      marcadores.current = [];
      euMarcador.current?.remove();
      euMarcador.current = null;
      mapa.remove();
      mapaRef.current = null;
    };
  }, [pmtilesUrl]); // eslint-disable-line react-hooks/exhaustive-deps -- o mapa nasce uma vez por arquivo PMTiles; o resto vem de vivo.current

  // tema: troca o estilo; os dados do trajeto voltam no style.load
  const primeiroTema = useRef(true);
  useEffect(() => {
    if (primeiroTema.current) {
      primeiroTema.current = false;
      return;
    }
    mapaRef.current?.setStyle(estiloVetor(tema, pmtilesUrl, window.location.origin, dadosAtuais()));
  }, [tema, pmtilesUrl]);

  function enquadrar(animar: boolean) {
    const m = mapaRef.current;
    if (!m) return;
    const v = vivo.current;
    const opts = { animate: animar && !reduzMovimento(), duration: 600 };
    if (v.pinos.length === 0) m.easeTo({ center: CENTRO_PADRAO, zoom: 11, ...opts });
    else if (v.pinos.length === 1) m.easeTo({ center: [v.pinos[0]!.lng, v.pinos[0]!.lat], zoom: 15, ...opts });
    else {
      const b = new maplibregl.LngLatBounds();
      v.pinos.forEach((p) => b.extend([p.lng, p.lat]));
      const folga = (caixa.current?.clientWidth ?? 400) < 500 ? { top: 50, bottom: 50, left: 40, right: 50 } : { top: 60, bottom: 60, left: 60, right: 60 };
      m.fitBounds(b, { padding: folga, maxZoom: 16, ...opts });
    }
  }

  // pinos e enquadramento: recomeçam quando muda o conjunto de pontos (não a cada pino que muda de cor)
  const chavePontos = pinos.map((p) => `${p.id}:${p.lat.toFixed(5)},${p.lng.toFixed(5)}`).join("|");
  useEffect(() => {
    // O pino marcado à mão fica sob o ponteiro. GPS e mudanças externas continuam enquadrando.
    const ponto = clique.current;
    const { pinos } = vivo.current;
    clique.current = null;
    if (ponto && pinos.length === 1 && pinos[0]?.lat === ponto.lat && pinos[0].lng === ponto.lng) return;
    if (pronto.current) enquadrar(true);
  }, [chavePontos]);

  const chaveMarcas = pinos.map((p) => `${p.id}:${p.lat},${p.lng}:${p.rotulo ?? ""}:${p.tom ?? ""}:${p.eta ?? ""}:${p.titulo ?? ""}:${p.sel ?? ""}`).join("|");
  useEffect(() => {
    const m = mapaRef.current;
    if (!m) return;
    marcadores.current.forEach((x) => x.remove());
    // Agrupamento (CRM-G06, mapa-agrupar.ts: o mesmo do raster): no zoom afastado, pinos vizinhos viram um grupo com a contagem.
    // O zoom usa a escala do raster (peças de 256 px): o do MapLibre mais um.
    const w = m.getContainer().clientWidth;
    const h = m.getContainer().clientHeight;
    const visiveis = pinos
      .map((p, i) => ({ p, i, q: m.project([p.lng, p.lat]) }))
      .filter(({ q }) => !agrupar || (q.x >= -30 && q.y >= -40 && q.x <= w + 30 && q.y <= h + 30));
    const { soltos, grupos } = agruparPinos(visiveis, !!agrupar && m.getZoom() + 1 < ZAGRUPA);
    marcadores.current = [
      ...soltos.map(({ p, i }) =>
        new maplibregl.Marker({ element: elementoPino(p, i, (id) => vivo.current.aoTocarPino?.(id), !!aoTocarPino), anchor: "top-left" }).setLngLat([p.lng, p.lat]).addTo(m),
      ),
      ...grupos.map((g) =>
        new maplibregl.Marker({ element: elementoGrupo(g.n, () => m.easeTo({ center: [g.lng, g.lat], zoom: Math.min(19, m.getZoom() + 2), duration: reduzMovimento() ? 0 : 250 })), anchor: "top-left" }).setLngLat([g.lng, g.lat]).addTo(m),
      ),
    ];
  }, [chaveMarcas, !!aoTocarPino, pmtilesUrl, agrupar, agrupar ? vistaRev : 0]); // eslint-disable-line react-hooks/exhaustive-deps -- chaveMarcas resume os pinos; recria os marcadores só quando eles (ou o agrupamento) mudam

  useEffect(() => {
    const m = mapaRef.current;
    if (!m) return;
    if (!eu) {
      euMarcador.current?.remove();
      euMarcador.current = null;
      return;
    }
    if (!euMarcador.current) {
      const s = document.createElement("span");
      s.className = "mapa-eu-v";
      s.title = "Você";
      s.setAttribute("role", "img");
      s.setAttribute("aria-label", "Você está aqui");
      euMarcador.current = new maplibregl.Marker({ element: s, anchor: "center" }).setLngLat([eu.lng, eu.lat]).addTo(m);
    } else euMarcador.current.setLngLat([eu.lng, eu.lat]);
  }, [eu?.lat, eu?.lng, pmtilesUrl]); // eslint-disable-line react-hooks/exhaustive-deps -- depende só das coordenadas de «eu», não do objeto

  useEffect(desenharDados, [trajeto, linha, raio?.lat, raio?.lng, raio?.m, chavePontos]);

  const mover = (d: 1 | -1) => mapaRef.current?.easeTo({ zoom: mapaRef.current.getZoom() + d, duration: reduzMovimento() ? 0 : 250 });
  const centralizar = () => {
    const m = mapaRef.current;
    if (eu && m) m.easeTo({ center: [eu.lng, eu.lat], zoom: Math.max(m.getZoom(), 15), duration: reduzMovimento() ? 0 : 500 });
  };

  return (
    <div className={`mapa mapa-v${aoClicar ? " clicavel" : ""}`} style={{ height: altura }} role="group" aria-label={rotulo} data-testid="mapa" data-motor="vetor">
      <div ref={caixa} className="mapa-v-tela" />
      <div className="mapa-ctl">
        <button type="button" aria-label="Aproximar" onClick={() => mover(1)}><Plus className="ic" /></button>
        <button type="button" aria-label="Afastar" onClick={() => mover(-1)}><Minus className="ic" /></button>
        {aoCentralizarEu && (
          <button type="button" aria-label="Centralizar na minha posição" onClick={() => { aoCentralizarEu(); centralizar(); }}><Crosshair className="ic" /></button>
        )}
      </div>
    </div>
  );
}
