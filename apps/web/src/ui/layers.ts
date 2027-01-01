import { useId, useLayoutEffect, useRef, type RefObject } from 'react';

// Ordem de abertura compartilhada: um popover aberto num modal fica acima dele.
const layers: { id: symbol; element: HTMLElement; close: () => void; modal: boolean; trackBack: boolean; historyKey: string }[] = [];
const BASE = 80;
export const TOAST_LAYER = 10000;
/** Há diálogo, gaveta ou popover aberto (o Esc é dele, não do aviso). */
export const temCamadaAberta = () => layers.length > 0;
/** O que o Tab alcança dentro de um elemento, na ordem da tela. */
export const focusable = (el: HTMLElement) => Array.from(el.querySelectorAll<HTMLElement>('button, a[href], input, select, textarea, [tabindex]')).filter(e => e.tabIndex >= 0 && !e.matches(':disabled') && e.getClientRects().length > 0);
let overflow = '';
let locked = false;
let ignoreBack = 0;
const assentou: (() => void)[] = []; // quem espera o back pendente de uma folha (historicoAssentado)
let lastIndex = history.state?.__TSR_index ?? 0;
// Apenas folhas abandonadas por navegação têm uma rota adiante.
const navigatedLayers = new Set<string>();
// Folhas que acabaram de fechar e cuja decisão («houve navegação?», `historyKey` → índice da rota de origem) espera a tarefa seguinte.
// Com a máquina carregada o `popstate` de um Voltar pode chegar antes dessa tarefa: ele decide a parte da navegação sozinho (`marcarNavegadas`).
const fechando = new Map<string, number>();
const decididas = new Set<string>(); // as que o `popstate` já viu navegar: a tarefa que sobrou delas não faz mais nada
function marcarNavegadas() {
  const atual = currentIndex();
  if (typeof atual !== 'number') return; // o roteador não sabe a rota atual (a página mexeu no histórico sozinha): fica para a tarefa de fechar
  for (const [key, layerIndex] of fechando) {
    if (atual > layerIndex) { navigatedLayers.add(key); decididas.add(key); fechando.delete(key); }
  }
}
// O roteador atualiza location antes de descarregar pushState no navegador.
let currentIndex = () => history.state?.__TSR_index;
export function observeLayerHistory(routerHistory: { readonly location: { state: { __TSR_index?: number } } }) {
  currentIndex = () => routerHistory.location.state.__TSR_index;
}
// Índice da última entrada real a que um `popstate` chegou e que o roteador ainda não gravou. O roteador só grava a rota de um Voltar
// depois de esperar os bloqueios (useBlocker, ROB-21): até lá `currentIndex()` é o da rota anterior, e um Avançar logo depois do
// Voltar era lido como «voltar» (índice menor que o do roteador) e desfeito. Enquanto o roteador não alcança esse índice, vale ele.
let aguardandoRoteador: number | null = null;
let aguardandoDesde = 0;
const ESPERA_ROTEADOR_MS = 3000; // um bloqueio que nunca responde (ou cancela o Voltar) não pode prender a direção para sempre
function indiceAtual() {
  const roteador = currentIndex();
  if (aguardandoRoteador !== null && roteador !== aguardandoRoteador && performance.now() - aguardandoDesde < ESPERA_ROTEADOR_MS) return aguardandoRoteador;
  aguardandoRoteador = null;
  return roteador;
}
// Uma gravação no histórico (push/replace) só acontece depois de o roteador processar o que veio antes: não há mais atraso a considerar.
for (const metodo of ['pushState', 'replaceState'] as const) {
  const original = history[metodo].bind(history);
  history[metodo] = (...args: Parameters<History['pushState']>) => { aguardandoRoteador = null; return original(...args); };
}
const touchUI = () => document.documentElement.dataset.ui !== 'desktop';
window.addEventListener('popstate', (event) => {
  marcarNavegadas();
  const index = event.state?.__TSR_index ?? 0;
  // Folhas copiam o índice da rota de origem. Índice igual significa Avançar.
  // Só atualiza o índice ao chegar a uma entrada real, inclusive com folhas empilhadas.
  const direction = index < (indiceAtual() ?? lastIndex) ? 'back' : 'forward';
  const key = event.state?.nitrousLayer;
  if (!ignoreBack && key && !layers.some(l => l.historyKey === key)) {
    event.stopImmediatePropagation();
    // X/Esc e recarga podem deixar a folha no fim do histórico.
    // Nesse caso, Avançar retorna à entrada real em vez de parar na folha.
    history[direction === 'forward' && !navigatedLayers.has(key) ? 'back' : direction]();
    return;
  }
  lastIndex = index;
  if (ignoreBack || layers.at(-1)?.trackBack) event.stopImmediatePropagation();
  else { aguardandoRoteador = index; aguardandoDesde = performance.now(); } // o roteador vai ver este popstate
  if (ignoreBack) { ignoreBack--; if (!ignoreBack) assentou.splice(0).forEach((f) => f()); return; }
  layers.at(-1)?.close();
}, true);

/**
 * Resolve quando a folha que acabou de fechar já tirou a própria entrada do histórico (o `history.back()` dela é assíncrono).
 * Quem navega logo depois de fechar uma folha por fora do fluxo normal (ex.: bloqueio de rota que pergunta numa folha, ROB-21)
 * espera isto: senão o voltar da folha chega depois do push da rota e a barra de endereço volta para a tela anterior.
 */
export function historicoAssentado(): Promise<void> {
  return new Promise((resolve) => {
    // a limpeza da folha decide o back numa tarefa própria, registrada quando o React pinta o fechamento (depois de quem
    // confirmou já ter chamado aqui): só dois ciclos de tarefa depois o ignoreBack diz se há back pendente
    setTimeout(() => setTimeout(() => {
      if (!ignoreBack) return resolve();
      assentou.push(resolve);
      setTimeout(resolve, 1000); // popstate perdido não pode travar a navegação
    }, 0), 0);
  });
}

export function useLayer(open: boolean, ref: RefObject<HTMLElement | null>, close: () => void, modal = true, trackBack = false) {
  const callback = useRef(close);
  const historyKey = useId();
  const wasOpen = useRef(false);
  const indiceDaRota = useRef<number | null>(null); // índice da rota em que esta abertura empilhou a própria entrada
  const returnFocus = useRef<HTMLElement | null>(null);
  if (open && !wasOpen.current) returnFocus.current = document.activeElement as HTMLElement | null;
  wasOpen.current = open;
  callback.current = close;
  useLayoutEffect(() => {
    const element = ref.current;
    if (!open) indiceDaRota.current = null;
    if (!open || !element) return;
    const previous = returnFocus.current;
    const layerIndex = history.state?.__TSR_index ?? 0;
    // A tela de destino ainda carregava quando a pessoa voltou: o React só escondeu esta página (Suspense) e a mostra de novo com a folha
    // aberta. A navegação já passou pela entrada da folha; empilhar outra apagaria o Avançar. Fecha sem mexer no histórico.
    if (trackBack && indiceDaRota.current !== null && layerIndex <= indiceDaRota.current && navigatedLayers.has(historyKey) && history.state?.nitrousLayer !== historyKey) {
      callback.current();
      return;
    }
    lastIndex = history.state?.__TSR_index ?? lastIndex;
    if (trackBack && history.state?.nitrousLayer !== historyKey) {
      navigatedLayers.delete(historyKey);
      indiceDaRota.current = layerIndex;
      // as entradas de folha que ficam embaixo desta, na mesma rota: quem fecha várias de uma vez tira todas
      const abaixo: string[] = history.state?.nitrousLayer && history.state.nitrousRota === layerIndex ? [...(history.state.nitrousAbaixo ?? []), history.state.nitrousLayer] : [];
      history.pushState({ ...history.state, nitrousLayer: historyKey, nitrousRota: layerIndex, nitrousAbaixo: abaixo }, '');
    }
    const entry = { id: Symbol(), element, close: () => callback.current(), modal, trackBack, historyKey };
    layers.push(entry);
    // Só a pilha se reordena: sem modal por baixo, vale o z-index do CSS (Drawer 40, Popover 50, paleta 70, modal 80).
    const below = layers.slice(0, -1);
    const modalsBelow = below.filter(l => l.modal).length;
    if (modal) element.style.zIndex = String(BASE + modalsBelow * 2);
    else if (modalsBelow) element.style.zIndex = String(BASE + modalsBelow * 2 + 1);
    // No computador a página não trava (a barra de rolagem sumiria e o conteúdo pularia).
    if (modal && touchUI() && layers.filter(l => l.modal).length === 1) {
      overflow = document.body.style.overflow;
      document.body.style.overflow = 'hidden';
      locked = true;
    }
    const top = () => layers.at(-1) === entry;
    const scope = () => {
      const index = layers.findLastIndex(l => l.modal);
      return index < 0 ? [] : layers.slice(index).map(l => l.element);
    };
    const focus = () => (focusable(element)[0] ?? element.querySelector<HTMLElement>('[role=dialog]') ?? element).focus({ preventScroll: true });
    // Respeita autoFocus já aplicado pelo React (confirmações e formulários).
    // Folha de toque: foco no próprio diálogo (sem abrir o teclado nem o contorno na alça); computador: como na main, sem mover o foco.
    if (modal && touchUI() && !scope().some(el => el.contains(document.activeElement))) (element.querySelector<HTMLElement>('.sheet') ?? element).focus({ preventScroll: true });
    const key = (e: KeyboardEvent) => {
      if (!top()) return;
      // com uma lista suspensa aberta no campo, o primeiro Esc é dela (`ui/ListaSugestoes`)
      if (e.key === 'Escape' && !(e.target as HTMLElement).hasAttribute?.('data-lista-aberta')) { e.preventDefault(); e.stopImmediatePropagation(); entry.close(); }
      if (e.key === 'Tab' && scope().length) {
        const items = scope().flatMap(focusable);
        const first = items[0]; const last = items.at(-1);
        if (!first) { e.preventDefault(); element.focus(); }
        else if (e.shiftKey && (document.activeElement === first || !scope().some(el => el.contains(document.activeElement)))) { e.preventDefault(); last?.focus(); }
        else if (!e.shiftKey && (document.activeElement === last || !scope().some(el => el.contains(document.activeElement)))) { e.preventDefault(); first.focus(); }
      }
    };
    const onFocus = (e: FocusEvent) => { if (top() && scope().length && !scope().some(el => el.contains(e.target as Node))) focus(); };
    document.addEventListener('keydown', key, true);
    document.addEventListener('focusin', onFocus);
    return () => {
      const wasTop = top();
      layers.splice(layers.indexOf(entry), 1);
      document.removeEventListener('keydown', key, true);
      document.removeEventListener('focusin', onFocus);
      // O StrictMode remonta efeitos; a nova montagem reutiliza a mesma entrada.
      if (trackBack) fechando.set(historyKey, layerIndex);
      if (trackBack) setTimeout(() => {
        fechando.delete(historyKey);
        if (decididas.delete(historyKey)) return; // o `popstate` já viu a navegação (marcarNavegadas): não há back a desfazer
        // onClose pode desmontar antes de nav gravar a rota. Leia após ambos. Tarefa nova, e não microtarefa: com um bloqueio
        // de rota registrado (useBlocker, ROB-21) o roteador só grava a rota depois de esperar o bloqueio, e o back saía antes
        // do push, desfazendo a navegação (URL antiga com a tela nova).
        lastIndex = currentIndex() ?? Number.POSITIVE_INFINITY;
        if (lastIndex > layerIndex) navigatedLayers.add(historyKey);
        // o roteador pode ainda não ter gravado a rota (espera um bloqueio) quando o navegador já empilhou a entrada nova: o índice
        // do próprio histórico diz que houve navegação, e sem isso o Avançar para a entrada da folha seria lido como sobra de X/Esc
        const nativo = history.state?.__TSR_index;
        if (typeof nativo === 'number' && nativo > layerIndex) navigatedLayers.add(historyKey);
        if (lastIndex === layerIndex && history.state?.nitrousLayer === historyKey && !layers.some(l => l.historyKey === historyKey)) {
          // Várias folhas fechadas juntas (etapas de um assistente, folha sobre folha): a entrada de cada uma sai no mesmo passo.
          // Só a do topo era tirada, e o «voltar» seguinte se perdia nas que sobravam.
          const abaixo: string[] = history.state.nitrousAbaixo ?? [];
          let passos = 1;
          while (passos <= abaixo.length && !layers.some(l => l.historyKey === abaixo[abaixo.length - passos])) passos++;
          ignoreBack++; history.go(-passos);
        }
      }, 0);
      if (locked && !layers.some(l => l.modal)) { document.body.style.overflow = overflow; locked = false; }
      if (wasTop && previous?.isConnected) previous.focus({ preventScroll: true });
    };
  }, [open, modal, ref, trackBack, historyKey]);
}
