// Conversas do WhatsApp no celular (CEL-08, desenho `conversa.webp`):
// lista com busca por voz, pílulas de filtro e espaço sem cadastro; fio com bolhas, mídia, «Ler pedido», IA e WhatsApp oficial.
import { Archive, ArrowLeft, ChatCircleText, FileText, MagnifyingGlass, PaperPlaneTilt, Phone, User, X } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { useDebounced } from "../../lib/debounce";
import { digits } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { ListaCelular } from "../../ui/celular/ListaCelular";
import { Tela } from "../../ui/celular/Tela";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { ComMicrofone } from "../../ui/Microfone";
import { RodapePaginacao } from "../../ui/Paginacao";
import { Empty, Spinner } from "../../ui/ui";
import { ModalModeloOficial } from "../Conversas";
import { ArquivoDaBolha, EspacoSemCadastro } from "../ConversasArquivo";
import {
  ESTADO_MENSAGEM,
  foneConversa,
  MOTIVO_IA,
  quandoConversa,
  textoDecisaoIA,
  useAcoesConversaFio,
  useConversasListaQuery,
  useDetalheConversaQuery,
} from "../conversas-regras";
import "../vendas/celular/pos-venda-celular.css";

const LerDoArquivo = lazy(() => import("../ConversasLerPedido"));

function FioCelular({ id, onVoltar, podeResponder }: { id: string; onVoltar: () => void; podeResponder: boolean }) {
  const can = useCan();
  const qc = useQueryClient();
  const [texto, setTexto] = useState("");
  const [modalModelo, setModalModelo] = useState(false);
  const [lendo, setLendo] = useState<{ id: string; mime: string } | null>(null);
  const fim = useRef<HTMLDivElement>(null);
  const det = useDetalheConversaQuery(id);
  const d = det.data;
  const { enviar, enviando, definirIA, arquivar } = useAcoesConversaFio(id, texto, () => setTexto(""), onVoltar);
  const n = d?.mensagens.length ?? 0;

  useEffect(() => {
    fim.current?.scrollIntoView({ block: "end" });
  }, [n, id]);

  useEffect(() => {
    if (!d || d.nao_lidas === 0 || !podeResponder) return;
    void api.call(api.client.POST("/conversas/{id}/lida", { params: { path: { id } }, body: { lida: true } })).then(() => qc.invalidateQueries({ queryKey: ["conversas"] }));
  }, [d?.nao_lidas, id]); // eslint-disable-line react-hooks/exhaustive-deps -- marca como lida ao abrir ou chegar mensagem nova

  if (det.isPending) {
    return (
      <Tela
        nome={`conversa-${id}`}
        topo={
          <header className="cel-topo com-voltar">
            <button type="button" className="cel-topo-bt" aria-label="Voltar à lista" onClick={onVoltar}>
              <ArrowLeft aria-hidden="true" />
            </button>
            <div className="cel-topo-titulo"><h1>Conversa</h1></div>
          </header>
        }
      >
        <Spinner />
      </Tela>
    );
  }
  if (!d) {
    return (
      <Tela
        nome={`conversa-${id}`}
        topo={
          <header className="cel-topo com-voltar">
            <button type="button" className="cel-topo-bt" aria-label="Voltar à lista" onClick={onVoltar}>
              <ArrowLeft aria-hidden="true" />
            </button>
            <div className="cel-topo-titulo"><h1>Conversa</h1></div>
          </header>
        }
      >
        <ErroCarregar q={det} oque="a conversa" />
      </Tela>
    );
  }

  const linha = [
    ...d.mensagens.map((m) => ({ k: "m" as const, t: new Date(m.criado_em).getTime(), m })),
    ...(d.decisoes_ia ?? []).filter((x) => x.motivo !== "mensagem_mais_nova").map((x) => ({ k: "ia" as const, t: new Date(x.criado_em).getTime(), x })),
  ].sort((a, b) => a.t - b.t);
  const iaAtiva = d.ia_estado === "precisa_atendente" || (d.decisoes_ia ?? []).length > 0;
  const aberta = Boolean(d.janela_ate) && d.consentimento !== "revogado";
  const oficial = Boolean(d.whatsapp_oficial);
  const podeModelo = oficial && d.consentimento !== "revogado" && (Boolean(d.janela_ate) || d.consentimento === "concedido");
  const motivo =
    d.consentimento === "revogado"
      ? "O contato pediu para não receber mensagens."
      : oficial
        ? d.consentimento === "concedido"
          ? "A janela de 24 h fechou: fora dela, o WhatsApp oficial aceita apenas um modelo aprovado."
          : "A janela de 24 h fechou: para enviar um modelo aprovado fora da janela, o contato precisa ter consentimento ativo."
        : "A janela de 24 h fechou: só é possível responder depois que o contato enviar nova mensagem.";
  const motivoModelo =
    d.consentimento === "revogado"
      ? "O contato pediu para não receber mensagens."
      : "O contato precisa ter consentimento ativo para receber modelo fora da janela de 24 h.";
  const foneDigitos = digits(d.contato);

  return (
    <div data-testid="conversa-fio">
      <Tela
        nome={`conversa-${id}`}
        topo={
          <header className="cel-topo com-voltar">
            <button type="button" className="cel-topo-bt" aria-label="Voltar à lista" onClick={onVoltar}>
              <ArrowLeft aria-hidden="true" />
            </button>
            <div className="cel-topo-titulo cv-fio-nome">
              <h1>{d.nome || foneConversa(d.contato)}</h1>
              <p className="cel-topo-sub">WhatsApp · {foneConversa(d.contato)}</p>
            </div>
            {foneDigitos && (
              <a className="cel-topo-bt" href={`tel:+${foneDigitos}`} aria-label="Ligar para o contato">
                <Phone aria-hidden="true" />
              </a>
            )}
            {d.pessoa_id && can("cadastros.clientes.ver") && (
              <Link className="cel-topo-bt" to="/cadastros/clientes/$id" params={{ id: d.pessoa_id }} aria-label="Abrir ficha do cliente">
                <User aria-hidden="true" />
              </Link>
            )}
            {podeResponder && (
              <button type="button" className="cel-topo-bt" onClick={() => void arquivar(!d.arquivada)} aria-label={d.arquivada ? "Reabrir conversa" : "Arquivar conversa"}>
                <Archive aria-hidden="true" />
              </button>
            )}
          </header>
        }
        rodape={
          podeResponder ? (
            <div className="cel-rodape" data-testid="rodape-tarefa">
              <div className="c8-compor">
                {!aberta && <p className="cv-aviso" data-testid="conversa-fechada">{motivo}</p>}
                {oficial && (
                  <div className="cv-oficial-barra" data-testid="conversa-oficial-barra">
                    <span className="muted">{aberta ? "WhatsApp oficial · janela de 24 h aberta" : "WhatsApp oficial"}</span>
                    <button
                      type="button"
                      className={`btn sm${!aberta && podeModelo ? " primary" : ""}`}
                      onClick={() => setModalModelo(true)}
                      disabled={!podeModelo}
                      title={!podeModelo ? motivoModelo : undefined}
                      data-testid="conversa-abrir-modelo"
                    >
                      <FileText size={15} aria-hidden="true" /> Enviar modelo
                    </button>
                  </div>
                )}
                <div className="c8-compor-linha">
                  <textarea
                    rows={1}
                    maxLength={1500}
                    value={texto}
                    onChange={(e) => setTexto(e.target.value)}
                    disabled={!aberta || enviando}
                    placeholder={aberta ? "Mensagem" : "Resposta indisponível"}
                    aria-label="Resposta ao contato"
                  />
                  <button
                    type="button"
                    className="c8-enviar-redondo"
                    onClick={() => void enviar()}
                    disabled={!aberta || enviando || !texto.trim()}
                    aria-busy={enviando}
                    data-testid="conversa-enviar"
                    aria-label="Enviar resposta"
                  >
                    <PaperPlaneTilt aria-hidden="true" weight="fill" />
                  </button>
                </div>
              </div>
            </div>
          ) : undefined
        }
      >
        <div className="c8-linha-acoes">
          <span className={`status ${d.consentimento === "concedido" ? "s-ok" : d.consentimento === "revogado" ? "s-cancel" : "s-draft"}`} data-testid="conversa-consentimento">
            {d.consentimento === "concedido" ? "Aceita mensagens" : d.consentimento === "revogado" ? "Solicitou descadastro" : "Sem consentimento ativo"}
          </span>
          {d.pessoa_id && <span className="c8-mudo">Cliente cadastrado</span>}
        </div>

        {iaAtiva && (
          <div className={`cv-ia ${d.ia_estado}`} data-testid="conversa-ia" data-estado={d.ia_estado}>
            <span>
              {d.ia_estado === "precisa_atendente"
                ? `Precisa de atendente: ${MOTIVO_IA[d.ia_motivo] ?? "a IA transferiu a conversa"}.`
                : d.ia_estado === "humano"
                  ? "Atendimento por uma pessoa. A IA retorna automaticamente após 12 h sem resposta."
                  : "A IA está atendendo esta conversa."}
            </span>
            {podeResponder && d.ia_estado !== "humano" && (
              <button type="button" className="btn sm" onClick={() => void definirIA("humano")} data-testid="ia-assumir">
                Assumir
              </button>
            )}
            {podeResponder && d.ia_estado !== "auto" && (
              <button type="button" className="btn sm ghost" onClick={() => void definirIA("auto")} data-testid="ia-devolver">
                Devolver à IA
              </button>
            )}
          </div>
        )}

        <div className="c8-chat-corpo" role="log" aria-label="Mensagens">
          {linha.map((it) =>
            it.k === "ia" ? (
              <p key={`ia-${it.x.id}`} className="cv-nota-ia" data-testid="conversa-decisao-ia" data-decisao={it.x.decisao}>
                {textoDecisaoIA(it.x)}
              </p>
            ) : (
              <div
                key={it.m.id}
                className={`cv-bolha ${it.m.direcao} ${it.m.autor === "Assistente IA" ? "ia" : ""}`}
                data-direcao={it.m.direcao}
                data-ia={it.m.autor === "Assistente IA" ? "1" : "0"}
              >
                {!(it.m.arquivo?.estado === "guardada" && it.m.texto.startsWith("[")) && <p>{it.m.texto || (it.m.tipo === "documento" ? "[documento]" : "")}</p>}
                {it.m.arquivo && (
                  <ArquivoDaBolha
                    conversa={id}
                    mensagem={it.m.id}
                    arquivo={it.m.arquivo}
                    entrada={it.m.direcao === "entrada"}
                    onLer={() => setLendo({ id: it.m.id, mime: it.m.arquivo!.mime })}
                  />
                )}
                <small>
                  {it.m.direcao === "saida" && it.m.autor ? `${it.m.autor} · ` : ""}
                  {quandoConversa(it.m.criado_em)}
                  {it.m.direcao === "saida" && it.m.estado ? ` · ${ESTADO_MENSAGEM[it.m.estado] ?? it.m.estado}` : ""}
                </small>
                {it.m.erro && <small className="cv-erro">{it.m.erro}</small>}
              </div>
            ),
          )}
          <div ref={fim} />
        </div>
      </Tela>

      {modalModelo && oficial && <ModalModeloOficial conversa={d} onFechar={() => setModalModelo(false)} />}
      {lendo && (
        <Suspense fallback={null}>
          <LerDoArquivo conversa={id} mensagem={lendo.id} mime={lendo.mime} semCliente={!d.pessoa_id} onFechar={() => setLendo(null)} />
        </Suspense>
      )}
    </div>
  );
}

export function ConversasCelular() {
  const can = useCan();
  const [busca, setBusca] = useState("");
  const [naoLidas, setNaoLidas] = useState(false);
  const [arquivadas, setArquivadas] = useState(false);
  const [precisa, setPrecisa] = useState(false);
  const [sel, setSel] = useState<string | null>(null);
  const { b } = useDebounced({ b: busca }, 300);
  const filtro = JSON.stringify([b, naoLidas, arquivadas, precisa]);
  const [pg, setPg] = useState({ filtro, n: 1 });
  const pagina = pg.filtro === filtro ? pg.n : 1;
  const lista = useConversasListaQuery(b, naoLidas, arquivadas, precisa, pagina);
  const itens = lista.data?.items ?? [];

  return (
    <div className="c8-cel" data-testid="conversas" data-aberta={sel ? "1" : "0"}>
      {sel ? (
        <FioCelular key={sel} id={sel} onVoltar={() => setSel(null)} podeResponder={can("conversas.responder")} />
      ) : (
        <Tela
          nome="conversas"
          topo={
            <header className="cel-topo">
              <div className="cel-topo-titulo">
                <h1>Conversas</h1>
              </div>
            </header>
          }
        >
          <div className="cel-busca" role="search">
            <MagnifyingGlass className="cel-busca-lupa" aria-hidden="true" />
            <ComMicrofone aoTexto={setBusca}>
              <input
                type="search"
                enterKeyHint="search"
                autoComplete="off"
                value={busca}
                onChange={(e) => setBusca(e.target.value)}
                placeholder="Buscar por nome ou telefone"
                aria-label="Buscar conversa"
              />
            </ComMicrofone>
            {busca && (
              <button type="button" className="cel-topo-bt" aria-label="Limpar busca" onClick={() => setBusca("")}>
                <X aria-hidden="true" />
              </button>
            )}
          </div>

          <div className="c8-pilulas-rolo">
            <div className="cp-chips" role="group" aria-label="Filtrar conversas">
              <button type="button" className={`cp-chip ${!naoLidas && !arquivadas && !precisa ? "on" : ""}`} aria-pressed={!naoLidas && !arquivadas && !precisa} onClick={() => { setNaoLidas(false); setArquivadas(false); setPrecisa(false); }}>
                Todas
              </button>
              <button type="button" className={`cp-chip ${naoLidas ? "on" : ""}`} aria-pressed={naoLidas} onClick={() => { setNaoLidas(true); setArquivadas(false); setPrecisa(false); }} data-testid="filtro-nao-lidas">
                Não lidas{lista.data?.nao_lidas ? ` (${lista.data.nao_lidas})` : ""}
              </button>
              <button type="button" className={`cp-chip ${precisa ? "on" : ""}`} aria-pressed={precisa} onClick={() => { setPrecisa(true); setNaoLidas(false); setArquivadas(false); }} data-testid="filtro-precisa-atendente">
                Precisa de atendente
              </button>
              <button type="button" className={`cp-chip ${arquivadas ? "on" : ""}`} aria-pressed={arquivadas} onClick={() => { setArquivadas(true); setNaoLidas(false); setPrecisa(false); }}>
                Arquivadas
              </button>
            </div>
          </div>

          {can("conversas.responder") && <EspacoSemCadastro />}

          <ListaCelular
            consulta={lista}
            oque="as conversas"
            rotulo="Conversas"
            itens={itens}
            chave={(c) => c.id}
            vazio={
              <Empty
                icon={<ChatCircleText size={28} />}
                title="Nenhuma conversa"
                text="As mensagens de clientes ao WhatsApp da empresa aparecem aqui."
              />
            }
            linha={(c) => (
              <li className="cel-linha">
                <button
                  type="button"
                  className="cel-linha-alvo"
                  onClick={() => setSel(c.id)}
                  data-testid="conversa-item"
                  data-nao-lidas={c.nao_lidas}
                >
                  <span className="cel-linha-texto">
                    <span className="cel-linha-titulo">{c.nome || foneConversa(c.contato)}</span>
                    <span className="cel-linha-sec">{c.previa || "—"}</span>
                    {c.ia_estado === "precisa_atendente" && (
                      <span className="cv-precisa" data-testid="conversa-precisa">Precisa de atendente</span>
                    )}
                  </span>
                  <span className="cel-linha-fim">
                    <span className="cel-situacao">{quandoConversa(c.ultima_em)}</span>
                    {c.nao_lidas > 0 && (
                      <span className="cv-bolinha" aria-label={`${c.nao_lidas} não lidas`}>{c.nao_lidas}</span>
                    )}
                  </span>
                </button>
              </li>
            )}
          />
          {estadoDaLista(lista, itens.length === 0) === "ok" && (
            <RodapePaginacao pagina={pagina} total={lista.data?.total ?? 0} tamanho={30} paginar={(n) => setPg({ filtro, n })} nome="conversa" plural="conversas" botoes="icones" botaoClasse="btn ghost sm" esconder="tudo" />
          )}
        </Tela>
      )}
    </div>
  );
}
