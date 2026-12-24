import { Component, lazy, Suspense, useState, type ReactNode } from "react";
import { MapaRaster } from "./MapaRaster";
import type { MapaProps } from "./mapa-tipos";
import "./mapa.css";

export type { MapaProps, PinoMapa, PontoMapa } from "./mapa-tipos";

// Mapa do app (MAPA-01). Com NITROUS_PMTILES_URL (pmtilesUrl) e WebGL, é o mapa vetorial do Nitrous (MapLibre + PMTiles, MapaVetor.tsx);
// sem eles, ou se ele não abrir, é o mapa raster de sempre (MapaRaster.tsx). O MapLibre só é baixado quando o mapa vetorial é usado
// (import dinâmico): o JS inicial do app não muda. Mesma API para todas as telas (rotas de visita, entregas, CRM, prospecção).

const MapaVetor = lazy(() => import("./MapaVetor"));

let webgl: boolean | undefined;
/** O MapLibre 5 precisa de WebGL 2. */
function temWebGL(): boolean {
  if (webgl === undefined) {
    try {
      webgl = !!document.createElement("canvas").getContext("webgl2");
    } catch {
      webgl = false;
    }
  }
  return webgl;
}

/** Se o chunk do MapLibre não carregar (sem rede, versão nova no ar), o mapa raster assume em vez de a tela quebrar. */
class SeFalhar extends Component<{ plano: ReactNode; children: ReactNode }, { erro: boolean }> {
  state = { erro: false };
  static getDerivedStateFromError() {
    return { erro: true };
  }
  render() {
    return this.state.erro ? this.props.plano : this.props.children;
  }
}

export function Mapa(props: MapaProps) {
  const [falhou, setFalhou] = useState<string | null>(null);
  const url = props.pmtilesUrl?.trim() ?? "";
  if (!url || falhou === url || !temWebGL()) return <MapaRaster {...props} />;
  return (
    <SeFalhar plano={<MapaRaster {...props} />}>
    <Suspense fallback={<div className="mapa" style={{ height: props.altura ?? 240 }} role="group" aria-label={props.rotulo ?? "Mapa da rota"} data-testid="mapa" aria-busy="true" />}>
      <MapaVetor {...props} pmtilesUrl={url} aoFalhar={() => setFalhou(url)} />
    </Suspense>
    </SeFalhar>
  );
}
