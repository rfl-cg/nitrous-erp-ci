import { useState, type ReactNode } from "react";
import { get, msgErro, post, put } from "../api";
import { dataHora, dec, num } from "../format";
import { Camada, Card, Chip, Estado, Icone, Vazio, useCarga, useToast, type Carga, type Tom } from "../ui";
import { Destinatarios, alvoValido, corpoDoAlvo, textoDoAlvo, type Alvo } from "./destinatarios";
import { ModalMotivo } from "./motivo";
import type { Novidade, Pesquisa, RespostasDaPesquisa } from "./novidades.tipos";

const ESTADO: Record<Novidade["estado"], { rotulo: string; tom: Tom }> = { rascunho: { rotulo: "Rascunho", tom: "info" }, publicada: { rotulo: "Publicada", tom: "ok" }, retirada: { rotulo: "Retirada", tom: "" } };

/** CD-37: o que o dono publica dentro do ERP. Nada sai por e-mail; as faixas de manutenção continuam em «Suporte e avisos». */
export function NovidadesTela() {
  const [aba, setAba] = useState<"novidades" | "pesquisa">("novidades");
  return (
    <section className="scr" aria-labelledby="h-nov">
      <div className="page-head"><div><div className="eyebrow">Comunicação com as empresas</div><h1 id="h-nov">Avisos e novidades</h1></div></div>
      <p className="note" style={{ margin: "0 0 12px" }}>O que for publicado aqui aparece dentro do ERP; nada é enviado por e-mail. As faixas de manutenção ficam em <a href="#suporte">Suporte e avisos</a>.</p>
      <div className="seg" role="group" aria-label="Conteúdo exibido" style={{ marginBottom: 14 }}>
        <button type="button" aria-pressed={aba === "novidades"} onClick={() => setAba("novidades")}>Novidades</button>
        <button type="button" aria-pressed={aba === "pesquisa"} onClick={() => setAba("pesquisa")}>Pesquisa de satisfação</button>
      </div>
      <div className="grid">{aba === "novidades" ? <Novidades /> : <Pesquisas />}</div>
    </section>
  );
}

const Linhas = <T,>({ c, vazio, texto, children }: { c: Carga<T[]>; vazio: string; texto: string; children: (x: T) => ReactNode }) => (
  <Estado c={c} linhas={3}>{(l) => l.length === 0 ? <div style={{ padding: "0 16px 16px" }}><Vazio titulo={vazio} texto={texto} /></div> : <ul className="list">{l.map(children)}</ul>}</Estado>
);

const acoes = { flexBasis: "100%", display: "flex", gap: 8, flexWrap: "wrap", paddingLeft: 38 } as const;

// ---------- novidades ----------

function Novidades() {
  const toast = useToast();
  const lista = useCarga(() => get<Novidade[]>("/plataforma/novidades"), []);
  const [editar, setEditar] = useState<Novidade | "nova" | null>(null);
  const [mudar, setMudar] = useState<{ n: Novidade; acao: "publicar" | "retirar" } | null>(null);
  return (
    <>
      <Card classe="s12" titulo="Novidades" sub="aparecem na Ajuda do ERP" plano acao={<button className="btn sm primary" onClick={() => setEditar("nova")}>Nova novidade</button>}>
        <Linhas c={lista} vazio="Nenhuma novidade" texto="Crie um rascunho, revise e publique para as empresas escolhidas.">{(n) => (
          <li className="li" key={n.id} style={{ flexWrap: "wrap" }}>
            <span className="ico info"><Icone nome="flag" tam={16} /></span>
            <div className="mid"><b>{n.titulo}</b><span>{textoDoAlvo(n)} · {n.estado === "rascunho" ? `rascunho de ${dataHora(n.criado_em)}` : n.estado === "publicada" ? `publicada em ${dataHora(n.publicada_em!)}` : `retirada em ${dataHora(n.retirada_em!)}`}</span></div>
            <Chip tom={ESTADO[n.estado].tom}>{ESTADO[n.estado].rotulo}</Chip>
            {n.estado !== "retirada" ? (
              <div style={acoes}>
                {n.estado === "rascunho" ? <>
                  <button className="btn sm" aria-label={`Editar novidade: ${n.titulo}`} onClick={() => setEditar(n)}>Editar</button>
                  <button className="btn sm primary" aria-label={`Publicar novidade: ${n.titulo}`} onClick={() => setMudar({ n, acao: "publicar" })}>Publicar</button>
                </> : <button className="btn sm" aria-label={`Retirar novidade: ${n.titulo}`} onClick={() => setMudar({ n, acao: "retirar" })}>Retirar</button>}
              </div>
            ) : null}
          </li>
        )}</Linhas>
      </Card>
      {editar ? <FormNovidade n={editar === "nova" ? null : editar} fechar={() => setEditar(null)} feito={() => { setEditar(null); toast("Rascunho salvo"); lista.recarregar(); }} /> : null}
      {mudar ? (
        <ModalMotivo id="m-nov-mudar" titulo={mudar.acao === "publicar" ? "Publicar novidade" : "Retirar novidade"} botao={mudar.acao === "publicar" ? "Publicar no ERP" : "Retirar do ERP"} perigo={mudar.acao === "retirar"}
          texto={<><b style={{ overflowWrap: "anywhere" }}>{mudar.n.titulo}</b>{mudar.acao === "publicar" ? ` será exibida no ERP para ${textoDoAlvo(mudar.n)}. Depois de publicada, o texto não pode ser alterado.` : " deixa de aparecer no ERP."}</>}
          fechar={() => setMudar(null)}
          aoConfirmar={async (motivo) => {
            await post(`/plataforma/novidades/${mudar.n.id}/${mudar.acao}`, { motivo });
            toast(mudar.acao === "publicar" ? "Novidade publicada" : "Novidade retirada");
            setMudar(null);
            lista.recarregar();
          }} />
      ) : null}
    </>
  );
}

function FormNovidade({ n, fechar, feito }: { n: Novidade | null; fechar: () => void; feito: () => void }) {
  const [titulo, setTitulo] = useState(n?.titulo ?? "");
  const [texto, setTexto] = useState(n?.texto ?? "");
  const [destino, setDestino] = useState<Alvo>({ alvo: n?.alvo ?? "todas", empresas: n?.empresas ?? [] });
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [tentou, setTentou] = useState(false);
  const invalido = titulo.trim().length < 3 || texto.trim().length < 3 || !alvoValido(destino);
  async function salvar() {
    setTentou(true);
    if (invalido) return;
    setOcupado(true);
    setErro("");
    const corpo = { titulo: titulo.trim(), texto: texto.trim(), ...corpoDoAlvo(destino) };
    try {
      await (n ? put(`/plataforma/novidades/${n.id}`, corpo) : post("/plataforma/novidades", corpo));
      feito();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar o rascunho."));
      setOcupado(false);
    }
  }
  return (
    <Camada aberta guardar tipo="modal" larga fechar={fechar} rotuloId="m-nov">
      <h2 id="m-nov">{n ? "Editar rascunho" : "Nova novidade"}</h2>
      <p>O rascunho só aparece no ERP depois de publicado.</p>
      <div style={{ display: "grid", gap: 10 }}>
        <label className="field">Título<input className="in" data-foco maxLength={120} value={titulo} onChange={(e) => setTitulo(e.target.value)} /></label>
        <label className="field">Texto<textarea className="ta" rows={8} maxLength={5000} value={texto} onChange={(e) => setTexto(e.target.value)} /></label>
        <span className="note">Texto simples: as quebras de linha são mantidas; links não ficam clicáveis.</span>
        <Destinatarios valor={destino} mudar={setDestino} rotuloBusca="Buscar empresa para a novidade" />
      </div>
      <div className="hint" style={tentou && invalido ? { color: "var(--danger)" } : undefined}>{tentou && invalido ? "Preencha o título e o texto e, para algumas empresas, selecione-as." : "A ação é registrada na auditoria."}</div>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
      <div className="foot">
        <button className="btn" data-cancelar onClick={fechar}>Cancelar</button>
        <button className="btn primary" aria-busy={ocupado} disabled={ocupado} onClick={salvar}>Salvar rascunho</button>
      </div>
    </Camada>
  );
}

// ---------- pesquisa ----------

const resumoDaPesquisa = (p: Pesquisa) => `${num(p.respostas)} resposta(s)${p.media === undefined ? "" : ` · nota média ${dec(p.media)}`} · ${num(p.dispensas)} «Agora não»`;

function Pesquisas() {
  const toast = useToast();
  const lista = useCarga(() => get<Pesquisa[]>("/plataforma/pesquisas"), [], 120_000);
  const [nova, setNova] = useState(false);
  const [encerrar, setEncerrar] = useState<Pesquisa | null>(null);
  const [ver, setVer] = useState<string | null>(null);
  const temAtiva = !!lista.dados?.some((p) => p.ativa);
  return (
    <>
      <Card classe="s12" titulo="Pesquisas de satisfação" sub="uma ativa por vez" plano acao={<button className="btn sm primary" disabled={!lista.dados || temAtiva} title={temAtiva ? "Encerre a pesquisa ativa para publicar outra" : undefined} onClick={() => setNova(true)}>Nova pesquisa</button>}>
        <p className="note" style={{ padding: "0 16px 12px", margin: 0 }}>O cartão aparece na página inicial do ERP, com nota de 0 a 10 e comentário. Cada pessoa responde uma vez e recebe no máximo um pedido a cada 90 dias.{temAtiva ? " Encerre a pesquisa ativa para publicar outra." : ""}</p>
        <Linhas c={lista} vazio="Nenhuma pesquisa" texto="Publique uma pergunta para conhecer a satisfação de quem usa o ERP.">{(p) => (
          <li className="li" key={p.id} style={{ flexWrap: "wrap" }}>
            <span className="ico info"><Icone nome="chat" tam={16} /></span>
            <div className="mid"><b>{p.pergunta}</b><span>{textoDoAlvo(p)} · {dataHora(p.criado_em)} · {resumoDaPesquisa(p)}</span></div>
            <Chip tom={p.ativa ? "ok" : ""}>{p.ativa ? "Ativa" : "Encerrada"}</Chip>
            <div style={acoes}>
              <button className="btn sm" aria-label={`Ver respostas: ${p.pergunta}`} onClick={() => setVer(p.id)}>Ver respostas</button>
              {p.ativa ? <button className="btn sm" aria-label={`Encerrar pesquisa: ${p.pergunta}`} onClick={() => setEncerrar(p)}>Encerrar</button> : null}
            </div>
          </li>
        )}</Linhas>
      </Card>
      {nova ? <FormPesquisa fechar={() => setNova(false)} feito={() => { setNova(false); toast("Pesquisa publicada"); lista.recarregar(); }} /> : null}
      {encerrar ? (
        <ModalMotivo id="m-pesq-fim" titulo="Encerrar pesquisa" botao="Encerrar pesquisa" perigo texto="O cartão deixa de aparecer no ERP. As respostas recebidas são mantidas." fechar={() => setEncerrar(null)}
          aoConfirmar={async (motivo) => {
            await post(`/plataforma/pesquisas/${encerrar.id}/encerrar`, { motivo });
            toast("Pesquisa encerrada");
            setEncerrar(null);
            lista.recarregar();
          }} />
      ) : null}
      {ver ? <Respostas id={ver} fechar={() => setVer(null)} /> : null}
    </>
  );
}

function FormPesquisa({ fechar, feito }: { fechar: () => void; feito: () => void }) {
  const [pergunta, setPergunta] = useState("De 0 a 10, quanto você recomendaria o Nitrous a outra empresa?");
  const [destino, setDestino] = useState<Alvo>({ alvo: "todas", empresas: [] });
  const [motivo, setMotivo] = useState("");
  const [erro, setErro] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [tentou, setTentou] = useState(false);
  const invalido = pergunta.trim().length < 3 || motivo.trim().length < 10 || !alvoValido(destino);
  async function publicar() {
    setTentou(true);
    if (invalido) return;
    setOcupado(true);
    setErro("");
    try {
      await post("/plataforma/pesquisas", { pergunta: pergunta.trim(), ...corpoDoAlvo(destino), motivo: motivo.trim() });
      feito();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível publicar a pesquisa."));
      setOcupado(false);
    }
  }
  return (
    <Camada aberta guardar tipo="modal" fechar={fechar} rotuloId="m-pesq">
      <h2 id="m-pesq">Nova pesquisa</h2>
      <p>A pesquisa começa a ser exibida assim que publicada.</p>
      <div style={{ display: "grid", gap: 10 }}>
        <label className="field">Pergunta<textarea className="ta" data-foco maxLength={200} value={pergunta} onChange={(e) => setPergunta(e.target.value)} /></label>
        <Destinatarios valor={destino} mudar={setDestino} rotuloBusca="Buscar empresa para a pesquisa" />
        <label className="field">Motivo (obrigatório, mín. 10 caracteres)<textarea className="ta" maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} /></label>
      </div>
      <div className="hint" style={tentou && invalido ? { color: "var(--danger)" } : undefined}>{tentou && invalido ? "Preencha a pergunta e o motivo (mín. 10 caracteres) e, para algumas empresas, selecione-as." : "A ação é registrada na auditoria."}</div>
      {erro ? <div className="form-err" role="alert" style={{ marginTop: 8 }}>{erro}</div> : null}
      <div className="foot">
        <button className="btn" data-cancelar onClick={fechar}>Cancelar</button>
        <button className="btn primary" aria-busy={ocupado} disabled={ocupado} onClick={publicar}>Publicar pesquisa</button>
      </div>
    </Camada>
  );
}

function Respostas({ id, fechar }: { id: string; fechar: () => void }) {
  const c = useCarga(() => get<RespostasDaPesquisa>(`/plataforma/pesquisas/${id}/respostas`), [id]);
  return (
    <Camada aberta fechar={fechar} tipo="drawer" rotuloId="dr-pesq">
      <div className="dr-h">
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="eyebrow">Respostas da pesquisa</div>
          <h2 id="dr-pesq" style={{ fontSize: 18, fontWeight: 600, overflowWrap: "anywhere" }}>{c.dados?.pesquisa.pergunta ?? "Pesquisa"}</h2>
        </div>
        <button className="icon-btn" onClick={fechar} aria-label="Fechar" data-foco><Icone nome="x" /></button>
      </div>
      <div className="dr-b">
        <Estado c={c} linhas={4}>{(r) => (
          <>
            <span className="note">{resumoDaPesquisa(r.pesquisa)}</span>
            {r.itens.length === 0 ? <Vazio titulo="Nenhuma resposta" texto="As notas e os comentários aparecem aqui." /> : r.itens.map((x, i) => (
              <div className="coment" key={i}>
                <small>Nota {x.nota} · {x.empresa} · {dataHora(x.respondida_em)}</small>
                <p className="txt">{x.comentario || "Sem comentário."}</p>
              </div>
            ))}
          </>
        )}</Estado>
      </div>
    </Camada>
  );
}
