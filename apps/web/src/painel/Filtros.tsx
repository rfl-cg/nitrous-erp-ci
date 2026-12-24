import { reduzMovimento } from "../lib/midia";
import { CaretDown, Storefront } from "@phosphor-icons/react";
import { useLayoutEffect, useRef } from "react";
import { Popover } from "../ui/ui";
import { COMPARACOES, PERIODOS } from "./periodo";
import type { Comparacao } from "./tipos";

export type EstadoFiltros = { periodo: string; de: string; ate: string; comparar: Comparacao; lojas: string[] };
type Loja = { id: string; nome: string };

/**
 * Pílula que desliza até o período escolhido (FLIP: grava posição e largura finais e anima só `transform`, com
 * --ease-in-out). Sem ela (antes da primeira medida), o botão marcado tem o próprio fundo.
 */
function usePilula(grupo: React.RefObject<HTMLDivElement | null>, chave: string) {
  const antes = useRef<{ x: number; w: number } | null>(null);
  useLayoutEffect(() => {
    const g = grupo.current, p = g?.querySelector<HTMLElement>(".pn-pilula");
    if (!g || !p) return;
    const pos = (animar: boolean) => {
      const b = g.querySelector<HTMLElement>('button[aria-pressed="true"]');
      if (!b || !b.offsetWidth) { g.classList.remove("com-pilula"); antes.current = null; return; }
      const x = b.offsetLeft, w = b.offsetWidth, a = antes.current;
      p.style.width = `${w}px`;
      p.style.transform = `translateX(${x}px)`;
      g.classList.add("com-pilula");
      if (animar && a && (a.x !== x || a.w !== w) && !reduzMovimento()) {
        p.animate([{ transform: `translateX(${a.x}px) scaleX(${a.w / w})` }, { transform: `translateX(${x}px)` }], { duration: 240, easing: "cubic-bezier(.77,0,.175,1)" });
      }
      antes.current = { x, w };
    };
    pos(true);
    const ro = new ResizeObserver(() => pos(false));
    ro.observe(g);
    return () => ro.disconnect();
  }, [grupo, chave]);
}

/** Filtros globais: período, comparação e lojas. Valem para todos os widgets (cada um pode sobrescrever o período). */
export function Filtros({ f, onChange, lojas, soSuas }: { f: EstadoFiltros; onChange: (p: Partial<EstadoFiltros>) => void; lojas: Loja[]; soSuas: boolean }) {
  const todas = f.lojas.length === 0 || f.lojas.length === lojas.length;
  const rotuloLojas = todas ? "Todas as lojas" : lojas.filter((l) => f.lojas.includes(l.id)).map((l) => l.nome).join(", ");
  const alternar = (id: string) => {
    const atuais = f.lojas.length ? f.lojas : lojas.map((l) => l.id);
    const novo = atuais.includes(id) ? atuais.filter((x) => x !== id) : [...atuais, id];
    if (novo.length === 0) return; // sempre pelo menos uma loja
    onChange({ lojas: novo.length === lojas.length ? [] : novo });
  };
  const seg = useRef<HTMLDivElement>(null);
  usePilula(seg, f.periodo);
  return (
    <section className="pn-filtros" aria-label="Filtros do painel">
      <div ref={seg} className="pn-seg per" role="group" aria-label="Período">
        <span className="pn-pilula" aria-hidden="true" />
        {PERIODOS.map((p) => <button key={p.id} type="button" aria-pressed={f.periodo === p.id} onClick={() => onChange({ periodo: p.id })}>{p.rotulo}</button>)}
      </div>
      <select className="pn-sel pn-per-sel" aria-label="Período" value={f.periodo} onChange={(e) => onChange({ periodo: e.target.value })}>
        {PERIODOS.map((p) => <option key={p.id} value={p.id}>{p.rotulo}</option>)}
      </select>
      {f.periodo === "custom" && (
        <span className="pn-lbl">
          <input className="pn-date" type="date" aria-label="De" value={f.de} max={f.ate} onChange={(e) => e.target.value && onChange({ de: e.target.value })} />
          até
          <input className="pn-date" type="date" aria-label="Até" value={f.ate} min={f.de} onChange={(e) => e.target.value && onChange({ ate: e.target.value })} />
        </span>
      )}
      <span className="pn-esp" />
      <label className="pn-lbl">Comparar com
        <select className="pn-sel" value={f.comparar} onChange={(e) => onChange({ comparar: e.target.value as Comparacao })}>
          {COMPARACOES.map((c) => <option key={c.id} value={c.id}>{c.rotulo}</option>)}
        </select>
      </label>
      {lojas.length > 1 && (
        <Popover align="right" trigger={({ open, toggle, ref }) => (
          <button ref={ref} type="button" className="btn" aria-expanded={open} onClick={toggle}><Storefront className="ic" />{rotuloLojas}<CaretDown className="ic" /></button>
        )}>
          {() => (
            <div className="pn-lojas-pop" role="group" aria-label="Lojas">
              {lojas.map((l) => <label key={l.id}><input type="checkbox" checked={todas || f.lojas.includes(l.id)} onChange={() => alternar(l.id)} />{l.nome}</label>)}
            </div>
          )}
        </Popover>
      )}
      {soSuas && <span className="pn-chip">Somente as suas vendas</span>}
    </section>
  );
}
