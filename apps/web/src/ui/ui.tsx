// Componentes base do design system (classes em styles.css).
import { reduzMovimento } from "../lib/midia";
import { CaretDown, CaretUp, CheckCircle, Warning, X } from "@phosphor-icons/react";
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ButtonHTMLAttributes,
  type HTMLAttributes,
  type MouseEvent,
  type AriaAttributes,
  type InputHTMLAttributes,
  type ReactNode,
  type SelectHTMLAttributes,
  type TextareaHTMLAttributes,
  type ThHTMLAttributes,
  type Ref,
} from "react";
import { createPortal } from "react-dom";
import { Sheet } from "./Sheet";
import { papelDoAviso } from "./aviso-papel";
import { useLayer, TOAST_LAYER, temCamadaAberta, focusable } from "./layers";
import { useAbasTeclado, cliqueFoiDoTeclado, teclaNoMenu } from "./useAbasTeclado";
import { alvoDeTexto, CAMADA_GAVETA, CAMADA_POP, camadaAberta } from "../lib/atalhos";
import { useModoUI } from "../shell/modo-ui";
import { colocarIndicador } from "../shell/indicador";
import { brl, inteiroDoTexto, separarMoeda, textoInteiro } from "../lib/format";
import { emCss, zoomAtual } from "../lib/tamanho-tela";
import { codigoDoErroLido, problemaDoErroLido } from "@nitrous/api-client";
import { CodigoDoErro } from "./CodigoDoErro";
export { Sheet } from "./Sheet";

// ---------- Toasts ----------
/** Ação opcional do aviso (ex.: «Desfazer»); o aviso fica um pouco mais na tela para dar tempo de tocar. */
export type ToastAcao = { rotulo: string; aoTocar: () => void; duracaoMs?: number };
/** `grupo`: um aviso novo do mesmo grupo substitui o que ainda está na tela (ex.: notificação do sino). */
export type ToastOpcoes = { grupo?: string };
type Toast = { id: number; msg: string; tipo: "ok" | "erro"; ms: number; acao?: ToastAcao; grupo?: string; codigo?: string };
type Fechar = (como: "tempo" | "gesto" | "acao") => void;
const ToastCtx = createContext<(msg: string, tipo?: "ok" | "erro", acao?: ToastAcao, opcoes?: ToastOpcoes) => void>(() => {});
export const useToast = () => useContext(ToastCtx);

const EASE = "cubic-bezier(.23,1,.32,1)";
const MOLA = "cubic-bezier(.34,1.2,.64,1)";

/** Anima os irmãos de `ref` do lugar antigo (`antes`) para o novo: só translateY (FLIP). */
function deslizarPilha(lista: Element, antes: Map<Element, number>, ignorar?: Element) {
  if (reduzMovimento()) return;
  for (const e of Array.from(lista.children)) {
    const d = antes.get(e);
    if (e === ignorar || d === undefined || (e as HTMLElement).dataset.saindo) continue;
    const dy = emCss(d - e.getBoundingClientRect().top); // A-01: o retângulo vem em px da tela
    if (Math.abs(dy) >= 0.5) e.animate([{ transform: `translateY(${dy}px)` }, { transform: "translateY(0)" }], { duration: 280, easing: EASE });
  }
}
const topos = (lista: Element) => new Map(Array.from(lista.children).map((e) => [e, e.getBoundingClientRect().top] as const));

/**
 * Um aviso. O pavio (linha de 2 px no rodapé) é o relógio: a animação dele manda no tempo, então pausar a linha pausa o aviso
 * (mouse em cima, foco, aba oculta, arrasto). Deslizar para baixo fecha; soltar antes do limite volta ao lugar.
 */
function ToastItem({ t, registrar, aoSair }: { t: Toast; registrar: (id: number, f: Fechar | null) => void; aoSair: (id: number) => void }) {
  const ref = useRef<HTMLDivElement>(null);
  // OBS-08b: «Copiar» recomeça o relógio; se a cópia falhar, o aviso fica até a pessoa fechar (há tempo de anotar o código)
  const relogio = useRef<(copiou: boolean) => void>(undefined);
  useEffect(() => {
    const d = ref.current;
    const pavio = d?.querySelector<HTMLElement>(".toast-pavio");
    if (!d || !pavio) return;
    const lista = d.parentElement!;
    const pausas = new Set<string>();
    let fechado = false;
    let y = 0;
    let g: { id: number; y0: number; s: { t: number; y: number }[] } | null = null;
    const anim = pavio.animate([{ transform: "scaleX(1)" }, { transform: "scaleX(0)" }], { duration: t.ms, easing: "linear", fill: "forwards" });
    const pausar = (k: string) => { pausas.add(k); d.classList.add("pausado"); if (anim.playState === "running") anim.pause(); };
    const retomar = (k: string) => {
      pausas.delete(k);
      if (fechado || pausas.size) return;
      d.classList.remove("pausado");
      if (anim.playState === "paused") anim.play();
    };
    const fechar: Fechar = (como) => {
      if (fechado) return;
      fechado = true;
      anim.onfinish = null;
      anim.pause();
      const antes = topos(lista);
      // sai do fluxo (sem mexer em transform) para a pilha fechar já
      // (posição de tela: a lista é `fixed` e, sem este aviso no fluxo, encolhe até 0 de largura e o leva para a direita)
      const w = d.offsetWidth, h = d.offsetHeight, r = lista.getBoundingClientRect(), l = emCss(r.left) + d.offsetLeft, tp = emCss(r.top) + d.offsetTop;
      d.dataset.saindo = "1";
      Object.assign(d.style, { transition: "none", position: "fixed", margin: "0", left: `${l}px`, top: `${tp}px`, width: `${w}px`, height: `${h}px`, pointerEvents: "none" });
      deslizarPilha(lista, antes, d);
      const op = getComputedStyle(d).opacity;
      const tempo = como === "tempo";
      const red = reduzMovimento();
      const quadros = red ? [{ opacity: op }, { opacity: 0 }] : [{ transform: `translateY(${y}px)`, opacity: op }, { transform: `translateY(${y + (tempo ? 14 : 90)}px)`, opacity: 0 }];
      const a = d.animate(quadros, { duration: red ? 140 : tempo ? 400 : 280, easing: tempo ? EASE : "cubic-bezier(.4,0,1,1)", fill: "forwards" });
      a.onfinish = () => aoSair(t.id);
    };
    relogio.current = (copiou) => {
      if (!copiou) return pausar("copia");
      anim.currentTime = 0;
      retomar("copia");
    };
    anim.onfinish = () => fechar("tempo");
    registrar(t.id, fechar);

    const dentro = (e: PointerEvent) => e.pointerType === "mouse";
    // só um movimento de verdade dentro do cartão pausa: o aviso que nasce sob o mouse parado não trava o relógio
    const moveuDentro = (e: PointerEvent) => { if (dentro(e) && !pausas.has("mouse")) pausar("mouse"); };
    const saiu = (e: PointerEvent) => dentro(e) && retomar("mouse");
    // OBS-08b: só o foco do teclado pausa; o do toque ficava no «Copiar» e prendia o aviso por cima do «Salvar» da folha
    const foco = (e: FocusEvent) => { if ((e.target as Element).matches(":focus-visible")) pausar("foco"); };
    const desfoco = (e: FocusEvent) => { if (!d.contains(e.relatedTarget as Node | null)) retomar("foco"); };
    const aba = () => (document.hidden ? pausar("aba") : retomar("aba"));
    if (document.hidden) pausar("aba");

    const desce = (e: PointerEvent) => {
      if (fechado || (e.pointerType === "mouse" && e.button !== 0) || (e.target as Element).closest("button")) return;
      g = { id: e.pointerId, y0: e.clientY, s: [{ t: e.timeStamp, y: e.clientY }] };
      d.setPointerCapture(e.pointerId);
      d.style.transition = "none";
      pausar("arrasto");
    };
    const move = (e: PointerEvent) => {
      if (!g || fechado || e.pointerId !== g.id) return;
      const dy = emCss(e.clientY - g.y0);
      y = dy >= 0 ? dy : -18 * (1 - Math.exp(dy / 60)); // para cima: resistência elástica
      d.style.transform = `translateY(${y}px)`;
      g.s.push({ t: e.timeStamp, y: e.clientY });
      while (g.s.length > 2 && e.timeStamp - g.s[0].t > 90) g.s.shift();
    };
    const solta = (cancelado: boolean) => (e: PointerEvent) => {
      if (!g || fechado || e.pointerId !== g.id) return;
      const a = g.s[0], b = g.s[g.s.length - 1];
      const v = b.t > a.t ? (b.y - a.y) / (b.t - a.t) : 0;
      g = null;
      if (!cancelado && y > 4 && (y >= 40 || v >= 0.5)) { retomar("arrasto"); fechar("gesto"); return; }
      const y0 = y;
      y = 0;
      const fim = () => { d.style.transform = ""; d.style.transition = ""; retomar("arrasto"); };
      if (Math.abs(y0) < 0.5) { fim(); return; }
      const red = reduzMovimento();
      d.animate([{ transform: `translateY(${y0}px)` }, { transform: "translateY(0)" }], { duration: red ? 120 : 450, easing: red ? "linear" : MOLA }).onfinish = fim;
      d.style.transform = "translateY(0)";
    };
    const sobe = solta(false), cancela = solta(true);
    d.addEventListener("pointermove", moveuDentro);
    d.addEventListener("pointerleave", saiu);
    d.addEventListener("focusin", foco);
    d.addEventListener("focusout", desfoco);
    d.addEventListener("pointerdown", desce);
    d.addEventListener("pointermove", move);
    d.addEventListener("pointerup", sobe);
    d.addEventListener("pointercancel", cancela);
    document.addEventListener("visibilitychange", aba);
    return () => {
      registrar(t.id, null);
      anim.cancel();
      d.removeEventListener("pointermove", moveuDentro);
      d.removeEventListener("pointerleave", saiu);
      d.removeEventListener("focusin", foco);
      d.removeEventListener("focusout", desfoco);
      d.removeEventListener("pointerdown", desce);
      d.removeEventListener("pointermove", move);
      d.removeEventListener("pointerup", sobe);
      d.removeEventListener("pointercancel", cancela);
      document.removeEventListener("visibilitychange", aba);
    };
  }, [t.id, t.ms, registrar, aoSair]);
  return (
    <div ref={ref} className={`toast ${t.tipo === "erro" ? "erro" : ""}`} role={papelDoAviso(t.tipo)}>
      {t.tipo === "erro" ? <Warning className="ic" style={{ color: "var(--danger)" }} /> : <CheckCircle className="ic" />}
      {t.codigo ? <div className="toast-corpo"><span>{t.msg}</span><CodigoDoErro codigo={t.codigo} aoCopiar={(ok) => relogio.current?.(ok)} /></div> : <span>{t.msg}</span>}
      {t.codigo && (
        <button type="button" className="icon-btn toast-fechar" aria-label="Fechar aviso" onClick={() => fechadores.get(t.id)?.("gesto")}>
          <X className="ic" />
        </button>
      )}
      {t.acao && (
        <button type="button" className="btn ghost toast-acao" onClick={() => { t.acao?.aoTocar(); fechadores.get(t.id)?.("acao"); }}>
          {t.acao.rotulo}
        </button>
      )}
      <i className="toast-pavio" aria-hidden="true" />
    </div>
  );
}
const fechadores = new Map<number, Fechar>();
const registrarFechador = (id: number, f: Fechar | null) => { if (f) fechadores.set(id, f); else fechadores.delete(id); };

/** Dica aquecida: depois que uma `[data-tip]` aparece, as próximas surgem na hora por um instante. */
function useDicaQuente() {
  useEffect(() => {
    const h = document.documentElement;
    let a = 0, b = 0;
    const dentro = (e: Event) => (e.target as Element | null)?.closest?.("[data-tip]");
    const sobre = (e: Event) => { if (dentro(e)) { clearTimeout(b); a = window.setTimeout(() => h.classList.add("dica-quente"), 350); } };
    const fora = (e: Event) => { if (dentro(e)) { clearTimeout(a); b = window.setTimeout(() => h.classList.remove("dica-quente"), 600); } };
    document.addEventListener("pointerover", sobre);
    document.addEventListener("pointerout", fora);
    return () => { document.removeEventListener("pointerover", sobre); document.removeEventListener("pointerout", fora); };
  }, []);
}

export function ToastProvider({ children }: { children: ReactNode }) {
  const [list, setList] = useState<Toast[]>([]);
  const touch = useModoUI() !== "desktop";
  const lista = useRef<HTMLDivElement>(null);
  const antes = useRef<Map<Element, number> | null>(null);
  const listaAtual = useRef<Toast[]>([]);
  const push = useCallback((msg: string, tipo: "ok" | "erro" = "ok", acao?: ToastAcao, opcoes?: ToastOpcoes) => {
    const id = Date.now() + Math.random();
    const codigo = tipo === "erro" ? codigoDoErroLido() : undefined; // OBS-08b
    // conta presa por dinheiro de link sem baixa: o aviso leva à lista de pendentes
    if (tipo === "erro" && !acao && problemaDoErroLido()) acao = { rotulo: "Ver pendências", duracaoMs: 12_000, aoTocar: () => window.location.assign("/financeiro/conciliacao/cartoes") };
    const ms = acao?.duracaoMs ?? (codigo ? 12_000 : tipo === "erro" || acao ? 5000 : 3000);
    if (lista.current) antes.current = topos(lista.current);
    if (opcoes?.grupo) for (const t of listaAtual.current) if (t.grupo === opcoes.grupo) fechadores.get(t.id)?.("gesto");
    setList((l) => [...l, { id, msg, tipo, acao, ms, grupo: opcoes?.grupo, codigo }]);
  }, []);
  listaAtual.current = list;
  const sair = useCallback((id: number) => setList((l) => l.filter((t) => t.id !== id)), []);
  // a pilha desliza para o novo lugar quando entra um aviso (FLIP, só translateY)
  useLayoutEffect(() => {
    if (lista.current && antes.current) deslizarPilha(lista.current, antes.current);
    antes.current = null;
  }, [list]);
  // Esc fecha o aviso mais novo, mas só quando nenhum diálogo, gaveta ou menu está aberto
  useEffect(() => {
    const k = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || temCamadaAberta()) return;
      if (alvoDeTexto(e)) return;
      if (camadaAberta(document, CAMADA_POP, CAMADA_GAVETA)) return;
      const t = listaAtual.current.findLast((x) => fechadores.has(x.id));
      if (t) fechadores.get(t.id)?.("gesto");
    };
    document.addEventListener("keydown", k);
    return () => document.removeEventListener("keydown", k);
  }, []);
  useDicaQuente();
  return (
    <ToastCtx.Provider value={push}>
      {children}
      <div ref={lista} className={`toasts${list.some((t) => t.codigo) ? " no-alto" : ""}`} style={touch || list.some((t) => t.acao || t.codigo) ? { zIndex: TOAST_LAYER } : undefined}>
        {list.map((t) => <ToastItem key={t.id} t={t} registrar={registrarFechador} aoSair={sair} />)}
      </div>
    </ToastCtx.Provider>
  );
}

// ---------- Popover ancorado ----------
// `faixa` (SELETOR-63): em vez de ancorado ao botão, desce de baixo do topo na largura toda, no computador e no toque (sem folha).
export function Popover({ trigger, children, align = "left", className = "", titulo = "Op\u00e7\u00f5es", faixa = false }: { trigger: (p: { open: boolean; toggle: () => void; ref: React.RefObject<HTMLButtonElement | null> }) => ReactNode; children: (close: () => void) => ReactNode; align?: "left" | "right"; className?: string; titulo?: string; faixa?: boolean }) {
  const [open, setOpen] = useState(false);
  const touch = useModoUI() !== "desktop";
  const folha = touch && !faixa;
  const ref = useRef<HTMLButtonElement | null>(null);
  const pop = useRef<HTMLDivElement | null>(null);
  const [pos, setPos] = useState<{ top: number; left?: number; right?: number; width?: number }>({ top: 0 });
  useLayoutEffect(() => {
    if (!open || !ref.current) return;
    const k = zoomAtual(); // A-01: o retângulo vem em px da tela; o estilo é em px do zoom
    if (faixa) {
      // a largura é a do topo, e não `right: 0`: numa página que estoura para o lado, o celular estica o que é `fixed` além da tela
      const medir = () => {
        const topo = (ref.current?.closest("header") ?? ref.current!).getBoundingClientRect();
        setPos({ top: topo.bottom / zoomAtual(), left: 0, width: topo.width / zoomAtual() });
      };
      medir();
      window.addEventListener("resize", medir);
      return () => window.removeEventListener("resize", medir);
    }
    const r = ref.current.getBoundingClientRect();
    setPos(align === "right" ? { top: (r.bottom + window.scrollY) / k + 6, right: (document.documentElement.clientWidth - r.right) / k } : { top: (r.bottom + window.scrollY) / k + 6, left: (r.left + window.scrollX) / k });
  }, [open, align, faixa]);
  // no toque, a faixa fecha pelo Voltar do aparelho, como a folha
  useLayer(open && !folha, pop, () => setOpen(false), false, faixa && touch);
  // fechando, o conteúdo da faixa fica até ela sumir; o menu comum esvazia na hora
  const [saindo, setSaindo] = useState(false);
  useEffect(() => {
    if (!faixa) return;
    if (open) return setSaindo(true);
    const t = setTimeout(() => setSaindo(false), 200);
    return () => clearTimeout(t);
  }, [open, faixa]);
  useEffect(() => {
    // na faixa de toque quem fecha é o fundo invisível: o primeiro toque fora não aciona o que está por baixo
    if (!open || touch) return;
    const onDown = (e: PointerEvent) => {
      if (!pop.current?.contains(e.target as Node) && !ref.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", onDown);
    return () => document.removeEventListener("pointerdown", onDown);
  }, [open, touch]);
  // faixa: usar outra coisa a fecha. No toque o topo fica por cima do fundo invisível (o clique nele conta); em qualquer aparelho, o
  // foco que sai dela (Tab), o Ctrl K e o Ctrl J também. No atalho o foco volta antes ao botão: é a ele que a busca o devolve ao fechar.
  useEffect(() => {
    if (!open || !faixa) return;
    const fora = (alvo: EventTarget | null) => !pop.current?.contains(alvo as Node) && !ref.current?.contains(alvo as Node);
    const sair = (e: Event) => { if (fora(e.target)) setOpen(false); };
    const atalho = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || !["k", "j"].includes(e.key.toLowerCase())) return;
      ref.current?.focus({ preventScroll: true });
      setOpen(false);
    };
    const topo = touch ? ref.current?.closest("header") : null;
    topo?.addEventListener("click", sair, true);
    document.addEventListener("focusin", sair);
    document.addEventListener("keydown", atalho, true);
    return () => {
      topo?.removeEventListener("click", sair, true);
      document.removeEventListener("focusin", sair);
      document.removeEventListener("keydown", atalho, true);
    };
  }, [open, faixa, touch]);
  // A11Y-30: só o menu aberto pelo teclado mexe no foco e nas teclas (ver `teclaNoMenu`)
  const peloTeclado = useRef(false);
  const toggle = () => {
    if (!open) {
      peloTeclado.current = cliqueFoiDoTeclado();
      // no `.click()` do código (o «Ver» do aviso, acionado pelo teclado) o foco está no aviso, que vai sumir
      if (peloTeclado.current && !folha) ref.current?.focus({ preventScroll: true });
    }
    setOpen((o) => !o);
  };
  useEffect(() => {
    const menu = pop.current;
    if (!open || folha || !peloTeclado.current || !menu) return;
    let obs: MutationObserver | undefined;
    const noBotao = () => document.activeElement === ref.current || document.activeElement === document.body;
    const entrar = () => {
      // só sai do botão: quem já foi a outro lugar (ou um `autoFocus` do conteúdo) fica onde está
      if (noBotao()) focusable(menu)[0]?.focus();
      if (!noBotao()) obs?.disconnect();
    };
    // no quadro seguinte o menu já está no lugar (focar antes rolaria a página à toa); o conteúdo pode chegar depois
    // (pedaço baixado na hora ou consulta), e aí o observador entra
    const quadro = requestAnimationFrame(() => {
      obs = new MutationObserver(entrar);
      obs.observe(menu, { childList: true, subtree: true, attributes: true, attributeFilter: ["disabled"] });
      entrar();
    });
    return () => {
      cancelAnimationFrame(quadro);
      obs?.disconnect();
    };
  }, [open, folha]);
  const fechar = () => {
    // pelo teclado, o foco volta ao botão antes de o item abrir um diálogo: é ao botão que o diálogo o devolve ao fechar
    if (peloTeclado.current && pop.current?.contains(document.activeElement)) ref.current?.focus({ preventScroll: true });
    setOpen(false);
  };
  return (
    <>
      {trigger({ open, toggle, ref })}
      {faixa && touch && open && createPortal(<div className="faixa-fora" data-sem-teclado="o Esc fecha a faixa" aria-hidden onClick={() => setOpen(false)} />, document.body)}
      {folha ? <Sheet open={open} onClose={() => setOpen(false)} title={titulo}>{open && children(() => setOpen(false))}</Sheet> : createPortal(
        <div ref={pop} className={`pop ${faixa ? `faixa${peloTeclado.current ? " teclado" : ""}` : ""} ${align === "right" ? "right" : ""} ${open ? "open" : ""} ${className}`} style={{ top: pos.top, left: pos.left ?? "auto", right: pos.right ?? "auto", width: pos.width }} inert={faixa && !open}
          // não é `menu`: o conteúdo tem caixas de marcar, datas e listas, sem `menuitem` (A11Y-30). Fechado, sem nome.
          {...(open && { role: "group", "aria-label": titulo })}
          onKeyDown={(e) => {
            // um menu aberto de dentro deste borbulha até aqui pelo React (portal): só valem as teclas dos elementos daqui
            if (!peloTeclado.current || !pop.current?.contains(e.target as Node)) return;
            if (teclaNoMenu(e, focusable(pop.current))) fechar();
          }}
        >
          {(open || (faixa && saindo)) && children(fechar)}
        </div>,
        document.body,
      )}
    </>
  );
}

// ---------- Drawer ----------
export function Drawer({ open, onClose, children, label }: { open: boolean; onClose: () => void; children: ReactNode; label: string }) {
  const touch = useModoUI() !== "desktop";
  const ref = useRef<HTMLElement>(null);
  useLayer(open && !touch, ref, onClose, false);
  if (touch) return <Sheet open={open} onClose={onClose} title={label} bare>{children}</Sheet>;
  return <aside ref={ref} className={`drawer ${open ? "open" : ""}`} aria-label={label} aria-hidden={!open} inert={!open}>{children}</aside>;
}

// ---------- Modal / confirmação ----------
export function Modal({ open, onClose, title, children, footer, wide }: { open: boolean; onClose: () => void; title: string; children: ReactNode; footer?: ReactNode; wide?: boolean }) {
  return <Sheet open={open} onClose={onClose} title={title} footer={footer} wide={wide}>{children}</Sheet>;
}

export function useConfirm() {
  const [state, setState] = useState<{ title: string; msg: ReactNode; acao: string; cancelar: string; perigo?: boolean; resolve: (v: boolean) => void } | null>(null);
  const confirm = (title: string, msg: ReactNode, acao = "Confirmar", perigo = false, cancelar = "Cancelar") => new Promise<boolean>((resolve) => setState({ title, msg, acao, cancelar, perigo, resolve }));
  const close = (v: boolean) => {
    state?.resolve(v);
    setState(null);
  };
  const node = (
    <Modal
      open={!!state}
      onClose={() => close(false)}
      title={state?.title ?? ""}
      footer={
        <>
          <button className="btn ghost" onClick={() => close(false)}>
            {state?.cancelar ?? "Cancelar"}
          </button>
          <button className={`btn ${state?.perigo ? "danger" : "primary"}`} onClick={() => close(true)} autoFocus>
            {state?.acao}
          </button>
        </>
      }
    >
      <p style={{ margin: 0, color: "var(--text-2)" }}>{state?.msg}</p>
    </Modal>
  );
  return { confirm, node };
}

// ---------- Campos ----------
// A11Y-19: o `Field` diz aos controles de dentro (`Input`, `Select`, `Textarea`, e quem usa `useAriaDoCampo`) se há erro e qual
// elemento o mostra, para o leitor de tela anunciar «inválido» e ler o erro como descrição (WCAG 3.3.1 e 4.1.2). Só há atributo com erro.
const CampoContexto = createContext<{ invalido: boolean; idMensagem: string } | null>(null);

/** `aria-invalid` e `aria-describedby` do campo: quem está dentro de um `Field` com erro ganha os dois; o que a tela já passa vence (o `describedby` soma). */
export function useAriaDoCampo(props: { "aria-invalid"?: AriaAttributes["aria-invalid"]; "aria-describedby"?: string }) {
  const campo = useContext(CampoContexto);
  const proprio = props["aria-describedby"];
  if (!campo?.invalido) return { "aria-invalid": props["aria-invalid"], "aria-describedby": proprio };
  return {
    "aria-invalid": props["aria-invalid"] ?? true,
    "aria-describedby": !proprio ? campo.idMensagem : proprio.split(/\s+/).includes(campo.idMensagem) ? proprio : `${proprio} ${campo.idMensagem}`,
  };
}

// UX-75: um `<label>` nomeia o PRIMEIRO controle de dentro e o aciona no clique do título. Se o primeiro for um botão que faz
// alguma coisa (a faixa «Tentar de novo», o «X» do escolhido), tocar no título o apertava: o clique fora de um controle não faz
// nada. O interruptor é o próprio campo: o título segue ligando e desligando.
function semApertarBotao(e: MouseEvent<HTMLLabelElement>) {
  const rotulo = e.currentTarget;
  const alvo = e.target as Element;
  if (!(rotulo.control instanceof HTMLButtonElement) || rotulo.control.getAttribute("role") === "switch") return;
  if (!rotulo.contains(alvo)) return; // fora do nó: folha em portal
  if (alvo.closest("button, a, input, select, textarea, label") === rotulo) e.preventDefault();
}
const CONTROLE_DE_TEXTO = 'input:not([type="checkbox"]):not([type="radio"]):not([type="file"]), select, textarea';
/**
 * No `Field` que não é `<label>`, o título segue fazendo o que o `<label>` fazia sem apertar botão: leva o foco à caixa de texto;
 * sem ela, abre a folha da busca (no toque); e, no `"div"` de uma caixa de marcar só, marca a caixa.
 */
function acionarPeloTitulo(e: MouseEvent<HTMLElement>) {
  const campo = e.currentTarget.parentElement!;
  const texto = campo.querySelector<HTMLElement>(CONTROLE_DE_TEXTO);
  if (texto) return texto.focus();
  const busca = campo.querySelector<HTMLElement>(".busca-abrir");
  if (busca) return busca.click();
  if (campo.dataset.como !== "div") return; // no grupo, marcar a primeira de várias caixas mudaria o dado sem querer
  const controles = campo.querySelectorAll<HTMLElement>("input, button");
  if (controles.length === 1 && controles[0]!.matches('[type="checkbox"]')) controles[0]!.click();
}

/**
 * Campo com título, erro e dica. O padrão é um `<label>`, para UM controle (input, select, textarea, `Switch`). Conteúdo composto (botões,
 * chips, várias caixas) usa `como`, para o clique no título não apertar nada (guarda: scripts/check-field-composto.mjs):
 * - `"div"`: o controle de dentro já tem nome próprio (`aria-label`), com botões ao lado, ou um grupo de botões com `role="group"`;
 * - `"grupo"`: o conjunto não tem nome (chip do escolhido, caixas de seleção): vira `role="group"` com o título como nome.
 */
export function Field({ label, error, errorId, hint, req, span, como, children, className = "", "data-etapa": etapa }: { "data-etapa"?: string; label: ReactNode; error?: string; errorId?: string; hint?: string; req?: boolean; span?: 2 | 4; como?: "div" | "grupo"; children: ReactNode; className?: string }) {
  const idGerado = useId();
  const idRotulo = useId();
  const idMensagem = errorId ?? idGerado; // o `errorId` que a tela passa vence
  const invalido = Boolean(error);
  const campo = useMemo(() => ({ invalido, idMensagem }), [invalido, idMensagem]);
  const classes = `f ${req ? "req" : ""} ${span === 2 ? "s2" : span === 4 ? "s4" : ""} ${error ? "has-error" : ""} ${className}`;
  const corpo = (
    <>
      <CampoContexto.Provider value={campo}>{children}</CampoContexto.Provider>
      {error ? <small className="err" id={idMensagem}>{error}</small> : hint ? <small className="hint" id={idMensagem}>{hint}</small> : null}
    </>
  );
  if (como)
    return (
      <div data-etapa={etapa} data-como={como} className={classes} role={como === "grupo" ? "group" : undefined} aria-labelledby={como === "grupo" ? idRotulo : undefined}>
        <span id={idRotulo} onClick={acionarPeloTitulo}>{label}</span>
        {corpo}
      </div>
    );
  return (
    <label data-etapa={etapa} className={classes} onClick={semApertarBotao}>
      <span>{label}</span>
      {corpo}
    </label>
  );
}

// UI-13: motivo de um botão desabilitado. O `title` só aparece com o mouse; no toque o texto fica visível (mobile.css) e o botão o referencia com `aria-describedby`.
export function Motivo({ id, children }: { id: string; children: ReactNode }) {
  return <small id={id} className="motivo" role="note">{children}</small>;
}

// Os campos de e-mail, telefone e CEP guardam dados de terceiros (cliente, destinatário, tomador): "off" evita que o navegador sugira os dados do próprio operador.
export type InputKind = "texto" | "moeda" | "decimal" | "inteiro" | "cpfcnpj" | "cep" | "telefone" | "email" | "data" | "senha";
const inputKinds: Record<InputKind, InputHTMLAttributes<HTMLInputElement>> = {
  texto: {}, moeda: { inputMode: "decimal" }, decimal: { inputMode: "decimal" },
  inteiro: { inputMode: "numeric" }, cpfcnpj: { inputMode: "text", autoCapitalize: "characters", autoComplete: "off" },
  cep: { inputMode: "numeric", autoComplete: "off" }, telefone: { type: "tel", inputMode: "tel", autoComplete: "off" },
  email: { type: "email", inputMode: "email", autoCapitalize: "none", autoComplete: "off" },
  data: { type: "date" }, senha: { type: "password", autoComplete: "current-password" },
};
export function Input({ kind, ...props }: InputHTMLAttributes<HTMLInputElement> & { kind?: InputKind; ref?: Ref<HTMLInputElement> }) {
  const touch = useModoUI() !== "desktop"; // no computador os campos mantêm os atributos de antes
  return <input {...(kind && touch ? { enterKeyHint: "next" as const, ...inputKinds[kind] } : {})} {...props} {...useAriaDoCampo(props)} value={props.value ?? ""} />;
}

/** `<textarea>` do design system: igual ao cru, mais o `aria-invalid`/`aria-describedby` do `Field` com erro (A11Y-19). */
export function Textarea(props: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return <textarea {...props} {...useAriaDoCampo(props)} />;
}

// UX-21: campo de número inteiro. Guarda o TEXTO enquanto a pessoa digita (apagar deixa vazio, e digitar «3» depois dá «3»,
// não «13»), aceita só dígitos (e «-» quando `min` < 0) e ajusta ao `min`/`max`. O pai recebe sempre o valor já ajustado
// (vazio vale `vazio`, ou null), então o que vai ao salvar já está no limite; ao sair do campo, o texto mostra o ajuste.
// Sem type="number": a roda do mouse não muda o valor. Com `min` < 0 o teclado é o de texto (o numérico do iPhone não tem «-»).
type InputInteiroProps = Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange" | "type" | "min" | "max" | "inputMode"> & {
  value: number | null | undefined;
  onChange: (n: number | null) => void;
  min?: number;
  max?: number;
  /** Valor quando o campo fica vazio (o padrão de antes, como o `|| 0`); sem ele, vazio vale null. */
  vazio?: number;
};
export function InputInteiro({ value, onChange, min, max, vazio, onBlur, ...props }: InputInteiroProps) {
  const atual = value ?? null;
  const limites = { min, max, vazio };
  const negativo = min !== undefined && min < 0;
  const [texto, setTexto] = useState(atual === null ? "" : String(atual));
  // O valor mudou por fora (outro registro, passo removido, «Usar a régua sugerida»): o texto acompanha. Ajuste no próprio render.
  const [visto, setVisto] = useState(atual);
  if (atual !== visto) {
    setVisto(atual);
    if (atual !== inteiroDoTexto(texto, limites)) setTexto(atual === null ? "" : String(atual));
  }
  return (
    <Input
      {...props}
      kind="inteiro"
      inputMode={negativo ? "text" : "numeric"}
      data-inteiro=""
      value={texto}
      onChange={(e) => {
        const t = textoInteiro(e.target.value, negativo);
        setTexto(t);
        const n = inteiroDoTexto(t, limites);
        if (n !== atual) onChange(n);
      }}
      onBlur={(e) => {
        // Vazio e sem valor no pai (ex.: quantidade ainda não informada) continua vazio; o resto mostra o valor ajustado.
        if (/\d/.test(texto) || atual !== null) {
          const n = inteiroDoTexto(texto, limites);
          setTexto(n === null ? "" : String(n));
        }
        onBlur?.(e);
      }}
    />
  );
}

export function Select({ options, placeholder, ...props }: SelectHTMLAttributes<HTMLSelectElement> & { options: { value: string; label: string }[]; placeholder?: string }) {
  return (
    <select {...props} {...useAriaDoCampo(props)} value={props.value ?? ""}>
      {placeholder !== undefined && <option value="">{placeholder}</option>}
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

export function Switch({ checked, onChange, label, disabled }: { checked: boolean; onChange: (v: boolean) => void; label: string; disabled?: boolean }) {
  return (
    <button type="button" className="switch" role="switch" aria-checked={checked} aria-label={label} disabled={disabled} onClick={() => onChange(!checked)}>
      <i />
    </button>
  );
}

/**
 * Botão do design system (`.btn`). Igual a um `<button className="btn …">`, mais o estado `carregando`:
 * o rótulo some sem mudar a largura, um spinner ocupa o centro e o clique é ignorado até terminar
 * (com `aria-disabled`, e não `disabled`, para o foco do teclado não se perder no meio da operação).
 */
export function Button({ carregando = false, className = "", children, onClick, ...props }: ButtonHTMLAttributes<HTMLButtonElement> & { carregando?: boolean }) {
  return (
    <button
      {...props}
      className={`btn ${className}`.trim()}
      aria-busy={carregando || undefined}
      aria-disabled={carregando || props["aria-disabled"] || undefined}
      onClick={(e) => {
        if (carregando) {
          e.preventDefault();
          return;
        }
        onClick?.(e);
      }}
    >
      <span className="btn-rotulo">{children}</span>
      {carregando && <span className="btn-spin" aria-hidden="true" />}
    </button>
  );
}

export function Spinner({ label = "Carregando" }: { label?: string }) {
  return <span className="spinner" role="status" aria-label={label} />;
}

export function Empty({ icon, title, text, action, heading }: { icon?: ReactNode; title: string; text?: string; action?: ReactNode; /** Tela inteira (ex.: «Página não encontrada»): o título vira o h1 da página. */ heading?: boolean }) {
  return (
    <div className="empty-state">
      {icon && <div className="empty-ic">{icon}</div>}
      {heading ? <h1>{title}</h1> : <b>{title}</b>}
      {text && <p>{text}</p>}
      {action}
    </div>
  );
}

/** Faixa de aviso (borda e ícone de alerta): um só visual para os avisos de tela (entregas, lista cortada...). `.aviso-warn` fica no app.css. */
export function AvisoWarn({ className = "", children, ...rest }: Omit<HTMLAttributes<HTMLParagraphElement>, "children"> & { "data-testid"?: string; children: ReactNode }) {
  return (
    <p className={`aviso-warn ${className}`.trim()} {...rest}>
      <Warning className="ic" weight="fill" />
      <span>{children}</span>
    </p>
  );
}

/**
 * Aviso de lista cortada no teto da API (ROB-25): a tela mostra só as `teto` primeiras e diz que há mais.
 * Com `total` (ROB-30), diz quantas há («Mostrando 200 de 350») e, com `dica`, como refinar.
 */
export function ListaTruncada({ teto, total, dica }: { teto: number; total?: number; dica?: string }) {
  return (
    <AvisoWarn role="status" data-testid="lista-truncada">
      {total === undefined ? `Mostrando só as ${teto} primeiras (há mais registros).` : `Mostrando ${teto} de ${total}${dica ? `; ${dica}` : ""}.`}
    </AvisoWarn>
  );
}

/** Valor em reais com o «R$» menor e em cinza (`.moeda`, RV-06). O texto é o mesmo de `brl`. */
export function Brl({ v }: { v: number | string | null | undefined }) {
  const { sinal, moeda, num } = separarMoeda(brl(v));
  return <>{sinal}{moeda && <span className="moeda">{moeda}</span>}{num}</>;
}

// ---------- Abas com indicador animado ----------
/** Número animado: aparece com a mola e, quando o valor muda, dá um pulinho (o key só remonta se o número mudou, então a consulta de 60 s não repete). */
export function Num({ n, className, texto }: { n: number; className: string; texto?: string }) {
  const ini = useRef(n);
  return (
    <span key={n} className={n === ini.current ? className : `${className} bump`}>
      {texto ?? n}
    </span>
  );
}

/**
 * Cabeçalho de coluna sem título visível (ações, seleção, ordem): A11Y-16. O `<th />` vazio faz o leitor de tela anunciar
 * «cabeçalho em branco»; aqui o nome vai num `.sr-only` (não ocupa espaço). `style`, `className` e o resto passam adiante.
 * `shell/dica-rolagem.ts` ignora o `.sr-only` ao ler o título da coluna, e o `ListaCartoes` lê os filhos do elemento (o rótulo vai
 * em `rotulo`): o cartão do celular não ganha rótulo.
 */
export function ThAcoes({ rotulo = "Ações", children, ...props }: ThHTMLAttributes<HTMLTableCellElement> & { rotulo?: string }) {
  return (
    <th {...props}>
      <span className="sr-only">{rotulo}</span>
      {children}
    </th>
  );
}

/**
 * Cabeçalho de coluna ordenável (A11Y-20): o título é um `<button>` dentro do `<th>`, então o Tab alcança, Enter/Espaço ordenam e o
 * leitor de tela anuncia a coluna ordenada pelo `aria-sort`. Substitui o `<th onClick>` (só o mouse; a guarda `check-th-ordenavel` reprova).
 * `ordem`: o sentido atual da coluna (`null` = não é a ordenada). `ordenavel={false}` devolve um `<th>` comum (coluna sem ordenação, mesmo
 * lugar na linha). O botão herda fonte, cor e alinhamento do `<th>` e ocupa a célula inteira (`.th-ordenar`, app.css), então o visual é o
 * da coluna clicável de antes. `botaoClassName` troca a aparência do botão (os relatórios com `btn ghost`). O botão expõe só o texto
 * (a seta é decorativa): o rótulo do cartão no celular (`ListaCartoes`) e `shell/dica-rolagem.ts` leem o mesmo texto de antes.
 * `title` (dica) vai no botão.
 */
export function ThOrdenavel({
  ordem, onOrdenar, ordenavel = true, botaoClassName = "th-ordenar", title, className, children, ...props
}: Omit<ThHTMLAttributes<HTMLTableCellElement>, "onClick" | "aria-sort" | "title"> & {
  ordem: "asc" | "desc" | null;
  onOrdenar: () => void;
  ordenavel?: boolean;
  botaoClassName?: string;
  title?: string;
}) {
  if (!ordenavel) return <th scope="col" className={className} title={title} {...props}>{children}</th>;
  const propria = botaoClassName === "th-ordenar";
  return (
    <th
      scope="col"
      aria-sort={ordem === "asc" ? "ascending" : ordem === "desc" ? "descending" : "none"}
      className={`${className ?? ""} ${propria ? "th-ord" : ""}`.trim() || undefined}
      {...props}
    >
      <button type="button" className={botaoClassName} title={title} onClick={onOrdenar}>
        {children}
        {ordem && (ordem === "asc" ? <CaretUp className="ic sm" aria-hidden="true" /> : <CaretDown className="ic sm" aria-hidden="true" />)}
      </button>
    </th>
  );
}

/** Cabeçalho de coluna que é só decoração (alça, espaço): fora da árvore de acessibilidade, como `DesempenhoFornecedor`. */
export function ThVazio(props: Omit<ThHTMLAttributes<HTMLTableCellElement>, "children" | "aria-hidden">) {
  return <th {...props} aria-hidden="true" />;
}

export function Tabs<T extends string>({ items, value, onChange, className = "", soFoco }: { items: { value: T; label: ReactNode; count?: number }[]; value: T; onChange: (v: T) => void; className?: string; soFoco?: T[] }) {
  const wrap = useRef<HTMLDivElement>(null);
  const ink = useRef<HTMLSpanElement>(null);
  const anterior = useRef<T | undefined>(undefined);
  const abas = useAbasTeclado(items.map((i) => i.value), value, false, soFoco);
  useLayoutEffect(() => {
    // só desliza quando a aba muda; na montagem e nos ajustes de largura vai direto ao lugar (RV-06: só transform)
    const move = (animar: boolean) => {
      const t = wrap.current?.querySelector<HTMLElement>('[aria-selected="true"]') ?? null;
      colocarIndicador(ink.current, t, animar, "largura");
      if (animar) t?.scrollIntoView({ inline: "nearest", block: "nearest" });
    };
    move(anterior.current !== undefined && anterior.current !== value);
    anterior.current = value;
    const parado = () => move(false);
    document.fonts?.ready.then(parado);
    window.addEventListener("resize", parado);
    // os contadores chegam depois dos dados e mudam a largura das abas
    const ro = typeof ResizeObserver === "undefined" ? undefined : new ResizeObserver(parado);
    wrap.current?.querySelectorAll(".tab").forEach((t) => ro?.observe(t));
    return () => {
      window.removeEventListener("resize", parado);
      ro?.disconnect();
    };
  }, [value, items.length]);
  return (
    <div className={`tabs ${className}`} role="tablist" ref={wrap} {...abas.lista}>
      {items.map((i) => (
        <button key={i.value} className="tab" role="tab" aria-selected={i.value === value} onClick={() => onChange(i.value)} {...abas.aba(i.value)}>
          {i.label}
          {i.count !== undefined && <Num n={i.count} className="count" />}
        </button>
      ))}
      <span className="tab-ink" ref={ink} aria-hidden="true" />
    </div>
  );
}
