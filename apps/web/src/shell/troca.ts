// TROCA-LOJA-62: a porta única para trocar de loja ou de empresa (topo, gaveta, seletor de empresas e Modo vendedor).
// Pede ao servidor, recarrega os dados e abre a cortina laranja (cortina.ts, pedaço à parte) por cima.
import type { QueryClient } from "@tanstack/react-query";
import { criarArmazem } from "../lib/store-externo";
import "./troca.css";

/** Há uma troca esperando o servidor: o seletor mostra ocupado e o segundo clique não faz nada. */
export const trocando = criarArmazem(false);

const carregarCortina = () => import("./cortina");
/** Quem pode trocar baixa a cortina antes do primeiro clique. */
export const aquecerCortina = () => void carregarCortina().catch(() => undefined); // melhor-esforço: sem o pedaço, a troca ainda o pede

/** A cortina é enfeite: se o pedaço não chegar neste tempo (rede pendurada, deploy no meio), a troca segue com o aviso de sempre. */
const ESPERA_DA_CORTINA = 1000;
const pausa = (ms: number) => new Promise<void>((ok) => setTimeout(ok, ms));
/** Número da troca: só a última abre a cortina e devolve o conteúdo. */
let ultima = 0;

/** Loja nova: o que está em memória é da anterior. O que ninguém olha sai; o que está na tela é buscado de novo. */
export async function recarregarLoja(qc: QueryClient) {
  qc.removeQueries({ predicate: (q) => q.getObserversCount() === 0 });
  // a primeira busca ainda em voo saiu com a loja anterior e o invalidate a reaproveitaria: cancela antes
  await qc.cancelQueries({ predicate: (q) => q.getObserversCount() > 0 && q.state.data === undefined });
  await qc.invalidateQueries();
}

/** Espera o que ainda não respondeu desde a troca, inclusive as consultas que nascem durante a recarga (a loja está na chave). */
async function assentar(qc: QueryClient, desde: number) {
  do await pausa(50);
  while (qc.isFetching({ predicate: (q) => q.state.dataUpdatedAt < desde && q.state.errorUpdatedAt < desde }) > 0);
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
  /** Sem o pedaço da cortina: o aviso de sempre. */
  semCortina: () => void;
}) {
  if (trocando.obter()) return;
  trocando.definir(true);
  const pedaco = carregarCortina().catch(() => null); // melhor-esforço: sem o pedaço, quem chamou mostra o aviso de sempre
  try {
    if (!(await aplicar())) return;
  } finally {
    trocando.definir(false);
  }
  // daqui em diante o servidor já está na nova: a recarga não espera a cortina
  const esta = ++ultima;
  document.documentElement.dataset.carregando = alvo;
  const desde = Date.now();
  const dados = recarregar().then(() => assentar(qc, desde)).finally(() => {
    if (esta === ultima) delete document.documentElement.dataset.carregando;
  });
  const cortina = await Promise.race([pedaco, pausa(ESPERA_DA_CORTINA).then(() => null)]);
  if (esta === ultima) {
    if (cortina) cortina.abrirCortina({ alvo, nome, pronto: dados, retorno });
    else semCortina();
  }
  await dados;
}
