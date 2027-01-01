// Regras e ganchos compartilhados das contas fixas (computador, tablet e celular).
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela, useIntencoesDaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { useCentros } from "../../lib/listas-apoio";
import { n2, parseNum } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { useListaPaginada } from "../../lib/useListaPaginada";
import type { Tom } from "../../ui/celular/Linha";
import { useConfirm, useToast } from "../../ui/ui";
import type { ColunaOpcional } from "../../ui/useColunasLista";
import { valorDoRascunho, type RascunhoIA } from "./AdicionarIA";
import { errosDe, hoje, n4, useFinContas, useFinFormas, useFinPlano, useFinTabelasRateio, type EntidadeSel, type EntidadeTipo } from "./comum";
import { conflitoDaJanela, useCampoDaTela, useErrosDaTela } from "./formulario-da-tela";
import type { LinhaRateio } from "./Rateio";

export type Fixa = Schemas["ContaFixa"];

export const UNIDADES_FIXA = [
  { value: "dia", label: "dia(s)" },
  { value: "semana", label: "semana(s)" },
  { value: "mes", label: "mês(es)" },
  { value: "ano", label: "ano(s)" },
];

export const SITUACAO_FIXA: Record<string, { rotulo: string; cor: string; tom: Tom }> = {
  ativa: { rotulo: "Ativa", cor: "verde", tom: "sucesso" },
  pausada: { rotulo: "Pausada", cor: "amarelo", tom: "aviso" },
  encerrada: { rotulo: "Encerrada", cor: "cinza", tom: "neutro" },
};

export type EstadoFixa = {
  id?: string;
  versao?: string;
  descricao: string;
  valor: string;
  desconto: string;
  juros: string;
  entidadeTipo: EntidadeTipo;
  entidade: EntidadeSel | null;
  plano: string;
  centro: string;
  rateio: LinhaRateio[];
  competencia: string;
  forma: string;
  conta: string;
  intervalo: string;
  unidade: string;
  proximo: string;
  dias: string;
  repeticao: string;
  vezes: string;
  ate: string;
  agora: boolean;
  obs: string;
};

export const fixaNova = (): EstadoFixa => ({
  descricao: "",
  valor: "",
  desconto: "",
  juros: "",
  entidadeTipo: "fornecedor",
  entidade: null,
  plano: "",
  centro: "",
  rateio: [],
  competencia: "",
  forma: "",
  conta: "",
  intervalo: "1",
  unidade: "mes",
  proximo: hoje(),
  dias: "5",
  repeticao: "sempre",
  vezes: "",
  ate: "",
  agora: true,
  obs: "",
});

export const fixaParaEdicao = (f: Fixa): EstadoFixa => ({
  id: f.id,
  versao: f.atualizado_em,
  descricao: f.descricao,
  valor: n2(parseNum(f.valor)),
  desconto: parseNum(f.desconto) ? n2(parseNum(f.desconto)) : "",
  juros: parseNum(f.juros) ? n2(parseNum(f.juros)) : "",
  entidadeTipo: f.funcionario_id ? "funcionario" : "fornecedor",
  entidade: f.pessoa_id || f.funcionario_id ? { id: (f.pessoa_id || f.funcionario_id)!, nome: f.entidade_nome, tipo: f.funcionario_id ? "funcionario" : "fornecedor" } : null,
  plano: f.plano_conta_id,
  centro: f.centro_custo_id ?? "",
  rateio: f.rateio.map((r) => ({ plano: r.plano_conta_id, centro: r.centro_custo_id ?? "", percentual: n4(parseNum(r.percentual)) })),
  competencia: f.competencia_fixa ? f.competencia : "",
  forma: f.forma_pagamento_id,
  conta: f.conta_bancaria_id,
  intervalo: String(f.intervalo),
  unidade: f.unidade,
  proximo: f.proximo_vencimento,
  dias: String(f.gerar_dias_antes),
  repeticao: f.repeticao,
  vezes: f.repeticao_vezes ? String(f.repeticao_vezes) : "",
  ate: f.repeticao_ate,
  agora: false,
  obs: f.observacao,
});

export const fixaDeRascunho = (r: RascunhoIA): EstadoFixa => ({
  ...fixaNova(),
  descricao: r.descricao,
  valor: valorDoRascunho(r),
  entidade: r.pessoa ? { id: r.pessoa.id, nome: r.pessoa.nome, tipo: "fornecedor" } : null,
  plano: r.plano?.id ?? "",
  centro: r.centro?.id ?? "",
  forma: r.forma?.id ?? "",
  conta: r.conta?.id ?? "",
  proximo: r.vencimento || hoje(),
});

/** Valor líquido único exibido na linha, na folha e na busca. */
export const valorLiquidoFixa = (f: Pick<Fixa, "valor" | "juros" | "desconto">) => parseNum(f.valor) + parseNum(f.juros) - parseNum(f.desconto);

export const COLUNAS_FIXAS: ColunaOpcional[] = [
  { id: "descricao", label: "Descrição", prioridade: 1 },
  { id: "fornecedor", label: "Fornecedor", prioridade: 2 },
  { id: "plano", label: "Plano de contas", prioridade: 3 },
  { id: "forma", label: "Pagamento", prioridade: 3, desligada: true },
  { id: "conta", label: "Conta bancária", prioridade: 3, desligada: true },
  { id: "repete", label: "Repete", prioridade: 2 },
  { id: "gera", label: "Gera", prioridade: 3 },
  { id: "proximo", label: "Próximo vencimento", prioridade: 1 },
  { id: "valor", label: "Valor", prioridade: 1 },
  { id: "situacao", label: "Situação", prioridade: 1 },
  { id: "loja", label: "Loja", prioridade: 3, desligada: true },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];

export function useContasFixas(protegido = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [q, setQ] = useEstadoDaTela("fin-fixas:q", "");
  const [sit, setSit] = useEstadoDaTela("fin-fixas:sit", "");
  const [edit, setEdit] = useEstadoDaTela<EstadoFixa | null>("fin-fixas:edit", null);
  const lista = useListaPaginada(["fin-fixas", q, sit], (page, per_page) =>
    api.call(api.client.GET("/financeiro/contas-fixas", { params: { query: { q: q || undefined, situacao: (sit || undefined) as never, page, per_page } } })),
  );
  const itens = lista.data?.items ?? [];

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["fin-fixas"] });
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };

  // fechar o detalhe no celular não descarta a chave: não há nada digitado, e quem repete sem resposta não pode gerar outra fatura
  const intencaoGerar = useIntencoesDaTela("fin-fixas:gerar-agora");
  const enviarAcao = useAcaoUnicaDaTela("fin-fixas:acao", async (f: Fixa, que: "pausar" | "reativar" | "gerar-agora", aoConcluir?: () => void): Promise<void> => {
    try {
      if (que === "gerar-agora") {
        await intencaoGerar(f.id)({ id: f.id }, (chave) =>
          api.call(api.client.POST("/financeiro/contas-fixas/{id}/gerar-agora", { params: { path: { id: f.id }, header: cabecalhoIdempotencia(chave) } })),
        );
      } else {
        const path = `/financeiro/contas-fixas/{id}/${que}` as "/financeiro/contas-fixas/{id}/pausar";
        await api.call(api.client.POST(path, { params: { path: { id: f.id } } }));
      }
      toast(que === "pausar" ? "Conta fixa pausada" : que === "reativar" ? "Conta fixa reativada" : "Fatura gerada em Contas a pagar");
      recarregar();
      aoConcluir?.();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const acao = async (f: Fixa, que: "pausar" | "reativar" | "gerar-agora", aoConcluir?: () => void): Promise<void> => {
    if (enviarAcao.ocupado) return;
    if (que === "gerar-agora" && protegido) {
      const ok = await confirm(`Gerar a próxima fatura de "${f.descricao}"?`, "Uma nova conta a pagar será incluída imediatamente com o próximo vencimento.", "Gerar fatura", false, "Cancelar", true);
      if (!ok) return;
    }
    await enviarAcao.executar(f, que, aoConcluir);
  };

  const enviarExcluir = useAcaoUnicaDaTela("fin-fixas:excluir", async (f: Fixa, aoConcluir?: () => void): Promise<void> => {
    try {
      await api.call(api.client.DELETE("/financeiro/contas-fixas/{id}", { params: { path: { id: f.id } } }));
      toast("Conta fixa excluída");
      recarregar();
      aoConcluir?.();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const excluir = async (f: Fixa, aoConcluir?: () => void): Promise<void> => {
    if (enviarExcluir.ocupado) return;
    if (!(await confirm(`Excluir "${f.descricao}"?`, "As faturas já geradas continuam em Contas a pagar.", "Excluir", true, "Cancelar", protegido))) return;
    await enviarExcluir.executar(f, aoConcluir);
  };

  return {
    can,
    q,
    setQ,
    sit,
    setSit,
    edit,
    setEdit,
    lista,
    itens,
    recarregar,
    acao,
    agindo: enviarAcao.ocupado,
    excluir,
    excluindo: enviarExcluir.ocupado,
    editar: (f: Fixa) => setEdit(fixaParaEdicao(f)),
    confirmNode: node,
  };
}

export function useFixaForm(inicial: EstadoFixa, onSaved: () => void, onClose: () => void) {
  const toast = useToast();
  const me = useMe();
  // erro-silencioso: devolvida ao chamador; exibida em ErroApoio
  const plano = useFinPlano();
  // erro-silencioso: devolvida ao chamador; exibida em ErroApoio
  const centros = useCentros();
  // erro-silencioso: devolvida ao chamador; exibida em ErroApoio
  const formas = useFinFormas();
  // erro-silencioso: devolvida ao chamador; exibida em ErroApoio
  const contas = useFinContas();
  // erro-silencioso: devolvida ao chamador; exibida em RateioModal
  const tabelas = useFinTabelasRateio();
  const [rateioAberto, setRateioAberto] = useState(false);
  const chave = `fin-fixas:form:${inicial.id ?? "nova"}`;
  const [f, setF, limparF, sujo] = useCampoDaTela<EstadoFixa>(chave, () => inicial);
  const [erros, setErros, limparErros] = useErrosDaTela(chave);
  const intencao = useIntencaoDaTela(`fin-fixas:criar:${inicial.id ?? "nova"}`);
  const limpar = () => {
    limparF();
    limparErros();
    intencao.limpar();
  };
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const set = <K extends keyof EstadoFixa>(k: K, v: EstadoFixa[K]) => setF((x) => ({ ...x, [k]: v }));
  const lojaId = me.data?.loja_atual?.id;
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));
  const formasPagar = (formas.data ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === "pagar"));

  const salvar = async () => {
    setErros({});
    const forma = f.forma || formasPagar[0]?.id || "";
    const conta = f.conta || contasLoja[0]?.id || "";
    // o padrão vem de listas do servidor, que mudam quando são relidas: o que foi enviado fica fixo, e repetir manda o mesmo pedido
    if (!f.id) setF((x) => ({ ...x, forma, conta }));
    const body: Schemas["ContaFixaInput"] = {
      versao: f.versao,
      descricao: f.descricao,
      valor: f.valor,
      desconto: f.desconto || undefined,
      juros: f.juros || undefined,
      pessoa_id: f.entidade && f.entidade.tipo !== "funcionario" ? f.entidade.id : undefined,
      funcionario_id: f.entidade && f.entidade.tipo === "funcionario" ? f.entidade.id : undefined,
      plano_conta_id: f.rateio.length ? undefined : f.plano || undefined,
      centro_custo_id: f.rateio.length ? undefined : f.centro || undefined,
      rateio: f.rateio.length ? f.rateio.map((r) => ({ plano_conta_id: r.plano, centro_custo_id: r.centro || undefined, percentual: r.percentual })) : undefined,
      competencia: f.competencia || undefined,
      competencia_fixa: !!f.competencia,
      forma_pagamento_id: forma,
      conta_bancaria_id: conta,
      intervalo: Number(f.intervalo) || 1,
      unidade: f.unidade as never,
      proximo_vencimento: f.proximo,
      gerar_dias_antes: Number(f.dias),
      repeticao: f.repeticao as never,
      repeticao_vezes: f.repeticao === "vezes" ? Number(f.vezes) || 0 : undefined,
      repeticao_ate: f.repeticao === "ate" ? f.ate : undefined,
      gerar_agora: f.id ? undefined : f.agora,
      observacao: f.obs || undefined,
    };
    try {
      if (f.id) await api.call(api.client.PUT("/financeiro/contas-fixas/{id}", { params: { path: { id: f.id } }, body }));
      else
        await intencao(body, (chave) =>
          api.call(api.client.POST("/financeiro/contas-fixas", { params: { header: cabecalhoIdempotencia(chave) }, body })),
        );
      toast("Conta fixa salva");
      limpar();
      onSaved();
    } catch (e) {
      const acao = conflitoDaJanela(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela(`fin-fixas:salvar:${inicial.id ?? "nova"}`, salvar);

  return {
    plano,
    centros,
    formas,
    contas,
    tabelas,
    rateioAberto,
    setRateioAberto,
    f,
    setF,
    set,
    erros,
    contasLoja,
    formasPagar,
    executar,
    ocupado,
    sujo,
    fechar: () => {
      limpar();
      onClose();
    },
  };
}
