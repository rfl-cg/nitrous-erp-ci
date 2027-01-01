import { ehStatus, msgErro } from "../lib/erro";
import { acaoConflitoDeEdicao } from "../lib/versao-edicao";
import "./aprovacoes-mcp.css";
import { ApiError } from "@nitrous/api-client";
import { ArrowLeft, Check, Robot, ShieldWarning, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearch } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { api, useCan } from "../lib/session";
import { AVISO_ACIMA_DO_MAXIMO, DecidirAprovacao, Mudancas } from "../ui/AprovacaoCaixa";
import { AprovacaoLote } from "../ui/AprovacaoLote";
import { CarregarMais, ContagemLista, TabelaResponsiva } from "../ui/ListaCartoes";
import { AvisoAtualizar, detalheNaoEncontrado, ErroCarregar, erroDoDetalhe, estadoDaLista } from "../ui/ErroCarregar";
import { POR_PAGINA, POR_PAGINA_DESKTOP, useListaPaginada } from "../lib/useListaPaginada";
import { useModoUI } from "../shell/modo-ui";
import { destino } from "../lib/destino";
import { useDebouncedValor } from "../lib/debounce";
import { VALOR_OCULTO } from "../ui/Protegido";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, useToast, ThAcoes } from "../ui/ui";
import { linhaClicavel } from "../ui/linhaClicavel";
import { LinkLinha } from "../ui/LinkLinha";
import { Head } from "./Configuracoes";
import { haTempo as haTempoDe } from "../lib/datas";
import { brl, digits, diaHoraBR as dataHora } from "../lib/format";
import { porcentoDecimal } from "../lib/numeros";
import { ComMicrofone } from "../ui/Microfone";
import { useNoCelular } from "./secoesNoCelular";
import { TituloDaSecao } from "./configCabeca";

// P-01b: pedidos de escrita dos agentes de IA (MCP) que esperam uma pessoa. Fila, revisão com antes e depois, histórico e regras.

type Estado = "pendente" | "executando" | "aprovada" | "falhou" | "rejeitada" | "expirada";
type Risco = "baixo" | "medio" | "alto";
type Pedido = {
  id: string;
  numero: number;
  ferramenta: string;
  classe: string;
  classe_nome: string;
  risco: Risco;
  titulo: string;
  resumo: string;
  estado: Estado;
  valor_oculto?: boolean;
  parte_oculta?: boolean;
  agente: string;
  em_nome_de: string;
  loja_nome: string;
  justificativa: string;
  solicitada_em: string;
  expira_em: string;
  decisor: string;
  decisao_motivo: string;
  decidida_em?: string | null;
  executada_em?: string | null;
  erro_execucao: string;
  desfecho?: string;
  aprovacao_id?: string;
  aprovacao_caminho?: string;
  pode_decidir: boolean;
  liberacao?: { pode_liberar: boolean; pedir_a: string[] | null; mudou: boolean; pede_codigo: boolean; total: string; desconto: string };
  argumentos?: unknown;
  detalhes?: { campo: string; antes: string; depois: string }[];
};
type Pagina = { items: Pedido[]; total: number; pendentes: number };
type Regra = { classe: string; nome: string; descricao: string; modo: "liberar" | "pedir" | "bloquear"; padrao: string; fixa: boolean; ferramentas: string[] };
type Config = { atualizado_em: string; expira_horas: number; dono_aprova: boolean; liberar_limite: boolean; regras: Regra[] };

const haTempo = (iso?: string | null) => haTempoDe(iso, { vazio: "—" });
const faltam = (iso: string) => {
  const min = Math.round((new Date(iso).getTime() - Date.now()) / 60000);
  if (min <= 0) return "expirado";
  return min < 60 ? `${min} min` : `${Math.round(min / 60)} h`;
};

const RISCO: Record<Risco, { texto: string; classe: string }> = { baixo: { texto: "Baixo", classe: "s-ok" }, medio: { texto: "Médio", classe: "s-wait" }, alto: { texto: "Alto", classe: "s-cancel" } };
const DECISAO: Record<Estado, { texto: string; classe: string }> = {
  pendente: { texto: "Pendente", classe: "s-wait" },
  executando: { texto: "Executando", classe: "s-info" },
  aprovada: { texto: "Aprovado", classe: "s-ok" },
  falhou: { texto: "Aprovado, não executado", classe: "s-cancel" },
  rejeitada: { texto: "Rejeitado", classe: "s-cancel" },
  expirada: { texto: "Expirou", classe: "s-draft" },
};
const MODOS = [
  { value: "liberar", label: "Liberar" },
  { value: "pedir", label: "Solicitar aprovação" },
  { value: "bloquear", label: "Bloquear" },
];

const RiscoTag = ({ r }: { r: Risco }) => <span className={`status ${RISCO[r].classe}`}>{RISCO[r].texto}</span>;
// `desfecho` vem do servidor na execução interrompida, em que «não executou» seria afirmar o que não se sabe
const PARTE_OCULTA = "Parte do pedido não é mostrada para o seu perfil.";
const textoDaDecisao = (p: { estado: Estado; desfecho?: string }) => p.desfecho || DECISAO[p.estado].texto;
const DecisaoTag = ({ p }: { p: { estado: Estado; desfecho?: string } }) => <span className={`status ${DECISAO[p.estado].classe}`}>{textoDaDecisao(p)}</span>;

type Aba = "pendentes" | "historico" | "regras";

// O que está sendo pedido, na fila única: «Venda nº 12 · R$ 1.000,00». Com o valor oculto, o aviso vai numa linha própria: no
// título ele alarga a coluna do cartão do celular e espreme a outra.
function pedidoAlcada(p: { tipo: string; alvo_numero?: number | null; valor: string; valor_oculto?: boolean }) {
  if (p.tipo === "exportacao") return `Exportação · ${Math.trunc(Number(p.valor))} linhas`;
  const nome = p.tipo === "venda" ? "Venda" : p.tipo === "compra" ? "Compra" : "Pagamento";
  return `${nome}${p.alvo_numero ? ` nº ${p.alvo_numero}` : ""}${p.valor_oculto ? "" : ` · ${brl(p.valor)}`}`;
}

// ---------- fila, histórico e regras ----------

export function AprovacoesMcp() {
  const can = useCan();
  const nav = useNavigate();
  const { aba: abaUrl } = useSearch({ strict: false }) as { aba?: Aba };
  const aba: Aba = abaUrl === "historico" || abaUrl === "regras" ? abaUrl : "pendentes";
  const [busca, setBusca] = useState("");
  const [risco, setRisco] = useState("");
  const podeVerFila = can("mcp.aprovacoes.ver|mcp.aprovar");
  const habilitada = podeVerFila || can("config.mcp");
  const buscaApi = useDebouncedValor(busca.trim(), 300);
  const filtros = { q: buscaApi || undefined, risco: (risco || undefined) as Risco | undefined };
  // a etiqueta da aba Pendentes não segue a busca nem o risco: uma chamada pequena e sem filtro
  // erro-silencioso: só o número da aba «Pendentes»; sem ele a aba fica sem número e a fila de pendentes tem o erro próprio
  const contagem = useQuery({
    queryKey: ["mcp-aprovacoes", "pendentes-contagem"],
    queryFn: () => api.call(api.client.GET("/aprovacoes-mcp", { params: { query: { estado: "pendente", per_page: 1 } } })) as Promise<Pagina>,
    refetchInterval: 15_000,
    enabled: habilitada,
  });
  const fila = useListaPaginada(
    ["mcp-aprovacoes", aba === "historico" ? "historico" : "pendente", filtros],
    (page, per_page) => api.call(api.client.GET("/aprovacoes-mcp", { params: { query: { estado: aba === "historico" ? "historico" : "pendente", ...filtros, page, per_page } } })) as Promise<Pagina & { page: number }>,
    // a fila de pendentes chega sozinha (agentes pedindo): recarrega como a contagem; o histórico não
    { enabled: habilitada && aba !== "regras", refetchInterval: aba === "pendentes" ? 15_000 : undefined },
  );
  // keepPreviousData segura as linhas da consulta anterior enquanto a nova carrega: bom ao mudar a busca,
  // errado ao trocar de aba (os pendentes apareceriam na tabela do histórico). Na troca de aba, mostra o carregando.
  const abaDosDados = useRef(aba);
  useEffect(() => {
    if (fila.data && !fila.isPlaceholderData) abaDosDados.current = aba;
  });
  const trocandoAba = fila.isPlaceholderData && abaDosDados.current !== aba;
  const lista = trocandoAba ? [] : (fila.data?.items ?? []);
  // PERM-13b: caixa única. Os pedidos de alçada entram na mesma fila, com a permissão de sempre (GET /aprovacoes); o filtro de risco é só dos agentes.
  const podeAlcada = can("alcada.ver|alcada.aprovar|alcada.solicitar");
  // tamanho fixo: esta lista pagina também no computador, porque a busca só olha o que já veio
  const porPagina = useModoUI() === "desktop" ? POR_PAGINA_DESKTOP : POR_PAGINA;
  const alcada = useListaPaginada(
    ["mcp-aprovacoes", "alcada"],
    (page, per_page) => api.call(api.client.GET("/aprovacoes", { params: { query: { estado: "pendente", page, per_page } } })),
    { enabled: podeAlcada, refetchInterval: 15_000, porPagina, manterAnterior: true },
  );
  const termo = buscaApi.toLocaleLowerCase("pt-BR");
  const doAlcada = aba === "pendentes" && !risco ? (alcada.data?.items ?? []).filter((p) => !termo || `${p.solicitante} ${pedidoAlcada(p)} ${p.alvo_descricao} ${p.loja_nome}`.toLocaleLowerCase("pt-BR").includes(termo)) : [];
  const fonte = habilitada ? fila : alcada;
  const daFonte = estadoDaLista(fonte, lista.length === 0 && doAlcada.length === 0);
  // se só a fila dos agentes falhar, os pedidos de compra, pagamento e venda já carregados continuam na tela
  const estado = trocandoAba ? "carregando" : daFonte === "erro" && doAlcada.length > 0 ? "ok" : daFonte;
  // as duas listas contam e carregam juntas na fila de pendentes (a de alçada vem primeiro); a busca filtra a de alçada no que já veio
  const comAlcada = podeAlcada && aba === "pendentes" && !risco;
  const contadas = {
    carregados: fila.carregados + (comAlcada ? doAlcada.length : 0),
    data: { total: (fila.data?.total ?? 0) + (comAlcada ? (termo ? doAlcada.length : (alcada.data?.total ?? 0)) : 0) },
  };
  // a busca não achou nos pedidos já carregados, mas há mais esperando: não dizer que não há nenhum
  const maisPorBuscar = estado === "vazio" && comAlcada && !!termo && alcada.hasNextPage;
  const verRegras = can("config.mcp|mcp.aprovacoes.ver|mcp.aprovar");
  const [lote, setLote] = useState(false);
  // Q11: só o que o servidor marcou (vazio enquanto a empresa não definir o valor por item)
  const paraLote = doAlcada.filter((p) => p.em_lote).map((p) => ({ id: p.id, valor: p.valor, titulo: pedidoAlcada(p), detalhe: [p.solicitante, p.alvo_descricao, p.loja_nome].filter(Boolean).join(" · ") }));

  return (
    <div className="am-pg" data-testid="aprovacoes-mcp">
      <Head titulo={podeAlcada ? "Aprovações" : "Aprovações de agentes"} />
      <p className="muted am-intro">
        Quando um agente de IA (Claude, o assistente, uma chave de API) solicita criar ou alterar algo, o pedido não é executado imediatamente: uma pessoa analisa as alterações e aprova ou rejeita. Aprovar executa pelo mesmo serviço da tela, com as suas permissões.
      </p>
      <Tabs
        className="am-abas"
        value={aba}
        onChange={(v) => nav({ to: "/configuracoes/aprovacoes-mcp", search: (v === "pendentes" ? {} : { aba: v }) as never })}
        items={[
          { value: "pendentes", label: "Pendentes", count: contagem.data || alcada.data ? (contagem.data?.pendentes ?? 0) + (alcada.data?.total ?? 0) : undefined },
          { value: "historico", label: "Histórico" },
          ...(verRegras ? [{ value: "regras" as const, label: "Regras" }] : []),
        ]}
      />
      {aba === "regras" ? (
        <Regras />
      ) : (
        <>
          <div className="am-filtros">
            <ComMicrofone linha aoTexto={setBusca}>
              <Input className="mini" value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar agente ou pedido" aria-label="Buscar agente ou pedido" />
            </ComMicrofone>
            <Select className="mini" value={risco} onChange={(e) => setRisco(e.target.value)} placeholder="Risco: todos" options={[{ value: "baixo", label: "Baixo" }, { value: "medio", label: "Médio" }, { value: "alto", label: "Alto" }]} aria-label="Risco" />
          </div>
          {!trocandoAba && <ContagemLista lista={contadas} />}
          <AvisoAtualizar q={fonte} />
          {estado === "ok" && paraLote.length > 0 && (
            <div className="am-lote-barra">
              <button className="btn" onClick={() => setLote(true)} data-testid="am-lote">
                Aprovar em lote ({paraLote.length})
              </button>
            </div>
          )}
          <AprovacaoLote itens={paraLote} aberto={lote} aoFechar={() => setLote(false)} />
          {estado === "carregando" && <Spinner />}
          {!trocandoAba && daFonte === "erro" && <ErroCarregar q={fonte} oque="os pedidos" />}
          {aba === "pendentes" && alcada.isError && habilitada && <ErroCarregar q={alcada} oque="os pedidos de compra, pagamento e venda" />}
          {maisPorBuscar && <Empty icon={<Robot size={28} />} title="Nenhum resultado nos pedidos carregados" text="Há mais pedidos aguardando: carregue mais para incluí-los na busca." />}
          {estado === "vazio" && !maisPorBuscar && (
            <Empty
              icon={<Robot size={28} />}
              title={aba === "historico" ? "Histórico vazio" : "Nenhum pedido aguardando"}
              text={aba === "historico" ? "Os pedidos aprovados, rejeitados ou expirados aparecem aqui." : "Quando um agente de IA tentar criar ou alterar algo que exige aprovação, o pedido aparece aqui e no sino."}
            />
          )}
          {estado === "ok" && aba === "pendentes" && (
            <TabelaResponsiva rotulo="Pendentes"
              paginada
              className="table-wrap reveal am-fila"
              colunas={[
                { id: "0", label: doAlcada.length > 0 ? "Solicitante" : "Agente", prioridade: 2 },
                { id: "1", label: "Pedido", prioridade: 1, principal: true },
                { id: "2", label: "Resumo", prioridade: 2 },
                { id: "3", label: "Risco", prioridade: 1 },
                { id: "4", label: "Data", prioridade: 2 },
                { id: "5", label: "Expira", prioridade: 2 },
                { id: "6", label: "", prioridade: 1, papel: "acoes" },
              ]}
            >
              <table>
                <thead>
                  <tr>
                    <th>{doAlcada.length > 0 ? "Solicitante" : "Agente"}</th>
                    <th>Pedido</th>
                    <th>Resumo</th>
                    <th>Risco</th>
                    <th>Data</th>
                    <th>Expira</th>
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  {doAlcada.map((p) => {
                    // sem tela própria (rota = esta fila), a decisão é aqui na linha
                    const aqui = p.rota === "/configuracoes/aprovacoes-mcp";
                    return (
                      <tr key={p.id} {...(aqui ? {} : linhaClicavel(() => nav(destino(p.rota)), { href: p.rota }))} className="am-item" data-testid="am-linha-alcada">
                        <td>{p.solicitante}</td>
                        <td>
                          <b>{aqui ? pedidoAlcada(p) : <LinkLinha href={p.rota}>{pedidoAlcada(p)}</LinkLinha>}</b>
                          {p.valor_oculto && <small className="muted am-oculto">{VALOR_OCULTO}</small>}
                        </td>
                        <td className="am-resumo">
                          {[p.teto && `Libera: ${p.teto}`, p.mudancas ? `${p.mudancas.quem} · Alteração` : p.alvo_descricao, p.loja_nome].filter(Boolean).join(" · ") || "—"}
                          {p.mudancas && <Mudancas m={p.mudancas} />}
                          {p.acima_do_maximo && <small className="muted"> {AVISO_ACIMA_DO_MAXIMO}</small>}
                          {p.teto_resumo && <small className="muted" data-testid="am-teto-resumo"> {p.teto_resumo}</small>}
                        </td>
                        <td>—</td>
                        <td>{haTempo(p.solicitada_em)}</td>
                        <td>{p.expira_em ? faltam(p.expira_em) : "—"}</td>
                        <td className="r" onClick={(e) => e.stopPropagation()}>
                          {!aqui ? (
                            <Link className="btn sm primary" {...destino(p.rota)} data-testid="am-abrir-alcada">
                              Abrir
                            </Link>
                          ) : p.pode_decidir ? (
                            <DecidirAprovacao id={p.id} />
                          ) : (
                            "—"
                          )}
                        </td>
                      </tr>
                    );
                  })}
                  {lista.map((p) => (
                    <tr key={p.id} {...linhaClicavel(() => nav({ to: "/configuracoes/aprovacoes-mcp/$id", params: { id: p.id } }), { href: `/configuracoes/aprovacoes-mcp/${p.id}` })} className="am-item" data-testid="am-linha" data-risco={p.risco}>
                      <td>{p.agente}</td>
                      <td>
                        <b><LinkLinha href={`/configuracoes/aprovacoes-mcp/${p.id}`}>{p.titulo}</LinkLinha></b>
                      </td>
                      <td className="am-resumo">{p.resumo || "—"}{p.valor_oculto && <small className="muted"> · {VALOR_OCULTO}</small>}</td>
                      <td>
                        <RiscoTag r={p.risco} />
                      </td>
                      <td>{haTempo(p.solicitada_em)}</td>
                      <td>{faltam(p.expira_em)}</td>
                      <td className="r" onClick={(e) => e.stopPropagation()}>
                        <Link className="btn sm primary" to="/configuracoes/aprovacoes-mcp/$id" params={{ id: p.id }} data-testid="am-revisar">
                          Revisar
                        </Link>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </TabelaResponsiva>
          )}
          {estado === "ok" && aba === "historico" && (
            <TabelaResponsiva rotulo="Histórico"
              paginada
              className="table-wrap reveal am-fila"
              colunas={[
                { id: "0", label: "Pedido", prioridade: 1, principal: true },
                { id: "1", label: "Agente", prioridade: 2 },
                { id: "2", label: "Decisão", prioridade: 1 },
                { id: "3", label: "Por", prioridade: 2 },
                { id: "4", label: "Data", prioridade: 2 },
              ]}
            >
              <table>
                <thead>
                  <tr>
                    <th>Pedido</th>
                    <th>Agente</th>
                    <th>Decisão</th>
                    <th>Por</th>
                    <th>Data</th>
                  </tr>
                </thead>
                <tbody>
                  {lista.map((p) => (
                    <tr key={p.id} {...linhaClicavel(() => nav({ to: "/configuracoes/aprovacoes-mcp/$id", params: { id: p.id } }), { href: `/configuracoes/aprovacoes-mcp/${p.id}` })} className="am-item-h" data-testid="am-linha-historico" data-estado={p.estado}>
                      <td>
                        <b><LinkLinha href={`/configuracoes/aprovacoes-mcp/${p.id}`}>{p.titulo}</LinkLinha></b>
                      </td>
                      <td>{p.agente}</td>
                      <td>
                        <DecisaoTag p={p} />
                      </td>
                      <td>{p.decisor || "—"}</td>
                      <td>{dataHora(p.decidida_em ?? p.solicitada_em)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </TabelaResponsiva>
          )}
          {/* ContagemLista já diz «200 de N» no título; o aviso do CarregarMais repetiria */}
          {(estado === "ok" || maisPorBuscar) && <CarregarMais lista={comAlcada && alcada.hasNextPage ? alcada : fila} avisarCorte={false} />}
        </>
      )}
    </div>
  );
}

// ---------- regras ----------

function Regras() {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const podeEditar = can("config.mcp");
  const [modos, setModos] = useState<Record<string, string>>({});
  const [horas, setHoras] = useState<string | null>(null);
  const [dono, setDono] = useState<boolean | null>(null);
  const [liberar, setLiberar] = useState<boolean | null>(null);
  const { data, isPending, error } = useQuery({ refetchOnWindowFocus: Object.keys(modos).length === 0 && horas === null && dono === null && liberar === null, queryKey: ["mcp-config"], queryFn: () => api.call(api.client.GET("/config/mcp")) as Promise<Config> });
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);

  async function salvar() {
    if (!data) return;
    setErro("");
    setSalvando(true);
    try {
      await api.call(
        api.client.PUT("/config/mcp", {
          body: {
            versao: data.atualizado_em,
            expira_horas: Number(horas ?? data.expira_horas),
            dono_aprova: dono ?? data.dono_aprova,
            liberar_limite: liberar ?? data.liberar_limite,
            regras: Object.entries(modos).map(([classe, modo]) => ({ classe, modo: modo as "liberar" })),
          },
        }),
      );
      setModos({});
      setHoras(null);
      setDono(null);
      setLiberar(null);
      await qc.invalidateQueries({ queryKey: ["mcp-config"] });
      toast("Regras salvas.");
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      setErro(msgErro(e, "Não foi possível salvar as regras."));
    } finally {
      setSalvando(false);
    }
  }

  const sujo = Object.keys(modos).length > 0 || horas !== null || dono !== null || liberar !== null;
  return (
    <section className="am-regras" data-testid="am-regras">
      {isPending && <Spinner />}
      {error && <div className="am-erro" role="alert">Não foi possível carregar as regras.</div>}
      {data && (
        <>
          <p className="muted am-nota">O que um agente de IA pode fazer sem aprovação, o que aguarda uma pessoa e o que é proibido. Aplica-se a chaves de API e acessos OAuth (MCP). Por padrão, toda gravação exige aprovação, e emitir ou cancelar nota fica bloqueado.</p>
          <ul className="am-regra-lista">
            {data.regras.map((r) => (
              <li key={r.classe} className="am-regra" data-testid={`am-regra-${r.classe}`}>
                <div className="am-regra-txt">
                  <b>{r.nome}</b>
                  <small>{r.descricao}</small>
                  {r.ferramentas.length > 0 && <small className="mono am-ferr">{r.ferramentas.join(", ")}</small>}
                </div>
                <Select
                  className="mini"
                  value={modos[r.classe] ?? r.modo}
                  disabled={r.fixa || !podeEditar}
                  onChange={(e) => setModos({ ...modos, [r.classe]: e.target.value })}
                  options={MODOS}
                  aria-label={`Regra: ${r.nome}`}
                />
              </li>
            ))}
          </ul>
          <div className="am-config">
            <Field label="O pedido expira em (horas)" hint="De 1 a 168. Passado o prazo, o agente precisa solicitar novamente." className="am-horas">
              <Input inputMode="numeric" value={horas ?? String(data.expira_horas)} disabled={!podeEditar} onChange={(e) => setHoras(digits(e.target.value))} aria-label="Horas até expirar" />
            </Field>
            <div className="am-dono">
              <div>
                <b>Quem conectou o agente pode aprovar o pedido dele</b>
                <small>Desativado: somente outra pessoa com a permissão de aprovar decide o que o agente solicitou.</small>
              </div>
              <Switch checked={dono ?? data.dono_aprova} onChange={(v) => podeEditar && setDono(v)} label="Quem conectou o agente pode aprovar" />
            </div>
            <div className="am-dono">
              <div>
                <b>Liberar o limite do vendedor ao aprovar</b>
                <small>Ativado: quando a execução for barrada por um limite do solicitante, quem tem o código de gerente ou a alçada de aprovar libera e executa com um clique. O solicitante nunca libera o próprio pedido. Desativado por padrão.</small>
              </div>
              <Switch checked={liberar ?? data.liberar_limite} onChange={(v) => podeEditar && setLiberar(v)} label="Liberar o limite ao aprovar" />
            </div>
          </div>
          {erro && <div className="am-erro" role="alert">{erro}</div>}
          {podeEditar && (
            <div className="am-salvar">
              <button className="btn primary" onClick={salvar} disabled={!sujo || salvando} data-testid="am-salvar-regras">
                Salvar regras
              </button>
            </div>
          )}
        </>
      )}
    </section>
  );
}

// ---------- revisão ----------

/** Q14: o pedido parou num limite do vendedor. Quem pode, libera e executa num clique; quem não pode vê a quem pedir. */
function LiberarLimite({ pedido, aoExecutar }: { pedido: Pedido; aoExecutar: (r: Pedido) => Promise<void> }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [codigo, setCodigo] = useState("");
  const [erro, setErro] = useState("");
  const [trabalhando, setTrabalhando] = useState(false);
  const lib = pedido.liberacao;
  if (!lib) return null;
  const pedeCodigo = lib.pede_codigo || !!codigo || /autenticador/i.test(erro);
  const documento = lib.total && (
    <p className="am-modal-p" data-testid="am-documento">
      Documento bloqueado: <b>{brl(lib.total)}</b>
      {Number(lib.desconto) > 0 && <>, com desconto médio de <b>{porcentoDecimal(Number(lib.desconto))}</b></>}.
    </p>
  );
  async function liberar() {
    setTrabalhando(true);
    setErro("");
    try {
      const r = (await api.call(api.client.POST("/aprovacoes-mcp/{id}/aprovar", { params: { path: { id: pedido.id } }, body: { liberar_limite: true, codigo: codigo || undefined } }))) as Pedido;
      await aoExecutar(r);
      if (r.estado === "falhou") setErro(r.erro_execucao);
      else toast("Limite liberado e pedido executado.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível liberar o limite."));
      // o documento pode ter mudado: o cartão volta a ler o que dá para fazer
      await qc.invalidateQueries({ queryKey: ["mcp-aprovacao", pedido.id] });
    } finally {
      setTrabalhando(false);
    }
  }
  if (lib.mudou)
    return (
      <div className="am-liberar">
        {documento}
        <p className="am-modal-p" data-testid="am-mudou">O documento foi alterado após a recusa: não é possível liberar. O agente precisa solicitar novamente.</p>
      </div>
    );
  if (!lib.pode_liberar)
    return (
      <div className="am-liberar">
        {documento}
        <p className="am-modal-p" data-testid="am-pedir-a">
          Para liberar o limite e executar,{" "}
          {lib.pedir_a?.length ? <>solicite a <b>{lib.pedir_a.join(", ")}</b>.</> : "um administrador precisa conceder a quem aprova a permissão da ação e o código de gerente ou a alçada."}
        </p>
      </div>
    );
  return (
    <div className="am-liberar">
      {documento}
      <p className="am-modal-p">
        Você pode liberar o limite e executar o pedido agora. As duas decisões ficam registradas em seu nome, e o código de gerente libera tudo o que
        estiver ao alcance dele neste documento.
      </p>
      {pedeCodigo && (
        <Field label="Código do aplicativo autenticador">
          <Input inputMode="numeric" maxLength={6} autoComplete="one-time-code" value={codigo} onChange={(e) => setCodigo(digits(e.target.value))} data-testid="am-liberar-codigo" />
        </Field>
      )}
      {erro && <div className="am-erro" role="alert">{erro}</div>}
      <button className="btn primary" onClick={liberar} disabled={trabalhando} data-testid="am-liberar">
        Liberar o limite e executar
      </button>
    </div>
  );
}

/** PERM-30b: a execução parou na falta de aprovação de um limite e já há um pedido aberto no documento. */
function LinkDaAprovacao({ caminho }: { caminho?: string }) {
  if (!caminho) return null;
  return (
    <div>
      <Link className="am-aprovacao" {...destino(caminho)} data-testid="am-aprovacao-link">
        Abrir o documento com o pedido de aprovação
      </Link>
    </div>
  );
}

export function AprovacaoMcpDetalhe({ id }: { id: string }) {
  const noCelular = useNoCelular();
  const nav = useNavigate();
  const toast = useToast();
  const qc = useQueryClient();
  const pedido = useQuery({ queryKey: ["mcp-aprovacao", id], queryFn: () => api.call(api.client.GET("/aprovacoes-mcp/{id}", { params: { path: { id } } })) as Promise<Pedido> });
  const { data, isPending } = pedido;
  const [dialogo, setDialogo] = useState<"aprovar" | "rejeitar" | null>(null);
  const [motivo, setMotivo] = useState("");
  const [trabalhando, setTrabalhando] = useState(false);
  const [erro, setErro] = useState("");
  // recusa: o que a regra do sistema devolveu. «permissao» = quem aprovou não pode (403): nada foi gravado e o pedido segue pendente.
  const [recusa, setRecusa] = useState<{ tipo: "falhou" | "permissao"; texto: string; caminho?: string } | null>(null);

  async function refrescar() {
    await Promise.all([qc.invalidateQueries({ queryKey: ["mcp-aprovacao", id] }), qc.invalidateQueries({ queryKey: ["mcp-aprovacoes"] }), qc.invalidateQueries({ queryKey: ["notificacoes"] })]);
  }
  async function aprovar() {
    setTrabalhando(true);
    setErro("");
    try {
      const r = (await api.call(api.client.POST("/aprovacoes-mcp/{id}/aprovar", { params: { path: { id } } }))) as Pedido;
      setDialogo(null);
      await refrescar();
      if (r.estado === "falhou") setRecusa({ tipo: "falhou", texto: r.erro_execucao, caminho: r.aprovacao_caminho });
      else toast("Aprovado e executado.");
    } catch (e) {
      if (ehStatus(e, 403)) {
        // o service devolveu o pedido para «pendente»: outra pessoa decide
        setDialogo(null);
        await refrescar();
        setRecusa({ tipo: "permissao", texto: e.message });
      } else setErro(msgErro(e, "Não foi possível aprovar."));
    } finally {
      setTrabalhando(false);
    }
  }
  async function aoLiberar(r: Pedido) {
    await refrescar();
    if (r.estado !== "falhou") setRecusa(null);
  }
  async function rejeitar() {
    if (!motivo.trim()) return setErro("Informe o motivo: o agente tem acesso a ele.");
    setTrabalhando(true);
    setErro("");
    try {
      await api.call(api.client.POST("/aprovacoes-mcp/{id}/rejeitar", { params: { path: { id } }, body: { motivo: motivo.trim() } }));
      setDialogo(null);
      setMotivo("");
      await refrescar();
      toast("Pedido rejeitado; o agente foi avisado.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível rejeitar."));
    } finally {
      setTrabalhando(false);
    }
  }
  const fechar = () => {
    setDialogo(null);
    setErro("");
  };

  return (
    <div className="am-pg" data-testid="aprovacao-mcp">
      <TituloDaSecao
        titulo={data?.titulo ?? "Pedido do agente"}
        mesa={
          <Link className="am-voltar" to="/configuracoes/aprovacoes-mcp">
            <ArrowLeft size={14} /> Aprovações de agentes
          </Link>
        }
      />
      {isPending && <Spinner />}
      {erroDoDetalhe(pedido) && <ErroCarregar q={pedido} oque="o pedido" />}
      {detalheNaoEncontrado(pedido) && <div className="am-erro" role="alert">Pedido não encontrado.</div>}
      {data && (
        <>
          <div className="page-head reveal">
            <div>
              <div className="eyebrow">Pedido #A-{data.numero}</div>
              {!noCelular && <h1>{data.titulo}</h1>}
              <p className="muted am-quem">
                Pedido por <b>{data.agente}</b>
                {data.em_nome_de && <> em nome de <b>{data.em_nome_de}</b></>} · {haTempo(data.solicitada_em)} · {data.loja_nome}
              </p>
            </div>
            <div className="actions">
              <RiscoTag r={data.risco} /> <DecisaoTag p={data} />
            </div>
          </div>
          {data.risco === "alto" && data.estado === "pendente" && (
            <div className="am-alerta" role="note">
              <ShieldWarning size={18} weight="fill" /> <span><b>Risco alto:</b> confira com atenção antes de aprovar.</span>
            </div>
          )}
          {data.estado !== "pendente" && (
            <div className={`am-desfecho ${data.estado}`} data-testid="am-desfecho">
              <b>{textoDaDecisao(data)}</b>
              {/* na interrupção o «por» sozinho leria como quem interrompeu */}
              {data.decisor && <>{data.desfecho ? " · aprovado" : ""} por {data.decisor}</>} {data.decidida_em && <>· {dataHora(data.decidida_em)}</>}
              {data.decisao_motivo && <div>Motivo: {data.decisao_motivo}</div>}
              {data.erro_execucao && <div>Ocorrência: {data.erro_execucao}</div>}
              <LinkDaAprovacao caminho={data.aprovacao_caminho} />
              {data.estado === "expirada" && <div>Não houve decisão no prazo: o agente precisa solicitar novamente.</div>}
            </div>
          )}
          {!recusa && data.liberacao && (
            <section className="am-card" aria-label="Liberar o limite">
              <LiberarLimite pedido={data} aoExecutar={aoLiberar} />
            </section>
          )}
          <section className="am-card reveal" aria-label="Alterações">
            <h2>Alterações</h2>
            {data.valor_oculto && <p className="muted small" data-testid="valor-oculto">{VALOR_OCULTO}.</p>}
            {data.parte_oculta && <p className="small am-parte" data-testid="parte-oculta">{PARTE_OCULTA}</p>}
            {data.detalhes && data.detalhes.length > 0 ? (
              <TabelaResponsiva rotulo="Alterações" className="table-wrap am-diff" semCartoes>
                <table data-testid="am-diff">
                  <thead>
                    <tr>
                      <th>Campo</th>
                      <th>Valor atual</th>
                      <th>Novo valor</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.detalhes.map((d, i) => (
                      <tr key={i}>
                        <td data-rotulo="Campo">{d.campo}</td>
                        <td data-rotulo="Valor atual" className="am-antes">{d.antes}</td>
                        <td data-rotulo="Novo valor"><b>{d.depois}</b></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TabelaResponsiva>
            ) : !data.parte_oculta && (
              <p className="muted">Nenhuma divergência: o registro já está conforme o solicitado pelo agente.</p>
            )}
          </section>
          <section className="am-card reveal" aria-label="Justificativa do agente">
            <h2>
              Justificativa do agente <span className="status s-draft">texto do agente, não confiável</span>
            </h2>
            {data.justificativa ? <blockquote data-testid="am-justificativa">“{data.justificativa}”</blockquote> : <p className="muted">{data.parte_oculta ? "Não mostrada para o seu perfil." : "O agente não informou justificativa."}</p>}
          </section>
          <details className="am-card am-tec reveal">
            <summary>Detalhes técnicos</summary>
            <dl className="am-kv">
              <dt>Ferramenta</dt>
              <dd className="mono">{data.ferramenta}</dd>
              <dt>Escopo</dt>
              <dd className="mono">mcp:write</dd>
              <dt>Expira</dt>
              <dd>{dataHora(data.expira_em)}</dd>
            </dl>
            <pre className="am-json">{JSON.stringify(data.argumentos, null, 2)}</pre>
            <p className="muted am-regra-tela">Mesma regra da tela: passa pelo mesmo serviço e pelas mesmas permissões de quem aprova.</p>
          </details>
          {data.estado === "pendente" && (
            <div className="am-decisao" data-testid="am-decisao">
              {data.pode_decidir ? (
                <>
                  <button className="btn" onClick={() => setDialogo("rejeitar")} data-testid="am-rejeitar">
                    <X size={16} /> Rejeitar
                  </button>
                  <button className="btn primary" onClick={() => setDialogo("aprovar")} data-testid="am-aprovar">
                    <Check size={16} /> Aprovar e executar
                  </button>
                </>
              ) : (
                <p className="muted">Você pode ver este pedido, mas não decidir: falta a permissão ou ele é do agente que você conectou e a empresa pede outra pessoa.</p>
              )}
            </div>
          )}
        </>
      )}
      <Modal
        open={dialogo === "aprovar"}
        onClose={fechar}
        title="Aprovar e executar?"
        footer={
          <>
            <button className="btn ghost" onClick={fechar}>
              Voltar
            </button>
            <button className="btn primary" onClick={aprovar} disabled={trabalhando} data-testid="am-confirmar-aprovar" autoFocus>
              Aprovar e executar
            </button>
          </>
        }
      >
        <p className="am-modal-p">
          Será executado: <b>{data?.titulo}</b>. Esta ação fica registrada na auditoria como “aprovada por você, solicitada por {data?.agente}”.
        </p>
        <p className="muted am-modal-p">Depois de aprovado, o pedido não pode ser desfeito nesta tela; use o estorno normal do módulo.</p>
        {data?.parte_oculta && <p className="am-modal-p am-parte" data-testid="parte-oculta-aprovar">{PARTE_OCULTA} A aprovação ocorre sem a visualização dessa parte.</p>}
        {erro && <div className="am-erro" role="alert">{erro}</div>}
      </Modal>
      <Modal
        open={dialogo === "rejeitar"}
        onClose={fechar}
        title="Rejeitar pedido"
        footer={
          <>
            <button className="btn ghost" onClick={fechar}>
              Voltar
            </button>
            <button className="btn danger" onClick={rejeitar} disabled={trabalhando} data-testid="am-confirmar-rejeitar">
              Rejeitar
            </button>
          </>
        }
      >
        <p className="am-modal-p">O agente será avisado de que o pedido foi recusado e não executa nada.</p>
        <Field label="Motivo (visível ao agente)" req>
          <textarea className="am-motivo" rows={3} maxLength={300} value={motivo} onChange={(e) => setMotivo(e.target.value)} data-testid="am-motivo" />
        </Field>
        {erro && <div className="am-erro" role="alert">{erro}</div>}
      </Modal>
      <Modal
        open={!!recusa}
        onClose={() => setRecusa(null)}
        title="Não foi possível executar"
        footer={
          <button
            className="btn primary"
            onClick={() => {
              const permissao = recusa?.tipo === "permissao";
              setRecusa(null);
              nav({ to: "/configuracoes/aprovacoes-mcp", search: (permissao ? {} : { aba: "historico" }) as never });
            }}
            data-testid="am-entendi"
          >
            Entendi
          </button>
        }
      >
        {recusa?.tipo === "permissao" ? (
          <>
            <p className="am-modal-p" data-testid="am-recusa">
              <b>Você não tem a permissão para esta ação</b> ({recusa.texto}) O pedido continua pendente para outra pessoa aprovar.
            </p>
            <p className="muted am-modal-p">Nada foi salvo. O pedido permanece na fila de pendentes.</p>
          </>
        ) : (
          <>
            <p className="am-modal-p" data-testid="am-recusa">
              <b>Pedido aprovado, mas a ação não foi concluída:</b> {recusa?.texto}
            </p>
            <p className="muted am-modal-p">O resultado fica disponível no histórico para você e para o agente.</p>
            <LinkDaAprovacao caminho={recusa?.caminho} />
            {data && <LiberarLimite pedido={data} aoExecutar={aoLiberar} />}
          </>
        )}
      </Modal>
    </div>
  );
}
