// TROCA-LOJA-62: a porta única para trocar de loja ou de empresa (topo, gaveta, seletor de empresas e Modo vendedor).
// Pede ao servidor, só então abre a cortina laranja (cortina.ts, pedaço à parte) e recarrega os dados atrás dela.
import type { QueryClient } from "@tanstack/react-query";
import { criarArmazem } from "../lib/store-externo";

/** Há uma troca esperando o servidor: o seletor mostra ocupado e o segundo clique não faz nada. */
export const trocando = criarArmazem(false);

const carregarCortina = () => import("./cortina");
/** Quem pode trocar baixa a cortina antes do primeiro clique. */
export const aquecerCortina = () => void carregarCortina().catch(() => undefined); // melhor-esforço: sem o pedaço, a troca ainda o pede

/** Loja nova: o que está em memória é da anterior. O que ninguém olha sai; o que está na tela é buscado de novo. */
export async function recarregarLoja(qc: QueryClient) {
  qc.removeQueries({ predicate: (q) => q.getObserversCount() === 0 });
  // a primeira busca ainda em voo saiu com a loja anterior e o invalidate a reaproveitaria: cancela antes
  await qc.cancelQueries({ predicate: (q) => q.getObserversCount() > 0 && q.state.data === undefined });
  await qc.invalidateQueries();
}

export async function trocarComCortina({ alvo, nome, qc, aplicar, recarregar, retorno, semCortina }: {
  alvo: "loja" | "empresa";
  nome: string;
  qc: QueryClient;
  /** Pede a troca ao servidor. `false` = não aconteceu (sem cortina); o erro sobe para quem chamou. */
  aplicar: () => Promise<boolean>;
  recarregar: () => Promise<unknown>;
  /** Para onde o foco volta, se a troca o deixou perdido. */
  retorno?: () => HTMLElement | null;
  /** Sem o pedaço da cortina (a rede caiu no meio): o aviso de sempre. */
  semCortina: () => void;
}) {
  if (trocando.obter()) return;
  trocando.definir(true);
  let cortina: typeof import("./cortina") | null;
  try {
    const pedaco = carregarCortina().catch(() => null); // melhor-esforço: sem o pedaço, quem chamou mostra o aviso de sempre
    if (!(await aplicar())) return;
    cortina = await pedaco;
  } finally {
    trocando.definir(false);
  }
  let pronto = false;
  const dados = recarregar().finally(() => { pronto = true; });
  // Se a cortina abre antes de os dados chegarem, o que ainda é da loja anterior vira «carregando»: número velho não aparece.
  const aoAbrir = () => {
    if (pronto) return;
    // a lista sai antes: o resetQueries reaplica o filtro depois de zerar, e zerada a consulta não seria buscada de novo
    const velhas = new Set(qc.getQueryCache().findAll({ predicate: (q) => q.state.fetchStatus !== "idle" && q.state.data !== undefined && q.queryKey[0] !== "me" }));
    if (velhas.size) void qc.resetQueries({ predicate: (q) => velhas.has(q) });
  };
  if (cortina) cortina.abrirCortina({ alvo, nome, pronto: dados, aoAbrir, retorno });
  else semCortina();
  await dados;
}
