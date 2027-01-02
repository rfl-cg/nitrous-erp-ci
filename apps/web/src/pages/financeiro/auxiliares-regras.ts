// Regras e ganchos compartilhados de Cadastros do financeiro (`/financeiro/auxiliares`: computador, tablet e celular).
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";
import { mesISO } from "../../lib/datas";
import { msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela } from "../../lib/estado-da-tela";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { useCentros, useLojas } from "../../lib/listas-apoio";
import { parseNum } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { acaoDoConflito, precondicaoDaColecao } from "../../lib/versao-edicao";
import { useConfirm, useToast } from "../../ui/ui";
import { useOrdem } from "../../ui/useOrdem";
import { errosDe, n4, useFinCategorias, useFinContas, useFinFormas, useFinPlano } from "./comum";
import { contaNova, contaParaEdicao, formaParaEdicao } from "./edicao";
import { conflitoDaJanela, useErrosDaTela } from "./formulario-da-tela";

export type AbaFinAux = "plano" | "dre" | "contas" | "formas" | "situacoes" | "centros" | "rateios" | "extras" | "emails" | "config" | "conciliacao";

export const ABAS_FIN_AUX: { value: AbaFinAux; label: string; resumo: string }[] = [
  { value: "contas", label: "Contas bancárias", resumo: "Saldos, Pix, Open Finance e API" },
  { value: "formas", label: "Formas de pagamento", resumo: "Parcelas, prazos, taxas e boletos" },
  { value: "plano", label: "Plano de contas", resumo: "Categorias de receitas e despesas" },
  { value: "dre", label: "Categorias DRE", resumo: "Grupos e ordem das linhas da DRE" },
  { value: "situacoes", label: "Situações", resumo: "Quitado, pendente e bloqueios" },
  { value: "centros", label: "Centros de custo", resumo: "Departamentos e projetos" },
  { value: "rateios", label: "Tabelas de rateio", resumo: "Modelos de divisão por 100%" },
  { value: "conciliacao", label: "Conciliação bancária", resumo: "Extratos OFX e conferência" },
  { value: "extras", label: "Campos extras", resumo: "Campos adicionais nos lançamentos" },
  { value: "emails", label: "Modelos de e-mail", resumo: "Boleto, link de pagamento e Pix" },
  { value: "config", label: "Configurações", resumo: "Numeração e texto das faturas" },
];

export const MODALIDADES_FORMA = [
  { value: "dinheiro", label: "Dinheiro" },
  { value: "pix", label: "Pix" },
  { value: "cartao_credito", label: "Cartão de crédito" },
  { value: "cartao_debito", label: "Cartão de débito" },
  { value: "boleto", label: "Boleto" },
  { value: "transferencia", label: "Transferência" },
  { value: "cheque", label: "Cheque" },
  { value: "outro", label: "Outro" },
];

export const TIPO_DRE_ROTULO: Record<string, string> = {
  receita: "(+) Receita",
  despesa: "(−) Despesa",
  totalizador: "(=) Totalizador",
};

export const SIM_NAO_OPT = [
  { value: "1", label: "Sim" },
  { value: "0", label: "Não" },
];

export const MODELO_EMAIL_NOME: Record<string, string> = {
  boleto: "Boleto bancário",
  link_pagamento: "Link de pagamento",
  pix: "Pix (copia e cola)",
};

export const INTEGRACAO_CONTA: Record<string, string> = {
  ofx: "OFX",
  open_finance: "Open Finance",
  nenhuma: "Sem extrato",
};

export const DISP_ROTULO: Record<string, string> = {
  pagar: "Contas a pagar",
  receber: "Contas a receber",
  pagar_receber: "Pagar e receber",
};

export type ContaEdit = Schemas["ContaBancariaInput"] & { id?: string; saldo_inicial: string };
export type FormaEdit = Schemas["FinFormaPagamentoInput"] & { id?: string };
export type PlanoEdit = { id?: string; versao?: string; mae: string; nome: string; ativo: boolean };
export type DreEdit = Schemas["FinCategoriaDREInput"] & { id?: string; conta_ids: string[] };
export type RatEdit = {
  id?: string;
  versao?: string;
  nome: string;
  disponivel_em: "pagar" | "receber" | "pagar_receber";
  ativo: boolean;
  itens: { plano_conta_id: string; centro_custo_id: string; percentual: string }[];
};

/**
 * A janela de um cadastro, nas duas vistas: as mensagens sobrevivem à troca de vista e saem quando ela fecha; `sujo` diz se o
 * registro foi mudado desde que abriu (a folha do celular pergunta antes de descartar).
 */
function useJanelaDeCadastro(chave: string, editando: unknown) {
  const [erros, setErros, limpar] = useErrosDaTela(chave);
  const [aberto, setAberto] = useEstadoDaTela<string | null>(`${chave}:aberto`, null);
  const atual = editando ? JSON.stringify(editando) : null;
  useEffect(() => {
    if (atual === null) {
      limpar();
      setAberto(null);
    } else setAberto((antes) => antes ?? atual);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só abrir, mudar e fechar a janela
  }, [atual]);
  return [erros, setErros, atual !== null && aberto !== null && atual !== aberto] as const;
}

export function useDreResumoPlano() {
  const can = useCan();
  const mes = mesISO();
  const podeVerDre = can("financeiro.relatorios.ver");
  // erro-silencioso: tratado pelo chamador com mensagem de status
  const dre = useQuery({
    queryKey: ["fin-dre-plano", mes],
    enabled: podeVerDre,
    queryFn: () => api.call(api.client.GET("/financeiro/dre", { params: { query: { de: mes, ate: mes, buscar_por: "competencia" } } })),
  });
  const linhas = (dre.data?.linhas ?? []).filter((linha) => linha.nivel === 1);
  const indice = linhas.findIndex((linha) => /^pró-labore(?:$|[ (])/i.test(linha.nome));
  const trecho = indice < 0 ? [] : linhas.slice(Math.max(0, indice - 7), indice + 2);
  return { podeVerDre, dre, trecho };
}

export function usePlanoContas(protegido = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // erro-silencioso: exibida em CorpoDaLista
  const lista = useFinPlano();
  const [q, setQ] = useEstadoDaTela("fin-aux-plano:q", "");
  const [edit, setEdit] = useEstadoDaTela<PlanoEdit | null>("fin-aux-plano:edit", null);
  const [erros, setErros, sujo] = useJanelaDeCadastro("fin-aux-plano", edit);
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const maes = (lista.data ?? []).filter((p) => p.nivel === 2);
  const contasCom = (t: string) => (lista.data ?? []).filter((p) => !t || p.nome.toLowerCase().includes(t.toLowerCase()) || p.codigo.startsWith(t));
  const visiveis = contasCom(q);

  const salvar = async () => {
    if (!edit) return;
    setErros({});
    try {
      if (edit.id) await api.call(api.client.PUT("/financeiro/plano-contas/{id}", { params: { path: { id: edit.id } }, body: { nome: edit.nome, ativo: edit.ativo, versao: edit.versao } }));
      else await api.call(api.client.POST("/financeiro/plano-contas", { body: { conta_mae_id: edit.mae, nome: edit.nome, ativo: edit.ativo } }));
      qc.invalidateQueries({ queryKey: ["fin-plano"] });
      toast("Conta salva");
      setEdit(null);
    } catch (e) {
      const acao = conflitoDaJanela(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela("fin-aux:plano:salvar", salvar);

  const enviarExcluir = useAcaoUnicaDaTela("fin-aux:plano:excluir", async (p: Schemas["FinPlanoConta"]) => {
    try {
      await api.call(api.client.DELETE("/financeiro/plano-contas/{id}", { params: { path: { id: p.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-plano"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });
  const excluir = async (p: Schemas["FinPlanoConta"]) => {
    if (enviarExcluir.ocupado) return;
    if (!(await confirm(`Excluir ${p.codigo} ${p.nome}?`, "Só contas sem lançamentos podem ser excluídas.", "Excluir", true, "Cancelar", protegido))) return;
    await enviarExcluir.executar(p);
  };

  return { can, lista, q, setQ, edit, setEdit, sujo, erros, setErros, maes, contasCom, visiveis, executar, ocupado, excluir, confirmNode: node };
}

export function useCategoriasDRE(protegido = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // erro-silencioso: exibida em CorpoDaLista
  const lista = useFinCategorias();
  // erro-silencioso: exibida em ErroApoio
  const plano = useFinPlano();
  const { itens, props, controles } = useOrdem(
    lista.data,
    async (ids) => {
      const atual = await api.call(api.client.PUT("/financeiro/categorias-dre/ordem", { body: { ids, ...precondicaoDaColecao(lista.data) } }));
      qc.setQueryData(["fin-categorias"], atual);
    },
    can("financeiro.auxiliares.editar"),
  );
  const [edit, setEdit] = useEstadoDaTela<DreEdit | null>("fin-aux-dre:edit", null);
  const [erros, setErros, sujo] = useJanelaDeCadastro("fin-aux-dre", edit);
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const grupos = (lista.data ?? []).filter((c) => !c.parent_id);

  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const { id, ...body } = edit;
    try {
      if (id) await api.call(api.client.PUT("/financeiro/categorias-dre/{id}", { params: { path: { id } }, body }));
      else await api.call(api.client.POST("/financeiro/categorias-dre", { body }));
      qc.invalidateQueries({ queryKey: ["fin-categorias"] });
      qc.invalidateQueries({ queryKey: ["fin-plano"] });
      toast("Categoria salva");
      setEdit(null);
    } catch (e) {
      const acao = conflitoDaJanela(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela("fin-aux:dre:salvar", salvar);

  const enviarExcluir = useAcaoUnicaDaTela("fin-aux:dre:excluir", async (c: Schemas["FinCategoriaDRE"]) => {
    try {
      await api.call(api.client.DELETE("/financeiro/categorias-dre/{id}", { params: { path: { id: c.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-categorias"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });
  const excluir = async (c: Schemas["FinCategoriaDRE"]) => {
    if (enviarExcluir.ocupado) return;
    if (!(await confirm(`Excluir ${c.nome}?`, "As categorias usadas pelo sistema e as que têm contas vinculadas não podem ser excluídas.", "Excluir", true, "Cancelar", protegido))) return;
    await enviarExcluir.executar(c);
  };

  const mov = edit?.tipo === "receita" ? "recebimento" : edit?.tipo === "despesa" ? "pagamento" : "";
  const contasPossiveis = (plano.data ?? []).filter((p) => p.nivel === 3 && p.movimentacao === mov);

  return { can, lista, plano, itens, props, controles, edit, setEdit, sujo, erros, setErros, grupos, contasPossiveis, executar, ocupado, excluir, confirmNode: node };
}

export function useContasBancarias(protegido = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // erro-silencioso: exibida em CorpoDaLista
  const lista = useFinContas();
  // erro-silencioso: exibida em ErroApoio
  const lojas = useLojas();
  const [edit, setEdit] = useEstadoDaTela<ContaEdit | null>("fin-aux-contas:edit", null);
  const [erros, setErros, sujo] = useJanelaDeCadastro("fin-aux-contas", edit);
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const todasLojas = (lojas.data ?? []).map((l) => l.id);

  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const { id, ...body } = edit;
    try {
      if (id) await api.call(api.client.PUT("/financeiro/contas-bancarias/{id}", { params: { path: { id } }, body }));
      else await api.call(api.client.POST("/financeiro/contas-bancarias", { body }));
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      toast("Conta salva");
      setEdit(null);
    } catch (e) {
      const acao = conflitoDaJanela(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela("fin-aux:contas:salvar", salvar);

  const enviarExcluir = useAcaoUnicaDaTela("fin-aux:contas:excluir", async (c: Schemas["ContaBancaria"]) => {
    try {
      await api.call(api.client.DELETE("/financeiro/contas-bancarias/{id}", { params: { path: { id: c.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });
  const excluir = async (c: Schemas["ContaBancaria"]) => {
    if (enviarExcluir.ocupado) return;
    if (!(await confirm(`Excluir ${c.nome}?`, "Contas com lançamentos ou formas de pagamento vinculados não podem ser excluídas; inative-as.", "Excluir", true, "Cancelar", protegido))) return;
    await enviarExcluir.executar(c);
  };

  const abrirNova = () => {
    setErros({});
    setEdit({ ...contaNova(), loja_ids: todasLojas });
  };
  const abrirEdicao = (c: Schemas["ContaBancaria"]) => {
    setErros({});
    setEdit(contaParaEdicao(c));
  };

  return { can, lista, lojas, edit, setEdit, sujo, erros, executar, ocupado, excluir, abrirNova, abrirEdicao, confirmNode: node };
}

export function useFormasPagamento(protegido = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // erro-silencioso: exibida em CorpoDaLista
  const lista = useFinFormas();
  // erro-silencioso: exibida em ErroApoio
  const contas = useFinContas();
  const [edit, setEdit] = useEstadoDaTela<FormaEdit | null>("fin-aux-formas:edit", null);
  const [erros, setErros, sujo] = useJanelaDeCadastro("fin-aux-formas", edit);
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);

  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const { id, ...body } = edit;
    try {
      if (id) await api.call(api.client.PUT("/financeiro/formas-pagamento/{id}", { params: { path: { id } }, body }));
      else await api.call(api.client.POST("/financeiro/formas-pagamento", { body }));
      qc.invalidateQueries({ queryKey: ["fin-formas"] });
      qc.invalidateQueries({ queryKey: ["formas-pagamento"] });
      toast("Forma de pagamento salva");
      setEdit(null);
    } catch (e) {
      const acao = conflitoDaJanela(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela("fin-aux:formas:salvar", salvar);

  const enviarExcluir = useAcaoUnicaDaTela("fin-aux:formas:excluir", async (f: Schemas["FinFormaPagamento"]) => {
    try {
      await api.call(api.client.DELETE("/financeiro/formas-pagamento/{id}", { params: { path: { id: f.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-formas"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });
  const excluir = async (f: Schemas["FinFormaPagamento"]) => {
    if (enviarExcluir.ocupado) return;
    if (!(await confirm(`Excluir ${f.nome}?`, "Formas já usadas em vendas ou lançamentos não podem ser excluídas; desative-as.", "Excluir", true, "Cancelar", protegido))) return;
    await enviarExcluir.executar(f);
  };

  const abrirNova = () => {
    setErros({});
    setEdit({ nome: "", tipo: "outro", ativo: true, disponivel_em: "pagar_receber", confirmacao_automatica: "nunca", max_parcelas: 12, intervalo_dias: 30, prazo_primeira_dias: 0 });
  };
  const abrirEdicao = (f: Schemas["FinFormaPagamento"]) => {
    setErros({});
    setEdit(formaParaEdicao(f));
  };

  return { can, lista, contas, edit, setEdit, sujo, erros, executar, ocupado, excluir, abrirNova, abrirEdicao, confirmNode: node };
}

export function useRateiosAux(protegido = false) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  // erro-silencioso: exibida em CorpoDaLista
  const lista = useQuery({ queryKey: ["fin-rateios"], queryFn: () => api.call(api.client.GET("/financeiro/tabelas-rateio")), staleTime: 60_000 });
  // erro-silencioso: exibida em ErroApoio
  const plano = useFinPlano();
  // erro-silencioso: exibida em ErroApoio
  const centros = useCentros();
  const [edit, setEdit] = useEstadoDaTela<RatEdit | null>("fin-aux-rateios:edit", null);
  const [erros, setErros, sujo] = useJanelaDeCadastro("fin-aux-rateios", edit);
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const soma = (edit?.itens ?? []).reduce((s, i) => s + parseNum(i.percentual), 0);

  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const body: Schemas["TabelaRateioInput"] = {
      versao: edit.versao,
      nome: edit.nome,
      disponivel_em: edit.disponivel_em,
      ativo: edit.ativo,
      itens: edit.itens.map((i) => ({ plano_conta_id: i.plano_conta_id, centro_custo_id: i.centro_custo_id || undefined, percentual: i.percentual })),
    };
    try {
      if (edit.id) await api.call(api.client.PUT("/financeiro/tabelas-rateio/{id}", { params: { path: { id: edit.id } }, body }));
      else await api.call(api.client.POST("/financeiro/tabelas-rateio", { body }));
      qc.invalidateQueries({ queryKey: ["fin-rateios"] });
      toast("Tabela de rateio salva");
      setEdit(null);
    } catch (e) {
      const acao = conflitoDaJanela(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela("fin-aux:rateios:salvar", salvar);

  const enviarExcluir = useAcaoUnicaDaTela("fin-aux:rateios:excluir", async (t: Schemas["TabelaRateio"]) => {
    try {
      await api.call(api.client.DELETE("/financeiro/tabelas-rateio/{id}", { params: { path: { id: t.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-rateios"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });
  const excluir = async (t: Schemas["TabelaRateio"]) => {
    if (enviarExcluir.ocupado) return;
    if (!(await confirm(`Excluir ${t.nome}?`, "Os lançamentos que já usaram essa divisão não são alterados.", "Excluir", true, "Cancelar", protegido))) return;
    await enviarExcluir.executar(t);
  };

  const mov = edit?.disponivel_em === "pagar" ? "pagamento" : edit?.disponivel_em === "receber" ? "recebimento" : "";
  const planos = (plano.data ?? []).filter((p) => p.nivel === 3 && p.ativo && (!mov || p.movimentacao === mov));
  const abrirNova = () => {
    setErros({});
    setEdit({ nome: "", disponivel_em: "pagar", ativo: true, itens: [{ plano_conta_id: "", centro_custo_id: "", percentual: "100,00" }] });
  };
  const abrirEdicao = (t: Schemas["TabelaRateio"]) => {
    setErros({});
    setEdit({
      id: t.id,
      versao: t.atualizado_em,
      nome: t.nome,
      disponivel_em: t.disponivel_em,
      ativo: t.ativo,
      itens: t.itens.map((i) => ({ plano_conta_id: i.plano_conta_id, centro_custo_id: i.centro_custo_id ?? "", percentual: n4(parseNum(i.percentual)) })),
    });
  };

  return { can, lista, plano, centros, edit, setEdit, sujo, erros, soma, planos, executar, ocupado, excluir, abrirNova, abrirEdicao, confirmNode: node };
}

export function useEmailsAux() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  // erro-silencioso: exibida em CorpoDaLista
  const lista = useQuery({ queryKey: ["fin-modelos-email"], queryFn: () => api.call(api.client.GET("/financeiro/modelos-email")) });
  const [edit, setEdit] = useEstadoDaTela<Schemas["FinModeloEmail"] | null>("fin-aux-emails:edit", null);
  const [, , sujo] = useJanelaDeCadastro("fin-aux-emails", edit);

  const salvar = async () => {
    if (!edit) return;
    try {
      await api.call(api.client.PUT("/financeiro/modelos-email/{modelo}", { params: { path: { modelo: edit.modelo } }, body: { assunto: edit.assunto, corpo: edit.corpo, versao: edit.atualizado_em } }));
      qc.invalidateQueries({ queryKey: ["fin-modelos-email"] });
      toast("Modelo salvo");
      setEdit(null);
    } catch (e) {
      toast(msgErroSimples(e), "erro", conflitoDaJanela(e));
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela("fin-aux:emails:salvar", salvar);

  return { can, lista, edit, setEdit, sujo, executar, ocupado, semRede: !lista.data && lista.isPaused && !lista.isError };
}

export function useConfigFinAux() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  // erro-silencioso: falhas exibidas em ErroCarregar
  const cfg = useQuery({ queryKey: ["fin-config"], queryFn: () => api.call(api.client.GET("/financeiro/configuracoes")) });
  const [texto, setTexto] = useEstadoDaTela("fin-aux-cfg:texto", "");
  const [versao, setVersao] = useEstadoDaTela<string | undefined>("fin-aux-cfg:versao", undefined);
  const [alterado, setAlterado] = useEstadoDaTela("fin-aux-cfg:alterado", false);
  // a numeração é da loja: o número digitado numa loja não passa para outra
  const loja = useMe().data?.loja_atual?.id ?? "";
  const [ultimo, setUltimo] = useEstadoDaTela(`fin-aux-cfg:ultimo:${loja}`, "");
  /** O número que veio do servidor: enquanto o campo for igual a ele, a pessoa não o mudou. */
  const [lido, setLido] = useEstadoDaTela(`fin-aux-cfg:lido:${loja}`, "");
  const [erro, setErro] = useEstadoDaTela("fin-aux-cfg:erro", "");
  const numeroAlterado = (base: Schemas["FinNumeracao"] | undefined): boolean => !!base && (Number(ultimo) || 0) !== base.lancamentos;
  // erro-silencioso: falhas exibidas em ErroCarregar
  const num = useQuery({
    refetchOnWindowFocus: (query) => !numeroAlterado(query.state.data),
    queryKey: ["fin-numeracao"],
    queryFn: () => api.call(api.client.GET("/financeiro/numeracao")),
  });

  useEffect(() => {
    if (cfg.data && !alterado) {
      setTexto(cfg.data.texto_fatura);
      setVersao(cfg.data.atualizado_em);
    }
  }, [cfg.data, alterado, setTexto, setVersao]);

  useEffect(() => {
    if (num.data) {
      const novo = String(num.data.lancamentos);
      if (ultimo === lido) setUltimo(novo);
      setLido(novo);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só a numeração recém-lida atualiza o campo
  }, [num.data, loja]);

  const salvar = async () => {
    if (!versao) return;
    setErro("");
    try {
      if (numeroAlterado(num.data)) {
        const atual = await api.call(api.client.PUT("/financeiro/numeracao", { body: { versao: num.data?.atualizado_em, lancamentos: Number(ultimo) || 0 } }));
        qc.setQueryData(["fin-numeracao"], atual);
      }
      const salvo = await api.call(api.client.PUT("/financeiro/configuracoes", { body: { texto_fatura: texto, versao } }));
      qc.setQueryData(["fin-config"], salvo);
      setAlterado(false);
      qc.invalidateQueries({ queryKey: ["fin-config"] });
      qc.invalidateQueries({ queryKey: ["fin-numeracao"] });
      toast("Configurações salvas");
    } catch (e) {
      const acao = acaoDoConflito(e, async () => {
        const [, atual] = await Promise.all([cfg.refetch(), num.refetch()]);
        if (atual.data) setUltimo(String(atual.data.lancamentos));
        setAlterado(false);
      });
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else setErro(Object.values(errosDe(e))[0] ?? "");
    }
  };
  const { executar, ocupado } = useAcaoUnicaDaTela("fin-aux:config:salvar", salvar);

  return { can, cfg, num, texto, setTexto, versao, alterado, setAlterado, ultimo, setUltimo, erro, proximo: (Number(ultimo) || 0) + 1, salvar: executar, salvando: ocupado };
}
