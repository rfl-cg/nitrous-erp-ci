// MENU-62: as regras puras do menu (testáveis no node, apps/web/tests/menu.test.mjs). O dock, a gaveta do toque e o Ctrl K
// usam as mesmas: o módulo aceso, a busca por nome antigo e o número de colunas do submenu não são decididos em dois lugares.
import type { Grupo, Modulo, Sub } from "./modules";

export type Atual = { modulo: string; item?: Sub };

const casa = (to: string, pathname: string) => (to === "/" ? pathname === "/" : pathname === to || pathname.startsWith(`${to}/`));

/**
 * Exatamente um módulo (e no máximo uma entrada) para o endereço: vence o caminho mais longo, que separa «/vendas» de
 * «/vendas/vale-compras» e «/relatorios» de «/relatorios/logs»; no mesmo caminho, a entrada cujo parâmetro casa (aba «Metas»).
 */
export function itemAtivo(lista: readonly Pick<Modulo, "id" | "to" | "rotas" | "grupos">[], pathname: string, search: Record<string, unknown> = {}): Atual | null {
  let melhor: Atual | null = null;
  let nota = -1;
  const tenta = (to: string, atual: Atual, filtro?: Record<string, string>) => {
    if (!casa(to, pathname) || (filtro && !Object.entries(filtro).every(([k, v]) => search[k] === v))) return;
    const n = to.length * 2 + (filtro ? 1 : 0);
    if (n > nota) [melhor, nota] = [atual, n];
  };
  for (const m of lista) {
    if (m.to) tenta(m.to, { modulo: m.id });
    for (const r of m.rotas ?? []) tenta(r, { modulo: m.id });
    for (const g of m.grupos ?? []) for (const s of g.itens) tenta(s.to, { modulo: m.id, item: s }, s.search);
  }
  return melhor;
}

/** Sem acento e em minúsculas, para «opcoes auxiliares» achar «Opções auxiliares». */
export const semAcento = (s: string) => s.normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase();

export type Achado = { modulo: Modulo; grupo?: string; item: Sub };

/**
 * Busca do Ctrl K no menu: todas as palavras precisam aparecer no nome, no sinônimo, no módulo ou no grupo. Primeiro os nomes
 * que começam pelo digitado, depois os que o contêm e por fim os achados só por sinônimo ou lugar. Recebe a lista já filtrada
 * por permissão.
 */
export function buscarNoMenu(lista: readonly Modulo[], q: string, max = 12): Achado[] {
  const frase = semAcento(q.trim().replace(/\s+/g, " "));
  if (!frase) return [];
  const palavras = frase.split(" ");
  const achados: { a: Achado; ordem: number }[] = [];
  for (const m of lista)
    for (const g of m.grupos ?? [])
      for (const s of g.itens) {
        const nomes = semAcento(`${s.nome ?? ""} | ${s.label}`);
        const tudo = `${nomes} ${semAcento(`${s.busca ?? ""} ${m.label} ${m.busca ?? ""} ${g.titulo ?? ""}`)}`;
        if (!palavras.every((p) => tudo.includes(p))) continue;
        const nome = semAcento(s.nome ?? s.label);
        const ordem = nome.startsWith(frase) || semAcento(s.label).startsWith(frase) ? 0 : palavras.every((p) => nomes.includes(p)) ? 1 : 2;
        achados.push({ a: { modulo: m, grupo: g.titulo, item: s }, ordem });
      }
  return achados.sort((x, y) => x.ordem - y.ordem).slice(0, max).map((x) => x.a);
}

/** Colunas do submenu: 1 nos módulos pequenos, até 3 nos grandes (o título de grupo ocupa pouco menos que uma linha). */
export function colunasDoMenu(grupos: readonly Grupo[]): 1 | 2 | 3 {
  const peso = grupos.reduce((n, g) => n + g.itens.length + (g.titulo ? 0.7 : 0), 0);
  return peso <= 9.5 ? 1 : peso <= 15 ? 2 : 3;
}
