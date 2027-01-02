// CD-37: a lista «Novidades» dentro da Ajuda. Sem nada publicado, a seção não existe. Texto puro, com as quebras de linha mantidas.
import { CaretRight } from "@phosphor-icons/react";
import { useState } from "react";
import { FUSO_BRASILIA, fmtDiaHora } from "../lib/datas";
import { rotuloNaoLidas, useNovidades } from "./useNovidades";

const VISIVEIS = 3;

export function Novidades() {
  const { itens, naoLidas, marcarLida } = useNovidades();
  const [todas, setTodas] = useState(false);
  if (itens.length === 0) return null;
  return (
    <section className="hsec nov" aria-label="Novidades">
      <h3>Novidades{naoLidas > 0 && <span className="nov-n"> · {rotuloNaoLidas(naoLidas)}</span>}</h3>
      <div className="como">
        {(todas ? itens : itens.slice(0, VISIVEIS)).map((n) => (
          <details key={n.id} onToggle={(e) => { if (e.currentTarget.open && !n.lida) void marcarLida(n.id); }}>
            <summary>
              <span className="nov-t"><b>{n.titulo}</b><small>{fmtDiaHora(n.publicada_em, FUSO_BRASILIA)}{!n.lida && <em>Não lida</em>}</small></span>
              <CaretRight className="ic" />
            </summary>
            <p className="nov-p">{n.texto}</p>
          </details>
        ))}
      </div>
      {itens.length > VISIVEIS && <button type="button" className="lnk" aria-expanded={todas} onClick={() => setTodas((v) => !v)}>{todas ? "Ver menos" : `Ver todas as novidades (${itens.length})`}</button>}
    </section>
  );
}
