import { reduzMovimento } from "../lib/midia";
import { CaretDoubleLeft, CaretDoubleRight, SquareHalfBottom } from "@phosphor-icons/react";
import { CatchBoundary, Link, useRouterState } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useCan } from "../lib/session";
import { Popover, useToast } from "../ui/ui";
import { LADOS, PARA_LADO, TECLAS, sinal, useDock, type LadoDock } from "./dock-pref";
import { colocarIndicador, curva } from "./indicador";
import { colunasDoMenu, itemAtivo } from "./menu-regras";
import { modulos, moduloVisivel, gruposVisiveis, nomeCompleto, type Modulo } from "./modules";
import { temMouse } from "./modo-ui";
import { useServicos } from "./servicos";
import { destinoDoItem } from "./servicos-regras";
import { NAO_INCLUIDO, Trava } from "./Trava";
import "./casca.css";
import { emCss, zoomAtual } from "../lib/tamanho-tela";
import { useReiniciarAoTrocar } from "../lib/useReiniciarAoTrocar";

/** Largura de uma coluna do submenu, com o vão (px do zoom); acompanha `--col` de casca.css. */
const COLUNA = 196;
/** Espera antes de trocar de submenu quando o ponteiro vai na direção dele (passa por cima de outros módulos no caminho). */
const ESPERA_DIAGONAL = 200;
/** Espera antes de fechar o submenu quando o ponteiro deixa o módulo; maior se ele vai na direção do submenu (itens de baixo). */
const ESPERA_FECHAR = 180;
const ESPERA_FECHAR_AO_MENU = 450;

type Aberto = { mod: Modulo; rect: DOMRect };
type Ponto = { x: number; y: number };

/** O ponteiro está indo do dock para o submenu? Compara o começo e o fim do trecho mais recente. */
function indoAoMenu(pontos: Ponto[], lado: LadoDock) {
  if (pontos.length < 2) return false;
  const dx = pontos[pontos.length - 1].x - pontos[0].x;
  const dy = pontos[pontos.length - 1].y - pontos[0].y;
  const para = lado === "esquerda" ? dx : lado === "direita" ? -dx : -dy;
  return para > 2 && para >= Math.abs(lado === "embaixo" ? dx : dy) * 0.35;
}

/** Item do submenu na coluna ao lado (-1 esquerda, 1 direita), o mais perto em altura; sem coluna desse lado, nada. */
function vizinho(itens: HTMLElement[], atual: HTMLElement, sentido: -1 | 1): HTMLElement | undefined {
  const de = atual.getBoundingClientRect();
  const outros = itens
    .map((el) => ({ el, r: el.getBoundingClientRect() }))
    .filter(({ r }) => (r.left - de.left) * sentido > 10);
  if (!outros.length) return undefined;
  const coluna = outros.reduce((m, o) => ((o.r.left - m) * sentido < 0 ? o.r.left : m), outros[0].r.left);
  return outros.filter((o) => Math.abs(o.r.left - coluna) < 10).sort((a, b) => Math.abs(a.r.top - de.top) - Math.abs(b.r.top - de.top))[0].el;
}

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
 * MENU-62: com os nomes ao lado dos ícones em tela larga (ou só os ícones, à escolha), e o submenu em subcategorias, até 3 colunas.
 * Três comportamentos, escolhidos por pessoa e salvos na conta (RV-09): fixo (arrastar e encaixar à esquerda, embaixo ou à direita,
 * pela alça ou pelas setas na alça), sempre embaixo, e esconde e aparece (borda, alça ou foco).
 * A página reserva o espaço do lado em que ele está (`html[data-dock]`, em casca.css). Só usa transform/opacity.
 */
export function Dock() {
  const path = useRouterState({ select: (s) => s.location.pathname });
  const search = useRouterState({ select: (s) => s.location.search as Record<string, unknown> });
  const can = useCan();
  const toast = useToast();
  const { travaDe } = useServicos();
  const { modo, lado, nomes, atual: pref, aplicar, rotular } = useDock();
  const nav = useRef<HTMLElement>(null);
  const ind = useRef<HTMLSpanElement>(null);
  const hov = useRef<HTMLSpanElement>(null);
  const fly = useRef<HTMLDivElement>(null);
  const zonas = useRef<HTMLDivElement>(null);
  const [aberto, setAberto] = useState<Aberto | null>(null);
  const abertoRef = useRef(aberto);
  abertoRef.current = aberto;
  const fechar = useRef(0);
  const arrasto = useRef<Arrasto | null>(null);
  const [arrastando, setArrastando] = useState(false);
  const [oculto, setOculto] = useState(modo === "esconde");
  const timerEsconder = useRef(0);
  const sobre = useRef(false);
  const timerDica = useRef(0);
  const trocar = useRef(0);
  const rumo = useRef<Ponto[]>([]);
  const focarAoAbrir = useRef(false);
  const semAbrir = useRef(false);

  // o lado (e se tem nomes) vai para o <html>: a página, a barra de seleção, a de salvar e os avisos abrem espaço para ele
  useLayoutEffect(() => {
    const h = document.documentElement;
    h.dataset.dock = modo === "esconde" ? "esconde" : lado;
    if (nomes) h.dataset.dockNomes = "";
    return () => {
      delete h.dataset.dock;
      delete h.dataset.dockNomes;
    };
  }, [lado, modo, nomes]);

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

  // módulo atual: o indicador desliza até ele (e acompanha quando os nomes entram ou saem, ou o menu muda com a permissão)
  useLayoutEffect(() => {
    colocarIndicador(ind.current, nav.current?.querySelector<HTMLElement>(".dock-item.active") ?? null, true);
  });
  useLayoutEffect(() => {
    hov.current?.classList.remove("vis");
  }, [nomes]);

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
    window.clearTimeout(trocar.current);
    if (arrasto.current?.moveu || semAbrir.current) return;
    if (!mod.grupos) {
      setAberto(null);
      return;
    }
    setAberto({ mod, rect: el.getBoundingClientRect() });
  };
  // com um submenu aberto, o caminho na diagonal até ele passa por cima de outros módulos: a troca espera um instante
  const passarPor = (mod: Modulo, el: HTMLElement) => {
    window.clearTimeout(fechar.current);
    window.clearTimeout(trocar.current);
    if (abertoRef.current && abertoRef.current.mod.id !== mod.id && indoAoMenu(rumo.current, lado)) {
      trocar.current = window.setTimeout(() => abrir(mod, el), ESPERA_DIAGONAL);
    } else abrir(mod, el);
  };
  const agendarFechar = (espera = ESPERA_FECHAR) => {
    window.clearTimeout(trocar.current);
    window.clearTimeout(fechar.current);
    fechar.current = window.setTimeout(() => setAberto(null), espera);
  };
  const manterAberto = () => {
    window.clearTimeout(trocar.current);
    window.clearTimeout(fechar.current);
  };
  useEffect(() => () => {
    window.clearTimeout(trocar.current);
    window.clearTimeout(fechar.current);
  }, []);
  /** Fecha o submenu e devolve o foco ao módulo que o abriu (sem reabri-lo pelo próprio foco). */
  const fecharEVoltar = () => {
    const id = abertoRef.current?.mod.id;
    window.clearTimeout(trocar.current);
    setAberto(null);
    semAbrir.current = true;
    nav.current?.querySelector<HTMLElement>(`[data-mod="${id}"]`)?.focus();
    semAbrir.current = false;
  };
  const primeiroDoMenu = () => fly.current?.querySelector<HTMLElement>('[role="menuitem"]')?.focus();
  /** Abre pelo teclado: o foco entra no primeiro item (se o submenu já está aberto, é só entrar). */
  const entrar = (mod: Modulo, el: HTMLElement) => {
    if (abertoRef.current?.mod.id === mod.id) primeiroDoMenu();
    else {
      focarAoAbrir.current = true;
      abrir(mod, el);
    }
  };
  // passando de um módulo a outro, o submenu troca sem fechar e reabrir: só um piscar de transparência
  const flyAntes = useRef<string | null>(null);
  useLayoutEffect(() => {
    const id = aberto?.mod.id ?? null;
    if (id && flyAntes.current && flyAntes.current !== id) fly.current?.animate([{ opacity: 0.4 }, { opacity: 1 }], { duration: 120, easing: curva("--ease") });
    flyAntes.current = id;
  }, [aberto?.mod.id]);

  // o submenu abre para dentro da tela: à direita do dock na esquerda, à esquerda do dock na direita, para cima do dock embaixo.
  // Mede o que foi desenhado para caber inteiro; as colunas diminuem quando a janela é estreita.
  useLayoutEffect(() => {
    const el = fly.current;
    if (!el || !aberto) return;
    // A-01: o retângulo e a janela vêm em px da tela; o estilo é em px do zoom
    const k = zoomAtual();
    const r = { left: aberto.rect.left / k, right: aberto.rect.right / k, top: aberto.rect.top / k, width: aberto.rect.width / k, height: aberto.rect.height / k };
    const vw = window.innerWidth / k;
    const vh = window.innerHeight / k;
    const livre = lado === "embaixo" ? vw - 24 : lado === "esquerda" ? vw - r.right - 26 : r.left - 26;
    const cols = Math.min(colunasDoMenu(gruposVisiveis(can, aberto.mod)), Math.max(1, Math.floor((livre - 12) / COLUNA)));
    Object.assign(el.style, { left: "", right: "", top: "", bottom: "", maxHeight: "" });
    el.style.setProperty("--cols", String(cols));
    const largura = el.offsetWidth;
    if (lado === "embaixo") {
      const centro = r.left + r.width / 2;
      const bottom = vh - r.top + 12;
      const left = Math.max(12, Math.min(centro - largura / 2, vw - largura - 12));
      Object.assign(el.style, { left: `${left}px`, bottom: `${bottom}px`, maxHeight: `${vh - bottom - 64}px`, transformOrigin: `${centro - left}px 100%` });
    } else {
      const top = Math.max(64, Math.min(r.top - 8, vh - el.offsetHeight - 12));
      const origem = `${lado === "esquerda" ? "0" : "100%"} ${Math.round(r.top + r.height / 2 - top)}px`;
      Object.assign(el.style, { [lado === "esquerda" ? "left" : "right"]: `${lado === "esquerda" ? r.right + 14 : vw - r.left + 14}px`, top: `${top}px`, maxHeight: `${vh - top - 12}px`, transformOrigin: origem });
    }
    if (focarAoAbrir.current) {
      focarAoAbrir.current = false;
      el.dataset.teclado = "";
      primeiroDoMenu();
    }
  }, [aberto, lado, can]);

  // ---------- teclado ----------
  const vertical = lado !== "embaixo";
  const teclaNoModulo = (e: React.KeyboardEvent<HTMLElement>, m: Modulo) => {
    const itens = Array.from(nav.current?.querySelectorAll<HTMLElement>(".dock-item") ?? []);
    const i = itens.indexOf(e.currentTarget);
    const entra = lado === "esquerda" ? "ArrowRight" : lado === "direita" ? "ArrowLeft" : "ArrowUp";
    const anda = vertical ? { ArrowDown: 1, ArrowUp: -1 } : { ArrowRight: 1, ArrowLeft: -1 };
    const passo = anda[e.key as keyof typeof anda] as number | undefined;
    if (e.key === entra && m.grupos) entrar(m, e.currentTarget);
    else if (passo) itens[(i + passo + itens.length) % itens.length]?.focus();
    else if (e.key === "Home") itens[0]?.focus();
    else if (e.key === "End") itens[itens.length - 1]?.focus();
    else return;
    e.preventDefault();
  };
  const teclaNoMenu = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const itens = Array.from(fly.current?.querySelectorAll<HTMLElement>('[role="menuitem"]') ?? []);
    const i = itens.indexOf(e.target as HTMLElement);
    if (e.key === "Tab") {
      fecharEVoltar(); // sem preventDefault: o Tab segue a partir do módulo, no lugar certo da página
      return;
    }
    let alvo: HTMLElement | undefined;
    if (e.key === "ArrowDown") alvo = itens[(i + 1) % itens.length];
    else if (e.key === "ArrowUp") alvo = itens[(i - 1 + itens.length) % itens.length];
    else if (e.key === "Home") alvo = itens[0];
    else if (e.key === "End") alvo = itens[itens.length - 1];
    else if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      alvo = i < 0 ? undefined : vizinho(itens, itens[i], e.key === "ArrowLeft" ? -1 : 1);
      // sem coluna desse lado, a seta que aponta para o dock volta a ele
      if (!alvo && e.key === (lado === "direita" ? "ArrowRight" : "ArrowLeft") && vertical) fecharEVoltar();
    } else if (e.key === "Escape") fecharEVoltar();
    else return;
    e.preventDefault();
    alvo?.focus();
  };
  const saiuDoMenu = (e: React.FocusEvent) => {
    const para = e.relatedTarget as Node | null;
    if (para && !nav.current?.contains(para) && !fly.current?.contains(para)) agendarFechar();
  };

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
    aplicar({ ...pref, modo: "fixo", posicao: z }, origem);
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

  const atual = itemAtivo(modulos, path, search);
  const visiveis = aberto ? gruposVisiveis(can, aberto.mod) : [];
  const alternarNomes = () => {
    setAberto(null);
    rotular(nomes ? "icones" : "nomes");
    document.querySelector<HTMLElement>("main.page")?.animate([{ opacity: 0.6 }, { opacity: 1 }], { duration: 200 });
  };
  // a seta aponta para onde o menu vai: encolhe em direção à borda, cresce em direção à tela
  const Recolher = (lado === "direita") === nomes ? CaretDoubleRight : CaretDoubleLeft;

  return (
    <>
      <nav
        className={`dock ${nomes ? "nomes" : ""} ${arrastando ? "arrastando" : ""} ${modo === "esconde" && oculto ? "oculto" : ""}`}
        ref={nav}
        aria-label="Módulos"
        data-lado={lado}
        data-modo={modo}
        onPointerEnter={(e) => {
          if (e.pointerType !== "mouse") return;
          sobre.current = true;
          rumo.current = []; // o rumo de uma visita anterior não vale para esta
          if (modo === "esconde") mostrar();
        }}
        onPointerLeave={() => {
          sobre.current = false;
          hov.current?.classList.remove("vis");
          esfriar();
          if (modo === "esconde") esconderDepois();
        }}
        onPointerMove={(e) => {
          if (e.pointerType !== "mouse") return;
          rumo.current.push({ x: e.clientX, y: e.clientY });
          if (rumo.current.length > 4) rumo.current.shift();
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
              Arraste para alterar a posição <span className="kbd">← → ↓</span>
            </span>
          </button>
        )}
        {modulos.map((m) => {
          if (!moduloVisivel(can, m)) return null;
          const Icon = m.icon;
          const on = atual?.modulo === m.id;
          const conteudo = (
            <>
              <Icon className="ic" weight={on ? "fill" : "regular"} />
              {nomes && <span className="dk-nome">{m.label}</span>}
              {!nomes && !m.grupos && (
                <span className="tip">
                  {m.label}
                  {m.kbd && <span className="kbd">{m.kbd}</span>}
                </span>
              )}
            </>
          );
          const props = {
            className: `dock-item ${on ? "active" : ""} ${aberto?.mod.id === m.id ? "open" : ""}`,
            "aria-label": m.label,
            "data-mod": m.id,
            onMouseEnter: (e: React.MouseEvent<HTMLElement>) => temMouse() && passarPor(m, e.currentTarget), // no toque o mouseenter simulado abriria e o toque fecharia
            onMouseLeave: () => agendarFechar(indoAoMenu(rumo.current, lado) ? ESPERA_FECHAR_AO_MENU : ESPERA_FECHAR),
            onPointerEnter: (e: React.PointerEvent<HTMLElement>) => {
              if (e.pointerType !== "mouse" || arrasto.current) return;
              hoverEm(e.currentTarget);
              aquecer();
            },
            onFocus: (e: React.FocusEvent<HTMLElement>) => temMouse() && abrir(m, e.currentTarget), // no toque o foco do toque abriria e o clique fecharia; «Início» (sem submenu) fecha o que estava aberto
            onBlur: saiuDoMenu,
            onKeyDown: (e: React.KeyboardEvent<HTMLElement>) => teclaNoModulo(e, m),
          };
          return (
            <span key={m.id} style={{ display: "contents" }}>
              {m.sep && <hr />}
              {m.grupos ? (
                <button
                  type="button"
                  {...props}
                  aria-haspopup="menu"
                  aria-expanded={aberto?.mod.id === m.id}
                  // detail 0: acionado por Enter ou Espaço, o foco entra no submenu; com o mouse ou o dedo, abre e fecha
                  onClick={(e) => (e.detail === 0 ? entrar(m, e.currentTarget) : aberto?.mod.id === m.id ? setAberto(null) : abrir(m, e.currentTarget))}
                >
                  {conteudo}
                </button>
              ) : (
                <Link to={m.to!} {...props} activeOptions={{ exact: true }}>
                  {conteudo}
                </Link>
              )}
            </span>
          );
        })}
        {vertical && (
          <button type="button" className="dock-recolher" aria-label={nomes ? "Recolher o menu" : "Expandir o menu"} onClick={alternarNomes} data-testid="dock-recolher">
            <Recolher className="ic" aria-hidden="true" />
            {nomes ? (
              <span className="dk-nome">Recolher</span>
            ) : (
              <span className="tip" aria-hidden="true">
                Expandir o menu
              </span>
            )}
          </button>
        )}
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
            onMouseEnter={manterAberto}
            onMouseLeave={() => agendarFechar()}
            onKeyDown={teclaNoMenu}
            onBlur={saiuDoMenu}
          >
            <div className="flyout-rol" role="presentation">
              <div className="flyout-h" aria-hidden="true">
                {aberto.mod.label}
              </div>
              <div className="flyout-cols" role="presentation">
                {visiveis.map((g, i) => {
                  const titulo = `fly-${aberto.mod.id}-${i}`;
                  return (
                    <div key={g.titulo ?? i} className="flyout-grupo" role="group" aria-labelledby={g.titulo ? titulo : undefined}>
                      {g.titulo && (
                        <div className="flyout-t" id={titulo} role="presentation">
                          {g.titulo}
                        </div>
                      )}
                      {g.itens.map((s) => {
                        const trava = travaDe(s); // SAAS-03: fora do plano, a entrada abre a página do serviço
                        return (
                        <Link
                          key={s.label + s.to}
                          to={trava ? "/servicos/$codigo" : s.to}
                          params={(trava ? { codigo: trava } : {}) as never}
                          search={(trava ? { tela: destinoDoItem(s) } : s.search) as never}
                          className={`flyout-it ${s === atual?.item ? "on" : ""}`}
                          role="menuitem"
                          aria-label={s.nome && trava ? `${s.nome}, ${NAO_INCLUIDO}` : s.nome}
                          title={trava ? `${nomeCompleto(s)}: ${NAO_INCLUIDO}` : s.nome ? nomeCompleto(s) : undefined}
                          aria-current={s === atual?.item ? "page" : undefined}
                          activeOptions={{ exact: true }} // senão o roteador marcaria «/vendas» junto com «/vendas/entregas»
                          onClick={() => setAberto(null)}
                        >
                          <span>{s.label}</span>
                          {s.emBreve && <span className="badge-soon">em breve</span>}
                          {trava && <Trava />}
                        </Link>
                        );
                      })}
                    </div>
                  );
                })}
              </div>
            </div>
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
