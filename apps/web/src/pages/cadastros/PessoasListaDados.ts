// O que a lista de cadastros do computador (`PessoasLista`) e a do celular (`campo/clientes-lista-celular`) têm em comum:
// os filtros, as ações em lote, a nota de fornecedor e a leitura das visões salvas (CEL-04).
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo } from "react";
import { msgErroSimples } from "../../lib/erro";
import { api, useCan } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { PAPEIS, type TipoPessoaRota } from "./comum";

export const ENTIDADE_ROTA = { clientes: "cliente", fornecedores: "fornecedor", transportadoras: "transportadora" } as const;

export type Filtros = { q: string; tipo_pessoa: string; ativo: string; vendedor_id: string; situacao: string; venda_situacao: string; codigo: string; email: string; telefone: string; cidade: string; uf: string; bairro: string; etiqueta_id: string; campo: string };
export const FILTROS_VAZIOS: Filtros = { q: "", tipo_pessoa: "", ativo: "", vendedor_id: "", situacao: "", venda_situacao: "", codigo: "", email: "", telefone: "", cidade: "", uf: "", bairro: "", etiqueta_id: "", campo: "" };

/** Os filtros de uma visão salva: o que ela não traz volta a vazio. */
export const filtrosDaVisao = (g: Record<string, string>): Filtros => ({ ...FILTROS_VAZIOS, ...Object.fromEntries(Object.keys(FILTROS_VAZIOS).map((k) => [k, g[k] ?? ""])) });

export type Massa = { acao: "ativar" | "inativar" | "excluir" | "trocar_vendedor"; vendedor_id?: string };

/** Ativar, inativar, excluir e trocar o vendedor dos cadastros marcados. */
export function useMassaPessoas(rota: TipoPessoaRota, ids: () => string[], aoTerminar: () => void) {
  const cfg = PAPEIS[rota];
  const qc = useQueryClient();
  const toast = useToast();
  return useMutation({
    mutationFn: (body: Massa) => api.call(api.client.POST(`/${rota}/acoes-em-massa` as "/clientes/acoes-em-massa", { body: { ids: ids(), ...body } })),
    onSuccess: (r, v) => {
      toast(`${r.afetados} ${r.afetados === 1 ? cfg.nome : cfg.plural} ${{ ativar: "ativados", inativar: "inativados", excluir: "excluídos", trocar_vendedor: "com novo vendedor" }[v.acao]}`);
      aoTerminar();
      qc.invalidateQueries({ queryKey: [rota] });
      qc.invalidateQueries({ queryKey: ["total"] });
    },
    onError: (e) => toast(msgErroSimples(e, "Não foi possível concluir."), "erro"),
  });
}

/** Nota de desempenho por fornecedor (FOR-02): id → nota; ausente = sem dados. `undefined`: sem permissão, a coluna não existe. */
export type Notas = Map<string, number | undefined> & { parcial?: boolean };

const useDesempenho = (ids: string[], ligada: boolean) =>
  useQuery({
    queryKey: ["desempenho-fornecedores", 12, ids],
    enabled: ligada,
    staleTime: 60_000,
    placeholderData: keepPreviousData,
    queryFn: () => api.call(api.client.GET("/desempenho-fornecedores", { params: { query: { meses: 12, fornecedor_id: ids } } })),
  });

/** As notas só dos fornecedores pedidos: a nota é calculada para o que está na tela. */
export function useNotasFornecedor(rota: TipoPessoaRota, ids: string[]) {
  const can = useCan();
  const verNota = rota === "fornecedores" && can("estoque.compras.ver");
  // erro-silencioso: devolve a consulta; a lista do computador e a do celular mostram o erro com `ErroOpcoes`
  const desempenho = useDesempenho(ids, verNota && ids.length > 0);
  const notas = useMemo<Notas | undefined>(
    () => (verNota ? Object.assign(new Map((desempenho.data?.items ?? []).map((d) => [d.fornecedor_id, d.nota])), { parcial: !!desempenho.data?.visao_parcial }) : undefined),
    [verNota, desempenho.data],
  );
  return { notas, desempenho };
}
