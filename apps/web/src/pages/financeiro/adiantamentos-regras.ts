// Regras e ganchos compartilhados dos adiantamentos a fornecedores (computador, tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { msgErro } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { api, useCan, useMe } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import type { Tom } from "../../ui/celular/Linha";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { useConfirm, useToast } from "../../ui/ui";
import { errosDe, hoje, useFinContas, useFinFormas, type EntidadeSel } from "./comum";
import { useErrosDaTela } from "./formulario-da-tela";

export type Adiantamento = Schemas["Adiantamento"];

export const SITUACAO_ADIANTAMENTO: Record<string, { rotulo: string; tom: Tom }> = {
  ativo: { rotulo: "Com saldo", tom: "sucesso" },
  usado: { rotulo: "Usado", tom: "neutro" },
  estornado: { rotulo: "Estornado", tom: "perigo" },
};

export function useAdiantamentos(protegido = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const { confirm, node } = useConfirm();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const contas = useFinContas();
  // erro-silencioso: devolvida ao chamador; exibida no ErroApoio
  const formas = useFinFormas();
  const [forn, setForn] = useEstadoDaTela<EntidadeSel | null>("fin-adiant:forn", null);
  const [f, setF] = useEstadoDaTela("fin-adiant:form", () => ({ valor: "", conta: "", forma: "", data: hoje(), obs: "" }));
  const [erros, setErros] = useErrosDaTela("fin-adiant");
  const irParaErro = useIrParaErro();
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));
  const intencao = useIntencaoDaTela("fin-adiantamento");
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const lojaId = me.data?.loja_atual?.id;
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));
  const formasOk = (formas.data ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === "pagar"));
  const lista = useListaPaginada(["fin-adiantamentos"], (page, per_page) => api.call(api.client.GET("/financeiro/adiantamentos", { params: { query: { page, per_page } } })));
  const podeAdiantar = can("financeiro.pagar.criar") && can("financeiro.baixar");

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["fin-adiantamentos"] });
    qc.invalidateQueries({ queryKey: ["fin-adiantamento-saldo"] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };

  const enviarSalvar = useAcaoUnicaDaTela("fin-adiant:salvar", async (codigo_gerente?: string): Promise<void> => {
    const conta = f.conta || contasLoja[0]?.id || "";
    const forma = f.forma || formasOk[0]?.id || "";
    // o padrão vem de listas do servidor, que mudam quando são relidas: o que foi enviado fica fixo, e repetir manda o mesmo pedido
    setF((x) => ({ ...x, conta, forma }));
    const body: Schemas["AdiantamentoInput"] = {
      fornecedor_id: forn?.id ?? "",
      valor: f.valor,
      conta_bancaria_id: conta,
      forma_pagamento_id: forma,
      data: f.data,
      observacao: f.obs || undefined,
    };
    await intencao(body, (chave) =>
      api.call(api.client.POST("/financeiro/adiantamentos", { params: { header: cabecalhoIdempotencia(chave) }, body: { ...body, codigo_gerente } })),
    );
    toast("Adiantamento pago: o valor foi convertido em crédito do fornecedor");
    setF({ valor: "", conta: "", forma: "", data: hoje(), obs: "" });
    setForn(null);
    recarregar();
  });

  const salvar = async (): Promise<void> => {
    if (enviarSalvar.ocupado) return;
    setErros({});
    try {
      await comGerente(async (codigo_gerente) => {
        await enviarSalvar.executar(codigo_gerente);
        return true;
      });
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    }
  };

  const enviarEstornar = useAcaoUnicaDaTela("fin-adiant:estornar", async (a: Adiantamento, aoConcluir?: () => void): Promise<void> => {
    try {
      await api.call(api.client.POST("/financeiro/adiantamentos/{id}/estornar", { params: { path: { id: a.id } } }));
      toast("Adiantamento estornado");
      recarregar();
      aoConcluir?.();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });

  const estornar = async (a: Adiantamento, aoConcluir?: () => void): Promise<void> => {
    if (enviarEstornar.ocupado) return;
    const ok = await confirm(
      "Estornar o adiantamento?",
      `O valor (${brl(a.valor)}) retorna à conta ${a.conta_nome} e o crédito do fornecedor é removido. Só é possível enquanto nenhuma conta tiver sido abatida com ele.`,
      "Estornar",
      true,
      "Cancelar",
      protegido,
    );
    if (!ok) return;
    await enviarEstornar.executar(a, aoConcluir);
  };

  return {
    contas,
    formas,
    forn,
    setForn,
    f,
    set,
    erros,
    contasLoja,
    formasOk,
    lista,
    itens: lista.data?.items ?? [],
    podeAdiantar,
    salvar,
    salvando: enviarSalvar.ocupado,
    estornar,
    estornando: enviarEstornar.ocupado,
    confirmNode: node,
    gerenteNode,
  };
}
