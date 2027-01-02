// IA-01: painel do Assistente (design/assistente-preview.html, opção A). Gaveta à direita no computador; folha lateral no tablet e de baixo
// no celular (o Drawer/Sheet do app decide). O modelo só PROPÕE: cada proposta chega como cartão e só o clique em «Confirmar» executa.
// Carregado só na primeira abertura (lazy no Shell).
import { reduzMovimento, useMedia } from "../lib/midia";
import { ArrowLeft, ArrowRight, ArrowsIn, ArrowsOut, Check, GearSix, Info, Lock, Microphone, Paperclip, Phone, PaperPlaneRight, PencilSimple, ShieldCheck, ShoppingCart, SpeakerHigh, SpeakerSlash, Sparkle, Stop, Warning, WifiSlash, X } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useLocation, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { ehProblema, type Schemas } from "@nitrous/api-client";
import { api, useCan, useMe } from "../lib/session";
import { useRede } from "../lib/offline/rede";
import { useModoUI } from "../shell/modo-ui";
import { useLayer } from "../ui/layers";
import { ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Drawer, Sheet, Spinner } from "../ui/ui";
import type { PedidoAssistente } from "./eventos";
import type { Toque } from "./conversa/Cartoes";
import { useLeitura, useVoz } from "./conversa/useVoz";
import type { Transporte } from "../lib/voz";
import type { Turno } from "./conversa/ligacao/controle";
import "./assistente-ia.css";
import "./conversa/conversa.css";
import { lerArquivoDoPedido, refrescaTelasDoPedido } from "./conversa/lerArquivo";
import { usdDeMicro } from "../lib/numeros";

// Partes que só aparecem com um recurso ligado (ou ao abrir as configurações) ficam fora do pacote do painel (teto em scripts/bundle-tetos.json)
const Joinha = lazy(() => import("./conversa/Joinha"));
const Lembrar = lazy(() => import("./conversa/Lembrar"));
const Fontes = lazy(() => import("./conversa/Fontes"));
const ConfigAssistente = lazy(() => import("./ConfigAssistente"));
const Cartoes = lazy(() => import("./conversa/Cartoes"));
// CO-05: o modo ligação só baixa quando alguém toca em «Ligar»
const ModoLigacao = lazy(() => import("./conversa/ligacao/ModoLigacao"));
// CRM-G07: o rascunho do «Ler pedido» só baixa quando alguém envia um arquivo
const LerPedido = lazy(() => import("./conversa/LerPedido"));
const Pensando = lazy(() => import("./conversa/Pensando")); // IA-ESFORCO-62

type Acao = Schemas["IAAcao"];
type Uso = Schemas["IAUso"];
type CartaoConv = Schemas["Cartao"];
type Vivo = Schemas["PedidoVivo"];
type Item =
  | { tipo: "eu"; texto: string; voz?: boolean }
  | { tipo: "ia"; texto: string; acoes: Acao[]; cartoes?: CartaoConv[]; semIA?: boolean; tentarIA?: string; mensagemId?: string; fontes?: Schemas["IAFonte"][]; sugestoes?: string[]; memorias?: string[] }
  | { tipo: "erro"; texto: string; pergunta: string }
  | { tipo: "leitura"; dados: Schemas["LeituraPedido"]; fechada: "aplicada" | "descartada" | null };

export const VIVO_KEY = ["ia-pedido-vivo"] as const;

export const USO_KEY = ["ia-uso"] as const;
const SUGESTOES = ["Lançar uma conta a pagar", "Quais contas vencem esta semana?", "Fazer um orçamento", "Cadastrar um cliente"];

/** IA-ESFORCO-62: com estes níveis o modelo pensa antes de escrever. */
const pensa = (u?: Uso) => ["baixo", "alto", "maximo"].includes(u?.esforco ?? "");

const msgDe = (e: unknown, padrao: string) => (e instanceof Error && e.message ? e.message : padrao);

function Gasto({ uso }: { uso?: Uso }) {
  if (!uso) return null;
  const p = uso.teto_microusd > 0 ? Math.min(1, uso.gasto_microusd / uso.teto_microusd) : 1;
  const cls = p >= 1 ? "cheio" : p >= 0.8 ? "alto" : "";
  return (
    <div className={`gasto ${cls}`} aria-label="Gasto de IA hoje">
      <div className="l">
        <span>IA hoje: <b className="num">{usdDeMicro(uso.gasto_microusd)}</b> de <span className="num">{usdDeMicro(uso.teto_microusd)}</span></span>
        <span>{p >= 1 ? "teto atingido" : "zera à meia-noite"}</span>
      </div>
      {uso.cache_acerto_pct !== undefined && (
        <div className="l" data-testid="ia-cache"><span>Cache de prompt hoje</span><span><b className="num">{uso.cache_acerto_pct}%</b> da entrada</span></div>
      )}
      <div className="tr" role="progressbar" aria-valuenow={Math.round(p * 100) /* guarda-arred: barra de progresso em % */} aria-valuemin={0} aria-valuemax={100} aria-label="Gasto de IA do dia"><i style={{ transform: `scaleX(${p})` }} /></div>
    </div>
  );
}

function Cartao({ inicial, aoMudar }: { inicial: Acao; aoMudar: () => void }) {
  const [acao, setAcao] = useState(inicial);
  const [editando, setEditando] = useState(false);
  const [vals, setVals] = useState<Record<string, string>>({});
  const [aviso, setAviso] = useState("");
  const nav = useNavigate();
  const qc = useQueryClient();
  const confirmar = useRef<HTMLButtonElement>(null);
  const aberta = acao.estado === "proposta";
  useEffect(() => { confirmar.current?.focus({ preventScroll: false }); }, []);
  const expirada = aberta && new Date(acao.expira_em).getTime() < Date.now();

  const atualizar = (a: Acao) => { setAcao(a); aoMudar(); };
  const mConfirmar = useMutation({
    mutationFn: () => api.call(api.client.POST("/ia/acoes/{id}/confirmar", { params: { path: { id: acao.id } } })),
    onSuccess: (r) => {
      setAviso(r.mudou ? "Os dados foram alterados desde a exibição do cartão. Nada foi salvo: confira o cartão atualizado e confirme novamente." : "");
      atualizar(r.acao);
      if (r.executada) void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "ia-uso" && q.queryKey[0] !== "me" });
    },
    onError: async (e) => { setAviso(msgDe(e, "Não foi possível confirmar.")); try { atualizar(await api.call(api.client.GET("/ia/acoes/{id}", { params: { path: { id: acao.id } } }))); } catch { /* melhor-esforço: mantém o cartão */ } },
  });
  const mCancelar = useMutation({
    mutationFn: () => api.call(api.client.POST("/ia/acoes/{id}/cancelar", { params: { path: { id: acao.id } } })),
    onSuccess: atualizar,
    onError: (e) => setAviso(msgDe(e, "Não foi possível cancelar.")),
  });
  const mEditar = useMutation({
    mutationFn: () => api.call(api.client.PATCH("/ia/acoes/{id}", { params: { path: { id: acao.id } }, body: { campos: Object.entries(vals).map(([caminho, valor]) => ({ caminho, valor })) } })),
    onSuccess: (a) => { setEditando(false); setVals({}); setAviso(""); atualizar(a); },
    onError: (e) => setAviso(msgDe(e, "Não foi possível salvar a edição.")),
  });
  const ocupado = mConfirmar.isPending || mCancelar.isPending || mEditar.isPending;
  const c = acao.cartao;
  const tag =
    acao.estado === "confirmada" ? <span className="tag ok">Concluído</span>
    : acao.estado === "cancelada" ? <span className="tag">Cancelado</span>
    : acao.estado === "expirada" || expirada ? <span className="tag">Expirou</span>
    : acao.estado === "falhou" ? <span className="tag dn">Falhou</span>
    : <span className="tag wr">Aguardando confirmação</span>;

  return (
    <div className={`ac ${acao.estado}`} role="group" aria-label={c.titulo} data-testid="ia-cartao" data-estado={acao.estado}>
      <div className="ac-h">
        <span className="wi"><Sparkle className="ic" /></span>
        <h4>{c.titulo}<small>{c.risco === "alto" ? "risco alto" : c.risco === "medio" ? "risco médio" : "risco baixo"} · {c.ferramenta}</small></h4>
        {tag}
      </div>
      <dl>
        {c.linhas.map((l) => (
          <div key={l.caminho + l.rotulo}>
            <dt>{l.rotulo}</dt>
            <dd>
              {editando && l.editavel ? (
                <input value={vals[l.caminho] ?? l.valor} aria-label={l.rotulo} onChange={(e) => setVals((v) => ({ ...v, [l.caminho]: e.target.value }))} />
              ) : l.valor}
            </dd>
          </div>
        ))}
      </dl>
      {c.avisos.map((a) => <div className="perm" key={a}><ShieldCheck className="ic" /><div>{a}</div></div>)}
      {aviso && <div className="alert dan" role="alert"><Warning className="ic" /><div>{aviso}</div></div>}
      {acao.erro && acao.estado === "proposta" && !aviso && <div className="alert dan" role="alert"><Warning className="ic" /><div>{acao.erro}</div></div>}
      {aberta && !expirada && (
        <div className="ac-f">
          <button ref={confirmar} type="button" className="btn primary" onClick={() => mConfirmar.mutate()} disabled={ocupado || editando}>
            {mConfirmar.isPending ? <Spinner label="Confirmando" /> : <Check className="ic" />}Confirmar
          </button>
          {editando ? (
            <button type="button" className="btn" onClick={() => mEditar.mutate()} disabled={ocupado || Object.keys(vals).length === 0}>{mEditar.isPending ? <Spinner label="Salvando" /> : null}Salvar edição</button>
          ) : (
            <button type="button" className="btn" onClick={() => setEditando(true)} disabled={ocupado}><PencilSimple className="ic" />Editar</button>
          )}
          <button type="button" className="btn ghost" onClick={() => (editando ? (setEditando(false), setVals({})) : mCancelar.mutate())} disabled={ocupado}>{editando ? "Voltar" : "Cancelar"}</button>
          <span className="fine">Nada é salvo antes de «Confirmar». Válido por 10 minutos.</span>
        </div>
      )}
      {(acao.estado === "expirada" || expirada) && <div className="res-c">Esta proposta expirou. Solicite novamente ao Assistente.</div>}
      {acao.estado === "cancelada" && <div className="res-c">Cancelado. Nada foi salvo.</div>}
      {acao.estado === "confirmada" && acao.resultado && (
        <div className="res" role="status">
          <div className="ok"><span className="chk"><Check className="ic" weight="bold" /></span>{acao.resultado.texto}</div>
          {acao.resultado.link && <button type="button" className="lnk" onClick={() => void nav({ to: acao.resultado!.link } as never)}>Abrir o registro<ArrowRight className="ic" /></button>}
        </div>
      )}
    </div>
  );
}

const useEstreito = () => useMedia("(max-width: 600px)");
const useLargo = (min: number) => useMedia(`(min-width: ${min}px)`);

/** Pedido vivo: o mesmo orçamento da tela de Orçamentos, com desfazer, resumo e cancelar. */
function VivoBloco({ v, aoToque, aoFalar, ocupado }: { v: Vivo; aoToque: (t: Toque) => void; aoFalar: (t: string) => void; ocupado: boolean }) {
  const nav = useNavigate();
  const carrinho: CartaoConv = { tipo: "carrinho", titulo: "Itens", linhas: v.itens, total: v.itens.length ? v.total : undefined, texto: "Nenhum item adicionado. Diga «duas caixas de arroz» ou toque em um produto." };
  return (
    <div className="cv-vivo" data-testid="pedido-vivo">
      <div className="cv-vh">
        <ShoppingCart className="ic" />
        <b>Pedido em andamento</b>
        <span className="tag in">mesmo registro da tela</span>
      </div>
      <div className="cv-kv"><span>Cliente</span><b data-testid="vivo-cliente">{v.cliente_nome || "—"}</b></div>
      {v.condicao && <div className="cv-kv"><span>Pagamento</span><b>{v.condicao}</b></div>}
      {v.desconto && <div className="cv-kv"><span>Desconto</span><b className="num">{v.desconto}</b></div>}
      <Suspense fallback={null}>
        <Cartoes cartoes={[carrinho]} aoToque={aoToque} aoFalar={aoFalar} aoCodigo={() => undefined} ocupado={ocupado} ativo={v.aberto} />
      </Suspense>
      <div className="cv-acts">
        <button type="button" className="btn sm" disabled={ocupado || !v.pode_desfazer} onClick={() => aoToque({ tipo: "desfazer" })} data-testid="vivo-desfazer">Desfazer</button>
        <button type="button" className="btn sm primary" disabled={ocupado || !v.pode_confirmar} onClick={() => aoFalar("resumo")} data-testid="vivo-resumo" title={v.pode_confirmar ? "" : "Falta item ou cliente"}>Revisar e gerar</button>
        {v.pedido_id && <button type="button" className="lnk" onClick={() => void nav({ to: v.link } as never)} data-testid="vivo-abrir">Abrir na tela<ArrowRight className="ic" /></button>}
      </div>
    </div>
  );
}

export default function PainelIA({ onFechar, inicial }: { onFechar: () => void; inicial?: PedidoAssistente | null }) {
  const modo = useModoUI();
  const toque = modo !== "desktop";
  const celular = modo === "celular";
  const can = useCan();
  const { data: me } = useMe();
  const loc = useLocation();
  const qc = useQueryClient();
  const rede = useRede();
  const [aberta, setAberta] = useState(toque);
  const [configAberta, setConfigAberta] = useState(false);
  const [expandido, setExpandido] = useState(false);
  // CEL-18: no celular (até 767 px) é sempre tela cheia, como no desenho
  const estreito = useEstreito() || celular;
  const largo = useLargo(900);
  const cheia = expandido || estreito;
  const [vivoAberto, setVivoAberto] = useState(false);
  const [itens, setItens] = useState<Item[]>([]);
  const [conversa, setConversa] = useState<string>();
  const [texto, setTexto] = useState("");
  const [ocupado, setOcupado] = useState(false);
  const [ligando, setLigando] = useState(false);
  const emLigacao = useRef(false);
  emLigacao.current = ligando;
  const fim = useRef<HTMLDivElement>(null);
  const titulo = useRef<HTMLHeadingElement>(null);
  const campo = useRef<HTMLTextAreaElement>(null);
  const enviouInicial = useRef(false);
  const textoAlcada = useRef("");
  const podeVender = can("vendas.orcamentos.criar");
  const podeAgir = can("ia.agir");
  // CO-02: quem pode agir também fala com os outros módulos (compras, financeiro, estoque, agenda) pelo mesmo caminho dos comandos
  const podeConversa = podeVender || podeAgir;
  const uso = useQuery({ queryKey: USO_KEY, queryFn: () => api.call(api.client.GET("/ia/uso")), staleTime: 15_000, refetchOnMount: "always" });
  // erro-silencioso: pedido vivo é sugestão em segundo plano (refaz a cada 8 s); sem resposta o painel segue sem o atalho
  const vivoQ = useQuery({ queryKey: VIVO_KEY, enabled: podeVender, queryFn: () => api.call(api.client.GET("/ia/pedido-vivo")), refetchInterval: 8000, retry: 0 });
  const vivo = vivoQ.data?.pedido;
  const servidorLigado = !!vivoQ.data?.transcricao_servidor;
  const chaves = [...new Set([...new URLSearchParams(typeof loc.searchStr === "string" ? loc.searchStr : "").keys()])];
  // só os NOMES dos filtros seguem para a IA (os valores podem ter dado de cliente)
  const contexto = inicial?.contexto ? inicial.contexto : `${loc.pathname}${chaves.length ? ` · filtros: ${chaves.join(", ")}` : ""} · ${me?.loja_atual.nome ?? "loja atual"}`;
  const leitura = useLeitura();
  const transporte: Transporte = {
    transcrever: async (audio, ms) => {
      const r = await api.call(api.client.POST("/ia/transcrever", { params: { query: { duracao_ms: Math.round(ms) } }, body: audio, bodySerializer: (b: unknown) => b as BodyInit, headers: { "Content-Type": audio.type || "audio/webm" } } as never));
      return (r as { texto: string }).texto;
    },
  };
  const voz = useVoz(transporte, servidorLigado, rede.online);

  const refrescar = () => void qc.invalidateQueries({ queryKey: USO_KEY });
  // IA-V2-05: com o recurso «stream» ligado na empresa, a resposta chega aos poucos e dá para parar

  const [parcial, setParcial] = useState<{ texto: string; status: string } | null>(null);
  const desde = useRef(0); // quando a pergunta saiu: o contador do «Pensando…»
  const parar = useRef<AbortController | null>(null);
  useEffect(() => () => parar.current?.abort(), []);
  const transmitir = async (pergunta: string): Promise<Schemas["ConversarOutput"]> => {
    const ctl = new AbortController();
    parar.current = ctl;
    let texto = "";
    let id = conversa;
    let fim: Schemas["ConversarOutput"] | null = null;
    let erro = "";
    desde.current = Date.now();
    setParcial({ texto: "", status: "" });
    try {
      const { postarSSE } = await import("../lib/sse");
      await postarSSE("/ia/conversar/stream", { mensagem: pergunta, conversa_id: conversa, contexto: { rota: loc.pathname, titulo: inicial?.contexto?.slice(0, 120) ?? me?.loja_atual.nome ?? "" } }, (e) => {
        const d = e.dados as { delta?: string; rotulo?: string; mensagem?: string; conversa_id?: string };
        if (e.evento === "inicio" && d.conversa_id) { id = d.conversa_id; setConversa(d.conversa_id); }
        else if (e.evento === "texto") { texto += d.delta ?? ""; setParcial({ texto, status: "" }); }
        else if (e.evento === "ferramenta") setParcial({ texto, status: d.rotulo ?? "consultando…" });
        else if (e.evento === "limpar") { texto = ""; setParcial({ texto, status: "" }); }
        else if (e.evento === "fim") fim = e.dados as Schemas["ConversarOutput"];
        else if (e.evento === "erro") erro = d.mensagem ?? "";
      }, ctl.signal);
    } catch (e) {
      if (!ctl.signal.aborted) throw e;
    } finally { parar.current = null; setParcial(null); }
    if (erro) throw new Error(erro);
    if (fim) return fim;
    // parada pela pessoa: fica o texto que já chegou
    return { resposta: texto.trim() ? `${texto.trim()} (resposta interrompida)` : "Resposta interrompida.", conversa_id: id ?? "", acoes: [] } as unknown as Schemas["ConversarOutput"];
  };
  const enviar = useMutation({
    mutationFn: async (pergunta: string) => {
      const ler = async () => (await uso.refetch({ cancelRefetch: false })).data;
      const inteira = () => api.call(api.client.POST("/ia/conversar", { body: { mensagem: pergunta, conversa_id: conversa, contexto: { rota: loc.pathname, titulo: inicial?.contexto?.slice(0, 120) ?? me?.loja_atual.nome ?? "" } } }));
      // O nível e o «tempo real» podem ter mudado em outra aba ou por outra pessoa: com o dado velho (ou em atualização), leia antes de escolher.
      const atual = uso.isFetching || uso.isStale ? await ler() : uso.data;
      // IA-ESFORCO-62: pensando, a resposta demora; o fluxo (também na ligação) não deixa a conexão cair e permite parar
      if (!pensa(atual) && (emLigacao.current || !atual?.recursos?.includes("stream"))) return inteira();
      try {
        return await transmitir(pergunta);
      } catch (e) {
        // quem decide é o servidor: ele recusa o fluxo antes de gravar a pergunta, então a chamada inteira pode ir uma vez
        if (!ehProblema(e, "ia_stream_desligado")) throw e;
        void ler();
        return inteira();
      }
    },
    onSuccess: (r) => { setConversa(r.conversa_id); setItens((l) => [...l, { tipo: "ia", texto: r.resposta, acoes: r.acoes, mensagemId: r.mensagem_id, fontes: r.fontes, sugestoes: r.sugestoes, memorias: r.memorias }]); if (!emLigacao.current) leitura.falar(r.resposta); refrescar(); },
    onError: (e, pergunta) => { setItens((l) => [...l, { tipo: "erro", texto: msgDe(e, "Não foi possível obter a resposta do Assistente."), pergunta }]); refrescar(); },
  });

  // um comando no pedido vivo: o interpretador local primeiro (sem IA e sem custo)
  const comandar = useCallback(async (corpo: Schemas["ComandoInput"]) => {
    const r = await api.call(api.client.POST("/ia/pedido-vivo/comando", { body: corpo }));
    if (podeVender) qc.setQueryData(VIVO_KEY, (a: Schemas["EstadoConversa"] | undefined) => ({ transcricao_servidor: a?.transcricao_servidor ?? false, pedido: r.pedido }));
    refrescaTelasDoPedido(qc);
    // uma ação dos outros módulos foi gravada ou desfeita: as telas deles (contas, estoque, compras, agenda) leem de novo
    if (r.cartoes.some((c) => c.tipo === "sucesso" && (c.passo_id || c.titulo === "Desfeito"))) void qc.invalidateQueries({ predicate: (q) => q.queryKey[0] !== "ia-uso" && q.queryKey[0] !== "me" });
    return r;
  }, [qc, podeVender]);

  const mostrar = (r: Schemas["ComandoOutput"], texto0?: string) => {
    if (r.mensagem && !emLigacao.current) leitura.falar(r.mensagem);
    if (r.cartoes.some((c) => c.tipo === "condicoes" && c.condicoes?.pedir_codigo_gerente)) textoAlcada.current = texto0 ?? textoAlcada.current;
    setItens((l) => [...l, { tipo: "ia", texto: r.mensagem, acoes: [], cartoes: r.cartoes, semIA: !r.usou_ia }]);
    refrescar();
  };

  const falhou = (e: unknown, pergunta: string) => setItens((l) => [...l, { tipo: "erro", texto: msgDe(e, "Não foi possível executar agora."), pergunta }]);

  const tocar = async (t: Toque) => {
    if (ocupado) return;
    setOcupado(true);
    try { mostrar(await comandar({ toque: t })); } catch (e) { falhou(e, ""); } finally { setOcupado(false); }
  };

  const perguntar = async (p: string, eraVoz = false, sugestao = false) => {
    const q = p.trim();
    if (!q || ocupado || enviar.isPending) return;
    setItens((l) => [...l, { tipo: "eu", texto: q, voz: eraVoz }]);
    setTexto("");
    // Uma sugestão do modelo continua a conversa. Nunca execute esse texto como comando local.
    if (sugestao || !podeConversa) return enviar.mutate(q);
    setOcupado(true);
    try {
      let r = await comandar({ texto: q });
      const emAndamento = !!vivo && vivo.aberto && (vivo.itens.length > 0 || !!vivo.cliente_id);
      // não entendeu: com um pedido em andamento a IA só entra se a pessoa pedir (botão «Tentar com a IA»; conta no teto); sem pedido, é conversa livre
      if (!r.entendido && (emAndamento || loc.pathname.startsWith("/campo")) && can("ia.usar") && uso.data?.provedor_ligado) {
        setItens((l) => [...l, { tipo: "ia", texto: "Comando não reconhecido. Deseja que a IA interprete a frase? O uso conta no teto de IA de hoje.", acoes: [], semIA: true, tentarIA: q }]);
        return;
      }
      if (r.entendido) { textoAlcada.current = q; return mostrar(r, q); }
      enviar.mutate(q);
    } catch (e) { falhou(e, q); } finally { setOcupado(false); }
  };
  const tentarComIA = async (i: number, q: string) => {
    if (ocupado) return;
    setItens((l) => l.map((m, j) => (j === i && m.tipo === "ia" ? { ...m, tentarIA: undefined } : m)));
    setOcupado(true);
    try {
      const r = await comandar({ texto: q, usar_ia: true });
      if (r.entendido) textoAlcada.current = q;
      mostrar(r, q);
    } catch (e) { falhou(e, ""); } finally { setOcupado(false); }
  };
  const liberar = async (codigo: string) => {
    if (ocupado || !textoAlcada.current) return;
    setOcupado(true);
    try { mostrar(await comandar({ texto: textoAlcada.current, codigo_gerente: codigo })); } catch (e) { falhou(e, ""); } finally { setOcupado(false); }
  };

  // CRM-G07: «Ler pedido». O arquivo vira um rascunho (nada é gravado); só «Adicionar ao pedido» grava, pelo mesmo caminho do pedido vivo.
  const lerArquivo = async (arquivo: File) => {
    if (ocupado) return;
    setItens((l) => [...l, { tipo: "eu", texto: `Ler pedido: ${arquivo.name}` }]);
    setOcupado(true);
    try {
      const r = await lerArquivoDoPedido(arquivo);
      setItens((l) => [...l, { tipo: "leitura", dados: r, fechada: null }]);
      refrescar();
    } catch (e) { falhou(e, ""); } finally { setOcupado(false); }
  };
  const aplicarLeitura = async (i: number, linhas: Schemas["AplicarLinha"][]) => {
    if (ocupado) return;
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST("/ia/pedido-vivo/ler-arquivo/aplicar", { body: { linhas } }));
      qc.setQueryData(VIVO_KEY, (a: Schemas["EstadoConversa"] | undefined) => ({ transcricao_servidor: a?.transcricao_servidor ?? false, pedido: r.pedido }));
      refrescaTelasDoPedido(qc);
      setItens((l) => l.map((m, j) => (j === i && m.tipo === "leitura" ? { ...m, fechada: "aplicada" } : m)));
      mostrar(r);
    } catch (e) { falhou(e, ""); } finally { setOcupado(false); }
  };
  const anexoRef = useRef<HTMLInputElement>(null);

  // CO-05: os três caminhos do modo ligação reaproveitam o chat (mesmo comando local, mesma IA, mesmo teto); só devolvem o turno para a voz
  const turnoDe = (r: Schemas["ComandoOutput"]): Turno => ({ fala: r.mensagem, cartoes: r.cartoes, semIA: !r.usou_ia });
  const processarLigacao = async (q: string): Promise<Turno> => {
    setItens((l) => [...l, { tipo: "eu", texto: q, voz: true }]);
    if (!podeVender) { const c = await enviar.mutateAsync(q); return { fala: c.resposta, cartoes: [] }; }
    setOcupado(true);
    try {
      let r = await comandar({ texto: q });
      const emAndamento = !!vivo && vivo.aberto && (vivo.itens.length > 0 || !!vivo.cliente_id);
      // sem as mãos para tocar em «Tentar com a IA»: com pedido em andamento a IA traduz a frase na hora (conta no teto; o servidor barra no limite)
      if (!r.entendido && (emAndamento || loc.pathname.startsWith("/campo")) && can("ia.usar") && uso.data?.provedor_ligado) r = await comandar({ texto: q, usar_ia: true });
      if (r.entendido) { textoAlcada.current = q; mostrar(r, q); return turnoDe(r); }
    } finally { setOcupado(false); }
    const c = await enviar.mutateAsync(q);
    return { fala: c.resposta, cartoes: [] };
  };
  const tocarLigacao = async (t: Toque): Promise<Turno> => {
    setOcupado(true);
    try { const r = await comandar({ toque: t }); mostrar(r); return turnoDe(r); } finally { setOcupado(false); }
  };
  const liberarLigacao = async (codigo: string): Promise<Turno> => {
    setOcupado(true);
    try { const r = await comandar({ texto: textoAlcada.current, codigo_gerente: codigo }); mostrar(r); return turnoDe(r); } finally { setOcupado(false); }
  };

  // pergunta que veio da ajuda (YT-08) ou da busca Ctrl K: entra no campo, e a da busca já segue
  useEffect(() => {
    if (enviouInicial.current || !inicial) return;
    enviouInicial.current = true;
    if (inicial.pergunta) { if (inicial.enviar) void perguntar(inicial.pergunta); else setTexto(inicial.pergunta); }
    if (inicial.ligar) setLigando(true);
    else if (inicial.gravar) { setExpandido(false); void voz.iniciar(); }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- roda só quando chega um pedido inicial novo; perguntar e voz mudam a cada render
  }, [inicial]);
  useEffect(() => { const r = requestAnimationFrame(() => setAberta(true)); return () => cancelAnimationFrame(r); }, []);
  useEffect(() => { (inicial?.pergunta && !inicial.enviar ? campo.current : titulo.current)?.focus({ preventScroll: true }); }, [inicial]);
  useEffect(() => { if (itens.length > 0 || enviar.isPending || ocupado) fim.current?.scrollIntoView({ block: "nearest" }); }, [itens, enviar.isPending, ocupado]);
  // voz: o texto ouvido vai para o campo editável, nunca direto para o servidor
  useEffect(() => { if (voz.transcricao) setTexto(voz.transcricao.texto); }, [voz.transcricao]);
  // tela cheia é um diálogo modal: a camada compartilhada cuida do Esc, do foco preso (Tab) e de devolver o foco ao fechar
  const refCheia = useRef<HTMLDivElement>(null);
  useLayer(cheia, refCheia, () => (estreito ? onFechar : () => setExpandido(false))(), true);
  const fechar = () => {
    setLigando(false);
    leitura.parar();
    voz.cancelar();
    if (toque || cheia) return onFechar();
    setAberta(false);
    setTimeout(onFechar, reduzMovimento() ? 0 : 300);
  };

  const u = uso.data;
  const semProvedor = u && !u.provedor_ligado ? "O Assistente não está ativado neste servidor. O administrador do Nitrous ativa a IA na configuração do servidor." : "";
  const desligada = u && !u.ligada ? "A IA está desativada nas configurações da empresa." : "";
  // controle do console do sistema (parada ou teto): o texto vem do servidor, e aumentar o teto da empresa não resolveria
  const doSistema = u?.aviso_sistema ?? "";
  const semTeto = u && u.ligada && u.resta_microusd <= 0 ? "O teto de IA de hoje foi atingido. O Assistente volta a ficar disponível à meia-noite" + (can("config.ia") ? "; você pode aumentar o teto em Configurações › Assistente." : "; um administrador pode aumentar o teto.") : "";
  const bloqueioIA = !can("ia.usar") ? "O seu grupo de acesso não usa o Assistente. Solicite a liberação ao administrador." : semProvedor || desligada || doSistema || semTeto;
  // os comandos simples (sem IA) seguem funcionando quando só a IA está indisponível
  const bloqueio = podeConversa && can("ia.usar") ? "" : bloqueioIA;
  const avisoIA = podeConversa && bloqueioIA ? bloqueioIA : "";
  const ultimoComCartoes = itens.reduce((a, m, i) => (m.tipo === "ia" && m.cartoes?.length ? i : a), -1);
  const nItens = vivo?.itens.length ?? 0;
  const gravando = voz.estado !== "parado";
  const marcaMic = useRef(0);

  const microfone = podeConversa && (
    <button
      type="button"
      className={`cv-mic ${gravando ? "grava" : ""}`}
      disabled={!!bloqueio || voz.estado === "enviando" || (!voz.suportado && !servidorLigado) || !rede.online}
      aria-label={gravando ? "Encerrar gravação" : "Segurar para falar (ou toque para começar)"}
      aria-pressed={gravando}
      data-testid="ia-mic"
      title={!rede.online ? "Sem conexão: voz indisponível" : !voz.suportado ? "Este aparelho não reconhece voz e o servidor não transcreve" : "Segure para falar"}
      onPointerDown={(e) => { if (e.pointerType === "mouse" && e.button !== 0) return; if (voz.estado === "ouvindo") { voz.parar(); marcaMic.current = 0; return; } marcaMic.current = e.timeStamp; void voz.iniciar(); }} // timeStamp é a hora do toque, não a de o tratador rodar (página ocupada não vira «segurar»)
      onPointerUp={(e) => { if (marcaMic.current && e.timeStamp - marcaMic.current > 700 && voz.estado === "ouvindo") voz.parar(); marcaMic.current = 0; }}
      onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); if (voz.estado === "ouvindo") voz.parar(); else void voz.iniciar(); } }}
    >
      {voz.estado === "enviando" ? <Spinner label="Enviando o áudio" /> : gravando ? <Stop className="ic" weight="fill" /> : <Microphone className="ic" />}
    </button>
  );

  const anexo = podeVender && (
    <>
      <button type="button" className="cv-anexo" disabled={!!bloqueio || ocupado || !rede.online} aria-label="Ler pedido de uma foto, PDF, planilha ou áudio" title="Ler pedido de um arquivo" data-testid="ia-ler-pedido" onClick={() => anexoRef.current?.click()}><Paperclip className="ic" /></button>
      <input ref={anexoRef} type="file" hidden accept="image/*,application/pdf,.pdf,.xlsx,.csv,text/csv,audio/*" data-testid="ia-ler-pedido-arquivo" onChange={(e) => { const f = e.target.files?.[0]; e.target.value = ""; if (f) void lerArquivo(f); }} />
    </>
  );

  const corpo = (
    <div className={`assist ${cheia ? "cheia" : ""} ${cheia && largo ? "duas" : ""}`} data-testid="painel-ia" data-cheia={cheia ? "1" : "0"}>
      <div className="cv-col">
        <div className="sh-head">
          {celular ? <button type="button" className="icon-btn" onClick={fechar} aria-label="Fechar o Assistente"><ArrowLeft className="ic" /></button> : <span className="wi"><Sparkle className="ic" weight="fill" /></span>}
          <h2 ref={titulo} tabIndex={-1}>Assistente</h2>
          <span className="tag in cv-conf-tag">Confirma antes de agir</span>
          {leitura.suportado && (
            <button type="button" className="icon-btn" onClick={leitura.alternar} aria-pressed={leitura.ligada} aria-label="Ler as respostas em voz alta" title="Ler em voz alta" data-testid="ia-ler-alto">
              {leitura.ligada ? <SpeakerHigh className="ic" /> : <SpeakerSlash className="ic" />}
            </button>
          )}
          {!estreito && <button type="button" className="icon-btn" onClick={() => setExpandido((v) => !v)} aria-pressed={expandido} aria-label={expandido ? "Voltar ao painel" : "Expandir para tela cheia"} title={expandido ? "Voltar ao painel" : "Tela cheia"} data-testid="ia-expandir">{expandido ? <ArrowsIn className="ic" /> : <ArrowsOut className="ic" />}</button>}
          {can("config.ia") && <button type="button" className="icon-btn" onClick={() => setConfigAberta(true)} aria-label="Configurações do Assistente" data-testid="ia-config-abrir"><GearSix className="ic" /></button>}
          {!celular && <button type="button" className="icon-btn" onClick={fechar} aria-label="Fechar o Assistente"><X className="ic" /></button>}
        </div>
        <Gasto uso={u} />
        <div className="sh-body">
          <div className="cv-topo">
            <span className="ctx" title="O Assistente recebe a tela e os nomes dos filtros atuais"><Info className="ic" /><span>Contexto: {contexto}</span></span>
            {/* CO-05 (modo ligação): conversa por voz ao vivo (design/modo-ligacao-preview.html). Fica aqui, e não no cabeçalho, que já está cheio no painel de 392 px e no celular de 360 px */}
            {!bloqueio && <button type="button" className="cv-ligar" onClick={() => setLigando(true)} aria-label="Ligar para o Assistente" aria-haspopup="dialog" data-testid="ia-ligar"><Phone className="ic" /><span>Ligar</span></button>}
          </div>
          {!rede.online && <div className="alert" role="status"><WifiSlash className="ic" /><div><b>Sem conexão.</b> A voz e a IA retornam após a reconexão. Os comandos «volta» e «tira o último» e os toques continuam disponíveis.</div></div>}
          {itens.length === 0 && (
            <div className="m ia">
              <p>Olá{me?.nome ? `, ${me.nome.split(" ")[0]}` : ""}. Posso <b>consultar</b>{podeAgir ? <> e <b>fazer</b> ações para você, exibindo antes o que será salvo.</> : <>. O seu grupo não permite que o Assistente proponha ações; ele apenas consulta.</>}</p>
              {podeVender && <p>Para montar um orçamento, diga ou digite: «cliente Maria», «duas caixas de parafuso», «à vista», «tira o último»…</p>}
              {podeAgir && <p>Nos outros módulos: «conta a pagar de 350 para Distribuidora Norte vence sexta», «baixa a conta da energia», «ajusta o estoque de arroz para 10», «transfere 3 de arroz para a loja Norte», «cotação de 20 arroz com Distribuidora Norte», «marca reunião sexta 10h». É exibido um cartão para confirmação; «desfaz» reverte o último passo.</p>}
            </div>
          )}
          {itens.map((m, i) =>
            m.tipo === "eu" ? <div key={i} className="m eu">{m.voz && <Microphone className="ic sm" aria-label="por voz" />}{m.texto}</div>
            : m.tipo === "leitura" ? (
              <div key={i} className="m ia">
                <section className="cv-c" role="group" aria-label="Pedido lido do arquivo" data-testid="cv-ler-pedido">
                  <h4>Pedido lido {m.dados.tipo === "foto" ? "da foto" : m.dados.tipo === "pdf" ? "do PDF" : m.dados.tipo === "planilha" ? "da planilha" : "do áudio"}</h4>
                  <Suspense fallback={<Spinner label="Carregando" />}>
                    <LerPedido dados={m.dados} fechada={m.fechada} ocupado={ocupado} aoAplicar={(linhas) => void aplicarLeitura(i, linhas)} aoDescartar={() => setItens((l) => l.map((x, j) => (j === i && x.tipo === "leitura" ? { ...x, fechada: "descartada" } : x)))} />
                  </Suspense>
                </section>
              </div>
            )
            : m.tipo === "erro" ? (
              <div key={i} className="alert dan" role="alert"><Warning className="ic" /><div>{m.texto} {m.pergunta && <button type="button" className="lnk" onClick={() => { setItens((l) => l.filter((_, j) => j !== i)); void perguntar(m.pergunta); }}>Tentar novamente</button>}</div></div>
            ) : (
              <div key={i} className="m ia">
                {m.texto && <p>{m.texto}{m.semIA && <span className="semia" data-testid="selo-sem-ia">sem IA</span>}</p>}
                {m.fontes && m.fontes.length > 0 && <Suspense fallback={null}><Fontes fontes={m.fontes} aoAbrir={() => { if (toque || cheia) onFechar(); }} /></Suspense>}
                {m.memorias && m.memorias.length > 0 && <Suspense fallback={null}><Lembrar textos={m.memorias} /></Suspense>}
                {m.mensagemId && <Suspense fallback={null}><Joinha mensagemId={m.mensagemId} /></Suspense>}
                {m.sugestoes && m.sugestoes.length > 0 && i === itens.length - 1 && !ocupado && !enviar.isPending && (
                  <div className="cv-sugestoes" role="group" aria-label="Perguntas sugeridas" data-testid="ia-sugestoes">
                    {m.sugestoes.map((q) => <button key={q} type="button" className="cv-sugestao" data-testid="ia-sugestao" onClick={() => void perguntar(q, false, true)}>{q}</button>)}
                  </div>
                )}
                {m.tentarIA && <button type="button" className="btn sm" disabled={ocupado} onClick={() => void tentarComIA(i, m.tentarIA!)} data-testid="tentar-ia">Tentar com a IA</button>}
                {m.acoes.map((a) => <Cartao key={a.id} inicial={a} aoMudar={refrescar} />)}
                {m.cartoes && m.cartoes.length > 0 && (
                  <Suspense fallback={<Spinner label="Carregando" />}>
                    <Cartoes cartoes={m.cartoes} aoToque={(t) => void tocar(t)} aoFalar={(t) => void perguntar(t)} aoCodigo={(c) => void liberar(c)} ocupado={ocupado} ativo={i === ultimoComCartoes} vivoAberto={vivo?.aberto !== false} />
                  </Suspense>
                )}
              </div>
            ))}
          <div aria-live="polite">
            {(enviar.isPending || ocupado) && (parcial && !parcial.texto && pensa(u) ? (
              <div className="m ia">
                <Suspense fallback={null}><Pensando desde={desde.current} rotulo={parcial.status} aoParar={() => parar.current?.abort()} /></Suspense>
              </div>
            ) : (
              <div className="m ia" data-testid={parcial?.texto ? "ia-parcial" : undefined}>
                {parcial?.texto ? <p>{parcial.texto}</p> : null}
                {parcial?.status && <p className="cv-status" data-testid="ia-status-ferramenta">{parcial.status}</p>}
                {!parcial?.texto && !parcial?.status && <span className="pensando" role="status" aria-label="Pensando"><i /><i /><i /></span>}
                {parcial && <button type="button" className="btn sm" onClick={() => parar.current?.abort()} data-testid="ia-parar" aria-label="Parar a resposta"><Stop className="ic" weight="fill" />Parar</button>}
              </div>
            ))}
          </div>
          {itens.length === 0 && !bloqueio && <div className="sug">{(podeVender ? ["cliente ", "duas caixas de ", "repete o último pedido"] : []).concat(podeAgir ? ["conta a pagar de ", "ajusta o estoque de ", "marca reunião "] : []).concat(SUGESTOES.filter((s) => podeAgir || /^Quais/.test(s))).map((s) => <button key={s} type="button" onClick={() => { setTexto(s); campo.current?.focus(); }}>{s}</button>)}</div>}
          {bloqueio && <div className="alert"><Lock className="ic" /><div>{bloqueio}</div></div>}
          {can("ia.usar") && estadoDaLista(uso, false) === "erro" && <ErroCarregar q={uso} compacto titulo="Não foi possível conferir o Assistente." />}
          {avisoIA && <div className="alert" role="status"><Lock className="ic" /><div>{avisoIA} Os comandos simples continuam disponíveis.</div></div>}
          <div ref={fim} />
        </div>
        {podeVender && vivo && vivo.aberto && !(cheia && largo) && (
          <div className="cv-bar">
            <button type="button" className="cv-barra" aria-expanded={vivoAberto} onClick={() => setVivoAberto((v) => !v)} data-testid="vivo-barra">
              <ShoppingCart className="ic" />Pedido em andamento<span className="num">{nItens} {nItens === 1 ? "item" : "itens"} · {vivo.total}</span>
            </button>
            {vivoAberto && <VivoBloco v={vivo} aoToque={(t) => void tocar(t)} aoFalar={(t) => void perguntar(t)} ocupado={ocupado} />}
          </div>
        )}
        {(voz.erro || voz.estado !== "parado" || voz.transcricao) && (
          <div className="cv-tr" role="status" data-testid="ia-transcricao">
            <Microphone className="ic sm" />
            {voz.estado === "ouvindo" ? <span>Ouvindo… {voz.parcial && <i>{voz.parcial}</i>} <button type="button" className="lnk" onClick={voz.cancelar}>Cancelar</button></span>
            : voz.estado === "enviando" ? <span>Enviando o áudio para o servidor…</span>
            : voz.erro ? <span>{voz.erro} <button type="button" className="lnk" onClick={() => voz.setErro("")}>Ok</button></span>
            : <span>Transcrição da voz{voz.transcricao?.servidor ? " (pelo servidor)" : ""}: confira, edite se precisar e toque em «Enviar». <button type="button" className="lnk" onClick={() => { voz.setTranscricao(null); setTexto(""); }}>Descartar</button></span>}
          </div>
        )}
        <form className="comp" onSubmit={(e) => { e.preventDefault(); const eraVoz = !!voz.transcricao; voz.setTranscricao(null); void perguntar(texto, eraVoz); }}>
          {anexo}
          {microfone}
          <textarea ref={campo} rows={1} value={texto} disabled={!!bloqueio} placeholder={bloqueio ? "Indisponível agora…" : celular ? "Pedido ou pergunta" : "Faça um pedido ou uma pergunta…"} aria-label="Mensagem para o Assistente" onChange={(e) => setTexto(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); const eraVoz = !!voz.transcricao; voz.setTranscricao(null); void perguntar(texto, eraVoz); } }} />
          <button type="submit" className="btn primary" aria-label="Enviar" disabled={!texto.trim() || enviar.isPending || ocupado || !!bloqueio}><PaperPlaneRight className="ic" /></button>
        </form>
      </div>
      {cheia && largo && podeVender && vivo && (
        <aside className="cv-lado" aria-label="Pedido em andamento">
          <VivoBloco v={vivo} aoToque={(t) => void tocar(t)} aoFalar={(t) => void perguntar(t)} ocupado={ocupado} />
        </aside>
      )}
    </div>
  );
  const config = (
    <>
      {configAberta && <Suspense fallback={null}><ConfigAssistente open onClose={() => setConfigAberta(false)} /></Suspense>}
      {ligando && (
        <Suspense fallback={null}>
          <ModoLigacao transporte={transporte} servidorLigado={servidorLigado} online={rede.online} gasto={u ? { gasto: u.gasto_microusd, teto: u.teto_microusd } : undefined}
            processar={processarLigacao} tocar={tocarLigacao} liberar={liberarLigacao} aoFechar={() => setLigando(false)} />
        </Suspense>
      )}
    </>
  );
  if (cheia) return <><div ref={refCheia} className="assist-cheia" role="dialog" aria-modal="true" aria-label="Assistente" data-testid="assistente-cheia">{corpo}</div>{config}</>;
  if (toque) return <><Sheet open onClose={fechar} title="Assistente" bare>{corpo}</Sheet>{config}</>;
  return <><Drawer open={aberta} onClose={fechar} label="Assistente">{corpo}</Drawer>{config}</>;
}
