import type { Modulo } from "./modules";

// A11Y-09 (WCAG 2.4.2): cada tela diz o nome dela na aba, no histórico e ao leitor de tela, e a troca de rota leva o foco ao conteúdo.
export const TITULO_BASE = "Nitrous ERP";
export const ID_CONTEUDO = "conteudo";

/** «<tela> · Nitrous ERP»; sem nome da tela, só o nome do produto. */
export const tituloDaTela = (nome: string | null | undefined) => {
  const limpo = (nome ?? "").replace(/\s+/g, " ").trim();
  return limpo ? `${limpo} · ${TITULO_BASE}` : TITULO_BASE;
};

/** O que o leitor de tela lê de um nó: só o que precisamos do DOM, para a regra ficar pura (e testável no node). */
type NoTexto = { nodeType: number; textContent: string | null; childNodes?: ArrayLike<NoTexto> };

/**
 * Texto do `<h1>` para o título da aba e o aviso de tela. `textContent` cola os elementos filhos sem espaço («Venda nº 1» + selo
 * «Concretizada» vira «Venda nº 1Concretizada»), mas o React emite um nó de texto por expressão do JSX (`{saudacao()}, {nome}` são
 * três nós): nós de texto vizinhos se concatenam como estão, e o espaço só entra nas fronteiras de elemento. Depois colapsa os espaços.
 */
export const textoDoTitulo = (no: NoTexto | null | undefined): string => {
  const ler = (n: NoTexto): string => {
    let s = "";
    for (const f of Array.from(n.childNodes ?? [])) s += f.nodeType === 3 ? (f.textContent ?? "") : ` ${ler(f)} `;
    return s;
  };
  return (no ? ler(no) : "").replace(/\s+/g, " ").trim();
};

/** Nome do módulo ou da tela do menu que casa melhor com o caminho (o mais longo vence); `null` se nenhum casa. */
export function rotuloDoCaminho(pathname: string, lista: readonly Pick<Modulo, "label" | "to" | "grupos">[]): string | null {
  const casa = (to: string) => to === "/" ? pathname === "/" : pathname === to || pathname.startsWith(`${to}/`);
  let melhor: { to: string; label: string } | null = null;
  const tenta = (to: string | undefined, label: string) => { if (to && casa(to) && (!melhor || to.length > melhor.to.length)) melhor = { to, label }; };
  for (const m of lista) {
    tenta(m.to, m.label);
    // o nome completo («Contas a pagar»); a entrada de uma aba («Metas») não dá nome ao caminho inteiro
    for (const g of m.grupos ?? []) for (const s of g.itens) if (!s.search) tenta(s.to, s.nome ?? s.label);
  }
  return (melhor as { label: string } | null)?.label ?? null;
}

/** Só troca o título (se o título deixou de ser o nosso, outra tela o assumiu e `nosso` não vale mais: não pisamos nele) se ele ainda é o do shell (o de fábrica ou o último que este gancho pôs): as telas que definem o próprio título vencem. */
export const podeTrocarTitulo = (atual: string, nosso: string | null) => atual === TITULO_BASE || atual === nosso;

/** Quem tem o foco quando o conteúdo ia recebê-lo: `corpo` (nada), `main`, `dentro` (campo ou botão da própria tela), `gatilho` (botão que abre camada) ou `fora` (link do dock, menu etc.). */
export type FocoAtual = "corpo" | "main" | "dentro" | "gatilho" | "fora";

/** Classifica o elemento focado (puro: recebe só o que precisa do DOM). */
export const classificarFoco = (a: { ativo: boolean; ehCorpo: boolean; ehMain: boolean; dentroDoMain: boolean; gatilho: boolean }): FocoAtual =>
  !a.ativo || a.ehCorpo ? "corpo" : a.ehMain ? "main" : a.gatilho ? "gatilho" : a.dentroDoMain ? "dentro" : "fora";

/**
 * O foco vai ao conteúdo em troca de caminho que não é a primeira carga, nem «voltar», nem com diálogo/gaveta aberto,
 * e só se ninguém o tomou: campo com autoFocus da tela (`dentro`) e botão que abriu uma camada e o recebeu de volta (`gatilho`, `useLayer`) ficam como estão.
 * `viuGatilho`: o gatilho teve o foco em algum quadro da espera (a gaveta o devolve quadro a quadro).
 */
export const deveMoverFoco = (o: { primeira: boolean; voltou: boolean; camadaAberta: boolean; caminhoMudou: boolean; foco: FocoAtual; viuGatilho?: boolean }) =>
  o.caminhoMudou && !o.primeira && !o.voltou && !o.camadaAberta && !o.viuGatilho && (o.foco === "corpo" || o.foco === "main" || o.foco === "fora");
