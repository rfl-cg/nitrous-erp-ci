import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErro } from "../../lib/erro";
import { ArrowLeft, ArrowSquareOut, ChatCircleText, Funnel, MagnifyingGlass, PaperPlaneRight, Pencil, Plus, Receipt, Trash, Warning, X } from "@phosphor-icons/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, useEffect, useMemo, useRef, useState } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { useEstadoDaTela, useReiniciarNaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { SEM_ITENS } from "../../lib/sem-itens";
import { api, useCan } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Button, Empty, Field, Modal, Select, Spinner, useToast, Textarea } from "../../ui/ui";
import { ErroApoio, ErroCarregar, erroDoDetalhe, ErroOpcoes, opcoesFalharam, type ConsultaComErro } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { linkWeb } from "../../lib/links";
import { diaHoraBR } from "../../lib/format";
import { haTempoNunca } from "../../lib/datas";
import { CanaisPagina, type Conversa, type Pergunta, type RespostaRapida, MarcaCanal, Selo, Paginas, useContas, useConfirmarExclusaoDeRapida } from "./comum";
import { ComMicrofone } from "../../ui/Microfone";
import {
  contatoNoTexto,
  prazoTexto,
  useAcoesConversaCanal,
  useConversasCanaisQuery,
  useDetalheConversaCanalQuery,
  usePerguntasCanaisQuery,
  useResponderPerguntaCanal,
  useRespostasRapidasQuery,
  useResumoPerguntasQuery,
  type AbaPerguntas,
  useRascunhoDaResposta,
} from "./perguntas-regras";

export { contatoNoTexto };
const PerguntasCanaisCelular = lazy(() => import("./celular/PerguntasCanaisCelular").then((m) => ({ default: m.PerguntasCanaisCelular })));

// CV-09: aba «Perguntas e mensagens». Caixa de duas colunas (lista e conversa; no celular, uma de cada vez), respostas rápidas,
// aviso de contato e de tamanho antes de enviar (o canal bloqueia telefone, e-mail e site) e atalho para o anúncio e o pedido.

type Aba = AbaPerguntas;

function Bolha({ me, texto, rodape }: { me?: boolean; texto: string; rodape: string }) {
  return <div className={`cv-bub ${me ? "me" : ""}`}><p>{texto}</p><small>{rodape}</small></div>;
}

/** Caixa de resposta: modelos rápidos, contador, aviso de contato e envio. */
function Resposta({ chave, max, rapidas, pode, enviando, aoEnviar, rotulo, aviso, testid }: {
  chave: string; max: number; rapidas: RespostaRapida[]; pode: boolean; enviando: boolean; aoEnviar: (t: string) => Promise<unknown>; rotulo: string; aviso?: string; testid: string;
}) {
  const [texto, setTexto, limparEnviado] = useRascunhoDaResposta(chave);
  const contato = contatoNoTexto(texto);
  const tamanho = Array.from(texto.trim()).length;
  const longo = max > 0 && tamanho > max;
  const ref = useRef<HTMLTextAreaElement>(null);
  if (!pode) return <div className="cv-th-f"><p className="cv-muted">Você pode ler, mas não responder. Solicite a permissão «Responder perguntas e mensagens dos canais».</p></div>;
  return (
    <div className="cv-th-f">
      {rapidas.length > 0 && (
        <div className="cv-qr" role="group" aria-label="Respostas rápidas">
          {rapidas.map((r) => (
            <button key={r.id} type="button" className="chip on" onClick={() => { setTexto(r.texto); ref.current?.focus(); }} data-testid="resposta-rapida" title={r.texto}>{r.titulo}</button>
          ))}
        </div>
      )}
      <textarea ref={ref} value={texto} onChange={(e) => setTexto(e.target.value)} rows={4} placeholder={rotulo} aria-label="Resposta" data-testid={`${testid}-texto`} aria-invalid={!!contato || longo} />
      <div className="cv-th-acoes">
        <div className="cv-th-dica">
          {contato ? <span className="cv-aviso-txt" role="alert" data-testid={`${testid}-contato`}><Warning className="ic" aria-hidden />O canal não permite {contato}. Remova-o para enviar.</span>
            : <span className="cv-sub">{aviso ?? "Não inclua telefone, e-mail ou links: o canal bloqueia."}</span>}
          {max > 0 && <span className={`cv-cont ${longo ? "cv-neg" : ""}`} data-testid={`${testid}-contador`}>{tamanho}/{max}</span>}
        </div>
        <Button className="primary" carregando={enviando} disabled={!texto.trim() || !!contato || longo} onClick={() => aoEnviar(texto).then(() => limparEnviado(texto), () => undefined)} data-testid={`${testid}-enviar`}>
          Responder<PaperPlaneRight className="ic" />
        </Button>
      </div>
    </div>
  );
}

/** `q`: a consulta das respostas rápidas; se nunca carregou, o modal avisa em vez de dizer «Nenhuma resposta rápida ainda» (UX-27). */
function ModalRespostasRapidas({ aberto, onFechar, lista, q }: { aberto: boolean; onFechar: () => void; lista: RespostaRapida[]; q: ConsultaComErro }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [edit, setEdit] = useState<string | null>(null);
  const [titulo, setTitulo] = useState("");
  const [texto, setTexto] = useState("");
  const [erro, setErro] = useState("");
  const contato = contatoNoTexto(texto);
  function limpar() { setEdit(null); setTitulo(""); setTexto(""); setErro(""); }
  const salvar = useMutation({
    mutationFn: () => edit
      ? api.call(api.client.PUT("/canais/respostas-rapidas/{id}", { params: { path: { id: edit } }, body: { titulo, texto } }))
      : api.call(api.client.POST("/canais/respostas-rapidas", { body: { titulo, texto } })),
    onSuccess: () => { toast("Resposta rápida salva."); limpar(); qc.invalidateQueries({ queryKey: ["canais", "rapidas"] }); },
    onError: (e) => setErro(msgErro(e)),
  });
  const excluir = useMutation({
    mutationFn: (id: string) => api.call(api.client.DELETE("/canais/respostas-rapidas/{id}", { params: { path: { id } } })),
    onSuccess: () => { toast("Resposta rápida excluída."); qc.invalidateQueries({ queryKey: ["canais", "rapidas"] }); },
    onError: (e) => toast(msgErro(e)),
  });
  const exclusao = useConfirmarExclusaoDeRapida();
  async function pedirExclusao(r: RespostaRapida) {
    if (await exclusao.confirmar(r)) excluir.mutate(r.id);
  }
  return (
    <>
    <Modal open={aberto} onClose={() => { limpar(); onFechar(); }} title="Respostas rápidas" footer={<button className="btn primary" onClick={() => { limpar(); onFechar(); }}>Fechar</button>}>
      <div className="cv-form" data-testid="rapidas-modal">
        {opcoesFalharam(q) ? <ErroOpcoes q={q} oque="as respostas rápidas" /> : lista.length === 0 ? <p className="cv-muted">Nenhuma resposta rápida ainda. Cadastre respostas para as perguntas recorrentes (prazo, nota fiscal, pronta entrega).</p> : (
          <ul className="cv-rapidas">
            {lista.map((r) => (
              <li key={r.id} data-testid="rapida-item">
                <div><b>{r.titulo}</b><small>{r.texto}</small></div>
                <div className="cv-rapida-ac">
                  <button className="icon-btn" aria-label={`Editar ${r.titulo}`} onClick={() => { setEdit(r.id); setTitulo(r.titulo); setTexto(r.texto); setErro(""); }}><Pencil /></button>
                  <button className="icon-btn" aria-label={`Excluir ${r.titulo}`} onClick={() => void pedirExclusao(r)}><Trash /></button>
                </div>
              </li>
            ))}
          </ul>
        )}
        <h3 className="cv-h3">{edit ? "Editar resposta" : "Nova resposta"}</h3>
        <Field label="Nome do botão" req><input value={titulo} maxLength={60} onChange={(e) => setTitulo(e.target.value)} data-testid="rapida-titulo" /></Field>
        <Field label="Texto" req error={contato ? `O canal não permite ${contato}.` : erro || undefined}>
          <Textarea value={texto} maxLength={2000} rows={4} onChange={(e) => setTexto(e.target.value)} data-testid="rapida-texto" />
        </Field>
        <div className="cv-acoes-linha">
          <Button className="primary" carregando={salvar.isPending} disabled={!titulo.trim() || !texto.trim() || !!contato} onClick={() => salvar.mutate()} data-testid="rapida-salvar">{edit ? "Salvar" : <><Plus className="ic" />Adicionar</>}</Button>
          {edit && <button className="btn" onClick={limpar}>Cancelar</button>}
        </div>
      </div>
    </Modal>
    {exclusao.node}
    </>
  );
}

function ThreadPergunta({ p, rapidas, pode, aoVoltar, aoFiltrarAnuncio }: { p: Pergunta; rapidas: RespostaRapida[]; pode: boolean; aoVoltar: () => void; aoFiltrarAnuncio: (ext: string) => void }) {
  const responder = useResponderPerguntaCanal(p.id);
  const prazo = p.estado === "sem_resposta" ? prazoTexto(p.prazo_resposta) : null;
  return (
    <>
      <div className="cv-th-h">
        <button className="icon-btn cv-back" aria-label="Voltar à lista" onClick={aoVoltar} data-testid="pergunta-voltar"><ArrowLeft /></button>
        <MarcaCanal canal={p.canal} />
        <div className="cv-th-tit"><b>{p.anuncio_titulo}</b><div className="cv-sub">Pergunta de {p.comprador} · {p.conta_apelido}</div></div>
        <div className="cv-th-bt">
          {linkWeb(p.anuncio_link) && <a className="btn sm" href={linkWeb(p.anuncio_link)} target="_blank" rel="noopener noreferrer" data-testid="pergunta-anuncio"><ArrowSquareOut className="ic" />Abrir anúncio</a>}
          <button className="btn sm" onClick={() => aoFiltrarAnuncio(p.ext_anuncio_id)} data-testid="pergunta-filtrar-anuncio"><Funnel className="ic" />Só deste anúncio</button>
        </div>
      </div>
      <div className="cv-th-b" data-testid="pergunta-thread" data-estado={p.estado}>
        <Bolha texto={p.texto} rodape={`${p.comprador} · ${diaHoraBR(p.criada_no_canal_em)}`} />
        {p.resposta && <Bolha me texto={p.resposta} rodape={`${p.respondida_por ? p.respondida_por : "Você, no canal"} · ${diaHoraBR(p.respondida_em)}`} />}
        {p.estado === "encerrada" && <p className="cv-muted">O canal encerrou esta pergunta sem resposta.</p>}
      </div>
      {p.estado === "sem_resposta" && (
        <>
          {prazo && <div className={`cv-sla ${prazo.atrasada ? "atrasada" : ""}`}>Meta de resposta: {prazo.texto}</div>}
          <Resposta key={p.id} chave={p.id} max={p.max_resposta} rapidas={rapidas} pode={pode} enviando={responder.isPending} aoEnviar={(t) => responder.mutateAsync(t)} rotulo="Informe a resposta (visível no anúncio)…" testid="pergunta" />
        </>
      )}
    </>
  );
}

function ThreadConversa({ c, rapidas, pode, aoVoltar }: { c: Conversa; rapidas: RespostaRapida[]; pode: boolean; aoVoltar: () => void }) {
  const det = useDetalheConversaCanalQuery(c);
  const { lida, enviar } = useAcoesConversaCanal(c);
  useEffect(() => { if (c.nao_lidas > 0 && !lida.isPending) lida.mutate(); }, [c.conta_id, c.ext_pack_id, c.nao_lidas]); // eslint-disable-line react-hooks/exhaustive-deps -- marca como lida ao abrir a conversa ou chegar mensagem nova; a mutação lida muda a cada render
  const fim = useRef<HTMLDivElement>(null);
  useEffect(() => { fim.current?.scrollIntoView({ block: "end" }); }, [det.data?.mensagens.length]);
  return (
    <>
      <div className="cv-th-h">
        <button className="icon-btn cv-back" aria-label="Voltar à lista" onClick={aoVoltar} data-testid="pergunta-voltar"><ArrowLeft /></button>
        <MarcaCanal canal={c.canal} />
        <div className="cv-th-tit"><b>{c.comprador}</b><div className="cv-sub">{c.ext_pedido_id ? `Pedido ${c.ext_pedido_id}` : `Pacote ${c.ext_pack_id}`} · {c.conta_apelido}</div></div>
        <div className="cv-th-bt">
          {c.pedido_canal_id && <Link className="btn sm" to="/canais/pedidos" search={{ busca: c.ext_pedido_id } as never} data-testid="conversa-pedido"><Receipt className="ic" />Ver pedido</Link>}
          {c.pedido_id && c.numero_venda !== null && <Link className="btn sm" to="/vendas/$id" params={{ id: c.pedido_id }}>Venda nº {c.numero_venda}</Link>}
        </div>
      </div>
      <div className="cv-th-b" data-testid="conversa-thread">
        {det.isLoading ? <Spinner /> : erroDoDetalhe(det) ? <ErroCarregar q={det} oque="a conversa" /> : det.data?.mensagens.map((m) => <Bolha key={m.id} me={m.sentido === "enviada"} texto={m.texto} rodape={`${m.sentido === "enviada" ? "Você" : c.comprador} · ${diaHoraBR(m.em)}`} />)}
        <div ref={fim} />
      </div>
      <Resposta key={`${c.conta_id}|${c.ext_pack_id}`} chave={`${c.conta_id}|${c.ext_pack_id}`} max={c.max_mensagem} rapidas={rapidas} pode={pode} enviando={enviar.isPending} aoEnviar={(t) => enviar.mutateAsync(t)} rotulo="Informe a mensagem ao comprador…" aviso={c.aviso_mensagens || undefined} testid="conversa" />
    </>
  );
}

export function PerguntasCanais() {
  return <VistaPorModo celular={<PerguntasCanaisCelular />} mesa={<PerguntasCanaisMesa />} />;
}

function PerguntasCanaisMesa() {
  const can = useCan();
  const modo = useModoUI();
  const contas = useContas(can("canais.ver"));
  const [aba, setAba] = useEstadoDaTela<Aba>("perguntas:aba", "perguntas");
  const [texto, setTexto] = useEstadoDaTela("perguntas:busca", "");
  const [conta, setConta] = useEstadoDaTela("perguntas:conta", "");
  const [anuncio, setAnuncio] = useEstadoDaTela("perguntas:anuncio", "");
  const [pagina, setPagina] = useEstadoDaTela("perguntas:pagina", 1);
  const [sel, setSel] = useEstadoDaTela<string | null>("perguntas:selecao", null);
  const [rapidasAberto, setRapidasAberto] = useEstadoDaTela("perguntas:rapidas", false);
  const q = useDebouncedValor(texto.trim(), 300);
  const celular = modo === "celular";
  const pode = can("canais.perguntas.responder");

  // erro-silencioso: só os números das abas e o selo da meta de 24 h; sem eles as abas filtram igual e a lista tem o erro próprio
  const resumo = useResumoPerguntasQuery(can("canais.perguntas.ver"));
  // erro-silencioso: o erro das respostas rápidas aparece dentro do modal «Respostas rápidas»
  const rapidas = useRespostasRapidasQuery(can("canais.perguntas.ver"));
  const estado = aba === "perguntas" ? "sem_resposta" : "respondida";
  const lista = usePerguntasCanaisQuery(estado, q, conta, anuncio, pagina, can("canais.perguntas.ver") && aba !== "mensagens");
  const conversas = useConversasCanaisQuery(q, conta, pagina, can("canais.perguntas.ver") && aba === "mensagens");
  useReiniciarNaTela("perguntas", [aba, q, conta, anuncio], () => { setPagina(1); setSel(null); });

  const perguntas = lista.data?.items ?? SEM_ITENS;
  const convs = conversas.data?.items ?? [];
  const itensChave = aba === "mensagens" ? convs.map((c) => `${c.conta_id}|${c.ext_pack_id}`) : perguntas.map((p) => p.id);
  // no computador e no tablet a conversa da primeira da lista já aparece (como na prévia); no celular, só depois do toque
  const ativa = sel && itensChave.includes(sel) ? sel : !celular ? itensChave[0] ?? null : null;
  const pergunta = aba !== "mensagens" ? perguntas.find((p) => p.id === ativa) : undefined;
  const conversa = aba === "mensagens" ? convs.find((c) => `${c.conta_id}|${c.ext_pack_id}` === ativa) : undefined;
  const total = (aba === "mensagens" ? conversas.data?.total : lista.data?.total) ?? 0;
  const carregando = aba === "mensagens" ? conversas.isLoading : lista.isLoading;
  const erro = aba === "mensagens" ? conversas.isError : lista.isError;
  const aberta = celular && !!ativa && (!!pergunta || !!conversa);
  const nomeAnuncio = useMemo(() => perguntas.find((p) => p.ext_anuncio_id === anuncio)?.anuncio_titulo ?? anuncio, [perguntas, anuncio]);
  const r = resumo.data;

  return (
    <CanaisPagina
      titulo="Perguntas e mensagens"
      perm="canais.perguntas.ver"
      acoes={pode ? <button className="btn" onClick={() => setRapidasAberto(true)} data-testid="rapidas-abrir"><ChatCircleText className="ic" />Respostas rápidas</button> : undefined}
    >
      <ErroApoio consultas={[[contas, OQUE.contasCanais]]} />
      <div className="cv-barra">
        <div className="seg cv-seg" role="group" aria-label="Caixa">
          <button aria-pressed={aba === "perguntas"} onClick={() => setAba("perguntas")} data-testid="perguntas-seg-perguntas">Perguntas{r ? ` ${r.sem_resposta}` : ""}</button>
          <button aria-pressed={aba === "mensagens"} onClick={() => setAba("mensagens")} data-testid="perguntas-seg-mensagens">Mensagens pós-venda{r ? ` ${r.conversas_aguardando}` : ""}</button>
          <button aria-pressed={aba === "respondidas"} onClick={() => setAba("respondidas")} data-testid="perguntas-seg-respondidas">Respondidas</button>
        </div>
        {r && r.atrasadas > 0 && <Selo tom="cancel">{r.atrasadas} {r.atrasadas === 1 ? "passou" : "passaram"} da meta de 24 h</Selo>}
      </div>
      <div className="cv-barra">
        <label className="cv-busca"><MagnifyingGlass className="ic" aria-hidden /><ComMicrofone aoTexto={setTexto}><input value={texto} onChange={(e) => setTexto(e.target.value)} placeholder={aba === "mensagens" ? "Mensagem, comprador ou pacote" : "Pergunta, comprador ou anúncio"} aria-label="Buscar" data-testid="perguntas-busca" /></ComMicrofone></label>
        {(contas.data?.length ?? 0) > 1 && <Select value={conta} onChange={(e) => setConta(e.target.value)} placeholder="Todas as contas" options={(contas.data ?? []).map((c) => ({ value: c.id, label: c.apelido }))} aria-label="Conta" data-testid="perguntas-conta" />}
        {anuncio && aba !== "mensagens" && (
          <button className="chip on cv-chip-anuncio" onClick={() => setAnuncio("")} data-testid="perguntas-anuncio-chip" aria-label={`Remover o filtro do anúncio ${nomeAnuncio}`}><span>{nomeAnuncio}</span><X className="ic" /></button>
        )}
      </div>
      {carregando ? <Spinner /> : erro ? <Empty title="Não foi possível carregar" text="Tente novamente em instantes." /> : itensChave.length === 0 ? (
        <Empty icon={<ChatCircleText />}
          title={q || anuncio ? "Nada com esse filtro" : aba === "mensagens" ? "Nenhuma mensagem pós-venda" : aba === "perguntas" ? "Nenhuma pergunta aguardando resposta" : "Nenhuma pergunta respondida ainda"}
          text={q || anuncio ? "Altere a busca ou remova o filtro do anúncio." : aba === "mensagens" ? "As mensagens enviadas pelos compradores após a compra aparecem aqui." : "As perguntas dos compradores nos seus anúncios aparecem aqui imediatamente."} />
      ) : (
        <div className={`cv-inbox ${aberta ? "open" : ""}`} data-testid="perguntas-inbox">
          <div className="cv-qlist-w">
            <ul className="cv-qlist" data-testid="perguntas-lista" style={{ listStyle: "none", margin: 0, padding: 0 }}>
              {aba === "mensagens"
                ? convs.map((c) => {
                  const chave = `${c.conta_id}|${c.ext_pack_id}`;
                  return (
                    <li key={chave} style={{ display: "contents" }}><button className={`cv-q ${c.nao_lidas > 0 ? "un" : ""}`} aria-current={ativa === chave} onClick={() => setSel(chave)} data-testid="conversa-item" data-pacote={c.ext_pack_id}>
                      <div className="l1">{c.nao_lidas > 0 && <span className="cv-sr">não lida, </span>}{c.comprador}<time>{haTempoNunca(c.ultima_em)}</time></div>
                      <p>{c.ultimo_sentido === "enviada" ? "Você: " : ""}{c.ultima_texto}</p>
                      <div className="l3"><MarcaCanal canal={c.canal} pequena />{c.ext_pedido_id ? `Pedido ${c.ext_pedido_id}` : `Pacote ${c.ext_pack_id}`}{c.nao_lidas > 0 && <b className="cv-nl">{c.nao_lidas} {c.nao_lidas === 1 ? "nova" : "novas"}</b>}</div>
                    </button></li>
                  );
                })
                : perguntas.map((p) => {
                  const prazo = p.estado === "sem_resposta" ? prazoTexto(p.prazo_resposta) : null;
                  return (
                    <li key={p.id} style={{ display: "contents" }}><button className={`cv-q ${p.estado === "sem_resposta" ? "un" : ""}`} aria-current={ativa === p.id} onClick={() => setSel(p.id)} data-testid="pergunta-item" data-ext={p.ext_id} data-estado={p.estado}>
                      <CelulaProduto foto={p.foto_id}>
                        <div className="l1">{p.estado === "sem_resposta" && <span className="cv-sr">não lida, </span>}{p.comprador}<time>{haTempoNunca(p.criada_no_canal_em)}</time></div>
                        <p>{p.texto}</p>
                        <div className="l3"><MarcaCanal canal={p.canal} pequena /><span className="cv-q-anuncio">{p.anuncio_titulo}</span>{prazo && <span className={`cv-sla-txt ${prazo.atrasada ? "atrasada" : ""}`}>· {prazo.texto}</span>}</div>
                      </CelulaProduto>
                    </button></li>
                  );
                })}
            </ul>
            <Paginas pagina={pagina} total={total} aoMudar={setPagina} />
          </div>
          <div className="cv-thread" data-testid="perguntas-thread">
            {pergunta ? <ThreadPergunta key={pergunta.id} p={pergunta} rapidas={rapidas.data ?? []} pode={pode} aoVoltar={() => setSel(null)} aoFiltrarAnuncio={(ext) => { setAnuncio(ext); setAba("perguntas"); }} />
              : conversa ? <ThreadConversa key={`${conversa.conta_id}|${conversa.ext_pack_id}`} c={conversa} rapidas={rapidas.data ?? []} pode={pode} aoVoltar={() => setSel(null)} />
                : <div className="cv-th-vazio"><p className="cv-muted">Selecione uma conversa na lista.</p></div>}
          </div>
        </div>
      )}
      <ModalRespostasRapidas aberto={rapidasAberto} onFechar={() => setRapidasAberto(false)} lista={rapidas.data ?? []} q={rapidas} />
    </CanaisPagina>
  );
}
