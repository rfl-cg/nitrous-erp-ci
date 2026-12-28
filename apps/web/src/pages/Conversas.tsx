import "./conversas.css";
import { Archive, ArrowLeft, ChatCircleText, FileText, MagnifyingGlass, PaperPlaneTilt } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useEffect, useRef, useState } from "react";
import { useDebounced } from "../lib/debounce";
import { msgErro } from "../lib/erro";
import { novoId } from "../lib/id";
import { diaHoraBR, horaBR, maskPhone } from "../lib/format";
import { api, useCan } from "../lib/session";
import { ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { CamposVariaveisModelo, iniciaisModeloMeta, variaveisModeloValidas, type ModeloOficialItem } from "../ui/ModeloOficialCampos";
import { RodapePaginacao } from "../ui/Paginacao";
import { Empty, Field, Modal, Select, Spinner, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";
import { ArquivoDaBolha, EspacoSemCadastro, type ArquivoConversa } from "./ConversasArquivo";
import { ComMicrofone } from "../ui/Microfone";

const LerDoArquivo = lazy(() => import("./ConversasLerPedido"));

// CH: caixa de conversas do WhatsApp da empresa. As mensagens dos clientes chegam pelo webhook da Evolution, dentro da empresa dona do número.
// Responder vai pela fila de saída (limites e tentativas), sem consentimento prévio, mas só dentro de 24 h da última mensagem do cliente
// e nunca a quem pediu para sair.

type Conversa = {
  id: string;
  contato: string;
  nome: string;
  pessoa_id: string | null;
  previa: string;
  nao_lidas: number;
  ultima_em: string;
  janela_ate: string | null;
  arquivada: boolean;
  consentimento: "concedido" | "revogado" | "nenhum";
  ia_estado: "auto" | "precisa_atendente" | "humano";
  ia_motivo: string;
  whatsapp_oficial?: boolean;
};
type DecisaoIA = { id: string; decisao: "processando" | "respondeu" | "encaminhou" | "ignorou"; motivo: string; ferramentas: string[]; custo_microusd: number; criado_em: string };
type MensagemConversa = { id: string; direcao: "entrada" | "saida"; tipo: string; texto: string; estado: string; erro: string; autor: string; criado_em: string; arquivo?: ArquivoConversa };
type Pagina = { items: Conversa[]; total: number; nao_lidas: number };
type Detalhe = Conversa & { mensagens: MensagemConversa[]; decisoes_ia: DecisaoIA[] };

const ESTADO: Record<string, string> = { pendente: "Na fila", em_andamento: "Enviando", enviada: "Enviada", entregue: "Entregue", lida: "Lida", morta: "Falhou", bloqueada: "Retida" };
const quando = (iso: string) => (new Date(iso).toDateString() === new Date().toDateString() ? horaBR(iso) : diaHoraBR(iso));
// o contato é E.164 sem o «+» (55 + DDD + número)
const fone = (c: string) => (c.length === 13 && c.startsWith("55") ? maskPhone(c.slice(2)) : c);
// CH-IA: o que a IA decidiu, em palavras. Os códigos vêm do servidor (sem texto do cliente).
const MOTIVO_IA: Record<string, string> = {
  pediu_humano: "o cliente pediu uma pessoa",
  reclamacao: "reclamação",
  negociacao: "negociação de preço ou desconto",
  pagamento: "pagamento ou cobrança",
  nao_sei: "dúvida que a IA não soube responder",
  outro: "pedido que a IA não pode atender",
  limite: "limite de respostas automáticas do dia",
  teto: "limite de gasto da IA",
  anexo: "imagem, áudio ou documento",
  erro_ia: "IA indisponível",
  fora_do_horario: "fora do horário das respostas automáticas",
  silencio_do_canal: "horário de silêncio do canal",
  saiu: "o cliente pediu para sair",
  ia_desligada: "IA da empresa desativada",
  sem_provedor: "IA não configurada",
  canal_recusou: "o canal recusou o envio",
};
const FERRAMENTA_IA: Record<string, string> = { buscar_produtos: "preços e estoque", informacoes_loja: "dados da loja", meus_pedidos: "pedidos do cliente", encaminhar_atendente: "encaminhamento" };
const textoDecisao = (d: DecisaoIA) => {
  const motivo = MOTIVO_IA[d.motivo] ?? d.motivo;
  const usou = d.ferramentas.length ? ` (consultou ${[...new Set(d.ferramentas)].map((f) => FERRAMENTA_IA[f] ?? f).join(", ")})` : "";
  if (d.decisao === "respondeu") return `A IA respondeu${usou}.`;
  if (d.decisao === "encaminhou") return `A IA encaminhou a uma pessoa: ${motivo}${usou}.`;
  if (d.decisao === "processando") return "A IA está preparando uma resposta…";
  return `A IA não respondeu: ${motivo}.`;
};

function ModalModeloOficial({ conversa, onFechar }: { conversa: Conversa; onFechar: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const modelos = useQuery({
    queryKey: ["wa-oficial-modelos"],
    queryFn: () => api.call(api.client.GET("/canais-mensagem/whatsapp/oficial/modelos")) as Promise<ModeloOficialItem[]>,
  });
  const disponiveis = (modelos.data ?? []).filter((m) => m.aprovado && !m.exige_documento);
  const [chaveModelo, setChaveModelo] = useState("");
  const selecionado = disponiveis.find((m) => `${m.nome}:${m.idioma}` === chaveModelo) ?? disponiveis[0];
  const idSel = selecionado ? `${selecionado.nome}:${selecionado.idioma}` : "";
  const [estadoVars, setEstadoVars] = useState<{ id: string; valores: string[] }>({ id: "", valores: [] });
  const chaveRef = useRef<string>("");
  const valores =
    estadoVars.id === idSel
      ? estadoVars.valores
      : iniciaisModeloMeta(selecionado?.num_variaveis ?? 0, conversa.nome ? [conversa.nome] : []);
  const foraJanela = !conversa.janela_ate;
  // marketing parte da empresa mesmo dentro da janela: pede o consentimento registrado (o servidor confere de novo)
  const marketing = selecionado?.categoria === "marketing";
  const semConsentimento = (foraJanela || marketing) && conversa.consentimento !== "concedido";
  const porque = semConsentimento ? (marketing ? "Modelo de marketing só é enviado com o consentimento registrado do contato." : "Fora da janela de 24 h: o contato precisa ter consentimento ativo.") : "";
  const podeEnviar = variaveisModeloValidas(selecionado, valores) && !semConsentimento;

  const { executar: enviar, ocupado: enviando } = useAcaoUnica(async () => {
    if (!selecionado || !podeEnviar) return;
    if (!chaveRef.current) chaveRef.current = novoId();
    try {
      const r = await api.call(
        api.client.POST("/canais-mensagem/whatsapp/oficial/enviar", {
          body: {
            contato: conversa.contato,
            modelo: selecionado.nome,
            idioma: selecionado.idioma,
            variaveis: valores.map((v) => v.trim()),
            chave: chaveRef.current,
          },
        }),
      );
      await Promise.all([qc.invalidateQueries({ queryKey: ["conversa", conversa.id] }), qc.invalidateQueries({ queryKey: ["conversas"] })]);
      if (r.estado === "bloqueada") {
        toast(r.erro ? `Mensagem retida: ${r.erro}` : "Mensagem retida na fila.", "erro");
      } else {
        toast("Modelo na fila de envio.");
      }
      onFechar();
    } catch (e) {
      toast(msgErro(e, "Não foi possível enviar o modelo."), "erro");
    }
  });

  return (
    <Modal
      open
      onClose={onFechar}
      title="Enviar modelo aprovado"
      footer={
        <>
          <button type="button" className="btn ghost" onClick={onFechar}>Cancelar</button>
          <button type="button" className="btn primary" onClick={() => void enviar()} disabled={!podeEnviar || enviando} aria-busy={enviando} title={porque || undefined} data-testid="conversa-modelo-enviar">
            <PaperPlaneTilt size={16} /> {enviando ? "Enviando…" : "Enviar modelo"}
          </button>
        </>
      }
    >
      <div className="cv-modelo-modal" data-testid="conversa-modelo-modal">
        <p className="muted cv-modelo-dest">
          Para <b>{conversa.nome || fone(conversa.contato)}</b> ({fone(conversa.contato)}).{" "}
          {foraJanela ? "Fora da janela de 24 h: exige consentimento ativo." : "Dentro da janela de 24 h."}
        </p>
        {modelos.isPending && <Spinner />}
        {estadoDaLista(modelos, false) === "erro" && <ErroCarregar q={modelos} oque="os modelos do WhatsApp oficial" />}
        {modelos.isSuccess && disponiveis.length === 0 && (
          <Empty icon={<FileText size={26} />} title="Nenhum modelo aprovado disponível" text="Aprove um modelo de texto na conta da Meta. Modelos com documento (PDF) são enviados pelo envio de pedidos e boletos." />
        )}
        {selecionado && (
          <>
            <Field label="Modelo aprovado">
              <Select
                value={idSel}
                onChange={(e) => {
                  const prox = disponiveis.find((m) => `${m.nome}:${m.idioma}` === e.target.value);
                  setChaveModelo(e.target.value);
                  chaveRef.current = novoId();
                  setEstadoVars({
                    id: e.target.value,
                    valores: iniciaisModeloMeta(prox?.num_variaveis ?? 0, conversa.nome ? [conversa.nome] : []),
                  });
                }}
                options={disponiveis.map((m) => ({ value: `${m.nome}:${m.idioma}`, label: `${m.nome} (${m.idioma})` }))}
                aria-label="Modelo aprovado do WhatsApp oficial"
                data-testid="conversa-modelo-select"
              />
            </Field>
            <CamposVariaveisModelo
              modelo={selecionado}
              valores={valores}
              onChange={(novos) => {
                chaveRef.current = novoId();
                setEstadoVars({ id: idSel, valores: novos });
              }}
            />
            {marketing && <p className="muted cv-modelo-dest">Marketing respeita o horário de silêncio e o limite de mensagens por contato.</p>}
            {porque && (
              <p className="cv-aviso" role="status" data-testid="conversa-modelo-bloqueio">
                {porque}
              </p>
            )}
          </>
        )}
      </div>
    </Modal>
  );
}

function Fio({ id, onVoltar, podeResponder }: { id: string; onVoltar: () => void; podeResponder: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [texto, setTexto] = useState("");
  const [modalModelo, setModalModelo] = useState(false);
  const [lendo, setLendo] = useState<{ id: string; mime: string } | null>(null);
  const fim = useRef<HTMLDivElement>(null);
  const det = useQuery({
    queryKey: ["conversa", id],
    queryFn: () => api.call(api.client.GET("/conversas/{id}", { params: { path: { id } } })) as Promise<Detalhe>,
    refetchInterval: 5_000,
  });
  const d = det.data;
  const n = d?.mensagens.length ?? 0;
  // com chaves: o scrollIntoView do Edge/Chrome atual devolve uma Promise, e o React tentaria chamá-la como limpeza do efeito
  useEffect(() => {
    fim.current?.scrollIntoView({ block: "end" });
  }, [n, id]);
  // ao abrir (ou chegar mensagem nova com a conversa aberta), marca como lida
  useEffect(() => {
    if (!d || d.nao_lidas === 0 || !podeResponder) return;
    void api.call(api.client.POST("/conversas/{id}/lida", { params: { path: { id } }, body: { lida: true } })).then(() => qc.invalidateQueries({ queryKey: ["conversas"] }));
  }, [d?.nao_lidas, id]); // eslint-disable-line react-hooks/exhaustive-deps -- só quando o contador de não lidas ou a conversa mudam

  const { executar: enviar, ocupado: enviando } = useAcaoUnica(async () => {
    const t = texto.trim();
    if (!t) return;
    try {
      await api.call(api.client.POST("/conversas/{id}/responder", { params: { path: { id } }, body: { texto: t } }));
      setTexto("");
      await Promise.all([qc.invalidateQueries({ queryKey: ["conversa", id] }), qc.invalidateQueries({ queryKey: ["conversas"] })]);
    } catch (e) {
      toast(msgErro(e, "Não foi possível enviar."), "erro");
    }
  });
  async function definirIA(estado: "auto" | "humano") {
    try {
      await api.call(api.client.POST("/conversas/{id}/ia", { params: { path: { id } }, body: { estado } }));
      await Promise.all([qc.invalidateQueries({ queryKey: ["conversa", id] }), qc.invalidateQueries({ queryKey: ["conversas"] })]);
      toast(estado === "auto" ? "A conversa voltou para a IA." : "Você assumiu a conversa.");
    } catch (e) {
      toast(msgErro(e, "Não foi possível alterar o atendimento."), "erro");
    }
  }
  async function arquivar(arquivar: boolean) {
    try {
      await api.call(api.client.POST("/conversas/{id}/arquivar", { params: { path: { id } }, body: { arquivar } }));
      await qc.invalidateQueries({ queryKey: ["conversas"] });
      toast(arquivar ? "Conversa arquivada." : "Conversa reaberta.");
      if (arquivar) onVoltar();
    } catch (e) {
      toast(msgErro(e, "Não foi possível arquivar."), "erro");
    }
  }
  if (det.isPending) return <Spinner />;
  if (!d) return <ErroCarregar q={det} oque="a conversa" />;
  const linha = [
    ...d.mensagens.map((m) => ({ k: "m" as const, t: new Date(m.criado_em).getTime(), m })),
    ...(d.decisoes_ia ?? []).filter((x) => x.motivo !== "mensagem_mais_nova").map((x) => ({ k: "ia" as const, t: new Date(x.criado_em).getTime(), x })),
  ].sort((a, b) => a.t - b.t);
  // só aparece onde a IA já agiu: quem nunca ligou as respostas automáticas não vê faixa nenhuma (a resposta de uma pessoa também põe a conversa em «humano»)
  const iaAtiva = d.ia_estado === "precisa_atendente" || (d.decisoes_ia ?? []).length > 0;
  const aberta = !!d.janela_ate && d.consentimento !== "revogado";
  const oficial = !!d.whatsapp_oficial;
  const podeModelo = oficial && d.consentimento !== "revogado" && (!!d.janela_ate || d.consentimento === "concedido");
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
  return (
    <div className="cv-fio" data-testid="conversa-fio">
      <header className="cv-fio-cab">
        <button className="btn ghost sm cv-voltar" onClick={onVoltar} aria-label="Voltar à lista">
          <ArrowLeft size={16} />
        </button>
        <div className="cv-fio-nome">
          <b>{d.nome || fone(d.contato)}</b>
          <small>{fone(d.contato)}{d.pessoa_id ? " · cliente cadastrado" : ""}</small>
        </div>
        <span className={`status ${d.consentimento === "concedido" ? "s-ok" : d.consentimento === "revogado" ? "s-cancel" : "s-draft"}`} data-testid="conversa-consentimento">
          {d.consentimento === "concedido" ? "Aceita mensagens" : d.consentimento === "revogado" ? "Solicitou descadastro" : "Sem consentimento ativo"}
        </span>
        {podeResponder && (
          <button className="btn ghost sm" onClick={() => arquivar(!d.arquivada)} aria-label={d.arquivada ? "Reabrir conversa" : "Arquivar conversa"}>
            <Archive size={16} />
          </button>
        )}
      </header>
      {iaAtiva && (
        <div className={`cv-ia ${d.ia_estado}`} data-testid="conversa-ia" data-estado={d.ia_estado}>
          <span>
            {d.ia_estado === "precisa_atendente" ? `Precisa de atendente: ${MOTIVO_IA[d.ia_motivo] ?? "a IA transferiu a conversa"}.` : d.ia_estado === "humano" ? "Atendimento por uma pessoa. A IA retorna automaticamente após 12 h sem resposta." : "A IA está atendendo esta conversa."}
          </span>
          {podeResponder && d.ia_estado !== "humano" && <button className="btn sm" onClick={() => definirIA("humano")} data-testid="ia-assumir">Assumir</button>}
          {podeResponder && d.ia_estado !== "auto" && <button className="btn sm ghost" onClick={() => definirIA("auto")} data-testid="ia-devolver">Devolver à IA</button>}
        </div>
      )}
      <div className="cv-msgs" role="log" aria-label="Mensagens">
        {linha.map((it) =>
          it.k === "ia" ? (
            <p key={`ia-${it.x.id}`} className="cv-nota-ia" data-testid="conversa-decisao-ia" data-decisao={it.x.decisao}>{textoDecisao(it.x)}</p>
          ) : (
          (({ m }) => (
          <div key={m.id} className={`cv-bolha ${m.direcao} ${m.autor === "Assistente IA" ? "ia" : ""}`} data-direcao={m.direcao} data-ia={m.autor === "Assistente IA" ? "1" : "0"}>
            {/* com o arquivo na bolha, a marca «[imagem]» não precisa aparecer */}
            {!(m.arquivo?.estado === "guardada" && m.texto.startsWith("[")) && <p>{m.texto || (m.tipo === "documento" ? "[documento]" : "")}</p>}
            {m.arquivo && (
              <ArquivoDaBolha conversa={id} mensagem={m.id} arquivo={m.arquivo} entrada={m.direcao === "entrada"} onLer={() => setLendo({ id: m.id, mime: m.arquivo!.mime })} />
            )}
            <small>
              {m.direcao === "saida" && m.autor ? `${m.autor} · ` : ""}
              {quando(m.criado_em)}
              {m.direcao === "saida" && m.estado ? ` · ${ESTADO[m.estado] ?? m.estado}` : ""}
            </small>
            {m.erro && <small className="cv-erro">{m.erro}</small>}
          </div>
          ))(it)
          ),
        )}
        <div ref={fim} />
      </div>
      {podeResponder && (
        <footer className="cv-compor">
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
                <FileText size={15} /> Enviar modelo
              </button>
            </div>
          )}
          <div className="cv-linha">
            <textarea rows={2} maxLength={1500} value={texto} onChange={(e) => setTexto(e.target.value)} disabled={!aberta || enviando} placeholder={aberta ? "Informe a resposta" : "Resposta indisponível"} aria-label="Resposta ao contato" />
            <button className="btn primary" onClick={() => void enviar()} disabled={!aberta || enviando || !texto.trim()} aria-busy={enviando} data-testid="conversa-enviar" aria-label="Enviar resposta">
              <PaperPlaneTilt size={16} /> Enviar
            </button>
          </div>
        </footer>
      )}
      {modalModelo && oficial && <ModalModeloOficial conversa={d} onFechar={() => setModalModelo(false)} />}
      {lendo && (
        <Suspense fallback={null}>
          <LerDoArquivo conversa={id} mensagem={lendo.id} mime={lendo.mime} semCliente={!d.pessoa_id} onFechar={() => setLendo(null)} />
        </Suspense>
      )}
    </div>
  );
}

export function Conversas() {
  const can = useCan();
  const [busca, setBusca] = useState("");
  const [naoLidas, setNaoLidas] = useState(false);
  const [arquivadas, setArquivadas] = useState(false);
  const [precisa, setPrecisa] = useState(false);
  const [sel, setSel] = useState<string | null>(null);
  const { b } = useDebounced({ b: busca }, 300);
  const filtro = JSON.stringify([b, naoLidas, arquivadas, precisa]);
  const [pg, setPg] = useState({ filtro, n: 1 });
  const pagina = pg.filtro === filtro ? pg.n : 1; // filtro novo volta à primeira página
  const lista = useQuery({
    queryKey: ["conversas", b, naoLidas, arquivadas, precisa, pagina],
    queryFn: () => api.call(api.client.GET("/conversas", { params: { query: { busca: b || undefined, nao_lidas: naoLidas, arquivadas, precisa_atendente: precisa || undefined, page: pagina, per_page: 30 } } })) as Promise<Pagina>,
    refetchInterval: 8_000,
    placeholderData: keepPreviousData,
  });
  const itens = lista.data?.items ?? [];
  return (
    <div className="cv-pg" data-testid="conversas" data-aberta={sel ? "1" : "0"}>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>Conversas</h1>
        </div>
      </div>
      <div className="cv-grade">
        <aside className="cv-lista" aria-label="Conversas">
          <div className="cv-busca">
            <MagnifyingGlass size={16} />
            <ComMicrofone aoTexto={setBusca}>
              <input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar por nome ou telefone" aria-label="Buscar conversa" />
            </ComMicrofone>
          </div>
          <div className="cv-filtros">
            <button className={`cm-chip ${!naoLidas && !arquivadas && !precisa ? "on" : ""}`} onClick={() => (setNaoLidas(false), setArquivadas(false), setPrecisa(false))}>Todas</button>
            <button className={`cm-chip ${naoLidas ? "on" : ""}`} onClick={() => (setNaoLidas(true), setArquivadas(false), setPrecisa(false))} data-testid="filtro-nao-lidas">
              Não lidas{lista.data?.nao_lidas ? ` (${lista.data.nao_lidas})` : ""}
            </button>
            <button className={`cm-chip ${precisa ? "on" : ""}`} onClick={() => (setPrecisa(true), setNaoLidas(false), setArquivadas(false))} data-testid="filtro-precisa-atendente">Precisa de atendente</button>
            <button className={`cm-chip ${arquivadas ? "on" : ""}`} onClick={() => (setArquivadas(true), setNaoLidas(false), setPrecisa(false))}>Arquivadas</button>
          </div>
          {can("conversas.responder") && <EspacoSemCadastro />}
          {lista.isPending && <Spinner />}
          {estadoDaLista(lista, false) === "erro" && <ErroCarregar q={lista} oque="as conversas" />}
          {lista.data && itens.length === 0 && <Empty icon={<ChatCircleText size={28} />} title="Nenhuma conversa" text="As mensagens de clientes ao WhatsApp da empresa aparecem aqui." />}
          <ul className="cv-itens">
            {itens.map((c) => (
              <li key={c.id}>
                <button className={`cv-item ${sel === c.id ? "sel" : ""}`} onClick={() => setSel(c.id)} data-testid="conversa-item" data-nao-lidas={c.nao_lidas}>
                  <span className="cv-item-topo">
                    <b>{c.nome || fone(c.contato)}</b>
                    <small>{quando(c.ultima_em)}</small>
                  </span>
                  <span className="cv-item-previa">{c.previa || "—"}</span>
                  {c.ia_estado === "precisa_atendente" && <span className="cv-precisa" data-testid="conversa-precisa">Precisa de atendente</span>}
                  {c.nao_lidas > 0 && <span className="cv-bolinha" aria-label={`${c.nao_lidas} não lidas`}>{c.nao_lidas}</span>}
                </button>
              </li>
            ))}
          </ul>
          <RodapePaginacao pagina={pagina} total={lista.data?.total ?? 0} tamanho={30} paginar={(n) => setPg({ filtro, n })} nome="conversa" plural="conversas" botoes="icones" botaoClasse="btn ghost sm" esconder="tudo" />
        </aside>
        <section className="cv-painel">
          {sel ? <Fio key={sel} id={sel} onVoltar={() => setSel(null)} podeResponder={can("conversas.responder")} /> : <div className="cv-vazio">Selecione uma conversa.</div>}
        </section>
      </div>
    </div>
  );
}
