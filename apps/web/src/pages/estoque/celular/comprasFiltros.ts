// Estado de filtros e leitura de parâmetros de endereço da lista de compras no celular (CEL-10).
import type { Tom } from "../../../ui/celular/Linha";
import { dataBRd, periodoDoMes, type Periodo } from "../comum";

/** A cor da situação (escolhida nas configurações) nos cinco tons da linha do celular. */
export const TOM_SITUACAO: Record<string, Tom> = {
  azul: "info",
  verde: "sucesso",
  amarelo: "aviso",
  laranja: "aviso",
  vermelho: "perigo",
};

export type EstadoListaCompras = {
  periodo: Periodo;
  q: string;
  sit: string;
  cc: string;
  soAtrasadas: boolean;
  produto: { id: string; nome: string } | null;
  loja: string;
};

const ISO_DIA = /^\d{4}-\d{2}-\d{2}$/;

/** Lê período, loja e filtros do endereço (?de=&ate=&loja=&q=&sit=&cc=&atrasadas=). */
export function estadoInicialCompras(atrasadas: boolean, searchStr = window.location.search): EstadoListaCompras {
  const sp = new URLSearchParams(searchStr);
  const de = sp.get("de") ?? "";
  const ate = sp.get("ate") ?? "";
  const periodo: Periodo =
    ISO_DIA.test(de) && ISO_DIA.test(ate)
      ? { de, ate, rotulo: `${dataBRd(de)} a ${dataBRd(ate)}` }
      : de === "" && ate === "" && (sp.has("de") || sp.has("ate"))
        ? { de: "", ate: "", rotulo: "Todo o período" }
        : periodoDoMes();
  return {
    periodo,
    q: sp.get("q") ?? "",
    sit: sp.get("sit") ?? sp.get("situacao_id") ?? "",
    cc: sp.get("cc") ?? sp.get("centro_custo_id") ?? "",
    soAtrasadas: atrasadas || sp.get("atrasadas") === "true" || sp.get("atrasadas") === "1",
    produto: null,
    loja: sp.get("loja") ?? sp.get("loja_id") ?? "",
  };
}

export function filtrosDaListaCompras(e: EstadoListaCompras, busca: string) {
  return {
    q: busca || undefined,
    situacao_id: e.sit || undefined,
    centro_custo_id: e.cc || undefined,
    item_id: e.produto?.id,
    loja_id: e.loja || undefined,
    atrasadas: e.soAtrasadas || undefined,
    de: e.soAtrasadas ? undefined : e.periodo.de || undefined,
    ate: e.soAtrasadas ? undefined : e.periodo.ate || undefined,
  };
}

export function filtrosAtivosCompras(e: EstadoListaCompras): number {
  return (e.cc ? 1 : 0) + (e.produto ? 1 : 0) + (e.loja ? 1 : 0);
}
