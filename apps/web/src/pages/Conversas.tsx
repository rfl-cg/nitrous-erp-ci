import "./conversas.css";
import { Archive, ArrowLeft, ChatCircleText, MagnifyingGlass, PaperPlaneTilt } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { useDebounced } from "../lib/debounce";
import { msgErro } from "../lib/erro";
import { diaHoraBR, horaBR, maskPhone } from "../lib/format";
import { api, useCan } from "../lib/session";
import { ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { RodapePaginacao } from "../ui/Paginacao";
import { Empty, Spinner, useToast } from "../ui/ui";
import { useAcaoUnica } from "../ui/useAcaoUnica";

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
};
type DecisaoIA = { id: string; decisao: "processando" | "respondeu" | "encaminhou" | "ignorou"; motivo: string; ferramentas: string[]; custo_microusd: number; criado_em: string };
type MensagemConversa = { id: string; direcao: "entrada" | "saida"; tipo: string; texto: string; estado: string; erro: string; autor: string; criado_em: string };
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
  teto: "teto de gasto da IA",
  anexo: "imagem, áudio ou documento",
  erro_ia: "IA indisponível",
  fora_do_horario: "fora do horário das respostas automáticas",
  silencio_do_canal: "horário de silêncio do canal",
  saiu: "o cliente pediu para sair",
  ia_desligada: "IA da empresa desligada",
  sem_provedor: "IA não configurada",
  canal_recusou: "o canal recusou o envio",
};
const FERRAMENTA_IA: Record<string, string> = { buscar_produtos: "preços e estoque", informacoes_loja: "dados da loja", meus_pedidos: "pedidos do cliente", encaminhar_atendente: "encaminhamento" };
const textoDecisao = (d: DecisaoIA) => {
  const motivo = MOTIVO_IA[d.motivo] ?? d.motivo;
  const usou = d.ferramentas.length ? ` (consultou ${[...new Set(d.ferramentas)].map((f) => FERRAMENTA_IA[f] ?? f).join(", ")})` : "";
  if (d.decisao === "respondeu") return `A IA respondeu${usou}.`;
  if (d.decisao === "encaminhou") return `A IA passou para uma pessoa: ${motivo}${usou}.`;
  if (d.decisao === "processando") return "A IA está preparando uma resposta…";
  return `A IA não respondeu: ${motivo}.`;
};

function Fio({ id, onVoltar, podeResponder }: { id: string; onVoltar: () => void; podeResponder: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [texto, setTexto] = useState("");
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
      toast(msgErro(e, "Não foi possível mudar o atendimento."), "erro");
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
  const motivo = d.consentimento === "revogado" ? "O contato pediu para não receber mensagens." : "A janela de 24 h fechou: só dá para responder depois que o contato escrever de novo.";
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
          {d.consentimento === "concedido" ? "Aceita mensagens" : d.consentimento === "revogado" ? "Pediu para sair" : "Sem consentimento ativo"}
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
            {d.ia_estado === "precisa_atendente" ? `Precisa de atendente: ${MOTIVO_IA[d.ia_motivo] ?? "a IA passou a conversa"}.` : d.ia_estado === "humano" ? "Atendimento por uma pessoa. A IA volta sozinha depois de 12 h sem resposta." : "A IA está atendendo esta conversa."}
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
            <p>{m.texto || (m.tipo === "documento" ? "[documento]" : "")}</p>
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
          <div className="cv-linha">
            <textarea rows={2} maxLength={1500} value={texto} onChange={(e) => setTexto(e.target.value)} disabled={!aberta || enviando} placeholder={aberta ? "Escreva a resposta" : "Resposta indisponível"} aria-label="Resposta ao contato" />
            <button className="btn primary" onClick={() => void enviar()} disabled={!aberta || enviando || !texto.trim()} aria-busy={enviando} data-testid="conversa-enviar" aria-label="Enviar resposta">
              <PaperPlaneTilt size={16} /> Enviar
            </button>
          </div>
        </footer>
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
            <input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar por nome ou telefone" aria-label="Buscar conversa" />
          </div>
          <div className="cv-filtros">
            <button className={`cm-chip ${!naoLidas && !arquivadas && !precisa ? "on" : ""}`} onClick={() => (setNaoLidas(false), setArquivadas(false), setPrecisa(false))}>Todas</button>
            <button className={`cm-chip ${naoLidas ? "on" : ""}`} onClick={() => (setNaoLidas(true), setArquivadas(false), setPrecisa(false))} data-testid="filtro-nao-lidas">
              Não lidas{lista.data?.nao_lidas ? ` (${lista.data.nao_lidas})` : ""}
            </button>
            <button className={`cm-chip ${precisa ? "on" : ""}`} onClick={() => (setPrecisa(true), setNaoLidas(false), setArquivadas(false))} data-testid="filtro-precisa-atendente">Precisa de atendente</button>
            <button className={`cm-chip ${arquivadas ? "on" : ""}`} onClick={() => (setArquivadas(true), setNaoLidas(false), setPrecisa(false))}>Arquivadas</button>
          </div>
          {lista.isPending && <Spinner />}
          {estadoDaLista(lista, false) === "erro" && <ErroCarregar q={lista} oque="as conversas" />}
          {lista.data && itens.length === 0 && <Empty icon={<ChatCircleText size={28} />} title="Nenhuma conversa" text="Quando um cliente escrever para o WhatsApp da empresa, a conversa aparece aqui." />}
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
          {sel ? <Fio key={sel} id={sel} onVoltar={() => setSel(null)} podeResponder={can("conversas.responder")} /> : <div className="cv-vazio">Escolha uma conversa.</div>}
        </section>
      </div>
    </div>
  );
}
