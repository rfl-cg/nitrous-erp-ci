// Coreografia de entrada do Painel (RV-05, prévia `design/refinamento-v2-preview.html`).
// Só na primeira carga da sessão (o Painel é a página inicial e volta muitas vezes ao dia): os cartões entram em
// cascata, os números contam do zero e as barras crescem. Depois disso, trocar de período só troca o dado, com uma
// transparência curta e sem recontar. Só `transform` e `opacity`; com «reduzir movimento», nada conta nem desliza.
import { reduzMovimento } from "../lib/midia";
import { useLayoutEffect, type RefObject } from "react";

type Fase = "nova" | "aberta" | "fechando" | "fechada";
let fase: Fase = "nova";
let t0 = 0; // quando os cartões começaram a entrar
let ate = 0; // fim da janela em que o conteúdo que chega ainda entra «de primeira»
const JANELA = 900; // ms depois do primeiro dado: os gráficos medem a largura e desenham um quadro depois

const EASE = "cubic-bezier(.23,1,.32,1)"; // --ease (forte, para o que entra)

/** Atrasos que encurtam (choreograph): 0, 40, 70, 96… até 300 ms. */
export const atraso = (i: number) => Math.min(300, Math.round(40 * Math.pow(i, 0.8)));

/** A entrada de primeira carga ainda vale para o conteúdo que acaba de chegar? */
export function entrando(): boolean {
  if (fase === "fechada") return false;
  if (fase === "fechando") return performance.now() < ate;
  return true;
}

/** Atraso de um elemento dentro do cartão `i`, descontado o tempo que já passou desde o início da cascata. */
function atrasoDe(el: Element): number {
  const w = el.closest<HTMLElement>(".pn-w[data-uid]");
  const i = w?.parentElement ? Array.prototype.indexOf.call(w.parentElement.querySelectorAll(".pn-w[data-uid]"), w) : 0;
  const inicio = t0 || performance.now();
  return Math.max(0, inicio + atraso(Math.max(0, i)) - performance.now()) + 80;
}

/** Cascata dos cartões, uma vez por sessão. Chamado quando a grade aparece (os cartões ainda podem estar carregando). */
export function entrarCartoes(grade: HTMLElement) {
  if (fase !== "nova") return;
  fase = "aberta";
  t0 = performance.now();
  if (reduzMovimento()) return; // reduzir é suavizar: os cartões só aparecem, como a página
  grade.querySelectorAll<HTMLElement>(".pn-w[data-uid]").forEach((c, i) => {
    c.animate([{ opacity: 0, transform: "translateY(8px)" }, { opacity: 1, transform: "none" }], { duration: 260, easing: EASE, delay: atraso(Math.min(i, 12)), fill: "backwards" });
  });
}

/** O primeiro dado chegou: fecha a janela de entrada logo depois (os gráficos ainda desenham dentro dela). */
export function primeiroDado() {
  if (fase !== "aberta") return;
  fase = "fechando";
  ate = performance.now() + JANELA;
}

/** A tela saiu antes do primeiro dado: a próxima visita não refaz a entrada. */
export function sair() {
  if (fase === "aberta") { fase = "fechando"; ate = 0; }
}

const cresceu = new WeakSet<Element>();

/** Barras crescem de baixo (`data-cresce="y"`) ou da esquerda (`data-cresce="x"`) na primeira carga, cada uma uma vez. */
export function useCrescer(ref: RefObject<Element | null>, pronto: boolean) {
  useLayoutEffect(() => {
    const raiz = ref.current;
    if (!pronto || !raiz || !entrando()) return;
    const els = raiz.querySelectorAll<SVGElement | HTMLElement>("[data-cresce]");
    if (!els.length) return;
    const base = atrasoDe(raiz), sem = reduzMovimento();
    els.forEach((el, j) => {
      if (cresceu.has(el)) return;
      cresceu.add(el);
      if (sem) return;
      const fim = getComputedStyle(el).transform;
      const de = el.dataset.cresce === "x" ? "scaleX(0)" : "scaleY(0)";
      el.animate([{ transform: de }, { transform: fim === "none" ? "none" : fim }], { duration: el.dataset.cresce === "x" ? 520 : 420, easing: EASE, delay: base + Math.min(j, 30) * 10, fill: "backwards" });
    });
  }, [ref, pronto]);
}

/**
 * Conta do zero até o valor final escrevendo no nó de texto; o React continua dono do elemento, e o texto final
 * (`texto(alvo)`) é o mesmo que ele gravou. Devolve o cancelamento: `restaurar` volta o texto final (desmontar);
 * sem ele, só para (o valor mudou e o React já gravou o novo texto).
 */
export function contar(el: HTMLElement, alvo: number, texto: (v: number) => string): (restaurar?: boolean) => void {
  const no = el.firstChild;
  if (!no || no.nodeType !== Node.TEXT_NODE || !isFinite(alvo) || alvo === 0) return () => {};
  const final = texto(alvo);
  const dur = 800, espera = atrasoDe(el);
  const ease = (t: number) => 1 - Math.pow(1 - t, 3);
  let raf = 0, inicio = 0;
  el.dataset.contando = "";
  no.nodeValue = texto(0);
  const passo = (agora: number) => {
    if (!inicio) inicio = agora + espera;
    const p = Math.max(0, Math.min(1, (agora - inicio) / dur));
    if (p >= 1) { no.nodeValue = final; delete el.dataset.contando; return; }
    no.nodeValue = texto(alvo * ease(p));
    raf = requestAnimationFrame(passo);
  };
  raf = requestAnimationFrame(passo);
  return (restaurar = false) => {
    cancelAnimationFrame(raf);
    if (restaurar && el.dataset.contando !== undefined) no.nodeValue = final;
    delete el.dataset.contando;
  };
}

/** Troca de dado depois da primeira carga (período, opção, atualizar): só uma transparência curta, sem recontar. */
export function trocar(el: HTMLElement) {
  if (reduzMovimento()) { el.animate([{ opacity: 0.5 }, { opacity: 1 }], { duration: 120, easing: "ease" }); return; }
  el.animate([{ opacity: 0.35, transform: "translateY(3px)" }, { opacity: 1, transform: "none" }], { duration: 180, easing: EASE });
}
