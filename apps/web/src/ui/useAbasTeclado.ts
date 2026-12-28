import { useId, type KeyboardEvent } from "react";

/**
 * Teclado das abas, no padrão do WAI-ARIA com ativação automática (A11Y-28): seta esquerda/direita (com volta) e
 * Home/End mudam a aba e levam o foco junto; só a aba selecionada entra na ordem do Tab. Não troca DOM nem classes.
 *
 * Uso: `const abas = useAbasTeclado(valores, selecionada)`; `<div role="tablist" {...abas.lista}>` e, em cada botão,
 * `<button role="tab" aria-selected={...} {...abas.aba(valor)}>`, na mesma ordem de `valores`. A tecla vira um clique
 * no botão, então vale o `onClick` que a tela já tem.
 *
 * Quando já existe um elemento com o conteúdo da aba, `useAbasTeclado(valores, selecionada, true)` e
 * `<div {...abas.painel}>` ligam os dois (`aria-controls` e `role="tabpanel"`).
 *
 * Aba que sai da tela (leva a outra, sem esta lista) entra em `soFoco`: a seta só leva o foco, e Enter ou Espaço abrem
 * (ativação manual). Sem isso, quem só passa por ela é jogado para fora e não alcança as abas seguintes.
 */

/** Índice para onde a tecla leva; `null` quando ela não é da lista. `verticais`: ↓ e ↑ valem como → e ← (grupo de opção). */
export function indiceDaAba(tecla: string, atual: number, total: number, verticais = false): number | null {
  if (atual < 0 || atual >= total) return null;
  if (tecla === "ArrowRight" || (verticais && tecla === "ArrowDown")) return (atual + 1) % total;
  if (tecla === "ArrowLeft" || (verticais && tecla === "ArrowUp")) return (atual - 1 + total) % total;
  if (tecla === "Home") return 0;
  if (tecla === "End") return total - 1;
  return null;
}

/** A aba que recebe o Tab: a selecionada; sem seleção válida, a primeira (a lista não pode sumir do teclado). */
export const abaDoTab = <T>(valores: readonly T[], selecionada: T | null | undefined): T | undefined =>
  valores.includes(selecionada as T) ? (selecionada as T) : valores[0];

/**
 * O passo comum das abas e dos grupos de opção: acha o destino, não deixa a tecla rolar a página e leva o foco.
 * Devolve o índice do destino, ou `null` quando não há para onde ir.
 */
export function levarFoco(e: KeyboardEvent<HTMLElement>, itens: HTMLElement[], atual: number, verticais = false): number | null {
  // com modificador a tecla é do navegador (Alt+← volta a página)
  if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey || e.defaultPrevented) return null;
  const novo = indiceDaAba(e.key, atual, itens.length, verticais);
  if (novo === null) return null;
  e.preventDefault(); // não rola a página nem a fila de abas
  if (novo === atual) return null;
  itens[novo].focus();
  return novo;
}

// Aba que é uma rota: a tela nova monta outra lista e o botão focado some. O pedido fica guardado por instantes para o
// foco voltar à aba escolhida; só volta se ninguém o tomou (ele está no corpo da página ou no conteúdo principal).
let pendente: { lista: string; valor: unknown; ate: number } | null = null;
const PRAZO_FOCO = 4000;
// clique ou toque depois da tecla: a pessoa escolheu outro lugar, o foco não volta mais
const esquecer = () => { pendente = null; };

export function useAbasTeclado<T>(valores: readonly T[], selecionada: T | null | undefined, comPainel = false, soFoco?: readonly T[]) {
  const base = useId();
  const chave = valores.join("|");
  const parada = abaDoTab(valores, selecionada);
  const idDaAba = (v: T | undefined) => `${base}aba-${valores.indexOf(v as T)}`;
  const idDoPainel = `${base}painel`;

  const onKeyDown = (e: KeyboardEvent<HTMLElement>) => {
    const botoes = Array.from(e.currentTarget.querySelectorAll<HTMLElement>('[role="tab"]'));
    const novo = levarFoco(e, botoes, botoes.indexOf(e.target as HTMLElement));
    if (novo === null) return;
    pendente = null;
    if (soFoco?.includes(valores[novo])) return;
    pendente = { lista: chave, valor: valores[novo], ate: Date.now() + PRAZO_FOCO };
    globalThis.document?.addEventListener?.("pointerdown", esquecer, { capture: true, once: true });
    botoes[novo].click();
  };

  const devolverFoco = (el: HTMLElement | null, v: T) => {
    if (!el || !pendente || pendente.lista !== chave || pendente.valor !== v || v !== selecionada) return;
    if (Date.now() > pendente.ate) { pendente = null; return; }
    const ativo = document.activeElement;
    if (ativo && ativo !== document.body && ativo.tagName !== "MAIN" && ativo.isConnected) return;
    pendente = null;
    el.focus();
  };

  return {
    lista: { onKeyDown },
    aba: (v: T) => ({
      tabIndex: v === parada ? 0 : -1,
      ref: (el: HTMLElement | null) => devolverFoco(el, v),
      ...(comPainel && { id: idDaAba(v), "aria-controls": v === selecionada ? idDoPainel : undefined }),
    }),
    painel: { id: idDoPainel, role: "tabpanel" as const, "aria-labelledby": idDaAba(parada) },
  };
}

// ---------- Grupos de opção (A11Y-29) ----------
// `role="radiogroup"` feito de botões `role="radio"`, no padrão do WAI-ARIA: as quatro setas (com volta) e Home/End mudam
// a opção e levam o foco junto; só a marcada (sem ela, a primeira) entra na ordem do Tab; a desligada é pulada. Não troca
// DOM nem classes, e lê o estado do próprio DOM: a tela não passa a lista de valores.
//
// Uso: `<div role="radiogroup" {...radiosTeclado()}>`. A tecla vira um clique, então vale o `onClick` que a tela já tem.
// Quando o clique age (move, grava, fecha, troca de tela) ou apaga o que já foi preenchido, a seta só leva o foco e Enter
// ou Espaço escolhem: `radiosTeclado(true)` no grupo inteiro, ou `data-so-foco` na opção. A condição pode ser a do
// momento (`radiosTeclado(!!desconto)`): sem nada a perder, a seta escolhe.
// Os de `<input type="radio">` já funcionam pelo navegador e não usam isto.

const radiosDe = (grupo: Element) => Array.from(grupo.querySelectorAll<HTMLElement>('[role="radio"]'));
// a opção é o próprio botão; na lista de vozes é uma linha com o botão de escolher primeiro e o de ouvir depois
const controleDe = (radio: HTMLElement) => (radio.tagName === "BUTTON" ? radio : (radio.querySelector("button") ?? radio));
const ligado = (radio: HTMLElement) => !controleDe(radio).matches(":disabled") && radio.getAttribute("aria-disabled") !== "true";
const marcado = (radio: HTMLElement) => radio.getAttribute("aria-checked") === "true";

function pararTabNaMarcada(grupo: HTMLElement | null) {
  if (!grupo) return;
  const radios = radiosDe(grupo);
  const livres = radios.filter(ligado);
  const parada = livres.find(marcado) ?? livres[0];
  for (const r of radios) controleDe(r).tabIndex = r === parada ? 0 : -1;
}

export function radiosTeclado(soFoco = false) {
  return {
    // função nova a cada render: o React a chama de novo depois de atualizar `aria-checked` e `disabled`
    ref: (grupo: HTMLElement | null) => pararTabNaMarcada(grupo),
    onKeyDown: (e: KeyboardEvent<HTMLElement>) => {
      const livres = radiosDe(e.currentTarget).filter(ligado);
      // foco fora de uma opção (o campo de data, o botão «Outra forma»): a tecla não é do grupo
      const novo = levarFoco(e, livres.map(controleDe), livres.findIndex((r) => r.contains(e.target as Node)), true);
      if (novo === null) return;
      const destino = livres[novo];
      if (soFoco || destino.hasAttribute("data-so-foco") || marcado(destino)) return;
      controleDe(destino).click();
    },
  };
}

// ---------- Menus ancorados (A11Y-30) ----------
// O `Popover` é desenhado no fim do `body`: do botão, o Tab iria para o resto da página, não para o menu. Só quando o menu é
// aberto PELO TECLADO (com mouse e toque nada muda): o foco entra no primeiro item, setas e Home/End andam (com volta) e o
// Tab que passa de uma das pontas fecha o menu e devolve o foco ao botão. O Esc já é do `useLayer`.

let cliquePeloTeclado = false;
/** `click` sem ponteiro (`detail` 0) é Enter ou Espaço. O `.click()` do código (o «Ver» do aviso) não conta: vale o gesto que o provocou. */
export function anotarClique(e: { isTrusted: boolean; detail: number }) {
  if (e.isTrusted) cliquePeloTeclado = e.detail === 0;
}
export const cliqueFoiDoTeclado = () => cliquePeloTeclado;
globalThis.document?.addEventListener?.("click", anotarClique, true);

// Quem usa as setas para si (cursor do texto, valor da data ou do número, opção do rádio). O `select` fica com o menu: nele a
// seta trocaria o valor só de passar (a situação do pedido, com automações); ele abre com Espaço, Enter ou Alt+↓.
const SETAS_DO_CONTROLE = 'input:not([type="checkbox"]), textarea, [contenteditable]:not([contenteditable="false"])';
// data e hora têm partes (dia, mês, ano) e o Tab anda entre elas sem sair do campo
const EM_PARTES = 'input[type="date"], input[type="time"], input[type="datetime-local"], input[type="month"], input[type="week"]';
const ANTES = 2, DEPOIS = 4; // `compareDocumentPosition`

/**
 * Tecla num elemento do menu; `itens` são os que o Tab alcança, na ordem da tela. `true`: o Tab passou da ponta, feche.
 * Numa data na ponta o Tab fica com o navegador: daqui não se sabe em que parte ele está (o «Até» do período, com o
 * «Aplicar» ainda desligado, é o último item). O Esc fecha.
 */
export function teclaNoMenu(e: KeyboardEvent<HTMLElement>, itens: HTMLElement[]): boolean {
  const alvo = e.target as HTMLElement;
  if (e.key === "Tab") {
    if (e.altKey || e.ctrlKey || e.metaKey || !itens.length) return false;
    // pela posição, não pelo índice: o rádio focado pela seta pode estar fora da ordem do Tab. `defaultPrevented` não vale
    // aqui: dentro de um diálogo, a armadilha de foco dele já tratou este Tab.
    const lado = e.shiftKey ? ANTES : DEPOIS;
    if (alvo.matches(EM_PARTES) || itens.some((i) => i !== alvo && alvo.compareDocumentPosition(i) & lado)) return false;
    e.preventDefault();
    return true;
  }
  if (!alvo.matches(SETAS_DO_CONTROLE)) levarFoco(e, itens, itens.indexOf(alvo), true);
  return false;
}
