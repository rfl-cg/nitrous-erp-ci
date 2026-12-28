import { inteiroDoTexto } from "../lib/format";
import { InputInteiro } from "../ui/ui";
import { Camada } from "./Camada";
import { opcao } from "./adaptar";
import { PERIODOS, faixa } from "./periodo";
import type { ItemLayout, Opcoes as O, WidgetDef } from "./tipos";

const Sec = ({ t, children }: { t: string; children: React.ReactNode }) => <div className="pn-sec"><h3>{t}</h3>{children}</div>;
const Op = ({ ativo, onClick, children }: { ativo: boolean; onClick: () => void; children: React.ReactNode }) => <button type="button" className="pn-opt" aria-pressed={ativo} onClick={onClick}>{children}</button>;

/**
 * Opções de um widget, montadas a partir do catálogo da API (cada widget declara as suas). Valem na hora, no rascunho.
 * O período próprio é um par de datas (`de`/`ate`): os atalhos preenchem as datas de hoje; «Usar o filtro do painel» limpa.
 */
export function Opcoes({ open, onClose, def, item, onChange, temCustos }: { open: boolean; onClose: () => void; def: WidgetDef | undefined; item: ItemLayout | undefined; onChange: (o: Partial<O>) => void; temCustos: boolean }) {
  const defs = def?.opcoes ?? [];
  const periodo = defs.some((o) => o.id === "de") && defs.some((o) => o.id === "ate");
  const outras = defs.filter((o) => o.id !== "de" && o.id !== "ate");
  const proprio = !!item && !!(item.opcoes.de || item.opcoes.ate);
  return (
    <Camada open={open && !!def && !!item} onClose={onClose} titulo={`Opções: ${def?.nome ?? ""}`} rodape={<button type="button" className="btn primary" onClick={onClose}>Concluído</button>}>
      {def && item && (
        <>
          {periodo && (
            <Sec t="Período deste widget">
              <div className="pn-opts">
                <Op ativo={!proprio} onClick={() => onChange({ de: undefined, ate: undefined })}>Usar o filtro do painel</Op>
                {PERIODOS.filter((p) => p.id !== "custom").map((p) => { const f = faixa(p.id); return <Op key={p.id} ativo={item.opcoes.de === f.de && item.opcoes.ate === f.ate} onClick={() => onChange(f)}>{p.rotulo}</Op>; })}
              </div>
              {proprio && (
                <div className="pn-opts" style={{ marginTop: 10, alignItems: "center" }}>
                  <input className="pn-date" type="date" aria-label="De" value={item.opcoes.de ?? ""} max={item.opcoes.ate || undefined} onChange={(e) => onChange({ de: e.target.value || undefined })} />
                  <span className="pn-sub" style={{ margin: 0 }}>até</span>
                  <input className="pn-date" type="date" aria-label="Até" value={item.opcoes.ate ?? ""} min={item.opcoes.de || undefined} onChange={(e) => onChange({ ate: e.target.value || undefined })} />
                </div>
              )}
              <div className="pn-sub">As datas ficam fixas no layout salvo. Para acompanhar o período do painel, use «Usar o filtro do painel».</div>
            </Sec>
          )}
          {outras.map((o) => (
            <Sec key={o.id} t={o.rotulo}>
              {o.tipo === "escolha" ? (
                <div className="pn-opts">
                  {o.valores.filter((v) => !(o.id === "metrica" && v.valor === "lucro" && !temCustos)).map((v) => (
                    <Op key={v.valor} ativo={opcao(def, item.opcoes, o.id) === v.valor} onClick={() => onChange({ [o.id]: v.valor })}>{v.rotulo}</Op>
                  ))}
                </div>
              ) : (
                <InputInteiro className="pn-txt" aria-label={o.rotulo} min={o.minimo} max={o.maximo} value={inteiroDoTexto(opcao(def, item.opcoes, o.id))} onChange={(n) => onChange({ [o.id]: n === null ? "" : String(n) })} />
              )}
              {o.id === "comparar" && <div className="pn-sub">«Igual ao painel» usa a comparação selecionada nos filtros.</div>}
            </Sec>
          ))}
          {!periodo && outras.length === 0 && <div className="pn-vazio"><b>Sem opções</b>Este widget só aceita tamanho e posição.</div>}
        </>
      )}
    </Camada>
  );
}
