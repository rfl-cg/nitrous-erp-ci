import { useState } from "react";
import { get, put } from "../api";
import { data, num } from "../format";
import type { EmpresasPagina, RecursoPlataforma } from "../tipos";
import { Card, Chip, Estado, Kpi, Vazio, useCarga, useDebounce, useToast, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";

const ESTADO: Record<RecursoPlataforma["estado"], { rotulo: string; tom: Tom }> = { desligado: { rotulo: "Desativado", tom: "" }, algumas: { rotulo: "Algumas empresas", tom: "info" }, todas: { rotulo: "Todas as empresas", tom: "ok" } };
const CHAVE = /^[a-z0-9-]{3,40}$/;

export function RecursosTela() {
  const c = useCarga(() => get<RecursoPlataforma[]>("/plataforma/recursos"), [], 120_000);
  const [editando, setEditando] = useState<RecursoPlataforma | "novo" | null>(null);
  return (
    <section className="scr" aria-labelledby="h-rec">
      <div className="page-head">
        <div><div className="eyebrow">CD-16 · liberação gradual de recursos</div><h1 id="h-rec">Recursos em teste</h1></div>
        <div className="actions"><button className="btn primary" onClick={() => setEditando("novo")}>Novo recurso</button></div>
      </div>
      <Estado c={c} linhas={4}>{(l) => (
        <>
          <div className="grid kpis">
            <Kpi rotulo="Recursos" valor={num(l.length)} />
            <Kpi rotulo="Ativados para todas" valor={num(l.filter((r) => r.estado === "todas").length)} />
            <Kpi rotulo="Ativados para algumas" valor={num(l.filter((r) => r.estado === "algumas").length)} />
            <Kpi rotulo="Desativados" valor={num(l.filter((r) => r.estado === "desligado").length)} />
          </div>
          <Card titulo="Recursos" sub="cada recurso novo do ERP consulta a sua chave; a desativação retira o recurso imediatamente" plano>
            {l.length === 0 ? <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum recurso cadastrado" texto="Cadastre a chave de um recurso novo para ativá-lo apenas em algumas empresas e desativá-lo em caso de problema." /></div> : (
              <ul className="list">{l.map((r) => (
                <li className="li" key={r.chave} style={{ flexWrap: "wrap" }}>
                  <div className="mid"><b>{r.nome}</b><span className="mono">{r.chave}</span><span>{r.descricao || "Sem descrição"} · {num(r.alcance)} empresa(s) com o recurso · alterado em {data(r.atualizado_em)} por {r.atualizado_por || "—"}</span>
                    {r.estado === "algumas" ? <span>{r.empresas.map((e) => e.nome).join(", ")}</span> : null}</div>
                  <Chip tom={ESTADO[r.estado].tom}>{ESTADO[r.estado].rotulo}</Chip>
                  <button className="btn sm" aria-label={`Alterar ${r.nome}`} onClick={() => setEditando(r)}>Alterar</button>
                </li>
              ))}</ul>
            )}
          </Card>
          <p className="note">Um recurso novo é criado desativado. Cada empresa vê apenas as chaves ativadas para ela.</p>
          {editando ? <Editor rec={editando === "novo" ? null : editando} fechar={() => setEditando(null)} salvo={() => { setEditando(null); c.recarregar(); }} /> : null}
        </>
      )}</Estado>
    </section>
  );
}

function Editor({ rec, fechar, salvo }: { rec: RecursoPlataforma | null; fechar: () => void; salvo: () => void }) {
  const toast = useToast();
  const [chave, setChave] = useState(rec?.chave ?? "");
  const [nome, setNome] = useState(rec?.nome ?? "");
  const [descricao, setDescricao] = useState(rec?.descricao ?? "");
  const [estado, setEstado] = useState<RecursoPlataforma["estado"]>(rec?.estado ?? "desligado");
  const [marcadas, setMarcadas] = useState<string[]>(rec?.empresas.map((e) => e.id) ?? []);
  const [busca, setBusca] = useState("");
  const termo = useDebounce(busca.trim());
  const [nomes, setNomes] = useState<Record<string, string>>(() => Object.fromEntries((rec?.empresas ?? []).map((e) => [e.id, e.nome])));
  const lista = useCarga(() => (estado === "algumas" ? get<EmpresasPagina>(`/plataforma/empresas?por_pagina=50&ordem=nome&q=${encodeURIComponent(termo)}`) : Promise.resolve(undefined as never)), [estado, termo]);
  const valido = CHAVE.test(chave) && nome.trim().length >= 3 && (estado !== "algumas" || marcadas.length > 0);
  return (
    <ModalMotivo id="m-rec" titulo={rec ? `Alterar ${rec.nome}` : "Novo recurso"} botao="Salvar recurso" valido={valido} fechar={fechar}
      texto="O recurso se aplica apenas às empresas selecionadas; as demais permanecem sem alteração."
      campos={
        <>
          <label className="field">Chave (letras minúsculas, números e hífen)<input className="in" data-foco disabled={!!rec} maxLength={40} value={chave} onChange={(e) => setChave(e.target.value.toLowerCase())} /></label>
          <label className="field">Nome<input className="in" maxLength={80} value={nome} onChange={(e) => setNome(e.target.value)} /></label>
          <label className="field">Descrição<input className="in" maxLength={300} value={descricao} onChange={(e) => setDescricao(e.target.value)} /></label>
          <label className="field">Abrangência<select className="sel" value={estado} onChange={(e) => setEstado(e.target.value as RecursoPlataforma["estado"])}><option value="desligado">Desativado</option><option value="algumas">Algumas empresas</option><option value="todas">Todas as empresas</option></select></label>
          {estado === "algumas" ? (
            <fieldset style={{ border: 0, padding: 0, margin: 0, display: "grid", gap: 6 }}>
              <legend className="note">Empresas ({marcadas.length} escolhida(s))</legend>
              {marcadas.length ? <span className="note">{marcadas.map((id) => nomes[id] ?? id).join(", ")}</span> : null}
              <input className="in" type="search" aria-label="Buscar empresa para o recurso" placeholder="Buscar empresa" value={busca} onChange={(e) => setBusca(e.target.value)} />
              <div style={{ maxHeight: 180, overflowY: "auto", display: "grid", gap: 2 }}>
                {(lista.dados?.itens ?? []).filter((e) => e.situacao !== "cancelada").map((e) => (
                  <label key={e.id} style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 32 }}>
                    <input type="checkbox" checked={marcadas.includes(e.id)} onChange={(ev) => { setNomes((n) => ({ ...n, [e.id]: e.razao_social || e.nome })); setMarcadas(ev.target.checked ? [...marcadas, e.id] : marcadas.filter((x) => x !== e.id)); }} />
                    {e.razao_social || e.nome}
                  </label>
                ))}
                {lista.carregando && !lista.dados ? <span className="note">Carregando empresas…</span> : null}
              </div>
            </fieldset>
          ) : null}
        </>
      }
      aoConfirmar={async (motivo) => {
        await put(`/plataforma/recursos/${chave}`, { nome: nome.trim(), descricao: descricao.trim(), estado, ...(estado === "algumas" ? { empresas: marcadas } : {}), motivo });
        toast("Recurso salvo");
        salvo();
      }} />
  );
}
