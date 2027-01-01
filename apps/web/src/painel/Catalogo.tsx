import { Lock, Plus } from "@phosphor-icons/react";
import { useMemo, useState } from "react";
import { Camada } from "./Camada";
import { CATEGORIAS, rotuloPermissao, type ItemLayout, type WidgetDef } from "./tipos";
import { ComMicrofone } from "../ui/Microfone";

/** Catálogo «Adicionar widget»: busca, descrição, origem do dado e a permissão que falta nos bloqueados. */
export function Catalogo({ open, onClose, catalogo, itens, onAdd }: { open: boolean; onClose: () => void; catalogo: WidgetDef[]; itens: ItemLayout[]; onAdd: (d: WidgetDef) => void }) {
  const [q, setQ] = useState("");
  const noPainel = useMemo(() => itens.reduce<Record<string, number>>((a, i) => ((a[i.tipo] = (a[i.tipo] ?? 0) + 1), a), {}), [itens]);
  const termo = q.trim().toLowerCase();
  const grupos = CATEGORIAS.map((c) => ({ c, lista: catalogo.filter((d) => d.categoria === c && (!termo || `${d.nome} ${d.descricao}`.toLowerCase().includes(termo))) })).filter((g) => g.lista.length);
  return (
    <Camada open={open} onClose={onClose} titulo="Adicionar widget" rodape={<button type="button" className="btn" onClick={onClose}>Fechar</button>}>
      <ComMicrofone aoTexto={setQ}>
        <input className="pn-txt pn-cat-q" type="search" placeholder="Buscar widget…" aria-label="Buscar widget" value={q} onChange={(e) => setQ(e.target.value)} />
      </ComMicrofone>
      {grupos.length === 0 && <div className="pn-vazio"><b>Nenhum widget encontrado</b>Tente outro termo.</div>}
      {grupos.map((g) => (
        <div className="pn-sec" key={g.c}>
          <h3>{g.c}</h3>
          {g.lista.map((d) => {
            return (
              <div key={d.tipo} className={`pn-cat ${d.permitido ? "" : "trava"}`} data-tipo={d.tipo}>
                <div className="tx">
                  <div className="nm">{d.nome}</div>
                  <div className="ds">{d.descricao}</div>
                  <div className="mt"><span className="pn-badge info">{d.origem}</span><span>Tamanhos: {d.tamanhos.join(", ")}</span>{noPainel[d.tipo] ? <span>· no painel: {noPainel[d.tipo]}</span> : null}</div>
                  {!d.permitido && <div className="mt falta"><Lock className="ic" />Requer: {d.permissao_faltante ? rotuloPermissao(d.permissao_faltante) : "outra permissão"}</div>}
                </div>
                <button type="button" className={`btn ${d.permitido ? "" : "ghost"}`} disabled={!d.permitido} aria-label={`Adicionar ${d.nome}`} onClick={() => onAdd(d)}><Plus className="ic" />Adicionar</button>
              </div>
            );
          })}
        </div>
      ))}
    </Camada>
  );
}
