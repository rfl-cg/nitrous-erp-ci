import { useEffect, useState } from "react";
import { msgErro, get, post } from "../api";
import { dataHora, num, relativo } from "../format";
import type { AvisoConsole, ChamadoDetalhe, EmpresasPagina, FilaSuporte } from "../tipos";
import { Camada, Card, Chip, Estado, Icone, Kpi, Vazio, useCarga, useToast, type Tom } from "../ui";

const ESTADO: Record<string, { rotulo: string; tom: Tom }> = { aberto: { rotulo: "Aberto", tom: "warn" }, respondido: { rotulo: "Respondido", tom: "info" }, resolvido: { rotulo: "Resolvido", tom: "ok" } };
const AVISO: Record<string, { rotulo: string; tom: Tom }> = { agendado: { rotulo: "Agendado", tom: "info" }, no_ar: { rotulo: "No ar", tom: "ok" }, encerrado: { rotulo: "Encerrado", tom: "" } };
const NIVEL: Record<string, string> = { info: "Novidade", atencao: "Atenção", manutencao: "Manutenção" };

export function SuporteTela() {
  const [filtro, setFiltro] = useState("");
  const [aberto, setAberto] = useState<string | null>(null);
  const [novoAviso, setNovoAviso] = useState(false);
  const fila = useCarga(() => get<FilaSuporte>("/plataforma/suporte" + (filtro ? `?estado=${filtro}` : "")), [filtro], 60_000);
  const avisos = useCarga(() => get<AvisoConsole[]>("/plataforma/avisos"), [], 120_000);
  return (
    <section className="scr" aria-labelledby="h-sup">
      <div className="page-head"><div><div className="eyebrow">Atendimento às empresas</div><h1 id="h-sup">Suporte e avisos</h1></div></div>
      <div className="grid kpis">
        <Kpi rotulo="Abertos" valor={fila.dados ? num(fila.dados.abertos) : "—"} sub="esperando resposta" />
        <Kpi rotulo="Respondidos" valor={fila.dados ? num(fila.dados.respondidos) : "—"} />
        <Kpi rotulo="Resolvidos" valor={fila.dados ? num(fila.dados.resolvidos) : "—"} />
        <Kpi rotulo="Avisos no ar" valor={avisos.dados ? num(avisos.dados.filter((a) => a.estado === "no_ar").length) : "—"} />
      </div>
      <div className="grid">
        <Card classe="s7" titulo="Fila de suporte" sub="«Reportar problema» das empresas" plano acao={
          <select className="sel" aria-label="Filtrar chamados" value={filtro} onChange={(e) => setFiltro(e.target.value)}>
            <option value="">Todos</option><option value="aberto">Abertos</option><option value="respondido">Respondidos</option><option value="resolvido">Resolvidos</option>
          </select>
        }>
          <Estado c={fila} linhas={4}>{(f) => f.itens.length === 0 ? (
            <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum chamado" texto={filtro ? "Nenhum chamado nesta situação." : "Os relatos enviados por «Reportar problema» aparecem aqui."} /></div>
          ) : (
            <ul className="list">{f.itens.map((c) => (
              <li className="li" key={c.id}>
                <span className="ico info"><Icone nome="chat" tam={16} /></span>
                <div className="mid"><b>{c.assunto}</b><span>{c.empresa} · #{c.numero} · {relativo(c.atualizado_em)} · {c.mensagens} mensagem(ns)</span></div>
                <Chip tom={ESTADO[c.estado].tom}>{ESTADO[c.estado].rotulo}</Chip>
                <button className="btn sm" aria-label={`Abrir chamado ${c.numero}`} onClick={() => setAberto(c.id)}>Abrir</button>
              </li>
            ))}</ul>
          )}</Estado>
        </Card>
        <Card classe="s5" titulo="Avisos para as empresas" sub="faixa no ERP" plano acao={<button className="btn sm primary" onClick={() => setNovoAviso(true)}>Novo aviso</button>}>
          <Estado c={avisos} linhas={3}>{(l) => l.length === 0 ? (
            <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum aviso" texto="Publique um aviso de manutenção ou novidade para todas ou algumas empresas." /></div>
          ) : (
            <ul className="list">{l.slice(0, 10).map((a) => <LinhaAviso key={a.id} a={a} aoMudar={avisos.recarregar} />)}</ul>
          )}</Estado>
        </Card>
      </div>
      <Conversa id={aberto} fechar={() => setAberto(null)} aoMudar={fila.recarregar} />
      {novoAviso ? <NovoAviso fechar={() => setNovoAviso(false)} feito={() => { setNovoAviso(false); avisos.recarregar(); }} /> : null}
    </section>
  );
}

function LinhaAviso({ a, aoMudar }: { a: AvisoConsole; aoMudar: () => void }) {
  const toast = useToast();
  const [motivo, setMotivo] = useState<string | null>(null);
  async function encerrar() {
    if ((motivo ?? "").trim().length < 10) return;
    try {
      await post(`/plataforma/avisos/${a.id}/encerrar`, { motivo: motivo!.trim() });
      toast("Aviso encerrado");
      setMotivo(null);
      aoMudar();
    } catch (e) {
      toast(msgErro(e, "Não foi possível encerrar."));
    }
  }
  return (
    <li className="li" style={{ flexWrap: "wrap" }}>
      <span className={`ico ${a.nivel === "manutencao" ? "warn" : "info"}`}><Icone nome="flag" tam={16} /></span>
      <div className="mid"><b>{a.titulo}</b><span>{NIVEL[a.nivel]} · {a.alvo === "todas" ? "todas as empresas" : `${a.empresas.length} empresa(s)`} · até {dataHora(a.termina_em)}</span></div>
      <Chip tom={AVISO[a.estado].tom}>{AVISO[a.estado].rotulo}</Chip>
      {a.estado !== "encerrado" && motivo === null ? <button className="btn sm" onClick={() => setMotivo("")}>Encerrar</button> : null}
      {motivo !== null ? (
        <div style={{ flexBasis: "100%", display: "flex", gap: 8 }}>
          <input className="in" style={{ flex: 1 }} aria-label="Motivo para encerrar" placeholder="Motivo (mín. 10 caracteres)" value={motivo} onChange={(e) => setMotivo(e.target.value)} />
          <button className="btn sm danger" disabled={motivo.trim().length < 10} onClick={encerrar}>Confirmar</button>
          <button className="btn sm" onClick={() => setMotivo(null)}>Voltar</button>
        </div>
      ) : null}
    </li>
  );
}

function Conversa({ id, fechar, aoMudar }: { id: string | null; fechar: () => void; aoMudar: () => void }) {
  const toast = useToast();
  const c = useCarga(() => (id ? get<ChamadoDetalhe>("/plataforma/suporte/" + id) : Promise.resolve(undefined as never)), [id]);
  const [det, setDet] = useState<ChamadoDetalhe | null>(null);
  const [texto, setTexto] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  useEffect(() => { if (c.dados) setDet(c.dados); }, [c.dados]);
  useEffect(() => { if (!id) { setDet(null); setTexto(""); setErro(""); } }, [id]);
  const d = det && det.id === id ? det : null;
  async function responder() {
    if (texto.trim().length < 2 || !d) return;
    setOcupado(true);
    setErro("");
    try {
      setDet(await post<ChamadoDetalhe>(`/plataforma/suporte/${d.id}/respostas`, { texto: texto.trim() }));
      setTexto("");
      toast("Resposta enviada por e-mail");
      aoMudar();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível responder."));
    } finally {
      setOcupado(false);
    }
  }
  async function resolver(resolvido: boolean) {
    if (!d) return;
    try {
      setDet(await post<ChamadoDetalhe>(`/plataforma/suporte/${d.id}/resolucao`, { resolvido }));
      toast(resolvido ? "Chamado resolvido" : "Chamado reaberto");
      aoMudar();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível alterar."));
    }
  }
  return (
    <Camada aberta={id !== null} fechar={fechar} tipo="drawer" rotuloId="dr-sup">
      <div className="dr-h">
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="eyebrow">{d ? `Chamado #${d.numero} · ${d.empresa}` : "Chamado"}</div>
          <h2 id="dr-sup" style={{ fontSize: 18, fontWeight: 600, overflowWrap: "anywhere" }}>{d ? d.assunto : "Chamado"}</h2>
          {d ? <div style={{ marginTop: 6 }}><Chip tom={ESTADO[d.estado].tom}>{ESTADO[d.estado].rotulo}</Chip></div> : null}
        </div>
        <button className="icon-btn" onClick={fechar} aria-label="Fechar" data-foco><Icone nome="x" /></button>
      </div>
      <div className="dr-b">
        {c.erro && !d ? <div className="err-box" role="alert"><Icone nome="alert" />Não foi possível abrir o chamado.</div> : null}
        {d ? (
          <>
            <div><h3>Conversa</h3>
              <ol className="tl">{d.conversa.map((m, i) => (
                <li key={i}><b>{m.autor === "plataforma" ? "Você (Suporte Nitrous)" : m.nome || "Empresa"}</b><div style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{m.texto}</div><small>{dataHora(m.quando)}</small></li>
              ))}</ol>
            </div>
            <div>
              <label className="field">Resposta (também enviada por e-mail ao autor do relato)
                <textarea className="ta" maxLength={4000} value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Informe a resposta" />
              </label>
              {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
              <div className="dr-act" style={{ marginTop: 10 }}>
                <button className="btn primary" aria-busy={ocupado} disabled={ocupado || texto.trim().length < 2} onClick={responder}>Responder</button>
                {d.estado === "resolvido" ? <button className="btn" onClick={() => resolver(false)}>Reabrir</button> : <button className="btn" onClick={() => resolver(true)}>Marcar como resolvido</button>}
              </div>
              <p className="hint">Respostas e alterações de situação são registradas na auditoria do console.</p>
            </div>
          </>
        ) : !c.erro ? <div className="sk-line" aria-busy="true" /> : null}
      </div>
    </Camada>
  );
}

function NovoAviso({ fechar, feito }: { fechar: () => void; feito: () => void }) {
  const toast = useToast();
  const em = (h: number) => new Date(Date.now() + h * 3600_000 - new Date().getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
  const [titulo, setTitulo] = useState("");
  const [texto, setTexto] = useState("");
  const [nivel, setNivel] = useState("info");
  const [fim, setFim] = useState(em(48));
  const [alvo, setAlvo] = useState("todas");
  const [marcadas, setMarcadas] = useState<string[]>([]);
  const [busca, setBusca] = useState("");
  const lista = useCarga(() => (alvo === "algumas" ? get<EmpresasPagina>("/plataforma/empresas?por_pagina=200&ordem=nome") : Promise.resolve(undefined as never)), [alvo]);
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [tentou, setTentou] = useState(false);
  const invalido = titulo.trim().length < 3 || texto.trim().length < 3 || motivo.trim().length < 10 || (alvo === "algumas" && marcadas.length === 0);
  async function publicar() {
    setTentou(true);
    if (invalido) return;
    setOcupado(true);
    setErro("");
    try {
      await post("/plataforma/avisos", { titulo: titulo.trim(), texto: texto.trim(), nivel, termina_em: new Date(fim).toISOString(), alvo, ...(alvo === "algumas" ? { empresas: marcadas } : {}), motivo: motivo.trim() });
      toast("Aviso publicado");
      feito();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível publicar."));
    } finally {
      setOcupado(false);
    }
  }
  return (
    <Camada aberta guardar tipo="modal" fechar={fechar} rotuloId="m-aviso">
      <h2 id="m-aviso">Novo aviso</h2>
      <p>A faixa aparece no ERP das empresas selecionadas até a data final e pode ser encerrada antes.</p>
      <div style={{ display: "grid", gap: 10 }}>
        <label className="field">Título<input className="in" data-foco maxLength={120} value={titulo} onChange={(e) => setTitulo(e.target.value)} /></label>
        <label className="field">Texto<textarea className="ta" maxLength={600} value={texto} onChange={(e) => setTexto(e.target.value)} /></label>
        <label className="field">Tipo<select className="sel" value={nivel} onChange={(e) => setNivel(e.target.value)}><option value="info">Novidade</option><option value="atencao">Atenção</option><option value="manutencao">Manutenção</option></select></label>
        <label className="field">Término<input className="in" type="datetime-local" value={fim} onChange={(e) => setFim(e.target.value)} /></label>
        <label className="field">Destinatários<select className="sel" value={alvo} onChange={(e) => setAlvo(e.target.value)}><option value="todas">Todas as empresas</option><option value="algumas">Algumas empresas</option></select></label>
        {alvo === "algumas" ? (
          <fieldset style={{ border: 0, padding: 0, margin: 0, display: "grid", gap: 6 }}>
            <legend className="note">Empresas ({marcadas.length} escolhida(s))</legend>
            <input className="in" type="search" aria-label="Buscar empresa para o aviso" placeholder="Buscar empresa" value={busca} onChange={(e) => setBusca(e.target.value)} />
            <div style={{ maxHeight: 180, overflowY: "auto", display: "grid", gap: 2 }}>
              {(lista.dados?.itens ?? []).filter((e) => (e.razao_social || e.nome).toLowerCase().includes(busca.toLowerCase())).map((e) => (
                <label key={e.id} className="emp-op" style={{ display: "flex", gap: 8, alignItems: "center" }}>
                  <input type="checkbox" checked={marcadas.includes(e.id)} onChange={(ev) => setMarcadas(ev.target.checked ? [...marcadas, e.id] : marcadas.filter((x) => x !== e.id))} />
                  {e.razao_social || e.nome}
                </label>
              ))}
              {lista.carregando && !lista.dados ? <span className="note">Carregando empresas…</span> : null}
            </div>
          </fieldset>
        ) : null}
        <label className="field">Motivo (obrigatório, mín. 10 caracteres)<textarea className="ta" maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} /></label>
      </div>
      <div className="hint" style={tentou && invalido ? { color: "var(--danger)" } : undefined}>{tentou && invalido ? "Preencha título, texto, o motivo (mín. 10 caracteres) e, para algumas empresas, selecione-as." : "A ação é registrada na auditoria."}</div>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
      <div className="foot">
        <button className="btn" data-cancelar onClick={fechar}>Cancelar</button>
        <button className="btn primary" aria-busy={ocupado} disabled={ocupado} onClick={publicar}>Publicar aviso</button>
      </div>
    </Camada>
  );
}
