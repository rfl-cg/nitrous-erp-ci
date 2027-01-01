import { useQuery } from "@tanstack/react-query";
import { api } from "../../lib/session";
import { fmtHora } from "../../lib/datas";
import { ErroOpcoes } from "../../ui/ErroCarregar";

/** Modelo das peças e crédito do mapa das entregas (vêm de /entregas/config, para quem só vê as entregas também). */
export const useMapaEntregas = (ativo = true) =>
  useQuery({ queryKey: ["/entregas/config"], enabled: ativo, staleTime: 5 * 60_000, queryFn: () => api.call(api.client.GET("/entregas/config")) });

/** O modelo do mapa não carregou (TD-ERRO-LISTAS-b): sem isto a carga aparecia sem o mapa, sem dizer por quê. Mesmo texto no Vendas e no Modo entregador. */
export function ErroMapaEntregas({ mapa }: { mapa: ReturnType<typeof useMapaEntregas> }) {
  return <ErroOpcoes q={mapa} oque="o mapa da rota" />;
}

export const duracao = (min: number) => (min < 60 ? `${min} min` : `${Math.floor(min / 60)} h ${String(min % 60).padStart(2, "0")} min`);

/** «chega ~14:20» (com a hora da saída) ou «chega ~25 min após a saída» (antes de sair). */
export function chegadaTexto(saiuEm: string | null | undefined, eta: number | null | undefined): string {
  if (eta == null) return "";
  if (saiuEm) {
    const h = fmtHora(new Date(saiuEm).getTime() + eta * 60_000);
    return `chegada ~${h}`;
  }
  return eta === 0 ? "primeira parada" : `chegada ~${duracao(eta)} após a saída`;
}
