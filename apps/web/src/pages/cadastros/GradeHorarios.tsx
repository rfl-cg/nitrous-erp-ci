import { useMedia, vibrar } from "../../lib/midia";
import { NOMES_DIA_SEMANA, NOMES_DIA_SEMANA_CURTO, ORDEM_ISO, capitalizar } from "../../lib/datas";
import { CaretDown, CaretUp, Bell, SignOut, WifiSlash } from "@phosphor-icons/react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Switch } from "../../ui/ui";
import "./grade-horarios.css";
import { virgula } from "../../lib/numeros";

/**
 * Horários de acesso em grade de meia hora (YT-11): 7 dias × 48 faixas, em uma cadeia de 336 caracteres «0»/«1»
 * (posição = dia*48 + faixa; dia 0 = domingo; faixa 0 = 00:00 às 00:29). Mesmo formato da API (`grade_horario`).
 * Prévia aprovada: design/horarios-grade-preview.html (grade de meia hora por decisão do Rafael, 29/11/2026).
 */
export const FAIXAS = 48;
export const GRADE_TOTAL = 7 * FAIXAS;
export const GRADE_SEMPRE = "1".repeat(GRADE_TOTAL);
const DIAS = NOMES_DIA_SEMANA_CURTO.map(capitalizar);
const NOMES = NOMES_DIA_SEMANA.map(capitalizar);
const ORDEM = ORDEM_ISO;
const hm = (f: number) => `${String(Math.floor(f / 2)).padStart(2, "0")}:${f % 2 ? "30" : "00"}`;
const madrugada = (f: number) => f < 12 || f >= 44; // antes das 06:00 e depois das 22:00

const monta = (fn: (d: number, f: number) => boolean) => Array.from({ length: GRADE_TOTAL }, (_, i) => (fn(Math.floor(i / FAIXAS), i % FAIXAS) ? "1" : "0")).join("");
export const PRESETS: [string, string, () => string][] = [
  ["comercial", "Comercial", () => monta((d, f) => (d >= 1 && d <= 5 && ((f >= 16 && f < 24) || (f >= 26 && f < 36))) || (d === 6 && f >= 16 && f < 24))],
  ["segsab", "Seg a sáb, 8h às 18h", () => monta((d, f) => d >= 1 && d <= 6 && f >= 16 && f < 36)],
  ["sempre", "Sempre", () => GRADE_SEMPRE],
  ["limpar", "Limpar", () => "0".repeat(GRADE_TOTAL)],
];

/** Faixas de um dia como «08:00 às 12:00 e 13:00 às 18:00». */
const faixasDoDia = (g: string, d: number) => {
  const r: string[] = [];
  let ini = -1;
  for (let f = 0; f <= FAIXAS; f++) {
    const on = f < FAIXAS && g[d * FAIXAS + f] === "1";
    if (on && ini < 0) ini = f;
    if (!on && ini >= 0) {
      r.push(`${hm(ini)} às ${f === FAIXAS ? "24:00" : hm(f)}`);
      ini = -1;
    }
  }
  return r.join(" e ");
};

/** Resumo em texto: dias vizinhos com as mesmas faixas se juntam («Seg a sex»). Serve à ficha e à revisão do assistente. */
export function resumoGrade(g: string): { titulo: string; linhas: [string, string][] } {
  const horas = [...g].filter((c) => c === "1").length / 2;
  const linhas: [string, string][] = [];
  for (let i = 0; i < 7; ) {
    const f = faixasDoDia(g, ORDEM[i]);
    let j = i;
    while (j + 1 < 7 && faixasDoDia(g, ORDEM[j + 1]) === f) j++;
    linhas.push([i === j ? DIAS[ORDEM[i]] : `${DIAS[ORDEM[i]]} a ${DIAS[ORDEM[j]].toLowerCase()}`, f || "sem acesso"]);
    i = j + 1;
  }
  const n = virgula(String(horas));
  return { titulo: horas === 0 ? "Nenhuma hora marcada" : horas === 168 ? "Acesso a qualquer hora, todos os dias" : `${n} ${horas === 1 ? "hora" : "horas"} por semana`, linhas };
}

export const resumoGradeTexto = (g: string) => {
  const r = resumoGrade(g);
  return r.titulo.startsWith("Nenhuma") || r.titulo.startsWith("Acesso a qualquer") ? r.titulo : r.linhas.filter(([, t]) => t !== "sem acesso").map(([d, t]) => `${d}: ${t}`).join("; ");
};

const useVertical = () => useMedia("(max-width: 1023px), (hover: none) and (pointer: coarse)");

type Props = { value: string; onChange: (g: string) => void; encerrar?: boolean; onEncerrar?: (v: boolean) => void; nome?: string; disabled?: boolean; erro?: string };

export function GradeHorarios({ value, onChange, encerrar, onEncerrar, nome, disabled, erro }: Props) {
  const vertical = useVertical();
  const [mostraMad, setMostraMad] = useState(false);
  const grade = value && value.length === GRADE_TOTAL ? value : GRADE_SEMPRE;
  const ref = useRef(grade);
  ref.current = grade;
  const gridRef = useRef<HTMLDivElement>(null);
  const [foco, setFoco] = useState<[number, number]>([1, 16]);
  const arrasto = useRef<{ modo: boolean; pronto: boolean } | null>(null);

  const temMad = useMemo(() => [...grade].some((c, i) => c === "1" && madrugada(i % FAIXAS)), [grade]);
  const fixa = temMad;
  const mostrar = !vertical || mostraMad || fixa;

  const aplica = useCallback((chaves: [number, number][], on: boolean) => {
    const a = ref.current.split("");
    let mudou = false;
    for (const [d, f] of chaves) {
      const i = d * FAIXAS + f;
      const v = on ? "1" : "0";
      if (a[i] !== v) {
        a[i] = v;
        mudou = true;
      }
    }
    if (mudou) {
      ref.current = a.join("");
      onChange(ref.current);
    }
  }, [onChange]);

  const celulaEm = (x: number, y: number): [number, number] | null => {
    const el = document.elementFromPoint(x, y)?.closest<HTMLElement>("[data-d]");
    return el && gridRef.current?.contains(el) ? [Number(el.dataset.d), Number(el.dataset.f)] : null;
  };

  // Toque: depois do «segurar», o dedo pinta e a página não rola (touchmove precisa de listener não passivo).
  useEffect(() => {
    const el = gridRef.current;
    if (!el) return;
    const f = (e: TouchEvent) => {
      if (arrasto.current?.pronto) e.preventDefault();
    };
    el.addEventListener("touchmove", f, { passive: false });
    return () => el.removeEventListener("touchmove", f);
  }, []);

  const onDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (disabled || e.button > 0) return;
    const el = (e.target as HTMLElement).closest<HTMLElement>("[data-d]");
    if (!el) return;
    const d = Number(el.dataset.d), f = Number(el.dataset.f);
    const modo = ref.current[d * FAIXAS + f] !== "1";
    setFoco([d, f]);
    const x0 = e.clientX, y0 = e.clientY, mouse = e.pointerType === "mouse";
    const est = { modo, pronto: mouse };
    arrasto.current = est;
    let hold: ReturnType<typeof setTimeout> | undefined;
    if (mouse) aplica([[d, f]], modo);
    else
      hold = setTimeout(() => {
        est.pronto = true;
        aplica([[d, f]], modo);
        vibrar("toque");
      }, 250);
    const mv = (ev: PointerEvent) => {
      if (!est.pronto) {
        if (Math.hypot(ev.clientX - x0, ev.clientY - y0) > 8) fim();
        return;
      }
      const c = celulaEm(ev.clientX, ev.clientY);
      if (c) aplica([c], modo);
    };
    const fim = (ev?: PointerEvent) => {
      clearTimeout(hold);
      window.removeEventListener("pointermove", mv);
      window.removeEventListener("pointerup", fim);
      window.removeEventListener("pointercancel", fim);
      if (ev?.type === "pointerup" && !est.pronto) aplica([[d, f]], modo); // toque curto: marca uma faixa
      arrasto.current = null;
    };
    window.addEventListener("pointermove", mv);
    window.addEventListener("pointerup", fim);
    window.addEventListener("pointercancel", fim);
  };

  const linha = (d: number) => Array.from({ length: FAIXAS }, (_, f) => [d, f] as [number, number]);
  const coluna = (f: number) => Array.from({ length: 7 }, (_, d) => [d, f] as [number, number]);
  const alterna = (cs: [number, number][]) => aplica(cs, !cs.every(([d, f]) => ref.current[d * FAIXAS + f] === "1"));

  const onKey = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (disabled || !(e.target as HTMLElement).closest("[data-d]")) return;
    const [d, f] = foco;
    const passo: Record<string, [number, number]> = vertical
      ? { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }
      : { ArrowLeft: [0, -1], ArrowRight: [0, 1], ArrowUp: [-1, 0], ArrowDown: [1, 0] };
    if (e.key === " " || e.key === "Enter") {
      e.preventDefault();
      aplica([[d, f]], ref.current[d * FAIXAS + f] !== "1");
      return;
    }
    if (!e.ctrlKey && !e.metaKey && !e.altKey && (e.key === "d" || e.key === "D")) { // dia inteiro
      e.preventDefault();
      alterna(linha(d));
      return;
    }
    if (!e.ctrlKey && !e.metaKey && !e.altKey && (e.key === "h" || e.key === "H")) { // a hora cheia (duas faixas) em todos os dias
      e.preventDefault();
      const h = f - (f % 2);
      alterna([...coluna(h), ...coluna(h + 1)]);
      return;
    }
    const p = passo[e.key];
    if (!p) return;
    e.preventDefault();
    const nd = Math.min(6, Math.max(0, d + p[0])), nf = Math.min(FAIXAS - 1, Math.max(0, f + p[1]));
    if (e.shiftKey) aplica([[d, f], [nd, nf]], ref.current[d * FAIXAS + f] === "1"); // Shift + seta pinta com o estado da faixa de partida
    setFoco([nd, nf]);
    requestAnimationFrame(() => gridRef.current?.querySelector<HTMLElement>(`[data-d="${nd}"][data-f="${nf}"]`)?.focus());
  };

  // Cabeçalhos (dia e hora): clicáveis (mouse e toque), mas fora da ordem de Tab (só uma faixa da grade recebe o foco).
  // Pelo teclado, as teclas «D» (dia inteiro) e «H» (hora cheia) na faixa focada fazem o mesmo.
  const cab = (key: string, papel: "rowheader" | "columnheader", cls: string, rotulo: string, cs: [number, number][], texto: string, extra?: React.CSSProperties, title?: string) => (
    <div key={key} role={papel} className={cls} tabIndex={-1} aria-label={rotulo} title={title} style={extra} aria-disabled={disabled || undefined}
      onClick={() => !disabled && alterna(cs)}>{texto}</div>
  );
  const linhaGrade = (key: string, filhos: React.ReactNode) => <div key={key} role="row" className="gh-row">{filhos}</div>;

  const cel = (d: number, f: number) => {
    const on = grade[d * FAIXAS + f] === "1";
    return (
      <div key={`${d}-${f}`} role="gridcell" className={`gh-c${on ? " on" : ""}${madrugada(f) ? " noite" : ""}${f % 2 === 0 ? " hora" : ""}`} data-d={d} data-f={f}
        aria-selected={on} aria-label={`${NOMES[d]}, ${hm(f)} às ${hm(f + 1)}`} tabIndex={foco[0] === d && foco[1] === f ? 0 : -1} aria-disabled={disabled || undefined} />
    );
  };

  const faixasVisiveis = Array.from({ length: FAIXAS }, (_, f) => f).filter((f) => mostrar || !madrugada(f));
  const res = resumoGrade(grade);

  return (
    <div className="gh">
      {erro && <small className="err">{erro}</small>}
      <div className="gh-presets">
        <span className="lb">Atalhos</span>
        {PRESETS.map(([k, l, fn]) => (
          <button key={k} type="button" className="btn sm" data-preset={k} disabled={disabled} onClick={() => onChange(fn())}>{l}</button>
        ))}
      </div>
      {vertical && !fixa && (
        <button type="button" className="btn sm ghost gh-mad" onClick={() => setMostraMad((v) => !v)}>
          {mostrar ? <CaretUp className="ic" /> : <CaretDown className="ic" />}
          {mostrar ? "Esconder 00:00–05:59 e 22:00–23:59" : "Mostrar 00:00–05:59 e 22:00–23:59"}
        </button>
      )}
      <div ref={gridRef} className={`gh-grade ${vertical ? "v" : "h"}`} role="grid" aria-label="Horários de acesso: dias e meias horas" onPointerDown={onDown} onKeyDown={onKey}
        style={vertical ? undefined : ({ "--gh-n": FAIXAS } as React.CSSProperties)}>
        {vertical ? (
          <>
            {linhaGrade("cab", [
              <span key="canto" role="columnheader" aria-label="Hora" className="gh-canto" />,
              ...DIAS.map((n, d) => cab(n, "columnheader", "gh-dd", `Marcar ${NOMES[d].toLowerCase()} inteiro`, linha(d), n)),
            ])}
            {faixasVisiveis.map((f) => linhaGrade(`r${f}`, [
              // o cabeçalho da hora ocupa as duas meias horas (alvo de 44 px no toque)
              ...(f % 2 === 0 ? [cab(`h${f}`, "rowheader", "gh-hh", `Marcar ${hm(f)} e ${hm(f + 1)} em todos os dias`, [...coluna(f), ...coluna(f + 1)], hm(f), { gridRow: "span 2" })] : []),
              ...DIAS.map((_, d) => cel(d, f)),
            ]))}
          </>
        ) : (
          <>
            {linhaGrade("cab", [
              <span key="canto" role="columnheader" aria-label="Dia" className="gh-canto" />,
              ...Array.from({ length: 24 }, (_, h) => cab(`h${h}`, "columnheader", "gh-hh", `Marcar ${hm(h * 2)} e ${hm(h * 2 + 1)} em todos os dias`, [...coluna(h * 2), ...coluna(h * 2 + 1)], String(h), { gridColumn: "span 2" })),
            ])}
            {DIAS.map((n, d) => linhaGrade(`d${d}`, [
              cab(`d${d}`, "rowheader", "gh-dd", `Marcar ${NOMES[d].toLowerCase()} inteiro`, linha(d), n, undefined, `Marcar ${NOMES[d].toLowerCase()} inteiro`),
              ...Array.from({ length: FAIXAS }, (_, f) => cel(d, f)),
            ]))}
          </>
        )}
      </div>
      <p className="gh-dica muted">
        {vertical ? "Toque para marcar uma faixa. Segure e arraste para pintar várias. Toque no dia ou na hora para marcar a linha ou a coluna inteira." : "Clique e arraste para marcar ou desmarcar. Clique no dia ou na hora para marcar a linha ou a coluna inteira. Pelo teclado: setas, espaço, Shift + seta, «D» para o dia inteiro e «H» para a hora cheia."}
      </p>
      <div className="gh-leg">
        <span><i className="on" />Pode acessar</span>
        <span><i />Acesso negado</span>
        <span className="muted">Cada quadrado é meia hora: «08:30» vale das 08:30 às 08:59. Fuso: o da empresa (horário de Brasília).</span>
      </div>
      {res.titulo.startsWith("Nenhuma") && (
        <div className="alert warn" role="alert" data-testid="gh-vazio"><div><b>Nenhuma hora marcada.</b> {nome ? `${nome} não entra` : "A pessoa não entra"} em nenhum dia. Marque as horas de trabalho ou use «Sempre».</div></div>
      )}
      <div className="gh-resumo" aria-live="polite" data-testid="gh-resumo">
        <b>{res.titulo}</b>
        {!res.titulo.startsWith("Nenhuma") && !res.titulo.startsWith("Acesso a qualquer") && (
          <div className="dl">{res.linhas.map(([a, b]) => <span key={a} style={{ display: "contents" }}><span>{a}</span><span>{b}</span></span>)}</div>
        )}
      </div>
      {onEncerrar && <div className="gh-enc">
        <div className="gh-enc-l">
          <b>Encerrar sessões fora do horário</b>
          <small>No fim do horário, a pessoa sai do sistema em todos os aparelhos e precisa entrar de novo no próximo horário.</small>
        </div>
        <Switch checked={!!encerrar} onChange={onEncerrar} label="Encerrar sessões fora do horário" />
        {encerrar ? (
          <div className="gh-enc-sub">
            <span><Bell className="ic" /> Aviso na tela 10 minutos antes do fim do horário.</span>
            <span><SignOut className="ic" /> No fim do horário, todas as sessões abertas da pessoa são encerradas.</span>
            <span><WifiSlash className="ic" /> No Modo vendedor sem sinal, a sessão é encerrada quando o sinal volta; o que ela salvou no aparelho continua guardado para enviar.</span>
          </div>
        ) : (
          <p className="muted gh-enc-off">Desligado: a sessão continua aberta, mas cada ação fora do horário é recusada com «Seu acesso não é permitido neste dia ou horário».</p>
        )}
      </div>}
    </div>
  );
}
