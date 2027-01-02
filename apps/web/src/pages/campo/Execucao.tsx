import { ArrowLeft, Camera, Check, Info, Trash, WifiSlash } from "@phosphor-icons/react";
import { Link, useParams } from "@tanstack/react-router";
import { lazy, Suspense } from "react";
import { fmtHora } from "../../lib/datas";
import { useModoUI } from "../../shell/modo-ui";
import { Empty, Spinner } from "../../ui/ui";
import { MAX_FOTOS } from "./exec-local";
import { PerguntaExecucao, useExecucaoCampo } from "./exec-hooks";
import "./crm-campo.css";
import "./crm-campo-f3.css";

const ExecucaoCelular = lazy(() => import("./ExecucaoCelular"));

/**
 * Execução no ponto de venda (Modo vendedor, CRM de campo fase 3): fotos da gôndola, checklist de presença e pesquisa rápida do cliente.
 * Funciona sem sinal: a campanha vem da rota baixada de manhã, o rascunho fica no aparelho e tudo sobe pela fila quando o sinal volta.
 */
export function CampoExecucao() {
  const celular = useModoUI() === "celular";
  const { clienteId } = useParams({ strict: false }) as { clienteId: string };
  const busca = new URLSearchParams(window.location.search);
  const visita = busca.get("visita") ?? undefined;
  const nomeUrl = busca.get("nome") ?? "";
  if (celular) {
    return (
      <Suspense fallback={<div className="cp-pg"><div className="cp-centro"><Spinner /></div></div>}>
        <ExecucaoCelular clienteId={clienteId} visita={visita} nomeUrl={nomeUrl} />
      </Suspense>
    );
  }
  return <CampoExecucaoPadrao clienteId={clienteId} visita={visita} nomeUrl={nomeUrl} />;
}

function CampoExecucaoPadrao({ clienteId, visita, nomeUrl }: { clienteId: string; visita?: string; nomeUrl: string }) {
  const { rede, rota, isLoading, camps, camp, setCampId, r, setR, ocupado, foto, nome, muda, tirar, salvar, descartar, c, falta, itensPres, perguntas } = useExecucaoCampo(clienteId, visita, nomeUrl);

  if (isLoading && !rota) return <div className="cp-pg"><div className="cp-centro"><Spinner /></div></div>;
  if (!camp || !r) {
    return (
      <div className="cp-pg">
        <Empty icon={<Info className="ic lg" />} title={rota ? "Nenhuma campanha de execução vigente" : "Rota ainda não baixada"} text={rota ? "O supervisor ainda não elaborou o checklist e a pesquisa para esta visita (Vendas › CRM de campo › Execução no ponto de venda do cliente)." : "Abra a rota uma vez com conexão: a campanha fica salva neste aparelho."} action={<Link className="btn" to="/campo/rota">Voltar para a rota</Link>} />
      </div>
    );
  }
  return (
    <div className="cp-pg ex-pg" data-testid="campo-execucao">
      <div className="ex-topo">
        <Link to="/campo/rota" className="cp-ib" aria-label="Voltar para a rota"><ArrowLeft className="ic" /></Link>
        <div><b>{nome}</b><small>{visita ? "visita em andamento" : "execução no ponto de venda"}</small></div>
      </div>
      {!rede.online && <p className="cp-nota rt-off"><WifiSlash className="ic" /> Sem conexão. O preenchimento fica salvo neste aparelho e é enviado automaticamente após a reconexão.</p>}
      {camps.length > 1 && (
        <div className="ex-seg" role="group" aria-label="Campanha">
          {camps.map((x) => <button type="button" key={x.id} aria-pressed={x.id === camp.id} onClick={() => setCampId(x.id)}>{x.nome}</button>)}
        </div>
      )}
      <div className="cp-lab"><span>Fotos da gôndola</span><span className="crm-dica num">{r.fotos.length} de {MAX_FOTOS}</span></div>
      <div className="ex-fotos" data-testid="ex-fotos">
        {r.fotos.map((f) => (
          <div className="ex-foto" key={f.id} data-testid="ex-foto">
            <img src={f.dataUrl} alt="Foto da gôndola" decoding="async" />
            <span className="tag">{fmtHora(f.tirada_em)}{f.naFila ? " · na fila" : ""}</span>
            {!f.naFila && <button type="button" className="rm" aria-label="Remover foto" onClick={() => setR((a) => (a ? { ...a, fotos: a.fotos.filter((x) => x.id !== f.id) } : a))}><Trash className="ic" /></button>}
          </div>
        ))}
      </div>
      <input ref={foto} type="file" accept="image/*" capture="environment" hidden onChange={(ev) => { void tirar(ev.target.files?.[0]); ev.target.value = ""; }} data-testid="ex-foto-input" />
      <button type="button" className="addv" disabled={r.fotos.length >= MAX_FOTOS} onClick={() => foto.current?.click()} data-testid="ex-tirar-foto"><Camera className="ic" />{r.fotos.length ? "Tirar outra foto" : "Tirar foto da gôndola"}</button>
      <p className="crm-dica ex-lgpd"><Info className="ic" /> Fotografe só produtos e prateleiras. Não inclua pessoas (clientes, funcionários) nem documentos.</p>
      {itensPres.length > 0 && (
        <div className="cp-card" data-testid="ex-checklist">
          <div className="cp-lab" style={{ margin: 0 }}><span>Checklist de presença</span><span className="crm-dica num">{c.respondidos} de {c.total}</span></div>
          {itensPres.map((i) => <PerguntaExecucao key={i.id} i={i} r={r.respostas[i.id]} onMudar={(x) => muda(i.id, x)} />)}
          {c.ausentes > 0 && <p className="ex-rup" role="status" data-testid="ex-ruptura">{c.ausentes} {c.ausentes === 1 ? "item ausente" : "itens ausentes"}: é exibido no painel do supervisor como ruptura.</p>}
        </div>
      )}
      {perguntas.length > 0 && (
        <div className="cp-card" data-testid="ex-pesquisa">
          <div className="cp-lab" style={{ margin: 0 }}><span>Pesquisa rápida</span><span className="crm-dica">{perguntas.length} {perguntas.length === 1 ? "pergunta" : "perguntas"}</span></div>
          {perguntas.map((i) => <PerguntaExecucao key={i.id} i={i} r={r.respostas[i.id]} onMudar={(x) => muda(i.id, x)} />)}
        </div>
      )}
      <label className="field"><span className="lb">Observação</span><textarea className="in" rows={2} maxLength={500} value={r.nota} onChange={(ev) => setR({ ...r, nota: ev.target.value })} placeholder="Informação para o supervisor" /></label>
      <div className="cp-ctas ex-ctas">
        {falta.length > 0 && <p className="crm-dica" role="status">Respostas pendentes: {falta.map((i) => i.texto).join(", ")}{/[.?!]$/.test(falta[falta.length - 1]!.texto) ? "" : "."}</p>}
        <div className="row">
          <button type="button" className="btn cp-big" onClick={() => void salvar("rascunho")} disabled={ocupado} data-testid="ex-rascunho">Salvar rascunho</button>
          <button type="button" className="btn cp-big primary" style={{ flex: 1.5 }} onClick={() => void salvar("concluida")} disabled={ocupado || falta.length > 0} data-testid="ex-concluir"><Check className="ic" />Concluir execução</button>
        </div>
        {(r.fotos.length > 0 || Object.keys(r.respostas).length > 0) && <button type="button" className="btn ghost" onClick={() => void descartar()}>Descartar o que foi preenchido</button>}
      </div>
    </div>
  );
}
