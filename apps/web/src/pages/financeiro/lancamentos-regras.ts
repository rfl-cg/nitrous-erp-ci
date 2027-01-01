// Regras e ganchos compartilhados das listas de contas a pagar e a receber e da baixa (computador, tablet e celular).
import type { Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useDebounced } from "../../lib/debounce";
import { msgErroComPasso, msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { doEndereco, periodoDoEndereco } from "../../lib/filtro-endereco";
import { brl, plural } from "../../lib/format";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { n2, parseNum } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { dataIsoValida } from "../../lib/validacao";
import type { Tom } from "../../ui/celular/Linha";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import type { ColunaOpcional } from "../../ui/useColunasLista";
import { useConfirm, useToast } from "../../ui/ui";
import type { FiltroCampo } from "../cadastros/FiltroCampoExtra";
import { classificacaoParaApi, classificacaoVazia, somaJuros, type Classificacao } from "./BaixaClassificacao";
import { errosDe, hoje, naMaquininha, periodoDoMes, RECEBIDO, ROTA, useFinContas, useFinFormas, type EntidadeTipo, type Lanc, type Periodo, type Tipo } from "./comum";

export type CartaoResumo = { quantidade: number; valor: string };
export type DocOrigem = { origem: string; id: string };

export const CARTOES: {
  chave: "total" | "vencidos" | "vencem_hoje" | "a_vencer" | "pagos";
  status: string;
  titulo: (t: Tipo) => string;
  sub: (t: Tipo) => string;
  cor: string;
}[] = [
  { chave: "total", status: "", titulo: () => "Total do período", sub: (t) => (t === "pagar" ? "pagamentos do período" : "recebimentos do período"), cor: "neutro" },
  { chave: "vencidos", status: "atrasado", titulo: () => "Vencidos", sub: () => "em atraso", cor: "vermelho" },
  { chave: "vencem_hoje", status: "vencem_hoje", titulo: () => "Vencem hoje", sub: () => "até o fim do dia", cor: "laranja" },
  { chave: "a_vencer", status: "a_vencer", titulo: () => "A vencer", sub: () => "ainda no prazo", cor: "azul" },
  { chave: "pagos", status: "confirmado", titulo: (t) => (t === "pagar" ? "Pagos" : "Recebidos"), sub: () => "confirmados no período", cor: "verde" },
];

export const STATUS_TOM: Record<string, Tom> = {
  em_aberto: "info",
  parcial: "aviso",
  atrasado: "perigo",
  confirmado: "sucesso",
  cancelado: "neutro",
};

/** Colunas da lista de lançamentos: nos cartões (celular) e na tabela do tablet, o que for prioridade 3 fica só no detalhe. */
export const COLUNAS_LANC = (tipo: Tipo): ColunaOpcional[] => [
  { id: "selecao", label: "Seleção", prioridade: 1, papel: "selecao" },
  { id: "numero", label: "Nº", prioridade: 2 },
  { id: "descricao", label: "Descrição", prioridade: 1 },
  { id: "entidade", label: tipo === "pagar" ? "Fornecedor" : "Cliente", prioridade: 1 },
  { id: "plano", label: "Plano de contas", prioridade: 3, desligada: true },
  { id: "forma", label: "Pagamento", prioridade: 3 },
  { id: "data", label: "Data", prioridade: 1 },
  { id: "competencia", label: "Competência", prioridade: 3, desligada: true },
  { id: "compensacao", label: "Compensação", prioridade: 3, desligada: true },
  { id: "nfe", label: "NF-e", prioridade: 3 },
  { id: "situacao", label: "Situação", prioridade: 1 },
  { id: "valor", label: "Valor", prioridade: 1 },
  { id: "loja", label: "Loja", prioridade: 3, desligada: true },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];

export type Busca = {
  numero: string;
  descricao: string;
  plano: string;
  centro: string;
  forma: string;
  conta: string;
  situacao: string;
  valorDe: string;
  valorAte: string;
  nfe: string;
  nfse: string;
  entidadeTipo: EntidadeTipo;
  entidadeId: string;
  entidadeNome: string;
  campo: FiltroCampo | null;
  loja: string;
};

export const BUSCA_VAZIA = (t: Tipo): Busca => ({
  numero: "",
  descricao: "",
  plano: "",
  centro: "",
  forma: "",
  conta: "",
  situacao: "",
  valorDe: "",
  valorAte: "",
  nfe: "",
  nfse: "",
  entidadeTipo: t === "pagar" ? "fornecedor" : "cliente",
  entidadeId: "",
  entidadeNome: "",
  campo: null,
  loja: "",
});

/** Lê os filtros iniciais que chegam na barra de endereço (?origem=, ?pessoa_id=, ?status=, ?de=&ate=, ?loja=). */
export function lerFiltroInicialEndereco(tipo: Tipo) {
  const origem = doEndereco("origem");
  const origemId = doEndereco("origem_id");
  const doc: DocOrigem | null = origem && origemId ? { origem, id: origemId } : null;

  const pessoaId = doEndereco("pessoa_id");
  const pessoa = pessoaId
    ? { id: pessoaId, nome: doEndereco("pessoa_nome"), status: doEndereco("status"), funcionario: doEndereco("tipo") === "funcionario" }
    : null;

  const statusDoEndereco = doEndereco("status");
  const periodoEnd = periodoDoEndereco();
  const periodo: Periodo = periodoEnd ?? (doc || pessoa || statusDoEndereco ? { de: "", ate: "", rotulo: "Todo o período" } : periodoDoMes());
  const status = pessoa?.status ?? statusDoEndereco;
  const loja = doEndereco("loja");
  const filtro: Busca = pessoa
    ? { ...BUSCA_VAZIA(tipo), entidadeTipo: pessoa.funcionario ? "funcionario" : BUSCA_VAZIA(tipo).entidadeTipo, entidadeId: pessoa.id, entidadeNome: pessoa.nome, loja }
    : { ...BUSCA_VAZIA(tipo), loja };

  return { doc, periodo, status, filtro };
}

export function montarFiltrosApi(filtro: Busca, status: string, periodo: Periodo, doc: DocOrigem | null) {
  const paramCampo = filtro.campo && filtro.campo.valor ? { campo_extra: filtro.campo.id, valor_extra: filtro.campo.valor } : {};
  return {
    status: (status || undefined) as never,
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
    origem: (doc?.origem || undefined) as never,
    origem_id: doc?.id || undefined,
    loja_id: filtro.loja || undefined,
    numero: filtro.numero ? Number(filtro.numero) : undefined,
    descricao: filtro.descricao || undefined,
    plano_conta_id: filtro.plano || undefined,
    centro_custo_id: filtro.centro || undefined,
    forma_pagamento_id: filtro.forma || undefined,
    conta_bancaria_id: filtro.conta || undefined,
    situacao_id: filtro.situacao || undefined,
    valor_de: filtro.valorDe ? String(parseNum(filtro.valorDe)) : undefined,
    valor_ate: filtro.valorAte ? String(parseNum(filtro.valorAte)) : undefined,
    nfe: filtro.nfe || undefined,
    nfse: filtro.nfse || undefined,
    pessoa_id: filtro.entidadeTipo !== "funcionario" ? filtro.entidadeId || undefined : undefined,
    funcionario_id: filtro.entidadeTipo === "funcionario" ? filtro.entidadeId || undefined : undefined,
    ...paramCampo,
  };
}

export function contarFiltrosAtivos(filtro: Busca, doc: DocOrigem | null): number {
  return (
    [filtro.numero, filtro.descricao, filtro.plano, filtro.centro, filtro.forma, filtro.conta, filtro.situacao, filtro.valorDe, filtro.valorAte, filtro.nfe, filtro.nfse, filtro.entidadeId, filtro.loja].filter(Boolean).length +
    (filtro.campo?.valor ? 1 : 0) +
    (doc ? 1 : 0)
  );
}

/** Estado compartilhado entre a lista do computador e a do celular (sobrevive a rotação e redimensionamento). */
export function useEstadoListaLancamentos(tipo: Tipo) {
  const prefixo = `fin-lista:${tipo}`;
  const [inicial] = useState(() => lerFiltroInicialEndereco(tipo));
  const [doc, setDoc] = useEstadoDaTela<DocOrigem | null>(`${prefixo}:doc`, inicial.doc);
  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>(`${prefixo}:periodo`, inicial.periodo);
  const [q, setQ] = useEstadoDaTela(`${prefixo}:q`, "");
  const [status, setStatus] = useEstadoDaTela(`${prefixo}:status`, inicial.status);
  const [filtro, setFiltro] = useEstadoDaTela<Busca>(`${prefixo}:filtro`, inicial.filtro);
  const [sel, setSel] = useEstadoDaTela<string[]>(`${prefixo}:sel`, []);
  const [baixar, setBaixar] = useEstadoDaTela<Lanc | null>(`${prefixo}:baixar`, null);
  const [pix, setPix] = useEstadoDaTela<Lanc | null>(`${prefixo}:pix`, null);
  const [boletoEnvio, setBoletoEnvio] = useEstadoDaTela<{ id: string; numero: number }[] | null>(`${prefixo}:boleto`, null);
  const [ajuste, setAjuste] = useEstadoDaTela(`${prefixo}:ajuste`, false);
  const [dup, setDup] = useEstadoDaTela<Lanc | null>(`${prefixo}:dup`, null);
  return { doc, setDoc, periodo, setPeriodo, q, setQ, status, setStatus, filtro, setFiltro, sel, setSel, baixar, setBaixar, pix, setPix, boletoEnvio, setBoletoEnvio, ajuste, setAjuste, dup, setDup };
}

/** Contas fixas que já chegaram na data de gerar entram em Contas a pagar ao abrir a tela (uma vez por abertura). */
export function useGerarContasFixas(tipo: Tipo) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  useEffect(() => {
    if (tipo === "pagar" && can("financeiro.pagar.criar")) {
      api
        .call(api.client.POST("/financeiro/contas-fixas/gerar"))
        .then((r) => {
          if (r.gerados > 0) qc.invalidateQueries({ queryKey: [tipo] });
        })
        .catch((e) => toast(msgErroComPasso(e, "Não foi possível gerar as contas fixas de hoje.", "Abra a tela novamente para uma nova tentativa."), "erro"));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- gera as contas fixas uma vez por tipo; can e qc não podem repetir o POST
  }, [tipo]);
}

/** Ações em lote e de linha compartilhadas entre as listas do computador e do celular. */
export function useAcoesLancamentosLista(tipo: Tipo, recarregar: () => void, limparSel: () => void, protegido = false) {
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const intencaoLote = useIntencaoDaTela(`fin-lote:${tipo}`);
  const { comGerente: comGerenteLote, node: gerenteLote } = useCodigoGerente();
  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";
  const rotulo = tipo === "pagar" ? "pagamento" : "recebimento";

  const enviarExcluir = useAcaoUnicaDaTela(`fin-lote:${tipo}:excluir`, async (ids: string[]) => {
    try {
      const r = await api.call(api.client.POST(`${base}/excluir` as "/financeiro/contas-a-pagar/excluir", { body: { ids } }));
      toast(`${r.afetados} ${plural(r.afetados, "excluído", "excluídos")}`);
      limparSel();
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  });

  const excluir = async (ids: string[]) => {
    if (enviarExcluir.ocupado) return;
    if (
      !(await confirm(
        `Excluir ${ids.length === 1 ? `o ${rotulo}` : `${ids.length} lançamentos`}?`,
        "Esta ação não pode ser desfeita. Lançamentos com baixa exigem o cancelamento prévio da confirmação.",
        "Excluir",
        true,
        "Cancelar",
        protegido,
      ))
    )
      return;
    await enviarExcluir.executar(ids);
  };

  const enviarBaixarLote = useAcaoUnicaDaTela(
    `fin-lote:${tipo}:baixar`,
    async (b: { ids: string[]; data: string; confirmar_cobranca_na_maquininha?: boolean }, codigo_gerente?: string) => {
      // o código fica fora da intenção: quem perdeu a resposta repete com a mesma chave e não paga de novo
      const r = await intencaoLote(b, (chave) =>
        api.call(api.client.POST(`${base}/baixar-lote` as "/financeiro/contas-a-pagar/baixar-lote", { params: { header: cabecalhoIdempotencia(chave) }, body: { ...b, codigo_gerente } })),
      );
      toast(`${r.baixados} ${plural(r.baixados, "baixado", "baixados")}${r.ignorados ? ` · ${r.ignorados} ${plural(r.ignorados, "já estava quitado", "já estavam quitados")}` : ""}`);
      limparSel();
      recarregar();
    },
  );

  const baixarLote = async (ids: string[]) => {
    if (enviarBaixarLote.ocupado) return;
    if (
      !(await confirm(
        `Baixar ${ids.length} ${plural(ids.length, "lançamento", "lançamentos")}?`,
        `O saldo inteiro de cada um será ${tipo === "pagar" ? "pago" : "recebido"} hoje, na forma e na conta de cada lançamento. Os já quitados são ignorados.`,
        "Baixar",
        false,
        "Cancelar",
        protegido,
      ))
    )
      return;
    try {
      const corpo = { ids, data: hoje() };
      await naMaquininha(confirm, (confirmar) =>
        comGerenteLote(async (codigo_gerente) => {
          await enviarBaixarLote.executar(confirmar ? { ...corpo, confirmar_cobranca_na_maquininha: true } : corpo, codigo_gerente);
          return true;
        }),
      );
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };

  const enviarEstornar = useAcaoUnicaDaTela(`fin-lote:${tipo}:estornar`, async (l: Lanc) => {
    try {
      await api.call(api.client.POST(`${base}/{id}/cancelar-confirmacao` as "/financeiro/contas-a-pagar/{id}/cancelar-confirmacao", { params: { path: { id: l.id } }, body: {} }));
      toast("Confirmação cancelada");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const estornar = async (l: Lanc) => {
    if (enviarEstornar.ocupado) return;
    if (
      !(await confirm(
        "Cancelar a confirmação?",
        `As baixas do lançamento nº ${l.numero} serão estornadas e ele volta a ficar em aberto.`,
        "Cancelar confirmação",
        true,
        "Cancelar",
        protegido,
      ))
    )
      return;
    await enviarEstornar.executar(l);
  };

  const enviarCancelar = useAcaoUnicaDaTela(`fin-lote:${tipo}:cancelar`, async (l: Lanc) => {
    try {
      await api.call(api.client.POST(`${base}/{id}/cancelar` as "/financeiro/contas-a-pagar/{id}/cancelar", { params: { path: { id: l.id } } }));
      toast("Lançamento cancelado");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const cancelar = async (l: Lanc) => {
    if (enviarCancelar.ocupado) return;
    if (
      !(await confirm(
        `Cancelar o lançamento nº ${l.numero}?`,
        "O lançamento é removido dos totais, mas permanece no histórico.",
        "Cancelar lançamento",
        true,
        "Cancelar",
        protegido,
      ))
    )
      return;
    await enviarCancelar.executar(l);
  };

  return { excluir, excluindo: enviarExcluir.ocupado, baixarLote, baixandoLote: enviarBaixarLote.ocupado, estornar, cancelar, node, gerenteLote };
}

export type LancBaixa = Pick<Lanc, "id" | "numero" | "saldo" | "valor" | "forma_nome" | "descricao"> & {
  pessoa_id?: string | null;
  entidade_nome?: string;
  vencimento?: string;
  parcela?: number;
  parcelas?: number;
};

/**
 * Toda a lógica da baixa total ou parcial de uma conta, usada tanto pelo `BaixaModal` (computador/tablet) quanto pela
 * `BaixaFolha` (celular). Garante idempotência (`Idempotency-Key`), trava contra duplo toque (`useAcaoUnica`), código
 * do gerente, confirmação de cobrança na maquininha e sugestões de encargos/desconto/crédito.
 */
export function useBaixaLancamento(tipo: Tipo, lanc: LancBaixa, onDone: () => void, aoErro?: (erros: Record<string, string>) => void) {
  const toast = useToast();
  const qc = useQueryClient();
  // erro-silencioso: devolvidas ao chamador; BaixaModal e BaixaFolha exibem ErroApoio e ErroOpcoes
  const formas = useFinFormas();
  // erro-silencioso: devolvida ao chamador; BaixaModal e BaixaFolha exibem ErroApoio
  const contas = useFinContas();
  const base = ROTA[tipo] as "/financeiro/contas-a-pagar";
  const prefixo = `fin-baixa:${lanc.id}`;
  const inicial = () => ({ data: hoje(), valor: n2(parseNum(lanc.saldo)), juros: "", multa: "", desconto: "", tarifa: "", forma: "", conta: "", obs: "", excedente: "" });
  const [f, setF] = useEstadoDaTela(`${prefixo}:f`, inicial);
  const [comCredito, setComCredito] = useEstadoDaTela(`${prefixo}:comCredito`, false);
  // erro-silencioso: devolvida ao chamador; BaixaModal e BaixaFolha exibem ErroOpcoes
  const creditoQ = useQuery({
    enabled: tipo === "receber" && !!lanc.pessoa_id,
    queryKey: ["fin-credito-saldo", lanc.pessoa_id],
    queryFn: () => api.call(api.client.GET("/financeiro/clientes/{id}/credito/saldo", { params: { path: { id: lanc.pessoa_id! } } })),
    retry: false,
  });
  const saldoCredito = parseNum(creditoQ.data?.saldo ?? "0");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${prefixo}:erros`, {});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const [classif, setClassif] = useEstadoDaTela<Classificacao>(`${prefixo}:classif`, classificacaoVazia);
  const [tocou, setTocou] = useEstadoDaTela(`${prefixo}:tocou`, false);
  // o que a pessoa já editou e o que a sugestão preencheu moram no estado da tela: a troca de vista (aparelho girado) não os zera
  const [tocouEncargos] = useEstadoDaTela(`${prefixo}:tocouEncargos`, () => ({ current: false }));
  const [tocouDesconto] = useEstadoDaTela(`${prefixo}:tocouDesconto`, () => ({ current: false }));
  const [preenchido] = useEstadoDaTela(`${prefixo}:preenchido`, () => ({ current: false }));
  const [descPreenchido] = useEstadoDaTela(`${prefixo}:descPreenchido`, () => ({ current: false }));
  const limpar = () => {
    tocouEncargos.current = tocouDesconto.current = preenchido.current = descPreenchido.current = false;
    setF(inicial());
    setComCredito(false);
    setErros({});
    setClassif(classificacaoVazia);
    setTocou(false);
  };
  useReiniciarNaTela(`${prefixo}:chave`, [lanc.id, lanc.saldo], limpar);
  // o comprovante escolhido no celular mora no estado da tela: a outra vista mostra o mesmo arquivo e o envia com a baixa.
  // Fora de `limpar`: o saldo que muda enquanto a janela está aberta não o descarta; quem descarta é o fechamento (`fechar`).
  const [comprovante, setComprovante] = useEstadoDaTela<File | null>(`${prefixo}:comprovante`, null);
  // preenchida = a baixa foi gravada e o anexo falhou: a janela passa a oferecer só o reenvio do anexo
  const [falhaAnexo, setFalhaAnexo] = useEstadoDaTela(`${prefixo}:falhaAnexo`, "");
  // conta os fechamentos desta baixa: o envio que termina depois de a janela fechar não marca nem fecha a abertura seguinte
  const [aberturas] = useEstadoDaTela(`${prefixo}:aberturas`, () => ({ current: 0 }));
  const fechar = () => {
    aberturas.current++;
    limpar();
    setComprovante(null);
    setFalhaAnexo("");
  };
  /** A baixa está gravada e a janela já não é a mesma: só a lista e a conta se atualizam. */
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: [tipo] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
  };
  // o aviso sai sempre, com a janela aberta ou não, e diz de que conta e de que arquivo fala
  const avisarFalha = (arquivo: File, falha: string) =>
    toast(`A baixa do lançamento nº ${lanc.numero} foi registrada, mas o comprovante «${arquivo.name}» não foi anexado. Anexe-o na seção «Anexos» da conta. Motivo: ${falha}`, "erro");
  /** Envia o comprovante e devolve a falha em texto (vazio = anexado): quem chama decide o que mostrar. */
  const anexar = async (arquivo: File) => {
    try {
      await api.upload(`/anexos?entidade=lancamento&entidade_id=${lanc.id}`, arquivo);
    } catch (e) {
      return msgErroSimples(e);
    }
    qc.invalidateQueries({ queryKey: ["anexos", "lancamento", lanc.id] });
    return "";
  };
  const intencao = useIntencaoDaTela(`fin-baixa:${lanc.id}`);
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const { confirm, node: confirmacao } = useConfirm();
  const saldo = parseNum(lanc.saldo);
  const valorDigitado = parseNum(f.valor);
  const parcial = valorDigitado > 0 && valorDigitado < saldo;
  const restante = parcial ? Math.max(0, saldo - valorDigitado) : 0;
  const set = (k: keyof typeof f, v: string) => {
    setTocou(true);
    setF((x) => ({ ...x, [k]: v }));
  };
  const marcarComCredito = (v: boolean) => {
    setTocou(true);
    setComCredito(v);
  };
  const marcarClassif = (c: Classificacao) => {
    setTocou(true);
    setClassif(c);
  };
  const rot = RECEBIDO[tipo];

  const consulta = useDebounced({ data: f.data, valor: f.valor }, 300);
  const consultaValida = dataIsoValida(consulta.data) && parseNum(consulta.valor) > 0;
  // erro-silencioso: devolvida ao chamador; BaixaModal e BaixaFolha exibem ErroOpcoes
  const enc = useQuery({
    enabled: tipo === "receber" && consultaValida,
    queryKey: ["cobranca-encargos", lanc.id, consulta.data, consulta.valor],
    queryFn: () => api.call(api.client.GET("/financeiro/cobranca/contas/{id}/encargos", { params: { path: { id: lanc.id }, query: { data: consulta.data, valor: consulta.valor } } })),
    placeholderData: keepPreviousData,
    retry: false,
  });
  const sugerido = enc.data?.aplicavel && (parseNum(enc.data.multa) > 0 || parseNum(enc.data.juros) > 0) ? enc.data : null;

  // erro-silencioso: devolvida ao chamador; BaixaModal e BaixaFolha exibem ErroOpcoes
  const descQ = useQuery({
    enabled: consultaValida,
    queryKey: ["desconto-antecipacao", lanc.id, consulta.data, consulta.valor],
    queryFn: () => api.call(api.client.GET("/financeiro/condicoes-pagamento/contas/{id}/desconto", { params: { path: { id: lanc.id }, query: { data: consulta.data, valor: consulta.valor } } })),
    placeholderData: keepPreviousData,
    retry: false,
  });
  const sugDesc = descQ.data?.aplicavel ? descQ.data : null;
  useEffect(() => {
    if (!descQ.data || tocouDesconto.current) return;
    if (!descQ.data.aplicavel) {
      if (descPreenchido.current) setF((x) => ({ ...x, desconto: "" }));
      descPreenchido.current = false;
      return;
    }
    descPreenchido.current = true;
    setF((x) => ({ ...x, desconto: n2(descQ.data.desconto) }));
  }, [descQ.data, setF, tocouDesconto, descPreenchido]);

  useEffect(() => {
    if (!enc.data || tocouEncargos.current) return;
    if (!enc.data.aplicavel) {
      if (preenchido.current) setF((x) => ({ ...x, multa: "", juros: "" }));
      preenchido.current = false;
      return;
    }
    const { multa, juros } = enc.data;
    preenchido.current = true;
    setF((x) => ({ ...x, multa: parseNum(multa) > 0 ? n2(multa) : "", juros: parseNum(juros) > 0 ? n2(juros) : "" }));
  }, [enc.data, setF, tocouEncargos, preenchido]);

  const valoresLinhas = { juros: somaJuros(f.juros, f.multa), desconto: parseNum(f.desconto), tarifa: parseNum(f.tarifa) };

  const enviarBaixa = useAcaoUnicaDaTela(
    `${prefixo}:salvar`,
    async (b: Schemas["LancamentoBaixaInput"], codigo_gerente?: string) => {
      const abertura = aberturas.current;
      const r = await intencao({ id: lanc.id, body: b }, (chave) =>
        api.call(api.client.POST(`${base}/{id}/baixas` as "/financeiro/contas-a-pagar/{id}/baixas", { params: { path: { id: lanc.id }, header: cabecalhoIdempotencia(chave) }, body: { ...b, codigo_gerente } })),
      );
      const falha = comprovante ? await anexar(comprovante) : "";
      toast(r.saldo === "0.00" ? `Lançamento nº ${lanc.numero} quitado` : `Baixa parcial registrada · restam ${brl(r.saldo)}`);
      const mesmaJanela = aberturas.current === abertura;
      if (comprovante && falha) {
        avisarFalha(comprovante, falha);
        recarregar();
        // a janela fica aberta até o anexo ir ou a pessoa desistir dele
        if (mesmaJanela) setFalhaAnexo(falha);
        return;
      }
      if (!mesmaJanela) return recarregar();
      fechar();
      onDone();
    },
  );
  const reenvio = useAcaoUnicaDaTela(`${prefixo}:anexar`, async () => {
    if (!comprovante) return;
    const abertura = aberturas.current;
    const falha = await anexar(comprovante);
    const mesmaJanela = aberturas.current === abertura;
    if (falha) {
      if (mesmaJanela) setFalhaAnexo(falha);
      return avisarFalha(comprovante, falha);
    }
    toast("Comprovante anexado à conta.");
    if (!mesmaJanela) return; // quem fechou já recarregou a lista e a conta
    fechar();
    onDone();
  });

  const salvar = async () => {
    if (enviarBaixa.ocupado || falhaAnexo) return;
    setErros({});
    try {
      const body: Schemas["LancamentoBaixaInput"] = comCredito
        ? { data: f.data, valor: f.valor, usar_credito: true, observacao: f.obs || undefined }
        : {
            data: f.data,
            valor: f.valor,
            juros: f.juros || undefined,
            multa: f.multa || undefined,
            desconto: f.desconto || undefined,
            tarifa: f.tarifa || undefined,
            ...classificacaoParaApi(classif, valoresLinhas),
            forma_pagamento_id: f.forma || undefined,
            conta_bancaria_id: f.conta || undefined,
            excedente: f.excedente || undefined,
            observacao: f.obs || undefined,
          };
      await naMaquininha(confirm, (confirmar) =>
        comGerente(async (codigo_gerente) => {
          await enviarBaixa.executar(confirmar ? { ...body, confirmar_cobranca_na_maquininha: true } : body, codigo_gerente);
          return true;
        }),
      );
    } catch (e) {
      const er = errosDe(e);
      setErros(er);
      aoErro?.(er);
      irParaErro();
    }
  };
  const salvando = enviarBaixa.ocupado;

  const erroConsultasApoio = enc.isError || descQ.isError || creditoQ.isError;

  return {
    f,
    set,
    setF,
    formas,
    contas,
    comCredito,
    setComCredito: marcarComCredito,
    creditoQ,
    saldoCredito,
    erros,
    classif,
    setClassif: marcarClassif,
    tocou,
    fechar,
    comprovante,
    setComprovante,
    falhaAnexo,
    reenviarComprovante: reenvio.executar,
    reenviando: reenvio.ocupado,
    salvando,
    gerenteNode,
    confirmacao,
    saldo,
    parcial,
    restante,
    rot,
    tocouEncargos,
    tocouDesconto,
    enc,
    sugerido,
    descQ,
    sugDesc,
    valoresLinhas,
    erroConsultasApoio,
    salvar,
  };
}
