import { createPortal } from "react-dom";
import { createContext, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { msgErro } from "./api";
import { dec, diaCurto } from "./format";
import { ICONES } from "./icones";

export function Icone({ nome, tam = 18 }: { nome: string; tam?: number }) {
  return (
    <svg className="ic" style={tam === 18 ? undefined : { width: tam, height: tam }} viewBox="0 0 24 24" aria-hidden="true">
      <path d={ICONES[nome] ?? ""} />
    </svg>
  );
}

export type Tom = "ok" | "warn" | "bad" | "info" | "";
export const Chip = ({ tom = "", children, apagado }: { tom?: Tom; children: ReactNode; apagado?: boolean }) => <span className={`chip ${tom}${apagado ? " off" : ""}`}>{children}</span>;

export const tomDe = (nivel: string): Tom => ({ ok: "ok", atencao: "warn", critico: "bad", indisponivel: "", info: "info" })[nivel] as Tom;

export function Kpi({ rotulo, valor, unidade, sub, classe = "s3", meter }: { rotulo: string; valor: ReactNode; unidade?: ReactNode; sub?: ReactNode; classe?: string; meter?: { v: number; tom?: string; marca?: number } }) {
  return (
    <div className={`card kpi ${classe}`}>
      <div className="kpi-l">{rotulo}</div>
      <div className="kpi-v num">
        {valor} {unidade ? <small>{unidade}</small> : null}
      </div>
      {meter ? <Meter rotulo={rotulo} valor={meter.v} tom={meter.tom} marca={meter.marca} /> : null}
      {sub ? <div className="kpi-s">{sub}</div> : null}
    </div>
  );
}

export function Meter({ rotulo, valor, tom, marca }: { rotulo: string; valor: number; tom?: string; marca?: number }) {
  const v = Math.max(0, Math.min(100, valor));
  return (
    <div className={`meter ${tom ?? (v >= 90 ? "bad" : v >= 75 ? "warn" : "ok")}`} role="meter" aria-label={rotulo} aria-valuenow={Math.round(v)} aria-valuemin={0} aria-valuemax={100} style={{ ["--v" as string]: v / 100, ...(marca ? { ["--at" as string]: marca + "%" } : {}) }}>
      <i />
      {marca ? <u title={`Limite de alerta: ${marca}%`} /> : null}
    </div>
  );
}

export function Card({ titulo, sub, classe = "", acao, children, plano }: { titulo?: ReactNode; sub?: ReactNode; classe?: string; acao?: ReactNode; children: ReactNode; plano?: boolean }) {
  return (
    <div className={`card ${classe}`}>
      {titulo ? (
        <div className="card-h">
          <h2>
            {titulo}
            {sub ? <small>{sub}</small> : null}
          </h2>
          {acao}
        </div>
      ) : null}
      <div className={`card-b${plano ? " flush" : ""}`}>{children}</div>
    </div>
  );
}

export const Vazio = ({ titulo, texto, children }: { titulo: string; texto: string; children?: ReactNode }) => (
  <div className="empty">
    <b>{titulo}</b>
    <p>{texto}</p>
    {children}
  </div>
);

export function ErroCaixa({ erro, tentar }: { erro: unknown; tentar?: () => void }) {
  const msg = msgErro(erro, "Não foi possível carregar. Verifique a conexão.");
  return (
    <div className="err-box" role="alert">
      <Icone nome="alert" />
      <span>{msg}</span>
      {tentar ? (
        <button type="button" className="btn sm" onClick={tentar}>
          Tentar novamente
        </button>
      ) : null}
    </div>
  );
}

export function Esqueleto({ linhas = 3 }: { linhas?: number }) {
  return (
    <div style={{ display: "grid", gap: 10 }} aria-busy="true" aria-label="Carregando">
      {Array.from({ length: linhas }, (_, i) => (
        <div key={i} className="sk-line" style={{ width: `${90 - i * 12}%` }} />
      ))}
    </div>
  );
}

// ---------- carga de dados ----------

export type Carga<T> = { dados?: T; erro?: unknown; carregando: boolean; recarregar: () => void };

/** Carrega ao montar e quando as dependências mudam; atualiza sozinho a cada `cadaMs` com a aba visível. */
export function useCarga<T>(fn: () => Promise<T>, deps: unknown[], cadaMs = 0): Carga<T> {
  const [estado, setEstado] = useState<{ dados?: T; erro?: unknown; carregando: boolean }>({ carregando: true });
  const seq = useRef(0);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const carregar = useCallback((silencioso: boolean) => {
    const n = ++seq.current;
    if (!silencioso) setEstado((e) => ({ dados: e.dados, carregando: true }));
    fnRef.current().then(
      (dados) => n === seq.current && setEstado({ dados, carregando: false }),
      (erro) => n === seq.current && setEstado((e) => ({ dados: silencioso ? e.dados : undefined, erro, carregando: false })),
    );
  }, []);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => carregar(false), deps);
  useEffect(() => {
    if (!cadaMs) return;
    const t = setInterval(() => document.visibilityState === "visible" && carregar(true), cadaMs);
    return () => clearInterval(t);
  }, [cadaMs, carregar]);
  return { ...estado, recarregar: () => carregar(false) };
}

export function Estado<T>({ c, children, linhas }: { c: Carga<T>; children: (d: T) => ReactNode; linhas?: number }) {
  if (c.erro && !c.dados) return <ErroCaixa erro={c.erro} tentar={c.recarregar} />;
  if (!c.dados) return <Esqueleto linhas={linhas} />;
  return <>{children(c.dados)}</>;
}

// ---------- gráficos ----------

type Serie = { nome: string; cor: string; v: number[] };

function useLargura<T extends HTMLElement>(): [React.RefObject<T | null>, number] {
  const ref = useRef<T>(null);
  const [w, setW] = useState(0);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    setW(el.clientWidth);
    const ro = new ResizeObserver(() => setW(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, w];
}

/** Barras, barras empilhadas ou linhas, em SVG com a largura real. Cores pelas variáveis do tema. */
export function Grafico({ tipo, rotulos, series, altura = 190, unidade = "", max }: { tipo: "bar" | "line" | "stack"; rotulos: string[]; series: Serie[]; altura?: number; unidade?: string; max?: number }) {
  const [ref, W] = useLargura<HTMLDivElement>();
  const n = rotulos.length;
  const resumo = series.map((s) => `${s.nome}: mínimo ${dec(Math.min(...s.v, 0))}${unidade}, máximo ${dec(Math.max(...s.v, 0))}${unidade}, último ${dec(s.v[s.v.length - 1] ?? 0)}${unidade}`).join("; ");
  let corpo: ReactNode = null;
  if (W > 0 && n > 0) {
    const pl = 40, pr = 6, pt = 8, pb = 22, iw = W - pl - pr, ih = altura - pt - pb;
    const totais = rotulos.map((_, i) => series.reduce((a, s) => a + (s.v[i] ?? 0), 0));
    let mx = max ?? Math.max(...(tipo === "stack" ? totais : series.flatMap((s) => s.v)), 0);
    if (mx <= 0) mx = 4;
    const passo = Math.pow(10, Math.floor(Math.log10(mx / 4 || 1)));
    const bonito = [1, 2, 2.5, 5, 10].map((k) => k * passo).find((k) => k * 4 >= mx) || passo * 10;
    mx = max ?? bonito * 4;
    const y = (v: number) => pt + ih - (v / mx) * ih;
    const x = (i: number) => pl + (tipo === "line" ? (n > 1 ? (i / (n - 1)) * iw : iw / 2) : ((i + 0.5) / n) * iw);
    const cada = Math.max(1, Math.ceil(n / Math.max(2, Math.floor(iw / 56))));
    const bw = Math.max(3, Math.min(26, (iw / n) * 0.66));
    corpo = (
      <svg width={W} height={altura} role="img" aria-label={resumo}>
        {[0, 1, 2, 3, 4].map((k) => (
          <g key={k}>
            <line className="gl" x1={pl} x2={W - pr} y1={y((mx / 4) * k)} y2={y((mx / 4) * k)} />
            <text className="ax" x={pl - 6} y={y((mx / 4) * k) + 4} textAnchor="end">
              {dec((mx / 4) * k)}
            </text>
          </g>
        ))}
        {rotulos.map((l, i) => (i % cada === 0 || (i === n - 1 && (n - 1) % cada > cada / 2) ? (
          <text key={i} className="ax" x={x(i)} y={altura - 5} textAnchor="middle">
            {l}
          </text>
        ) : null))}
        {tipo === "line"
          ? series.map((s) => (
              <g key={s.nome}>
                <polyline points={s.v.map((v, i) => `${x(i).toFixed(1)},${y(v).toFixed(1)}`).join(" ")} fill="none" style={{ stroke: `var(${s.cor})` }} strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
                {s.v.length ? <circle cx={x(s.v.length - 1)} cy={y(s.v[s.v.length - 1])} r={3.5} style={{ fill: `var(${s.cor})` }} /> : null}
              </g>
            ))
          : rotulos.map((_, i) => {
              let acc = 0;
              return series.map((s, k) => {
                const v = s.v[i] ?? 0;
                const h = Math.max(0, (v / mx) * ih - (tipo === "stack" && k ? 1 : 0));
                const r = (
                  <rect key={`${i}-${k}`} x={x(i) - bw / 2} y={y(acc + v)} width={bw} height={h} rx={tipo === "stack" ? 1 : 3} style={{ fill: `var(${s.cor})` }}>
                    <title>{`${rotulos[i]} · ${s.nome}: ${dec(v)}${unidade}`}</title>
                  </rect>
                );
                acc += v;
                return r;
              });
            })}
      </svg>
    );
  }
  return (
    <div className="chart" ref={ref} style={{ minHeight: altura }}>
      {series.length > 1 && tipo !== "stack" ? (
        <div className="legend">
          {series.map((s) => (
            <span key={s.nome}>
              <i style={{ background: `var(${s.cor})` }} />
              {s.nome}
            </span>
          ))}
        </div>
      ) : null}
      {corpo}
    </div>
  );
}

export const rotulosDias = (ymds: string[]) => ymds.map(diaCurto);

export function Spark({ valores, cor = "--c1" }: { valores: number[]; cor?: string }) {
  if (valores.length < 2) return null;
  const mn = Math.min(...valores), mx = Math.max(...valores), r = mx - mn || 1;
  const pts = valores.map((v, i) => `${((i / (valores.length - 1)) * 100).toFixed(1)},${(26 - ((v - mn) / r) * 24).toFixed(1)}`).join(" ");
  return (
    <svg className="spark" viewBox="0 0 100 28" preserveAspectRatio="none" style={{ color: `var(${cor})` }} aria-hidden="true">
      <polygon points={`0,28 ${pts} 100,28`} fill="currentColor" opacity=".1" />
      <polyline points={pts} fill="none" stroke="currentColor" strokeWidth="1.8" vectorEffect="non-scaling-stroke" strokeLinejoin="round" />
    </svg>
  );
}

export function Barra({ rotulo, v, max, texto, cor = "" }: { rotulo: string; v: number; max: number; texto: string; cor?: string }) {
  return (
    <div className="brow">
      <span title={rotulo}>{rotulo}</span>
      <span className="t" role="img" aria-label={`${rotulo}: ${texto}`}>
        <i className={cor} style={{ ["--v" as string]: Math.min(1, max > 0 ? v / max : 0) }} />
      </span>
      <span className="n">{texto}</span>
    </div>
  );
}

// ---------- gaveta, modal e aviso ----------

const FOCAVEIS = 'button:not([disabled]), [href], input, select, textarea, [tabindex="0"]';

function prenderFoco(caixa: HTMLElement, e: React.KeyboardEvent) {
  if (e.key !== "Tab") return;
  const f = [...caixa.querySelectorAll<HTMLElement>(FOCAVEIS)].filter((x) => x.offsetParent !== null || x === document.activeElement);
  if (!f.length) return;
  const a = f[0], z = f[f.length - 1];
  if (e.shiftKey && document.activeElement === a) {
    e.preventDefault();
    z.focus();
  } else if (!e.shiftKey && document.activeElement === z) {
    e.preventDefault();
    a.focus();
  }
}

// Um ouvinte só, registrado na importação, antes do roteador da casca: registrado depois dele, a casca trocava de tela e desmontava a
// janela antes de a guarda rodar. Responde a janela mais recente que tiver dados digitados.
const guardasDeEndereco = new Set<(e: HashChangeEvent) => boolean>();
window.addEventListener("hashchange", (e) => {
  if ([...guardasDeEndereco].reverse().some((guarda) => guarda(e))) e.stopImmediatePropagation();
}, true);

/**
 * Camada flutuante (gaveta ou modal): foco preso, Esc fecha, devolve o foco a quem abriu. Com `guardar`, depois de a pessoa digitar ou
 * marcar algo, o Esc, o fundo e os botões `data-cancelar` perguntam antes de fechar; quem salva chama `fechar` direto e não é perguntado.
 * Botão que muda o formulário sem digitação leva `data-altera`. Quem tem campos salvos sem fechar (notas da empresa) informa `pendente`,
 * que vale no lugar do que já foi digitado.
 */
export function Camada({ aberta, fechar, tipo, titulo, children, rotuloId, larga, guardar, pendente }: { aberta: boolean; fechar: () => void; tipo: "drawer" | "modal"; titulo?: string; children: ReactNode; rotuloId: string; larga?: boolean; guardar?: boolean; pendente?: boolean }) {
  const caixa = useRef<HTMLElement>(null);
  const origem = useRef<HTMLElement | null>(null);
  useLayoutEffect(() => {
    if (!aberta) return;
    origem.current = document.activeElement as HTMLElement | null;
    // Esc já precisa alcançar a camada no primeiro quadro, inclusive quando não há avisos.
    (caixa.current?.querySelector<HTMLElement>("[data-foco]") ?? caixa.current)?.focus({ preventScroll: true });
    return () => {
      origem.current?.focus?.();
    };
  }, [aberta]);
  // O botão que tinha o foco sumiu (ex.: «Marcar todos como lidos» some depois de usado): o foco cairia no <body> e o Esc, que mora
  // na própria camada, deixaria de fechá-la. Devolve o foco à camada.
  useEffect(() => {
    const el = caixa.current;
    if (!aberta || !el) return;
    const olho = new MutationObserver(() => {
      const ativo = document.activeElement;
      if (!ativo || ativo === document.body) el.focus();
    });
    olho.observe(el, { childList: true, subtree: true });
    return () => olho.disconnect();
  }, [aberta]);
  const digitado = useRef(false);
  const pendenteRef = useRef(pendente);
  pendenteRef.current = pendente;
  const temDados = () => pendenteRef.current ?? digitado.current;
  const antesDaPergunta = useRef<HTMLElement | null>(null);
  const [perguntando, setPerguntando] = useState(false);
  // o endereço para onde o botão voltar ia quando a janela perguntou
  const destino = useRef("");
  useEffect(() => {
    digitado.current = false;
    destino.current = "";
    setPerguntando(false);
  }, [aberta]);
  // botão voltar (ou outro endereço) com dados digitados: o endereço fica, e a pergunta decide
  useEffect(() => {
    if (!aberta || !guardar) return;
    const voltar = (e: HashChangeEvent) => {
      if (!temDados()) return false;
      destino.current = new URL(e.newURL).hash;
      history.pushState(history.state, "", e.oldURL);
      antesDaPergunta.current = document.activeElement as HTMLElement | null;
      setPerguntando(true);
      return true;
    };
    guardasDeEndereco.add(voltar);
    return () => { guardasDeEndereco.delete(voltar); };
  }, [aberta, guardar]);
  const descartar = () => {
    digitado.current = false;
    fechar();
    if (destino.current) location.hash = destino.current;
  };
  const continuar = () => {
    destino.current = "";
    setPerguntando(false);
    antesDaPergunta.current?.focus();
  };
  const pedirFechar = () => {
    if (perguntando) return continuar();
    if (!guardar || !temDados()) return fechar();
    antesDaPergunta.current = document.activeElement as HTMLElement | null;
    setPerguntando(true);
  };
  // os eventos sobem pela árvore do React mesmo de outra janela (portal): só conta o que está dentro desta
  const daqui = (e: React.SyntheticEvent) => !!caixa.current?.contains(e.target as Node);
  const teclas = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.stopPropagation();
      pedirFechar();
    } else if (caixa.current) prenderFoco(caixa.current, e);
  };
  const El = tipo === "drawer" ? "aside" : "div";
  // no <body>: um ancestral animado (transform) viraria o bloco de referência do `position: fixed` e a gaveta fechada alargaria a página
  return createPortal(
    <>
      <div className={`scrim${tipo === "modal" ? " m" : ""}${aberta ? " on" : ""}`} onClick={pedirFechar} aria-hidden="true" />
      <El ref={caixa as never} className={`${tipo}${larga ? " wide" : ""}${aberta ? " on" : ""}`} role="dialog" aria-modal="true" aria-labelledby={rotuloId} aria-hidden={!aberta} tabIndex={-1} onKeyDown={teclas} title={titulo}
        onChangeCapture={(e: React.FormEvent) => { if (daqui(e)) digitado.current = true; }}
        onClickCapture={(e: React.MouseEvent) => {
          if (daqui(e) && (e.target as Element).closest("[data-altera]")) digitado.current = true;
          if (!guardar || !temDados() || !daqui(e) || !(e.target as Element).closest("[data-cancelar]")) return;
          e.preventDefault();
          e.stopPropagation();
          pedirFechar();
        }}>
        {aberta ? children : null}
        {aberta && perguntando ? (
          <div className="descarte" role="alertdialog" aria-labelledby={`${rotuloId}-descarte`}>
            <b id={`${rotuloId}-descarte`}>Descartar o que foi preenchido?</b>
            <div className="foot">
              <button type="button" className="btn" autoFocus onClick={continuar}>Continuar preenchendo</button>
              <button type="button" className="btn danger" onClick={descartar}>Descartar</button>
            </div>
          </div>
        ) : null}
      </El>
    </>,
    document.body,
  );
}

type ToastFn = (t: string) => void;
const ToastCtx = createContext<ToastFn>(() => {});
export const useToast = () => useContext(ToastCtx);

export function ToastProvider({ children }: { children: ReactNode }) {
  const [msg, setMsg] = useState("");
  const [on, setOn] = useState(false);
  const t = useRef<number>(0);
  const mostrar = useCallback((m: string) => {
    setMsg(m);
    setOn(true);
    clearTimeout(t.current);
    t.current = window.setTimeout(() => setOn(false), 3200);
  }, []);
  return (
    <ToastCtx.Provider value={mostrar}>
      {children}
      <div className={`toast${on ? " on" : ""}`} role="status" aria-live="polite">
        {msg}
      </div>
    </ToastCtx.Provider>
  );
}

/** Valor que só muda depois de `ms` sem novas alterações (busca no servidor sem uma consulta por tecla). */
export function useDebounce<T>(valor: T, ms = 250): T {
  const [v, setV] = useState(valor);
  useEffect(() => {
    const t = setTimeout(() => setV(valor), ms);
    return () => clearTimeout(t);
  }, [valor, ms]);
  return v;
}
