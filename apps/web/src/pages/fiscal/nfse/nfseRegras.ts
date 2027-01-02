// Regras compartilhadas de NFS-e (CEL-15B): um único conjunto de hooks consumido pelo computador, tablet e celular,
// sem duplicar estado, filtros, consultas, cálculos ou mutações (regra 8).
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState } from "react";
import { lerTodasAsPaginas, salvarCsv } from "../../../lib/csv";
import { useDebouncedValor } from "../../../lib/debounce";
import { msgCampos, msgErroSimples, msgFixa, temErrosDeCampo } from "../../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela, useReiniciarNaTela } from "../../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../../lib/idempotencia";
import { doEndereco, periodoDoEndereco } from "../../../lib/filtro-endereco";
import { dataHoraBR, digits, docAlfa, plural } from "../../../lib/format";
import { useIrParaErro, RAIZ_ASSISTENTE, RAIZ_CAMADA } from "../../../lib/ir-para-erro";
import { decimalApi, virgula } from "../../../lib/numeros";
import { dadosDaParte, enderecoPrincipal } from "../../../lib/pessoa";
import { api, useCan, useLojaDaTela, useLojaDoFormulario, useMe, usePodeImprimir } from "../../../lib/session";
import { useListaPaginada } from "../../../lib/useListaPaginada";
import { useParteAuto } from "../../../lib/useParteAuto";
import { acaoConflitoDeEdicao } from "../../../lib/versao-edicao";
import { useModoUI } from "../../../shell/modo-ui";
import { useEtapas, type Etapa } from "../../../ui/Assistente";
import { useConfirm, useToast } from "../../../ui/ui";
import { useExportacao } from "../../../ui/useExportacao";
import { useExportarCsv } from "../../../ui/useExportarCsv";
import { useDuplicidade } from "../../cadastros/PessoaEtapas";
import { fraseAmbiente, fraseAmbientes, periodoDoMes, type Periodo } from "../comum";
import { useAcoesNfse } from "./acoes";
import { STATUS_NFSE, paraInputDataHora, useAtividades, useConfigNFSe, type AtividadeServico, type ConfigNFSeDados, type NotaServico, type NotaServicoInput, type NotaServicoResumo, type TomadorServico } from "./comum";
import { obraParaEnvio, obraVazia, type Obra } from "./ObraCampos";

export const JA_EMITIDA_NFSE = "Esta NFS-e já foi enviada e não pode ser editada.";
export const SITUACOES_NFSE = ["aberta", "enviando", "aprovada", "reprovada", "cancelada", "denegada"] as const;

export type FiltrosAvancadosNfse = { rps: string; numero: string; nome: string; documento: string };
const FILTROS_VAZIOS: FiltrosAvancadosNfse = { rps: "", numero: "", nome: "", documento: "" };

const lerFiltrosEnderecoNfse = (busca: string) => ({
  periodo: periodoDoEndereco(busca),
  q: doEndereco("q", busca),
  sit: doEndereco("sit", busca) || doEndereco("situacao", busca),
});

export function useNotasServicoLista() {
  const qc = useQueryClient();
  const can = useCan();
  const modo = useModoUI();
  const podeImp = usePodeImprimir()("fiscal.nfse");
  const toast = useToast();
  const nav = useNavigate();
  const me = useMe();
  const acoes = useAcoesNfse();
  const { confirm, node: nodeConfirmLote } = useConfirm();
  const podeEnviar = can("fiscal.nfse.emitir") || can("fiscal.nfse.editar");
  // erro-silencioso: quem usa o hook exibe ErroApoio
  const config = useConfigNFSe(me.data?.loja_atual.id);

  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>("nfse-lista:periodo", () => periodoDoEndereco() ?? periodoDoMes());
  const [q, setQ] = useEstadoDaTela("nfse-lista:q", () => doEndereco("q"));
  const busca = useDebouncedValor(q, 250);
  const [sit, setSit] = useEstadoDaTela("nfse-lista:sit", () => doEndereco("sit") || doEndereco("situacao"));
  const [avancada, setAvancada] = useEstadoDaTela("nfse-lista:avancada", false);
  const [f, setF] = useEstadoDaTela<FiltrosAvancadosNfse>("nfse-lista:filtros", FILTROS_VAZIOS);
  const [sel, setSel] = useEstadoDaTela<string[]>("nfse-lista:sel", []);
  const [importar, setImportar] = useEstadoDaTela("nfse-lista:importar", false);

  // Filtros do endereço só se aplicam quando a query da URL muda (nunca ao voltar de rotação)
  const buscaUrl = typeof window === "undefined" ? "" : window.location.search;
  useReiniciarNaTela("nfse-lista:url", buscaUrl, () => {
    const l = lerFiltrosEnderecoNfse(buscaUrl);
    if (l.periodo) setPeriodo(l.periodo);
    if (l.q) setQ(l.q);
    if (l.sit) setSit(l.sit);
  });

  const query = useMemo(
    () => ({
      q: busca || undefined,
      situacao: (sit || undefined) as "aberta" | undefined,
      de: periodo.de || undefined,
      ate: periodo.ate || undefined,
      rps: Number(f.rps) || undefined,
      numero: f.numero || undefined,
      nome: f.nome || undefined,
      documento: f.documento || undefined,
    }),
    [busca, sit, periodo.de, periodo.ate, f.rps, f.numero, f.nome, f.documento],
  );

  const lista = useListaPaginada(["nfse-notas", query], (page, per_page) => api.call(api.client.GET("/fiscal/nfse", { params: { query: { ...query, page, per_page } } })));
  const itens = lista.data?.items ?? [];
  const producao = config.data?.ambiente === 1;

  const { baixar, baixando, node: nodeExportacao } = useExportacao();
  const emitidasSelecionadas = (idsSel: string[], max: number, verbo: string) => {
    const ids = itens.filter((r) => idsSel.includes(r.id) && (r.status === "aprovada" || r.status === "cancelada")).map((r) => r.id);
    if (ids.length === 0) toast("Selecione notas aprovadas ou canceladas.", "erro");
    else if (ids.length > max) toast(`${verbo} no máximo ${max} notas por vez.`, "erro");
    else return ids;
    return null;
  };
  const imprimirSelecionadas = (idsSel: string[] = sel) => {
    const ids = emitidasSelecionadas(idsSel, 50, "Imprima");
    if (ids) void baixar("/fiscal/nfse/danfse/pdf", { corpo: { ids }, nomePadrao: "danfse.pdf", falha: "Não foi possível gerar o PDF." });
  };
  const exportarXMLs = (idsSel: string[] = sel) => {
    const ids = emitidasSelecionadas(idsSel, 500, "Exporte");
    if (ids) void baixar("/fiscal/nfse/xmls", { corpo: { ids }, nomePadrao: "xml-nfse.zip", falha: "Não foi possível exportar os XMLs." }, { pedir: "/fiscal/nfse/xmls/aprovacao" });
  };
  const { exportar, exportando } = useExportarCsv(async () => {
    const todas = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/fiscal/nfse", { params: { query: { ...query, page, per_page } } })), { avisar: toast });
    const linhas = [["RPS", "Série", "NFS-e", "Data", "Cliente", "Natureza", "Valor", "Situação", "Loja"], ...todas.map((x) => [x.numero, x.serie, x.numero_nfse, dataHoraBR(x.emissao), x.tomador_nome, x.natureza_nome, virgula(x.valor), STATUS_NFSE[x.status]?.nome ?? x.status, x.loja_nome])];
    salvarCsv(linhas, "nfse.csv");
  }, "Não foi possível exportar a planilha.");

  const { executar: executarEmissaoLote, ocupado: emLote } = useAcaoUnicaDaTela("nfse-lista:emitir-lote", async (prontas: NotaServicoResumo[], limparSel: () => void) => {
    let ok = 0;
    for (const r of prontas) {
      try {
        const n = await api.call(api.client.POST("/fiscal/nfse/{id}/emitir", { params: { path: { id: r.id } } }));
        if (n.status === "aprovada") ok++;
      } catch (e) {
        if (!(e instanceof ApiError)) break;
      }
    }
    acoes.invalidar();
    limparSel();
    toast(`${ok} de ${prontas.length} NFS-e ${plural(ok, "emitida", "emitidas")}${ok < prontas.length ? ". Abra as não emitidas para ver o motivo." : ""}`, ok < prontas.length ? "erro" : undefined);
  });

  // Confirmação sempre fora do lock `useAcaoUnicaDaTela` (e com guarda de 500 ms no celular).
  const emitirSelecionadas = async (idsSel: string[] = sel, limparSel: () => void = () => setSel([])) => {
    const prontas = itens.filter((r) => idsSel.includes(r.id) && r.editavel && !r.substitui_id);
    if (prontas.length === 0) return toast("Selecione notas em aberto ou reprovadas (as substitutas são emitidas uma a uma).", "erro");
    if (modo === "celular" || producao) {
      const ok = await confirm(
        `Emitir ${prontas.length} ${plural(prontas.length, "NFS-e", "NFS-e")}?`,
        modo === "celular"
          ? `${fraseAmbientes(prontas.map((r) => r.ambiente))} ${prontas.some((r) => r.ambiente === 1) ? "As notas de produção têm valor fiscal e só podem ser desfeitas por cancelamento." : "As notas selecionadas serão enviadas para emissão na Sefin."}`
          : producao ? "O ambiente é de produção: as notas têm valor fiscal e só podem ser desfeitas por cancelamento." : "As notas selecionadas serão enviadas para emissão na Sefin.",
        "Emitir notas",
        false,
        "Cancelar",
        modo === "celular",
      );
      if (!ok) return;
    }
    await executarEmissaoLote(prontas, limparSel);
  };

  const editar = (r: NotaServicoResumo) => (r.editavel ? nav({ to: "/fiscal/nfse/$id/editar", params: { id: r.id } }) : toast(JA_EMITIDA_NFSE, "erro"));
  const filtrosAtivos = Object.values(f).filter(Boolean).length;
  const pendencias = config.data?.pendencias ?? [];
  const invalidarLista = () => qc.invalidateQueries({ queryKey: ["nfse-notas"] });

  return {
    can, podeImp, podeEnviar, nav, acoes, config, producao, pendencias,
    periodo, setPeriodo, q, setQ, sit, setSit, avancada, setAvancada, f, setF, sel, setSel, importar, setImportar,
    query, lista, itens, emLote, baixando, exportando, filtrosAtivos,
    emitirSelecionadas, imprimirSelecionadas, exportarXMLs, exportar, editar, invalidarLista,
    nodeExportacao, nodeConfirmLote,
  };
}

// ---------- Detalhe da NFS-e ----------

export type AbaNotaServicoVer = "tomador" | "servico" | "valores" | "retorno" | "envios" | "historico";

export function useNotaServicoVer(id: string) {
  const can = useCan();
  const podeImp = usePodeImprimir()("fiscal.nfse");
  const nav = useNavigate();
  const toast = useToast();
  const acoes = useAcoesNfse();
  const podeEnviar = can("fiscal.nfse.emitir") || can("fiscal.nfse.editar");
  const [aba, setAba] = useEstadoDaTela<AbaNotaServicoVer>(`nfse-ver:${id}:aba`, "servico");
  // erro-silencioso: quem usa o hook trata a falha com erroDoDetalhe + ErroCarregar
  const nota = useQuery({ queryKey: ["nfse-nota", id], queryFn: () => api.call(api.client.GET("/fiscal/nfse/{id}", { params: { path: { id } } })) });
  // erro-silencioso: quem usa o hook trata a falha com estadoDaLista + ErroCarregar
  const eventos = useQuery({ queryKey: ["nfse-eventos", id], enabled: aba === "historico", queryFn: () => api.call(api.client.GET("/fiscal/nfse/{id}/eventos", { params: { path: { id } } })) });
  // erro-silencioso: quem usa o hook trata a falha com estadoDaLista + ErroCarregar
  const envios = useQuery({ queryKey: ["nfse-envios", id], enabled: aba === "envios", queryFn: () => api.call(api.client.GET("/fiscal/nfse/{id}/envios", { params: { path: { id } } })) });
  const n = nota.data;
  const editar = () => {
    if (!n) return;
    if (n.editavel) void nav({ to: "/fiscal/nfse/$id/editar", params: { id } });
    else toast(JA_EMITIDA_NFSE, "erro");
  };
  return { can, podeImp, podeEnviar, nav, acoes, aba, setAba, nota, eventos, envios, n, editar };
}

// ---------- Formulário da NFS-e ----------

export type ImpNfse = { aliquota: string; valor: string };
export const IMPOSTOS_NFSE = ["ir", "csll", "cofins", "pis", "inss"] as const;
export type ChaveImpNfse = (typeof IMPOSTOS_NFSE)[number];
export const ROTULO_IMP_NFSE: Record<ChaveImpNfse, string> = { ir: "IR", csll: "CSLL", cofins: "COFINS", pis: "PIS", inss: "INSS" };
export const impVazioNfse = (): Record<ChaveImpNfse, ImpNfse> => ({ ir: { aliquota: "", valor: "" }, csll: { aliquota: "", valor: "" }, cofins: { aliquota: "", valor: "" }, pis: { aliquota: "", valor: "" }, inss: { aliquota: "", valor: "" } });
export const tomVazioNfse = (): TomadorServico => ({ documento: "", nome: "", im: "", cep: "", logradouro: "", numero: "", complemento: "", bairro: "", cidade: "", uf: "", codigo_municipio: "", telefone: "", email: "" });
const dec = decimalApi;
const zero = (s?: string | null) => !s || Number(s) === 0;

export type FormNfseEstado = {
  numero: string;
  natureza: string;
  emissao: string;
  competencia: string;
  incidencia: string;
  incidenciaNome: string;
  localOn: boolean;
  prestacao: string;
  tom: TomadorServico;
  editTom: boolean;
  atividadeId: string;
  descricao: string;
  codTrib: string;
  codMun: string;
  nbs: string;
  ibsInd: string;
  ibsClass: string;
  cnae: string;
  descAtiv: string;
  imunidade: string;
  processo: string;
  valor: string;
  deducoes: string;
  descontos: string;
  aliquota: string;
  retido: boolean;
  imp: Record<ChaveImpNfse, ImpNfse>;
  descontar: boolean;
  info: string;
  obra: Obra;
  obraAceita: boolean;
  versao?: string;
  carregado: boolean;
  tocou: boolean;
};

const formNfseInicial = (id?: string): FormNfseEstado => ({
  numero: "",
  natureza: "",
  emissao: paraInputDataHora(),
  competencia: "",
  incidencia: "",
  incidenciaNome: "",
  localOn: false,
  prestacao: "",
  tom: tomVazioNfse(),
  editTom: true,
  atividadeId: "",
  descricao: "",
  codTrib: "",
  codMun: "",
  nbs: "",
  ibsInd: "",
  ibsClass: "",
  cnae: "",
  descAtiv: "",
  imunidade: "",
  processo: "",
  valor: "",
  deducoes: "",
  descontos: "",
  aliquota: "",
  retido: false,
  imp: impVazioNfse(),
  descontar: true,
  info: "",
  obra: obraVazia(),
  obraAceita: false,
  versao: undefined,
  carregado: !id,
  tocou: false,
});

export function useNotaServicoForm(id?: string) {
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const modo = useModoUI();
  const { confirm, node: nodeConfirm } = useConfirm();
  const can = useCan();
  const loja = useLojaDaTela();
  const chave = `nfse-form:${id ?? "novo"}`;

  // erro-silencioso: quem usa o hook exibe ErroApoio
  const config = useConfigNFSe(loja || undefined, { enabled: !!loja });
  // erro-silencioso: quem usa o hook exibe ErroAtividades
  const atividades = useAtividades();
  // erro-silencioso: quem usa o hook trata a falha com erroDoDetalhe + ErroCarregar
  const existente = useQuery({ queryKey: ["nfse-nota", id], enabled: !!id, queryFn: () => api.call(api.client.GET("/fiscal/nfse/{id}", { params: { path: { id: id! } } })) });

  const [st, setSt] = useEstadoDaTela<FormNfseEstado>(`${chave}:dados`, () => formNfseInicial(id));
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>(`${chave}:erros`, {});
  const [calc, setCalc] = useEstadoDaTela<NotaServico | null>(`${chave}:calc`, null);
  const irParaErro = useIrParaErro();

  const patch = (p: Partial<FormNfseEstado>) => setSt((a) => ({ ...a, ...p }));
  const marcarTocou = () => {
    if (!st.tocou) setSt((a) => (a.tocou ? a : { ...a, tocou: true }));
  };

  // CNPJ e CEP do tomador se consultam sozinhos (CNPJ-62); quem já é cliente pode ser escolhido
  const parteTom = useParteAuto<TomadorServico>(st.tom, (m) => setSt((a) => ({ ...a, tom: { ...a.tom, ...m } })), { soltar: { pessoa_id: undefined } });
  const jaCliente = useDuplicidade("clientes", st.tom.documento, !st.tom.pessoa_id && st.editTom).duplicado;

  // Nota existente: preenche a tela uma vez.
  useEffect(() => {
    const n = existente.data;
    if (!n || st.carregado) return;
    const novoImp = impVazioNfse();
    for (const k of IMPOSTOS_NFSE) {
      const i = n.impostos[k];
      novoImp[k] = { aliquota: i?.aliquota && !zero(i.aliquota) ? i.aliquota : "", valor: !i?.aliquota || zero(i.aliquota) ? (zero(i?.valor) ? "" : (i?.valor ?? "")) : "" };
    }
    if (n.tomador?.pessoa_id) {
      const { pessoa_id: _, ...dados } = n.tomador;
      parteTom.escolher(dados);
    }
    setSt((a) => ({
      ...a,
      numero: String(n.numero),
      natureza: n.natureza,
      emissao: paraInputDataHora(n.emissao),
      competencia: n.competencia,
      incidencia: n.municipio_incidencia,
      incidenciaNome: n.municipio_incidencia_nome,
      localOn: n.local_prestacao,
      prestacao: n.municipio_prestacao,
      tom: n.tomador ? { ...tomVazioNfse(), ...n.tomador } : tomVazioNfse(),
      editTom: n.tomador ? !n.tomador.pessoa_id : true,
      atividadeId: n.atividade_id ?? "",
      descricao: n.descricao,
      codTrib: n.codigo_tributacao,
      codMun: n.codigo_municipal,
      nbs: n.nbs,
      ibsInd: n.ibscbs_ind_op,
      ibsClass: n.ibscbs_class_trib,
      cnae: n.cnae,
      descAtiv: n.atividade_descricao,
      imunidade: n.tipo_imunidade ? String(n.tipo_imunidade) : "",
      processo: n.processo_suspensao,
      valor: n.valor_servicos,
      deducoes: zero(n.deducoes) ? "" : n.deducoes,
      descontos: zero(n.descontos) ? "" : n.descontos,
      aliquota: n.aliquota_iss,
      retido: n.iss_retido,
      imp: novoImp,
      descontar: n.descontar_impostos,
      info: n.informacoes,
      obra: n.obra ? obraVazia(n.obra) : obraVazia(),
      obraAceita: !!n.obra_aceita,
      versao: n.atualizado_em,
      carregado: true,
    }));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- copia o rascunho uma vez (`carregado`)
  }, [existente.data, st.carregado]);

  // Nota nova: natureza padrão da configuração da loja.
  useEffect(() => {
    const cfg = config.data;
    if (id || st.natureza || !cfg) return;
    setSt((a) => (a.natureza ? a : { ...a, natureza: cfg.natureza }));
  }, [config.data, id, st.natureza, setSt]);

  const entrada: NotaServicoInput = useMemo(() => {
    const t: TomadorServico | undefined = st.tom.documento || st.tom.nome || st.tom.logradouro || st.tom.pessoa_id
      ? { ...st.tom, documento: docAlfa(st.tom.documento), cep: digits(st.tom.cep ?? ""), codigo_municipio: digits(st.tom.codigo_municipio ?? "") }
      : undefined;
    const impostos = Object.fromEntries(IMPOSTOS_NFSE.map((k) => [k, { aliquota: dec(st.imp[k].aliquota), valor: dec(st.imp[k].valor) }])) as NotaServicoInput["impostos"];
    return {
      numero: st.numero ? Number(st.numero) : undefined,
      natureza: st.natureza,
      emissao: st.emissao,
      competencia: st.competencia || undefined,
      municipio_incidencia: digits(st.incidencia) || undefined,
      municipio_incidencia_nome: st.incidenciaNome || undefined,
      local_prestacao: st.localOn,
      municipio_prestacao: st.localOn ? digits(st.prestacao) : undefined,
      tomador: t,
      atividade_id: st.atividadeId || undefined,
      descricao: st.descricao,
      codigo_tributacao: digits(st.codTrib),
      codigo_municipal: digits(st.codMun),
      nbs: digits(st.nbs),
      ibscbs_ind_op: st.ibsInd || undefined,
      ibscbs_class_trib: st.ibsClass || undefined,
      cnae: digits(st.cnae),
      atividade_descricao: st.descAtiv,
      tipo_imunidade: st.natureza === "imune" && st.imunidade ? Number(st.imunidade) : undefined,
      processo_suspensao: st.natureza.startsWith("susp_") ? st.processo : undefined,
      valor_servicos: dec(st.valor || "0"),
      deducoes: dec(st.deducoes),
      descontos: dec(st.descontos),
      aliquota_iss: dec(st.aliquota) || undefined,
      iss_retido: st.retido,
      impostos,
      descontar_impostos: st.descontar,
      informacoes: st.info,
      obra: st.obraAceita ? obraParaEnvio(st.obra) : undefined,
    };
  }, [st]);

  // Totais e avisos calculados no servidor (fonte da verdade), com pequeno atraso.
  const seq = useRef(0);
  useEffect(() => {
    if (!st.natureza || !st.carregado) return;
    const n = ++seq.current;
    const timer = setTimeout(() => {
      api
        .call(api.client.POST("/fiscal/nfse/calcular", { body: { ...entrada, loja_id: existente.data?.loja_id ?? (loja || undefined) } }))
        .then((r) => {
          if (n !== seq.current) return;
          setCalc(r);
          setSt((a) => (a.obraAceita === !!r.obra_aceita ? a : { ...a, obraAceita: !!r.obra_aceita }));
        })
        .catch(() => {
          if (n === seq.current) setCalc(null);
        });
    }, 400);
    return () => clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- recalcula só quando muda a entrada ou a loja
  }, [entrada, st.carregado, loja]);

  const escolherCliente = async (p: { id: string }) => {
    marcarTocou();
    try {
      const x = await api.call(api.client.GET("/clientes/{id}", { params: { path: { id: p.id } } }));
      const parte = dadosDaParte(x, enderecoPrincipal(x.enderecos));
      parteTom.escolher(parte);
      patch({ tom: { ...tomVazioNfse(), ...parte, pessoa_id: x.id }, editTom: false, tocou: true });
    } catch (e) {
      toast(msgFixa(e, "Não foi possível carregar o cadastro."), "erro");
    }
  };

  const escolherAtividade = (aid: string) => {
    const a = (atividades.data ?? []).find((x) => x.id === aid);
    patch({
      atividadeId: aid,
      tocou: true,
      ...(a
        ? {
            codTrib: a.codigo_tributacao,
            codMun: a.codigo_municipal,
            nbs: a.nbs,
            ibsInd: a.ibscbs_ind_op,
            ibsClass: a.ibscbs_class_trib,
            cnae: a.cnae,
            descAtiv: a.descricao,
            ...(!zero(a.aliquota_iss) ? { aliquota: a.aliquota_iss } : {}),
          }
        : {}),
    });
  };

  const limparEstado = () => {
    setSt(formNfseInicial(id));
    setErros({});
    setCalc(null);
  };

  // GRAVA-77: a resposta perdida no cadastro é reenviada com a mesma chave e não reserva outro número
  const intencao = useIntencaoDaTela(`${chave}:criar`);
  const { executar: executarSalvar, ocupado: salvando } = useAcaoUnicaDaTela(`${chave}:salvar`, async (emitir: boolean, aoIrErro?: (campos: Record<string, string>) => void, liberarSaida?: () => void) => {
    setErros({});
    try {
      const n = id
        ? await api.call(api.client.PUT("/fiscal/nfse/{id}", { params: { path: { id } }, body: { ...entrada, versao: st.versao } }))
        : await intencao(entrada, (k) => api.call(api.client.POST("/fiscal/nfse", { params: { header: cabecalhoIdempotencia(k) }, body: entrada })));
      qc.invalidateQueries({ queryKey: ["nfse-notas"] });
      qc.invalidateQueries({ queryKey: ["nfse-nota", n.id] });
      qc.invalidateQueries({ queryKey: ["nfse-config"] });
      if (emitir) {
        try {
          const r = await api.call(api.client.POST("/fiscal/nfse/{id}/emitir", { params: { path: { id: n.id } } }));
          qc.invalidateQueries({ queryKey: ["nfse-nota", n.id] });
          toast(r.status === "aprovada" ? `NFS-e nº ${r.numero} emitida` : `NFS-e nº ${r.numero}: ${r.motivo || "veja os detalhes da nota"}`, r.status === "aprovada" ? undefined : "erro");
        } catch (e) {
          toast(`Rascunho salvo, mas não emitido: ${msgErroSimples(e, "tente novamente na nota")}`, "erro");
        }
      } else {
        toast(id ? `NFS-e nº ${n.numero} atualizada` : `Rascunho da NFS-e nº ${n.numero} criado`);
      }
      liberarSaida?.();
      limparEstado();
      void nav({ to: "/fiscal/nfse/$id", params: { id: n.id } });
    } catch (e) {
      // a resposta pode ter se perdido depois de o rascunho ser gravado: a lista é relida
      void qc.invalidateQueries({ queryKey: ["nfse-notas"] });
      if (e instanceof ApiError) {
        setErros(e.fields);
        toast(msgCampos(e), "erro", acaoConflitoDeEdicao(e));
        if (aoIrErro) aoIrErro(e.fields);
        irParaErro();
      } else {
        toast("Não foi possível salvar agora.", "erro");
      }
    }
  });

  // Confirmação fora da trava `useAcaoUnicaDaTela` (com guarda de 500 ms no celular).
  const salvar = async (emitir = false, aoIrErro?: (campos: Record<string, string>) => void, liberarSaida?: () => void) => {
    const original = existente.data?.substitui;
    // No celular, a pergunta diz o ambiente em que a nota será emitida (o da nota salva; na nova, o da configuração).
    const ambiente = id ? existente.data?.ambiente : config.data?.ambiente;
    const noCelular = modo === "celular" ? `${fraseAmbiente(ambiente)} ` : "";
    if (emitir && original) {
      const ok = await confirm("Emitir a nota substituta?", `${noCelular}Ao autorizar, a Sefin cancela a NFS-e nº ${original.numero_nfse || original.numero}.`, "Emitir e substituir", false, "Cancelar", modo === "celular");
      if (!ok) return;
    } else if (emitir && (modo === "celular" || config.data?.ambiente === 1)) {
      const ok = await confirm(
        "Salvar e emitir a NFS-e?",
        modo === "celular"
          ? `${noCelular}${ambiente === 1 ? "A nota tem valor fiscal e só pode ser desfeita por cancelamento." : "A nota será salva e enviada para emissão na Sefin."}`
          : config.data?.ambiente === 1 ? "O ambiente é de produção: a nota tem valor fiscal e só pode ser desfeita por cancelamento." : "A nota será salva e enviada para emissão na Sefin.",
        "Emitir NFS-e",
        false,
        "Cancelar",
        modo === "celular",
      );
      if (!ok) return;
    }
    await executarSalvar(emitir, aoIrErro, liberarSaida);
  };

  const semPisCofins = (st.competencia || st.emissao).slice(0, 4) >= "2027";
  const rotuloDescontar = `Descontar impostos do valor total (${semPisCofins ? "o ISS retido é descontado" : "PIS, COFINS e o ISS retido são descontados"} do total)`;
  const tot = calc?.totais;
  const proximo = (config.data?.ultimo ?? 0) + 1;
  const avisos = calc?.avisos ?? [];
  const informativos = [...new Set([...(calc?.informativos ?? []), ...(semPisCofins ? (existente.data?.informativos ?? []) : [])])];

  return {
    can, nav, loja, config, atividades, existente,
    st, setSt, patch, marcarTocou, sujo: st.tocou, erros, setErros, calc, salvando,
    parteTom, jaCliente, escolherCliente, escolherAtividade, salvar, limparEstado,
    semPisCofins, rotuloDescontar, tot, proximo, avisos, informativos,
    nodeConfirm,
  };
}

// ---------- Atividades de serviço ----------

export type EditAtividade = {
  id?: string;
  versao?: string;
  nome: string;
  codigo_tributacao: string;
  codigo_municipal: string;
  nbs: string;
  ibscbs_ind_op: string;
  ibscbs_class_trib: string;
  cnae: string;
  descricao: string;
  aliquota_iss: string;
  ativa: boolean;
};

export const novaAtividade = (): EditAtividade => ({
  nome: "", codigo_tributacao: "", codigo_municipal: "", nbs: "", ibscbs_ind_op: "", ibscbs_class_trib: "", cnae: "", descricao: "", aliquota_iss: "", ativa: true,
});

export function useAtividadesServico() {
  const can = useCan();
  const modo = useModoUI();
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node } = useConfirm();
  const me = useMe();
  // erro-silencioso: quem usa o hook exibe ErroApoio
  const config = useConfigNFSe(me.data?.loja_atual.id);
  const [q, setQ] = useEstadoDaTela("nfse-ativ:q", "");
  const busca = useDebouncedValor(q, 250);
  const [edit, setEdit] = useEstadoDaTela<EditAtividade | null>("nfse-ativ:edit", null);
  const [baseEdit, setBaseEdit] = useEstadoDaTela("nfse-ativ:base", "");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("nfse-ativ:erros", {});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const editavel = can("fiscal.auxiliares.editar");
  const podeCriar = can("fiscal.auxiliares.criar|fiscal.auxiliares.editar");
  // erro-silencioso: quem usa o hook trata a falha com CorpoDaLista/ListaCelular
  const lista = useQuery({ queryKey: ["nfse-atividades-lista", busca], queryFn: () => api.call(api.client.GET("/fiscal/nfse/atividades", { params: { query: { q: busca || undefined, per_page: 200 } } })) });
  const itens = lista.data?.items ?? [];
  const invalidar = () => {
    qc.invalidateQueries({ queryKey: ["nfse-atividades-lista"] });
    qc.invalidateQueries({ queryKey: ["nfse-atividades"] });
  };

  const abrir = (a?: AtividadeServico) => {
    setErros({});
    const inicial: EditAtividade = a
      ? { id: a.id, versao: a.atualizado_em, nome: a.nome, codigo_tributacao: a.codigo_tributacao, codigo_municipal: a.codigo_municipal, nbs: a.nbs, ibscbs_ind_op: a.ibscbs_ind_op, ibscbs_class_trib: a.ibscbs_class_trib, cnae: a.cnae, descricao: a.descricao, aliquota_iss: Number(a.aliquota_iss) ? virgula(a.aliquota_iss) : "", ativa: a.ativa }
      : novaAtividade();
    setBaseEdit(JSON.stringify(inicial));
    setEdit(inicial);
  };
  const fechar = () => {
    setEdit(null);
    setErros({});
    setBaseEdit("");
  };
  const sujo = !!edit && JSON.stringify(edit) !== baseEdit;

  const { executar: salvar, ocupado: salvando } = useAcaoUnicaDaTela("nfse-ativ:salvar", async () => {
    if (!edit) return;
    setErros({});
    const body = { versao: edit.versao, nome: edit.nome.trim(), codigo_tributacao: edit.codigo_tributacao, codigo_municipal: edit.codigo_municipal, nbs: edit.nbs, ibscbs_ind_op: edit.ibscbs_ind_op || undefined, ibscbs_class_trib: edit.ibscbs_class_trib || undefined, cnae: edit.cnae, descricao: edit.descricao, aliquota_iss: decimalApi(edit.aliquota_iss), ativa: edit.ativa };
    try {
      if (edit.id) await api.call(api.client.PUT("/fiscal/nfse/atividades/{id}", { params: { path: { id: edit.id } }, body }));
      else await api.call(api.client.POST("/fiscal/nfse/atividades", { body }));
      invalidar();
      toast(edit.id ? "Atividade atualizada" : "Atividade criada");
      fechar();
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        toast(msgCampos(err), "erro", acaoConflitoDeEdicao(err));
        if (temErrosDeCampo(err)) irParaErro();
      } else toast("Não foi possível salvar agora.", "erro");
    }
  });

  /** `true` só quando excluiu: quem desiste da pergunta ou recebe recusa continua com a folha e o que digitou. */
  const excluir = async (a: AtividadeServico): Promise<boolean> => {
    if (!(await confirm(`Excluir a atividade "${a.nome}"?`, "Se já foi usada em alguma nota, desative em vez de excluir.", "Excluir", true, "Cancelar", modo === "celular"))) return false;
    try {
      await api.call(api.client.DELETE("/fiscal/nfse/atividades/{id}", { params: { path: { id: a.id } } }));
      invalidar();
      toast("Atividade excluída");
      return true;
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível excluir."), "erro");
      return false;
    }
  };

  return { can, config, q, setQ, edit, setEdit, erros, salvando, sujo, editavel, podeCriar, lista, itens, abrir, fechar, salvar, excluir, node };
}

// ---------- Configurações da NFS-e ----------

export type FormConfigNfse = { ambiente: string; serie: string; ultimo: string; regime: string; regime_especial: string; apuracao: string; natureza: string; info_complementar: string; im: string };

export function useConfigNFSeForm(etapas: Etapa[]) {
  const can = useCan();
  const modo = useModoUI();
  const toast = useToast();
  const qc = useQueryClient();
  const nav = useNavigate();
  const [v, setV] = useEstadoDaTela<FormConfigNfse | null>("nfse-cfg:v", null);
  const loja = useLojaDoFormulario("", () => setV(null));
  // erro-silencioso: quem usa o hook trata a falha com estadoDaLista + ErroCarregar
  const cfg = useConfigNFSe(loja);
  const [versao, setVersao] = useEstadoDaTela<string | undefined>("nfse-cfg:versao", undefined);
  const [base, setBase] = useEstadoDaTela("nfse-cfg:base", "");
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("nfse-cfg:erros", {});
  const [passoCel, setPassoCel] = useEstadoDaTela("nfse-cfg:passo", 0);
  const editavel = can("fiscal.auxiliares.editar");
  const admin = can("*");
  const { confirm, node: nodeConfirm } = useConfirm();
  const et = useEtapas(etapas);
  const irParaErro = useIrParaErro(undefined, modo === "celular" ? undefined : RAIZ_ASSISTENTE);

  useEffect(() => {
    const c = cfg.data;
    if (!c || v) return;
    const ini: FormConfigNfse = { ambiente: String(c.ambiente), serie: String(c.serie), ultimo: String(c.ultimo), regime: c.regime, regime_especial: String(c.regime_especial), apuracao: String(c.apuracao), natureza: c.natureza, info_complementar: c.info_complementar, im: c.im };
    setV(ini);
    setVersao(c.atualizado_em);
    setBase(JSON.stringify(ini));
  }, [cfg.data, v, setV, setVersao, setBase]);

  const { executar: executarLiberar } = useAcaoUnicaDaTela("nfse-cfg:liberar", async (rota: "/fiscal/nfse/substituicao" | "/fiscal/nfse/obra" | "/fiscal/nfse/ibscbs-producao" | "/fiscal/nfse/ibscbs-homologacao" | "/fiscal/nfse/leiaute-102", ligada: boolean, producao: boolean) => {
    if (!cfg.data) return;
    try {
      const params = { query: { loja_id: cfg.data.loja_id } };
      await api.call(rota === "/fiscal/nfse/leiaute-102" ? api.client.PUT(rota, { params, body: { ligada, producao } }) : api.client.PUT(rota, { params, body: { ligada } }));
      await qc.invalidateQueries({ queryKey: ["nfse-config"] });
      toast("Configurações da NFS-e salvas");
    } catch (err) {
      toast(msgErroSimples(err, "Não foi possível alterar agora."), "erro");
    }
  });

  const liberar = async (rota: "/fiscal/nfse/substituicao" | "/fiscal/nfse/obra" | "/fiscal/nfse/ibscbs-producao" | "/fiscal/nfse/ibscbs-homologacao" | "/fiscal/nfse/leiaute-102", ligada: boolean, nome: string, aviso: string, producao = false) => {
    if (ligada && !(await confirm(`Ativar ${nome}?`, aviso, "Ativar", false, "Cancelar", modo === "celular"))) return;
    await executarLiberar(rota, ligada, producao);
  };

  const [salvando, setSalvando] = useState(false);
  const salvar = async (aoIrErro?: (campos: Record<string, string>) => void): Promise<boolean> => {
    if (!v || !cfg.data) return false;
    setSalvando(true);
    setErros({});
    const comApuracao = v.regime === "sn" || v.regime === "sn_excesso";
    try {
      const body: ConfigNFSeDados = {
        versao,
        ambiente: Number(v.ambiente) as 1,
        serie: Number(v.serie) || 0,
        ultimo: Number(v.ultimo) || 0,
        regime: v.regime as "sn",
        regime_especial: Number(v.regime_especial) as 0,
        apuracao: (comApuracao ? Number(v.apuracao) : 0) as 0,
        natureza: v.natureza,
        info_complementar: v.info_complementar,
        im: v.im,
      };
      const salvo = await api.call(api.client.PUT("/fiscal/nfse/config", { params: { query: { loja_id: cfg.data.loja_id } }, body }));
      await qc.invalidateQueries({ queryKey: ["nfse-config"] });
      setVersao(salvo.atualizado_em);
      setBase(JSON.stringify(v));
      toast("Configurações da NFS-e salvas");
      return true;
    } catch (err) {
      if (err instanceof ApiError) {
        setErros(err.fields);
        toast(msgCampos(err), "erro", acaoConflitoDeEdicao(err));
        if (temErrosDeCampo(err)) {
          if (aoIrErro) {
            aoIrErro(err.fields);
            irParaErro();
          } else {
            irParaErro((el) => et.irParaErro(el));
          }
        }
      } else toast("Não foi possível salvar agora.", "erro");
      return false;
    } finally {
      setSalvando(false);
    }
  };

  const sujo = !!v && JSON.stringify(v) !== base;

  return {
    can, nav, cfg, falhou: cfg.isError, v, setV, erros, salvando, editavel, admin, et, passoCel, setPassoCel, sujo,
    liberar, salvar, nodeConfirm,
  };
}
