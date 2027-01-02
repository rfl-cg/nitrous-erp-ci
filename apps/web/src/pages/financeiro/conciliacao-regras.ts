// Lógica compartilhada entre as vistas de computador/tablet e celular da conciliação bancária (CEL-14A):
// lista de extratos, importação OFX, conferência linha a linha, divisão, lote e regras salvas.
// O estado das aberturas, filtros, rascunhos e travas de envio vive em `EstadoDaTela`, acima das duas vistas,
// para sobreviver à rotação do aparelho sem perder dados nem enviar duas vezes.
import { ApiError, type Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef } from "react";
import { capitalizar } from "../../lib/datas";
import { msgErroCampo, msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela, useReiniciarNaTela, useTelaAberta } from "../../lib/estado-da-tela";
import { doEndereco } from "../../lib/filtro-endereco";
import { brl, contagem, plural } from "../../lib/format";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { arred, parseNum } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { useSegurarVoltar } from "../../ui/celular/useSegurarVoltar";
import { useConfirm, useToast } from "../../ui/ui";
import { contasDoPlano, errosDe, naMaquininha, type useFinContas, type useFinFormas } from "./comum";

type ContasBancariasItens = NonNullable<ReturnType<typeof useFinContas>["data"]>["items"];
type FormasPagamentoDados = ReturnType<typeof useFinFormas>["data"];

export const OPEN_FINANCE_MOTIVO = "Integração automática com o banco: aguarda decisão de fornecedor e custo";
export const PASSA_DO_SALDO = "O valor do banco excede o saldo em aberto";

export type Extrato = Schemas["ExtratoBancario"];
export type PreviaExtrato = Schemas["ExtratoPrevia"];
export type LinhaExtrato = Schemas["ExtratoLinhaBancaria"];
export type CandidatoConc = Schemas["CandidatoConciliacao"];
export type ResultadoLote = Schemas["ResultadoLote"];
export type LoteConc = Schemas["LoteConciliacao"];
export type RegraConc = Schemas["RegraConciliacao"];
export type RegraConcInput = Schemas["RegraConciliacaoInput"];
export type PedidoLote = { linha_ids?: string[]; limite?: number };

export const SITUACAO_EXTRATO = [
  { value: "", label: "Todas" },
  { value: "andamento", label: "Em andamento" },
  { value: "concluida", label: "Concluída" },
] as const;

export const REGRA_CONC: Record<string, string> = {
  cpf_cnpj: "CPF/CNPJ + valor",
  exata: "Exata (valor e vencimento)",
  aproximada: "Aproximada (±5 dias)",
  descricao: "Descrição parecida (≥ 80%)",
  manual: "Selecionada por você",
  nova: "Lançamento criado da linha",
  salva: "Regra salva",
  tolerancia: "Regra salva (dentro da tolerância)",
  divisao: "Linha dividida em vários lançamentos",
};

/** Explicação curta exibida no selo do celular (desenho `conciliacao.webp`). */
export const MOTIVO_SUGESTAO: Record<string, string> = {
  cpf_cnpj: "CPF/CNPJ e valor coincidem",
  exata: "Valor e data coincidem",
  aproximada: "Valor igual e data próxima",
  descricao: "Descrição semelhante",
  manual: "Selecionada por você",
  nova: "Lançamento criado do extrato",
  salva: "Regra salva",
  tolerancia: "Regra salva (dentro da tolerância)",
  divisao: "Linha dividida",
};

export const ORIGEM_PROPOSTA: Record<string, string> = { regra: "Regra", sugestao: "Sugestão", tolerancia: "Tolerância" };
export const LIMITES_LOTE = [80, 90, 95, 98] as const;

export const FILTROS_LINHAS = [
  { value: "pendente", label: "Pendentes" },
  { value: "", label: "Todas" },
  { value: "conciliada", label: "Conciliadas" },
  { value: "ignorada", label: "Ignoradas" },
] as const;

export const ACOES_REGRA = [
  { value: "criar", label: "Criar o lançamento e baixar" },
  { value: "baixar", label: "Baixar um lançamento em aberto de valor igual" },
] as const;

export function sentidosDaRegra(acao: "criar" | "baixar") {
  return [
    { value: "saida", label: "Saída (pagamento)" },
    { value: "entrada", label: "Entrada (recebimento)" },
    ...(acao === "baixar" ? [{ value: "ambos", label: "Entrada ou saída" }] : []),
  ];
}

export const POR_PAGINA_CONFERIR = 50;

export const tipoDaLinha = (l: LinhaExtrato): "receber" | "pagar" => (parseNum(l.valor) > 0 ? "receber" : "pagar");

export function formatarValorExtrato(v: string): { negativo: boolean; texto: string } {
  const n = parseNum(v);
  return { negativo: n < 0, texto: n < 0 ? `− ${brl(Math.abs(n))}` : brl(n) };
}

/** «2 lançamentos criados, 3 baixados» (UX-69); `comLancamento` fora só no lote, que já fala «criados» sem o substantivo. */
export function resumoMovimento(criados: number, baixados: number, comLancamento = true) {
  const c = comLancamento ? contagem(criados, "lançamento criado", "lançamentos criados") : contagem(criados, "criado", "criados");
  return `${c}, ${contagem(baixados, "baixado", "baixados")}`;
}

/** Nome, texto e sentido sugeridos para uma regra nascida de uma linha do extrato. */
export function regraInicialDaLinha(l: LinhaExtrato) {
  const palavra = (l.descricao.match(/[A-Za-zÀ-ÿ]{4,}/g) ?? [l.descricao]).find((p) => !/^(pix|ted|doc|pagto|pagamento|recebido|recebida|transf)$/i.test(p)) ?? l.descricao;
  const texto = palavra.toUpperCase();
  const nome = capitalizar(palavra.toLowerCase());
  return { nome, texto, sentido: tipoDaLinha(l) === "receber" ? ("entrada" as const) : ("saida" as const), acao: "criar" as const };
}

/** Executa uma chamada protegida por `useAcaoUnicaDaTela`, devolvendo se rodou de fato (false = já havia envio em curso). */
export async function chamarComTrava<T>(executar: (fn: () => Promise<void>) => Promise<void>, fn: () => Promise<T>): Promise<{ rodou: true; valor: T } | { rodou: false }> {
  let resultado: { rodou: true; valor: T } | { rodou: false } = { rodou: false };
  await executar(async () => {
    resultado = { rodou: true, valor: await fn() };
  });
  return resultado;
}

/** Envia o arquivo OFX com a conta escolhida (multipart), para a prévia ou para a importação. */
export async function enviarExtrato<T>(path: string, conta: string, arquivo: File): Promise<T> {
  return api.upload<T>(path, arquivo, arquivo.name, "POST", { campos: { conta_id: conta } });
}

/* ==================== Ganchos de consulta (cada componente trata o erro) ==================== */

export function useExtratosListaQuery(filtro: { conta_id?: string; situacao?: "andamento" | "concluida"; de?: string; ate?: string; loja_id?: undefined; page: number; per_page: number }, registrosPorPagina: number) {
  return useQuery({
    queryKey: ["fin-extratos", filtro, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/financeiro/extratos", { params: { query: filtro } })),
    placeholderData: keepPreviousData,
  });
}

export function useExtratoLinhasQuery(id: string, query: { situacao?: "pendente" | "conciliada" | "ignorada"; q?: string; page: number; per_page: number }) {
  return useQuery({
    queryKey: ["fin-extrato-linhas", id, query],
    queryFn: () => api.call(api.client.GET("/financeiro/extratos/{id}/linhas", { params: { path: { id }, query } })),
    placeholderData: keepPreviousData,
  });
}

export function useExtratoLotesQuery(id: string) {
  return useQuery({
    queryKey: ["fin-lotes", id],
    queryFn: () => api.call(api.client.GET("/financeiro/extratos/{id}/lotes", { params: { path: { id } } })),
  });
}

export function useCandidatosDividirQuery(extrato: string, linhaId: string, q: string) {
  return useQuery({
    queryKey: ["fin-candidatos-dividir", extrato, linhaId, q],
    queryFn: () =>
      api.call(api.client.GET("/financeiro/extratos/{id}/linhas/{linha_id}/candidatos", { params: { path: { id: extrato, linha_id: linhaId }, query: { q: q || undefined, agrupar: true } } })),
    placeholderData: keepPreviousData,
  });
}

export function useCandidatosLinhaQuery(extrato: string, linhaId: string, q: string) {
  return useQuery({
    queryKey: ["fin-candidatos", extrato, linhaId, q],
    queryFn: () => api.call(api.client.GET("/financeiro/extratos/{id}/linhas/{linha_id}/candidatos", { params: { path: { id: extrato, linha_id: linhaId }, query: { q: q || undefined } } })),
    placeholderData: keepPreviousData,
  });
}

export function useRegrasConcQuery() {
  return useQuery({
    queryKey: ["fin-regras-conc"],
    queryFn: () => api.call(api.client.GET("/financeiro/conciliacao/regras", { params: { query: {} } })),
  });
}

/* ==================== 1. Lista de extratos + Importação OFX ==================== */

export function useConciliacaoListaEstado() {
  const registrosPorPagina = useRegistrosPorPagina();
  const search = useLocation({ select: (l) => l.searchStr });
  const [importar, setImportarRaw] = useEstadoDaTela("conc:importar", () => doEndereco("importar", search) === "1");
  const [importarAb, setImportarAb] = useEstadoDaTela("conc:importar:ab", 0);
  const [conta, setConta] = useEstadoDaTela("conc:conta", () => doEndereco("conta_id", search));
  const [situacao, setSituacao] = useEstadoDaTela("conc:situacao", () => doEndereco("situacao", search));
  const [de, setDe] = useEstadoDaTela("conc:de", () => doEndereco("de", search));
  const [ate, setAte] = useEstadoDaTela("conc:ate", () => doEndereco("ate", search));
  const [busca, setBuscaRaw] = useEstadoDaTela("conc:busca", false);
  const [buscaAb, setBuscaAb] = useEstadoDaTela("conc:busca:ab", 0);
  const [page, setPage] = useEstadoDaTela("conc:page", 1);

  const setImportar = (abrir: boolean) => {
    if (abrir && !importar) setImportarAb((n) => n + 1);
    setImportarRaw(abrir);
  };
  const setBusca = (abrir: boolean) => {
    if (abrir && !busca) setBuscaAb((n) => n + 1);
    setBuscaRaw(abrir);
  };

  useReiniciarNaTela("conc:endereco", search, () => {
    const imp = doEndereco("importar", search);
    const c = doEndereco("conta_id", search);
    const sit = doEndereco("situacao", search);
    const d = doEndereco("de", search);
    const a = doEndereco("ate", search);
    if (imp === "1") {
      setImportarAb((n) => n + 1);
      setImportarRaw(true);
    }
    if (c || sit || d || a) {
      setConta(c);
      setSituacao(sit);
      setDe(d);
      setAte(a);
      setPage(1);
    }
  });

  const filtro = {
    conta_id: conta || undefined,
    situacao: (situacao || undefined) as "andamento" | "concluida" | undefined,
    de: de || undefined,
    ate: ate || undefined,
    loja_id: undefined,
    page,
    per_page: registrosPorPagina,
  };
  const filtrado = !!(conta || situacao || de || ate);
  const filtrosAtivos = [conta, de || ate].filter(Boolean).length;

  const limparFiltros = () => {
    setConta("");
    setSituacao("");
    setDe("");
    setAte("");
    setPage(1);
  };

  return {
    registrosPorPagina,
    filtro,
    importar,
    importarAb,
    setImportar,
    conta,
    setConta: (v: string) => {
      setConta(v);
      setPage(1);
    },
    situacao,
    setSituacao: (v: string) => {
      setSituacao(v);
      setPage(1);
    },
    de,
    setDe: (v: string) => {
      setDe(v);
      setPage(1);
    },
    ate,
    setAte: (v: string) => {
      setAte(v);
      setPage(1);
    },
    busca,
    buscaAb,
    setBusca,
    page,
    setPage,
    filtrado,
    filtrosAtivos,
    limparFiltros,
  };
}

export function useImportarExtrato(contasItens: ContasBancariasItens, onClose: () => void, abertura = 0, escopo = "conc") {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const opcoes = contasItens.filter((c) => c.ativo && c.integracao !== "open_finance");
  const chave = `${escopo}:imp:ab:${abertura}`;
  const [conta, setConta] = useEstadoDaTela(`${chave}:conta`, "");
  const [arquivo, setArquivo] = useEstadoDaTela<File | null>(`${chave}:arquivo`, null);
  const [previa, setPrevia] = useEstadoDaTela<PreviaExtrato | null>(`${chave}:previa`, null);
  const [erro, setErro] = useEstadoDaTela(`${chave}:erro`, "");
  const [lendo, setLendo] = useEstadoDaTela(`${chave}:lendo`, false);
  const [salvo, setSalvo] = useEstadoDaTela(`${chave}:salvo`, false);
  const [lidoPara, setLidoPara] = useEstadoDaTela<{ arquivo: File | null; contaId: string }>(`${chave}:lido`, { arquivo: null, contaId: "" });
  const contaId = conta || opcoes.find((c) => c.integracao === "ofx")?.id || opcoes[0]?.id || "";

  const limpar = () => {
    setConta("");
    setArquivo(null);
    setPrevia(null);
    setErro("");
    setLendo(false);
    setSalvo(false);
    setLidoPara({ arquivo: null, contaId: "" });
  };

  const estadoRef = useRef({ lidoPara, previa, erro });
  estadoRef.current = { lidoPara, previa, erro };

  useEffect(() => {
    if (!arquivo || !contaId) {
      setPrevia(null);
      setErro("");
      setLendo(false);
      return;
    }
    const { lidoPara: lp, previa: pr, erro: er } = estadoRef.current;
    if (lp.arquivo === arquivo && lp.contaId === contaId && (pr !== null || er !== "")) {
      setLendo(false);
      return;
    }
    setPrevia(null);
    setErro("");
    setLidoPara({ arquivo, contaId });
    let vivo = true;
    setLendo(true);
    enviarExtrato<PreviaExtrato>("/financeiro/extratos/previa", contaId, arquivo)
      .then((p) => {
        if (vivo) setPrevia(p);
      })
      .catch((e) => {
        if (vivo) setErro(msgErroCampo(e, ["arquivo", "conta_id"], "Não foi possível ler o arquivo."));
      })
      .finally(() => {
        if (vivo) setLendo(false);
      });
    return () => {
      vivo = false;
    };
  }, [arquivo, contaId, setPrevia, setErro, setLendo, setLidoPara]);

  const { executar: importar, ocupado: enviando } = useAcaoUnicaDaTela("conc-importar", async () => {
    if (!arquivo || !contaId) return;
    try {
      const r = await enviarExtrato<Schemas["ExtratoImportado"]>("/financeiro/extratos", contaId, arquivo);
      qc.invalidateQueries({ queryKey: ["fin-extratos"] });
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      setSalvo(true);
      limpar();
      onClose();
      if (r.extrato_id) {
        toast(`${r.novas} ${plural(r.novas, "linha importada", "linhas importadas")}${r.ja_importadas ? ` · ${r.ja_importadas} ${plural(r.ja_importadas, "já estava importada", "já estavam importadas")}` : ""}`);
        void nav({ to: "/financeiro/conciliacao/$id", params: { id: r.extrato_id }, ignoreBlocker: true });
      } else {
        toast("Todas as linhas deste arquivo já haviam sido importadas.");
      }
    } catch (e) {
      setErro(msgErroCampo(e, ["arquivo"], "Não foi possível concluir."));
    }
  });

  const motivoDesabilitado = !contaId
    ? "Selecione uma conta bancária."
    : !arquivo
      ? "Selecione um arquivo .OFX."
      : lendo
        ? "Aguarde a leitura do arquivo."
        : !previa
          ? erro || "Aguarde a leitura do arquivo."
          : previa.novas === 0
            ? "Todas as linhas deste arquivo já estão importadas."
            : "";

  return {
    opcoes,
    contaId,
    setConta,
    arquivo,
    setArquivo: (f: File | null) => {
      setSalvo(false);
      setArquivo(f);
    },
    previa,
    erro,
    lendo,
    enviando,
    importar,
    limpar,
    sujo: !salvo && Boolean(arquivo),
    motivoDesabilitado,
  };
}

/* ==================== 2. Conferência do extrato ==================== */

export function useConciliacaoConferirEstado(id: string) {
  const can = useCan();
  const [filtro, setFiltro] = useEstadoDaTela(`conferir:${id}:filtro`, "pendente");
  const [q, setQ] = useEstadoDaTela(`conferir:${id}:q`, "");
  const [page, setPage] = useEstadoDaTela(`conferir:${id}:page`, 1);
  const [sel, setSel] = useEstadoDaTela(`conferir:${id}:sel`, "");
  const [outro, setOutroRaw] = useEstadoDaTela(`conferir:${id}:outro`, false);
  const [outroAb, setOutroAb] = useEstadoDaTela(`conferir:${id}:outro:ab`, 0);
  const [criar, setCriarRaw] = useEstadoDaTela(`conferir:${id}:criar`, false);
  const [criarAb, setCriarAb] = useEstadoDaTela(`conferir:${id}:criar:ab`, 0);
  const [marc, setMarc] = useEstadoDaTela<string[]>(`conferir:${id}:marc`, []);
  const [limite, setLimite] = useEstadoDaTela(`conferir:${id}:limite`, 90);
  const [lote, setLoteRaw] = useEstadoDaTela<PedidoLote | null>(`conferir:${id}:lote`, null);
  const [loteAb, setLoteAb] = useEstadoDaTela(`conferir:${id}:lote:ab`, 0);
  const [dividir, setDividirRaw] = useEstadoDaTela(`conferir:${id}:dividir`, false);
  const [dividirAb, setDividirAb] = useEstadoDaTela(`conferir:${id}:dividir:ab`, 0);
  const [regraDe, setRegraDeRaw] = useEstadoDaTela<LinhaExtrato | null>(`conferir:${id}:regraDe`, null);
  const [regraDeAb, setRegraDeAb] = useEstadoDaTela(`conferir:${id}:regraDe:ab`, 0);
  const [importar, setImportarRaw] = useEstadoDaTela(`conferir:${id}:importar`, false);
  const [importarAb, setImportarAb] = useEstadoDaTela(`conferir:${id}:importar:ab`, 0);

  const setOutro = (abrir: boolean) => {
    if (abrir && !outro) setOutroAb((n) => n + 1);
    setOutroRaw(abrir);
  };
  const setCriar = (abrir: boolean) => {
    if (abrir && !criar) setCriarAb((n) => n + 1);
    setCriarRaw(abrir);
  };
  const setLote = (p: PedidoLote | null) => {
    if (p) setLoteAb((n) => n + 1);
    setLoteRaw(p);
  };
  const setDividir = (abrir: boolean) => {
    if (abrir && !dividir) setDividirAb((n) => n + 1);
    setDividirRaw(abrir);
  };
  const setRegraDe = (l: LinhaExtrato | null) => {
    if (l) setRegraDeAb((n) => n + 1);
    setRegraDeRaw(l);
  };
  const setImportar = (abrir: boolean) => {
    if (abrir && !importar) setImportarAb((n) => n + 1);
    setImportarRaw(abrir);
  };

  const podeBaixar = can("financeiro.baixar");
  const query = {
    situacao: (filtro || undefined) as "pendente" | "conciliada" | "ignorada" | undefined,
    q: q || undefined,
    page,
    per_page: POR_PAGINA_CONFERIR,
  };

  return {
    podeBaixar,
    query,
    filtro,
    setFiltro: (v: string) => {
      setFiltro(v);
      setPage(1);
    },
    q,
    setQ: (v: string) => {
      setQ(v);
      setPage(1);
    },
    page,
    setPage,
    sel,
    setSel,
    outro,
    outroAb,
    setOutro,
    criar,
    criarAb,
    setCriar,
    marc,
    setMarc,
    limite,
    setLimite,
    lote,
    loteAb,
    setLote,
    dividir,
    dividirAb,
    setDividir,
    regraDe,
    regraDeAb,
    setRegraDe,
    importar,
    importarAb,
    setImportar,
  };
}

export function useConciliacaoConferirAcoes(
  id: string,
  linhas: LinhaExtrato[],
  estado: ReturnType<typeof useConciliacaoConferirEstado>,
) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const { comGerente, node: gerenteNode } = useCodigoGerente();

  const { executar: executarLinha, ocupado: ocupadoLinha } = useAcaoUnicaDaTela(`conferir:${id}:acao`, async (fn: () => Promise<void>) => {
    await fn();
  });
  const { executar: executarDesfazerLote, ocupado: ocupadoDesfazerLote } = useAcaoUnicaDaTela(`conferir:${id}:desfazer-lote`, async (b: LoteConc) => {
    try {
      const r = await api.call(api.client.POST("/financeiro/extratos/{id}/lotes/{lote_id}/desfazer", { params: { path: { id, lote_id: b.id } } }));
      if (r.modo === "revertido") toast(`Nada foi desfeito: ${r.itens.find((i) => i.situacao === "falha")?.motivo ?? "uma linha não pôde ser desfeita"}`, "erro");
      else toast(`Lote desfeito: ${r.conciliadas} ${plural(r.conciliadas, "linha voltou", "linhas voltaram")} para pendente`);
      refresh();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });
  const ocupado = ocupadoLinha || ocupadoDesfazerLote;
  // qual ação da linha está em curso: `ocupado` desabilita todas, mas só ela diz o que está fazendo
  const [fazendo, setFazendo] = useEstadoDaTela<"" | "conciliar" | "ignorar" | "desfazer">(`conferir:${id}:fazendo`, "");
  const naLinha = <T,>(acao: "conciliar" | "ignorar" | "desfazer", pedir: () => Promise<T>) =>
    chamarComTrava(executarLinha, () => {
      setFazendo(acao);
      return pedir().finally(() => setFazendo(""));
    });

  const atual = linhas.find((l) => l.id === estado.sel) ?? linhas[0];

  const { sel, setSel } = estado;
  useEffect(() => {
    if (atual && atual.id !== sel) {
      setSel(atual.id);
    }
  }, [atual, sel, setSel]);

  const refresh = () => {
    qc.invalidateQueries({ queryKey: ["fin-extrato-linhas", id] });
    qc.invalidateQueries({ queryKey: ["fin-lotes", id] });
    qc.invalidateQueries({ queryKey: ["fin-regras-conc"] });
    qc.invalidateQueries({ queryKey: ["fin-extratos"] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
    qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };

  const avancarParaProxima = (l: LinhaExtrato) => {
    const i = linhas.findIndex((x) => x.id === l.id);
    const prox = linhas.slice(i + 1).find((x) => x.situacao === "pendente") ?? linhas.find((x) => x.id !== l.id && x.situacao === "pendente");
    if (prox && estado.filtro === "pendente") estado.setSel(prox.id);
  };

  const path = (l: LinhaExtrato) => ({ params: { path: { id, linha_id: l.id } } });

  const conciliar = async (l: LinhaExtrato, c: CandidatoConc) => {
    try {
      const feito = await naMaquininha(confirm, (confirmar) =>
        comGerente((codigo_gerente) =>
          naLinha("conciliar", () =>
            api.call(
              api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/conciliar", {
                ...path(l),
                body: {
                  lancamento_id: c.lancamento_id,
                  baixa_id: c.baixa_id ?? undefined,
                  regra: (c.regra || "manual") as "manual",
                  confirmar_cobranca_na_maquininha: confirmar || undefined,
                  codigo_gerente,
                },
              }),
            ),
          ),
        ),
      );
      if (!feito || !feito.rodou) return;
      toast(c.baixa_id ? "Conciliada: vinculada à baixa existente" : "Conciliada: lançamento baixado com a data do banco");
      avancarParaProxima(l);
      refresh();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };

  const ignorar = async (l: LinhaExtrato) => {
    try {
      const feito = await naLinha("ignorar", () => api.call(api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/ignorar", path(l))));
      if (!feito.rodou) return;
      toast("Linha ignorada");
      avancarParaProxima(l);
      refresh();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };

  const desfazer = async (l: LinhaExtrato, protegido = false) => {
    if (l.situacao === "conciliada" && (l.baixa_criada || l.lancamento_criado)) {
      const msg = l.lancamento_criado
        ? "A baixa é estornada e o lançamento criado a partir desta linha é cancelado."
        : "A baixa registrada por esta conciliação é estornada e o lançamento volta a ficar em aberto.";
      if (!(await confirm("Desfazer a conciliação?", msg, "Desfazer", true, undefined, protegido))) return;
    }
    try {
      const feito = await naLinha("desfazer", () => api.call(api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/desfazer", path(l))));
      if (!feito.rodou) return;
      toast("Linha retornada para pendente");
      avancarParaProxima(l);
      refresh();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };

  const aceitarProposta = async (l: LinhaExtrato) => {
    try {
      const feito = await naLinha("conciliar", async () => {
        const r = await api.call(api.client.POST("/financeiro/extratos/{id}/lote", { params: { path: { id } }, body: { linha_ids: [l.id] } }));
        if (r.itens.some((i) => i.pede_codigo_gerente)) {
          estado.setLote({ linha_ids: [l.id] });
          return null;
        }
        return r;
      });
      if (!feito.rodou || feito.valor === null) return;
      // o motivo da recusa vai direto para o aviso: lançado como erro, ele virava «Não foi possível concluir.»
      if (feito.valor.falhas > 0) return toast(feito.valor.itens.find((i) => i.situacao === "falha")?.motivo ?? "Não foi possível conciliar.", "erro");
      toast("Proposta aceita");
      avancarParaProxima(l);
      refresh();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };

  const desfazerLote = async (b: LoteConc, protegido = false) => {
    const msg = `${plural(b.restantes, "A 1 linha deste lote volta", `As ${b.restantes} linhas deste lote voltam`)} para pendente: as baixas registradas pelo lote são estornadas e os lançamentos criados são cancelados. Se uma delas não puder ser desfeita (período fechado, por exemplo), nada é desfeito.`;
    if (!(await confirm("Desfazer o lote inteiro?", msg, "Desfazer lote", true, undefined, protegido))) return;
    await executarDesfazerLote(b);
  };

  const marcadas = estado.marc.filter((m) => linhas.some((l) => l.id === m && l.situacao === "pendente"));
  const alterna = (lid: string) => estado.setMarc((x) => (x.includes(lid) ? x.filter((i) => i !== lid) : [...x, lid]));

  return { atual, ocupado, fazendo, marcadas, alterna, refresh, conciliar, ignorar, desfazer, aceitarProposta, desfazerLote, node, gerenteNode };
}

// Falha sem motivo vindo do servidor: diz o que não se concluiu e o que conferir antes de repetir.
const FALHA_DO_LOTE = "Não foi possível processar o lote. Feche esta janela e confira as linhas do extrato antes de tentar novamente.";

function assinaturaLote(r: ResultadoLote) {
  return JSON.stringify({
    conciliadas: r.conciliadas,
    criados: r.criados,
    baixados: r.baixados,
    falhas: r.falhas,
    total: r.total,
    itens: r.itens.map((i) => [i.linha_id, i.situacao, i.valor, i.acao, i.destino, i.motivo ?? "", !!i.pede_codigo_gerente]),
  });
}

export function useLoteModal(extrato: string, pedido: PedidoLote, abertura: number, onDone: (r: ResultadoLote) => void) {
  const chave = `lote:${extrato}:${JSON.stringify(pedido)}:ab:${abertura}`;
  const [prev, setPrev] = useEstadoDaTela<ResultadoLote | null>(`${chave}:prev`, null);
  const [erro, setErro] = useEstadoDaTela(`${chave}:erro`, "");
  const [codigo, setCodigo] = useEstadoDaTela<string | undefined>(`${chave}:codigo`, undefined);
  const [pedindo, setPedindo] = useEstadoDaTela<{ erro?: string } | null>(`${chave}:pedindo`, null);
  // `fechada`: a pessoa desistiu desta abertura (Cancelar, X, Esc ou «voltar»). `gravando`: o pedido que grava já saiu, e
  // daí em diante a janela fica até a resposta, porque fechar pareceria cancelar.
  const [janela] = useEstadoDaTela<{ fechada: boolean }>(`${chave}:janela`, () => ({ fechada: false }));
  const [gravando, setGravando] = useEstadoDaTela(`${chave}:gravando`, false);
  const telaAberta = useTelaAberta();
  const guarda = useSegurarVoltar(gravando);

  const descartar = () => {
    janela.fechada = true;
    setPrev(null);
    setErro("");
    setCodigo(undefined);
    setPedindo(null);
  };

  const chamar = (extra: { simular?: boolean; parcial?: boolean; codigo_gerente?: string }) =>
    api.call(api.client.POST("/financeiro/extratos/{id}/lote", { params: { path: { id: extrato } }, body: { ...pedido, codigo_gerente: codigo, ...extra } }));

  const liberar = async (c: string) => {
    setErro("");
    try {
      setPrev(await chamar({ simular: true, codigo_gerente: c }));
      setCodigo(c);
      setPedindo(null);
    } catch (e) {
      const msg = e instanceof ApiError ? e.fields.codigo_gerente : undefined;
      if (msg) return setPedindo({ erro: msg });
      setPedindo(null);
      setErro(msgErroSimples(e, FALHA_DO_LOTE));
    }
  };

  useEffect(() => {
    if (prev) return;
    let vivo = true;
    setErro("");
    chamar({ simular: true })
      .then((r) => {
        if (vivo) setPrev(r);
      })
      .catch((e) => {
        if (vivo) setErro(msgErroSimples(e, FALHA_DO_LOTE));
      });
    return () => {
      vivo = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- simula uma vez por abertura enquanto não houver prévia
  }, [chave]);

  const { executar: aceitar, ocupado: rodando } = useAcaoUnicaDaTela(`${chave}:aplicar`, async (parcial: boolean) => {
    setErro("");
    try {
      if (prev) {
        const atual = await chamar({ simular: true, parcial });
        if (janela.fechada || !telaAberta()) return;
        if (assinaturaLote(atual) !== assinaturaLote(prev)) {
          setPrev(atual);
          setErro("As linhas mudaram desde a simulação. Confira os novos números antes de confirmar.");
          return;
        }
      }
      setGravando(true);
      const r = await chamar({ parcial });
      // na mesma passada do fechamento: as duas camadas do histórico (a da folha e a que segura o «voltar») saem juntas
      setGravando(false);
      if (r.modo === "aplicado") {
        descartar();
        onDone(r);
      } else {
        setPrev(r);
      }
    } catch (e) {
      setGravando(false);
      setErro(msgErroSimples(e, FALHA_DO_LOTE));
    }
  });

  const falhas = (prev?.itens ?? []).filter((i) => i.situacao === "falha");
  const porOrigem = (o: string) => (prev?.itens ?? []).filter((i) => i.origem === o && i.situacao !== "falha").length;
  const partes = [
    porOrigem("regra") && `${porOrigem("regra")} por regra`,
    porOrigem("sugestao") && `${porOrigem("sugestao")} por sugestão`,
    porOrigem("tolerancia") && `${porOrigem("tolerancia")} por tolerância`,
  ].filter(Boolean);
  const ok = prev?.conciliadas ?? 0;

  return { prev, erro, rodando, gravando, guarda, pedindo, setPedindo, liberar, aceitar, descartar, falhas, partes, ok };
}

export function useDividirLinha(extrato: string, l: LinhaExtrato, cands: CandidatoConc[], abertura: number, onDone: () => void) {
  const chave = `dividir:${extrato}:${l.id}:ab:${abertura}`;
  const alvo = Math.abs(parseNum(l.valor));
  const [esc, setEsc] = useEstadoDaTela<string[]>(`${chave}:esc`, []);
  const [tol, setTol] = useEstadoDaTela(`${chave}:tol`, "");
  const [erro, setErro] = useEstadoDaTela(`${chave}:erro`, "");
  const [salvo, setSalvo] = useEstadoDaTela(`${chave}:salvo`, false);
  const [todos] = useEstadoDaTela<Record<string, CandidatoConc>>(`${chave}:todos`, () => ({}));
  const { confirm, node: confirmacao } = useConfirm();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const { executar, ocupado: salvando } = useAcaoUnicaDaTela(`dividir:${extrato}:${l.id}:salvar`, async (fn: () => Promise<void>) => {
    await fn();
  });

  cands.forEach((c) => {
    todos[c.lancamento_id] = c;
  });
  const soma = esc.reduce((t, i) => t + parseNum(todos[i]?.saldo ?? "0"), 0);
  const dif = arred(soma - alvo);
  const tolN = parseNum(tol || "0");
  const fecha = esc.length >= 2 && Math.abs(dif) <= tolN + 0.004;

  const limpar = () => {
    setEsc([]);
    setTol("");
    setErro("");
    setSalvo(false);
  };

  const confirmar = async () => {
    setErro("");
    try {
      const feito = await naMaquininha(confirm, (confirmarMaq) =>
        comGerente((codigo_gerente) =>
          chamarComTrava(executar, () =>
            api.call(
              api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/agrupar", {
                params: { path: { id: extrato, linha_id: l.id } },
                body: { itens: esc.map((lancamento_id) => ({ lancamento_id })), tolerancia: tol, confirmar_cobranca_na_maquininha: confirmarMaq || undefined, codigo_gerente },
              }),
            ),
          ),
        ),
      );
      if (feito && feito.rodou) {
        setSalvo(true);
        limpar();
        onDone();
      }
    } catch (e) {
      setErro(msgErroSimples(e));
    }
  };

  const alternar = (idLanc: string) => {
    setSalvo(false);
    setEsc((x) => (x.includes(idLanc) ? x.filter((i) => i !== idLanc) : [...x, idLanc]));
  };

  const motivoDesabilitado =
    esc.length < 2
      ? "Selecione pelo menos 2 lançamentos."
      : !fecha
        ? `A diferença (${brl(Math.abs(dif))}) precisa fechar com o valor do banco.`
        : "";

  return {
    alvo,
    esc,
    alternar,
    tol,
    setTol: (v: string) => {
      setSalvo(false);
      setTol(v);
    },
    erro,
    salvando,
    soma,
    dif,
    tolN,
    fecha,
    confirmar,
    limpar,
    sujo: !salvo && (esc.length > 0 || tol !== ""),
    motivoDesabilitado,
    confirmacao,
    gerenteNode,
  };
}

export function useCriarDaLinha(
  extrato: string,
  l: LinhaExtrato,
  planoDados: Schemas["FinPlanoConta"][] | undefined,
  formasDados: FormasPagamentoDados,
  abertura: number,
  onDone: () => void,
) {
  const chaveBase = `criar-linha:${extrato}:${l.id}`;
  const chave = `${chaveBase}:ab:${abertura}`;
  const tipo = tipoDaLinha(l);
  const planos = contasDoPlano(planoDados, tipo);
  const formasOk = (formasDados ?? []).filter((f) => f.ativo && (f.disponivel_em === "pagar_receber" || f.disponivel_em === tipo));
  const sugerido = /tarifa|tar\.|pacote/i.test(l.descricao) ? planos.find((p) => /tarifa/i.test(p.nome))?.id ?? "" : "";
  const [f, setF] = useEstadoDaTela(`${chave}:f`, () => ({ descricao: l.descricao, plano: "", centro: "", forma: "", obs: "" }));
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${chave}:erros`, {});
  const [salvo, setSalvo] = useEstadoDaTela(`${chave}:salvo`, false);
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const { executar, ocupado: salvando } = useAcaoUnicaDaTela(`${chaveBase}:salvar`, async (fn: () => Promise<void>) => {
    await fn();
  });

  const set = (k: keyof typeof f, v: string) => {
    setSalvo(false);
    setF((x) => ({ ...x, [k]: v }));
  };
  const planoId = f.plano || sugerido;
  const formaId = f.forma || formasOk.find((x) => x.tipo === "transferencia")?.id || formasOk[0]?.id || "";

  const limpar = () => {
    setF({ descricao: l.descricao, plano: "", centro: "", forma: "", obs: "" });
    setErros({});
    setSalvo(false);
  };

  const salvar = async () => {
    setErros({});
    try {
      const r = await comGerente((codigo_gerente) =>
        chamarComTrava(executar, () =>
          api.call(
            api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/criar-lancamento", {
              params: { path: { id: extrato, linha_id: l.id } },
              body: {
                descricao: f.descricao || undefined,
                plano_conta_id: planoId,
                centro_custo_id: f.centro || undefined,
                forma_pagamento_id: formaId,
                observacao: f.obs || undefined,
                codigo_gerente,
              },
            }),
          ),
        ),
      );
      if (!r || !r.rodou) return;
      setSalvo(true);
      limpar();
      onDone();
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    }
  };

  const sujo = !salvo && (f.descricao !== l.descricao || f.plano !== "" || f.centro !== "" || f.forma !== "" || f.obs !== "");
  const motivoDesabilitado = !planoId ? "Selecione o plano de contas." : !formaId ? "Selecione a forma de pagamento." : "";

  return { tipo, planos, formasOk, f, set, planoId, formaId, erros, salvando, salvar, limpar, sujo, motivoDesabilitado, gerenteNode };
}

/* ==================== 3. Regras de conciliação ==================== */

export const SENTIDO_REGRA: Record<string, string> = { entrada: "entrada", saida: "saída", ambos: "entrada ou saída" };

/** Frase curta da regra: «Descrição contém TARIFA · saída · até R$ 100,00 → cria lançamento em Despesas bancárias». */
export function resumoRegra(r: RegraConc) {
  const quando = [r.texto ? `Descrição contém “${r.texto}”` : "Qualquer descrição", SENTIDO_REGRA[r.sentido]];
  if (r.valor_min && r.valor_max) quando.push(`valor de ${brl(r.valor_min)} a ${brl(r.valor_max)}`);
  else if (r.valor_min) quando.push(`valor a partir de ${brl(r.valor_min)}`);
  else if (r.valor_max) quando.push(`valor até ${brl(r.valor_max)}`);
  if (r.conta_nome) quando.push(r.conta_nome);
  const entao =
    r.acao === "criar"
      ? `cria o lançamento em “${r.plano_conta_nome}” e baixa`
      : `baixa o lançamento em aberto de valor igual${parseNum(r.tolerancia) > 0 ? ` (tolerância ${brl(r.tolerancia)})` : ""}`;
  return `${quando.join(" · ")} → ${entao}`;
}

export type EstadoRegra = {
  nome: string;
  conta: string;
  texto: string;
  sentido: "entrada" | "saida" | "ambos";
  min: string;
  max: string;
  tol: string;
  acao: "criar" | "baixar";
  plano: string;
  centro: string;
  forma: string;
  descLanc: string;
  auto: boolean;
  ativa: boolean;
};

export const REGRA_VAZIA: EstadoRegra = {
  nome: "",
  conta: "",
  texto: "",
  sentido: "saida",
  min: "",
  max: "",
  tol: "",
  acao: "criar",
  plano: "",
  centro: "",
  forma: "",
  descLanc: "",
  auto: false,
  ativa: true,
};

export function estadoDaRegra(r: RegraConc): EstadoRegra {
  return {
    nome: r.nome,
    conta: r.conta_id ?? "",
    texto: r.texto,
    sentido: r.sentido,
    min: r.valor_min,
    max: r.valor_max,
    tol: parseNum(r.tolerancia) > 0 ? r.tolerancia : "",
    acao: r.acao,
    plano: r.plano_conta_id ?? "",
    centro: r.centro_custo_id ?? "",
    forma: r.forma_pagamento_id ?? "",
    descLanc: r.descricao_lancamento,
    auto: r.automatica,
    ativa: r.ativa,
  };
}

export function useRegraForm({
  regra,
  inicial,
  origemId,
  abertura = 0,
  planoDados,
  formasDados,
  onSaved,
}: {
  regra?: RegraConc;
  inicial?: Partial<EstadoRegra>;
  origemId?: string;
  abertura?: number;
  planoDados: Schemas["FinPlanoConta"][] | undefined;
  formasDados: FormasPagamentoDados;
  onSaved: () => void;
}) {
  const toast = useToast();
  const base: EstadoRegra = { ...REGRA_VAZIA, ...(regra ? estadoDaRegra(regra) : {}), ...inicial };
  const chaveBase = `regra-form:${regra ? regra.id : origemId ? `linha:${origemId}` : "nova"}`;
  const chave = `${chaveBase}:ab:${abertura}`;
  const [f, setF] = useEstadoDaTela<EstadoRegra>(`${chave}:f`, () => base);
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${chave}:erros`, {});
  const [salvo, setSalvo] = useEstadoDaTela(`${chave}:salvo`, false);
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const intencao = useIntencaoDaTela(chaveBase);

  const set = <K extends keyof EstadoRegra>(k: K, v: EstadoRegra[K]) => {
    setSalvo(false);
    setF((x) => ({ ...x, [k]: v }));
  };
  const setAcao = (acao: EstadoRegra["acao"]) => {
    setSalvo(false);
    setF((x) => ({ ...x, acao, sentido: acao === "criar" && x.sentido === "ambos" ? "saida" : x.sentido }));
  };
  const tipo = f.sentido === "entrada" ? "receber" : "pagar";
  const planos = contasDoPlano(planoDados, tipo);
  const formasOk = (formasDados ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === tipo));
  const forma = f.forma || formasOk.find((x) => x.tipo === "transferencia")?.id || formasOk[0]?.id || "";
  const planoOk = planos.some((p) => p.id === f.plano) ? f.plano : "";

  const limpar = () => {
    setF(base);
    setErros({});
    setSalvo(false);
  };

  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela(`${chaveBase}:salvar`, async () => {
    setErros({});
    const body: RegraConcInput = {
      versao: regra?.atualizado_em,
      nome: f.nome,
      conta_id: f.conta || undefined,
      ativa: f.ativa,
      texto: f.texto,
      sentido: f.acao === "criar" && f.sentido === "ambos" ? "saida" : f.sentido,
      valor_min: f.min,
      valor_max: f.max,
      tolerancia: f.acao === "baixar" ? f.tol : "",
      acao: f.acao,
      plano_conta_id: f.acao === "criar" ? planoOk || undefined : undefined,
      centro_custo_id: f.acao === "criar" ? f.centro || undefined : undefined,
      forma_pagamento_id: f.acao === "criar" ? forma || undefined : undefined,
      descricao_lancamento: f.acao === "criar" ? f.descLanc : "",
      automatica: f.auto,
    };
    try {
      if (regra) await api.call(api.client.PUT("/financeiro/conciliacao/regras/{id}", { params: { path: { id: regra.id } }, body }));
      else await intencao(body, (chave) => api.call(api.client.POST("/financeiro/conciliacao/regras", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      setSalvo(true);
      limpar();
      onSaved();
    } catch (e) {
      const acao = acaoDoConflito(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  });

  const sujo = !salvo && JSON.stringify(f) !== JSON.stringify(base);
  const motivoDesabilitado = !f.nome.trim() ? "Informe o nome da regra." : "";

  return { f, set, setAcao, planos, formasOk, forma, planoOk, erros, salvando, salvar, limpar, sujo, motivoDesabilitado };
}

export function useConciliacaoRegrasAcoes(regras: RegraConc[]) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [edit, setEditRaw] = useEstadoDaTela<RegraConc | "nova" | null>("regras:edit", null);
  const [editAb, setEditAb] = useEstadoDaTela("regras:edit:ab", 0);
  const setEdit = (v: RegraConc | "nova" | null) => {
    if (v !== null) setEditAb((n) => n + 1);
    setEditRaw(v);
  };
  const pode = can("financeiro.baixar");
  const refresh = () => qc.invalidateQueries({ queryKey: ["fin-regras-conc"] });
  const erro = (e: unknown) => toast(msgErroSimples(e), "erro", acaoDoConflito(e, refresh));

  const { executar: executarAcao, ocupado } = useAcaoUnicaDaTela("regras:acao", async (fn: () => Promise<void>) => {
    await fn();
  });

  const mover = (i: number, d: -1 | 1) =>
    executarAcao(async () => {
      const ids = regras.map((r) => r.id);
      [ids[i], ids[i + d]] = [ids[i + d], ids[i]];
      try {
        qc.setQueryData(["fin-regras-conc"], await api.call(api.client.POST("/financeiro/conciliacao/regras/ordem", { body: { ids } })));
      } catch (e) {
        erro(e);
      }
    });

  const alternar = (r: RegraConc) =>
    executarAcao(async () => {
      try {
        await api.call(
          api.client.PUT("/financeiro/conciliacao/regras/{id}", {
            params: { path: { id: r.id } },
            body: {
              versao: r.atualizado_em,
              nome: r.nome,
              conta_id: r.conta_id ?? undefined,
              ativa: !r.ativa,
              texto: r.texto,
              sentido: r.sentido,
              valor_min: r.valor_min,
              valor_max: r.valor_max,
              tolerancia: r.tolerancia,
              acao: r.acao,
              plano_conta_id: r.plano_conta_id ?? undefined,
              centro_custo_id: r.centro_custo_id ?? undefined,
              forma_pagamento_id: r.forma_pagamento_id ?? undefined,
              pessoa_id: r.pessoa_id ?? undefined,
              descricao_lancamento: r.descricao_lancamento,
              automatica: r.automatica,
            },
          }),
        );
        refresh();
      } catch (e) {
        erro(e);
      }
    });

  const excluir = async (r: RegraConc, protegido = false) => {
    if (!(await confirm("Excluir a regra?", `“${r.nome}” deixa de ser aplicada. As linhas já resolvidas por ela continuam conciliadas.`, "Excluir", true, undefined, protegido))) return;
    await executarAcao(async () => {
      try {
        await api.call(api.client.DELETE("/financeiro/conciliacao/regras/{id}", { params: { path: { id: r.id } } }));
        toast("Regra excluída");
        refresh();
      } catch (e) {
        erro(e);
      }
    });
  };

  return { pode, edit, editAb, setEdit, refresh, mover, alternar, excluir, ocupado, node, toast };
}
