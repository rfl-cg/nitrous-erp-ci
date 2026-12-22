import type { Schemas } from "@nitrous/api-client";
import { Mapa, type PinoMapa } from "../../ui/Mapa";

type Carga = Schemas["CargaEntrega"];

/** O mapa da carga (ENT-03): a loja, as paradas numeradas como na lista e a linha da rota. Carregado sob demanda. */
export default function RotaCargaMapa({ carga, tilesUrl, pmtilesUrl, atribuicao, altura = 260, aoTocarParada }: { carga: Carga; tilesUrl: string; pmtilesUrl?: string; atribuicao: string; altura?: number; aoTocarParada?: (id: string) => void }) {
  const proxima = carga.paradas.find((p) => p.status !== "entregue" && p.status !== "nao_entregue");
  const pinos: PinoMapa[] = [];
  if (carga.rota?.origem_lat != null && carga.rota.origem_lng != null) pinos.push({ id: "loja", lat: carga.rota.origem_lat, lng: carga.rota.origem_lng, rotulo: "L", tom: "novo", titulo: "Loja: de onde a carga sai" });
  carga.paradas.forEach((p, n) => {
    if (p.rota_lat == null || p.rota_lng == null) return;
    pinos.push({ id: p.id, lat: p.rota_lat, lng: p.rota_lng, rotulo: String(n + 1), titulo: `Parada ${n + 1}: ${p.cliente_nome}`, tom: p.status === "entregue" ? "feito" : p.status === "nao_entregue" ? "cont" : p === proxima ? "agora" : undefined });
  });
  if (pinos.length === 0) return null;
  return (
    <div className="ent-rota-mapa" data-testid="entrega-mapa" data-pinos={pinos.length}>
      <Mapa pinos={pinos} trajeto altura={altura} tilesUrl={tilesUrl} pmtilesUrl={pmtilesUrl} atribuicao={atribuicao} rotulo={`Mapa da rota da carga nº ${carga.numero}`} aoTocarPino={aoTocarParada} />
    </div>
  );
}
