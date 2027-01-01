// Perguntas e mensagens dos canais no celular (CEL-08, desenho `pergunta.webp`):
// lista de perguntas e conversas pós-venda, tela dedicada da pergunta com cartão do produto, respostas rápidas, aviso de contato e rodapé Adiar/Responder.
import { ArrowLeft, ArrowSquareOut, ChatCircleText, Funnel, PaperPlaneRight, Pencil, Plus, Receipt, Trash, Warning, X } from "@phosphor-icons/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState } from "react";
import { haTempoNunca } from "../../../lib/datas";
import { useDebouncedValor } from "../../../lib/debounce";
import { msgErro } from "../../../lib/erro";
import { useEstadoDaTela, useReiniciarNaTela } from "../../../lib/estado-da-tela";
import { diaHoraBR } from "../../../lib/format";
import { linkWeb } from "../../../lib/links";
import { OQUE } from "../../../lib/nomes-apoio";
import { SEM_ITENS } from "../../../lib/sem-itens";
import { api, useCan } from "../../../lib/session";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useLayer } from "../../../ui/layers";
import { ErroApoio, ErroCarregar, erroDoDetalhe, ErroOpcoes, opcoesFalharam, type ConsultaComErro } from "../../../ui/ErroCarregar";
import { linhaClicavel } from "../../../ui/linhaClicavel";
import { LinhaProduto } from "../../../ui/LinhaProduto";
import { Microfone } from "../../../ui/Microfone";
import { Button, Empty, Field, Select, Spinner, Textarea, useConfirm, useToast } from "../../../ui/ui";
import { useAcaoUnica } from "../../../ui/useAcaoUnica";
import { MarcaCanal, NOME_CANAL, Paginas, POR_PAGINA, Selo, useContas, type Conversa, type Pergunta, type RespostaRapida } from "../comum";
import {
  contatoNoTexto,
  prazoTexto,
  useAcoesConversaCanal,
  useConversasCanaisQuery,
  useDetalheConversaCanalQuery,
  usePerguntasCanaisQuery,
  useResponderPerguntaCanal,
  useRespostasRapidasQuery,
  useRascunhoDaResposta,
  useResumoPerguntasQuery,
  type AbaPerguntas,
} from "../perguntas-regras";
import "../../../ui/celular/pilulas.css";
import "../../vendas/celular/pos-venda-celular.css";

function FolhaRespostasRapidas({ aberto, onFechar, lista, q }: { aberto: boolean; onFechar: () => void; lista: RespostaRapida[]; q: ConsultaComErro }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [edit, setEdit] = useState<string | null>(null);
  const [titulo, setTitulo] = useState("");
  const [texto, setTexto] = useState("");
  const [erro, setErro] = useState("");
  const contato = contatoNoTexto(texto);
  function limpar() {
    setEdit(null);
    setTitulo("");
    setTexto("");
    setErro("");
  }
  const salvar = useMutation({
    mutationFn: () =>
      edit
        ? api.call(api.client.PUT("/canais/respostas-rapidas/{id}", { params: { path: { id: edit } }, body: { titulo, texto } }))
        : api.call(api.client.POST("/canais/respostas-rapidas", { body: { titulo, texto } })),
    onSuccess: () => {
      toast("Resposta rápida salva.");
      limpar();
      qc.invalidateQueries({ queryKey: ["canais", "rapidas"] });
    },
    onError: (e) => setErro(msgErro(e)),
  });
  const excluir = useMutation({
    mutationFn: (id: string) => api.call(api.client.DELETE("/canais/respostas-rapidas/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      toast("Resposta rápida excluída.");
      qc.invalidateQueries({ queryKey: ["canais", "rapidas"] });
    },
    onError: (e) => toast(msgErro(e)),
  });

  const { confirm, node: confirmacao } = useConfirm();
  async function pedirExclusao(r: RespostaRapida) {
    if (await confirm("Excluir resposta rápida?", `«${r.titulo}» deixa de aparecer nos botões de resposta.`, "Excluir resposta", true, "Cancelar", true)) excluir.mutate(r.id);
  }

  return (
    <>
    {confirmacao}
    <Folha
      aberta={aberto}
      onFechar={() => {
        limpar();
        onFechar();
      }}
      titulo="Respostas rápidas"
      rodape={
        <Button type="button" className="cel-bt primary alto largo" onClick={() => { limpar(); onFechar(); }}>
          Fechar
        </Button>
      }
    >
      <div className="c8-pilha" data-testid="rapidas-modal">
        {opcoesFalharam(q) ? (
          <ErroOpcoes q={q} oque="as respostas rápidas" />
        ) : lista.length === 0 ? (
          <p className="c8-mudo">Nenhuma resposta rápida ainda. Cadastre respostas para as perguntas recorrentes (prazo, nota fiscal, pronta entrega).</p>
        ) : (
          <ul className="cel-cartao cel-lista">
            {lista.map((r) => (
              <li key={r.id} className="c8-item-cartao" data-testid="rapida-item">
                <div className="c8-item-topo">
                  <div className="c8-item-info">
                    <strong>{r.titulo}</strong>
                    <small>{r.texto}</small>
                  </div>
                </div>
                <div className="c8-item-rodape">
                  <button type="button" className="btn ghost" aria-label={`Editar ${r.titulo}`} onClick={() => { setEdit(r.id); setTitulo(r.titulo); setTexto(r.texto); setErro(""); }}>
                    <Pencil className="ic" aria-hidden="true" /> Editar
                  </button>
                  <button type="button" className="btn ghost" aria-label={`Excluir ${r.titulo}`} onClick={() => void pedirExclusao(r)}>
                    <Trash className="ic" aria-hidden="true" /> Excluir
                  </button>
                </div>
              </li>
            ))}
          </ul>
        )}
        <div className="c8-bloco">
          <h3>{edit ? "Editar resposta" : "Nova resposta"}</h3>
          <Field label="Nome do botão" req>
            <input value={titulo} maxLength={60} onChange={(e) => setTitulo(e.target.value)} data-testid="rapida-titulo" />
          </Field>
          <Field label="Texto" req error={contato ? `O canal não permite ${contato}.` : erro || undefined}>
            <Textarea value={texto} maxLength={2000} rows={4} onChange={(e) => setTexto(e.target.value)} data-testid="rapida-texto" />
          </Field>
          <div className="c8-linha-acoes">
            <Button type="button" className="cel-bt primary" carregando={salvar.isPending} disabled={!titulo.trim() || !texto.trim() || Boolean(contato)} onClick={() => salvar.mutate()} data-testid="rapida-salvar">
              {edit ? "Salvar" : <><Plus aria-hidden="true" />Adicionar</>}
            </Button>
            {edit && <Button type="button" className="cel-bt" onClick={limpar}>Cancelar</Button>}
          </div>
        </div>
      </div>
    </Folha>
    </>
  );
}

function TelaPergunta({
  p,
  rapidas,
  pode,
  aoVoltar,
  aoResponder,
  aoFiltrarAnuncio,
  aoAbrirRapidas,
}: {
  p: Pergunta;
  rapidas: RespostaRapida[];
  pode: boolean;
  aoVoltar: () => void;
  /** A resposta foi publicada: fecha a pergunta, se ela ainda for a aberta. */
  aoResponder: () => void;
  aoFiltrarAnuncio: (ext: string) => void;
  aoAbrirRapidas: () => void;
}) {
  const responder = useResponderPerguntaCanal(p.id);
  const [texto, setTexto, limparEnviado] = useRascunhoDaResposta(p.id);
  const ref = useRef<HTMLTextAreaElement>(null);
  const tela = useRef<HTMLDivElement>(null);
  // o «voltar» do aparelho fecha a pergunta e fica na lista
  useLayer(true, tela, aoVoltar, false, true);
  const contato = contatoNoTexto(texto);
  const tamanho = Array.from(texto.trim()).length;
  const longo = p.max_resposta > 0 && tamanho > p.max_resposta;
  const prazo = p.estado === "sem_resposta" ? prazoTexto(p.prazo_resposta) : null;

  const enviar = async () => {
    try {
      await responder.mutateAsync(texto);
      limparEnviado(texto);
      aoResponder();
    } catch {
      // erro já exibido pelo toast da mutação
    }
  };

  return (
    <div ref={tela}>
      <Tela
        nome={`pergunta-${p.id}`}
        topo={
          <header className="cel-topo com-voltar">
            <button type="button" className="cel-topo-bt" aria-label="Voltar à lista" onClick={aoVoltar} data-testid="pergunta-voltar">
              <ArrowLeft aria-hidden="true" />
            </button>
            <div className="cel-topo-titulo">
              <h1>Pergunta</h1>
              <p className="cel-topo-sub">{NOME_CANAL[p.canal] ?? p.canal} · {haTempoNunca(p.criada_no_canal_em)}</p>
            </div>
            {pode && (
              <button type="button" className="cel-topo-bt" aria-label="Respostas rápidas" onClick={aoAbrirRapidas} data-testid="rapidas-abrir">
                <ChatCircleText aria-hidden="true" />
              </button>
            )}
          </header>
        }
        rodape={
          p.estado === "sem_resposta" && pode ? (
            <RodapeTarefa
              secundaria={{ rotulo: "Adiar", aoTocar: aoVoltar }}
              acao={{
                id: "responder-pergunta",
                rotulo: "Responder",
                icone: PaperPlaneRight,
                testid: "pergunta-enviar",
                carregando: responder.isPending,
                rotuloCarregando: "Enviando…",
                desabilitado: !texto.trim() || Boolean(contato) || longo,
                aoTocar: enviar,
              }}
            />
          ) : undefined
        }
      >
        <div className="cel-cartao">
          <LinhaProduto como="div" foto={p.foto_id} nome={p.anuncio_titulo} secundaria={p.conta_apelido} />
        </div>

        <div className="c8-linha-acoes">
          {linkWeb(p.anuncio_link) && (
            <a className="btn cel-bt" href={linkWeb(p.anuncio_link)} target="_blank" rel="noopener noreferrer" data-testid="pergunta-anuncio">
              <ArrowSquareOut aria-hidden="true" />
              Abrir anúncio
            </a>
          )}
          <Button type="button" className="cel-bt" onClick={() => aoFiltrarAnuncio(p.ext_anuncio_id)} data-testid="pergunta-filtrar-anuncio">
            <Funnel aria-hidden="true" />
            Só deste anúncio
          </Button>
        </div>

        <div className="c8-pilha" data-testid="pergunta-thread" data-estado={p.estado}>
          <div className="c8-pergunta-card">
            <small>Pergunta de {p.comprador} · {diaHoraBR(p.criada_no_canal_em)}</small>
            <p>{p.texto}</p>
          </div>
          {p.resposta && (
            <div className="c8-bolha saida">
              <p>{p.resposta}</p>
              <small>{p.respondida_por ? p.respondida_por : "Você, no canal"} · {diaHoraBR(p.respondida_em)}</small>
            </div>
          )}
          {p.estado === "encerrada" && <p className="c8-mudo">O canal encerrou esta pergunta sem resposta.</p>}
        </div>

        {p.estado === "sem_resposta" && (
          <div className="c8-pilha">
            {prazo && <p className={`c8-sla ${prazo.atrasada ? "atrasada" : ""}`}>Meta de resposta: {prazo.texto}</p>}
            {!pode ? (
              <p className="c8-mudo">Você pode ler, mas não responder. Solicite a permissão «Responder perguntas e mensagens dos canais».</p>
            ) : (
              <>
                <div className="c8-item-topo">
                  <b>Resposta</b>
                  <button type="button" className="cel-link" onClick={aoAbrirRapidas}>
                    Respostas rápidas
                  </button>
                </div>
                {rapidas.length > 0 && (
                  <div className="cp-chips" role="group" aria-label="Respostas rápidas">
                    {rapidas.map((r) => (
                      <button key={r.id} type="button" className="cp-chip" onClick={() => { setTexto(r.texto); ref.current?.focus(); }} data-testid="resposta-rapida" title={r.texto}>
                        {r.titulo}
                      </button>
                    ))}
                  </div>
                )}
                <textarea
                  ref={ref}
                  className="c8-resposta-area"
                  value={texto}
                  onChange={(e) => setTexto(e.target.value)}
                  rows={4}
                  placeholder="Informe a resposta (visível no anúncio)…"
                  aria-label="Resposta"
                  data-testid="pergunta-texto"
                  aria-invalid={Boolean(contato) || longo}
                />
                <div className="c8-item-topo">
                  {contato ? (
                    <span className="erro-txt" role="alert" data-testid="pergunta-contato">
                      <Warning className="ic" aria-hidden="true" /> O canal não permite {contato}. Remova-o para enviar.
                    </span>
                  ) : (
                    <span className="c8-mudo">Não inclua telefone, e-mail ou links: o canal bloqueia.</span>
                  )}
                  {p.max_resposta > 0 && (
                    <span className={`c8-mudo ${longo ? "erro-txt" : ""}`} data-testid="pergunta-contador">
                      {tamanho}/{p.max_resposta}
                    </span>
                  )}
                </div>
              </>
            )}
          </div>
        )}
      </Tela>
    </div>
  );
}

function TelaConversaCanal({ c, rapidas, pode, aoVoltar }: { c: Conversa; rapidas: RespostaRapida[]; pode: boolean; aoVoltar: () => void }) {
  const det = useDetalheConversaCanalQuery(c);
  const { lida, enviar } = useAcoesConversaCanal(c);
  const [texto, setTexto, limparEnviado] = useRascunhoDaResposta(`${c.conta_id}|${c.ext_pack_id}`);
  const ref = useRef<HTMLTextAreaElement>(null);
  const tela = useRef<HTMLDivElement>(null);
  // o «voltar» do aparelho fecha a conversa e fica na lista
  useLayer(true, tela, aoVoltar, false, true);
  const fim = useRef<HTMLDivElement>(null);
  const contato = contatoNoTexto(texto);
  const tamanho = Array.from(texto.trim()).length;
  const longo = c.max_mensagem > 0 && tamanho > c.max_mensagem;

  useEffect(() => {
    if (c.nao_lidas > 0 && !lida.isPending) lida.mutate();
  }, [c.conta_id, c.ext_pack_id, c.nao_lidas]); // eslint-disable-line react-hooks/exhaustive-deps -- marca como lida ao abrir ou chegar mensagem nova

  useEffect(() => {
    fim.current?.scrollIntoView({ block: "end" });
  }, [det.data?.mensagens.length]);

  const { executar: mandar, ocupado: mandando } = useAcaoUnica(async () => {
    try {
      await enviar.mutateAsync(texto);
      limparEnviado(texto);
    } catch {
      // erro já exibido pelo toast
    }
  });

  return (
    <div ref={tela}>
      <Tela
        nome={`conversa-canal-${c.ext_pack_id}`}
        topo={
          <header className="cel-topo com-voltar">
            <button type="button" className="cel-topo-bt" aria-label="Voltar à lista" onClick={aoVoltar} data-testid="pergunta-voltar">
              <ArrowLeft aria-hidden="true" />
            </button>
            <div className="cel-topo-titulo">
              <h1>{c.comprador}</h1>
              <p className="cel-topo-sub">{c.ext_pedido_id ? `Pedido ${c.ext_pedido_id}` : `Pacote ${c.ext_pack_id}`} · {c.conta_apelido}</p>
            </div>
          </header>
        }
        rodape={
          pode ? (
            <div className="cel-rodape" data-testid="rodape-tarefa">
              <div className="c8-compor">
                {rapidas.length > 0 && (
                  <div className="c8-pilulas-rolo">
                    <div className="cp-chips" role="group" aria-label="Respostas rápidas">
                      {rapidas.map((r) => (
                        <button key={r.id} type="button" className="cp-chip" onClick={() => { setTexto(r.texto); ref.current?.focus(); }} data-testid="resposta-rapida" title={r.texto}>
                          {r.titulo}
                        </button>
                      ))}
                    </div>
                  </div>
                )}
                {contato && (
                  <span className="erro-txt" role="alert" data-testid="conversa-contato">
                    <Warning className="ic" aria-hidden="true" /> O canal não permite {contato}. Remova-o para enviar.
                  </span>
                )}
                <div className="c8-compor-linha">
                  <textarea
                    ref={ref}
                    rows={2}
                    value={texto}
                    onChange={(e) => setTexto(e.target.value)}
                    placeholder="Informe a mensagem ao comprador…"
                    aria-label="Resposta"
                    data-testid="conversa-texto"
                    aria-invalid={Boolean(contato) || longo}
                  />
                  <button
                    type="button"
                    className="c8-enviar-redondo"
                    aria-label="Responder"
                    disabled={!texto.trim() || Boolean(contato) || longo || enviar.isPending || mandando}
                    onClick={() => void mandar()}
                    data-testid="conversa-enviar"
                  >
                    <PaperPlaneRight aria-hidden="true" weight="fill" />
                  </button>
                </div>
                {c.max_mensagem > 0 && (
                  <span className={`c8-mudo ${longo ? "erro-txt" : ""}`} data-testid="conversa-contador">
                    {tamanho}/{c.max_mensagem}
                  </span>
                )}
              </div>
            </div>
          ) : undefined
        }
      >
        <div className="c8-linha-acoes">
          {c.pedido_canal_id && (
            <Link className="btn cel-bt" to="/canais/pedidos" search={{ busca: c.ext_pedido_id } as never} data-testid="conversa-pedido">
              <Receipt aria-hidden="true" />
              Ver pedido
            </Link>
          )}
          {c.pedido_id && c.numero_venda !== null && (
            <Link className="btn cel-bt" to="/vendas/$id" params={{ id: c.pedido_id }}>
              Venda nº {c.numero_venda}
            </Link>
          )}
        </div>

        <div className="c8-chat-corpo" data-testid="conversa-thread">
          {det.isLoading ? (
            <Spinner />
          ) : erroDoDetalhe(det) ? (
            <ErroCarregar q={det} oque="a conversa" />
          ) : (
            det.data?.mensagens.map((m) => (
              <div key={m.id} className={`c8-bolha ${m.sentido === "enviada" ? "saida" : "entrada"}`}>
                <p>{m.texto}</p>
                <small>{m.sentido === "enviada" ? "Você" : c.comprador} · {diaHoraBR(m.em)}</small>
              </div>
            ))
          )}
          <div ref={fim} />
        </div>
      </Tela>
    </div>
  );
}

export function PerguntasCanaisCelular() {
  const can = useCan();
  const permitido = can("canais.perguntas.ver");
  const pode = can("canais.perguntas.responder");
  const contas = useContas(permitido && can("canais.ver"));
  const [aba, setAba] = useEstadoDaTela<AbaPerguntas>("perguntas:aba", "perguntas");
  const [texto, setTexto] = useEstadoDaTela("perguntas:busca", "");
  const [conta, setConta] = useEstadoDaTela("perguntas:conta", "");
  const [anuncio, setAnuncio] = useEstadoDaTela("perguntas:anuncio", "");
  const [pagina, setPagina] = useEstadoDaTela("perguntas:pagina", 1);
  const [sel, setSel] = useEstadoDaTela<string | null>("perguntas:selecao", null);
  const [rapidasAberto, setRapidasAberto] = useEstadoDaTela("perguntas:rapidas", false);
  const q = useDebouncedValor(texto.trim(), 300);

  // erro-silencioso: só os números das pílulas e o selo da meta de 24 h; a lista tem o erro próprio
  const resumo = useResumoPerguntasQuery(permitido);
  // erro-silencioso: o erro das respostas rápidas aparece dentro da folha «Respostas rápidas»
  const rapidas = useRespostasRapidasQuery(permitido);
  const estado = aba === "perguntas" ? "sem_resposta" : "respondida";
  const lista = usePerguntasCanaisQuery(estado, q, conta, anuncio, pagina, permitido && aba !== "mensagens");
  const conversas = useConversasCanaisQuery(q, conta, pagina, permitido && aba === "mensagens");
  useReiniciarNaTela("perguntas", [aba, q, conta, anuncio], () => {
    setPagina(1);
    setSel(null);
  });

  const perguntas = lista.data?.items ?? SEM_ITENS;
  const convs = conversas.data?.items ?? [];
  const itensChave = aba === "mensagens" ? convs.map((c) => `${c.conta_id}|${c.ext_pack_id}`) : perguntas.map((p) => p.id);
  const ativa = sel && itensChave.includes(sel) ? sel : null;
  const pergunta = aba !== "mensagens" ? perguntas.find((p) => p.id === ativa) : undefined;
  const conversa = aba === "mensagens" ? convs.find((c) => `${c.conta_id}|${c.ext_pack_id}` === ativa) : undefined;
  const total = (aba === "mensagens" ? conversas.data?.total : lista.data?.total) ?? 0;
  const nomeAnuncio = useMemo(() => perguntas.find((p) => p.ext_anuncio_id === anuncio)?.anuncio_titulo ?? anuncio, [perguntas, anuncio]);
  const r = resumo.data;

  if (!permitido) {
    return (
      <div className="c8-cel">
        <Tela nome="canais-perguntas" topo={<Topo titulo="Perguntas e mensagens" />}>
          <Empty title="Sem acesso a esta tela" text="Solicite ao administrador da empresa a permissão de ver os canais de venda." />
        </Tela>
      </div>
    );
  }

  return (
    <div className="c8-cel">
      {pergunta ? (
        <TelaPergunta
          key={pergunta.id}
          p={pergunta}
          rapidas={rapidas.data ?? []}
          pode={pode}
          aoVoltar={() => setSel(null)}
          aoResponder={() => setSel((aberta) => (aberta === pergunta.id ? null : aberta))}
          aoFiltrarAnuncio={(ext) => {
            setAnuncio(ext);
            setAba("perguntas");
            setSel(null);
          }}
          aoAbrirRapidas={() => setRapidasAberto(true)}
        />
      ) : conversa ? (
        <TelaConversaCanal key={`${conversa.conta_id}|${conversa.ext_pack_id}`} c={conversa} rapidas={rapidas.data ?? []} pode={pode} aoVoltar={() => setSel(null)} />
      ) : (
        <Tela
          nome="canais-perguntas"
          topo={
            <header className="cel-topo">
              <div className="cel-topo-titulo">
                <h1>Perguntas e mensagens</h1>
              </div>
              {pode && (
                <button type="button" className="cel-topo-bt" aria-label="Respostas rápidas" onClick={() => setRapidasAberto(true)} data-testid="rapidas-abrir">
                  <ChatCircleText aria-hidden="true" />
                </button>
              )}
            </header>
          }
        >
          <ErroApoio consultas={[[contas, OQUE.contasCanais]]} />

          <div className="c8-pilulas-rolo">
            <Pilulas
              rotulo="Caixa"
              opcoes={[
                { valor: "perguntas", rotulo: "Perguntas", quantidade: r?.sem_resposta, testid: "perguntas-seg-perguntas" },
                { valor: "mensagens", rotulo: "Mensagens pós-venda", quantidade: r?.conversas_aguardando, testid: "perguntas-seg-mensagens" },
                { valor: "respondidas", rotulo: "Respondidas", testid: "perguntas-seg-respondidas" },
              ]}
              valor={aba}
              aoEscolher={setAba}
            />
          </div>

          {r && r.atrasadas > 0 && <Selo tom="cancel">{r.atrasadas} {r.atrasadas === 1 ? "passou" : "passaram"} da meta de 24 h</Selo>}

          <BuscaCelular
            rotulo={aba === "mensagens" ? "Mensagem, comprador ou pacote" : "Pergunta, comprador ou anúncio"}
            valor={texto}
            aoMudar={setTexto}
            ditado={<Microfone aoTexto={setTexto} />}
            testid="perguntas-busca"
          />

          {(contas.data?.length ?? 0) > 1 && (
            <Field label="Conta do canal">
              <Select
                value={conta}
                onChange={(e) => setConta(e.target.value)}
                placeholder="Todas as contas"
                options={(contas.data ?? []).map((c) => ({ value: c.id, label: c.apelido }))}
                aria-label="Conta"
                data-testid="perguntas-conta"
              />
            </Field>
          )}

          {anuncio && aba !== "mensagens" && (
            <button type="button" className="cp-chip on" onClick={() => setAnuncio("")} data-testid="perguntas-anuncio-chip" aria-label={`Remover o filtro do anúncio ${nomeAnuncio}`}>
              <span>{nomeAnuncio}</span>
              <X className="ic" aria-hidden="true" />
            </button>
          )}

          <div data-testid="perguntas-lista">
            {aba === "mensagens" ? (
              <ListaCelular
                consulta={conversas}
                oque="as mensagens pós-venda"
                rotulo="Mensagens pós-venda"
                itens={convs}
                chave={(c) => `${c.conta_id}|${c.ext_pack_id}`}
                vazio={
                  <Empty
                    icon={<ChatCircleText />}
                    title={q ? "Nada com esse filtro" : "Nenhuma mensagem pós-venda"}
                    text={q ? "Altere a busca." : "As mensagens enviadas pelos compradores após a compra aparecem aqui."}
                  />
                }
                linha={(c) => {
                  const chave = `${c.conta_id}|${c.ext_pack_id}`;
                  return (
                    <Linha
                      testid="conversa-item"
                      titulo={c.comprador}
                      secundaria={
                        <>
                          <span>{c.ultimo_sentido === "enviada" ? "Você: " : ""}{c.ultima_texto}</span>
                          <br />
                          <span>{NOME_CANAL[c.canal] ?? c.canal} · {c.ext_pedido_id ? `Pedido ${c.ext_pedido_id}` : `Pacote ${c.ext_pack_id}`}</span>
                        </>
                      }
                      valor={haTempoNunca(c.ultima_em)}
                      situacao={c.nao_lidas > 0 ? { texto: `${c.nao_lidas} ${c.nao_lidas === 1 ? "nova" : "novas"}`, tom: "info" } : undefined}
                      seta
                      aoTocar={() => setSel(chave)}
                    />
                  );
                }}
              />
            ) : (
              <ListaCelular
                consulta={lista}
                oque="as perguntas"
                rotulo="Perguntas"
                itens={perguntas}
                chave={(p) => p.id}
                classeDaLista="lp-lista"
                vazio={
                  <Empty
                    icon={<ChatCircleText />}
                    title={q || anuncio ? "Nada com esse filtro" : aba === "perguntas" ? "Nenhuma pergunta aguardando resposta" : "Nenhuma pergunta respondida ainda"}
                    text={q || anuncio ? "Altere a busca ou remova o filtro do anúncio." : "As perguntas dos compradores nos seus anúncios aparecem aqui imediatamente."}
                  />
                }
                linha={(p) => {
                  const prazo = p.estado === "sem_resposta" ? prazoTexto(p.prazo_resposta) : null;
                  return (
                    <LinhaProduto
                      data-testid="pergunta-item"
                      onClick={linhaClicavel(() => setSel(p.id)).onClick}
                      data-ext={p.ext_id}
                      data-estado={p.estado}
                      foto={p.foto_id}
                      nome={
                        <button type="button" className="c8-lp-btn" onClick={() => setSel(p.id)}>
                          {p.estado === "sem_resposta" && <span className="sr-only">não lida, </span>}
                          {p.texto}
                        </button>
                      }
                      secundaria={
                        <div className="c8-pilha" style={{ gap: 2 }}>
                          <span>{p.comprador} · {haTempoNunca(p.criada_no_canal_em)}</span>
                          <span className="c8-linha-acoes" style={{ gap: 6 }}>
                            <MarcaCanal canal={p.canal} pequena />
                            <span>{p.anuncio_titulo}</span>
                          </span>
                          {prazo && <span className={`c8-sla ${prazo.atrasada ? "atrasada" : ""}`}>{prazo.texto}</span>}
                        </div>
                      }
                    />
                  );
                }}
              />
            )}
          </div>
          {total > POR_PAGINA && <Paginas pagina={pagina} total={total} aoMudar={setPagina} />}
        </Tela>
      )}
      <FolhaRespostasRapidas aberto={rapidasAberto} onFechar={() => setRapidasAberto(false)} lista={rapidas.data ?? []} q={rapidas} />
    </div>
  );
}
