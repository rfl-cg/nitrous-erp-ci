// ALT-01b: a fonte do chip «Alternativas com saldo» no campo: o servidor (saldo fresco) e, sem rede, o catálogo do aparelho.
import { useCallback } from "react";
import { hojeISO } from "../../lib/datas";
import type { Escopo } from "../../lib/offline/armazem";
import { itensEmMemoria, metaCatalogo } from "../../lib/offline/catalogo";
import { ehErroDeRede, marcarFalha } from "../../lib/offline/rede";
import { api } from "../../lib/session";
import { alternativasDoAparelho, acharNoCatalogo } from "./alternativas-regras";
import { consultarCatalogo } from "./catalogo-local";

export async function alternativasDoCampo(e: Escopo, itemId: string, quantidade: number) {
  try {
    return await api.call(api.client.GET("/produtos/{id}/alternativas-com-saldo", { params: { path: { id: itemId }, query: { quantidade: String(quantidade) } } }));
  } catch (x) {
    if (!ehErroDeRede(x)) throw x;
    marcarFalha();
    if (!(await metaCatalogo(e).ler())) throw x;
    return alternativasDoAparelho(await itensEmMemoria(e), itemId, quantidade, hojeISO(), e.loja_id);
  }
}

/** O produto do catálogo que abre a folha do alternativo escolhido (procura pelo código; `undefined` se a pessoa não o vê). */
export const useAbrirAlternativa = (e: Escopo | undefined) =>
  useCallback(
    async (alternativoId: string, codigo: string) => {
      if (!e) return undefined;
      const r = await consultarCatalogo(e, { q: codigo, per_page: 100 });
      const achado = acharNoCatalogo(r.items, alternativoId);
      return achado && { item: achado.item, variacaoId: achado.variacao?.item_id };
    },
    [e],
  );
