import { useRef, useState } from "react";
import { get, post, put } from "../api";
import { dataHora, dec, mesAno, num } from "../format";
import type { IncidenteStatus, StatusConsole } from "../tipos";
import { Card, Chip, Estado, Vazio, useCarga, useToast, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";
import { useAcesso } from "../acesso";

const ESTADO: Record<StatusConsole["componentes"][number]["estado"], { rotulo: string; tom: Tom }> = {
  operacional: { rotulo: "Operacional", tom: "ok" },
  degradado: { rotulo: "Instável", tom: "warn" },
  fora: { rotulo: "Fora do ar", tom: "bad" },
  manutencao: { rotulo: "Em manutenção", tom: "info" },
  sem_informacao: { rotulo: "Sem informação", tom: "" },
  sem_medicao: { rotulo: "Não exibido", tom: "" },
};

type Acao = { tipo: "publicar" } | { tipo: "novo" } | { tipo: "avisar"; i: IncidenteStatus } | { tipo: "atualizar"; i: IncidenteStatus } | { tipo: "apagar"; i: IncidenteStatus };

export function StatusTela() {
  const { dono } = useAcesso();
  const c = useCarga(() => get<StatusConsole>("/plataforma/status"), [], 30_000);
  const [acao, setAcao] = useState<Acao | null>(null);
  const toast = useToast();
  const salvo = (msg: string) => { toast(msg); setAcao(null); c.recarregar(); };
  return (
    <section className="scr" aria-labelledby="h-status">
      <div className="page-head">
        <div><div className="eyebrow">Informações públicas em caso de indisponibilidade</div><h1 id="h-status">Página de status</h1></div>
        {dono ? <div className="actions"><button className="btn primary" onClick={() => setAcao({ tipo: "novo" })}>Novo incidente</button></div> : null}
      </div>
      <Estado c={c} linhas={5}>{(s) => (
        <>
          <div className="grid">
            <Card classe="s5" titulo="Publicação" sub={s.publicada ? "no ar para qualquer visitante" : "desativada: o visitante vê «indisponível»"}>
              <div style={{ display: "grid", gap: 10, justifyItems: "start" }}>
                <Chip tom={s.publicada ? "ok" : ""}>{s.publicada ? "Publicada" : "Não publicada"}</Chip>
                <a className="mono" href={s.link} target="_blank" rel="noreferrer" style={{ overflowWrap: "anywhere", minHeight: 44, display: "inline-flex", alignItems: "center" }}>{s.link}</a>
                {dono ? <button className="btn" onClick={() => setAcao({ tipo: "publicar" })}>{s.publicada ? "Retirar do ar" : "Publicar a página"}</button> : null}
              </div>
            </Card>
            <Card classe="s7" titulo="Componentes" sub={s.verificado_em ? `verificado em ${dataHora(s.verificado_em)}` : "medidos apenas com a página publicada"} plano>
              <ul className="list">{s.componentes.map((x) => (
                <li className="li" key={x.id}><div className="mid"><b>{x.nome}</b></div><Chip tom={ESTADO[x.estado].tom}>{ESTADO[x.estado].rotulo}</Chip></li>
              ))}</ul>
            </Card>
          </div>
          <div style={{ display: "grid", gridTemplateColumns: "minmax(0, 1fr)", gap: 14 }}>
            <Card titulo="Incidentes e manutenções" sub="títulos e textos são públicos: não inclua nome de empresa nem dado pessoal" plano>
              {s.incidentes.length === 0 ? <div style={{ padding: "0 16px 16px" }}><Vazio titulo="Nenhum incidente" texto={dono ? "Registre aqui uma indisponibilidade, uma instabilidade ou uma manutenção programada." : "Os incidentes registrados aparecem aqui."} /></div> : (
                <ul className="list">{s.incidentes.map((i) => (
                  <li className="li" key={i.id} style={{ flexWrap: "wrap" }}>
                    <div className="mid" style={{ flex: "1 1 240px", overflowWrap: "anywhere" }}>
                      <b>{i.titulo}</b>
                      <span>{i.tipo === "manutencao" ? "Manutenção" : i.impacto === "fora" ? "Fora do ar" : "Instabilidade"} · {s.componentes.filter((x) => i.componentes.includes(x.id)).map((x) => x.nome).join(", ")} · início em {dataHora(i.inicio)}{i.fim ? ` · encerrado em ${dataHora(i.fim)}` : ""}</span>
                      {i.atualizacoes.map((a) => <span key={a.em} style={{ display: "block" }}>{dataHora(a.em)}: {a.texto}</span>)}
                    </div>
                    <Chip tom={i.fim ? "ok" : "warn"}>{i.fim ? "Encerrado" : "Aberto"}</Chip>
                    {i.tipo !== "manutencao" || i.fim ? null : i.aviso_no_erp ? <Chip tom="info">Aviso no ERP</Chip>
                      : !dono ? null : <button className="btn sm" aria-label={`Publicar aviso no ERP: ${i.titulo}`} onClick={() => setAcao({ tipo: "avisar", i })}>Publicar aviso no ERP</button>}
                    {i.fim || !dono ? null : <button className="btn sm" aria-label={`Atualizar ${i.titulo}`} onClick={() => setAcao({ tipo: "atualizar", i })}>Atualizar</button>}
                    {dono ? <button className="btn sm" aria-label={`Excluir ${i.titulo}`} onClick={() => setAcao({ tipo: "apagar", i })}>Excluir</button> : null}
                  </li>
                ))}</ul>
              )}
            </Card>
            <Card titulo="Disponibilidade mensal" sub="medida de dentro do servidor; manutenção programada não conta" plano>
              {s.disponibilidade.length === 0 ? <p className="note" style={{ padding: "0 16px 14px" }}>Ainda não há medições. Elas começam a ser registradas a cada minuto.</p> : (
                <ul className="list" aria-label="Disponibilidade mensal">
                  {s.disponibilidade.map((m) => (
                    <li className="li" key={m.mes}>
                      <div className="mid">
                        <b>{mesAno(m.mes)}{m.parcial ? " (período parcial)" : ""}</b>
                        <span>Indisponível: {num(m.minutos_fora)} min · Manutenção programada: {num(m.minutos_manutencao)} min · Medido desde {dataHora(m.medido_desde)}</span>
                      </div>
                      <b className="num" style={{ flex: "none" }}>{dec(m.percentual)}%</b>
                    </li>
                  ))}
                </ul>
              )}
              <p className="note" style={{ padding: "0 16px 14px" }}>A verificação de fora do servidor não está configurada: falhas de rede ou do provedor não aparecem aqui.</p>
            </Card>
          </div>
          {acao?.tipo === "avisar" ? <Avisar i={acao.i} fechar={() => setAcao(null)} salvo={() => salvo("Aviso publicado no ERP")} /> : null}
          {acao?.tipo === "publicar" ? (
            <ModalMotivo id="m-pub" titulo={s.publicada ? "Retirar a página do ar" : "Publicar a página de status"} botao={s.publicada ? "Retirar" : "Publicar"} perigo={s.publicada} fechar={() => setAcao(null)}
              texto={s.publicada ? "Os visitantes passam a ver «indisponível»." : "Qualquer pessoa com o endereço verá o estado dos componentes e os incidentes abaixo."}
              aoConfirmar={async (motivo) => { await put("/plataforma/status/publicacao", { publicada: !s.publicada, motivo }); salvo(s.publicada ? "Página retirada" : "Página publicada"); }} />
          ) : null}
          {acao?.tipo === "novo" ? <Novo componentes={s.componentes} fechar={() => setAcao(null)} salvo={() => salvo("Incidente publicado")} /> : null}
          {acao?.tipo === "atualizar" ? <Atualizar i={acao.i} fechar={() => setAcao(null)} salvo={() => salvo("Incidente atualizado")} /> : null}
          {acao?.tipo === "apagar" ? (
            <ModalMotivo id="m-apagar" titulo="Excluir incidente" botao="Excluir" perigo fechar={() => setAcao(null)} texto={`«${acao.i.titulo}» será removido da página pública e permanece apenas no registro de auditoria.`}
              aoConfirmar={async (motivo) => { await post(`/plataforma/status/incidentes/${acao.i.id}/apagar`, { motivo }); salvo("Incidente excluído"); }} />
          ) : null}
        </>
      )}</Estado>
    </section>
  );
}

function Novo({ componentes, fechar, salvo }: { componentes: StatusConsole["componentes"]; fechar: () => void; salvo: () => void }) {
  const [tipo, setTipo] = useState<IncidenteStatus["tipo"]>("incidente");
  const [impacto, setImpacto] = useState("degradado");
  const [titulo, setTitulo] = useState("");
  const [texto, setTexto] = useState("");
  const [inicio, setInicio] = useState("");
  const [marcados, setMarcados] = useState<string[]>([]);
  return (
    <ModalMotivo id="m-inc" titulo="Novo incidente" botao="Publicar incidente" fechar={fechar} texto="Título e texto aparecem na página pública."
      valido={titulo.trim().length >= 3 && texto.trim().length >= 3 && marcados.length > 0}
      campos={
        <>
          <label className="field">Tipo<select className="sel" value={tipo} onChange={(e) => setTipo(e.target.value as IncidenteStatus["tipo"])}><option value="incidente">Incidente</option><option value="manutencao">Manutenção</option></select></label>
          {tipo === "incidente" ? <label className="field">Situação<select className="sel" value={impacto} onChange={(e) => setImpacto(e.target.value)}><option value="degradado">Instável</option><option value="fora">Fora do ar</option></select></label> : null}
          <label className="field">Título público<input className="in" data-foco maxLength={120} value={titulo} onChange={(e) => setTitulo(e.target.value)} /></label>
          <label className="field">Mensagem ao público<textarea className="ta" maxLength={1000} value={texto} onChange={(e) => setTexto(e.target.value)} /></label>
          <fieldset style={{ border: 0, padding: 0, margin: 0 }}>
            <legend className="note">Componentes afetados</legend>
            {componentes.map((c) => (
              <label key={c.id} style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 44 }}>
                <input type="checkbox" checked={marcados.includes(c.id)} onChange={(e) => setMarcados(e.target.checked ? [...marcados, c.id] : marcados.filter((x) => x !== c.id))} />
                {c.nome}
              </label>
            ))}
          </fieldset>
          <label className="field">Início (horário de Brasília; vazio = agora)<input className="in" type="datetime-local" value={inicio} onChange={(e) => setInicio(e.target.value)} /></label>
        </>
      }
      aoConfirmar={async (motivo) => {
        await post("/plataforma/status/incidentes", { tipo, impacto: tipo === "incidente" ? impacto : undefined, titulo, texto, componentes: marcados, inicio: inicio || undefined, motivo });
        salvo();
      }} />
  );
}

function Atualizar({ i, fechar, salvo }: { i: IncidenteStatus; fechar: () => void; salvo: () => void }) {
  const [texto, setTexto] = useState("");
  const [encerrar, setEncerrar] = useState(false);
  return (
    <ModalMotivo id="m-atu" titulo={`Atualizar «${i.titulo}»`} botao="Publicar atualização" fechar={fechar} valido={texto.trim().length >= 3}
      campos={
        <>
          <label className="field">Atualização pública<textarea className="ta" data-foco maxLength={1000} value={texto} onChange={(e) => setTexto(e.target.value)} /></label>
          <label style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 44 }}><input type="checkbox" checked={encerrar} onChange={(e) => setEncerrar(e.target.checked)} />Encerrar o incidente</label>
        </>
      }
      aoConfirmar={async (motivo) => { await post(`/plataforma/status/incidentes/${i.id}/atualizacoes`, { texto, encerrar, motivo }); salvo(); }} />
  );
}

function Avisar({ i, fechar, salvo }: { i: IncidenteStatus; fechar: () => void; salvo: () => void }) {
  const [termina, setTermina] = useState("");
  const [faltou, setFaltou] = useState(false);
  const campo = useRef<HTMLInputElement>(null);
  const vazio = faltou && termina === "";
  return (
    <ModalMotivo id="m-avisar" titulo="Publicar aviso no ERP" botao="Publicar aviso" fechar={fechar} valido={termina !== ""}
      aoInvalidar={() => { setFaltou(true); campo.current?.focus(); }}
      texto={`Todas as empresas passam a ver a faixa «${i.titulo}», com o início em ${dataHora(i.inicio)}. Encerrar a manutenção retira a faixa.`}
      campos={
        <>
          <label className="field">Exibir até (horário de Brasília)<input ref={campo} className="in" type="datetime-local" name="termina_em" value={termina} aria-invalid={vazio || undefined} aria-describedby={vazio ? "erro-termina" : undefined} onChange={(e) => setTermina(e.target.value)} /></label>
          {vazio ? <span className="form-err" id="erro-termina">Informe até quando o aviso será exibido.</span> : null}
        </>
      }
      aoConfirmar={async (motivo) => { await post(`/plataforma/status/incidentes/${i.id}/aviso`, { termina_em: termina, motivo }); salvo(); }} />
  );
}
