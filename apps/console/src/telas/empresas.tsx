import { useEffect, useRef, useState } from "react";
import { msgErro, get, post } from "../api";
import { bytes, cnpj, data, dataHora, num, relativo } from "../format";
import type { EmpresaDetalhe, SuporteDaEmpresa, EmpresasPagina } from "../tipos";
import { ModalNovaEmpresa } from "./nova-empresa";
import { usePlanos } from "./planos";
import { Camada, Chip, Estado, Icone, Kpi, Vazio, useCarga, useToast, type Tom } from "../ui";
import { ModalMotivo } from "./motivo";
import { useAcesso } from "../acesso";

const SITUACAO: Record<string, { rotulo: string; tom: Tom }> = {
  ativa: { rotulo: "Ativa", tom: "ok" }, teste: { rotulo: "Teste", tom: "info" }, suspensa: { rotulo: "Suspensa", tom: "warn" }, cancelada: { rotulo: "Cancelada", tom: "bad" },
};
const chipSit = (s: string) => <Chip tom={SITUACAO[s]?.tom}>{SITUACAO[s]?.rotulo ?? s}</Chip>;

export function Empresas() {
  const { dono, ve } = useAcesso();
  const comFicha = ve("ficha"); // quem não abre a ficha vê só a lista
  const { nomes: PLANO, ativos, testeDias } = usePlanos();
  const [nova, setNova] = useState(false);
  const [q, setQ] = useState("");
  const [qAplicada, setQAplicada] = useState("");
  const [sit, setSit] = useState("");
  const [plano, setPlano] = useState("");
  const [pagina, setPagina] = useState(1);
  const [aberta, setAberta] = useState<string | null>(null);
  const origem = useRef<HTMLElement | null>(null);
  useEffect(() => {
    const t = setTimeout(() => { setQAplicada(q); setPagina(1); }, 300);
    return () => clearTimeout(t);
  }, [q]);
  const c = useCarga(() => {
    const p = new URLSearchParams({ pagina: String(pagina), por_pagina: "25", ordem: "criada_em", desc: "true" });
    if (qAplicada) p.set("q", qAplicada);
    if (sit) p.set("situacao", sit);
    if (plano) p.set("plano", plano);
    return get<EmpresasPagina>("/plataforma/empresas?" + p);
  }, [qAplicada, sit, plano, pagina]);
  const r = c.dados?.resumo;
  const filtrando = !!(qAplicada || sit || plano);
  const abrir = (id: string, el: HTMLElement) => { origem.current = el; setAberta(id); };

  return (
    <section className="scr" aria-labelledby="h-emp">
      <div className="page-head">
        <div><div className="eyebrow">Sua carteira de clientes</div><h1 id="h-emp">Empresas</h1></div>
        {dono ? <div className="actions"><button className="btn primary" onClick={() => setNova(true)}>Nova empresa</button></div> : null}
      </div>
      <div className="grid kpis">
        <Kpi rotulo="Ativas" valor={r ? num(r.ativas) : "—"} />
        <Kpi rotulo="Em teste" valor={r ? num(r.em_teste) : "—"} sub={r ? `${num(r.teste_termina_em_7_dias)} terminam em 7 dias` : undefined} />
        <Kpi rotulo="Suspensas" valor={r ? num(r.suspensas) : "—"} />
        <Kpi rotulo="Canceladas (30 dias)" valor={r ? num(r.canceladas_30_dias) : "—"} />
      </div>
      <div className="card">
        <div className="toolbar">
          <input className="in" type="search" placeholder="Buscar por razão social, CNPJ ou cidade" aria-label="Buscar empresa" value={q} onChange={(e) => setQ(e.target.value)} />
          <select className="sel" aria-label="Situação" value={sit} onChange={(e) => { setSit(e.target.value); setPagina(1); }}>
            <option value="">Todas as situações</option>
            {Object.entries(SITUACAO).map(([k, v]) => <option key={k} value={k}>{v.rotulo}</option>)}
          </select>
          {ve("planos") ? <select className="sel" aria-label="Plano" value={plano} onChange={(e) => { setPlano(e.target.value); setPagina(1); }}>
            <option value="">Todos os planos</option>
            {Object.entries(PLANO).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
          </select> : null}
          <span className="muted num" aria-live="polite">{c.dados ? `${num(c.dados.total)} empresa(s)` : ""}</span>
        </div>
        <Estado c={c} linhas={5}>{(p) => p.itens.length === 0 ? (
          <div className="card-b"><Vazio titulo="Nenhuma empresa com esses filtros" texto={filtrando ? "Tente outra situação ou limpe a busca." : "Ainda não há empresas cadastradas."}>
            {filtrando ? <button className="btn sm" onClick={() => { setQ(""); setSit(""); setPlano(""); }}>Limpar filtros</button> : null}
          </Vazio></div>
        ) : (
          <>
            <div className="tw stack">
              <table className="tbl-cards">
                <thead><tr><th>Empresa</th><th>Cidade</th><th>Plano</th><th>Situação</th><th>Criada em</th><th>Último acesso</th><th className="r">Usuários / lojas</th><th className="r">Pedidos no mês</th><th className="r">Notas no mês</th><th className="r">Espaço</th></tr></thead>
                <tbody>
                  {p.itens.map((e) => (
                    <tr key={e.id} {...(comFicha ? { "data-id": e.id, tabIndex: 0, "aria-label": `Abrir ${e.nome}`, onClick: (ev: { currentTarget: HTMLElement }) => abrir(e.id, ev.currentTarget), onKeyDown: (ev: { key: string; currentTarget: HTMLElement; preventDefault: () => void }) => { if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); abrir(e.id, ev.currentTarget); } } } : {})}>
                      <td><b>{e.razao_social || e.nome}</b><span className="sub mono">{cnpj(e.cnpj)}</span></td>
                      <td data-l="Cidade">{e.cidade ? `${e.cidade}${e.uf ? "/" + e.uf : ""}` : "—"}</td>
                      <td data-l="Plano">{PLANO[e.plano] ?? e.plano}</td>
                      <td data-l="Situação">{chipSit(e.situacao)}</td>
                      <td data-l="Criada em" className="x">{data(e.criada_em)}</td>
                      <td data-l="Último acesso">{relativo(e.ultimo_acesso)}</td>
                      <td data-l="Usuários / lojas" className="r num">{e.usuarios} / {e.lojas}</td>
                      <td data-l="Pedidos no mês" className="r num x">{num(e.pedidos_mes)}</td>
                      <td data-l="Notas no mês" className="r num x">{num(e.notas_mes)}</td>
                      <td data-l="Espaço" className="r num x">{bytes(e.espaco_bytes)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="pager">
              <span className="grow num">Página {p.pagina} de {Math.max(1, Math.ceil(p.total / p.por_pagina))}</span>
              <button className="btn sm" disabled={p.pagina <= 1} onClick={() => setPagina(p.pagina - 1)}>Anterior</button>
              <button className="btn sm" disabled={p.pagina * p.por_pagina >= p.total} onClick={() => setPagina(p.pagina + 1)}>Próxima</button>
            </div>
          </>
        )}</Estado>
      </div>
      {nova ? <ModalNovaEmpresa planos={ativos} testeDias={testeDias} fechar={() => setNova(false)} feito={(d) => { setNova(false); c.recarregar(); setAberta(d.id); }} /> : null}
      <Ficha id={aberta} fechar={() => setAberta(null)} aoMudar={c.recarregar} />
    </section>
  );
}

type Acao = "estender_teste" | "mudar_plano" | "ativar" | "suspender" | "reativar" | "reenviar_convite";

function Ficha({ id, fechar, aoMudar }: { id: string | null; fechar: () => void; aoMudar: () => void }) {
  const { dono } = useAcesso();
  const PLANO = usePlanos().nomes;
  const c = useCarga(() => (id ? get<EmpresaDetalhe>("/plataforma/empresas/" + id) : Promise.resolve(undefined as never)), [id]);
  const [det, setDet] = useState<EmpresaDetalhe | null>(null);
  const [acao, setAcao] = useState<Acao | null>(null);
  useEffect(() => { if (c.dados) setDet(c.dados); }, [c.dados]);
  useEffect(() => { if (!id) setDet(null); }, [id]);
  // notas digitadas e ainda não salvas: fechar a gaveta pergunta antes
  const [rascunho, setRascunho] = useState(false);
  const aberta = id !== null;
  const d = det && det.id === id ? det : null;
  return (
    <>
      <Camada aberta={aberta} guardar pendente={rascunho} fechar={fechar} tipo="drawer" rotuloId="dr-t">
        <div className="dr-h">
          <div style={{ flex: 1, minWidth: 0 }}>
            <div className="eyebrow mono">{d ? "CNPJ " + cnpj(d.cnpj) : ""}</div>
            <h2 id="dr-t" style={{ fontSize: 18, fontWeight: 600, letterSpacing: "-.01em", overflowWrap: "anywhere" }}>{d ? d.razao_social || d.nome : "Empresa"}</h2>
            {d ? <div style={{ marginTop: 6, display: "flex", gap: 6, flexWrap: "wrap" }}>{chipSit(d.situacao)}<Chip>{PLANO[d.plano] ?? d.plano}</Chip></div> : null}
          </div>
          <button className="icon-btn" data-cancelar onClick={fechar} aria-label="Fechar" data-foco><Icone nome="x" /></button>
        </div>
        <div className="dr-b">
          {c.erro && !d ? <div className="err-box" role="alert"><Icone nome="alert" />Não foi possível abrir a empresa.<button className="btn sm" onClick={c.recarregar}>Tentar novamente</button></div> : null}
          {!d && !c.erro ? <div className="sk-line" aria-busy="true" /> : null}
          {d ? (
            <>
              <div><h3>Resumo</h3>
                <dl className="kv">
                  <dt>Cidade</dt><dd>{d.cidade ? `${d.cidade}${d.uf ? "/" + d.uf : ""}` : "—"}</dd>
                  <dt>Usuários / lojas</dt><dd>{d.usuarios} / {d.lojas}</dd>
                  <dt>Administrador</dt><dd>{d.admin_nome ? `${d.admin_nome} · ` : ""}{d.admin_email || "—"}</dd>
                  <dt>Volume do mês</dt><dd>{num(d.pedidos_mes)} pedidos · {num(d.notas_mes)} notas</dd>
                  <dt>Espaço usado</dt><dd>{bytes(d.espaco_bytes)} (estimativa)</dd>
                  {d.situacao === "teste" ? <><dt>Período de teste até</dt><dd>{data(d.teste_ate)}</dd></> : null}
                  <dt>Situação desde</dt><dd>{dataHora(d.situacao_em)}</dd>
                </dl>
              </div>
              <div><h3>Linha do tempo</h3>
                <ol className="tl">
                  {d.linha_do_tempo.map((e, i) => (
                    <li key={i} className={e.quando ? "" : "todo"}>{e.texto}<small>{e.quando ? dataHora(e.quando) : "ainda não"}</small></li>
                  ))}
                </ol>
              </div>
              <NotasInternas empresaId={d.id} aoRascunho={setRascunho} />
              {dono ? <><AcessoSuporte empresaId={d.id} nome={d.razao_social || d.nome} />
              <div><h3>Ações</h3>
                <div className="dr-act">
                  <button className="btn" disabled={!d.acoes_possiveis.includes("estender_teste")} title={d.situacao !== "teste" ? "Disponível apenas para empresas em teste" : ""} onClick={() => setAcao("estender_teste")}>Estender teste</button>
                  <button className="btn" onClick={() => setAcao("mudar_plano")}>Alterar plano</button>
                  {d.acoes_possiveis.includes("ativar") ? <button className="btn" onClick={() => setAcao("ativar")}>Ativar</button> : null}
                  <button className="btn" onClick={() => setAcao("reenviar_convite")}>Reenviar convite</button>
                  {d.situacao === "suspensa"
                    ? <button className="btn" onClick={() => setAcao("reativar")}>Reativar</button>
                    : <button className="btn danger" disabled={!d.acoes_possiveis.includes("suspender")} onClick={() => setAcao("suspender")}>Suspender</button>}
                </div>
                <p className="hint">Toda ação exige motivo e é registrada na auditoria do console.</p>
              </div></> : null}
            </>
          ) : null}
        </div>
      </Camada>
      {d && acao ? <ModalAcao d={d} acao={acao} fechar={() => setAcao(null)} feito={(novo) => { setDet(novo); setAcao(null); aoMudar(); }} /> : null}
    </>
  );
}

// CD-17: entrar como suporte (só leitura, 30 minutos). O console entrega um link de uso único para o ERP.
function AcessoSuporte({ empresaId, nome }: { empresaId: string; nome: string }) {
  const c = useCarga(() => get<SuporteDaEmpresa>(`/plataforma/empresas/${empresaId}/suporte`), [empresaId]);
  const [pedindo, setPedindo] = useState(false);
  const [link, setLink] = useState("");
  const s = c.dados;
  const porque = !s ? "" : !s.ligado ? "Desativado: ative o recurso «acesso-suporte» em Recursos." : !s.permitido ? "A empresa não permite. Solicite a ativação em Configurações > Gerais." : "";
  return (
    <div data-testid="console-suporte"><h3>Acesso de suporte</h3>
      {s?.acessos.length ? (
        <ol className="tl">
          {s.acessos.map((a) => <li key={a.id}>{a.motivo}<small>{a.quem} · {dataHora(a.criado_em)} · {a.consultas === 1 ? "1 consulta" : `${a.consultas} consultas`}</small></li>)}
        </ol>
      ) : null}
      {link ? (
        <div className="dr-act">
          <a className="btn primary" href={link} target="_blank" rel="noopener noreferrer" onClick={() => { setLink(""); window.setTimeout(c.recarregar, 3000); }}>Acesso à conta</a>
          <span className="hint">Somente leitura por 30 minutos. O link é válido por 2 minutos, para um único uso.</span>
        </div>
      ) : (
        <div className="dr-act"><button className="btn" disabled={!s || !!porque} onClick={() => setPedindo(true)}>Entrar como suporte</button></div>
      )}
      {porque ? <p className="hint">{porque}</p> : null}
      {pedindo ? (
        <ModalMotivo id="m-suporte" titulo="Entrar como suporte" botao="Gerar acesso" fechar={() => setPedindo(false)}
          texto={`A conta de ${nome} será exibida somente para leitura. A entrada e o motivo são registrados na auditoria do console e na da empresa.`}
          aoConfirmar={async (motivo) => {
            const r = await post<{ url: string }>(`/plataforma/empresas/${empresaId}/suporte`, { motivo });
            setLink(r.url);
            setPedindo(false);
          }} />
      ) : null}
    </div>
  );
}

type Nota = { id: string; texto: string; criado_por: string; criado_em: string };

// CD-14: anotações só do dono sobre a empresa. A empresa nunca vê; toda escrita pede motivo e entra na auditoria.
function NotasInternas({ empresaId, aoRascunho }: { empresaId: string; aoRascunho: (v: boolean) => void }) {
  const { dono } = useAcesso();
  const toast = useToast();
  const c = useCarga(() => get<Nota[]>(`/plataforma/empresas/${empresaId}/notas`), [empresaId]);
  const [texto, setTexto] = useState("");
  const [motivo, setMotivo] = useState("");
  const [apagando, setApagando] = useState<string | null>(null);
  const [motivoApagar, setMotivoApagar] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const pendente = !!(texto.trim() || motivo.trim() || motivoApagar.trim());
  useEffect(() => {
    aoRascunho(pendente);
    return () => aoRascunho(false);
  }, [pendente, aoRascunho]);
  async function salvar() {
    if (texto.trim().length < 3 || motivo.trim().length < 10) { setErro("Informe a nota (mín. 3) e o motivo (mín. 10 caracteres)."); return; }
    setOcupado(true); setErro("");
    try {
      await post(`/plataforma/empresas/${empresaId}/notas`, { texto: texto.trim(), motivo: motivo.trim() });
      setTexto(""); setMotivo(""); toast("Nota salva"); c.recarregar();
    } catch (e) { setErro(msgErro(e, "Não foi possível salvar.")); } finally { setOcupado(false); }
  }
  async function apagar(id: string) {
    if (motivoApagar.trim().length < 10) { setErro("Informe o motivo para excluir (mín. 10 caracteres)."); return; }
    setOcupado(true); setErro("");
    try {
      await post(`/plataforma/empresas/${empresaId}/notas/${id}/apagar`, { motivo: motivoApagar.trim() });
      setApagando(null); setMotivoApagar(""); toast("Nota excluída"); c.recarregar();
    } catch (e) { setErro(msgErro(e, "Não foi possível excluir.")); } finally { setOcupado(false); }
  }
  return (
    <div><h3>Notas internas</h3>
      <p className="hint">Notas visíveis apenas no console; a empresa não tem acesso.</p>
      {c.erro ? <div className="err-box" role="alert"><Icone nome="alert" />Não foi possível carregar as notas.<button className="btn sm" onClick={c.recarregar}>Tentar novamente</button></div> : null}
      {(c.dados ?? []).map((n) => (
        <div key={n.id} className="note" style={{ margin: "8px 0" }}>
          <div style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{n.texto}</div>
          <small>{n.criado_por} · {dataHora(n.criado_em)}</small>
          {apagando === n.id ? (
            <div style={{ marginTop: 6 }}>
              <textarea className="ta" maxLength={300} value={motivoApagar} onChange={(e) => setMotivoApagar(e.target.value)} placeholder="Motivo para excluir (mín. 10 caracteres)" aria-label="Motivo para excluir a nota" />
              <div className="dr-act"><button className="btn sm danger" disabled={ocupado} onClick={() => apagar(n.id)}>Excluir nota</button><button className="btn sm" onClick={() => { setApagando(null); setMotivoApagar(""); setErro(""); }}>Cancelar</button></div>
            </div>
          ) : dono ? <button className="btn sm" style={{ marginTop: 6 }} onClick={() => { setApagando(n.id); setErro(""); }}>Excluir</button> : null}
        </div>
      ))}
      <label className="field">Nova nota
        <textarea className="ta" maxLength={2000} value={texto} onChange={(e) => setTexto(e.target.value)} placeholder="Ex.: desconto de 10% acordado até março" />
      </label>
      <label className="field">Motivo do registro (mín. 10 caracteres)
        <textarea className="ta" maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: conversa por telefone hoje" />
      </label>
      {erro ? <div className="err-box" role="alert"><Icone nome="alert" />{erro}</div> : null}
      <div className="dr-act"><button className="btn" disabled={ocupado} onClick={salvar}>Salvar nota</button></div>
    </div>
  );
}

const TEXTOS: Record<Acao, { t: string; p: (n: string, plano: string) => string; btn: string; perigo?: boolean }> = {
  estender_teste: { t: "Estender o período de teste", p: (n) => `${n} está em teste. Selecione por quantos dias estender.`, btn: "Estender" },
  mudar_plano: { t: "Alterar o plano", p: (_, pl) => `Plano atual: ${pl}. Os limites do novo plano são aplicados imediatamente.`, btn: "Alterar plano" },
  ativar: { t: "Ativar empresa", p: (n, pl) => `${n} encerra o período de teste e passa ao plano ${pl}, com os limites de usuários e lojas.`, btn: "Ativar" },
  reenviar_convite: { t: "Reenviar convite", p: () => "Um novo e-mail com o link de acesso é enviado ao administrador da empresa.", btn: "Reenviar" },
  suspender: { t: "Suspender empresa", p: (n) => `${n} perde o acesso ao ERP imediatamente, até a reativação. Os dados são mantidos.`, btn: "Suspender", perigo: true },
  reativar: { t: "Reativar empresa", p: (n) => `${n} volta a ter acesso ao ERP.`, btn: "Reativar" },
};

function ModalAcao({ d, acao, fechar, feito }: { d: EmpresaDetalhe; acao: Acao; fechar: () => void; feito: (d: EmpresaDetalhe) => void }) {
  const toast = useToast();
  const { nomes: PLANO, ativos } = usePlanos();
  const opcoes = ativos.filter((p) => p.codigo !== d.plano);
  const [motivo, setMotivo] = useState("");
  const [dias, setDias] = useState(7);
  const [escolhido, setPlano] = useState("");
  const plano = escolhido || opcoes[0]?.codigo || "";
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [tentou, setTentou] = useState(false);
  const tx = TEXTOS[acao];
  const curto = motivo.trim().length < 10;
  async function confirmar() {
    setTentou(true);
    if (curto) return;
    setOcupado(true);
    setErro("");
    try {
      const corpo: Record<string, unknown> = { acao, motivo: motivo.trim() };
      if (acao === "estender_teste") corpo.dias = dias;
      if (acao === "mudar_plano") corpo.plano = plano;
      const novo = await post<EmpresaDetalhe>(`/plataforma/empresas/${d.id}/acoes`, corpo);
      toast({ estender_teste: "Teste estendido", mudar_plano: "Plano alterado", ativar: "Empresa ativada", reenviar_convite: "Convite reenviado", suspender: "Empresa suspensa", reativar: "Empresa reativada" }[acao]);
      feito(novo);
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir."));
    } finally {
      setOcupado(false);
    }
  }
  return (
    <Camada aberta guardar tipo="modal" fechar={fechar} rotuloId="m-t">
      <h2 id="m-t">{tx.t}</h2>
      {acao === "estender_teste" && !d.teste_ate
        // empresa anterior aos planos: hoje não tem prazo nem bloqueio; o dono precisa saber que isto passa a dar um
        ? <p>{d.razao_social || d.nome} não tem prazo de teste. Com um prazo definido, ela fica somente para consulta após o término.</p>
        : <p>{tx.p(d.razao_social || d.nome, PLANO[d.plano] ?? d.plano)}</p>}
      {acao === "estender_teste" ? (
        <label className="field" style={{ marginBottom: 12 }}>Dias adicionais
          <select className="sel" value={dias} onChange={(e) => setDias(Number(e.target.value))}>{[7, 14, 30].map((n) => <option key={n} value={n}>{n} dias</option>)}</select>
        </label>
      ) : null}
      {acao === "mudar_plano" ? (
        <label className="field" style={{ marginBottom: 12 }}>Novo plano
          <select className="sel" value={plano} onChange={(e) => setPlano(e.target.value)}>{opcoes.map((p) => <option key={p.codigo} value={p.codigo}>{p.nome}</option>)}</select>
        </label>
      ) : null}
      <label className="field">Motivo (obrigatório, mín. 10 caracteres)
        <textarea className="ta" data-foco maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: solicitação de mais 7 dias para concluir a importação de produtos" />
      </label>
      <div className="hint" style={tentou && curto ? { color: "var(--danger)" } : undefined}>{tentou && curto ? "Informe o motivo com pelo menos 10 caracteres para continuar." : "A ação é registrada na auditoria com a data, o seu usuário e o IP."}</div>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
      <div className="foot">
        <button className="btn" data-cancelar onClick={fechar}>Cancelar</button>
        <button className={`btn ${tx.perigo ? "danger solid" : "primary"}`} aria-busy={ocupado} disabled={ocupado || (acao === "mudar_plano" && !plano)} onClick={confirmar}>{tx.btn}</button>
      </div>
    </Camada>
  );
}
