// Regras compartilhadas de Promoções por e-mail (lista, editor em 4 etapas e relatório) para computador/tablet e celular (CEL-16B).
import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { FUSO_BRASILIA, deInputDataHora, fmtDataHoraCurta, fmtDataHoraSeg, paraInputDataHora } from "../../lib/datas";
import { useAcaoUnicaDaTela, useEstadoDaTela, useIntencaoDaTela } from "../../lib/estado-da-tela";
import { cabecalhoIdempotencia } from "../../lib/idempotencia";
import { brl } from "../../lib/format";
import { useLojas } from "../../lib/listas-apoio";
import { porcentagem } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { telaZerada } from "../../shell/troca";
import type { Tom } from "../../ui/celular/Linha";
import { useConfirm, useToast } from "../../ui/ui";
import { condicaoCompleta, descreverPublico, resumoExclusoesPublico, type CriteriosPublico } from "./publico-regras";

export const POR_PAGINA_CAMPANHAS = 15;
export const POR_PAGINA_DEST = 20;
export const BASE_CAMPANHAS = "/marketing/campanhas";

export type CampanhaMarketing = Schemas["CampanhaMarketing"];
export type RascunhoCampanha = Schemas["SalvarCampanhaMarketing"];
export type BlocoCampanha = Schemas["BlocoCampanhaMarketing"];

export const ETAPAS_CAMPANHA = ["Público", "Conteúdo", "Envio", "Revisão"] as const;

export const SITUACOES_CAMPANHA = {
  rascunho: "Rascunho",
  agendada: "Agendada",
  enviando: "Enviando",
  pausada: "Pausada",
  enviada: "Enviada",
  cancelada: "Cancelada",
} as const;

export type SituacaoCampanha = keyof typeof SITUACOES_CAMPANHA;

export const TOM_SITUACAO_CAMPANHA: Record<SituacaoCampanha, Tom> = {
  rascunho: "neutro",
  agendada: "info",
  enviando: "aviso",
  pausada: "aviso",
  enviada: "sucesso",
  cancelada: "perigo",
};

export const TIPOS_BLOCO: { value: BlocoCampanha["tipo"]; label: string }[] = [
  { value: "logo", label: "Logomarca" },
  { value: "titulo", label: "Título" },
  { value: "texto", label: "Texto" },
  { value: "imagem", label: "Imagem" },
  { value: "produtos", label: "Produtos" },
  { value: "botao", label: "Botão" },
  { value: "divisor", label: "Divisor" },
  { value: "espaco", label: "Espaço" },
];

export const EVENTOS_RELATORIO = {
  fila: "Na fila",
  enviado: "Enviado",
  entregue: "Entregue",
  devolvido: "Devolvido",
  recusado: "Recusado",
  erro: "Erro",
  aberto: "Aberto",
  clicado: "Clicado",
  descadastrado: "Descadastrado",
  spam: "Spam",
} as const;

export type FiltroEventoRelatorio = keyof typeof EVENTOS_RELATORIO;

export const novaCampanha = (): RascunhoCampanha => ({
  nome: "",
  assunto: "",
  combinar: "e",
  condicoes: [],
  blocos: [],
});

export function percentual(n: number, total: number): string {
  return total ? porcentagem(n / total) : "—";
}

export function dataLocalCampanha(data: string): string {
  return fmtDataHoraCurta(data, FUSO_BRASILIA);
}

export function moedaCampanha(valor: string): string {
  return brl(Number(valor));
}

export type ControleCampanha = "pausar" | "retomar" | "cancelar";

export function controlesDaCampanha(situacao: string): readonly ControleCampanha[] {
  const mapa: Record<string, readonly ControleCampanha[]> = {
    agendada: ["pausar", "cancelar"],
    enviando: ["pausar", "cancelar"],
    pausada: ["retomar", "cancelar"],
  };
  return mapa[situacao] ?? [];
}

export function useCampanhasLista() {
  const can = useCan();
  const [busca, setBusca] = useEstadoDaTela("mk-camp:busca", "");
  const [situacao, setSituacao] = useEstadoDaTela<SituacaoCampanha | "">("mk-camp:situacao", "");
  const [pagina, setPagina] = useEstadoDaTela("mk-camp:pagina", 1);
  // Mesmo período padrão do computador («90 dias», defeito r)
  const [periodo, setPeriodo] = useEstadoDaTela("mk-camp:periodo", "90");
  const [somenteFila, setSomenteFila] = useEstadoDaTela("mk-camp:fila", false);
  const [edicao, setEdicao] = useEstadoDaTela<(RascunhoCampanha & { id?: string }) | undefined>("mk-camp:edicao", undefined);
  // Chave por abertura: fechar o editor descarta o rascunho; girar o aparelho mantém a mesma abertura.
  const [aberturaEdicao, setAberturaEdicao] = useEstadoDaTela("mk-camp:abertura", 0);
  const [relatorio, setRelatorio] = useEstadoDaTela<CampanhaMarketing | undefined>("mk-camp:relatorio", undefined);
  const [aberturaRelatorio, setAberturaRelatorio] = useEstadoDaTela("mk-camp:abertura-rel", 0);

  // erro-silencioso: quem mostra o erro são as telas (computador e celular), com ErroOpcoes
  const resumo = useQuery({
    queryKey: ["mk-campanhas", "resumo"],
    refetchInterval: 5000,
    queryFn: () => api.call(api.client.GET("/marketing/campanhas/resumo")),
  });

  const lista = useQuery({
    queryKey: ["mk-campanhas", busca, situacao, periodo, pagina],
    refetchInterval: 5000,
    queryFn: () =>
      api.call(
        api.client.GET(BASE_CAMPANHAS, {
          params: {
            query: {
              q: busca,
              situacao: situacao || undefined,
              page: pagina,
              per_page: POR_PAGINA_CAMPANHAS,
              order: "desc",
              desde: periodo ? new Date(Date.now() - Number(periodo) * 86400000).toISOString() : undefined,
            },
          },
        }),
      ),
  });

  const abrirNova = useCallback(() => {
    setAberturaEdicao((n) => n + 1);
    setEdicao(novaCampanha());
  }, [setAberturaEdicao, setEdicao]);

  const abrirEdicao = useCallback(
    (c: CampanhaMarketing) => {
      setAberturaEdicao((n) => n + 1);
      setEdicao(c);
    },
    [setAberturaEdicao, setEdicao],
  );

  const fecharEdicao = useCallback(() => {
    setAberturaEdicao((n) => n + 1);
    setEdicao(undefined);
  }, [setAberturaEdicao, setEdicao]);

  const alternarFila = useCallback(() => {
    const proximo = !somenteFila;
    setSomenteFila(proximo);
    setSituacao(proximo ? "enviando" : "");
    setPagina(1);
  }, [somenteFila, setSomenteFila, setSituacao, setPagina]);

  const mudarBusca = useCallback(
    (v: string) => {
      setBusca(v);
      setPagina(1);
    },
    [setBusca, setPagina],
  );

  const mudarSituacao = useCallback(
    (v: SituacaoCampanha | "") => {
      setSituacao(v);
      setSomenteFila(false);
      setPagina(1);
    },
    [setSituacao, setSomenteFila, setPagina],
  );

  const mudarPeriodo = useCallback(
    (v: string) => {
      setPeriodo(v);
      setPagina(1);
    },
    [setPeriodo, setPagina],
  );

  const semRedeLista = !lista.data && lista.isPaused && !lista.isError;

  return {
    can,
    busca,
    mudarBusca,
    situacao,
    mudarSituacao,
    pagina,
    setPagina,
    periodo,
    mudarPeriodo,
    somenteFila,
    alternarFila,
    edicao,
    aberturaEdicao,
    abrirNova,
    abrirEdicao,
    fecharEdicao,
    relatorio,
    aberturaRelatorio,
    abrirRelatorio: (c: CampanhaMarketing) => {
      setAberturaRelatorio((n) => n + 1);
      setRelatorio(c);
    },
    fecharRelatorio: () => setRelatorio(undefined),
    resumo,
    lista,
    semRedeLista,
  };
}

export type AcaoListaCampanha = "excluir" | "duplicar" | "nao-abriu" | "pausar" | "retomar" | "cancelar";

export function useCampanhaAcoes({ id: daLinha, protegido = false }: { id: string; protegido?: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node: confirmNode } = useConfirm();

  const mut = useMutation({
    networkMode: protegido ? "always" : "online",
    mutationFn: async ({ id, acao }: { id: string; acao: AcaoListaCampanha }) => {
      const params = { path: { id } };
      if (acao === "excluir") {
        await api.call(api.client.DELETE("/marketing/campanhas/{id}", { params }));
      } else if (acao === "duplicar" || acao === "nao-abriu") {
        await api.call(api.client.POST("/marketing/campanhas/{id}/duplicar", { params, body: { so_quem_nao_abriu: acao === "nao-abriu" } }));
      } else {
        await api.call(api.client.POST(`/marketing/campanhas/{id}/${acao}`, { params }));
      }
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["mk-campanhas"] });
    },
    onError: (e) => toast(e.message, "erro"),
  });

  const acaoUnica = useAcaoUnicaDaTela(`mk-camp:acao-linha:${daLinha}`, async (id: string, acao: AcaoListaCampanha, aoConcluir?: () => void) => {
    try {
      await mut.mutateAsync({ id, acao });
      aoConcluir?.();
    } catch {
      // erro já anunciado no toast do useMutation
    }
  });

  /** `campanha`: quem vai receber, para a pergunta de «Retomar» no celular. */
  const executar = async (id: string, acao: AcaoListaCampanha, aoConcluir?: () => void, campanha?: CampanhaMarketing) => {
    if (acaoUnica.ocupado) return;
    if (acao === "retomar" && protegido && campanha) {
      const { publico, enviados } = campanha.totais;
      const quem =
        publico > 0
          ? `Destinatários que ainda não receberam: ${Math.max(0, publico - enviados)}`
          : `Público: ${descreverPublico(campanha.condicoes ?? [], campanha.combinar ?? "e")}`;
      const ok = await confirm(
        "Retomar o envio?",
        `Promoção «${campanha.nome}». Canal: e-mail. ${quem}. Os envios são feitos entre 08:00 e 20:00, no horário da Bahia.`,
        "Retomar envio",
        false,
        "Manter pausada",
        true,
      );
      if (!ok) return;
    }
    if (acao === "cancelar") {
      const ok = await confirm(
        "Cancelar o envio?",
        "O envio da promoção é interrompido e não pode ser retomado.",
        "Cancelar envio",
        true,
        protegido ? "Manter envio" : "Cancelar",
        protegido,
      );
      if (!ok) return;
    }
    if (acao === "excluir") {
      const ok = await confirm(
        "Excluir o rascunho?",
        "O rascunho será excluído e não poderá ser recuperado.",
        "Excluir",
        true,
        "Cancelar",
        protegido,
      );
      if (!ok) return;
    }
    await acaoUnica.executar(id, acao, aoConcluir);
  };

  return {
    executar,
    ocupado: acaoUnica.ocupado || mut.isPending,
    confirmNode,
  };
}

type EstadoEditor = {
  dados: RascunhoCampanha & { id?: string };
  /** O que o servidor tem (JSON): diferente disso há algo a perder. */
  salvo: string;
  passo: number;
  quando: string;
  modo: "agora" | "agendar";
  emails: string;
  prioritaria: boolean;
  erro: string;
  selecionado: number;
  previewMovel: boolean;
  visitaPublico: number;
};

type ControleExecucao = {
  ctl: AbortController | null;
  /** O pedido de envio (ou de teste) já saiu: fechar não o desfaz, então não se finge que cancelou. */
  pedido: boolean;
  fechado: boolean;
};

const INTERROMPIDO = "Envio interrompido antes de ser pedido. Nada foi enviado.";

type AcaoEditor = { ir?: number; publico?: CriteriosPublico; enviar?: boolean; teste?: boolean; fechar?: boolean; aoConcluir?: () => void };

/** `celular`: pergunta antes de enviar, interrompe ao fechar e nunca deixa o envio parado esperando o sinal. */
export function useCampanhaEditor({
  inicial,
  abertura,
  fechar,
  celular = false,
}: {
  inicial: RascunhoCampanha & { id?: string };
  abertura: number;
  fechar: () => void;
  celular?: boolean;
}) {
  const chave = `mk-camp-ed:${abertura}`;

  const [estado, setEstado] = useEstadoDaTela<EstadoEditor>(chave, () => {
    const data = (inicial as Partial<CampanhaMarketing>).agendada_para;
    return {
      dados: inicial,
      salvo: JSON.stringify(inicial),
      passo: 0,
      quando: data ? paraInputDataHora(data, FUSO_BRASILIA) : "",
      modo: inicial.id && data ? "agendar" : "agora",
      emails: "",
      prioritaria: false,
      erro: "",
      selecionado: 0,
      previewMovel: false,
      visitaPublico: 0,
    };
  });

  // No EstadoDaTela por abertura: girar o aparelho não aborta a gravação em curso.
  const [exec] = useEstadoDaTela<ControleExecucao>(`${chave}:exec`, () => ({ ctl: null, pedido: false, fechado: false }));

  const toast = useToast();
  const qc = useQueryClient();
  const can = useCan();
  // erro-silencioso: quem mostra o erro são as telas (computador e celular), com ErroOpcoes
  const lojas = useLojas();
  const { confirm, node: confirmNode } = useConfirm();

  const estadoRef = useRef(estado);
  estadoRef.current = estado;

  const aplicar = useCallback(
    (alteracao: Partial<RascunhoCampanha>) => {
      setEstado((e) => ({ ...e, dados: { ...e.dados, ...alteracao } }));
    },
    [setEstado],
  );

  const atualizarPublico = useCallback(
    (publico: CriteriosPublico) => {
      setEstado((e) => ({ ...e, dados: { ...e.dados, ...publico } }));
    },
    [setEstado],
  );

  /** Cancela o que ainda não saiu: a gravação em curso é interrompida e o envio que viria depois dela não é pedido. */
  const abortar = useCallback(() => {
    if (!exec.pedido) exec.ctl?.abort();
  }, [exec]);

  // Sair da rota (barra lateral, sino, atalho) ou trocar de loja com «Trocar e descartar», que recria a tela na mesma rota,
  // com a gravação lenta de um envio pedido no celular também não envia, em qualquer das duas vistas. Girar o aparelho troca a vista sem mudar a rota. Envio pedido no computador não é afetado.
  useEffect(() => {
    const rota = window.location.pathname;
    const recriada = telaZerada.obter();
    return () => {
      if (window.location.pathname !== rota || telaZerada.obter() !== recriada) abortar();
    };
  }, [abortar]);

  const cancelarEFechar = useCallback(() => {
    abortar();
    exec.fechado = true;
    fechar();
  }, [abortar, exec, fechar]);

  const criteriosJson = useMemo(
    () => JSON.stringify({ condicoes: estado.dados.condicoes ?? [], combinar: estado.dados.combinar ?? "e" }),
    [estado.dados.condicoes, estado.dados.combinar],
  );
  const condicoesProntas = useMemo(
    () => (estado.dados.condicoes ?? []).every(condicaoCompleta),
    [estado.dados.condicoes],
  );

  // Na revisão do celular, a contagem e as exclusões que a confirmação mostra.
  const contagemRevisao = useQuery({
    queryKey: ["mk-contagem-revisao", criteriosJson],
    enabled: celular && estado.passo === 3 && condicoesProntas,
    retry: false,
    queryFn: ({ signal }) =>
      api.call(
        api.client.POST("/marketing/publicos/contar", {
          params: { query: { page: 1, per_page: 20 } },
          body: JSON.parse(criteriosJson) as CriteriosPublico,
          signal,
        }),
      ),
  });

  // erro-silencioso: quem mostra o erro são as telas (computador e celular), com ErroCarregar
  const previsao = useQuery({
    queryKey: ["mk-previsao", estado.dados.id, estado.dados.versao, estado.modo, estado.quando, estado.prioritaria],
    enabled: !!estado.dados.id && estado.passo === 2,
    queryFn: () =>
      api.call(
        api.client.GET("/marketing/campanhas/{id}/previsao", {
          params: {
            path: { id: estado.dados.id! },
            query: {
              agendada_para: estado.modo === "agendar" && estado.quando ? deInputDataHora(estado.quando) : undefined,
              prioritaria: estado.prioritaria,
            },
          },
        }),
      ),
  });

  // GRAVA-77: a resposta perdida no cadastro do rascunho é reenviada com a mesma chave e não cria outra promoção
  const intencao = useIntencaoDaTela(`${chave}:criar`);

  async function gravar(novo: RascunhoCampanha & { id?: string }, signal?: AbortSignal) {
    const body: RascunhoCampanha = {
      nome: novo.nome,
      assunto: novo.assunto,
      pre_cabecalho: novo.pre_cabecalho,
      remetente_nome: novo.remetente_nome,
      responder_para: novo.responder_para,
      loja_id: novo.loja_id,
      condicoes: novo.condicoes,
      combinar: novo.combinar,
      blocos: novo.blocos,
      versao: novo.versao,
    };
    try {
      const c = novo.id
        ? await api.call(api.client.PUT("/marketing/campanhas/{id}", { params: { path: { id: novo.id } }, body, signal }))
        : await intencao(body, (k) => api.call(api.client.POST(BASE_CAMPANHAS, { params: { header: cabecalhoIdempotencia(k) }, body, signal })));
      setEstado((e) => ({ ...e, dados: c, salvo: JSON.stringify(c) }));
      return c;
    } finally {
      // também no erro: a resposta pode ter se perdido depois de o rascunho ser gravado
      void qc.invalidateQueries({ queryKey: ["mk-campanhas"] });
    }
  }

  const mut = useMutation({
    networkMode: celular ? "always" : "online",
    mutationFn: async (a: AcaoEditor) => {
      setEstado((e) => ({ ...e, erro: "" }));
      // no computador nada é interrompido: sair da janela deixa o pedido terminar, como sempre
      const ctl = celular ? new AbortController() : null;
      const signal = ctl?.signal;
      exec.ctl = ctl;
      exec.pedido = false;
      const atual = estadoRef.current;
      const c = await gravar({ ...atual.dados, ...a.publico }, signal);
      if (signal?.aborted) {
        if (a.enviar) toast(INTERROMPIDO, "ok");
        return;
      }
      if (a.enviar) {
        const agendada_para = atual.modo === "agendar" ? deInputDataHora(atual.quando) : undefined;
        exec.pedido = true;
        await api.call(
          api.client.POST("/marketing/campanhas/{id}/enviar", {
            params: { path: { id: c.id } },
            body: { agendada_para, versao: c.versao!, prioritaria: atual.prioritaria },
          }),
        );
        toast("Promoção colocada na fila.", "ok");
      }
      if (a.teste) {
        exec.pedido = true;
        await api.call(
          api.client.POST("/marketing/campanhas/{id}/teste", {
            params: { path: { id: c.id } },
            body: { emails: atual.emails.split(/[\s,;]+/).filter(Boolean) },
          }),
        );
        toast("E-mail de teste enviado.", "ok");
      }
      a.aoConcluir?.();
      if (exec.fechado) return;
      if (a.ir !== undefined) setPasso(a.ir);
      if (a.fechar || a.enviar) {
        void qc.invalidateQueries({ queryKey: ["mk-campanhas"] });
        fechar();
      }
    },
    onError: (e, a) => {
      if (exec.ctl?.signal.aborted && !exec.pedido) {
        if (a.enviar) toast(INTERROMPIDO, "ok"); // interrompido por quem fechou ou voltou
        return;
      }
      setEstado((st) => ({ ...st, erro: e.message }));
    },
  });

  const acaoUnica = useAcaoUnicaDaTela(`mk-camp-ed-acao:${abertura}`, async (a: AcaoEditor) => {
    await mut.mutateAsync(a).catch(() => undefined); // melhor-esforço: a mensagem fica em `erro`
  });

  const setPasso = (passo: number) =>
    setEstado((e) => ({ ...e, passo, visitaPublico: e.passo === 0 && passo !== 0 ? e.visitaPublico + 1 : e.visitaPublico }));

  const enviarComConfirmacao = async () => {
    if (acaoUnica.ocupado) return;
    const atual = estadoRef.current;
    const contagem = contagemRevisao.data;
    if (!contagem) return;
    const destinatarios = `${contagem.fora_do_bloqueio} ${contagem.fora_do_bloqueio === 1 ? "destinatário" : "destinatários"}`;
    const quando =
      atual.modo === "agendar" && atual.quando
        ? `Agendada para ${fmtDataHoraSeg(deInputDataHora(atual.quando), FUSO_BRASILIA)}.`
        : "Envio na próxima janela disponível (08:00 às 20:00, horário da Bahia).";
    const ok = await confirm(
      atual.modo === "agendar" ? "Agendar promoção?" : "Confirmar envio da promoção?",
      `Canal: e-mail. Público: ${descreverPublico(atual.dados.condicoes ?? [], atual.dados.combinar ?? "e")}. Destinatários: ${destinatarios}. Exclusões: ${resumoExclusoesPublico(contagem)}. ${quando}`,
      atual.modo === "agendar" ? "Agendar promoção" : "Confirmar envio",
      false,
      "Cancelar",
      true,
    );
    if (ok) await acaoUnica.executar({ enviar: true });
  };

  /** No celular o e-mail de teste só sai depois de confirmado. */
  const testarComConfirmacao = async (aoConcluir: () => void) => {
    if (acaoUnica.ocupado) return;
    const atual = estadoRef.current;
    const enderecos = atual.emails.split(/[\s,;]+/).filter(Boolean);
    if (!enderecos.length) return;
    const ok = await confirm(
      "Confirmar o e-mail de teste?",
      `Promoção «${atual.dados.nome || "Sem nome"}». Canal: e-mail. Destinatários do teste: ${enderecos.join(", ")}.`,
      "Confirmar teste",
      false,
      "Cancelar",
      true,
    );
    if (ok) await acaoUnica.executar({ teste: true, aoConcluir });
  };

  const moverBloco = useCallback(
    (origem: number, destino: number) => {
      setEstado((e) => {
        const novos = [...(e.dados.blocos ?? [])];
        const [b] = novos.splice(origem, 1);
        if (!b) return e;
        novos.splice(destino, 0, b);
        return { ...e, dados: { ...e.dados, blocos: novos }, selecionado: destino };
      });
    },
    [setEstado],
  );

  const adicionarBloco = useCallback(
    (tipo: BlocoCampanha["tipo"]) => {
      setEstado((e) => {
        const blocos = e.dados.blocos ?? [];
        if (blocos.length >= 40) return e;
        return { ...e, selecionado: blocos.length, dados: { ...e.dados, blocos: [...blocos, { tipo }] } };
      });
    },
    [setEstado],
  );

  const alterarBloco = useCallback(
    (indice: number, novo: BlocoCampanha) => {
      setEstado((e) => ({
        ...e,
        dados: { ...e.dados, blocos: (e.dados.blocos ?? []).map((x, i) => (i === indice ? novo : x)) },
      }));
    },
    [setEstado],
  );

  const removerBloco = useCallback(
    (indice: number) => {
      setEstado((e) => {
        const novos = (e.dados.blocos ?? []).filter((_, i) => i !== indice);
        return { ...e, dados: { ...e.dados, blocos: novos }, selecionado: Math.max(0, indice - 1) };
      });
    },
    [setEstado],
  );

  const sujo = JSON.stringify(estado.dados) !== estado.salvo;
  const semRedeContagem = estado.passo === 3 && condicoesProntas && !contagemRevisao.data && contagemRevisao.isPaused && !contagemRevisao.isError;

  return {
    can,
    lojas,
    dados: estado.dados,
    passo: estado.passo,
    quando: estado.quando,
    modo: estado.modo,
    emails: estado.emails,
    prioritaria: estado.prioritaria,
    erro: estado.erro,
    selecionado: estado.selecionado,
    previewMovel: estado.previewMovel,
    visitaPublico: estado.visitaPublico,
    blocos: estado.dados.blocos ?? [],
    condicoesProntas,
    contagemRevisao,
    semRedeContagem,
    previsao,
    sujo,
    ocupado: acaoUnica.ocupado,
    confirmNode,
    aplicar,
    atualizarPublico,
    setPasso,
    setQuando: (quando: string) => setEstado((e) => ({ ...e, quando })),
    setModo: (modo: "agora" | "agendar") => setEstado((e) => ({ ...e, modo })),
    setEmails: (emails: string) => setEstado((e) => ({ ...e, emails })),
    setPrioritaria: (prioritaria: boolean) => setEstado((e) => ({ ...e, prioritaria })),
    setErro: (erro: string) => setEstado((e) => ({ ...e, erro })),
    setSelecionado: (selecionado: number) => setEstado((e) => ({ ...e, selecionado })),
    setPreviewMovel: (previewMovel: boolean) => setEstado((e) => ({ ...e, previewMovel })),
    moverBloco,
    adicionarBloco,
    alterarBloco,
    removerBloco,
    executar: acaoUnica.executar,
    enviarComConfirmacao,
    testarComConfirmacao,
    abortar,
    cancelarEFechar,
  };
}

export function usePreviaCampanha(dados: RascunhoCampanha) {
  const ids = [...new Set((dados.blocos ?? []).flatMap((b) => b.produtos ?? []))].join(",");
  // erro-silencioso: quem mostra o erro são as telas (computador e celular), com ErroOpcoes
  const itens = useQuery({
    queryKey: ["mk-previa-produtos", dados.loja_id, ids],
    enabled: !!ids,
    queryFn: () => api.call(api.client.GET("/produtos", { params: { query: { ids, loja_id: dados.loja_id, per_page: 500 } } })),
  });
  const loja = dados.loja_id;
  // erro-silencioso: quem mostra o erro são as telas (computador e celular), com ErroOpcoes
  const logo = useQuery({
    queryKey: ["mk-previa-logo", loja],
    enabled: !!loja && (dados.blocos ?? []).some((b) => b.tipo === "logo"),
    queryFn: () => api.call(api.client.GET("/lojas/{id}/logo", { params: { path: { id: loja! } } })),
  });
  return { itens, logo };
}

export function useEditarBloco(bloco: BlocoCampanha, mudar: (b: BlocoCampanha) => void) {
  const [busca, setBusca] = useState("");
  // erro-silencioso: quem mostra o erro são as telas (computador e celular), com ErroOpcoes
  const produtos = useQuery({
    queryKey: ["mk-bloco-produtos", busca],
    enabled: bloco.tipo === "produtos",
    queryFn: () => api.call(api.client.GET("/produtos", { params: { query: { q: busca, per_page: 30 } } })),
  });
  const imagem = useMutation({
    mutationFn: async (arquivo: File) => {
      const body = await api.upload<Schemas["ImagemCampanhaMarketing"]>("/marketing/campanhas/imagens", arquivo, arquivo.name);
      return body.url;
    },
    onSuccess: (url) => mudar({ ...bloco, url }),
  });
  return { busca, setBusca, produtos, imagem };
}

export function useCampanhaRelatorio(campanhaId: string, abertura: number) {
  const podeLink = useCan()("marketing.promocoes.enviar");
  const chave = `mk-rel:${campanhaId}:${abertura}`; // cada abertura do relatório começa sem busca nem filtro
  const [pagina, setPagina] = useEstadoDaTela(`${chave}:pag`, 1);
  const [busca, setBusca] = useEstadoDaTela(`${chave}:busca`, "");
  const [filtro, setFiltro] = useEstadoDaTela<FiltroEventoRelatorio | "">(`${chave}:filtro`, "");

  const q = useQuery({
    queryKey: ["mk-relatorio", campanhaId, pagina, busca, filtro],
    refetchInterval: 3000,
    queryFn: () =>
      api.call(
        api.client.GET("/marketing/campanhas/{id}/relatorio", {
          params: {
            path: { id: campanhaId },
            query: { page: pagina, per_page: POR_PAGINA_DEST, q: busca, situacao: filtro || undefined },
          },
        }),
      ),
  });

  const mudarBusca = (v: string) => {
    setBusca(v);
    setPagina(1);
  };
  const mudarFiltro = (v: FiltroEventoRelatorio | "") => {
    setFiltro(v);
    setPagina(1);
  };
  const semRede = !q.data && q.isPaused && !q.isError;

  return { podeLink, pagina, setPagina, busca, mudarBusca, filtro, mudarFiltro, q, semRede };
}
