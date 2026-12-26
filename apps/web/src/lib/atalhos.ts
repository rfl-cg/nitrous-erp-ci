import { useEffect, useRef, type RefObject } from "react";

// DUP-120: os atalhos de teclado das telas (Ctrl/⌘ S salva; «/» busca e «N» novo nas listas) saem daqui,
// com uma só regra para «estou digitando» e «há uma janela aberta». As funções puras são testadas em node.

/** Onde a tecla é do texto do usuário: campo, área de texto, seleção ou conteúdo editável. */
export const SELETOR_TEXTO = 'input,textarea,select,[contenteditable]:not([contenteditable="false"])';
/** Modal que não está saindo (classe de `ui/Sheet.tsx`). */
export const SELETOR_MODAL = ".modal-overlay:not(.saindo)";
/** Camada que fica com as teclas: a paleta do Ctrl K aberta ou um modal que não está saindo (classes de `ui/Sheet.tsx` e da paleta). */
export const SELETOR_CAMADA = `.cmdk-overlay.open, ${SELETOR_MODAL}`;
/** Extras de `camadaAberta` (DUP-126): o menu suspenso aberto e a gaveta aberta também seguram a tecla em quem os passa. */
export const CAMADA_POP = ".pop.open";
export const CAMADA_GAVETA = ".drawer.open";

type Alvo = { closest?: (seletor: string) => unknown } | null;
type Tecla = { key: string; ctrlKey: boolean; metaKey: boolean; target: EventTarget | Alvo };

/** A tecla foi digitada num campo de texto (o atalho de letra não vale ali). */
export const alvoDeTexto = (e: { target: EventTarget | Alvo }) => !!(e.target as Alvo)?.closest?.(SELETOR_TEXTO);

/** Há paleta ou modal aberto por cima da tela (o atalho da tela não vale). `extras` soma outras camadas ao conjunto (`CAMADA_POP`, `CAMADA_GAVETA`); sem ele, o conjunto é o de sempre. */
export const camadaAberta = (doc: { querySelector: (seletor: string) => unknown } = document, ...extras: string[]) =>
  !!doc.querySelector([SELETOR_CAMADA, ...extras].join(", "));

/** Ctrl/⌘ S → "salvar"; Ctrl/⌘ Enter → "enter" (só se a tela pedir); o resto → null. Não olha camada aberta (como antes). */
export function teclaSalvar(e: Omit<Tecla, "target">, comEnter: boolean): "salvar" | "enter" | null {
  if (!(e.ctrlKey || e.metaKey)) return null;
  if (e.key.toLowerCase() === "s") return "salvar";
  if (comEnter && e.key === "Enter") return "enter";
  return null;
}

/** «/» → "busca"; «N» sem Ctrl/⌘ → "novo"; nada quando se digita num campo ou há camada aberta, ou a tela não tem a ação. */
export function teclaLista(e: Tecla, tem: { busca: boolean; novo: boolean }, doc?: { querySelector: (seletor: string) => unknown }): "busca" | "novo" | null {
  if (alvoDeTexto(e) || camadaAberta(doc)) return null;
  if (e.key === "/" && tem.busca) return "busca";
  if (e.key.toLowerCase() === "n" && !e.ctrlKey && !e.metaKey && tem.novo) return "novo";
  return null;
}

/** A troca de loja ou de empresa está esperando os dados e o conteúdo da tela está escondido (shell/troca.ts). */
export const conteudoEscondido = () => !!document.documentElement.dataset.carregando;

/** Ouvinte de `keydown` no documento registrado uma vez; a função mais nova fica num `useRef`. */
function useTeclaDocumento(fn: (e: KeyboardEvent) => void) {
  const atual = useRef(fn);
  atual.current = fn;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // TROCA-LOJA-62: com o conteúdo escondido, nenhum atalho da tela vale (e o Ctrl+S não abre o «salvar página»)
      if (!conteudoEscondido()) return atual.current(e);
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") e.preventDefault();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);
}

/** Ctrl/⌘ S chama `salvar` (sem o diálogo de salvar do navegador); com `aoEnter`, Ctrl/⌘ Enter chama ele. */
export function useAtalhoSalvar(salvar: () => unknown, opcoes?: { aoEnter?: () => unknown }) {
  useTeclaDocumento((e) => {
    const acao = teclaSalvar(e, !!opcoes?.aoEnter);
    if (!acao) return;
    e.preventDefault();
    if (acao === "salvar") salvar();
    else opcoes?.aoEnter?.();
  });
}

/** Atalhos de lista: «/» foca a `busca` e «N» chama `novo` (passe `undefined` sem permissão de criar). */
export function useAtalhosLista({ busca, novo }: { busca?: RefObject<HTMLElement | null>; novo?: () => void }) {
  useTeclaDocumento((e) => {
    const acao = teclaLista(e, { busca: !!busca, novo: !!novo });
    if (acao === "busca") (e.preventDefault(), busca?.current?.focus());
    else if (acao === "novo") novo?.();
  });
}
