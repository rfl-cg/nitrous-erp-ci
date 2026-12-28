// Regras, consultas e ações compartilhadas de Comissões e Fechamentos (computador, tablet e celular — CEL-08).
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { salvarCsv } from "../../lib/csv";
import { useEstadoDaTela } from "../../lib/estado-da-tela";
import { msgErroSimples } from "../../lib/erro";
import { brl, plural } from "../../lib/format";
import { virgula } from "../../lib/numeros";
import { api } from "../../lib/session";
import { useConfirm, useToast } from "../../ui/ui";
import { dataBRd } from "./comum";

export type RelatorioComissoes = Schemas["RelatorioComissoes"];
export type PreviaFechamento = Schemas["PreviaFechamento"];
export type FechamentoComissao = Schemas["FechamentoComissao"];
export type FiltroRelatorioComissoes = { de: string; ate: string; vendedor: string; loja: string };
export type FiltroFechamentoComissoes = { de: string; ate: string; vendedor: string };

export const LIBERACAO_COMISSAO = { integral: "Integral (na venda)", parcial: "Ao receber" } as const;
export const PAGAMENTO_COMISSAO = { em_aberto: "A pagar", parcial: "Pago em parte", pago: "Pago", cancelado: "Cancelada" } as const;
export const SITUACAO_FECHAMENTO = { fechar: "Gera conta a pagar", sem_saldo: "Sem saldo", ja_fechado: "Já fechado", vazio: "Nenhuma comissão a fechar" } as const;

export function exportarCSVComissoes(r: RelatorioComissoes) {
  const linhas: string[][] = [["Vendedor", "Liberação", "% comissão", "Tipo", "Data", "Nº venda", "Cliente", "Loja", "Total", "Recebido", "Base", "Comissão"]];
  for (const v of r.vendedores) {
    for (const x of v.vendas ?? []) linhas.push([v.nome, LIBERACAO_COMISSAO[v.liberacao], virgula(v.percentual), "Venda", dataBRd(x.data), String(x.numero_venda), x.cliente_nome, x.loja_nome, virgula(x.total), virgula(x.recebido), virgula(x.base), virgula(x.comissao)]);
    for (const d of v.devolucoes ?? []) linhas.push([v.nome, LIBERACAO_COMISSAO[v.liberacao], virgula(v.percentual), d.tipo === "troca" ? "Troca" : "Devolução", dataBRd(d.data), String(d.numero_venda), d.cliente_nome, d.loja_nome, virgula(d.valor), "", virgula(d.base), virgula(d.comissao)]);
    linhas.push([`Total de ${v.nome}`, "", "", "", "", "", "", "", "", "", virgula(v.base), virgula(v.comissao)]);
  }
  linhas.push(["Total geral", "", "", "", "", "", "", "", "", "", virgula(r.total_base), virgula(r.total_comissao)]);
  salvarCsv(linhas, `comissoes-${r.de}-a-${r.ate}.csv`);
}

export function useComissoesRelatorioQuery(f: FiltroRelatorioComissoes) {
  return useQuery({
    queryKey: ["/vendas/comissoes", f],
    queryFn: () => api.call(api.client.GET("/vendas/comissoes", { params: { query: { de: f.de || undefined, ate: f.ate || undefined, vendedor_id: f.vendedor || undefined, loja_id: f.loja || undefined } } })),
    placeholderData: keepPreviousData,
  });
}

export function useComissoesFechamentosQuery() {
  return useQuery({
    queryKey: ["/vendas/comissoes/fechamentos"],
    queryFn: () => api.call(api.client.GET("/vendas/comissoes/fechamentos", { params: { query: { situacao: "todos" } } })),
  });
}

export function usePreviaFechamentoQuery(f: FiltroFechamentoComissoes, ativo: boolean) {
  return useQuery({
    queryKey: ["/vendas/comissoes/fechamento/previa", f],
    queryFn: () => api.call(api.client.GET("/vendas/comissoes/fechamento/previa", { params: { query: { de: f.de, ate: f.ate, vendedor_id: f.vendedor || undefined } } })),
    enabled: ativo,
    gcTime: 0,
  });
}

export function useAcoesFechamentoComissoes(f: FiltroFechamentoComissoes, onFechou: () => void) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [salvando, setSalvando] = useEstadoDaTela("fechamento:salvando", false);

  const recarregar = () => {
    for (const k of ["/vendas/comissoes/fechamentos", "/vendas/comissoes/fechamento/previa", "/vendas/comissoes"]) qc.invalidateQueries({ queryKey: [k] });
  };

  const confirmar = async (p: PreviaFechamento) => {
    setSalvando(true);
    try {
      const ids = p.vendedores.filter((v) => v.situacao === "fechar" || (v.situacao === "sem_saldo" && (v.vendas.length > 0 || v.devolucoes.length > 0))).map((v) => v.vendedor_id);
      const r = await api.call(api.client.POST("/vendas/comissoes/fechamento", { body: { de: f.de, ate: f.ate, vendedor_ids: ids } }));
      recarregar();
      onFechou();
      toast(r.fechamentos.length > 0 ? `${r.fechamentos.length} ${plural(r.fechamentos.length, "conta a pagar gerada", "contas a pagar geradas")}: ${brl(r.total)}` : `${r.saldos_gerados} ${plural(r.saldos_gerados, "saldo a descontar registrado", "saldos a descontar registrados")} para o próximo fechamento`);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível fechar as comissões"), "erro");
    } finally {
      setSalvando(false);
    }
  };

  const desfazer = async (x: FechamentoComissao) => {
    if (!(await confirm(`Desfazer o fechamento de ${x.vendedor_nome}?`, `A conta a pagar nº ${x.lancamento_numero} (${brl(x.total)}) será cancelada e as vendas poderão ser fechadas novamente. Nada é excluído.`, "Desfazer fechamento", true))) return;
    try {
      await api.call(api.client.POST("/vendas/comissoes/fechamentos/{id}/desfazer", { params: { path: { id: x.id } } }));
      recarregar();
      toast("Fechamento desfeito");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível desfazer"), "erro");
    }
  };

  return { salvando, confirmar, desfazer, node };
}
