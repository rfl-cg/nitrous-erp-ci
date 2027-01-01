// Lógica compartilhada entre as vistas de computador/tablet e celular da conciliação de cartões (CEL-14A):
// adquirentes, resumo, parcelas, repasses, arquivos, importação, configuração, vínculo e conciliação de repasse.
// Estado e travas de envio vivem em `EstadoDaTela`, acima das duas vistas, para sobreviver à rotação sem duplicar baixas.
import { ApiError, type Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation } from "@tanstack/react-router";
import { useEffect } from "react";
import { msgErro, msgErroCampo, temErrosDeCampo } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { doEndereco } from "../../lib/filtro-endereco";
import { brl, plural } from "../../lib/format";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { api, useCan, useMe } from "../../lib/session";
import { useConfirm, useToast } from "../../ui/ui";
import { naMaquininha } from "./comum";
import { chamarComTrava } from "./conciliacao-regras";

export type Adq = { id: string; nome: string; origem: string; formato: string; aceita: string; semArquivo?: boolean };

export const ADQS: Adq[] = [
  { id: "stone", nome: "Stone", origem: "baixado no Portal Stone ou pela API", formato: "XML, também em .gz", aceita: ".xml,.gz,application/xml,text/xml,application/gzip" },
  { id: "cielo", nome: "Cielo", origem: "o Extrato Eletrônico versão 15 baixado no portal da Cielo (vendas 03 e pagamentos 04)", formato: "texto, também em .gz", aceita: "" },
  { id: "pagseguro", nome: "PagSeguro", origem: "o Extrato Eletrônico EDI do PagBank (resposta JSON da API: movimento transacional, financeiro e cashouts), baixado com o número do estabelecimento e o token do EDI", formato: "JSON, também em .gz", aceita: ".json,.gz,application/json,application/gzip" },
  { id: "rede", nome: "Rede", origem: "o Extrato Eletrônico da Rede (vendas no crédito EEVC, no débito EEVD e o financeiro EEFI), recebido pela VAN ou pelo portal da Rede", formato: "texto, também em .gz", aceita: "" },
  { id: "getnet", nome: "Getnet", origem: "o Extrato Eletrônico da Getnet (layout V10, arquivo único de vendas e pagamentos), recebido na caixa postal da Getnet", formato: "texto, também em .gz", aceita: "" },
  { id: "mercadopago_point", nome: "Mercado Pago Point", origem: "registrado automaticamente quando a cobrança é aprovada na maquininha", formato: "sem arquivo", aceita: "", semArquivo: true },
];

export type ParcelaAdq = Schemas["ParcelaAdquirente"];
export type RepasseAdq = Schemas["RepasseAdquirente"];
export type AbaCartoes = "parcelas" | "repasses" | "arquivos";

export const SITUACAO_PARCELA: Record<string, { rotulo: string; cor: string; tom: "info" | "sucesso" | "perigo" }> = {
  prevista: { rotulo: "A receber", cor: "sit-azul", tom: "info" },
  paga: { rotulo: "Paga", cor: "sit-verde", tom: "sucesso" },
  cancelada: { rotulo: "Cancelada", cor: "sit-vermelho", tom: "perigo" },
  chargeback: { rotulo: "Chargeback", cor: "sit-vermelho", tom: "perigo" },
};

export const COMO_CASAMENTO: Record<string, string> = { nsu: "pelo NSU", autorizacao: "pela autorização", valor_data: "por valor e data", manual: "manual" };
export const METODO_CARTAO: Record<string, string> = { credito: "Crédito", debito: "Débito", voucher: "Voucher", pix: "Pix", boleto: "Boleto", outro: "Outro", "": "" };

export const numeroCartao = (s: string | undefined) => Number(s || 0);

/** Envia o arquivo (multipart) para a importação. */
export async function enviarArquivoCartao(adq: string, arquivo: File): Promise<Schemas["ImportacaoAdquirente"]> {
  return api.upload<Schemas["ImportacaoAdquirente"]>(`/financeiro/cartoes/adquirentes/${adq}/arquivo`, arquivo, arquivo.name);
}

export function useInvalidarCartoes() {
  const qc = useQueryClient();
  return () => Promise.all(["cartoes-resumo", "cartoes-parcelas", "cartoes-repasses", "cartoes-arquivos", "cartoes-config", "fin-extratos"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
}

/* ==================== Ganchos de consulta (cada componente trata o erro) ==================== */

export function useCartoesResumoQuery(adq: string) {
  return useQuery({
    queryKey: ["cartoes-resumo", adq],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/adquirentes/{adquirente}/resumo", { params: { path: { adquirente: adq }, query: {} } })),
  });
}

export function useCartoesConfigQuery(adq: string) {
  // A configuração é de cada loja: com a loja na chave, a troca de loja nunca abre o formulário com os dados da anterior
  // enquanto a resposta não chega (ou se ela falhar).
  const loja = useMe().data?.loja_atual.id;
  return useQuery({
    queryKey: ["cartoes-config", adq, loja],
    enabled: !!loja,
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/adquirentes/{adquirente}/config", { params: { path: { adquirente: adq }, query: { loja_id: loja } } })),
  });
}

export function useCartoesParcelasQuery(
  filtroP: {
    adquirente: string;
    situacao?: ParcelaAdq["situacao"];
    conta?: "casada" | "sem_conta";
    conciliacao?: "pendente" | "conciliada";
    divergentes?: boolean;
    revisar?: boolean;
    q?: string;
    de?: string;
    ate?: string;
    page: number;
    per_page: number;
  },
  enabled: boolean,
) {
  return useQuery({
    queryKey: ["cartoes-parcelas", filtroP],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/parcelas", { params: { query: filtroP } })),
    placeholderData: keepPreviousData,
    enabled,
  });
}

export function useCartoesRepassesQuery(adq: string, fRep: string, pageR: number, registrosPorPagina: number, enabled: boolean) {
  return useQuery({
    queryKey: ["cartoes-repasses", adq, fRep, pageR, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/repasses", { params: { query: { adquirente: adq, situacao: (fRep || undefined) as "pendente" | "conciliado" | undefined, page: pageR, per_page: registrosPorPagina } } })),
    placeholderData: keepPreviousData,
    enabled,
  });
}

export function useCartoesArquivosQuery(adq: string, enabled: boolean) {
  return useQuery({
    queryKey: ["cartoes-arquivos", adq],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/adquirentes/{adquirente}/arquivos", { params: { path: { adquirente: adq }, query: {} } })),
    enabled,
  });
}

export function useCartoesCandidatosQuery(parcelaId: string, q: string) {
  return useQuery({
    queryKey: ["cartoes-candidatos", parcelaId, q],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/parcelas/{id}/candidatos", { params: { path: { id: parcelaId }, query: { q } } })),
    placeholderData: keepPreviousData,
  });
}

export function useCartoesLinhasRepasseQuery(repasseId: string) {
  return useQuery({
    queryKey: ["cartoes-linhas", repasseId],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/repasses/{id}/linhas", { params: { path: { id: repasseId } } })),
  });
}

export function useMpEstadoQuery(enabled: boolean) {
  return useQuery({ queryKey: ["mp-estado"], queryFn: () => api.call(api.client.GET("/financeiro/mercado-pago")), enabled, staleTime: 30_000 });
}

export function usePointArquivosQuery() {
  return useQuery({
    queryKey: ["cartoes-arquivos", "mercadopago_point"],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/adquirentes/{adquirente}/arquivos", { params: { path: { adquirente: "mercadopago_point" }, query: {} } })),
    staleTime: 30_000,
  });
}

/* ==================== Estado e ações compartilhados ==================== */

export function useCartoesAdquirentes() {
  const search = useLocation({ select: (l) => l.searchStr });
  const [adqId, setAdqId] = useEstadoDaTela("cartoes:adq", () => {
    const param = doEndereco("adquirente", search);
    return ADQS.some((a) => a.id === param) ? param : ADQS[0].id;
  });
  useReiniciarNaTela("cartoes:adq:endereco", search, () => {
    const param = doEndereco("adquirente", search);
    if (ADQS.some((a) => a.id === param)) setAdqId(param);
  });
  const adq = ADQS.find((a) => a.id === adqId) ?? ADQS[0];
  const can = useCan();
  // Mercado Pago Point só aparece com a maquininha ligada ou quando já há vendas dela: desligada, a tela é a de sempre
  // erro-silencioso: sem a resposta a opção só não aparece
  const estado = useMpEstadoQuery(can("integracoes.ver"));
  // erro-silencioso: sem a resposta a opção só não aparece
  const vendasPoint = usePointArquivosQuery();
  const comPoint = !!estado.data?.point_ativo || !!vendasPoint.data?.length;
  const opcoes = ADQS.filter((a) => a.id !== "mercadopago_point" || comPoint);
  return { adq, setAdqId, opcoes };
}

/**
 * «Configurar» pedido com a consulta ainda sem dados espera a resposta; se ela falhar, o pedido acaba: a janela não abre
 * sozinha depois do «Tentar novamente», e a pessoa toca de novo.
 */
export function useEncerrarPedidoSemDados(falhou: boolean, pedido: boolean, encerrar: () => void) {
  useEffect(() => {
    if (falhou && pedido) encerrar();
  }, [falhou, pedido, encerrar]);
}

export function useCartoesPaginaEstado(adq: Adq) {
  const ADQ = adq.id;
  const ADQ_NOME = adq.nome;
  const chave = `cartoes:${ADQ}`;
  const can = useCan();
  const toast = useToast();
  const invalidar = useInvalidarCartoes();
  const registrosPorPagina = useRegistrosPorPagina();

  const search = useLocation({ select: (l) => l.searchStr });
  const [aba, setAba] = useEstadoDaTela<AbaCartoes>(`${chave}:aba`, () => {
    const a = doEndereco("aba", search);
    return a === "repasses" || a === "arquivos" ? a : "parcelas";
  });
  const [importar, setImportarRaw] = useEstadoDaTela(`${chave}:importar`, false);
  const [importarAb, setImportarAb] = useEstadoDaTela(`${chave}:importar:ab`, 0);
  const [config, setConfigRaw] = useEstadoDaTela(`${chave}:config`, false);
  const [configAb, setConfigAb] = useEstadoDaTela(`${chave}:config:ab`, 0);
  const [vincular, setVincularRaw] = useEstadoDaTela<ParcelaAdq | null>(`${chave}:vincular`, null);
  const [vincularAb, setVincularAb] = useEstadoDaTela(`${chave}:vincular:ab`, 0);
  const [conciliar, setConciliar] = useEstadoDaTela<RepasseAdq | null>(`${chave}:conciliar`, null);

  const setImportar = (abrir: boolean) => {
    if (abrir && !importar) setImportarAb((n) => n + 1);
    setImportarRaw(abrir);
  };
  const setConfig = (abrir: boolean) => {
    if (abrir && !config) setConfigAb((n) => n + 1);
    setConfigRaw(abrir);
  };
  const setVincular = (p: ParcelaAdq | null) => {
    if (p) setVincularAb((n) => n + 1);
    setVincularRaw(p);
  };
  const [fSituacao, setFSituacao] = useEstadoDaTela(`${chave}:fSit`, () => doEndereco("situacao", search));

  useReiniciarNaTela(`${chave}:endereco`, search, () => {
    const a = doEndereco("aba", search);
    const sit = doEndereco("situacao", search);
    if (a === "parcelas" || a === "repasses" || a === "arquivos") setAba(a);
    if (sit) {
      setFSituacao(sit);
      setPageP(1);
    }
  });
  const [fConta, setFConta] = useEstadoDaTela(`${chave}:fConta`, "");
  const [fConc, setFConc] = useEstadoDaTela(`${chave}:fConc`, "");
  const [fDiv, setFDiv] = useEstadoDaTela(`${chave}:fDiv`, false);
  const [fRev, setFRev] = useEstadoDaTela(`${chave}:fRev`, false);
  const [fQ, setFQ] = useEstadoDaTela(`${chave}:fQ`, "");
  const [fDe, setFDe] = useEstadoDaTela(`${chave}:fDe`, "");
  const [fAte, setFAte] = useEstadoDaTela(`${chave}:fAte`, "");
  const [pageP, setPageP] = useEstadoDaTela(`${chave}:pageP`, 1);
  const [pageR, setPageR] = useEstadoDaTela(`${chave}:pageR`, 1);
  const [fRep, setFRep] = useEstadoDaTela(`${chave}:fRep`, "");

  const podeAcao = can("financeiro.baixar");

  const filtroP = {
    adquirente: ADQ,
    situacao: (fSituacao || undefined) as ParcelaAdq["situacao"] | undefined,
    conta: (fConta || undefined) as "casada" | "sem_conta" | undefined,
    conciliacao: (fConc || undefined) as "pendente" | "conciliada" | undefined,
    divergentes: fDiv || undefined,
    revisar: fRev || undefined,
    q: fQ || undefined,
    de: fDe || undefined,
    ate: fAte || undefined,
    page: pageP,
    per_page: registrosPorPagina,
  };

  const { executar: sincronizar, ocupado: ocupSync } = useAcaoUnicaDaTela(`${chave}:sync`, async () => {
    try {
      const x = await api.call(api.client.POST("/financeiro/cartoes/adquirentes/{adquirente}/sincronizar", { params: { path: { adquirente: ADQ } }, body: {} }));
      toast(x.mensagem);
      await invalidar();
    } catch (e) {
      toast(msgErro(e, `Não foi possível buscar na ${ADQ_NOME}.`), "erro");
    }
  });
  const { executar: reprocessar, ocupado: ocupReproc } = useAcaoUnicaDaTela(`${chave}:reproc`, async () => {
    try {
      const x = await api.call(api.client.POST("/financeiro/cartoes/adquirentes/{adquirente}/reprocessar", { params: { path: { adquirente: ADQ }, query: {} } }));
      toast(x.mensagem);
      await invalidar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });
  const { executar: conciliarTodos, ocupado: ocupLote } = useAcaoUnicaDaTela(`${chave}:lote`, async () => {
    try {
      const x = await api.call(api.client.POST("/financeiro/cartoes/adquirentes/{adquirente}/repasses/conciliar", { params: { path: { adquirente: ADQ }, query: {} } }));
      toast(
        `${x.conciliados} ${plural(x.conciliados, "repasse conciliado", "repasses conciliados")}${x.falhas ? ` · ${x.falhas} com problema` : ""}${x.pulados ? ` · ${x.pulados} sem linha única no extrato` : ""}.`,
        x.falhas ? "erro" : undefined,
      );
      await invalidar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });

  const { executar: soltarParcela, ocupado: ocupSoltar } = useAcaoUnicaDaTela(`${chave}:soltar`, async (p: ParcelaAdq) => {
    try {
      await api.call(api.client.POST("/financeiro/cartoes/parcelas/{id}/desvincular", { params: { path: { id: p.id } } }));
      toast("Parcela desvinculada da conta a receber.");
      await invalidar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });

  const { executar: revisarParcela, ocupado: ocupRevisar } = useAcaoUnicaDaTela(`${chave}:revisar`, async (p: ParcelaAdq) => {
    try {
      await api.call(api.client.POST("/financeiro/cartoes/parcelas/{id}/revisada", { params: { path: { id: p.id } } }));
      toast("Parcela marcada como revisada.");
      await invalidar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });

  const filtrar = (f: { situacao?: string; conta?: string; conc?: string; div?: boolean; rev?: boolean }) => {
    setAba("parcelas");
    setFSituacao(f.situacao ?? "");
    setFConta(f.conta ?? "");
    setFConc(f.conc ?? "");
    setFDiv(!!f.div);
    setFRev(!!f.rev);
    setPageP(1);
  };

  const limparFiltrosParcelas = () => {
    setFSituacao("");
    setFConta("");
    setFConc("");
    setFDiv(false);
    setFRev(false);
    setFDe("");
    setFAte("");
    setPageP(1);
  };

  const montarCartoes = (r: Schemas["ResumoAdquirente"] | undefined): { chave: string; rotulo: string; valor: string; nota: string; cor: string; on: boolean; ao: () => void }[] =>
    r
      ? [
          { chave: "a-receber", rotulo: "A receber da " + ADQ_NOME, valor: brl(r.a_receber_liquido), nota: `${r.a_receber_qtd} ${plural(r.a_receber_qtd, "parcela", "parcelas")}, líquido`, cor: "azul", on: aba === "parcelas" && fSituacao === "prevista", ao: () => filtrar({ situacao: "prevista" }) },
          { chave: "sem-baixa", rotulo: "Pagas, sem baixa", valor: brl(r.pagas_sem_baixa_liquido), nota: `${r.pagas_sem_baixa_qtd} ${plural(r.pagas_sem_baixa_qtd, "parcela aguardando", "parcelas aguardando")} do extrato`, cor: "laranja", on: aba === "parcelas" && fSituacao === "paga" && fConc === "pendente", ao: () => filtrar({ situacao: "paga", conc: "pendente" }) },
          { chave: "sem-conta", rotulo: "Sem conta a receber", valor: String(r.sem_conta_qtd), nota: "parcelas para vincular", cor: r.sem_conta_qtd ? "vermelho" : "neutro", on: aba === "parcelas" && fConta === "sem_conta", ao: () => filtrar({ conta: "sem_conta" }) },
          { chave: "divergentes", rotulo: "Taxa diferente da esperada", valor: String(r.divergentes_qtd), nota: r.divergentes_qtd ? `${brl(r.divergentes_excesso)} a mais` : `taxas do mês: ${brl(r.taxas_mes)}`, cor: r.divergentes_qtd ? "vermelho" : "verde", on: aba === "parcelas" && fDiv, ao: () => filtrar({ div: true }) },
          ...(r.revisar_qtd ? [{ chave: "revisar", rotulo: "Alteradas após o pagamento", valor: String(r.revisar_qtd), nota: "parcelas para conferir", cor: "laranja", on: aba === "parcelas" && fRev, ao: () => filtrar({ rev: true }) }] : []),
          {
            chave: "repasses",
            rotulo: "Repasses sem extrato",
            valor: brl(r.repasses_pendentes_valor),
            nota: `${r.repasses_pendentes_qtd} ${plural(r.repasses_pendentes_qtd, "depósito", "depósitos")}`,
            cor: "neutro",
            on: aba === "repasses" && fRep === "pendente",
            ao: () => {
              setAba("repasses");
              setFRep("pendente");
              setPageR(1);
            },
          },
        ]
      : [];

  const filtrosAtivosParcelas = [fSituacao, fConta, fConc, fDiv, fRev, fDe || fAte].filter(Boolean).length;

  return {
    adq,
    podeAcao,
    invalidar,
    registrosPorPagina,
    filtroP,
    aba,
    setAba,
    importar,
    importarAb,
    setImportar,
    config,
    configAb,
    setConfig,
    vincular,
    vincularAb,
    setVincular,
    conciliar,
    setConciliar,
    fSituacao,
    setFSituacao: (v: string) => {
      setFSituacao(v);
      setPageP(1);
    },
    fConta,
    setFConta: (v: string) => {
      setFConta(v);
      setPageP(1);
    },
    fConc,
    setFConc: (v: string) => {
      setFConc(v);
      setPageP(1);
    },
    fDiv,
    setFDiv: (v: boolean) => {
      setFDiv(v);
      setPageP(1);
    },
    fRev,
    setFRev: (v: boolean) => {
      setFRev(v);
      setPageP(1);
    },
    fQ,
    setFQ: (v: string) => {
      setFQ(v);
      setPageP(1);
    },
    fDe,
    setFDe: (v: string) => {
      setFDe(v);
      setPageP(1);
    },
    fAte,
    setFAte: (v: string) => {
      setFAte(v);
      setPageP(1);
    },
    pageP,
    setPageP,
    pageR,
    setPageR,
    fRep,
    setFRep: (v: string) => {
      setFRep(v);
      setPageR(1);
    },
    montarCartoes,
    filtrosAtivosParcelas,
    limparFiltrosParcelas,
    sincronizar,
    ocupSync,
    reprocessar,
    ocupReproc,
    conciliarTodos,
    ocupLote,
    soltarParcela,
    ocupSoltar,
    revisarParcela,
    ocupRevisar,
  };
}

export function useImportarCartoes(adq: Adq, abertura: number, onFeito: () => Promise<unknown>) {
  const toast = useToast();
  const chaveBase = `cartoes:${adq.id}:imp`;
  const chave = `${chaveBase}:ab:${abertura}`;
  const [arquivo, setArquivo] = useEstadoDaTela<File | null>(`${chave}:arquivo`, null);
  const [erro, setErro] = useEstadoDaTela(`${chave}:erro`, "");
  const [resultado, setResultado] = useEstadoDaTela<Schemas["ImportacaoAdquirente"] | null>(`${chave}:resultado`, null);

  const limpar = () => {
    setArquivo(null);
    setErro("");
    setResultado(null);
  };

  const { executar: enviar, ocupado: enviando } = useAcaoUnicaDaTela(`${chaveBase}:enviar`, async () => {
    if (!arquivo) return;
    setErro("");
    try {
      const x = await enviarArquivoCartao(adq.id, arquivo);
      setResultado(x);
      setArquivo(null);
      toast(x.mensagem);
      await onFeito();
    } catch (e) {
      setErro(msgErroCampo(e, ["arquivo"], "Não foi possível importar o arquivo."));
    }
  });

  const sujo = Boolean(arquivo) && !resultado;
  const motivoDesabilitado = !arquivo ? "Selecione o arquivo da adquirente." : "";

  return { arquivo, setArquivo, erro, enviando, resultado, enviar, limpar, sujo, motivoDesabilitado };
}

export function useConfigCartoes(
  adq: Adq,
  inicial: Schemas["ConfigAdquirente"],
  abertura: number,
  planoDados: Schemas["FinPlanoConta"][] | undefined,
  onClose: () => void,
  onFeito: () => Promise<unknown>,
) {
  const toast = useToast();
  const chaveBase = `cartoes:${adq.id}:${inicial.loja_id}:cfg`;
  const chave = `${chaveBase}:ab:${abertura}`;
  const base = {
    codigo: inicial.codigo_afiliacao,
    conta: inicial.conta_bancaria_id ?? "",
    planoTaxa: inicial.plano_taxa_id ?? "",
    dias: String(inicial.tolerancia_dias),
    tolValor: inicial.tolerancia_valor,
    mdrC: inicial.mdr_credito,
    mdrD: inicial.mdr_debito,
    tolTaxa: inicial.tolerancia_taxa,
  };
  const [f, setF] = useEstadoDaTela(`${chave}:f`, () => base);
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${chave}:erros`, {});
  const [salvo, setSalvo] = useEstadoDaTela(`${chave}:salvo`, false);
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);

  const set = <K extends keyof typeof base>(k: K, v: (typeof base)[K]) => {
    setSalvo(false);
    setF((x) => ({ ...x, [k]: v }));
  };

  const limpar = () => {
    setF(base);
    setErros({});
    setSalvo(false);
  };

  const despesas = (planoDados ?? []).filter((p) => p.nivel === 3 && p.movimentacao === "pagamento" && p.ativo);

  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela(`${chaveBase}:salvar`, async () => {
    setErros({});
    try {
      await api.call(
        api.client.PUT("/financeiro/cartoes/adquirentes/{adquirente}/config", {
          params: { path: { adquirente: adq.id } },
          body: {
            loja_id: inicial.loja_id, // grava na loja cujos dados estão na janela
            codigo_afiliacao: f.codigo,
            conta_bancaria_id: f.conta || "00000000-0000-0000-0000-000000000000",
            plano_taxa_id: f.planoTaxa || "00000000-0000-0000-0000-000000000000",
            tolerancia_dias: Number(f.dias) || 0,
            tolerancia_valor: f.tolValor,
            mdr_credito: f.mdrC,
            mdr_debito: f.mdrD,
            tolerancia_taxa: f.tolTaxa,
          },
        }),
      );
      toast("Configuração salva. As taxas esperadas já valem para as parcelas importadas.");
      setSalvo(true);
      limpar();
      await onFeito();
      onClose();
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) {
        setErros(e.fields);
        irParaErro();
      } else {
        toast(msgErro(e), "erro");
      }
    }
  });

  const sujo = !salvo && JSON.stringify(f) !== JSON.stringify(base);

  return { despesas, f, set, erros, salvando, salvar, limpar, sujo };
}

export function useVincularParcelaAcao(parcela: ParcelaAdq, abertura: number, onClose: () => void, onFeito: () => Promise<unknown>) {
  const toast = useToast();
  const [q, setQ] = useEstadoDaTela(`cartoes:vinc:${parcela.id}:ab:${abertura}:q`, "");
  const { executar: vincular, ocupado } = useAcaoUnicaDaTela(`cartoes:vinc:${parcela.id}:acao`, async (idLanc: string) => {
    try {
      await api.call(api.client.POST("/financeiro/cartoes/parcelas/{id}/vincular", { params: { path: { id: parcela.id } }, body: { lancamento_id: idLanc } }));
      toast("Parcela vinculada à conta a receber.");
      await onFeito();
      onClose();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  });
  return { q, setQ, vincular, ocupado };
}

export function useConciliarRepasseAcao(repasse: RepasseAdq, onClose: () => void, onFeito: () => Promise<unknown>) {
  const toast = useToast();
  const [linhaEnviando, setLinhaEnviando] = useEstadoDaTela(`cartoes:rep:${repasse.id}:linha`, "");
  const { confirm, node: avisoMaquininha } = useConfirm();
  const { executar, ocupado } = useAcaoUnicaDaTela(`cartoes:rep:${repasse.id}:acao`, async (fn: () => Promise<void>) => {
    await fn();
  });

  const conciliar = async (linha: string) => {
    setLinhaEnviando(linha);
    try {
      const feito = await naMaquininha(confirm, (confirmar) =>
        chamarComTrava(executar, () =>
          api.call(
            api.client.POST("/financeiro/cartoes/repasses/{id}/conciliar", {
              params: { path: { id: repasse.id } },
              body: { linha_id: linha, confirmar_cobranca_na_maquininha: confirmar || undefined },
            }),
          ),
        ),
      );
      if (!feito || !feito.rodou) return;
      toast("Repasse conciliado: as contas a receber foram baixadas e a taxa lançada como despesa.");
      await onFeito();
      onClose();
    } catch (e) {
      toast(msgErro(e), "erro");
    } finally {
      setLinhaEnviando("");
    }
  };

  return { conciliar, ocupado, linhaEnviando, avisoMaquininha };
}
