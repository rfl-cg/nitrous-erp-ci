/**
 * Toque: avisa quando uma barra de abas ou uma tabela rola para os lados.
 * Escreve `data-mais-esq` / `data-mais-dir` nos contêineres (o CSS desbota a borda correspondente, ver `mobile.css`)
 * e traz a aba ativa para o meio da barra. Só é ligado no celular e no tablet; o computador não usa.
 */

import { reduzMovimento } from "../lib/midia";

const ALVOS = ".tabs:not(.vertical), .table-wrap, .form-nav";
const BARRAS = ".tabs, .form-nav";
const TABELAS = "table.cartoes-cel, table.cartoes-tab";
const ATIVA = '[aria-selected="true"], a.on';

/** Tabelas `cartoes-cel` e `cartoes-tab`: a célula sem `data-label` herda o título da coluna (a linha que mescla colunas fica de fora). */
function rotular(tabela: HTMLTableElement) {
  if (tabela.dataset.rot) return;
  tabela.dataset.rot = "1";
  // `.sr-only` (ThAcoes, A11Y-16) nomeia a coluna para o leitor de tela e não vira rótulo do cartão.
  const titulos = Array.from(tabela.tHead?.rows[0]?.cells ?? [], (c) => Array.from(c.childNodes, (n) => (n instanceof Element && n.matches(".sr-only") ? "" : n.textContent ?? "")).join("").trim());
  if (!titulos.length) return;
  for (const linha of Array.from(tabela.tBodies).flatMap((b) => Array.from(b.rows))) {
    if (Array.from(linha.cells).some((c) => c.colSpan > 1)) continue;
    Array.from(linha.cells).forEach((c, i) => {
      if (titulos[i] && !c.hasAttribute("data-label")) c.setAttribute("data-label", titulos[i]);
    });
  }
}

function marcar(el: HTMLElement) {
  const max = el.scrollWidth - el.clientWidth;
  el.toggleAttribute("data-mais-dir", max > 2 && el.scrollLeft < max - 2);
  el.toggleAttribute("data-mais-esq", max > 2 && el.scrollLeft > 2);
}

export function instalarDicaRolagem(): () => void {
  const sinal = new AbortController();
  const ligados = new WeakSet<HTMLElement>();
  const ativas = new WeakMap<HTMLElement, Element>();
  const lista = new Set<HTMLElement>();
  const reduzido = reduzMovimento();

  const centralizar = (el: HTMLElement) => {
    if (!el.matches(".tabs, .form-nav")) return;
    const t = el.querySelector<HTMLElement>(ATIVA);
    if (!t || ativas.get(el) === t || el.scrollWidth <= el.clientWidth) return;
    ativas.set(el, t);
    const left = t.offsetLeft - (el.clientWidth - t.offsetWidth) / 2;
    el.scrollTo({ left: Math.max(0, left), behavior: reduzido ? "auto" : "smooth" });
  };
  const ro = new ResizeObserver((es) => es.forEach((e) => marcar(e.target as HTMLElement)));
  const ligar = (el: HTMLElement) => {
    if (!ligados.has(el)) {
      ligados.add(el);
      el.addEventListener("scroll", () => marcar(el), { passive: true, signal: sinal.signal });
      ro.observe(el);
    }
    lista.add(el);
    marcar(el);
    centralizar(el);
  };
  let quadro = 0;
  let quadroBarras = 0;
  // classe e aria-selected só importam nas barras de abas: só elas são observadas por esses atributos
  const barras = () => lista.forEach((el) => {
    if (el.isConnected && el.matches(BARRAS)) {
      marcar(el);
      centralizar(el);
    }
  });
  const abas = new MutationObserver(() => {
    cancelAnimationFrame(quadroBarras);
    quadroBarras = requestAnimationFrame(barras);
  });
  const varrer = () => {
    if (sinal.signal.aborted) return;
    cancelAnimationFrame(quadro);
    quadro = requestAnimationFrame(() => {
      document.querySelectorAll<HTMLElement>(ALVOS).forEach(ligar);
      document.querySelectorAll<HTMLTableElement>(TABELAS).forEach(rotular);
      lista.forEach((el) => {
        if (el.isConnected) {
          marcar(el);
          centralizar(el);
        } else {
          ro.unobserve(el);
          lista.delete(el);
        }
      });
      abas.disconnect();
      lista.forEach((el) => el.matches(BARRAS) && abas.observe(el, { subtree: true, attributes: true, attributeFilter: ["aria-selected", "class"] }));
    });
  };
  const mo = new MutationObserver((registros) => {
    // linha nova ou trocada: a tabela (e só ela) é rotulada de novo
    for (const r of registros) {
      const tabela = r.target instanceof Element ? r.target.closest("table") : null;
      tabela?.removeAttribute("data-rot");
    }
    varrer();
  });
  mo.observe(document.body, { childList: true, subtree: true });
  window.addEventListener("resize", varrer, { signal: sinal.signal });
  document.fonts?.ready.then(varrer);
  varrer();
  return () => {
    sinal.abort();
    cancelAnimationFrame(quadro);
    cancelAnimationFrame(quadroBarras);
    mo.disconnect();
    abas.disconnect();
    ro.disconnect();
    lista.forEach((el) => (el.removeAttribute("data-mais-dir"), el.removeAttribute("data-mais-esq")));
    lista.clear();
  };
}
