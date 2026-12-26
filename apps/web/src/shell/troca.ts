// TROCA-LOJA-62: a porta única para trocar de loja ou de empresa (topo, gaveta, seletor de empresas e Modo vendedor).
// Pede ao servidor, recarrega os dados e abre a cortina laranja (cortina.ts, pedaço à parte) por cima.
import type { Query, QueryClient } from "@tanstack/react-query";
import { esquecerPreenchido, perguntarTroca } from "../lib/loja-da-tela";
import { criarArmazem } from "../lib/store-externo";
import { historicoAssentado } from "../ui/layers";
import "./troca.css";

/** Há uma troca esperando o servidor: o seletor mostra ocupado e o segundo clique não faz nada. */
export const trocando = criarArmazem(false);
/** O servidor já trocou e o conteúdo ainda é o anterior: fica escondido, com o aviso do TrocaEspera no lugar. */
export const espera = criarArmazem<{ alvo: "loja" | "empresa"; demorou: boolean } | null>(null);

const carregarCortina = () => import("./cortina");
/** TROCA-LOJA-63: «Trocar e descartar» remonta a tela (a casca usa como `key`), para nada digitado sobrar nela. */
export const telaZerada = criarArmazem(0);

/** Quem pode trocar baixa a cortina antes do primeiro clique. */
export const aquecerCortina = () => void carregarCortina().catch(() => undefined); // melhor-esforço: sem o pedaço, a troca ainda o pede

/** A cortina é enfeite: se o pedaço não chegar neste tempo (rede pendurada, deploy no meio), a troca segue com o aviso de sempre. */
const ESPERA_DA_CORTINA = 1000;
/** Depois disto o aviso explica a demora e oferece tentar de novo ou recarregar. */
const DEMOROU = 10_000;
const pausa = (ms: number) => new Promise<void>((ok) => setTimeout(ok, ms));
/** Número da troca: só a última abre a cortina e devolve o conteúdo. */
let ultima = 0;
let desde = 0;
let inicio = 0;

/**
 * Consultas da casca (sino, contadores, assistente, preferências da conta): o conteúdo não espera por elas, porque uma que não
 * responda esconderia todas as telas. Consulta nova na casca entra aqui.
 */
const DA_CASCA: readonly (readonly string[])[] = [
  ["notificacoes", "selo"], ["notificacoes", "painel"], ["confirmacao-email"], ["avisos-plataforma"], ["conta-plano"], ["logo"], ["cmdk"],
  ["ia-uso"], ["ia-resumo", "ultimo"], ["ia-pedido-vivo"], ["ia-memoria"], ["ia-config"], ["ia-recursos"], ["ia-joinha-resumo"], ["meu-uso-ia"],
  ["empresas-grupo"], ["grupo-economico"], ["grupos-acesso-grupo"], ["2fa-estado"], ["celular-estado"], ["telegram-estado"],
];

const daCasca = (q: Query) => DA_CASCA.some((chave) => chave.every((parte, i) => q.queryKey[i] === parte));

/** Consulta do conteúdo que está na tela e ainda não respondeu desde a troca (vale para a que nasce depois, com a loja na chave). */
const presa = (q: Query) =>
  q.getObserversCount() > 0 && !q.isDisabled() && q.state.fetchStatus !== "paused" && q.state.dataUpdatedAt < desde && q.state.errorUpdatedAt < desde
  && !daCasca(q);
const presas = (qc: QueryClient) => qc.getQueryCache().findAll({ predicate: presa });

/** Loja nova: o que está em memória é da anterior. O que ninguém olha sai; o que está na tela é buscado de novo. */
export async function recarregarLoja(qc: QueryClient) {
  qc.removeQueries({ predicate: (q) => q.getObserversCount() === 0 });
  // a primeira busca ainda em voo saiu com a loja anterior e o invalidate a reaproveitaria: cancela antes
  await qc.cancelQueries({ predicate: (q) => q.getObserversCount() > 0 && q.state.data === undefined });
  await qc.invalidateQueries();
}

/** O digitado vai embora de propósito: a tela nasce de novo, sem os dados da loja anterior em memória. */
async function descartarTela(qc: QueryClient) {
  qc.removeQueries({ predicate: (q) => q.getObserversCount() === 0 });
  // o «quem sou eu» e a casca ficam: sem eles a casca inteira desmontaria
  void qc.resetQueries({ predicate: (q) => q.queryKey[0] !== "me" && !daCasca(q) }).catch(() => undefined); // melhor-esforço: o que falhar aparece na própria tela
  esquecerPreenchido();
  telaZerada.definir((n) => n + 1);
  await pausa(0); // a tela antiga (e a guarda dela) sai antes de quem chamou navegar
}

/** «Tentar de novo»: larga os pedidos pendurados e pede outra vez. */
export async function tentarDeNovo(qc: QueryClient) {
  const alvo = new Set(presas(qc));
  inicio = Date.now();
  espera.definir((e) => e && { ...e, demorou: false });
  await qc.cancelQueries({ predicate: (q) => alvo.has(q) });
  await qc.refetchQueries({ predicate: (q) => alvo.has(q) });
}

// «Recarregar» pergunta antes se a pessoa digitou algo nesta tela (formulário sem a guarda useSaidaSegura).
let digitadoEm = "";
document.addEventListener("input", (e) => {
  if (e.isTrusted && (e.target as Element).closest?.("main.page, main.cp-col, .cp-painel")) digitadoEm = location.pathname;
}, true);
export const digitouAqui = () => digitadoEm === location.pathname;

/** Devolve o conteúdo quando o que está na tela respondeu; aos 10 s o aviso muda. Uma troca mais nova assume o lugar. */
async function esperar(qc: QueryClient, esta: number, retorno?: () => HTMLElement | null) {
  do {
    await pausa(50);
    if (esta !== ultima) return;
    if (Date.now() - inicio >= DEMOROU) espera.definir((e) => (e && !e.demorou ? { ...e, demorou: true } : e));
  } while (presas(qc).length > 0);
  const noAviso = !!document.activeElement?.closest(".troca-espera");
  delete document.documentElement.dataset.carregando;
  espera.definir(null);
  if (noAviso) retorno?.()?.focus({ preventScroll: true });
}

export async function trocarComCortina({ alvo, id, nome, qc, aplicar, recarregar, retorno, semCortina, semPerguntar }: {
  alvo: "loja" | "empresa";
  /** A loja pedida (a da própria tela não pergunta nada). */
  id?: string;
  nome: string;
  qc: QueryClient;
  /** Pede a troca ao servidor. `false` = não aconteceu (sem cortina); o erro sobe para quem chamou. */
  aplicar: () => Promise<boolean>;
  recarregar: () => Promise<unknown>;
  /** Para onde o foco volta, se a troca o deixou perdido. */
  retorno?: () => HTMLElement | null;
  /** Sem o pedaço da cortina: o aviso de sempre. */
  semCortina: () => void;
  /** Quem chama já perguntou (a gravação recusada por causa da loja): não pergunta de novo. */
  semPerguntar?: boolean;
}) {
  if (trocando.obter()) return;
  trocando.definir(true);
  let pedaco: Promise<typeof import("./cortina") | null>;
  let descartar = false;
  try {
    // TROCA-LOJA-63: há algo digitado numa tela de loja: pergunta antes de trocar. No toque, o menu ou a folha de onde veio a troca
    // termina de sair antes (a janela da pergunta só responde depois de sair)
    if (!semPerguntar) {
      await historicoAssentado();
      const escolha = await perguntarTroca(alvo, nome, id);
      if (escolha === "ficar") return;
      descartar = escolha === "descartar";
    }
    pedaco = carregarCortina().catch(() => null); // melhor-esforço: sem o pedaço, quem chamou mostra o aviso de sempre
    if (!(await aplicar())) return;
  } finally {
    trocando.definir(false);
  }
  // daqui em diante o servidor já está na nova: a recarga não espera a cortina
  const esta = ++ultima;
  document.documentElement.dataset.carregando = alvo;
  espera.definir({ alvo, demorou: false });
  desde = inicio = Date.now();
  if (descartar) await descartarTela(qc);
  void recarregar().catch(() => undefined); // melhor-esforço: o que falhar aparece na própria tela
  const pronto = esperar(qc, esta, retorno);
  const cortina = await Promise.race([pedaco, pausa(ESPERA_DA_CORTINA).then(() => null)]);
  if (esta !== ultima) return;
  if (cortina) cortina.abrirCortina({ alvo, nome, pronto, retorno });
  else semCortina();
}
