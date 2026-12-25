import { reduzMovimento } from "../lib/midia";
import { SquareHalfBottom } from "@phosphor-icons/react";
import { CatchBoundary, Link, useRouterState } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useCan } from "../lib/session";
import { Popover, useToast } from "../ui/ui";
import { LADOS, PARA_LADO, TECLAS, sinal, useDock, type LadoDock } from "./dock-pref";
import { colocarIndicador, curva } from "./indicador";
import { modulos, subVisivel, type Modulo } from "./modules";
import { temMouse } from "./modo-ui";
import "./casca.css";
import { emCss, zoomAtual } from "../lib/tamanho-tela";
import { useReiniciarAoTrocar } from "../lib/useReiniciarAoTrocar";

/** Para onde o dock vai quando solto em (x, y): embaixo no quarto de baixo da tela; senão, o lado mais perto. */
function ladoPara(x: number, y: number): LadoDock {
  if (y / window.innerHeight > 0.72) return "embaixo";
  return x < window.innerWidth / 2 ? "esquerda" : "direita";
}

/** FLIP: o dock sai de onde foi solto e assenta no encaixe. Com movimento reduzido, só uma transparência curta. */
function assentar(el: HTMLElement, origem: { x: number; y: number }) {
  if (reduzMovimento()) {
    el.animate([{ opacity: 0.6 }, { opacity: 1 }], { duration: 140 });
    return;
  }
  const r = el.getBoundingClientRect();
  const dx = origem.x - (r.left + r.width / 2);
  const dy = origem.y - (r.top + r.height / 2);
  el.animate([{ transform: `translate(${emCss(dx)}px, ${emCss(dy)}px) scale(.94)`, opacity: 0.85 }, { transform: "none", opacity: 1 }], { duration: 320, easing: curva("--ease-drawer") });
}

type Arrasto = { x0: number; y0: number; cx: number; cy: number; hist: { x: number; y: number; t: number }[]; moveu: boolean };

/**
 * Dock de módulos (RV-04, opção A de design/navbar-preview.html e design/dock-movel-preview.html).
 * Indicador do módulo atual e camada de hover que deslizam, submenu (flyout) que troca de módulo sem fechar e dicas.
 * Três comportamentos, escolhidos por pessoa e salvos na conta (RV-09): fixo (arrastar e encaixar à esquerda, embaixo ou à direita,
 * pela alça ou pelas setas na alça), sempre embaixo, e esconde e aparece (borda, alça ou foco).
 * A página reserva o espaço do lado em que ele está (`html[data-dock]`, em casca.css). Só usa transform/opacity.
 */
export function Dock() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const can = useCan();
  const toast = useToast();
  const { modo, lado, aplicar } = useDock();
  const nav = useRef<HTMLElement>(null);
  const ind = useRef<HTMLSpanElement>(null);
  const hov = useRef<HTMLSpanElement>(null);
  const fly = useRef<HTMLDivElement>(null);
  const zonas = useRef<HTMLDivElement>(null);
  const [aberto, setAberto] = useState<{ mod: Modulo; rect: DOMRect } | null>(null);
  const abertoRef = useRef(aberto);
  abertoRef.current = aberto;
  const fechar = useRef(0);
  const arrasto = useRef<Arrasto | null>(null);
  const [arrastando, setArrastando] = useState(false);
  const [oculto, setOculto] = useState(modo === "esconde");
  const timerEsconder = useRef(0);
  const sobre = useRef(false);
  const timerDica = useRef(0);

  // o lado vai para o <html>: a página, a barra de seleção, a de salvar e os avisos abrem espaço para ele
  useLayoutEffect(() => {
    const h = document.documentElement;
    h.dataset.dock = modo === "esconde" ? "esconde" : lado;
    return () => {
      delete h.dataset.dock;
    };
  }, [lado, modo]);

  // troca de lado: o indicador vai junto; se foi a pessoa que pediu, o dock assenta (FLIP) e avisa
  const ladoAntes = useRef(lado);
  useLayoutEffect(() => {
    const antes = ladoAntes.current;
    ladoAntes.current = lado;
    const p = sinal.pedido;
    sinal.pedido = null;
    colocarIndicador(ind.current, nav.current?.querySelector<HTMLElement>(".dock-item.active") ?? null, false);
    hov.current?.classList.remove("vis");
    const n = nav.current;
    if (antes === lado || !n) return;
    setAberto(null);
    if (!p) return;
    if (p.origem) assentar(n, p.origem);
    else n.animate(reduzMovimento() ? [{ opacity: 0 }, { opacity: 1 }] : [{ opacity: 0, transform: "scale(.96)" }, { opacity: 1, transform: "none" }], { duration: reduzMovimento() ? 140 : 220, easing: curva("--ease") });
    document.querySelector<HTMLElement>("main.page")?.animate([{ opacity: 0.6 }, { opacity: 1 }], { duration: 200 });
    toast(`Dock movido para ${PARA_LADO[lado]}`);
  }, [lado, toast]);

  // módulo atual: o indicador desliza até ele
  useLayoutEffect(() => {
    colocarIndicador(ind.current, nav.current?.querySelector<HTMLElement>(".dock-item.active") ?? null, true);
  }, [path]);

  useReiniciarAoTrocar(path, () => { setAberto(null); });
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setAberto(null);
    const onDown = (e: MouseEvent) => {
      const t = e.target as HTMLElement;
      if (!t.closest(".dock") && !t.closest(".flyout")) setAberto(null);
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("mousedown", onDown);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("mousedown", onDown);
    };
  }, []);

  // ---------- esconde e aparece ----------
  const esconderDepois = useCallback((ms = 600) => {
    window.clearTimeout(timerEsconder.current);
    const tentar = () => {
      const foco = document.activeElement;
      // não some com o mouse em cima, com o submenu aberto nem com o foco dentro dele
      if (sobre.current || abertoRef.current || (foco && (nav.current?.contains(foco) || foco.closest(".flyout")))) {
        timerEsconder.current = window.setTimeout(tentar, ms);
        return;
      }
      setOculto(true);
    };
    timerEsconder.current = window.setTimeout(tentar, ms);
  }, []);
  const mostrar = useCallback(() => {
    window.clearTimeout(timerEsconder.current);
    setOculto(false);
  }, []);

  useEffect(() => {
    if (modo !== "esconde") {
      window.clearTimeout(timerEsconder.current);
      setOculto(false);
      return;
    }
    // escolhido agora: mostra onde ele fica e então some; vindo da conta (ao abrir o app): já começa escondido
    if (sinal.mostrarAoEsconder) {
      sinal.mostrarAoEsconder = false;
      setOculto(false);
      esconderDepois(900);
    } else if (!sobre.current) setOculto(true);
    // o mouse na borda esquerda (abaixo do topo) traz o dock
    const onMove = (e: MouseEvent) => {
      if (e.clientX <= 16 && e.clientY > 52) {
        mostrar();
        esconderDepois();
      }
    };
    document.addEventListener("mousemove", onMove, { passive: true });
    return () => {
      document.removeEventListener("mousemove", onMove);
      window.clearTimeout(timerEsconder.current);
    };
  }, [modo, mostrar, esconderDepois]);

  // ---------- submenu (regra 5: abre ao passar o mouse ou ao tocar) ----------
  const abrir = (mod: Modulo, el: HTMLElement) => {
    window.clearTimeout(fechar.current);
    if (arrasto.current?.moveu) return;
    if (!mod.subs) {
      setAberto(null);
      return;
    }
    setAberto({ mod, rect: el.getBoundingClientRect() });
  };
  const agendarFechar = () => {
    window.clearTimeout(fechar.current);
    fechar.current = window.setTimeout(() => setAberto(null), 180);
  };
  // passando de um módulo a outro, o submenu troca sem fechar e reabrir: só um piscar de transparência
  const flyAntes = useRef<string | null>(null);
  useLayoutEffect(() => {
    const id = aberto?.mod.id ?? null;
    if (id && flyAntes.current && flyAntes.current !== id) fly.current?.animate([{ opacity: 0.4 }, { opacity: 1 }], { duration: 120, easing: curva("--ease") });
    flyAntes.current = id;
  }, [aberto?.mod.id]);

  // ---------- camada de hover e dicas ----------
  const hoverEm = (el: HTMLElement) => {
    const h = hov.current;
    if (!h) return;
    const pos = `translate(${el.offsetLeft}px, ${el.offsetTop}px)`;
    if (!h.classList.contains("vis")) {
      // aparece já no lugar; só desliza entre itens
      h.style.transition = "none";
      h.style.transform = pos;
      void h.offsetWidth;
      h.style.transition = "";
      h.classList.add("vis");
    } else h.style.transform = pos;
  };
  // a primeira dica espera um pouco; enquanto o mouse anda pelo dock, as próximas aparecem na hora
  const aquecer = () => {
    window.clearTimeout(timerDica.current);
    timerDica.current = window.setTimeout(() => nav.current?.classList.add("quente"), 350);
  };
  const esfriar = () => {
    window.clearTimeout(timerDica.current);
    timerDica.current = window.setTimeout(() => nav.current?.classList.remove("quente"), 600);
  };

  // ---------- arrastar e encaixar (acompanha o ponteiro 1:1; encaixa pela posição e pela velocidade) ----------
  const moverPara = (z: LadoDock, origem?: { x: number; y: number }) => {
    if (modo === "fixo" && z === lado) {
      if (origem && nav.current) assentar(nav.current, origem); // solto no mesmo lado: volta para o lugar
      return;
    }
    aplicar({ modo: "fixo", posicao: z }, origem);
  };
  const comecar = (e: React.PointerEvent<HTMLButtonElement>) => {
    if (e.button !== 0 || !nav.current) return;
    e.preventDefault();
    setAberto(null);
    const r = nav.current.getBoundingClientRect();
    arrasto.current = { x0: e.clientX, y0: e.clientY, cx: r.left + r.width / 2, cy: r.top + r.height / 2, hist: [{ x: e.clientX, y: e.clientY, t: performance.now() }], moveu: false };
    nav.current.getAnimations().forEach((a) => a.cancel());
    e.currentTarget.setPointerCapture(e.pointerId);
  };
  const arrastar = (e: React.PointerEvent<HTMLButtonElement>) => {
    const a = arrasto.current;
    if (!a || !nav.current) return;
    const dx = e.clientX - a.x0;
    const dy = e.clientY - a.y0;
    if (!a.moveu) {
      if (Math.hypot(dx, dy) < 4) return; // um clique na alça não é arraste
      a.moveu = true;
      setArrastando(true);
    }
    nav.current.style.transform = `translate(${emCss(dx)}px, ${emCss(dy)}px)`;
    a.hist.push({ x: e.clientX, y: e.clientY, t: performance.now() });
    if (a.hist.length > 6) a.hist.shift();
    const z = ladoPara(e.clientX, e.clientY);
    zonas.current?.querySelectorAll<HTMLElement>("[data-z]").forEach((el) => el.classList.toggle("quente", el.dataset.z === z));
  };
  const soltar = (e: React.PointerEvent<HTMLButtonElement>, cancelado = false) => {
    const a = arrasto.current;
    arrasto.current = null;
    if (!a || !nav.current) return;
    nav.current.style.transform = "";
    if (!a.moveu) return;
    setArrastando(false);
    // no cancelamento o evento pode vir com 0,0: vale o último ponto conhecido
    const ult = a.hist[a.hist.length - 1];
    const px = cancelado ? ult.x : e.clientX, py = cancelado ? ult.y : e.clientY;
    const solto = { x: a.cx + px - a.x0, y: a.cy + py - a.y0 };
    if (cancelado) {
      assentar(nav.current, solto);
      return;
    }
    // projeta ~200 ms à frente pela velocidade dos últimos movimentos: dá para «jogar» o dock para um lado
    const p0 = a.hist[0];
    const p1 = a.hist[a.hist.length - 1];
    const parado = performance.now() - p1.t > 100;
    const dt = Math.max(16, p1.t - p0.t);
    const vx = parado ? 0 : (p1.x - p0.x) / dt;
    const vy = parado ? 0 : (p1.y - p0.y) / dt;
    moverPara(ladoPara(e.clientX + vx * 200, e.clientY + vy * 200), solto);
  };

  const ativo = (m: Modulo) => (m.to && m.to !== "/" ? path.startsWith(m.to) : m.to === path) || !!m.subs?.some((s) => path.startsWith(s.to));
  const visiveis = aberto?.mod.subs?.filter((s) => subVisivel(can, s)) ?? [];
  // só o submódulo de prefixo mais longo é o atual, como na gaveta ("/configuracoes" não acende junto com "/configuracoes/lojas")
  const subAtual = visiveis
    .filter((s) => path === s.to || path.startsWith(s.to + "/"))
    .reduce<string | undefined>((melhor, s) => (!melhor || s.to.length > melhor.length ? s.to : melhor), undefined);

  // o submenu abre para dentro da tela: à direita do dock na esquerda, à esquerda do dock na direita, para cima do dock embaixo
  const estiloFly = (rTela: DOMRect): React.CSSProperties => {
    // A-01: o retângulo e a janela vêm em px da tela; o estilo é em px do zoom
    const k = zoomAtual();
    const r = { left: rTela.left / k, right: rTela.right / k, top: rTela.top / k, width: rTela.width / k, height: rTela.height / k };
    const vw = window.innerWidth / k;
    const vh = window.innerHeight / k;
    if (lado === "embaixo") {
      const bottom = vh - r.top + 12;
      return { left: Math.min(Math.max(r.left + r.width / 2, 130), vw - 130), bottom, translate: "-50% 0", maxHeight: vh - bottom - 64, transformOrigin: "50% 100%" };
    }
    const top = Math.max(64, Math.min(r.top - 8, vh - (46 + visiveis.length * 37) - 12));
    const origem = `${lado === "esquerda" ? "0" : "100%"} ${Math.round(r.top + r.height / 2 - top)}px`;
    return lado === "esquerda" ? { left: r.right + 14, top, maxHeight: vh - top - 12, transformOrigin: origem } : { right: vw - r.left + 14, top, maxHeight: vh - top - 12, transformOrigin: origem };
  };

  return (
    <>
      <nav
        className={`dock ${arrastando ? "arrastando" : ""} ${modo === "esconde" && oculto ? "oculto" : ""}`}
        ref={nav}
        aria-label="Módulos"
        data-lado={lado}
        data-modo={modo}
        onPointerEnter={(e) => {
          if (e.pointerType !== "mouse") return;
          sobre.current = true;
          if (modo === "esconde") mostrar();
        }}
        onPointerLeave={() => {
          sobre.current = false;
          hov.current?.classList.remove("vis");
          esfriar();
          if (modo === "esconde") esconderDepois();
        }}
        onFocus={() => modo === "esconde" && mostrar()}
        onBlur={(e) => modo === "esconde" && !e.currentTarget.contains(e.relatedTarget as Node | null) && esconderDepois()}
      >
        <span className="dk-hov" ref={hov} aria-hidden="true" />
        <span className="dk-ind" ref={ind} aria-hidden="true" />
        {modo === "fixo" && (
          <button
            type="button"
            className="dock-grip"
            aria-label="Mover o dock"
            aria-keyshortcuts="ArrowLeft ArrowRight ArrowDown"
            onPointerDown={comecar}
            onPointerMove={arrastar}
            onPointerUp={(e) => soltar(e)}
            onPointerCancel={(e) => soltar(e, true)}
            onLostPointerCapture={(e) => soltar(e, true)}
            onKeyDown={(e) => {
              const z = TECLAS[e.key];
              if (!z) return;
              e.preventDefault();
              moverPara(z);
            }}
            data-testid="dock-alca"
          >
            <i aria-hidden="true" />
            <span className="tip" aria-hidden="true">
              Arraste para mudar de lugar <span className="kbd">← → ↓</span>
            </span>
          </button>
        )}
        {modulos.map((m) => {
          if (m.perm && !can(m.perm)) return null;
          const Icon = m.icon;
          const on = ativo(m);
          const conteudo = (
            <>
              <Icon className="ic" weight={on ? "fill" : "regular"} />
              {!m.subs && (
                <span className="tip">
                  {m.label}
                  {m.kbd && <span className="kbd">{m.kbd}</span>}
                </span>
              )}
            </>
          );
          const props = {
            className: `dock-item ${on ? "active" : ""} ${m.mobile ? "" : "optional"} ${aberto?.mod.id === m.id ? "open" : ""}`,
            "aria-label": m.label,
            onMouseEnter: (e: React.MouseEvent<HTMLElement>) => temMouse() && abrir(m, e.currentTarget), // no toque o mouseenter simulado abriria e o toque fecharia
            onMouseLeave: agendarFechar,
            onPointerEnter: (e: React.PointerEvent<HTMLElement>) => {
              if (e.pointerType !== "mouse" || arrasto.current) return;
              hoverEm(e.currentTarget);
              aquecer();
            },
            onFocus: (e: React.FocusEvent<HTMLElement>) => m.subs && temMouse() && abrir(m, e.currentTarget), // no toque o foco do toque abriria e o clique fecharia
          };
          return (
            <span key={m.id} style={{ display: "contents" }}>
              {m.sep && <hr />}
              {m.subs ? (
                <button type="button" {...props} aria-haspopup="menu" aria-expanded={aberto?.mod.id === m.id} onClick={(e) => (aberto?.mod.id === m.id ? setAberto(null) : abrir(m, e.currentTarget))}>
                  {conteudo}
                </button>
              ) : (
                <Link to={m.to!} {...props}>
                  {conteudo}
                </Link>
              )}
            </span>
          );
        })}
      </nav>
      {modo === "esconde" && (
        <button
          type="button"
          className="dock-borda"
          aria-label="Mostrar módulos"
          tabIndex={-1}
          onPointerEnter={() => (mostrar(), esconderDepois())}
          onClick={() => (mostrar(), nav.current?.querySelector<HTMLElement>(".dock-item")?.focus())}
          data-testid="dock-borda"
        >
          <i aria-hidden="true" />
        </button>
      )}
      {arrastando &&
        createPortal(
          <div className="dock-zonas" ref={zonas} aria-hidden="true">
            {LADOS.map((z) => (
              <span key={z} className="dock-zona" data-z={z} />
            ))}
          </div>,
          document.body,
        )}
      {aberto &&
        createPortal(
          <div
            ref={fly}
            className="flyout"
            role="menu"
            aria-label={aberto.mod.label}
            data-lado={lado}
            style={estiloFly(aberto.rect)}
            onMouseEnter={() => window.clearTimeout(fechar.current)}
            onMouseLeave={agendarFechar}
          >
            <div className="flyout-h">{aberto.mod.label}</div>
            {visiveis.map((s) => (
              <Link key={s.to + s.label} to={s.to} className={`flyout-it ${s.to === subAtual ? "on" : ""}`} role="menuitem" onClick={() => setAberto(null)}>
                <span>{s.label}</span>
                {s.emBreve && <span className="badge-soon">em breve</span>}
              </Link>
            ))}
          </div>,
          document.body,
        )}
    </>
  );
}

// a opção do topo é um chunk à parte, baixado quando o navegador fica ocioso (fora do JS inicial)
const carregarOpcoes = () => import("./DockOpcoes");
const DockOpcoesConteudo = lazy(carregarOpcoes);

/** Opção do topo (sem arrastar): posição e comportamento do dock. Só no computador; no toque não há dock. */
export function DockOpcoes() {
  useEffect(() => {
    const ocioso = window.requestIdleCallback ?? ((f: () => void) => window.setTimeout(f, 1500));
    ocioso(() => void carregarOpcoes().catch(() => {})); // melhor-esforço: pré-carga da opção do dock; sem rede o pedaço é baixado ao abrir a opção
  }, []);
  return (
    <Popover
      align="right"
      titulo="Posição do dock"
      className="dock-cfg"
      trigger={({ toggle, ref, open }) => (
        <button ref={ref} type="button" className="icon-btn" aria-label="Posição do dock" title="Posição do dock" aria-haspopup="dialog" aria-expanded={open} onClick={toggle} /* melhor-esforço: pré-carga ao passar o mouse ou focar; sem rede o pedaço é baixado ao abrir a opção */ onPointerEnter={() => void carregarOpcoes().catch(() => {})} onFocus={() => void carregarOpcoes().catch(() => {})} data-testid="dock-opcoes">
          <SquareHalfBottom className="ic" />
        </button>
      )}
    >
      {(close) => (
        // chunk que não baixa (sem rede ou versão nova publicada): aviso no próprio painel, sem derrubar a casca
        <CatchBoundary getResetKey={() => "dock-opcoes"} errorComponent={() => (
          <div className="dock-cfg-falha">
            <span role="alert">Não foi possível abrir as opções. Recarregue a página.</span>
            <button type="button" className="btn sm" onClick={close}>Fechar</button>
          </div>
        )}>
          <Suspense fallback={null}>
            <DockOpcoesConteudo close={close} />
          </Suspense>
        </CatchBoundary>
      )}
    </Popover>
  );
}
