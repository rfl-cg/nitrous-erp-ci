import { useState } from "react";
import { get } from "../api";
import type { EmpresasPagina } from "../tipos";
import { useCarga } from "../ui";

export type Alvo = { alvo: string; empresas: string[] };

export const alvoValido = (a: Alvo) => a.alvo !== "algumas" || a.empresas.length > 0;
/** O pedido à API só leva a lista quando o alvo é «algumas». */
export const corpoDoAlvo = (a: Alvo) => ({ alvo: a.alvo, ...(a.alvo === "algumas" ? { empresas: a.empresas } : {}) });
export const textoDoAlvo = (a: Alvo) => (a.alvo === "todas" ? "todas as empresas" : `${a.empresas.length} empresa(s)`);

/** «Todas» ou «algumas» empresas: o mesmo campo no aviso (faixa), na novidade e na pesquisa. */
export function Destinatarios({ valor, mudar, rotuloBusca }: { valor: Alvo; mudar: (a: Alvo) => void; rotuloBusca: string }) {
  const [busca, setBusca] = useState("");
  const lista = useCarga(() => (valor.alvo === "algumas" ? get<EmpresasPagina>("/plataforma/empresas?por_pagina=200&ordem=nome") : Promise.resolve(undefined as never)), [valor.alvo]);
  const marcadas = valor.empresas;
  return (
    <>
      <label className="field">Destinatários<select className="sel" value={valor.alvo} onChange={(e) => mudar({ ...valor, alvo: e.target.value })}><option value="todas">Todas as empresas</option><option value="algumas">Algumas empresas</option></select></label>
      {valor.alvo === "algumas" ? (
        <fieldset style={{ border: 0, padding: 0, margin: 0, display: "grid", gap: 6 }}>
          <legend className="note">Empresas ({marcadas.length} escolhida(s))</legend>
          <input className="in" type="search" aria-label={rotuloBusca} placeholder="Buscar empresa" value={busca} onChange={(e) => setBusca(e.target.value)} />
          <div style={{ maxHeight: 180, overflowY: "auto", display: "grid", gap: 2 }}>
            {(lista.dados?.itens ?? []).filter((e) => (e.razao_social || e.nome).toLowerCase().includes(busca.toLowerCase())).map((e) => (
              <label key={e.id} className="emp-op" style={{ display: "flex", gap: 8, alignItems: "center", minWidth: 0, overflowWrap: "anywhere" }}>
                <input type="checkbox" checked={marcadas.includes(e.id)} onChange={(ev) => mudar({ ...valor, empresas: ev.target.checked ? [...marcadas, e.id] : marcadas.filter((x) => x !== e.id) })} />
                {e.razao_social || e.nome}
              </label>
            ))}
            {lista.carregando && !lista.dados ? <span className="note">Carregando empresas…</span> : null}
          </div>
        </fieldset>
      ) : null}
    </>
  );
}
