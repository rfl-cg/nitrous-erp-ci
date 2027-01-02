// ALT-01b: a fonte do chip «Alternativas com saldo» no campo: o servidor (saldo fresco) e, sem rede, o catálogo do aparelho.
import { useCallback } from "react";
import { hojeISO } from "../../lib/datas";
import type { Escopo } from "../../lib/offline/armazem";
import { itensEmMemoria, metaCatalogo } from "../../lib/offline/catalogo";
import { ehErroDeRede, falhouUmRecurso } from "../../lib/offline/rede";
import { api } from "../../lib/session";
import { alternativasDoAparelho, procurarAlternativa } from "./alternativas-regras";
import { consultarCatalogo } from "./catalogo-local";

export async function alternativasDoCampo(e: Escopo, itemId: string, quantidade: number) {
  try {
    return await api.call(api.client.GET("/produtos/{id}/alternativas-com-saldo", { params: { path: { id: itemId }, query: { quantidade: String(quantidade) } } }));
  } catch (x) {
    if (!ehErroDeRede(x)) throw x;
    void falhouUmRecurso();
    if (!(await metaCatalogo(e).ler())) throw x;
    return alternativasDoAparelho(await itensEmMemoria(e), itemId, quantidade, hojeISO(), e.loja_id);
  }
}

export const AVISO_FORA_DO_CATALOGO = "Este produto não está no seu catálogo.";

/** O produto do catálogo que abre a folha do alternativo escolhido (pelo id; `undefined` se a pessoa não o vê). */
export const useAbrirAlternativa = (e: Escopo | undefined) =>
  useCallback(
    async (alternativoId: string, codigo: string) => {
      if (!e) return undefined;
      // melhor-esforço: sem armazém no aparelho, a procura segue só no servidor
      const aparelho = await itensEmMemoria(e).catch(() => []);
      const achado = await procurarAlternativa(aparelho, (page) => consultarCatalogo(e, { q: codigo, page, per_page: 500 }), alternativoId);
      return achado && { item: achado.item, variacaoId: achado.variacao?.item_id };
    },
    [e],
  );
