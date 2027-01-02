import { useEffect, useState, type ReactNode } from "react";
import { baixar, get, msgErro, post } from "../api";
import { dataHora, num, relativo } from "../format";
import type { MelhoriaCriada, MelhoriaDetalhe, MelhoriaItem, MelhoriaLista, MelhoriaStatus, MelhoriaTipo } from "../tipos";
import { Camada, Chip, Estado, Icone, Vazio, useCarga, useToast, type Tom } from "../ui";

// MEL-02: caixa única de melhorias = issues do GitHub (etiquetas sentry, ideia, bug, em-construcao, em-producao). Só leitura aqui,
// fora a «Nova ideia». O token do GitHub fica no servidor; esta tela só fala com /v1/plataforma/melhorias.

const STATUS: Record<MelhoriaStatus, { rotulo: string; tom: Tom }> = {
  nova: { rotulo: "Nova", tom: "info" }, em_construcao: { rotulo: "Em construção", tom: "warn" }, em_producao: { rotulo: "Em produção", tom: "ok" }, fechada: { rotulo: "Fechada", tom: "" },
};
const TIPO: Record<MelhoriaTipo, string> = { ideia: "Ideia", bug: "Bug", sentry: "Sentry", outro: "Outro" };
const MAX_IMAGEM = 3 * 1024 * 1024;

const nomeDoAnexo = () => new URLSearchParams(location.hash.split("?")[1] ?? "").get("anexo");

export function MelhoriasTela() {
  const [q, setQ] = useState("");
  const [qAplicada, setQAplicada] = useState("");
  const [tipo, setTipo] = useState("");
  const [status, setStatus] = useState("");
  const [pagina, setPagina] = useState(1);
  const [aberta, setAberta] = useState<number | null>(null);
  const [nova, setNova] = useState(false);
  const [anexo, setAnexo] = useState<string | null>(nomeDoAnexo);
  const toast = useToast();
  useEffect(() => {
    const t = setTimeout(() => { setQAplicada(q); setPagina(1); }, 300);
    return () => clearTimeout(t);
  }, [q]);
  useEffect(() => {
    const f = () => setAnexo(nomeDoAnexo());
    window.addEventListener("hashchange", f);
    return () => window.removeEventListener("hashchange", f);
  }, []);
  const c = useCarga(() => {
    const p = new URLSearchParams({ pagina: String(pagina), por_pagina: "25" });
    if (qAplicada) p.set("q", qAplicada);
    if (tipo) p.set("tipo", tipo);
    if (status) p.set("status", status);
    return get<MelhoriaLista>("/plataforma/melhorias?" + p);
  }, [qAplicada, tipo, status, pagina]);
  const filtrando = !!(qAplicada || tipo || status);
  const fecharAnexo = () => { history.replaceState(null, "", "#melhorias"); setAnexo(null); };

  return (
    <section className="scr" aria-labelledby="h-mel">
      <div className="page-head">
        <div><div className="eyebrow">Caixa única de melhorias · issues do GitHub, lidas com cache de 60 s</div><h1 id="h-mel">Melhorias</h1></div>
        <div className="actions"><button className="btn primary" onClick={() => setNova(true)} disabled={c.dados ? !c.dados.configurado : false}>Nova ideia</button></div>
      </div>
      <Estado c={c} linhas={5}>{(l) => !l.configurado ? (
        <div className="card"><div className="card-b"><Vazio titulo="Configuração pendente" texto="O token do GitHub para as melhorias ainda não foi configurado no servidor (NITROUS_GITHUB_ISSUES_TOKEN, só Issues do repositório). Após a configuração, as issues são exibidas aqui." /></div></div>
      ) : (
        <div className="card">
          <div className="toolbar">
            <input className="in" type="search" placeholder="Buscar por título, texto ou número" aria-label="Buscar melhoria" value={q} onChange={(e) => setQ(e.target.value)} />
            <select className="sel" aria-label="Tipo" value={tipo} onChange={(e) => { setTipo(e.target.value); setPagina(1); }}>
              <option value="">Todos os tipos</option>
              {(Object.keys(TIPO) as MelhoriaTipo[]).map((k) => <option key={k} value={k}>{TIPO[k]}</option>)}
            </select>
            <select className="sel" aria-label="Status" value={status} onChange={(e) => { setStatus(e.target.value); setPagina(1); }}>
              <option value="">Todos os status</option>
              {(Object.keys(STATUS) as MelhoriaStatus[]).map((k) => <option key={k} value={k}>{STATUS[k].rotulo} ({num(l.contagem[k])})</option>)}
            </select>
            <span className="muted num" aria-live="polite">{num(l.total)} melhoria(s)</span>
          </div>
          {!l.disponivel ? <p className="note" style={{ padding: "8px 16px" }}><Chip tom="warn">GitHub sem resposta</Chip> {l.atualizado_em ? `exibindo a lista de ${relativo(l.atualizado_em)}.` : "tente novamente em instantes."}</p> : null}
          {l.itens.length === 0 ? (
            <div className="card-b"><Vazio titulo={filtrando ? "Nenhuma melhoria com esses filtros" : "Nenhuma melhoria registrada"} texto={filtrando ? "Tente outro tipo ou status, ou limpe a busca." : "Ideias e bugs registrados aqui, pelo WhatsApp ou pelo Sentry aparecem nesta lista."}>
              {filtrando ? <button className="btn sm" onClick={() => { setQ(""); setTipo(""); setStatus(""); }}>Limpar filtros</button> : null}
            </Vazio></div>
          ) : (
            <>
              <div className="tw stack">
                <table className="tbl-cards">
                  <thead><tr><th>#</th><th>Título</th><th>Tipo</th><th>Status</th><th>Aberta</th><th className="r">Comentários</th></tr></thead>
                  <tbody>
                    {l.itens.map((i) => <Linha key={i.numero} i={i} abrir={() => setAberta(i.numero)} />)}
                  </tbody>
                </table>
              </div>
              <div className="pager">
                <span className="grow num">Página {l.pagina} de {Math.max(1, Math.ceil(l.total / l.por_pagina))}</span>
                <button className="btn sm" disabled={l.pagina <= 1} onClick={() => setPagina(l.pagina - 1)}>Anterior</button>
                <button className="btn sm" disabled={l.pagina * l.por_pagina >= l.total} onClick={() => setPagina(l.pagina + 1)}>Próxima</button>
              </div>
            </>
          )}
        </div>
      )}</Estado>
      <Ficha numero={aberta} fechar={() => setAberta(null)} verAnexo={setAnexo} />
      {nova ? <NovaIdeia fechar={() => setNova(false)} criada={(r) => { setNova(false); toast(`Registrada como #${r.numero}`); c.recarregar(); }} /> : null}
      {anexo ? <VerImagem nome={anexo} fechar={fecharAnexo} /> : null}
    </section>
  );
}

function Linha({ i, abrir }: { i: MelhoriaItem; abrir: () => void }) {
  return (
    <tr data-id={i.numero} tabIndex={0} aria-label={`Abrir melhoria ${i.numero}`} onClick={abrir} onKeyDown={(ev) => { if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); abrir(); } }}>
      <td className="num mono">#{i.numero}</td>
      <td><b>{i.titulo}</b></td>
      <td data-l="Tipo"><Chip>{TIPO[i.tipo]}</Chip></td>
      <td data-l="Status"><Chip tom={STATUS[i.status].tom}>{STATUS[i.status].rotulo}</Chip></td>
      <td data-l="Aberta" className="x">{relativo(i.criada_em)}</td>
      <td data-l="Comentários" className="r num x">{i.comentarios}</td>
    </tr>
  );
}

const reAnexo = /https?:\/\/\S*#melhorias\?anexo=([0-9a-f-]{36}\.(?:png|jpg|gif|webp))/;

/** Gaveta somente leitura de uma issue; a tela «Issues do GitHub» usa a mesma, com o nome e as marcações dela. */
export function Ficha({ numero, fechar, verAnexo, nome = "melhoria", chips }: { numero: number | null; fechar: () => void; verAnexo: (n: string) => void; nome?: "melhoria" | "issue"; chips?: ReactNode }) {
  const c = useCarga(() => (numero ? get<MelhoriaDetalhe>("/plataforma/melhorias/" + numero) : Promise.resolve(undefined as never)), [numero]);
  const [det, setDet] = useState<MelhoriaDetalhe | null>(null);
  useEffect(() => { if (c.dados) setDet(c.dados); }, [c.dados]);
  useEffect(() => { if (numero === null) setDet(null); }, [numero]);
  const d = det && det.numero === numero ? det : null;
  const anexo = d ? reAnexo.exec(d.corpo)?.[1] : undefined;
  return (
    <Camada aberta={numero !== null} fechar={fechar} tipo="drawer" rotuloId="dr-mel">
      <div className="dr-h">
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="eyebrow mono">{numero ? `#${numero}` : ""}</div>
          <h2 id="dr-mel" style={{ fontSize: 18, fontWeight: 600, letterSpacing: "-.01em", overflowWrap: "anywhere" }}>{d ? d.titulo : nome === "issue" ? "Issue" : "Melhoria"}</h2>
          {d ? <div style={{ marginTop: 6, display: "flex", gap: 6, flexWrap: "wrap" }}>{chips ?? <><Chip tom={STATUS[d.status].tom}>{STATUS[d.status].rotulo}</Chip><Chip>{TIPO[d.tipo]}</Chip></>}</div> : null}
        </div>
        <button className="icon-btn" onClick={fechar} aria-label="Fechar" data-foco><Icone nome="x" /></button>
      </div>
      <div className="dr-b">
        {c.erro && !d ? <div className="err-box" role="alert"><Icone nome="alert" />Não foi possível abrir a {nome}.<button className="btn sm" onClick={c.recarregar}>Tentar novamente</button></div> : null}
        {!d && !c.erro ? <div className="sk-line" aria-busy="true" /> : null}
        {d ? (
          <>
            <div>
              <h3>Texto</h3>
              <p className="txt">{d.corpo.trim() || "(sem texto)"}</p>
              {anexo ? <button className="btn sm" style={{ marginTop: 10 }} onClick={() => verAnexo(anexo)}>Ver print</button> : null}
            </div>
            <div>
              <h3>Comentários ({d.lista_comentarios.length})</h3>
              <ListaComentarios comentarios={d.lista_comentarios} />
            </div>
            <div>
              <h3>No GitHub</h3>
              <a className="btn" href={d.url} target="_blank" rel="noreferrer">Abrir a issue #{d.numero}</a>
              <p className="hint">Somente leitura: os comentários e as alterações de situação são feitos no GitHub.</p>
            </div>
          </>
        ) : null}
      </div>
    </Camada>
  );
}

export function ListaComentarios({ comentarios, vazio = "Sem comentários." }: { comentarios: MelhoriaDetalhe["lista_comentarios"]; vazio?: string }) {
  if (comentarios.length === 0) return <p className="hint">{vazio}</p>;
  return (
    <div style={{ display: "grid", gap: 8 }}>
      {comentarios.map((m, k) => <div key={k} className="coment"><small>{m.autor} · {dataHora(m.criado_em)}</small><p className="txt">{m.corpo}</p></div>)}
    </div>
  );
}

/** Anexo guardado pelo console (print ou áudio), baixado com o login e entregue como endereço local. */
export function useAnexo(nome: string) {
  const [url, setUrl] = useState("");
  const [erro, setErro] = useState(false);
  useEffect(() => {
    let vivo = true;
    let criada = "";
    setUrl("");
    setErro(false);
    baixar("/plataforma/melhorias/anexos/" + encodeURIComponent(nome)).then(
      // blob-url:ok revogada na limpeza deste efeito (o console não importa o useUrlLocal do web)
      (b) => { if (vivo) { criada = URL.createObjectURL(b); setUrl(criada); } },
      () => vivo && setErro(true),
    );
    return () => { vivo = false; if (criada) URL.revokeObjectURL(criada); };
  }, [nome]);
  return { url, erro };
}

export function VerImagem({ nome, fechar, titulo = "Print da melhoria", alt = "Print enviado com a melhoria" }: { nome: string; fechar: () => void; titulo?: string; alt?: string }) {
  const { url, erro } = useAnexo(nome);
  return (
    <Camada aberta tipo="modal" fechar={fechar} rotuloId="m-img">
      <h2 id="m-img">{titulo}</h2>
      {erro ? <div className="err-box" role="alert"><Icone nome="alert" />Não foi possível abrir a imagem.</div> : url ? <img className="mel-img" src={url} alt={alt} /> : <div className="sk-line" aria-busy="true" />}
      <div className="foot"><button className="btn" data-foco onClick={fechar}>Fechar</button></div>
    </Camada>
  );
}

export function lerBase64(f: File): Promise<string> {
  return new Promise((ok, falha) => {
    const r = new FileReader();
    r.onload = () => ok(String(r.result).split(",")[1] ?? "");
    r.onerror = () => falha(r.error);
    r.readAsDataURL(f);
  });
}

function NovaIdeia({ fechar, criada }: { fechar: () => void; criada: (r: MelhoriaCriada) => void }) {
  const [tipo, setTipo] = useState<"ideia" | "bug">("ideia");
  const [titulo, setTitulo] = useState("");
  const [descricao, setDescricao] = useState("");
  const [arquivo, setArquivo] = useState<File | null>(null);
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [tentou, setTentou] = useState(false);
  const curto = titulo.trim().length < 3;
  async function enviar() {
    setTentou(true);
    if (curto) return;
    if (arquivo && arquivo.size > MAX_IMAGEM) return setErro("A imagem excede 3 MB.");
    setOcupado(true);
    setErro("");
    try {
      const corpo: Record<string, unknown> = { tipo, titulo: titulo.trim(), descricao: descricao.trim() };
      if (arquivo) corpo.imagem_base64 = await lerBase64(arquivo);
      criada(await post<MelhoriaCriada>("/plataforma/melhorias", corpo));
    } catch (e) {
      setErro(msgErro(e, "Não foi possível registrar agora."));
    } finally {
      setOcupado(false);
    }
  }
  return (
    <Camada aberta guardar tipo="modal" fechar={fechar} rotuloId="m-nova">
      <h2 id="m-nova">Nova ideia</h2>
      <p>O registro cria uma issue no GitHub. E-mails, CPF/CNPJ, telefones, tokens e menções são removidos do texto antes do envio.</p>
      <div className="mel-form">
        <label className="field">Tipo
          <select className="sel" value={tipo} onChange={(e) => setTipo(e.target.value as "ideia" | "bug")}><option value="ideia">Ideia</option><option value="bug">Bug</option></select>
        </label>
        <label className="field">Título
          <input className="in" data-foco maxLength={120} value={titulo} onChange={(e) => setTitulo(e.target.value)} placeholder="Ex.: relatório de vendas por loja" aria-invalid={tentou && curto} />
          {tentou && curto ? <span className="hint" style={{ color: "var(--danger)" }}>Informe um título com pelo menos 3 caracteres.</span> : null}
        </label>
        <label className="field">Descrição (opcional)
          <textarea className="ta" maxLength={4000} value={descricao} onChange={(e) => setDescricao(e.target.value)} placeholder="Ocorrência, resultado esperado e local" />
        </label>
        <label className="field">Print (opcional)
          <input className="in" type="file" accept="image/png,image/jpeg,image/webp,image/gif" onChange={(e) => setArquivo(e.target.files?.[0] ?? null)} style={{ height: "auto", padding: 8 }} />
          <span className="hint">PNG, JPEG, WebP ou GIF, até 3 MB. O GitHub não recebe a imagem: ela é armazenada no servidor e a issue contém um link acessível apenas aqui, com o seu login. Não inclua dados de clientes.</span>
        </label>
      </div>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
      <div className="foot">
        <button className="btn" data-cancelar onClick={fechar}>Cancelar</button>
        <button className="btn primary" aria-busy={ocupado} disabled={ocupado} onClick={enviar}>Registrar</button>
      </div>
    </Camada>
  );
}
