// Regras compartilhadas do hub e dos grupos de relatórios (computador/tablet e celular).
import { useMemo } from "react";
import { usePrefLocal } from "../../lib/prefs-local";
import { useCan } from "../../lib/session";
import { GRUPOS, useCatalogo, type RelatorioInfo } from "./comum";

/** Nome antigo que a busca do hub ainda encontra (REGRAS-78: «Sobra» passou a «Margem»). */
export const NOME_ANTIGO: Readonly<Record<string, string>> = { sobra: "sobra", lojas: "sobra", "curva-abc-produtos": "sobra", "curva-abc-clientes": "sobra" };

/** Relatórios que já existem em outros módulos: o hub só aponta para eles (nada se move). */
export const JA_DISPONIVEIS = [
  { titulo: "DRE gerencial", texto: "Receitas, custos e despesas por mês, em Financeiro.", to: "/financeiro/dre", perm: "financeiro.relatorios.ver" },
  { titulo: "Fluxo de caixa", texto: "Entradas, saídas e saldo por período, em Financeiro.", to: "/financeiro/fluxo-de-caixa", perm: "financeiro.relatorios.ver" },
  { titulo: "Comissão por venda", texto: "Comissão dos vendedores por período, em Vendas.", to: "/vendas/comissoes", perm: "vendas.comissoes.ver" },
  { titulo: "Movimentações por produto", texto: "Entradas e saídas de estoque, em Estoque.", to: "/estoque/movimentacoes", perm: "estoque.movimentacoes.ver" },
] as const;

const CHAVE_FAVORITOS = "nitrous.relatorios.favoritos";
const FAVORITOS_SUGERIDOS = ["vendas", "estoque-parado", "contas-a-receber", "clientes"];

const validoListaIds = (v: unknown): v is string[] => Array.isArray(v) && v.every((x) => typeof x === "string");

/** Favoritos locais do hub de relatórios (sem migration): cai nos primeiros relatórios acessíveis até o usuário personalizar. */
export function useRelatoriosFavoritos(lista: readonly RelatorioInfo[]) {
  const [salvos, setSalvos] = usePrefLocal<string[] | null>(CHAVE_FAVORITOS, null, (v): v is string[] | null => v === null || validoListaIds(v));
  const idsAtivos = useMemo(() => {
    if (salvos !== null) return salvos.filter((id) => lista.some((r) => r.id === id));
    const sugeridos = FAVORITOS_SUGERIDOS.filter((id) => lista.some((r) => r.id === id));
    if (sugeridos.length > 0) return sugeridos.slice(0, 4);
    return lista.slice(0, 3).map((r) => r.id);
  }, [salvos, lista]);

  const ehFavorito = (id: string) => idsAtivos.includes(id);
  const alternarFavorito = (id: string) => {
    const base = salvos ?? idsAtivos;
    const proximo = base.includes(id) ? base.filter((x) => x !== id) : [id, ...base];
    setSalvos(proximo);
  };
  const favoritos = useMemo(
    () => idsAtivos.map((id) => lista.find((r) => r.id === id)).filter((r): r is RelatorioInfo => !!r),
    [idsAtivos, lista],
  );
  return { favoritos, ehFavorito, alternarFavorito };
}

/** Estado e permissões do hub de relatórios, compartilhados entre computador/tablet e celular. */
export function useHubRelatorios() {
  // erro-silencioso: as duas vistas da tela mostram a falha desta consulta (ErroApoio, ErroOpcoes ou ErroCarregar)
  const cat = useCatalogo();
  const can = useCan();
  const lista = useMemo(() => cat.data ?? [], [cat.data]);
  const fora = useMemo(() => JA_DISPONIVEIS.filter((j) => can(j.perm)), [can]);
  const podeCriar = can("relatorios.personalizados.editar");
  const podeROI = can("relatorios.custos.ver") && (can("relatorios.vendas.ver") || can("relatorios.estoque.ver"));
  const porGrupo = useMemo(
    () => GRUPOS.map((g) => ({ ...g, itens: lista.filter((r) => r.grupo === g.id) })).filter((g) => g.itens.length > 0),
    [lista],
  );
  return { cat, lista, fora, podeCriar, podeROI, porGrupo };
}
