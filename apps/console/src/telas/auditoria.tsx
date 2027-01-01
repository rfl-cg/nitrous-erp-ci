import { useState } from "react";
import { get } from "../api";
import { dataHora } from "../format";
import type { Auditoria } from "../tipos";
import { Card, Estado, useCarga } from "../ui";

export function AuditoriaTela() {
  const [pagina, setPagina] = useState(1);
  const c = useCarga(() => get<Auditoria>(`/plataforma/auditoria?pagina=${pagina}&por_pagina=50`), [pagina]);
  return (
    <section className="scr" aria-labelledby="h-aud">
      <div className="page-head"><div><div className="eyebrow">CD-00 · registro de todas as ações do console, sem exclusão nem edição</div><h1 id="h-aud">Registro de auditoria</h1></div></div>
      <Card plano>
        <Estado c={c} linhas={5}>{(a) => a.itens.length === 0 ? (
          <div style={{ padding: 16 }}><div className="empty"><b>Nenhum registro</b><p>As entradas no console e as ações sobre as empresas aparecem aqui.</p></div></div>
        ) : (
          <>
            <div className="tw stack"><table className="tbl-cards">
              <thead><tr><th>Data e hora</th><th>Usuário</th><th>Ação</th><th>Alvo</th><th>Motivo</th><th>IP</th></tr></thead>
              <tbody>{a.itens.map((r) => (
                <tr key={r.id}><td className="num">{dataHora(r.quando)}</td><td data-l="Usuário">{r.quem}</td><td data-l="Ação"><b>{r.acao_nome}</b></td><td data-l="Alvo">{r.alvo || "—"}</td><td data-l="Motivo">{r.motivo || "—"}</td><td data-l="IP" className="mono x">{r.ip || "—"}</td></tr>
              ))}</tbody>
            </table></div>
            <div className="pager">
              <span className="grow num">Página {a.pagina} de {Math.max(1, Math.ceil(a.total / a.por_pagina))} · {a.total} registro(s)</span>
              <button className="btn sm" disabled={a.pagina <= 1} onClick={() => setPagina(a.pagina - 1)}>Anterior</button>
              <button className="btn sm" disabled={a.pagina * a.por_pagina >= a.total} onClick={() => setPagina(a.pagina + 1)}>Próxima</button>
            </div>
          </>
        )}</Estado>
      </Card>
    </section>
  );
}
