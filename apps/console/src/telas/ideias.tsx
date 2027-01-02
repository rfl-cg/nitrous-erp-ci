import { useEffect, useRef, useState, type ReactNode } from "react";
import { ApiError, get, post, put } from "../api";
import { dataHora, num } from "../format";
import type { EmpresasPagina } from "../tipos";
import { Camada, Chip, Estado, Icone, useCarga, useDebounce, useToast } from "../ui";
import type { Ideia, IdeiaColuna, IdeiaDetalhe, IdeiaEmpresa, IdeiaEstado, IdeiaNivel, IdeiasQuadro } from "./ideias.tipos";
import { lerBase64, ListaComentarios, useAnexo, VerImagem } from "./melhorias";
import { ModalMotivo } from "./motivo";
import "./ideias.css";
import { useAcesso } from "../acesso";

// CD-25: quadro das ideias e novas funções. «Em construção» e «No ar» vêm das etiquetas da issue no GitHub; as demais colunas são
// escolhidas aqui, pelo menu «Mover ideia», sem arrastar.

const COLUNAS: [IdeiaColuna, string][] = [["sugerida", "Sugestões recebidas"], ["em_analise", "Em análise"], ["aprovada", "Aprovadas"], ["em_construcao", "Em construção"], ["no_ar", "No ar"]];
const DESTINOS: [IdeiaEstado, string][] = [["sugerida", "Sugestões recebidas"], ["em_analise", "Em análise"], ["aprovada", "Aprovadas"], ["descartada", "Ideias descartadas"]];
const NOME_COLUNA = Object.fromEntries([...COLUNAS, ["descartada", "Descartada"]]) as Record<IdeiaColuna, string>;
const NIVEL: Record<Exclude<IdeiaNivel, "">, string> = { baixo: "baixo", medio: "médio", alto: "alto" };
const MAX_ANEXO = 3 * 1024 * 1024;
const VARIAVEL = "NITROUS_GITHUB_ISSUES_TOKEN";

// a coluna de uma ideia em construção ou no ar vem da issue: não há para onde mover
// a ideia aberta fica no endereço: link direto e «voltar» do navegador
const ideiaDoEndereco = () => new URLSearchParams(location.hash.split("?")[1] ?? "").get("ideia");

const movel = (i: Ideia) => i.coluna !== "em_construcao" && i.coluna !== "no_ar";

function resumo(i: Ideia) {
  const partes = [i.empresas ? `${num(i.empresas)} ${i.empresas === 1 ? "empresa pediu" : "empresas pediram"}` : i.origem === "github" ? "Issue já existente" : "Registrada por você"];
  if (i.esforco) partes.push(`esforço ${NIVEL[i.esforco]}`);
  if (i.tem_audio) partes.push("áudio");
  if (i.tem_imagem) partes.push("imagem");
  if (i.issue) partes.push(`issue nº ${i.issue}`);
  return partes.join(" · ");
}

export function IdeiasTela() {
  const { dono } = useAcesso();
  const c = useCarga(() => get<IdeiasQuadro>("/plataforma/ideias"), []);
  const [aberta, setAberta] = useState<string | null>(ideiaDoEndereco);
  const empilhada = useRef(false); // esta tela abriu a ficha: fechar é o mesmo que voltar
  const [focar, setFocar] = useState<string | null>(null);
  const [mover, setMover] = useState<{ ideia: Ideia; para?: IdeiaEstado } | null>(null);
  const [editar, setEditar] = useState<IdeiaDetalhe | null>(null);
  const [imagem, setImagem] = useState<string | null>(null);
  const [nova, setNova] = useState(false);
  const [voltas, setVoltas] = useState(0);
  const toast = useToast();
  const atualizar = () => { c.recarregar(); setVoltas((v) => v + 1); };
  const concluido = (texto: string, movida?: string) => { setMover(null); setEditar(null); setNova(false); setFocar(movida ?? null); toast(texto); atualizar(); };
  useEffect(() => {
    const f = () => { setAberta(ideiaDoEndereco()); if (!ideiaDoEndereco()) empilhada.current = false; };
    window.addEventListener("hashchange", f);
    return () => window.removeEventListener("hashchange", f);
  }, []);
  const abrir = (id: string) => { empilhada.current = true; location.hash = `#/ideias?ideia=${id}`; };
  const fechar = () => {
    if (empilhada.current) return history.back();
    history.replaceState(null, "", "#/ideias");
    setAberta(null);
  };
  // depois de mover pelo cartão, ele muda de coluna: o foco vai junto
  useEffect(() => {
    if (!focar || c.carregando) return;
    setFocar(null);
    const el = document.querySelector<HTMLElement>(`.quadro [data-id="${focar}"] .ideia-abrir`);
    if (aberta || !el) return;
    (el.closest("details:not([open])")?.querySelector("summary") ?? el).focus();
  }, [focar, c.carregando, aberta]);
  // versão antiga: o quadro e a ficha são lidos de novo, e a pessoa refaz a ação sobre a versão atual
  const conferir = (e: unknown) => { if (e instanceof ApiError && e.status === 409) atualizar(); return e; };

  return (
    <section className="scr ide" aria-labelledby="h-ide">
      <div className="page-head">
        <div><h1 id="h-ide">Ideias e novas funções</h1></div>
        {dono ? <div className="actions"><button className="btn primary" onClick={() => setNova(true)}>Enviar ideia</button></div> : null}
      </div>
      <Estado c={c} linhas={6}>{(q) => {
        const descartadas = q.itens.filter((i) => i.coluna === "descartada");
        return (
          <>
            {!q.configurado ? <p className="note ide-nota" role="status"><Chip tom="warn">GitHub não configurado</Chip> Falta a variável {VARIAVEL} no servidor. As ideias registradas aqui continuam disponíveis; a aprovação fica indisponível.</p> : null}
            {q.configurado && !q.disponivel ? <p className="note ide-nota" role="status"><Chip tom="warn">GitHub sem resposta</Chip> {q.atualizado_em ? `«Em construção» e «No ar» mostram a leitura de ${dataHora(q.atualizado_em)}.` : "Ainda não houve leitura das issues. Tente novamente em instantes."}</p> : null}
            {q.truncada ? <p className="note ide-nota" role="status">O quadro mostra apenas as ideias mais recentes.</p> : null}
            {q.leitura_truncada ? <p className="note ide-nota" role="status">A leitura do GitHub atingiu o limite: ideias registradas em issues antigas podem não aparecer.</p> : null}
            <div className="quadro">
              {COLUNAS.map(([id, nome]) => {
                const itens = q.itens.filter((i) => i.coluna === id);
                return (
                  <section key={id} className="col" aria-labelledby={`col-${id}`}>
                    <h2 id={`col-${id}`}>{nome} <span className="num">{num(itens.length)}</span></h2>
                    {itens.length === 0 ? <p className="hint">Nenhuma ideia nesta coluna.</p> : itens.map((i) => <Cartao key={i.id} i={i} abrir={() => abrir(i.id)} mover={() => setMover({ ideia: i })} />)}
                  </section>
                );
              })}
            </div>
            {descartadas.length ? (
              <details>
                <summary>Ideias descartadas ({num(descartadas.length)})</summary>
                <div className="quadro">{descartadas.map((i) => <Cartao key={i.id} i={i} abrir={() => abrir(i.id)} mover={() => setMover({ ideia: i })} />)}</div>
              </details>
            ) : null}
          </>
        );
      }}</Estado>
      <Ficha id={aberta} voltas={voltas} configurado={c.dados?.configurado ?? false} fechar={fechar}
        mover={(ideia, para) => setMover({ ideia, para })} editar={setEditar} verImagem={setImagem} />
      {imagem ? <VerImagem nome={imagem} titulo="Imagem da ideia" alt="Imagem enviada com a ideia" fechar={() => setImagem(null)} /> : null}
      {mover ? <Mover {...mover} voltas={voltas} configurado={c.dados?.configurado ?? false} fechar={() => setMover(null)} concluido={concluido} conferir={conferir} /> : null}
      {editar ? <Editar ideia={editar} fechar={() => setEditar(null)} concluido={concluido} conferir={conferir} /> : null}
      {nova ? <Nova fechar={() => setNova(false)} concluido={concluido} /> : null}
    </section>
  );
}

function Cartao({ i, abrir, mover }: { i: Ideia; abrir: () => void; mover: () => void }) {
  const { dono } = useAcesso();
  return (
    <article className="ideia" data-id={i.id}>
      <button type="button" className="ideia-abrir" onClick={abrir}>
        <b>{i.titulo}</b>
        <span>{resumo(i)}</span>
      </button>
      {i.issue_encerrada && movel(i) ? <Chip>Issue encerrada sem publicação</Chip> : null}
      {dono && movel(i) ? <button type="button" className="btn sm" aria-label={`Mover ideia: ${i.titulo}`} onClick={mover}>Mover ideia</button> : null}
    </article>
  );
}

function Ficha({ id, voltas, configurado, fechar, mover, editar, verImagem }: {
  id: string | null; voltas: number; configurado: boolean; fechar: () => void;
  mover: (i: Ideia, para?: IdeiaEstado) => void; editar: (i: IdeiaDetalhe) => void; verImagem: (nome: string) => void;
}) {
  const c = useCarga(() => (id ? get<IdeiaDetalhe>("/plataforma/ideias/" + id) : Promise.resolve(undefined as never)), [id, voltas]);
  // a resposta atrasada de outra ideia nunca aparece nesta ficha
  const d = c.dados && c.dados.id === id ? c.dados : null;
  const semIssue = !!d && !d.issue;
  const { dono } = useAcesso();
  return (
    <Camada aberta={id !== null} fechar={fechar} tipo="drawer" rotuloId="dr-ide">
      <div className="dr-h ide-gaveta">
        <div style={{ flex: 1, minWidth: 0 }}>
          <h2 id="dr-ide" style={{ fontSize: 18, fontWeight: 600, letterSpacing: "-.01em", overflowWrap: "anywhere" }}>{d ? d.titulo : "Ideia"}</h2>
          {d ? <div style={{ marginTop: 6, display: "flex", gap: 6, flexWrap: "wrap" }}><Chip tom={d.coluna === "no_ar" ? "ok" : d.coluna === "em_construcao" ? "warn" : ""}>{NOME_COLUNA[d.coluna]}</Chip></div> : null}
        </div>
        <button className="icon-btn" onClick={fechar} aria-label="Fechar" data-foco><Icone nome="x" /></button>
      </div>
      <div className="dr-b ide-gaveta">
        {c.erro && !d ? <div className="err-box" role="alert"><Icone nome="alert" />Não foi possível abrir a ideia.<button className="btn sm" onClick={c.recarregar}>Tentar novamente</button></div> : null}
        {!d && !c.erro ? <div className="sk-line" aria-busy="true" /> : null}
        {d ? (
          <>
            {dono ? <div className="ide-acoes">
              {movel(d) && d.coluna !== "aprovada" ? <button className="btn primary" disabled={semIssue && !configurado} onClick={() => mover(d, "aprovada")}>Aprovar ideia</button> : null}
              {movel(d) ? <button className="btn" onClick={() => mover(d)}>Mover ideia</button> : null}
              <button className="btn" onClick={() => editar(d)}>Editar ideia</button>
              {semIssue && !configurado && d.coluna !== "aprovada" ? <p className="hint">A aprovação abre uma issue e exige a variável {VARIAVEL} no servidor.</p> : null}
              {!movel(d) ? <p className="hint">A coluna segue as etiquetas da issue no GitHub.</p> : null}
            </div> : null}
            <Secao titulo="Texto da ideia"><p className="txt">{d.texto.trim() || "(sem texto)"}</p></Secao>
            {d.imagem || d.audio ? (
              <Secao titulo="Anexos da ideia">
                <div style={{ display: "grid", gap: 10 }}>
                  {d.audio ? <Audio nome={d.audio} /> : null}
                  {d.imagem ? <div><button className="btn sm" onClick={() => verImagem(d.imagem!)}>Ver imagem</button></div> : null}
                </div>
              </Secao>
            ) : null}
            <Secao titulo="Empresas que pediram">
              {d.quem_pediu.length ? <ul className="ide-linhas">{d.quem_pediu.map((e) => <li key={e.id}>{e.nome}</li>)}</ul> : <p className="hint">Nenhuma empresa registrada.</p>}
            </Secao>
            <Secao titulo="Estimativa">
              <ul className="ide-linhas"><li>Esforço: {d.esforco ? NIVEL[d.esforco] : "não estimado"}</li><li>Valor: {d.valor ? NIVEL[d.valor] : "não estimado"}</li></ul>
            </Secao>
            {dono ? <Secao titulo="Resposta do orquestrador">
              {!d.issue ? <p className="hint">A resposta aparece depois da aprovação, como comentário na issue.</p>
                : !d.respostas_disponiveis ? <div className="err-box" role="alert"><Icone nome="alert" />Não foi possível ler os comentários no GitHub.<button className="btn sm" onClick={c.recarregar}>Tentar novamente</button></div>
                : <ListaComentarios comentarios={d.respostas} vazio="O orquestrador ainda não respondeu." />}
            </Secao> : null}
            {d.url ? <Secao titulo="Issue no GitHub"><a className="btn" href={d.url} target="_blank" rel="noreferrer">Abrir a issue nº {d.issue}</a></Secao> : null}
          </>
        ) : null}
      </div>
    </Camada>
  );
}

const Secao = ({ titulo, children }: { titulo: string; children: ReactNode }) => <div><h3>{titulo}</h3>{children}</div>;

function Audio({ nome }: { nome: string }) {
  const { url, erro } = useAnexo(nome);
  if (erro) return <div className="err-box" role="alert"><Icone nome="alert" />Não foi possível abrir o áudio.</div>;
  return url ? <audio controls preload="metadata" src={url} aria-label="Áudio da ideia" /> : <div className="sk-line" aria-busy="true" />;
}

type Fim = { fechar: () => void; concluido: (texto: string, movida?: string) => void };
type ComVersao = Fim & { conferir: (e: unknown) => unknown };

function Mover({ ideia, para, voltas, configurado, fechar, concluido, conferir }: ComVersao & { ideia: Ideia; para?: IdeiaEstado; voltas: number; configurado: boolean }) {
  const podeAprovar = !!ideia.issue || configurado;
  const opcoes = DESTINOS.filter(([v]) => v !== ideia.coluna && (v !== "aprovada" || podeAprovar));
  const [destino, setDestino] = useState<IdeiaEstado>(para ?? opcoes[0][0]);
  const aprovar = destino === "aprovada";
  const abreIssue = aprovar && !ideia.issue;
  // o texto que vai para o GitHub vem do servidor; a edição vale enquanto a prévia for a mesma
  const c = useCarga(() => (abreIssue ? get<IdeiaDetalhe>("/plataforma/ideias/" + ideia.id) : Promise.resolve(undefined)), [abreIssue, voltas]);
  const detalhe = c.dados?.id === ideia.id ? c.dados : undefined;
  const previa = detalhe?.previa;
  const [editado, setEditado] = useState<{ codigo: string; titulo: string; corpo: string } | null>(null);
  const envio = editado && editado.codigo === previa?.codigo ? editado : previa;
  const [erros, setErros] = useState<{ titulo?: string; corpo?: string }>({});
  const mudar = (campo: "titulo" | "corpo", valor: string) => { if (envio) setEditado({ ...envio, [campo]: valor }); setErros({}); };
  const refTitulo = useRef<HTMLInputElement>(null);
  const refCorpo = useRef<HTMLTextAreaElement>(null);
  return (
    <ModalMotivo
      id="m-mover"
      titulo={para === "aprovada" ? "Aprovar ideia" : "Mover ideia"}
      texto={<>
        <b style={{ overflowWrap: "anywhere" }}>{ideia.titulo}</b>
        <br />
        {abreIssue ? "A aprovação abre uma issue no GitHub com o título e o texto abaixo, exatamente como aparecem."
          : ideia.issue && !aprovar ? `A issue nº ${ideia.issue} continua aberta no GitHub.` : "A alteração é registrada na auditoria."}
      </>}
      botao={aprovar ? "Aprovar ideia" : "Mover ideia"}
      fechar={fechar}
      valido={!abreIssue || (!!envio && envio.titulo.trim().length >= 3 && !!envio.corpo.trim())}
      aoInvalidar={() => refTitulo.current?.focus()}
      campos={
        <>
          {para === "aprovada" ? null : (
            <>
              <label className="field" htmlFor="ide-destino">Coluna de destino</label>
              <select id="ide-destino" className="sel" data-foco value={destino} onChange={(e) => setDestino(e.target.value as IdeiaEstado)}>
                {opcoes.map(([v, r]) => <option key={v} value={v}>{r}</option>)}
              </select>
              {!podeAprovar ? <span className="hint">«Aprovadas» exige a variável {VARIAVEL} no servidor.</span> : null}
            </>
          )}
          {!abreIssue ? null : envio ? (
            <>
              <p className="note" id="ide-conferir">Confira o texto e retire nomes de pessoas e de empresas antes de aprovar. A troca automática por «[empresa]» não reconhece todos os nomes, como os formados apenas por palavras comuns («Loja Centro»).</p>
              <label className="field" htmlFor="ide-issue-titulo">Título da issue</label>
              <input id="ide-issue-titulo" ref={refTitulo} className="in" maxLength={120} autoComplete="off" value={envio.titulo} onChange={(e) => mudar("titulo", e.target.value)}
                aria-invalid={!!erros.titulo || undefined} aria-describedby={erros.titulo ? "ide-erro-titulo" : "ide-conferir"} />
              {erros.titulo ? <span id="ide-erro-titulo" className="hint ide-erro">{erros.titulo}</span> : null}
              <label className="field" htmlFor="ide-issue-corpo">Texto da issue</label>
              <textarea id="ide-issue-corpo" ref={refCorpo} className="ta ide-issue" maxLength={4000} value={envio.corpo} onChange={(e) => mudar("corpo", e.target.value)}
                aria-invalid={!!erros.corpo || undefined} aria-describedby={erros.corpo ? "ide-erro-corpo" : "ide-marca"} />
              {erros.corpo ? <span id="ide-erro-corpo" className="hint ide-erro">{erros.corpo}</span> : null}
              <span className="hint" id="ide-marca">Linha de identificação acrescentada ao final: {previa!.marca}</span>
            </>
          ) : c.erro ? <div className="err-box" role="alert"><Icone nome="alert" />Não foi possível montar o texto da issue.<button type="button" className="btn sm" onClick={c.recarregar}>Tentar novamente</button></div>
            : c.carregando ? <div className="sk-line" aria-busy="true" /> : <p className="hint" role="alert">Esta ideia foi alterada. Feche esta janela e confira o quadro.</p>}
        </>
      }
      aoConfirmar={async (motivo) => {
        let r: Ideia;
        try {
          r = await post<Ideia>(`/plataforma/ideias/${ideia.id}/mover`, abreIssue
            ? { versao: detalhe!.versao, para: destino, motivo, previa: previa!.codigo, titulo_issue: envio!.titulo, corpo_issue: envio!.corpo }
            : { versao: ideia.versao, para: destino, motivo });
        } catch (e) {
          const p = e instanceof ApiError ? e.problem.errors : undefined;
          const recusa = { titulo: p?.find((x) => /titulo_issue/.test(x.location ?? ""))?.message, corpo: p?.find((x) => /corpo_issue/.test(x.location ?? ""))?.message };
          setErros(recusa);
          if (recusa.titulo) refTitulo.current?.focus();
          else if (recusa.corpo) refCorpo.current?.focus();
          throw conferir(e);
        }
        concluido(!aprovar ? "Ideia movida" : r.issue_ja_existia ? `A issue nº ${r.issue} já existia no GitHub, com o texto da tentativa anterior. Confira o texto na issue.` : r.coluna === "aprovada" ? "Ideia aprovada" : "Issue aberta. A ideia foi movida em outra janela e permanece na coluna selecionada.", ideia.id);
      }}
    />
  );
}

const NIVEIS: [IdeiaNivel, string][] = [["", "Não estimado"], ["baixo", "Baixo"], ["medio", "Médio"], ["alto", "Alto"]];

function Editar({ ideia, fechar, concluido, conferir }: ComVersao & { ideia: IdeiaDetalhe }) {
  const [titulo, setTitulo] = useState(ideia.titulo);
  const [texto, setTexto] = useState(ideia.texto);
  const [esforco, setEsforco] = useState<IdeiaNivel>(ideia.esforco);
  const [valor, setValor] = useState<IdeiaNivel>(ideia.valor);
  const [empresas, setEmpresas] = useState<IdeiaEmpresa[]>(ideia.quem_pediu);
  const daIssue = ideia.origem === "github";
  const curto = titulo.trim().length < 3;
  const campoTitulo = useRef<HTMLInputElement>(null);
  return (
    <ModalMotivo
      id="m-editar"
      titulo="Editar ideia"
      texto={daIssue ? "O título e o texto vêm da issue no GitHub e são alterados lá." : ideia.issue ? "A alteração fica no console; a issue já aberta não muda." : undefined}
      botao="Salvar ideia"
      fechar={fechar}
      valido={!curto}
      aoInvalidar={() => campoTitulo.current?.focus()}
      campos={
        <>
          <label className="field" htmlFor="ide-titulo">Título</label>
          <input id="ide-titulo" ref={campoTitulo} className="in" data-foco maxLength={120} autoComplete="off" disabled={daIssue} value={titulo} onChange={(e) => setTitulo(e.target.value)} aria-invalid={curto || undefined} />
          <label className="field" htmlFor="ide-texto">Texto</label>
          <textarea id="ide-texto" className="ta" maxLength={4000} disabled={daIssue} value={texto} onChange={(e) => setTexto(e.target.value)} />
          <label className="field" htmlFor="ide-esforco">Esforço estimado</label>
          <select id="ide-esforco" className="sel" value={esforco} onChange={(e) => setEsforco(e.target.value as IdeiaNivel)}>{NIVEIS.map(([v, r]) => <option key={v} value={v}>{r}</option>)}</select>
          <label className="field" htmlFor="ide-valor">Valor estimado</label>
          <select id="ide-valor" className="sel" value={valor} onChange={(e) => setValor(e.target.value as IdeiaNivel)}>{NIVEIS.map(([v, r]) => <option key={v} value={v}>{r}</option>)}</select>
          <QuemPediu empresas={empresas} mudar={setEmpresas} />
        </>
      }
      aoConfirmar={async (motivo) => {
        try {
          await put(`/plataforma/ideias/${ideia.id}`, { versao: ideia.versao, titulo: titulo.trim(), texto: texto.trim(), esforco, valor, empresas: empresas.map((e) => e.id), motivo });
        } catch (e) {
          throw conferir(e);
        }
        concluido("Ideia salva");
      }}
    />
  );
}

/** Busca e escolha de empresas clientes; `unica` troca a escolhida em vez de juntar (indicação, em Vendas do Nitrous). */
export function QuemPediu({ empresas, mudar, rotulo = "Empresas que pediram", id = "ide-empresa", unica }: { empresas: IdeiaEmpresa[]; mudar: (e: IdeiaEmpresa[]) => void; rotulo?: string; id?: string; unica?: boolean }) {
  const [busca, setBusca] = useState("");
  const q = useDebounce(busca.trim(), 300);
  const c = useCarga(() => (q.length >= 2 ? get<EmpresasPagina>("/plataforma/empresas?por_pagina=8&q=" + encodeURIComponent(q)).then((p) => p.itens) : Promise.resolve([])), [q]);
  const achadas = q.length >= 2 ? (c.dados ?? []).filter((a) => !empresas.some((e) => e.id === a.id)) : [];
  return (
    <>
      <label className="field" htmlFor={id}>{rotulo}</label>
      {empresas.length ? (
        <div className="ide-escolha">
          {empresas.map((e) => <button key={e.id} type="button" data-altera className="btn sm" aria-label={`Remover ${e.nome}`} onClick={() => mudar(empresas.filter((x) => x.id !== e.id))}>{e.nome} <Icone nome="x" tam={14} /></button>)}
        </div>
      ) : null}
      <input id={id} className="in" type="search" autoComplete="off" placeholder="Nome, CNPJ ou cidade…" value={busca} onChange={(e) => setBusca(e.target.value)} />
      {c.erro ? <span className="hint" role="alert">Não foi possível buscar as empresas.</span> : null}
      {achadas.length ? (
        <div className="ide-escolha">
          {achadas.map((a) => <button key={a.id} type="button" data-altera className="btn sm" onClick={() => { const nova = { id: a.id, nome: a.nome }; mudar(unica ? [nova] : [...empresas, nova]); setBusca(""); }}>Adicionar {a.nome}</button>)}
        </div>
      ) : q.length >= 2 && !c.carregando && !c.erro ? <span className="hint">Nenhuma empresa encontrada.</span> : null}
    </>
  );
}

// pedido de cada conteúdo ainda sem confirmação: enviar o mesmo de novo não registra outra ideia
const pendentes = new Map<string, string>();
type Campo = "titulo" | "imagem_base64" | "audio_base64";

function Nova({ fechar, concluido }: Fim) {
  const [titulo, setTitulo] = useState("");
  const [texto, setTexto] = useState("");
  const [imagem, setImagem] = useState<File | null>(null);
  const [audio, setAudio] = useState<File | null>(null);
  const [erro, setErro] = useState<{ campo: Campo; texto: string } | null>(null);
  const refs = { titulo: useRef<HTMLInputElement>(null), imagem_base64: useRef<HTMLInputElement>(null), audio_base64: useRef<HTMLInputElement>(null) };
  const invalido: { campo: Campo; texto: string } | null = titulo.trim().length < 3 ? { campo: "titulo", texto: "Informe um título com pelo menos 3 caracteres." }
    : imagem && imagem.size > MAX_ANEXO ? { campo: "imagem_base64", texto: "A imagem excede 3 MB." }
    : audio && audio.size > MAX_ANEXO ? { campo: "audio_base64", texto: "O áudio excede 3 MB." } : null;
  const recusar = (r: { campo: Campo; texto: string }) => { setErro(r); refs[r.campo].current?.focus(); };
  const marca = (campo: Campo) => ({ "aria-invalid": erro?.campo === campo || undefined, "aria-describedby": erro?.campo === campo ? "ide-erro" : undefined });
  const aviso = (campo: Campo) => (erro?.campo === campo ? <span id="ide-erro" className="hint" style={{ color: "var(--danger)" }}>{erro.texto}</span> : null);
  return (
    <ModalMotivo
      id="m-ideia"
      titulo="Enviar ideia"
      texto="A ideia entra em «Sugestões recebidas». Não inclua nomes nem dados de clientes."
      botao="Enviar ideia"
      fechar={fechar}
      valido={!invalido}
      aoInvalidar={() => invalido && recusar(invalido)}
      campos={
        <>
          <label className="field" htmlFor="ide-nova-titulo">Título</label>
          <input id="ide-nova-titulo" ref={refs.titulo} className="in" data-foco maxLength={120} autoComplete="off" value={titulo} onChange={(e) => { setTitulo(e.target.value); setErro(null); }} {...marca("titulo")} />
          {aviso("titulo")}
          <label className="field" htmlFor="ide-nova-texto">Descrição (opcional)</label>
          <textarea id="ide-nova-texto" className="ta" maxLength={4000} placeholder="Exemplo: mostrar no pedido o último preço pago pelo cliente" value={texto} onChange={(e) => setTexto(e.target.value)} />
          <label className="field" htmlFor="ide-nova-imagem">Imagem (opcional, até 3 MB)</label>
          <input id="ide-nova-imagem" ref={refs.imagem_base64} className="in" type="file" accept="image/png,image/jpeg,image/webp,image/gif" style={{ height: "auto", padding: 8 }} onChange={(e) => { setImagem(e.target.files?.[0] ?? null); setErro(null); }} {...marca("imagem_base64")} />
          {aviso("imagem_base64")}
          <label className="field" htmlFor="ide-nova-audio">Áudio (opcional, até 3 MB)</label>
          <input id="ide-nova-audio" ref={refs.audio_base64} className="in" type="file" accept="audio/*,.m4a,.ogg,.mp3,.wav,.webm" style={{ height: "auto", padding: 8 }} onChange={(e) => { setAudio(e.target.files?.[0] ?? null); setErro(null); }} {...marca("audio_base64")} />
          {aviso("audio_base64")}
        </>
      }
      aoConfirmar={async (motivo) => {
        const chave = JSON.stringify([titulo.trim(), texto.trim(), imagem?.name, imagem?.size, audio?.name, audio?.size]);
        const pedido = pendentes.get(chave) ?? crypto.randomUUID();
        pendentes.set(chave, pedido);
        const corpo: Record<string, unknown> = { pedido, titulo: titulo.trim(), texto: texto.trim(), motivo };
        if (imagem) corpo.imagem_base64 = await lerBase64(imagem);
        if (audio) corpo.audio_base64 = await lerBase64(audio);
        try {
          await post("/plataforma/ideias", corpo);
        } catch (e) {
          const p = e instanceof ApiError ? e.problem.errors?.find((x) => /titulo|imagem_base64|audio_base64/.test(x.location ?? "")) : undefined;
          if (p?.message) recusar({ campo: /imagem/.test(p.location!) ? "imagem_base64" : /audio/.test(p.location!) ? "audio_base64" : "titulo", texto: p.message });
          throw e;
        }
        pendentes.delete(chave);
        concluido("Ideia registrada em Sugestões recebidas");
      }}
    />
  );
}
