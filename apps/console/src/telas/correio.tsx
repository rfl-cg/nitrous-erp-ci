import { useEffect, useRef, useState } from "react";
import { copiarTexto } from "../../../web/src/lib/copiar.ts";
import { baixar, chamar, get, msgErro, post } from "../api";
import { bytes, dataHora, num, relativo } from "../format";
import { Camada, Chip, ErroCaixa, Esqueleto, Estado, Icone, useCarga, useDebounce, useToast, Vazio } from "../ui";
import { ModalMotivo } from "./motivo";
import { Campo, ErroDeCampo, Marca, ModalForm, Texto, useFocoDepois, type Erros } from "./planos-form";
import { Gerenciar } from "./correio-gerenciar";
import type { CorreioAnexo, CorreioChamadoPrevia, CorreioConfiguracao, CorreioConversa, CorreioDetalhe, CorreioEnviado, CorreioMensagem, CorreioModelo, CorreioPagina } from "./correio.tipos";
import "./correio.css";

// «E-mail da empresa» (CD-35). O texto do remetente é sempre texto puro: nada de HTML, imagem remota nem endereço clicável.
// A caixa e a conversa abertas ficam no endereço (#correio?caixa=…&c=…): o botão voltar do aparelho volta à lista.

const API = "/plataforma/correio";
const POR_PAGINA = 30;
const MAX_ANEXOS = 10;
const MAX_BYTES_ANEXOS = 4 << 20;

const FIXAS = [
  { id: "outros", nome: "Outros endereços" },
  { id: "enviados", nome: "Enviados" },
  { id: "arquivados", nome: "Arquivados" },
  { id: "descartados", nome: "Descartados" },
];
const AVISO_ANEXO: Record<string, string> = {
  executavel: "Arquivo executável: pode instalar programas no computador.",
  macro: "Documento com macro: pode executar comandos ao ser aberto.",
  pagina: "Página da internet ou imagem vetorial: pode conter comandos.",
  compactado: "Arquivo compactado: o conteúdo não é conferido.",
};
const LEITURA: Record<string, string> = {
  parcial: "Parte desta mensagem não pôde ser lida. A mensagem completa está na cópia enviada ao Gmail.",
  ilegivel: "Não foi possível ler esta mensagem. Consulte a cópia enviada ao Gmail.",
  grande_demais: "Mensagem maior que o limite: o conteúdo está somente na cópia enviada ao Gmail.",
  sem_espaco: "O espaço do e-mail está cheio: o conteúdo está somente na cópia enviada ao Gmail.",
};

const lerEndereco = () => {
  const p = new URLSearchParams(location.hash.split("?")[1] ?? "");
  return { caixa: p.get("caixa") || "contato", id: p.get("c") };
};
const linkDe = (caixa: string, id?: string | null) => `#correio?caixa=${encodeURIComponent(caixa)}${id ? `&c=${id}` : ""}`;

/** Domínio com letra de outro alfabeto aparece em punycode: um endereço parecido não se passa pelo verdadeiro. */
function enderecoVisivel(e: string) {
  const i = e.lastIndexOf("@");
  const dominio = e.slice(i + 1);
  if (i < 0 || /^[\x00-\x7f]*$/.test(dominio)) return e;
  try {
    return e.slice(0, i + 1) + new URL(`http://${dominio}`).hostname;
  } catch {
    return e;
  }
}

/** Endereços da internet escritos no texto: mostrados como texto, com o domínio em destaque. */
function enderecosNoTexto(t: string): { url: string; dominio: string }[] {
  const achados = new Set(t.match(/\b(?:https?:\/\/|www\.)[^\s<>"')\]]+/gi) ?? []);
  return [...achados].slice(0, 20).map((url) => {
    let dominio = url;
    try {
      dominio = new URL(url.startsWith("www.") ? `http://${url}` : url).hostname;
    } catch { /* endereço malformado: mostra como veio */ }
    return { url, dominio };
  });
}

/** Troca de endereço pedida de dentro de uma janela: só depois de ela sair da tela, senão a proteção do que foi digitado desfaz a troca. */
function useIrDepois() {
  const [destino, setDestino] = useState("");
  useEffect(() => {
    if (!destino) return;
    location.hash = destino;
    setDestino("");
  }, [destino]);
  return setDestino;
}

export function CorreioTela() {
  const irDepois = useIrDepois();
  const [{ caixa, id }, setRota] = useState(lerEndereco);
  useEffect(() => {
    const f = () => location.hash.startsWith("#correio") && setRota(lerEndereco());
    window.addEventListener("hashchange", f);
    return () => window.removeEventListener("hashchange", f);
  }, []);
  const [busca, setBusca] = useState("");
  const [page, setPage] = useState(1);
  const q = useDebounce(busca.trim());
  useEffect(() => setPage(1), [caixa, q]);

  const config = useCarga(() => get<CorreioConfiguracao>(`${API}/configuracao`), [], 60_000);
  const lista = useCarga(
    () => get<CorreioPagina>(`${API}/conversas?${new URLSearchParams({ caixa, q, page: String(page), per_page: String(POR_PAGINA) })}`),
    [caixa, q, page],
    60_000,
  );
  const [compor, setCompor] = useState<Composicao | null>(null);
  const [gerenciar, setGerenciar] = useState(false);
  const mudou = () => { lista.recarregar(); config.recarregar(); };
  const titulos = [...(config.dados?.enderecos.map((e) => ({ id: e.local, nome: e.nome })) ?? []), ...FIXAS];
  const nomeCaixa = titulos.find((c) => c.id === caixa)?.nome ?? "Mensagens";
  const paginas = lista.dados ? Math.max(1, Math.ceil(lista.dados.total / POR_PAGINA)) : 1;
  // arquivar ou excluir pode esvaziar a última página: volta para a que existe
  useEffect(() => { if (lista.dados && page > paginas) setPage(paginas); }, [lista.dados, page, paginas]);

  return (
    <section className={`scr correio${id ? " lendo" : ""}`} aria-labelledby="h-correio">
      <div className="page-head">
        <h1 id="h-correio" tabIndex={-1}>E-mail da empresa</h1>
        <div className="actions">
          <button type="button" className="btn" disabled={!config.dados} onClick={() => setGerenciar(true)}>Gerenciar endereços</button>
          <button type="button" className="btn primary" id="cm-escrever" disabled={!config.dados?.envio_ligado} onClick={() => setCompor({ tipo: "novo" })}>Escrever e-mail</button>
        </div>
      </div>
      <Estado c={config} linhas={5}>{(cfg) => (
        <>
          {cfg.recebimento_configurado ? null : (
            <div className="cm-aviso" role="status"><b>Recebimento de e-mail não configurado</b><p>Este servidor ainda não recebe mensagens. Configure o segredo e o domínio do e-mail da empresa.</p></div>
          )}
          {cfg.envio_ligado ? null : (
            <div className="cm-aviso" role="status"><b>Envio de e-mail desativado</b><p>As mensagens recebidas podem ser lidas. Escrever, responder e agendar ficam indisponíveis até o envio ser ativado no servidor.</p></div>
          )}
          <div className="card cm-quadro">
            <nav className="cm-caixas" aria-label="Caixas de e-mail">
              {titulos.map((c) => (
                <a key={c.id} href={linkDe(c.id)} aria-current={caixa === c.id ? "page" : undefined}>
                  <span>{c.nome}</span>
                  {cfg.nao_lidas[c.id] ? <span className="cm-conta num">{num(cfg.nao_lidas[c.id])}<span className="sr"> não lidas</span></span> : null}
                </a>
              ))}
            </nav>
            <div className="cm-lista">
              <div className="cm-busca">
                <input type="search" className="in" aria-label="Buscar mensagens" placeholder="Buscar por assunto, remetente ou texto…" maxLength={200} value={busca} onChange={(e) => setBusca(e.target.value)} />
              </div>
              <h2 className="sr">Mensagens da caixa {nomeCaixa}</h2>
              <Estado c={lista} linhas={5}>{(l) => l.items.length === 0 ? (
                <div className="cm-vazio">
                  <Vazio titulo={q ? "Nenhuma mensagem encontrada" : `Nenhuma mensagem em ${nomeCaixa}`} texto={q ? "Nenhuma mensagem desta caixa corresponde à busca." : "As mensagens desta caixa aparecem aqui."} />
                </div>
              ) : (
                <ul className="list">{l.items.map((c) => <Linha key={c.id} c={c} caixa={caixa} atual={c.id === id} />)}</ul>
              )}</Estado>
              {paginas > 1 ? (
                <div className="cm-paginas">
                  <button type="button" className="btn sm" disabled={page <= 1} onClick={() => setPage(page - 1)}>Página anterior</button>
                  <span className="muted num">Página {page} de {paginas}</span>
                  <button type="button" className="btn sm" disabled={page >= paginas} onClick={() => setPage(page + 1)}>Próxima página</button>
                </div>
              ) : null}
            </div>
            <div className="cm-leitura">
              {id ? (
                <Leitura key={id} id={id} caixa={caixa} config={cfg} aoMudar={mudou} compor={setCompor} recarga={compor === null} />
              ) : (
                <div className="cm-vazio"><Vazio titulo="Nenhuma mensagem selecionada" texto="Selecione uma mensagem na lista para ler." /></div>
              )}
            </div>
          </div>
          <p className="hint">Espaço usado pelo e-mail: {bytes(cfg.ocupado_bytes)} de {bytes(cfg.teto_bytes)}.</p>
          {compor ? (
            <Compor c={compor} config={cfg} fechar={() => setCompor(null)} enviado={(r) => {
              setCompor(null);
              mudou();
              if (compor.tipo !== "novo") return;
              setBusca("");
              irDepois(linkDe("enviados", r.conversa_id));
            }} />
          ) : null}
          <Gerenciar aberta={gerenciar} fechar={() => setGerenciar(false)} config={cfg} aoMudar={config.recarregar} />
        </>
      )}</Estado>
    </section>
  );
}

function Linha({ c, caixa, atual }: { c: CorreioConversa; caixa: string; atual: boolean }) {
  const nova = c.estado === "nova";
  return (
    <li>
      <a className={`cm-linha${nova ? " nova" : ""}`} href={linkDe(caixa, c.id)} aria-current={atual ? "true" : undefined}>
        <span className="cm-quem"><span>{c.participante_nome || enderecoVisivel(c.participante)}</span><time dateTime={c.ultima_mensagem_em}>{relativo(c.ultima_mensagem_em)}</time></span>
        <span className="cm-assunto">{c.assunto || "Sem assunto"}</span>
        <span className="cm-meta">
          {c.participante_nome ? <span>{enderecoVisivel(c.participante)}</span> : null}
          {nova ? <Chip tom="info">Não lida</Chip> : null}
          {c.mensagens > 1 ? <span className="num">{c.mensagens} mensagens</span> : null}
          {c.anexos > 0 ? <span className="num">{c.anexos === 1 ? "1 anexo" : `${c.anexos} anexos`}</span> : null}
        </span>
      </a>
    </li>
  );
}

type Acao = { tipo: "excluir" } | { tipo: "guardar"; rota: "arquivar" | "descartar" } | { tipo: "bloquear"; m: CorreioMensagem } | { tipo: "chamado"; m: CorreioMensagem } | null;

function Leitura({ id, caixa, config, aoMudar, compor, recarga }: { id: string; caixa: string; config: CorreioConfiguracao; aoMudar: () => void; compor: (c: Composicao) => void; recarga: boolean }) {
  const toast = useToast();
  const focar = useFocoDepois();
  const irDepois = useIrDepois();
  const d = useCarga(() => get<CorreioDetalhe>(`${API}/conversas/${id}`), [id]);
  const [acao, setAcao] = useState<Acao>(null);
  const [erro, setErro] = useState("");
  const titulo = useRef<HTMLHeadingElement>(null);
  const conversa = d.dados?.conversa;

  // resposta enviada ou agendada: relê a conversa quando a janela fecha
  const antes = useRef(recarga);
  useEffect(() => {
    if (recarga && !antes.current) d.recarregar();
    antes.current = recarga;
  }, [recarga]);

  // no celular, a conversa toma o lugar da lista: o foco e a rolagem vão para o começo dela
  useEffect(() => {
    if (!conversa?.id || !window.matchMedia("(max-width: 899px)").matches) return;
    window.scrollTo(0, 0);
    titulo.current?.focus({ preventScroll: true });
  }, [conversa?.id]);

  useEffect(() => {
    if (conversa?.estado !== "nova") return;
    post(`${API}/conversas/${conversa.id}/lida`).then(aoMudar, () => {});
  }, [conversa?.id]);

  async function executar(fn: () => Promise<unknown>, ok: string) {
    setErro("");
    try {
      await fn();
      toast(ok);
      d.recarregar();
      aoMudar();
    } catch (e) {
      setErro(msgErro(e, "Não foi possível concluir a ação."));
    }
  }

  // conversa guardada não envia depois: com envio agendado, a pessoa confirma antes e o servidor o cancela
  const agendadas = d.dados?.itens.filter((m) => m.estado_envio === "agendada").length ?? 0;
  const FEITO = { arquivar: "Conversa arquivada", descartar: "Conversa descartada" };
  const guardar = (rota: "arquivar" | "descartar") => {
    if (agendadas) setAcao({ tipo: "guardar", rota });
    else void executar(() => post(`${API}/conversas/${id}/${rota}`, {}), FEITO[rota]);
  };
  const desfazer = (rota: "arquivar" | "descartar", ok: string) => executar(() => post(`${API}/conversas/${id}/${rota}`, { desfazer: true }), ok);

  const voltar = <a className="btn sm cm-voltar" href={linkDe(caixa)}>Voltar às mensagens</a>;
  if (d.erro && !d.dados) return <div className="cm-vazio">{voltar}<ErroCaixa erro={d.erro} tentar={d.recarregar} /></div>;
  if (!d.dados || !conversa) return <div className="cm-vazio">{voltar}<Esqueleto linhas={5} /></div>;
  const arquivada = conversa.estado === "arquivada";
  const descartada = conversa.estado === "descartada";

  return (
    <article className="cm-conversa" aria-labelledby="cm-titulo">
      <div className="cm-topo">
        {voltar}
        <h2 id="cm-titulo" ref={titulo} tabIndex={-1}>{conversa.assunto || "Sem assunto"}</h2>
        <div className="cm-acoes">
          {descartada ? null : (
            <button type="button" className="btn sm" onClick={() => (arquivada ? void desfazer("arquivar", "Conversa devolvida à caixa") : guardar("arquivar"))}>
              {arquivada ? "Desarquivar conversa" : "Arquivar conversa"}
            </button>
          )}
          <button type="button" className="btn sm" onClick={() => (descartada ? void desfazer("descartar", "Conversa restaurada") : guardar("descartar"))}>
            {descartada ? "Restaurar conversa" : "Descartar conversa"}
          </button>
          <button type="button" className="btn sm danger" onClick={() => setAcao({ tipo: "excluir" })}>Excluir conversa</button>
          {conversa.chamado_id ? <a className="btn sm" href="#suporte">Ver chamado aberto</a> : null}
        </div>
        {descartada ? <p className="hint">Conversas descartadas são excluídas após 30 dias.</p> : null}
        {erro ? <div className="form-err" role="alert">{erro}</div> : null}
      </div>
      <ol className="cm-mensagens">
        {d.dados.itens.map((m) => (
          <Mensagem key={m.id} m={m} envio={config.envio_ligado} temChamado={!!conversa.chamado_id}
            responder={() => compor({ tipo: "resposta", conversa, m })}
            bloquear={() => setAcao({ tipo: "bloquear", m })}
            chamado={() => setAcao({ tipo: "chamado", m })}
            cancelar={() => executar(() => post(`${API}/mensagens/${m.id}/cancelar`), "Envio agendado cancelado")} />
        ))}
      </ol>
      {acao?.tipo === "excluir" ? (
        <ModalMotivo id="cm-excluir" titulo="Excluir conversa" perigo botao="Excluir conversa"
          texto={`As mensagens e os anexos desta conversa são apagados e não podem ser recuperados. A cópia enviada ao Gmail não é alterada.${agendadas ? " Os envios agendados desta conversa são cancelados." : ""}`}
          aoConfirmar={async (motivo) => {
            await chamar("DELETE", `${API}/conversas/${id}`, { motivo });
            setAcao(null);
            toast("Conversa excluída");
            aoMudar();
            irDepois(linkDe(caixa));
            focar("h-correio");
          }} fechar={() => setAcao(null)} />
      ) : null}
      {acao?.tipo === "guardar" ? (
        <ModalForm id="cm-guardar" semMotivo titulo={acao.rota === "arquivar" ? "Arquivar conversa" : "Descartar conversa"}
          texto={agendadas === 1 ? "O envio agendado será cancelado." : `Os ${num(agendadas)} envios agendados serão cancelados.`}
          botao={acao.rota === "arquivar" ? "Arquivar e cancelar envio" : "Descartar e cancelar envio"}
          enviar={async () => {
            await post(`${API}/conversas/${id}/${acao.rota}`, {});
            setAcao(null);
            toast(FEITO[acao.rota]);
            d.recarregar();
            aoMudar();
          }} fechar={() => setAcao(null)} />
      ) : null}
      {acao?.tipo === "bloquear" ? <Bloquear m={acao.m} fechar={() => setAcao(null)} feito={() => { setAcao(null); toast("Remetente bloqueado"); }} /> : null}
      {acao?.tipo === "chamado" ? <AbrirChamado conversa={id} m={acao.m} fechar={() => setAcao(null)} feito={(n) => { setAcao(null); toast(`Chamado #${n} aberto`); d.recarregar(); }} /> : null}
    </article>
  );
}

function estadoDoEnvio(m: CorreioMensagem): { tom: "ok" | "warn" | "bad" | "info" | ""; chip: string; texto?: string } {
  if (m.erro_envio === "bloqueio_provedor") return { tom: "bad", chip: "Não enviado", texto: "O endereço está na lista de bloqueio do provedor de e-mail." };
  switch (m.estado_envio) {
    case "enviada": return { tom: "ok", chip: "Enviado", texto: m.enviada_em ? `Enviado em ${dataHora(m.enviada_em)}.` : undefined };
    case "agendada": return { tom: "info", chip: "Envio agendado", texto: `Será enviado em ${dataHora(m.agendada_para)}.` };
    case "enviando": return { tom: "info", chip: "Enviando" };
    case "incerta": return { tom: "warn", chip: "Envio incerto", texto: "A entrega começou e não houve confirmação. O envio não é repetido automaticamente: confirme com o destinatário antes de reenviar." };
    case "recusada": return { tom: "bad", chip: "Não enviado", texto: "Não foi possível enviar a mensagem." };
    case "cancelada": return { tom: "", chip: "Envio cancelado" };
    default: return { tom: "", chip: "" };
  }
}

function Mensagem({ m, envio, temChamado, responder, bloquear, chamado, cancelar }: {
  m: CorreioMensagem; envio: boolean; temChamado: boolean; responder: () => void; bloquear: () => void; chamado: () => void; cancelar: () => void;
}) {
  const toast = useToast();
  const entrada = m.sentido === "entrada";
  const saida = entrada ? null : estadoDoEnvio(m);
  const enderecos = entrada ? enderecosNoTexto(m.texto) : [];
  async function copiar(url: string) {
    toast((await copiarTexto(url)) ? "Endereço copiado" : "Não foi possível copiar. Selecione o endereço e copie.");
  }
  return (
    <li className={`cm-msg ${m.sentido}`}>
      <header>
        <div className="cm-de">
          <b>{entrada ? m.de_nome || enderecoVisivel(m.de) : "Nitrous"}</b>
          <span className="cm-end">{enderecoVisivel(m.de)}</span>
        </div>
        {entrada ? <Chip tom={m.remetente_confirmado ? "ok" : "warn"}>{m.remetente_confirmado ? "Remetente confirmado" : "Remetente não confirmado"}</Chip> : saida?.chip ? <Chip tom={saida.tom}>{saida.chip}</Chip> : null}
        <dl>
          <dt>Para</dt><dd>{m.para}</dd>
          {m.cc ? <><dt>Cópia</dt><dd>{m.cc}</dd></> : null}
          <dt>Data</dt><dd><time dateTime={m.recebida_em}>{dataHora(m.recebida_em)}</time></dd>
        </dl>
      </header>
      {saida?.texto ? <p className="cm-nota">{saida.texto}</p> : null}
      {m.reply_to_difere ? <p className="cm-alerta" role="note"><Icone nome="alert" tam={16} /><span>O remetente pede a resposta em outro endereço: <b>{enderecoVisivel(m.reply_to)}</b>. Confira antes de responder.</span></p> : null}
      {LEITURA[m.leitura] ? <p className="cm-alerta" role="note"><Icone nome="alert" tam={16} /><span>{LEITURA[m.leitura]}</span></p> : null}
      {m.texto ? <div className="cm-texto">{m.texto}</div> : <p className="muted">Mensagem sem texto.</p>}
      {entrada ? <p className="hint">Exibido somente o texto. Formatação, imagens e links ocultos do remetente não são mostrados.</p> : null}
      {enderecos.length ? (
        <div className="cm-bloco">
          <h3>Endereços citados na mensagem</h3>
          <ul>{enderecos.map((e) => (
            <li key={e.url}>
              <span className="cm-mid"><b>{e.dominio}</b><span>{e.url}</span></span>
              <button type="button" className="btn sm" aria-label={`Copiar endereço de ${e.dominio}`} onClick={() => copiar(e.url)}>Copiar endereço</button>
            </li>
          ))}</ul>
        </div>
      ) : null}
      {m.anexos.length ? (
        <div className="cm-bloco">
          <h3>Anexos</h3>
          <ul>{m.anexos.map((a) => <Anexo key={a.id} a={a} />)}</ul>
          <p className="hint">Não há antivírus: abra somente arquivos de quem você conhece.</p>
        </div>
      ) : null}
      <div className="cm-acoes">
        {m.estado_envio === "agendada" ? <button type="button" className="btn sm danger" onClick={cancelar}>Cancelar envio agendado</button> : null}
        <button type="button" className="btn sm primary" disabled={!envio} onClick={responder}>Responder mensagem</button>
        {entrada && !temChamado ? <button type="button" className="btn sm" onClick={chamado}>Abrir chamado</button> : null}
        {entrada ? <button type="button" className="btn sm" onClick={bloquear}>Bloquear remetente</button> : null}
      </div>
    </li>
  );
}

function Anexo({ a }: { a: CorreioAnexo }) {
  const toast = useToast();
  const [ocupado, setOcupado] = useState(false);
  async function salvar() {
    setOcupado(true);
    try {
      // blob-url:ok revogada 60 s depois, já com o download iniciado (o console não importa o useUrlLocal do web)
      const url = URL.createObjectURL(await baixar(`${API}/anexos/${a.id}`));
      const link = Object.assign(document.createElement("a"), { href: url, download: a.nome });
      link.click();
      setTimeout(() => URL.revokeObjectURL(url), 60_000);
    } catch (e) {
      toast(msgErro(e, "Não foi possível baixar o anexo."));
    } finally {
      setOcupado(false);
    }
  }
  return (
    <li>
      <span className="cm-mid">
        <b>{a.nome}</b>
        <span className="num">{bytes(a.tamanho)}</span>
        {AVISO_ANEXO[a.aviso] ? <span className="cm-perigo">{AVISO_ANEXO[a.aviso]}</span> : null}
      </span>
      <button type="button" className="btn sm" aria-label={`Baixar anexo ${a.nome}`} aria-busy={ocupado} disabled={ocupado} onClick={salvar}>Baixar anexo</button>
    </li>
  );
}

function Bloquear({ m, fechar, feito }: { m: CorreioMensagem; fechar: () => void; feito: () => void }) {
  const [remetente, setRemetente] = useState(m.de);
  const dominio = "@" + m.de.split("@").pop();
  return (
    <ModalMotivo id="cm-bloquear" titulo="Bloquear remetente" botao="Bloquear remetente" perigo valido={remetente.trim().length >= 2}
      texto="As próximas mensagens deste endereço ou domínio não são guardadas no console."
      campos={
        <label className="field">Remetente bloqueado
          <select className="sel" value={remetente} onChange={(e) => setRemetente(e.target.value)}>
            <option value={m.de}>Somente {m.de}</option>
            <option value={dominio}>Todo o domínio {dominio}</option>
          </select>
        </label>
      }
      aoConfirmar={async (motivo) => { await post(`${API}/bloqueios`, { remetente, motivo }); feito(); }} fechar={fechar} />
  );
}

function AbrirChamado({ conversa, m, fechar, feito }: { conversa: string; m: CorreioMensagem; fechar: () => void; feito: (numero: number) => void }) {
  const previa = useCarga(() => get<CorreioChamadoPrevia>(`${API}/conversas/${conversa}/chamado?mensagem=${m.id}`), [m.id]);
  const [empresa, setEmpresa] = useState("");
  const p = previa.dados;
  if (!p?.disponivel)
    return (
      <Camada aberta fechar={fechar} tipo="modal" rotuloId="cm-chamado">
        <h2 id="cm-chamado">Abrir chamado de suporte</h2>
        {previa.erro ? <ErroCaixa erro={previa.erro} tentar={previa.recarregar} /> : p ? <p>{p.motivo} O chamado só é aberto quando o remetente confirmado é usuário ativo de uma empresa.</p> : <Esqueleto />}
        <div className="foot"><button type="button" className="btn" data-foco onClick={fechar}>Fechar</button></div>
      </Camada>
    );
  const escolhida = empresa || p.empresas[0].id;
  return (
    <ModalMotivo id="cm-chamado" titulo="Abrir chamado de suporte" botao="Abrir chamado"
      texto="O chamado é criado na empresa em nome de quem escreveu. Os anexos não são incluídos."
      campos={
        <>
          <label className="field">Empresa
            <select className="sel" value={escolhida} onChange={(e) => setEmpresa(e.target.value)}>
              {p.empresas.map((e) => <option key={e.id} value={e.id}>{e.nome}</option>)}
            </select>
          </label>
          <div className="cm-previa" role="group" aria-label="Conteúdo que a empresa passará a ver">
            <b>{p.assunto}</b>
            <div className="cm-texto">{p.texto}</div>
          </div>
        </>
      }
      aoConfirmar={async (motivo) => {
        const r = await post<{ numero: number }>(`${API}/conversas/${conversa}/chamado`, { mensagem_id: m.id, empresa_id: escolhida, motivo });
        feito(r.numero);
      }} fechar={fechar} />
  );
}

export type Composicao = { tipo: "novo" } | { tipo: "resposta"; conversa: CorreioConversa; m: CorreioMensagem };

const emBase64 = (f: File) =>
  new Promise<string>((ok, falha) => {
    const r = new FileReader();
    r.onload = () => ok(String(r.result).split(",")[1] ?? "");
    r.onerror = () => falha(new ErroDeCampo({ anexos: `Não foi possível ler o arquivo ${f.name}.` }));
    r.readAsDataURL(f);
  });

const AVISO_ENVIO: Record<string, string> = {
  enviada: "E-mail enviado",
  agendada: "Envio agendado",
  incerta: "Envio incerto: confirme com o destinatário antes de reenviar",
  recusada: "O e-mail não foi enviado",
  enviando: "Envio em andamento",
};

function Compor({ c, config, fechar, enviado }: { c: Composicao; config: CorreioConfiguracao; fechar: () => void; enviado: (r: CorreioEnviado) => void }) {
  const toast = useToast();
  const ativos = config.enderecos.filter((e) => e.ativo);
  const resposta = c.tipo === "resposta" ? c : null;
  const assinatura = (local: string) => {
    const a = config.enderecos.find((e) => e.local === local)?.assinatura.trim();
    return a ? `\n\n${a}` : "";
  };
  const inicial = resposta ? resposta.conversa.caixa : "contato";
  // na resposta, o remetente é o da caixa; em «Outros endereços», ou com o endereço dela desativado, a pessoa escolhe
  const desativado = !!resposta && inicial !== "outros" && !ativos.some((e) => e.local === inicial);
  const precisaDe = !resposta || inicial === "outros" || desativado;
  // o id acompanha o formulário: repetir o envio depois de uma falha de rede não envia duas vezes
  const [idEnvio] = useState(() => crypto.randomUUID());
  const [de, setDe] = useState(ativos.find((e) => e.local === inicial)?.local ?? ativos[0]?.local ?? "");
  const [para, setPara] = useState(resposta?.m.responder_para ?? "");
  const [cc, setCc] = useState("");
  const [assunto, setAssunto] = useState("");
  const [texto, setTexto] = useState(() => assinatura(resposta ? (precisaDe ? de : inicial) : de));
  // o que o sistema pôs no campo (assinatura ou modelo): diferente disso, o texto foi digitado
  const [aplicado, setAplicado] = useState(texto);
  const [modeloPedido, setModeloPedido] = useState<CorreioModelo | null>(null);
  const [arquivos, setArquivos] = useState<File[]>([]);
  const [ciente, setCiente] = useState(false);
  const [agendar, setAgendar] = useState(false);
  const [quando, setQuando] = useState("");
  const modelos = useCarga(() => get<CorreioModelo[]>(`${API}/modelos`), []);

  const sugerido = resposta?.m.responder_para ?? "";
  const citado = resposta && !sugerido ? resposta.m.de : "";
  const foraDoSugerido = !!resposta && para.trim() !== "" && para.trim().toLowerCase() !== sugerido.toLowerCase();

  function conferir(): Erros {
    const f: Erros = {};
    if (!para.trim()) f.para = "Informe o destinatário.";
    if (!resposta && !assunto.trim()) f.assunto = "Informe o assunto.";
    if (!texto.trim()) f.texto = "Informe a mensagem.";
    if (foraDoSugerido && !ciente) f.ciente = "Confirme o destinatário para enviar.";
    if (arquivos.length > MAX_ANEXOS) f.anexos = "No máximo 10 anexos.";
    else if (arquivos.reduce((s, a) => s + a.size, 0) > MAX_BYTES_ANEXOS) f.anexos = "Os anexos somam mais de 4 MB.";
    if (agendar && !(quando && new Date(quando).getTime() > Date.now() + 60_000)) f.agendar_para = "Informe uma data e hora futuras.";
    return f;
  }

  async function enviar() {
    const f = conferir();
    if (Object.keys(f).length) throw new ErroDeCampo(f);
    const corpo = {
      id: idEnvio,
      para: para.trim(),
      cc: cc.split(/[,;]/).map((x) => x.trim()).filter(Boolean),
      texto,
      anexos: await Promise.all(arquivos.map(async (a) => ({ nome: a.name, dados: await emBase64(a) }))),
      ...(agendar ? { agendar_para: new Date(quando).toISOString() } : {}),
    };
    const r = resposta
      ? await post<CorreioEnviado>(`${API}/conversas/${resposta.conversa.id}/responder`, { ...corpo, mensagem_id: resposta.m.id, ...(precisaDe ? { de } : {}), ciente_remetente_nao_confirmado: foraDoSugerido && ciente })
      : await post<CorreioEnviado>(`${API}/mensagens`, { ...corpo, de, assunto: assunto.trim() });
    toast(AVISO_ENVIO[r.estado] ?? "E-mail registrado");
    enviado(r);
  }

  function aplicarModelo(m: CorreioModelo) {
    const novo = m.texto + assinatura(precisaDe ? de : inicial);
    if (!resposta && m.assunto && !assunto.trim()) setAssunto(m.assunto);
    setTexto(novo);
    setAplicado(novo);
    setModeloPedido(null);
  }
  function usarModelo(id: string) {
    const m = modelos.dados?.find((x) => x.id === id);
    if (!m) return;
    if (texto.trim() && texto !== aplicado) setModeloPedido(m);
    else aplicarModelo(m);
  }
  // a assinatura acompanha o remetente escolhido, sem mexer no que foi digitado antes dela
  function mudarDe(novo: string) {
    const velha = assinatura(de);
    const trocar = (t: string) => (t.endsWith(velha) ? t.slice(0, t.length - velha.length) + assinatura(novo) : t);
    setTexto(trocar);
    setAplicado(trocar);
    setDe(novo);
  }

  return (
    <ModalForm id="cm-compor" larga semMotivo aviso="O envio é registrado na auditoria." titulo={resposta ? "Responder e-mail" : "Novo e-mail"}
      botao={agendar ? "Agendar envio" : resposta ? "Enviar resposta" : "Enviar e-mail"} falha="Não foi possível enviar o e-mail."
      enviar={enviar} fechar={fechar}>
      {(erros) => (
        <>
          {precisaDe ? (
            <Campo nome="de" rotulo="Remetente" erros={erros} dica={desativado ? "O endereço desta caixa está desativado. Selecione outro remetente." : undefined} inteiro>
              {(p) => (
                <select className="sel" value={de} onChange={(e) => mudarDe(e.target.value)} {...p}>
                  {ativos.map((e) => <option key={e.id} value={e.local}>{e.nome} · {e.endereco}</option>)}
                </select>
              )}
            </Campo>
          ) : null}
          <Texto nome="para" rotulo="Destinatário" type="email" inputMode="email" spellCheck={false} erros={erros} inteiro valor={para} mudar={setPara} />
          {citado ? (
            <div className="pl-cheio cm-alerta" role="note">
              <Icone nome="alert" tam={16} />
              <span>O remetente desta mensagem não foi confirmado. Endereço informado na mensagem: <b>{enderecoVisivel(citado)}</b></span>
              <button type="button" className="btn sm" data-altera onClick={() => setPara(citado)}>Usar este endereço</button>
            </div>
          ) : null}
          {foraDoSugerido ? (
            <div className="pl-cheio">
              <Marca marcado={ciente} mudar={setCiente} name="ciente" aria-invalid={erros.ciente ? true : undefined}>Conferi o destinatário e desejo enviar para este endereço</Marca>
              {erros.ciente ? <span className="form-err">{erros.ciente}</span> : null}
            </div>
          ) : null}
          <Texto nome="cc" rotulo="Cópia para (opcional)" erros={erros} inteiro valor={cc} mudar={setCc} spellCheck={false} dica="Separe os endereços por vírgula." />
          {resposta ? (
            <p className="pl-cheio cm-nota">Assunto: Re: {resposta.m.assunto || "sem assunto"}</p>
          ) : (
            <Texto nome="assunto" rotulo="Assunto" erros={erros} inteiro valor={assunto} mudar={setAssunto} maxLength={200} />
          )}
          {modelos.dados?.length ? (
            <label className="field pl-cheio">Modelo de mensagem
              <select className="sel" value="" onChange={(e) => usarModelo(e.target.value)}>
                <option value="">Selecionar modelo…</option>
                {modelos.dados.map((m) => <option key={m.id} value={m.id}>{m.nome}</option>)}
              </select>
            </label>
          ) : null}
          {modeloPedido ? (
            <div className="pl-cheio cm-alerta" role="alert">
              <span>O modelo «{modeloPedido.nome}» substitui o texto já digitado.</span>
              <button type="button" className="btn sm" data-altera onClick={() => aplicarModelo(modeloPedido)}>Substituir pelo modelo</button>
              <button type="button" className="btn sm" onClick={() => setModeloPedido(null)}>Manter texto digitado</button>
            </div>
          ) : null}
          <Campo nome="texto" rotulo="Mensagem" erros={erros} inteiro>
            {(p) => <textarea className="ta cm-corpo" maxLength={20000} value={texto} onChange={(e) => setTexto(e.target.value)} {...p} />}
          </Campo>
          <Campo nome="anexos" rotulo="Anexos (opcional, até 4 MB no total)" erros={erros} inteiro>
            {(p) => <input className="cm-arquivo" type="file" multiple onChange={(e) => setArquivos([...(e.target.files ?? [])])} {...p} />}
          </Campo>
          <div className="pl-cheio"><Marca marcado={agendar} mudar={setAgendar}>Agendar o envio</Marca></div>
          {agendar ? <Texto nome="agendar_para" rotulo="Data e hora do envio" type="datetime-local" erros={erros} inteiro valor={quando} mudar={setQuando} /> : null}
        </>
      )}
    </ModalForm>
  );
}
