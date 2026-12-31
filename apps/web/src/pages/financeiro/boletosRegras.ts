// Regras e estado compartilhados de Boletos, Remessa e Retorno entre computador e celular (CEL-14B, regra 8).
// O estado de filtros, seleções e etapas mora em `useEstadoDaTela` (sobrevive à rotação e a estreitar a janela);
// ações de envio usam `useAcaoUnicaDaTela`, com confirmações (`protegido: true`) fora da trava.
import { ApiError, type Schemas } from "@nitrous/api-client";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, type ReactNode } from "react";
import { useDebouncedValor, usePaginaQueReinicia } from "../../lib/debounce";
import { imprimirOuEscolher } from "../../lib/documentos";
import { msgErroSimples } from "../../lib/erro";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { doEndereco, periodoDoEndereco } from "../../lib/filtro-endereco";
import { contagem, plural } from "../../lib/format";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { useCentros } from "../../lib/listas-apoio";
import { n2, parseNum } from "../../lib/numeros";
import { api, useCan, usePodeImprimir } from "../../lib/session";
import { useBaixarArquivo } from "../../ui/useBaixarArquivo";
import { useConfirm, useToast } from "../../ui/ui";
import { SITUACAO_BOLETO, useFormasBoleto, type Boleto } from "./boletoComum";
import { errosDe, periodoDoMes, useFinContas, useFinFormas, useFinPlano, type Periodo } from "./comum";

export type BuscaBoletos = {
  numero: string;
  nosso: string;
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
  clienteId: string;
  clienteNome: string;
};

export const BUSCA_BOLETOS_VAZIA: BuscaBoletos = {
  numero: "",
  nosso: "",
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
  clienteId: "",
  clienteNome: "",
};

export const NOME_EVENTO_BOLETO: Record<string, string> = {
  gerado: "Boleto gerado",
  cancelado: "Boleto cancelado",
  protesto_solicitado: "Protesto solicitado",
  remessa_entrada: "Enviado ao banco na remessa",
  remessa_baixa: "Pedido de baixa enviado na remessa",
  remessa_protesto: "Pedido de protesto enviado na remessa",
  pago: "Pagamento baixado pelo retorno",
  pago_parcial: "Pagamento parcial baixado pelo retorno; o boleto continua registrado pelo restante",
  pagamento_estornado: "Baixa do pagamento estornada",
  retorno_confirmada: "Registro confirmado pelo banco",
  retorno_rejeitada: "Rejeitado pelo banco",
  retorno_baixada: "Baixado pelo banco",
  retorno_protestada: "Protesto confirmado pelo banco",
};

export function contarFiltrosBoletos(filtro: BuscaBoletos): number {
  let n = 0;
  if (filtro.numero) n++;
  if (filtro.nosso) n++;
  if (filtro.descricao) n++;
  if (filtro.plano) n++;
  if (filtro.centro) n++;
  if (filtro.forma) n++;
  if (filtro.conta) n++;
  if (filtro.situacao) n++;
  if (filtro.valorDe || filtro.valorAte) n++;
  if (filtro.nfe) n++;
  if (filtro.nfse) n++;
  if (filtro.clienteId) n++;
  return n;
}

export function montarQueryBoletos(periodo: Periodo, situacao: string, filtro: BuscaBoletos) {
  return {
    situacao: (filtro.situacao || situacao || undefined) as never,
    de: periodo.de || undefined,
    ate: periodo.ate || undefined,
    numero: filtro.numero ? Number(filtro.numero) : undefined,
    nosso_numero: filtro.nosso || undefined,
    descricao: filtro.descricao || undefined,
    plano_conta_id: filtro.plano || undefined,
    centro_custo_id: filtro.centro || undefined,
    forma_pagamento_id: filtro.forma || undefined,
    conta_bancaria_id: filtro.conta || undefined,
    valor_de: filtro.valorDe ? String(parseNum(filtro.valorDe)) : undefined,
    valor_ate: filtro.valorAte ? String(parseNum(filtro.valorAte)) : undefined,
    nfe: filtro.nfe || undefined,
    nfse: filtro.nfse || undefined,
    pessoa_id: filtro.clienteId || undefined,
  };
}

export function imprimirBoletoDocumento() {
  imprimirOuEscolher(() => {
    const elemento = document.querySelector('[data-testid="boleto-documento"]');
    const estilos = Array.from(document.styleSheets)
      .flatMap((s) => {
        try {
          return Array.from(s.cssRules, (r) => r.cssText);
        } catch {
          // melhor-esforço: folha de estilo de outra origem não deixa ler as regras
          return [];
        }
      })
      .join("\n");
    const html = `<!doctype html><html lang="pt-BR"><meta charset="utf-8"><title>Boleto</title><style>${estilos}
@media print { body > .bol-doc { display: block !important; } @page { size: A4; margin: 12mm; } }</style><body>${elemento?.outerHTML ?? ""}</body></html>`;
    return { arquivo: new File([html], "boleto.html", { type: "text/html" }) };
  });
}

/** Estado, consultas e ações compartilhadas da tela de Boletos emitidos. */
export function useBoletosTela(opcoes: { carregarApoio: boolean; paginada?: boolean }) {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const podeImp = usePodeImprimir()("financeiro.boletos");
  const podeEnviar = can("financeiro.boletos.editar") && can("financeiro.receber.ver");
  const qc = useQueryClient();
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const { confirm, node: confirmNode } = useConfirm();

  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>("boletos:periodo", () => periodoDoEndereco() ?? periodoDoMes());
  const [q, setQ] = useEstadoDaTela("boletos:q", () => doEndereco("q"));
  const busca = useDebouncedValor(q, 250);
  const [situacao, setSituacao] = useEstadoDaTela("boletos:situacao", () => {
    const s = doEndereco("situacao");
    return s && s in SITUACAO_BOLETO ? s : "";
  });
  const [avancada, setAvancada] = useEstadoDaTela("boletos:avancada", false);
  const [form, setForm] = useEstadoDaTela<BuscaBoletos>("boletos:form", BUSCA_BOLETOS_VAZIA);
  const [filtro, setFiltro] = useEstadoDaTela<BuscaBoletos>("boletos:filtro", BUSCA_BOLETOS_VAZIA);
  const [page, setPage] = usePaginaQueReinicia(busca);
  const [ver, setVer] = useEstadoDaTela<string | null>("boletos:ver", null);
  const [gerar, setGerar] = useEstadoDaTela("boletos:gerar", false);
  const [envio, setEnvio] = useEstadoDaTela<{ id: string; numero: number }[] | null>("boletos:envio", null);
  const [conferindo, setConferindo] = useEstadoDaTela<Boleto | null>("boletos:conferindo", null);
  const [codigoConf, setCodigoConf] = useEstadoDaTela("boletos:codigoConf", "");
  const [erroConf, setErroConf] = useEstadoDaTela("boletos:erroConf", "");

  // Filtros vindos do endereço só valem quando o endereço muda (não sobrescrevem a escolha do usuário)
  const searchAtual = typeof location !== "undefined" ? location.search : "";
  useReiniciarNaTela("boletos:endereco", searchAtual, () => {
    if (!searchAtual) return;
    const p = periodoDoEndereco(searchAtual);
    if (p) setPeriodo(p);
    const s = doEndereco("situacao", searchAtual);
    if (s && s in SITUACAO_BOLETO) setSituacao(s);
    const qUrl = doEndereco("q", searchAtual);
    if (qUrl) setQ(qUrl);
  });

  const apoioHabilitado = opcoes.carregarApoio || avancada;
  // erro-silencioso: erro exibido via ErroApoio em Boletos.tsx e celular/BoletosCelular.tsx
  const plano = useFinPlano({ enabled: apoioHabilitado });
  // erro-silencioso: erro exibido via ErroApoio em Boletos.tsx e celular/BoletosCelular.tsx
  const centros = useCentros({ enabled: apoioHabilitado });
  // erro-silencioso: erro exibido via ErroApoio em Boletos.tsx e celular/BoletosCelular.tsx
  const formas = useFinFormas({ enabled: apoioHabilitado });
  // erro-silencioso: erro exibido via ErroApoio em Boletos.tsx e celular/BoletosCelular.tsx
  const contas = useFinContas({ enabled: apoioHabilitado });

  const filtros = () => montarQueryBoletos(periodo, situacao, filtro);
  const consultar = (texto: string | undefined, p: number, per_page: number, signal?: AbortSignal) =>
    api.call(api.client.GET("/financeiro/boletos", { params: { query: { ...filtros(), q: texto, page: p, per_page } }, signal }));

  // erro-silencioso: erro exibido via CorpoDaLista/ErroCarregar em Boletos.tsx e celular/BoletosCelular.tsx
  const lista = useQuery({
    queryKey: ["boletos", "lista", busca, situacao, filtro, periodo.de, periodo.ate, page, registrosPorPagina],
    queryFn: () => consultar(busca || undefined, page, registrosPorPagina),
    placeholderData: keepPreviousData,
    enabled: !opcoes.paginada,
  });

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["boletos"] });
    qc.invalidateQueries({ queryKey: ["boleto"] });
    qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };

  const filtrando = contarFiltrosBoletos(filtro) > 0;
  const aplicar = () => {
    setFiltro(form);
    setPage(1);
    setAvancada(false);
  };
  const limpar = () => {
    setForm(BUSCA_BOLETOS_VAZIA);
    setFiltro(BUSCA_BOLETOS_VAZIA);
    setSituacao("");
    setPage(1);
  };

  const { executar: executarCancelar, ocupado: cancelando } = useAcaoUnicaDaTela("boletos:cancelar", async (b: Boleto) => {
    const enviado = b.situacao === "enviado" || b.situacao === "protestado";
    try {
      await api.call(api.client.POST("/financeiro/boletos/{id}/cancelar", { params: { path: { id: b.id } } }));
      toast(enviado ? "Boleto cancelado. O pedido de baixa segue na próxima remessa." : "Boleto cancelado");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });
  const cancelar = async (b: Boleto) => {
    const enviado = b.situacao === "enviado" || b.situacao === "protestado";
    const msg = b.canal === "api"
      ? "O cancelamento é feito imediatamente no banco. Se o cliente já pagou, o banco recusa."
      : enviado
        ? "O boleto já foi enviado ao banco: o pedido de baixa segue na próxima remessa. Até a baixa pelo banco, um pagamento ainda pode constar no retorno."
        : "O boleto ainda não foi enviado ao banco e é cancelado imediatamente.";
    if (!(await confirm(`Cancelar o boleto ${b.nosso_numero}?`, msg, "Cancelar boleto", true, "Cancelar", true))) return;
    await executarCancelar(b);
  };

  const { executar: consultarBanco, ocupado: consultandoBanco } = useAcaoUnicaDaTela("boletos:consultar-banco", async (b: Boleto) => {
    try {
      const novo = await api.call(api.client.POST("/financeiro/boletos/{id}/consultar-banco", { params: { path: { id: b.id } } }));
      toast(novo.situacao === "pago" ? "Pagamento confirmado pelo banco e baixado" : "Situação atualizada com o banco");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const { executar: executarConferir, ocupado: conferindoEmissao } = useAcaoUnicaDaTela(
    "boletos:conferir",
    async (b: Boleto, registrado: boolean, codigo?: string) => {
      try {
        await api.call(api.client.POST("/financeiro/boletos/{id}/conferir-emissao", { params: { path: { id: b.id } }, body: { registrado, codigo } }));
        toast(registrado ? "Boleto vinculado ao código do banco" : "Lançamento liberado para gerar outro boleto");
        setConferindo(null);
        setCodigoConf("");
        setErroConf("");
        recarregar();
      } catch (e) {
        if (registrado) setErroConf(errosDe(e).codigo ?? msgErroSimples(e));
        else toast(msgErroSimples(e), "erro");
      }
    },
  );
  const naoRegistrado = async (b: Boleto) => {
    if (
      !(await confirm(
        "Conferido: não foi registrado",
        "Confirme no portal do banco que NENHUM boleto deste lançamento existe. O lançamento fica livre para gerar outro; se o banco o tiver registrado, haverá dois boletos.",
        "Não foi registrado",
        true,
        "Cancelar",
        true,
      ))
    )
      return;
    await executarConferir(b, false);
  };

  const pdfBanco = (b: Boleto) =>
    baixar(`/financeiro/boletos/${b.id}/pdf-banco`, { nomeArquivo: () => `boleto-${b.nosso_numero || b.id}.pdf`, falha: "Não foi possível concluir." });

  const { executar: executarProtestar, ocupado: protestando } = useAcaoUnicaDaTela("boletos:protestar", async (b: Boleto) => {
    try {
      await api.call(api.client.POST("/financeiro/boletos/{id}/protestar", { params: { path: { id: b.id } } }));
      toast("Protesto solicitado: segue na próxima remessa");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });
  const protestar = async (b: Boleto) => {
    if (
      !(await confirm(
        `Pedir o protesto do boleto ${b.nosso_numero}?`,
        "A instrução de protesto segue na próxima remessa. O banco confirma no retorno.",
        "Pedir protesto",
        true,
        "Cancelar",
        true,
      ))
    )
      return;
    await executarProtestar(b);
  };

  return {
    can,
    podeImp,
    podeEnviar,
    registrosPorPagina,
    periodo,
    setPeriodo,
    q,
    setQ,
    busca,
    situacao,
    setSituacao,
    avancada,
    setAvancada,
    form,
    setForm,
    filtro,
    setFiltro,
    filtrando,
    page,
    setPage,
    ver,
    setVer,
    gerar,
    setGerar,
    envio,
    setEnvio,
    conferindo,
    setConferindo,
    codigoConf,
    setCodigoConf,
    erroConf,
    setErroConf,
    plano,
    centros,
    formas,
    contas,
    consultar,
    lista,
    recarregar,
    aplicar,
    limpar,
    cancelar,
    cancelando,
    consultarBanco,
    consultandoBanco,
    conferir: executarConferir,
    conferindoEmissao,
    naoRegistrado,
    pdfBanco,
    baixando,
    protestar,
    protestando,
    confirmNode,
  };
}

/** Consultas do detalhe e histórico de um boleto (usado pelo Modal no desktop e pela Folha no celular). */
export function useBoletoDetalhe(id: string) {
  const podeImp = usePodeImprimir()("financeiro.boletos");
  // erro-silencioso: erro exibido via ErroCarregar em Boletos.tsx e celular/BoletosCelular.tsx
  const det = useQuery({
    queryKey: ["boleto", id],
    queryFn: () => api.call(api.client.GET("/financeiro/boletos/{id}", { params: { path: { id } } })),
    enabled: podeImp,
    networkMode: "always",
  });
  // erro-silencioso: erro exibido via ErroCarregar em Boletos.tsx e celular/BoletosCelular.tsx
  const eventos = useQuery({
    queryKey: ["boleto", id, "eventos"],
    queryFn: () => api.call(api.client.GET("/financeiro/boletos/{id}/eventos", { params: { path: { id } } })),
    networkMode: "always",
  });
  return { podeImp, det, eventos, falhou: det.isError || eventos.isError };
}

const postGerarBoletos = (ids: string[], confirmarLink: boolean) =>
  api.call(
    api.client.POST("/financeiro/boletos", {
      body: { lancamento_ids: ids, ...(confirmarLink ? { confirmar_link_pagamento_ativo: true } : {}) },
    }),
  );

type ResultadoGerarBoletos = Awaited<ReturnType<typeof postGerarBoletos>>;

/** Estado e ação de gerar boletos a partir de recebimentos elegíveis. */
export function useGerarBoletos(onDone: () => void) {
  const toast = useToast();
  const [sel, setSel] = useEstadoDaTela<string[]>("boletos:gerar:sel", []);
  const [erros, setErros] = useEstadoDaTela<{ lancamento_id: string; mensagem: string }[]>("boletos:gerar:erros", []);
  const { confirm, node: confirmacao } = useConfirm();
  // erro-silencioso: erro exibido via CorpoDaLista/ErroCarregar em Boletos.tsx e celular/BoletosCelular.tsx
  const lista = useQuery({
    queryKey: ["boletos", "elegiveis"],
    queryFn: () => api.call(api.client.GET("/financeiro/boletos/elegiveis", { params: { query: { per_page: 100 } } })),
    networkMode: "always",
  });
  const itens = lista.data?.items ?? [];
  const livres = itens.filter((i) => !i.aviso);

  const limpar = () => {
    setSel([]);
    setErros([]);
  };

  const resultadoRef = useRef<ResultadoGerarBoletos | null>(null);
  const erroRef = useRef<unknown>(null);
  const { executar: enviarLote, ocupado } = useAcaoUnicaDaTela(
    "boletos:gerar:enviar",
    async (ids: string[], confirmarLink: boolean) => {
      resultadoRef.current = null;
      erroRef.current = null;
      try {
        resultadoRef.current = await postGerarBoletos(ids, confirmarLink);
      } catch (e) {
        erroRef.current = e;
      }
    },
  );

  // Confirmação de link ativo fica FORA da trava `useAcaoUnicaDaTela` (revisão lote 66)
  const gerarComConfirmacao = async (montarPergunta: (errosLink: { lancamento_id: string; mensagem: string }[]) => ReactNode) => {
    if (ocupado || sel.length === 0) return;
    await enviarLote(sel, false);
    if (erroRef.current) {
      toast(msgErroSimples(erroRef.current), "erro");
      return;
    }
    const r = resultadoRef.current;
    if (!r) return;
    const comLink = r.erros.filter((e) => e.codigo === "link-pagamento-ativo");
    if (comLink.length) {
      const ok = await confirm("Gerar mesmo assim?", montarPergunta(comLink), "Gerar mesmo assim", true, "Cancelar", true);
      if (ok) {
        await enviarLote(
          comLink.map((e) => e.lancamento_id),
          true,
        );
        const segunda: ResultadoGerarBoletos =
          resultadoRef.current ??
          ({ gerados: [], erros: comLink.map((x) => ({ ...x, mensagem: msgErroSimples(erroRef.current) })) } as ResultadoGerarBoletos);
        r.gerados = [...r.gerados, ...segunda.gerados];
        r.erros = [...r.erros.filter((e) => e.codigo !== "link-pagamento-ativo"), ...segunda.erros];
      }
    }
    if (r.erros.length) {
      setErros(r.erros);
      setSel(sel.filter((id) => r.erros.some((e) => e.lancamento_id === id)));
      toast(`${r.gerados.length} ${plural(r.gerados.length, "boleto gerado", "boletos gerados")} · ${r.erros.length} com problema`, "erro");
      void lista.refetch();
      if (r.gerados.length === 0) return;
    } else {
      toast(`${r.gerados.length} ${plural(r.gerados.length, "boleto gerado", "boletos gerados")}`);
      limpar();
    }
    onDone();
  };

  return { sel, setSel, erros, setErros, ocupado, lista, itens, livres, gerarComConfirmacao, limpar, confirmacao };
}

// ---------- Remessa ----------

export type FiltroRemessa = {
  forma: string;
  situacao: string;
  de: string;
  ate: string;
  compDe: string;
  compAte: string;
  plano: string;
  valorDe: string;
  valorAte: string;
  clienteId: string;
  clienteNome: string;
};

export const SITUACOES_REMESSA = [
  { value: "pendente_remessa", label: "Para enviar (novos e instruções)" },
  { value: "", label: "Todas" },
  { value: "nao_enviado", label: "Não enviado" },
  { value: "enviado", label: "Enviado" },
  { value: "cancelado", label: "Cancelado" },
  { value: "protestado", label: "Protestado" },
  { value: "rejeitado", label: "Rejeitado" },
];

export function movimentoDeBoleto(b: Boleto): "entrada" | "baixa" | "protesto" | null {
  if (b.instrucao === "baixa") return "baixa";
  if (b.instrucao === "protesto") return "protesto";
  return b.situacao === "nao_enviado" ? "entrada" : null;
}

export function resumoBuscaRemessa(total: number, elegiveis: number) {
  return `${total} ${plural(total, "boleto encontrado", "boletos encontrados")}, ${elegiveis} ${plural(elegiveis, "pode entrar", "podem entrar")} na remessa.`;
}

const postGerarRemessa = (forma_pagamento_id: string, boleto_ids: string[]) =>
  api.call(api.client.POST("/financeiro/boletos/remessas", { body: { forma_pagamento_id, boleto_ids } }));

export type RemessaGerada = Awaited<ReturnType<typeof postGerarRemessa>>;

export function useBoletoRemessa(opcoes: { carregarPlano?: boolean } = {}) {
  const toast = useToast();
  const { baixar, baixando } = useBaixarArquivo();
  const qc = useQueryClient();
  // erro-silencioso: erro exibido via ErroApoio em BoletoRemessa.tsx e celular/BoletoRemessaCelular.tsx
  const formas = useFormasBoleto();
  // erro-silencioso: erro exibido via ErroApoio em BoletoRemessa.tsx e celular/BoletoRemessaCelular.tsx
  const plano = useFinPlano({ enabled: opcoes.carregarPlano ?? true });
  const [passo, setPasso] = useEstadoDaTela<1 | 2 | 3>("remessa:passo", 1);
  const [form, setForm] = useEstadoDaTela<FiltroRemessa>("remessa:form", () => {
    const mes = periodoDoMes();
    return { forma: "", situacao: "pendente_remessa", de: mes.de, ate: mes.ate, compDe: "", compAte: "", plano: "", valorDe: "", valorAte: "", clienteId: "", clienteNome: "" };
  });
  const [filtro, setFiltro] = useEstadoDaTela<FiltroRemessa | null>("remessa:filtro", null);
  const [sel, setSel] = useEstadoDaTela<string[]>("remessa:sel", []);
  const [erro, setErro] = useEstadoDaTela("remessa:erro", "");
  const [gerada, setGerada] = useEstadoDaTela<RemessaGerada | null>("remessa:gerada", null);

  // erro-silencioso: erro exibido via CorpoDaLista/ErroCarregar em BoletoRemessa.tsx e celular/BoletoRemessaCelular.tsx
  const lista = useQuery({
    queryKey: ["boletos", "remessa", filtro],
    enabled: !!filtro,
    networkMode: "always",
    queryFn: () =>
      api.call(
        api.client.GET("/financeiro/boletos", {
          params: {
            query: {
              forma_pagamento_id: filtro!.forma,
              situacao: (filtro!.situacao || undefined) as never,
              de: filtro!.de || undefined,
              ate: filtro!.ate || undefined,
              competencia_de: filtro!.compDe || undefined,
              competencia_ate: filtro!.compAte || undefined,
              plano_conta_id: filtro!.plano || undefined,
              valor_de: filtro!.valorDe ? String(parseNum(filtro!.valorDe)) : undefined,
              valor_ate: filtro!.valorAte ? String(parseNum(filtro!.valorAte)) : undefined,
              pessoa_id: filtro!.clienteId || undefined,
              per_page: 500,
              sort: "vencimento",
            },
          },
        }),
      ),
  });
  // erro-silencioso: erro exibido via ErroCarregar em BoletoRemessa.tsx e celular/BoletoRemessaCelular.tsx
  const historico = useQuery({
    queryKey: ["boletos", "remessas"],
    queryFn: () => api.call(api.client.GET("/financeiro/boletos/remessas", { params: { query: { per_page: 10 } } })),
  });

  const itens = lista.data?.items ?? [];
  const elegiveis = itens.filter((b) => movimentoDeBoleto(b));
  const marcados = itens.filter((b) => sel.includes(b.id));
  const total = marcados.reduce((s, b) => s + (movimentoDeBoleto(b) === "entrada" ? parseNum(b.valor) : 0), 0);

  const buscar = () => {
    if (!form.forma) {
      setErro("Selecione a forma de pagamento dos boletos.");
      return false;
    }
    if (!form.de || !form.ate) {
      setErro("Informe o período de vencimento.");
      return false;
    }
    setErro("");
    setFiltro(form);
    setSel([]);
    setPasso(2);
    return true;
  };

  const { executar: gerar, ocupado } = useAcaoUnicaDaTela("remessa:gerar", async () => {
    if (!filtro || sel.length === 0) return;
    try {
      const r = await postGerarRemessa(filtro.forma, sel);
      setGerada(r);
      setPasso(3);
      qc.invalidateQueries({ queryKey: ["boletos"] });
      toast(`Remessa nº ${r.numero} gerada com ${r.quantidade} ${plural(r.quantidade, "boleto", "boletos")}`);
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  });

  const baixarRemessa = (id: string) => baixar(`/financeiro/boletos/remessas/${id}/arquivo`, { falha: "Não foi possível concluir." });
  const limparFiltros = () =>
    setForm((f) => ({ ...f, forma: "", situacao: "pendente_remessa", compDe: "", compAte: "", plano: "", valorDe: "", valorAte: "", clienteId: "", clienteNome: "" }));
  const novaRemessa = () => {
    setPasso(1);
    setGerada(null);
    setSel([]);
    setFiltro(null);
  };

  return {
    formas,
    plano,
    passo,
    setPasso,
    form,
    setForm,
    filtro,
    sel,
    setSel,
    erro,
    setErro,
    gerada,
    lista,
    historico,
    itens,
    elegiveis,
    marcados,
    total,
    buscar,
    gerar,
    ocupado,
    baixarRemessa,
    baixando,
    limparFiltros,
    novaRemessa,
  };
}

// ---------- Retorno ----------

export type Retorno = Schemas["BoletoRetorno"];
export type LinhaRetorno = Schemas["BoletoRetornoItem"];
export type EdicaoRetorno = { baixar: boolean; data: string; juros: string; desconto: string; tarifa: string };

export const OCORRENCIA_RETORNO: Record<string, { rotulo: string; cor: string }> = {
  liquidada: { rotulo: "Pago", cor: "verde" },
  confirmada: { rotulo: "Entrada confirmada", cor: "azul" },
  rejeitada: { rotulo: "Rejeitado", cor: "vermelho" },
  baixada: { rotulo: "Baixado pelo banco", cor: "cinza" },
  protestada: { rotulo: "Protestado", cor: "laranja" },
  outra: { rotulo: "Outra ocorrência", cor: "cinza" },
};

export const RESULTADO_RETORNO: Record<string, string> = {
  pendente: "",
  baixado: "Baixado",
  atualizado: "Boleto atualizado",
  ignorado: "Sem efeito",
  nao_encontrado: "Boleto não encontrado",
  ja_baixado: "Já estava baixado",
  erro: "Não baixado",
};

export const FORMATOS_RETORNO = ".ret,.txt,.crt,.sai,.rst,.ced,.r02,.r03";

export function edicaoInicialRetorno(l: LinhaRetorno): EdicaoRetorno {
  // pago a menos é baixa parcial e já vem marcado; só o pago a mais espera a conferência
  return { baixar: l.acao === "baixar" && Number(l.diferenca) <= 0, data: l.data_ocorrencia || l.data_credito || "", juros: n2(l.juros), desconto: n2(l.desconto), tarifa: n2(l.tarifa) };
}

export function diferencaRetorno(l: LinhaRetorno, e: EdicaoRetorno) {
  return parseNum(l.valor_pago) - (parseNum(l.saldo) + (parseNum(e.juros) || 0) - (parseNum(e.desconto) || 0));
}

export function useBoletoRetorno() {
  const toast = useToast();
  const qc = useQueryClient();
  const { confirm, node: confirmNode } = useConfirm();
  // erro-silencioso: erro exibido via ErroApoio em BoletoRetorno.tsx e celular/BoletoRetornoCelular.tsx
  const formas = useFormasBoleto();
  const [forma, setForma] = useEstadoDaTela("retorno:forma", "");
  const [arquivo, setArquivo] = useEstadoDaTela<File | null>("retorno:arquivo", null);
  const [erros, setErros] = useEstadoDaTela<Record<string, string>>("retorno:erros", {});
  const [ret, setRet] = useEstadoDaTela<Retorno | null>("retorno:ret", null);
  const [ed, setEd] = useEstadoDaTela<Record<string, EdicaoRetorno>>("retorno:ed", {});

  // erro-silencioso: erro exibido via ErroCarregar em BoletoRetorno.tsx e celular/BoletoRetornoCelular.tsx
  const historico = useQuery({
    queryKey: ["boletos", "retornos"],
    queryFn: () => api.call(api.client.GET("/financeiro/boletos/retornos", { params: { query: { per_page: 10 } } })),
  });

  const abrir = (r: Retorno) => {
    setRet(r);
    setEd(Object.fromEntries(r.itens.map((l) => [l.id, edicaoInicialRetorno(l)])));
  };

  const abrirPorId = async (id: string) => {
    try {
      abrir(await api.call(api.client.GET("/financeiro/boletos/retornos/{id}", { params: { path: { id } } })));
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };

  const { executar: carregar, ocupado: carregando } = useAcaoUnicaDaTela("retorno:carregar", async () => {
    const e: Record<string, string> = {};
    if (!forma) e.forma = "Selecione a forma de pagamento dos boletos.";
    if (!arquivo) e.arquivo = "Selecione o arquivo de retorno do banco.";
    setErros(e);
    if (Object.keys(e).length || !arquivo) return;
    try {
      const r = await api.upload<Retorno>(`/financeiro/boletos/retornos?forma_pagamento_id=${forma}`, arquivo, arquivo.name);
      abrir(r);
      if (r.reimportado_de) toast("Este arquivo já estava em conferência: prossiga a conferência.");
    } catch (err) {
      setErros({ arquivo: (err instanceof ApiError && err.fields.arquivo) || msgErroSimples(err, "Não foi possível ler o arquivo.") });
    }
  });

  const itens = ret?.itens ?? [];
  const marcados = itens.filter((l) => ed[l.id]?.baixar);
  const totalMarcado = marcados.reduce((s, l) => s + parseNum(l.valor_pago), 0);
  const mudar = (id: string, p: Partial<EdicaoRetorno>) => setEd((atual) => ({ ...atual, [id]: { ...atual[id], ...p } }));

  const { executar: executarAplicar, ocupado: aplicando } = useAcaoUnicaDaTela("retorno:aplicar", async () => {
    if (!ret) return;
    try {
      const r = await api.call(
        api.client.POST("/financeiro/boletos/retornos/{id}/aplicar", {
          params: { path: { id: ret.id } },
          body: {
            itens: marcados.map((l) => ({
              id: l.id,
              baixar: true,
              data: ed[l.id].data || undefined,
              juros: ed[l.id].juros,
              desconto: ed[l.id].desconto,
              tarifa: ed[l.id].tarifa,
            })),
          },
        }),
      );
      abrir(r);
      qc.invalidateQueries({ queryKey: ["boletos"] });
      qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
      toast(`${contagem(r.baixados, "baixado", "baixados")} · ${r.atualizados} ${plural(r.atualizados, "boleto atualizado", "boletos atualizados")}`);
    } catch (err) {
      toast(msgErroSimples(err), "erro");
    }
  });

  const aplicar = async () => {
    if (!ret) return;
    if (
      !(await confirm(
        `Baixar ${marcados.length} ${plural(marcados.length, "boleto", "boletos")}?`,
        "Cada pagamento é baixado no recebimento, com a data, os juros, o desconto e a tarifa conferidos aqui. As confirmações e rejeições do banco também são aplicadas aos boletos.",
        "Baixar",
        false,
        "Cancelar",
        true,
      ))
    )
      return;
    await executarAplicar();
  };

  const { executar: executarDescartar, ocupado: descartando } = useAcaoUnicaDaTela("retorno:descartar", async () => {
    if (!ret) return;
    try {
      await api.call(api.client.DELETE("/financeiro/boletos/retornos/{id}", { params: { path: { id: ret.id } } }));
      qc.invalidateQueries({ queryKey: ["boletos", "retornos"] });
      setRet(null);
      setArquivo(null);
    } catch (err) {
      toast(msgErroSimples(err), "erro");
    }
  });

  const descartar = async () => {
    if (!ret) return;
    if (ret.baixados + ret.atualizados > 0) {
      setRet(null);
      return;
    }
    if (
      !(await confirm(
        "Descartar esta conferência?",
        "Nenhuma baixa foi registrada. O arquivo pode ser carregado novamente depois.",
        "Descartar",
        true,
        "Cancelar",
        true,
      ))
    )
      return;
    await executarDescartar();
  };

  const concluido = ret?.status === "processado";
  const ocupado = carregando || aplicando || descartando;

  return {
    formas,
    forma,
    setForma,
    arquivo,
    setArquivo,
    erros,
    setErros,
    ret,
    setRet,
    ed,
    mudar,
    itens,
    marcados,
    totalMarcado,
    historico,
    abrir,
    abrirPorId,
    carregar,
    aplicar,
    descartar,
    concluido,
    ocupado,
    confirmNode,
  };
}
