import { msgErroSimples } from "../../lib/erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowCounterClockwise, ArrowLeft, CheckCircle, GitFork, ListChecks, MagnifyingGlass, Plus, Prohibit } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { brl, contagem, plural } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, Modal, Motivo, Select, Spinner, useConfirm, useToast } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, erroDoDetalhe, ErroOpcoes } from "../../ui/ErroCarregar";
import { RegraModal } from "./ConciliacaoRegras";
import { contasDoPlano, dataBRd, errosDe, FinTabs, OQUE, naMaquininha, ROTA, useFinFormas, useFinPlano } from "./comum";
import { capitalizar, fmtDataHoraCurta } from "../../lib/datas";
import { useCentros } from "../../lib/listas-apoio";
import { arred, parseNum } from "../../lib/numeros";
import { BotoesPagina } from "../../ui/Paginacao";
import { totalPaginas } from "../../lib/paginacao";
import { CodigoGerenteModal, useCodigoGerente } from "../../ui/CodigoGerenteModal";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";

type Linha = Schemas["ExtratoLinhaBancaria"];
type Candidato = Schemas["CandidatoConciliacao"];
type Resultado = Schemas["ResultadoLote"];
type PedidoLote = { linha_ids?: string[]; limite?: number };

const REGRA: Record<string, string> = {
  cpf_cnpj: "CPF/CNPJ + valor",
  exata: "Exata (valor e vencimento)",
  aproximada: "Aproximada (±5 dias)",
  descricao: "Descrição parecida (≥ 80%)",
  manual: "Selecionada por você",
  nova: "Lançamento criado da linha",
  salva: "Regra salva",
  tolerancia: "Regra salva (dentro da tolerância)",
  divisao: "Linha dividida em vários lançamentos",
};

const ORIGEM: Record<string, string> = { regra: "Regra", sugestao: "Sugestão", tolerancia: "Tolerância" };
const LIMITES = [80, 90, 95, 98];

const FILTROS = [
  { value: "pendente", label: "Pendentes" },
  { value: "", label: "Todas" },
  { value: "conciliada", label: "Conciliadas" },
  { value: "ignorada", label: "Ignoradas" },
];

const POR_PAGINA = 50;

const tipoDe = (l: Linha) => (parseNum(l.valor) > 0 ? "receber" : "pagar");

function SeloLinha({ l }: { l: Linha }) {
  if (l.situacao === "conciliada") return <span className="status sit-verde">Conciliada</span>;
  if (l.situacao === "ignorada") return <span className="status sit-cinza">Ignorada</span>;
  if (l.sugestao) return <span className="status sit-azul">Sugestão {l.sugestao.pontos}%</span>;
  if (l.proposta) return <span className="status sit-azul">{ORIGEM[l.proposta.origem]} {l.proposta.pontos}%</span>;
  return <span className="status sit-amarelo">Sem correspondência</span>;
}

function Valor({ v }: { v: string }) {
  const n = parseNum(v);
  return <b className={`num ${n < 0 ? "v-out" : "v-in"}`}>{n < 0 ? `−${brl(Math.abs(n))}` : brl(n)}</b>;
}

function CartaoCandidato({ c, destaque, extra }: { c: Candidato; destaque?: boolean; extra?: React.ReactNode }) {
  return (
    <div className={`cand ${destaque ? "best" : ""}`} data-testid="candidato">
      <span className={`conf ${c.pontos >= 90 ? "" : "mid"}`}>{c.pontos > 0 ? `${c.pontos}%` : "—"}</span>
      <div>
        <b>
          {c.tipo === "pagar" ? "Pagamento" : "Recebimento"} {c.numero} · {c.descricao}
          {c.parcelas > 1 && ` (${c.parcela}/${c.parcelas})`}
        </b>
        <small>
          {c.entidade_nome && `${c.entidade_nome} · `}
          {c.baixa_id ? `Baixa de ${dataBRd(c.baixa_data)}` : `Vencimento ${dataBRd(c.vencimento)}`}
          {c.regra && ` · regra: ${REGRA[c.regra]}`}
        </small>
      </div>
      <span className="num">{extra ?? brl(c.valor)}</span>
    </div>
  );
}

const PASSA_DO_SALDO = "O valor do banco excede o saldo em aberto";

export function ConciliacaoConferir({ id }: { id: string }) {
  const can = useCan();
  const qc = useQueryClient();
  const nav = useNavigate();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const [filtro, setFiltro] = useState("pendente");
  const [q, setQ] = useState("");
  const [page, setPage] = useState(1);
  const [sel, setSel] = useState("");
  const [outro, setOutro] = useState(false);
  const [criar, setCriar] = useState(false);
  const [ocupado, setOcupado] = useState(false);
  const [marc, setMarc] = useState<string[]>([]);
  const [limite, setLimite] = useState(90);
  const [lote, setLote] = useState<PedidoLote | null>(null);
  const [dividir, setDividir] = useState(false);
  const [regraDe, setRegraDe] = useState<Linha | null>(null);
  const podeBaixar = can("financeiro.baixar");
  const query = { situacao: (filtro || undefined) as "pendente" | "conciliada" | "ignorada" | undefined, q: q || undefined, page, per_page: POR_PAGINA };
  const dados = useQuery({
    queryKey: ["fin-extrato-linhas", id, query],
    queryFn: () => api.call(api.client.GET("/financeiro/extratos/{id}/linhas", { params: { path: { id }, query } })),
    placeholderData: keepPreviousData,
  });
  const lotes = useQuery({ queryKey: ["fin-lotes", id], queryFn: () => api.call(api.client.GET("/financeiro/extratos/{id}/lotes", { params: { path: { id } } })) });
  const ex = dados.data?.extrato;
  const linhas = dados.data?.items ?? [];
  const atual = linhas.find((l) => l.id === sel) ?? linhas[0];
  useEffect(() => {
    if (atual && atual.id !== sel) setSel(atual.id);
  }, [atual, sel]);

  const refresh = () => {
    qc.invalidateQueries({ queryKey: ["fin-extrato-linhas", id] });
    qc.invalidateQueries({ queryKey: ["fin-lotes", id] });
    qc.invalidateQueries({ queryKey: ["fin-regras-conc"] });
    qc.invalidateQueries({ queryKey: ["fin-extratos"] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
    qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };
  /** Executa uma ação sobre a linha e vai para a próxima pendente. */
  const agir = async (l: Linha, fn: () => Promise<unknown>, ok: string) => {
    setOcupado(true);
    try {
      if ((await fn()) === null) return; // MP-04: a pessoa não confirmou
      toast(ok);
      const i = linhas.findIndex((x) => x.id === l.id);
      const prox = linhas.slice(i + 1).find((x) => x.situacao === "pendente") ?? linhas.find((x) => x.id !== l.id && x.situacao === "pendente");
      if (prox && filtro === "pendente") setSel(prox.id);
      refresh();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    } finally {
      setOcupado(false);
    }
  };
  const path = (l: Linha) => ({ params: { path: { id, linha_id: l.id } } });
  const conciliar = (l: Linha, c: Candidato) =>
    agir(
      l,
      () =>
        naMaquininha(confirm, (confirmar) =>
          comGerente((codigo_gerente) =>
            api.call(
              api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/conciliar", {
                ...path(l),
                body: { lancamento_id: c.lancamento_id, baixa_id: c.baixa_id ?? undefined, regra: (c.regra || "manual") as "manual", confirmar_cobranca_na_maquininha: confirmar || undefined, codigo_gerente },
              }),
            ),
          ),
        ),
      c.baixa_id ? "Conciliada: vinculada à baixa existente" : "Conciliada: lançamento baixado com a data do banco",
    );
  const ignorar = (l: Linha) => agir(l, () => api.call(api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/ignorar", path(l))), "Linha ignorada");
  const desfazer = async (l: Linha) => {
    if (l.situacao === "conciliada" && (l.baixa_criada || l.lancamento_criado)) {
      const msg = l.lancamento_criado ? "A baixa é estornada e o lançamento criado a partir desta linha é cancelado." : "A baixa registrada por esta conciliação é estornada e o lançamento volta a ficar em aberto.";
      if (!(await confirm("Desfazer a conciliação?", msg, "Desfazer", true))) return;
    }
    await agir(l, () => api.call(api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/desfazer", path(l))), "Linha retornada para pendente");
  };

  const marcadas = marc.filter((m) => linhas.some((l) => l.id === m && l.situacao === "pendente"));
  const alterna = (lid: string) => setMarc((x) => (x.includes(lid) ? x.filter((i) => i !== lid) : [...x, lid]));
  /** Aceita a proposta de uma linha só (a mesma operação do lote, com uma linha). */
  const aceitarProposta = (l: Linha) =>
    agir(
      l,
      async () => {
        const r = await api.call(api.client.POST("/financeiro/extratos/{id}/lote", { params: { path: { id } }, body: { linha_ids: [l.id] } }));
        // acima do teto de pagamentos do dia: o modal do lote mostra o motivo e oferece o código do gerente
        if (r.itens.some((i) => i.pede_codigo_gerente)) return (setLote({ linha_ids: [l.id] }), null);
        if (r.falhas > 0) throw new Error(r.itens.find((i) => i.situacao === "falha")?.motivo ?? "Não foi possível conciliar.");
      },
      "Proposta aceita",
    );
  const desfazerLote = async (b: Schemas["LoteConciliacao"]) => {
    if (!(await confirm("Desfazer o lote inteiro?", `${plural(b.restantes, "A 1 linha deste lote volta", `As ${b.restantes} linhas deste lote voltam`)} para pendente: as baixas registradas pelo lote são estornadas e os lançamentos criados são cancelados. Se uma delas não puder ser desfeita (período fechado, por exemplo), nada é desfeito.`, "Desfazer lote", true))) return;
    setOcupado(true);
    try {
      const r = await api.call(api.client.POST("/financeiro/extratos/{id}/lotes/{lote_id}/desfazer", { params: { path: { id, lote_id: b.id } } }));
      if (r.modo === "revertido") toast(`Nada foi desfeito: ${r.itens.find((i) => i.situacao === "falha")?.motivo ?? "uma linha não pôde ser desfeita"}`, "erro");
      else toast(`Lote desfeito: ${r.conciliadas} ${plural(r.conciliadas, "linha voltou", "linhas voltaram")} para pendente`);
      refresh();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    } finally {
      setOcupado(false);
    }
  };

  if (dados.isLoading) return <Spinner />;
  if (erroDoDetalhe(dados)) return <ErroCarregar q={dados} oque="o extrato" />;
  if (!ex) return <Empty title="Extrato não encontrado" action={<Link to="/financeiro/conciliacao" className="btn">Voltar</Link>} />;
  const resolvidas = ex.conciliadas + ex.ignoradas;
  const pct = ex.linhas ? (resolvidas / ex.linhas) * 100 : 0;
  const total = dados.data?.total ?? 0;

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">
            <Link to="/financeiro/conciliacao" className="back">
              <ArrowLeft className="ic" /> Conciliação bancária
            </Link>
          </div>
          <h1>Conferência do extrato</h1>
          <p className="sub">
            {ex.conta_nome} · {dataBRd(ex.periodo_inicio)} a {dataBRd(ex.periodo_fim)} · arquivo {ex.arquivo_nome}
            {ex.saldo_final !== "" && <> · saldo do banco {brl(ex.saldo_final)}</>}
          </p>
        </div>
        <div className="actions">
          <Link to="/financeiro/conciliacao/regras" className="btn" data-testid="regras-salvas">
            Regras salvas
          </Link>
          <button className="btn" disabled={ex.pendentes > 0} onClick={() => nav({ to: "/financeiro/conciliacao" })} data-testid="concluir">
            Concluir conciliação
          </button>
        </div>
      </div>
      <FinTabs />
      <div className="fin-banner reveal">
        <CheckCircle className="ic" />
        <div>
          <b>O sistema sugere a conciliação pelas regras ativadas da conta.</b> Para cada linha: <b>Conciliar</b> (baixa com a data do banco), <b>Criar lançamento</b> a partir da linha, <b>Ignorar</b> ou <b>Desfazer</b>.
        </div>
      </div>
      <div className="conc-prog reveal" data-testid="progresso">
        <div className="hbar-top">
          <b>
            {resolvidas} de {ex.linhas} linhas resolvidas
          </b>
          <span className="muted" data-testid="resumo-propostas">
            {ex.pendentes} pendentes{ex.pendentes > 0 && ` · ${dados.data?.com_proposta ?? 0} com proposta · ${dados.data?.sem_proposta ?? 0} sem proposta`}
          </span>
        </div>
        <div className="bar">
          <i style={{ width: `${pct}%` }} />
        </div>
      </div>
      <div className="conc reveal">
        <div className="conc-col">
          <h3>
            Linhas do extrato
            <span className="fin-seg" role="group" aria-label="Filtrar linhas">
              {FILTROS.map((f) => (
                <button key={f.value} aria-pressed={filtro === f.value} onClick={() => (setFiltro(f.value), setPage(1))} data-testid={`filtro-${f.value || "todas"}`}>
                  {f.label}
                </button>
              ))}
            </span>
          </h3>
          {podeBaixar && ex.pendentes > 0 && (
            <div className="conc-bar" data-testid="lote-barra">
              {marcadas.length === 0 ? (
                <>
                  <label className="conc-lim">
                    <span>Confiança ≥</span>
                    <select value={limite} onChange={(e) => setLimite(Number(e.target.value))} aria-label="Confiança mínima" data-testid="lote-limite">
                      {LIMITES.map((n) => (
                        <option key={n} value={n}>
                          {n} %
                        </option>
                      ))}
                    </select>
                  </label>
                  <button className="btn primary" disabled={ocupado || (dados.data?.com_proposta ?? 0) === 0} onClick={() => setLote({ limite })} data-testid="aceitar-limite">
                    <ListChecks className="ic" />
                    Aceitar sugestões ≥ {limite} %
                  </button>
                  <button className="btn ghost" onClick={() => setMarc(linhas.filter((l) => l.situacao === "pendente" && l.proposta).map((l) => l.id))} data-testid="marcar-propostas">
                    Marcar as com proposta
                  </button>
                </>
              ) : (
                <>
                  <b data-testid="lote-selecionadas">{marcadas.length} selecionada{marcadas.length > 1 ? "s" : ""}</b>
                  <button className="btn primary" disabled={ocupado} onClick={() => setLote({ linha_ids: marcadas })} data-testid="aceitar-selecionadas">
                    <CheckCircle className="ic" />
                    Aceitar selecionadas
                  </button>
                  {marcadas.length === 1 && (
                    <>
                      <button className="btn" disabled={ocupado} onClick={() => (setSel(marcadas[0]), setDividir(true))} data-testid="dividir-selecionada">
                        <GitFork className="ic" />
                        Dividir
                      </button>
                      <button className="btn" disabled={ocupado} onClick={() => setRegraDe(linhas.find((l) => l.id === marcadas[0]) ?? null)} data-testid="regra-da-selecionada">
                        Criar regra
                      </button>
                    </>
                  )}
                  <button className="btn ghost" onClick={() => setMarc([])} data-testid="limpar-selecao">
                    Limpar
                  </button>
                </>
              )}
            </div>
          )}
          <label className="conc-busca">
            <MagnifyingGlass className="ic" />
            <ComMicrofone aoTexto={(t) => (setQ(t), setPage(1))}>
              <input placeholder="Buscar por texto, documento ou valor" value={q} onChange={(e) => (setQ(e.target.value), setPage(1))} aria-label="Buscar nas linhas" />
            </ComMicrofone>
          </label>
          {linhas.length === 0 && (
            <p className="muted" style={{ padding: "16px 4px" }}>
              {filtro === "pendente" && !q ? "Nenhuma linha pendente. Tudo foi conferido." : "Nenhuma linha com esse filtro."}
            </p>
          )}
          {linhas.map((l) => (
            <div key={l.id} className={`linha-wrap ${podeBaixar && l.situacao === "pendente" ? "com-sel" : ""}`}>
              {podeBaixar && l.situacao === "pendente" && (
                <label className="linha-sel" title="Marcar para o lote">
                  <input type="checkbox" checked={marc.includes(l.id)} onChange={() => alterna(l.id)} aria-label={`Marcar ${l.descricao || "linha"} para o lote`} data-testid="linha-marcar" />
                </label>
              )}
            <button className={`linha-ext ${l.id === atual?.id ? "cur" : ""} ${l.situacao !== "pendente" ? "done" : ""}`} onClick={() => setSel(l.id)} data-testid="linha-ext" aria-current={l.id === atual?.id}>
              <span className="t1">
                <b>{l.descricao || "(sem descrição)"}</b>
                <Valor v={l.valor} />
              </span>
              <span className="t2">
                <small>
                  {dataBRd(l.data)}
                  {l.contraparte_doc && ` · ${l.contraparte_doc}`}
                </small>
                <SeloLinha l={l} />
              </span>
            </button>
            </div>
          ))}
          {/* UX-26: sem isto os lotes sumiam calados e não dava para desfazer um lote */}
          <ErroOpcoes q={lotes} oque="os lotes de conciliação" />
          {(lotes.data ?? []).length > 0 && (
            <details className="conc-lotes" data-testid="lotes">
              <summary>Lotes de conciliação ({(lotes.data ?? []).length})</summary>
              {(lotes.data ?? []).map((b) => (
                <div className="lote-item" key={b.id} data-testid="lote-item">
                  <span>
                    <b>
                      {b.origem === "limite" ? `Sugestões ≥ ${b.limite} %` : b.origem === "importacao" ? "Regras automáticas na importação" : "Linhas selecionadas"}
                    </b>
                    <small>
                      {b.linhas} {plural(b.linhas, "linha", "linhas")} · {brl(b.total)} · {resumoMovimento(b.criados, b.baixados, false)} · {b.criado_por} em {fmtDataHoraCurta(b.criado_em)}
                      {b.desfeito_em ? " · desfeito" : b.restantes < b.linhas ? ` · ${b.restantes} ${plural(b.restantes, "ainda conciliada", "ainda conciliadas")}` : ""}
                    </small>
                  </span>
                  {podeBaixar && !b.desfeito_em && b.restantes > 0 && (
                    <button className="btn" disabled={ocupado} onClick={() => desfazerLote(b)} data-testid="desfazer-lote">
                      <ArrowCounterClockwise className="ic" />
                      Desfazer lote
                    </button>
                  )}
                </div>
              ))}
            </details>
          )}
          {total > POR_PAGINA && (
            <div className="actions" style={{ justifyContent: "space-between", padding: "6px 0" }}>
              <BotoesPagina pagina={page} total={total} tamanho={POR_PAGINA} paginar={setPage} botaoClasse="btn ghost"
                meio={<span className="muted">Página {page} de {totalPaginas(total, POR_PAGINA)}</span>} />
            </div>
          )}
        </div>
        <div className="conc-col">
          {atual ? (
            <Detalhe
              l={atual}
              podeBaixar={podeBaixar}
              ocupado={ocupado}
              onConciliar={(c) => conciliar(atual, c)}
              onOutro={() => setOutro(true)}
              onCriar={() => setCriar(true)}
              onIgnorar={() => ignorar(atual)}
              onDesfazer={() => desfazer(atual)}
              onAceitar={() => aceitarProposta(atual)}
              onDividir={() => setDividir(true)}
              onRegra={() => setRegraDe(atual)}
            />
          ) : (
            <Empty title="Nenhum item para conferir aqui" text="Selecione outro filtro para ver as demais linhas." />
          )}
        </div>
      </div>
      {outro && atual && (
        <OutroLancamento
          extrato={id}
          l={atual}
          onClose={() => setOutro(false)}
          onEscolher={(c) => {
            setOutro(false);
            conciliar(atual, c);
          }}
        />
      )}
      {criar && atual && (
        <CriarDaLinha
          extrato={id}
          l={atual}
          onClose={() => setCriar(false)}
          onDone={() => {
            setCriar(false);
            toast("Lançamento criado e baixado com a data do banco");
            refresh();
          }}
        />
      )}
      {lote && (
        <LoteModal
          extrato={id}
          pedido={lote}
          onClose={() => setLote(null)}
          onDone={(r) => {
            setLote(null);
            setMarc([]);
            toast(`${r.conciliadas} ${plural(r.conciliadas, "linha conciliada", "linhas conciliadas")}: ${resumoMovimento(r.criados, r.baixados)}${r.falhas > 0 ? `; ${r.falhas} não incluídas` : ""}`);
            refresh();
          }}
        />
      )}
      {dividir && atual && (
        <DividirLinha
          extrato={id}
          l={atual}
          onClose={() => setDividir(false)}
          onDone={() => {
            setDividir(false);
            setMarc([]);
            toast("Linha conciliada com os lançamentos selecionados");
            refresh();
          }}
        />
      )}
      {regraDe && (
        <RegraModal
          inicial={regraInicial(regraDe)}
          nota={`Criada a partir da linha ${regraDe.descricao} do extrato.`}
          onClose={() => setRegraDe(null)}
          onSaved={() => {
            setRegraDe(null);
            toast("Regra salva: já se aplica às próximas propostas");
            refresh();
          }}
        />
      )}
      {node}
      {gerenteNode}
    </>
  );
}

/** Nome, texto e sentido sugeridos para uma regra nascida de uma linha do extrato. */
function regraInicial(l: Linha) {
  const palavra = (l.descricao.match(/[A-Za-zÀ-ÿ]{4,}/g) ?? [l.descricao]).find((p) => !/^(pix|ted|doc|pagto|pagamento|recebido|recebida|transf)$/i.test(p)) ?? l.descricao;
  const texto = palavra.toUpperCase();
  const nome = capitalizar(palavra.toLowerCase());
  return { nome, texto, sentido: tipoDe(l) === "receber" ? ("entrada" as const) : ("saida" as const), acao: "criar" as const };
}

function Detalhe({ l, podeBaixar, ocupado, onConciliar, onOutro, onCriar, onIgnorar, onDesfazer, onAceitar, onDividir, onRegra }: { l: Linha; podeBaixar: boolean; ocupado: boolean; onConciliar: (c: Candidato) => void; onOutro: () => void; onCriar: () => void; onIgnorar: () => void; onDesfazer: () => void; onAceitar: () => void; onDividir: () => void; onRegra: () => void }) {
  const tipo = tipoDe(l);
  return (
    <div data-testid="detalhe-linha">
      <h3>{l.situacao === "pendente" ? "Conciliação sugerida" : "Situação da linha"}</h3>
      <div className="conc-linha">
        <b>{l.descricao}</b>
        <Valor v={l.valor} />
        <small>
          {dataBRd(l.data)} · {tipo === "receber" ? "entrada" : "saída"}
          {l.documento && ` · doc. ${l.documento}`}
          {l.contraparte_doc && ` · CPF/CNPJ ${l.contraparte_doc}`}
        </small>
      </div>
      {l.situacao === "pendente" &&
        (l.sugestao ? (
          <CartaoCandidato c={l.sugestao} destaque />
        ) : l.proposta ? (
          <CartaoProposta p={l.proposta} />
        ) : (
          <div className="empty" style={{ padding: "24px 10px", border: "1px dashed var(--border-strong)", borderRadius: 10, textAlign: "center" }}>
            Nenhum lançamento em aberto corresponde a esta linha.
            <br />
            <span className="muted" style={{ fontSize: 12.5 }}>
              Crie um lançamento a partir dela: o valor, a data e a descrição são preenchidos automaticamente.
            </span>
          </div>
        ))}
      {l.situacao === "conciliada" && l.agrupada && (
        <>
          {l.itens.map((it) => (
            <div className="cand" key={it.baixa_id} data-testid="item-dividido">
              <span className="conf">{it.valor === "" ? "" : "item"}</span>
              <div>
                <b>
                  {it.tipo === "pagar" ? "Pagamento" : "Recebimento"} {it.numero} · {it.descricao}
                </b>
                <small>{it.entidade_nome}</small>
              </div>
              <span className="num">{brl(it.valor)}</span>
            </div>
          ))}
          <p className="muted" style={{ fontSize: 12.5 }}>Esta linha liquidou {l.itens.length} lançamentos. Desfazer estorna a baixa de cada um.</p>
        </>
      )}
      {l.situacao === "conciliada" && l.lancamento && !l.agrupada && (
        <>
          <CartaoCandidato c={{ ...l.lancamento, regra: l.regra as Candidato["regra"], pontos: 0 }} destaque extra={<Link to={`${ROTA[l.lancamento.tipo]}/$id`} params={{ id: l.lancamento.lancamento_id }}>Abrir</Link>} />
          <p className="muted" style={{ fontSize: 12.5 }}>
            {l.regra && `Regra: ${REGRA[l.regra] ?? l.regra}${l.regra_nome ? ` “${l.regra_nome}”` : ""}. `}
            {l.lancamento_criado ? "O lançamento foi criado a partir desta linha." : l.baixa_criada ? "A baixa foi registrada por esta conciliação." : "Vinculada a uma baixa existente: desfazer não estorna a baixa."}
          </p>
        </>
      )}
      {l.situacao === "ignorada" && <p className="muted">Esta linha foi ignorada e não entra na fila de pendentes.</p>}
      {podeBaixar && (
        <div className="addrow" style={{ flexWrap: "wrap" }}>
          {l.situacao === "pendente" && (
            <>
              {l.sugestao && (
                <button className="btn primary" disabled={ocupado} onClick={() => onConciliar(l.sugestao as Candidato)} data-testid="conciliar">
                  <CheckCircle className="ic" />
                  Conciliar
                </button>
              )}
              {!l.sugestao && l.proposta && (
                <button className="btn primary" disabled={ocupado} onClick={onAceitar} data-testid="aceitar-proposta">
                  <CheckCircle className="ic" />
                  Aceitar proposta
                </button>
              )}
              <button className="btn" disabled={ocupado} onClick={onOutro} data-testid="escolher-outro">
                Selecionar outro lançamento
              </button>
              <button className="btn" disabled={ocupado} onClick={onCriar} data-testid="criar-lancamento">
                <Plus className="ic" />
                Criar lançamento
              </button>
              <button className="btn" disabled={ocupado} onClick={onIgnorar} data-testid="ignorar">
                <Prohibit className="ic" />
                Ignorar
              </button>
              <button className="btn" disabled={ocupado} onClick={onDividir} data-testid="dividir">
                <GitFork className="ic" />
                Dividir em vários lançamentos
              </button>
              <button className="btn" disabled={ocupado} onClick={onRegra} data-testid="criar-regra">
                Criar regra a partir desta linha
              </button>
            </>
          )}
          {l.situacao !== "pendente" && (
            <button className="btn" disabled={ocupado} onClick={onDesfazer} data-testid="desfazer">
              <ArrowCounterClockwise className="ic" />
              Desfazer
            </button>
          )}
        </div>
      )}
      <div className="saldo-note">Ao conciliar, a baixa usa a <b>data do banco</b> e a conta deste extrato. Juros e tarifas cobrados pelo banco constam como linhas próprias do extrato.</div>
    </div>
  );
}

function CartaoProposta({ p }: { p: NonNullable<Linha["proposta"]> }) {
  if (p.acao === "baixar" && p.candidato)
    return (
      <>
        <CartaoCandidato c={{ ...p.candidato, pontos: p.pontos }} destaque />
        <p className="muted" style={{ fontSize: 12.5 }} data-testid="proposta-origem">
          {ORIGEM[p.origem]}
          {p.regra_nome && ` “${p.regra_nome}”`}
          {p.diferenca && parseNum(p.diferenca) !== 0 && ` · diferença de ${brl(Math.abs(parseNum(p.diferenca)))} dentro da tolerância: registrada como ${parseNum(p.diferenca) > 0 ? "desconto" : "juros"} na baixa`}
        </p>
      </>
    );
  return (
    <div className="cand best" data-testid="candidato">
      <span className="conf">{p.pontos}%</span>
      <div>
        <b>Criar lançamento em {p.plano_conta_nome}</b>
        <small>
          Regra “{p.regra_nome}”{p.automatica && " · aplicada automaticamente na importação"}
        </small>
      </div>
      <span />
    </div>
  );
}

function LoteModal({ extrato, pedido, onClose, onDone }: { extrato: string; pedido: PedidoLote; onClose: () => void; onDone: (r: Resultado) => void }) {
  const [prev, setPrev] = useState<Resultado | null>(null);
  const [erro, setErro] = useState("");
  const [rodando, setRodando] = useState(false);
  const [codigo, setCodigo] = useState<string>();
  const [pedindo, setPedindo] = useState<{ erro?: string } | null>(null);
  const chamar = (extra: { simular?: boolean; parcial?: boolean; codigo_gerente?: string }) => api.call(api.client.POST("/financeiro/extratos/{id}/lote", { params: { path: { id: extrato } }, body: { ...pedido, codigo_gerente: codigo, ...extra } }));
  // o código refaz a simulação; aceito, ele segue na confirmação
  const liberar = async (c: string) => {
    try {
      setPrev(await chamar({ simular: true, codigo_gerente: c }));
      setCodigo(c);
      setPedindo(null);
    } catch (e) {
      const msg = e instanceof ApiError ? e.fields.codigo_gerente : undefined;
      if (msg) return setPedindo({ erro: msg });
      setPedindo(null);
      setErro(msgErroSimples(e));
    }
  };
  useEffect(() => {
    let vivo = true;
    chamar({ simular: true })
      .then((r) => vivo && setPrev(r))
      .catch((e) => vivo && setErro(msgErroSimples(e)));
    return () => {
      vivo = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- simula uma vez, ao abrir
  }, []);
  const aceitar = async (parcial: boolean) => {
    setRodando(true);
    try {
      const r = await chamar({ parcial });
      if (r.modo === "aplicado") onDone(r);
      else setPrev(r);
    } catch (e) {
      setErro(msgErroSimples(e));
    } finally {
      setRodando(false);
    }
  };
  const falhas = (prev?.itens ?? []).filter((i) => i.situacao === "falha");
  const porOrigem = (o: string) => (prev?.itens ?? []).filter((i) => i.origem === o && i.situacao !== "falha").length;
  const partes = [porOrigem("regra") && `${porOrigem("regra")} por regra`, porOrigem("sugestao") && `${porOrigem("sugestao")} por sugestão`, porOrigem("tolerancia") && `${porOrigem("tolerancia")} por tolerância`].filter(Boolean);
  const ok = prev?.conciliadas ?? 0;
  return (
    <Modal
      open
      onClose={onClose}
      title={falhas.length > 0 ? "Não foi possível conciliar" : `Aceitar ${ok} ${ok === 1 ? "linha" : "linhas"}?`}
      footer={
        <>
          <button className="btn ghost" onClick={onClose} data-testid="lote-cancelar">
            {falhas.length > 0 ? "Voltar" : "Cancelar"}
          </button>
          {falhas.some((i) => i.pede_codigo_gerente) && (
            <button className="btn primary" onClick={() => setPedindo({})} disabled={rodando} data-testid="lote-liberar">
              Liberar com código do gerente
            </button>
          )}
          {falhas.length > 0 && ok > 0 && (
            <button className="btn" onClick={() => aceitar(true)} disabled={rodando} data-testid="lote-so-validas">
              Conciliar só as {ok} sem erro
            </button>
          )}
          {falhas.length === 0 && (
            <button className="btn primary" onClick={() => aceitar(false)} disabled={rodando || !prev || ok === 0} data-testid="lote-confirmar">
              Aceitar {ok}
            </button>
          )}
        </>
      }
    >
      <CodigoGerenteModal aberto={!!pedindo} titulo="Liberação do gerente" texto="Há pagamentos acima do seu teto do dia." acao="Liberar" erro={pedindo?.erro} aoFechar={() => setPedindo(null)} aoConfirmar={liberar} />
      {erro && <div className="conc-aviso warn">{erro}</div>}
      {!prev && !erro && <Spinner />}
      {prev && falhas.length === 0 && (
        <div data-testid="lote-resumo">
          <p style={{ margin: "0 0 8px", color: "var(--text-2)" }}>
            {ok === 0 ? "Nenhuma linha pendente passa deste critério." : <>Serão conciliadas {partes.join(", ")}. Depois, é possível desfazer o lote de uma só vez.</>}
          </p>
          {ok > 0 && (
            <p style={{ margin: 0 }}>
              <b>Total movimentado: {brl(prev.total)}</b> ({resumoMovimento(prev.criados, prev.baixados)}).
            </p>
          )}
          {prev.criados > 0 && (
            <p style={{ margin: "8px 0 0", color: "var(--text-2)" }} data-testid="lote-aviso-criar">
              Regras de criar lançamento geram lançamentos novos, já baixados. Esta é uma simulação: nada foi salvo ainda.
            </p>
          )}
        </div>
      )}
      {prev && falhas.length > 0 && (
        <div data-testid="lote-falhas">
          <p style={{ margin: "0 0 8px", color: "var(--text-2)" }}>
            {falhas.length} {falhas.length === 1 ? "linha não pôde" : "linhas não puderam"} ser conciliada{falhas.length === 1 ? "" : "s"}. Por padrão, o lote é integral: nada foi salvo.
          </p>
          {falhas.map((i) => (
            <div className="cand" key={i.linha_id} data-testid="lote-falha">
              <span className="conf mid">!</span>
              <div>
                <b>{i.descricao || "(sem descrição)"}</b>
                <small>{i.motivo}</small>
              </div>
              <span className="num">{i.valor ? brl(i.valor) : ""}</span>
            </div>
          ))}
        </div>
      )}
    </Modal>
  );
}

function DividirLinha({ extrato, l, onClose, onDone }: { extrato: string; l: Linha; onClose: () => void; onDone: () => void }) {
  const alvo = Math.abs(parseNum(l.valor));
  const [q, setQ] = useState("");
  const [esc, setEsc] = useState<string[]>([]);
  const [tol, setTol] = useState("");
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  const { confirm, node: confirmacao } = useConfirm();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const lista = useQuery({
    queryKey: ["fin-candidatos-dividir", extrato, l.id, q],
    queryFn: () => api.call(api.client.GET("/financeiro/extratos/{id}/linhas/{linha_id}/candidatos", { params: { path: { id: extrato, linha_id: l.id }, query: { q: q || undefined, agrupar: true } } })),
    placeholderData: keepPreviousData,
  });
  const cands = lista.data ?? [];
  const todos = useState<Record<string, Candidato>>({})[0];
  cands.forEach((c) => (todos[c.lancamento_id] = c));
  const soma = esc.reduce((t, i) => t + parseNum(todos[i]?.saldo ?? "0"), 0);
  const dif = arred(soma - alvo);
  const tolN = parseNum(tol || "0");
  const fecha = esc.length >= 2 && Math.abs(dif) <= tolN + 0.004;
  const confirmar = async () => {
    setSalvando(true);
    setErro("");
    try {
      const feito = await naMaquininha(confirm, (confirmar) =>
        comGerente((codigo_gerente) =>
          api.call(api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/agrupar", { params: { path: { id: extrato, linha_id: l.id } }, body: { itens: esc.map((lancamento_id) => ({ lancamento_id })), tolerancia: tol, confirmar_cobranca_na_maquininha: confirmar || undefined, codigo_gerente } })),
        ),
      );
      if (feito !== null) onDone();
    } catch (e) {
      setErro(msgErroSimples(e));
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={esc.length >= 2 ? `Conciliar ${esc.length} lançamentos com 1 linha` : "Dividir a linha em vários lançamentos"}
      wide
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" disabled={!fecha || salvando} onClick={confirmar} data-testid="dividir-confirmar">
            Conciliar {esc.length >= 2 ? `os ${esc.length}` : ""}
          </button>
        </>
      }
    >
      {gerenteNode}
      <div className="conc-linha">
        <b>{l.descricao}</b>
        <span>
          {dataBRd(l.data)} · <Valor v={l.valor} />
        </span>
      </div>
      <p style={{ margin: "0 0 10px", color: "var(--text-2)" }}>
        Marque os lançamentos {tipoDe(l) === "receber" ? "a receber" : "a pagar"} em aberto liquidados por esta linha (a maquininha paga várias vendas em um único crédito). A soma precisa corresponder ao valor do banco.
      </p>
      <label className="conc-busca">
        <MagnifyingGlass className="ic" />
        <ComMicrofone aoTexto={setQ}>
          <input placeholder="Descrição, nome ou nº do lançamento" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Buscar lançamento" data-testid="dividir-busca" />
        </ComMicrofone>
      </label>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="os lançamentos"
        vazio={cands.length === 0 ? <p className="muted">Nenhum lançamento em aberto encontrado.</p> : null}
      >
        <div className="dividir-lista">
          {cands.map((c) => (
            <label className="dividir-item" key={c.lancamento_id} data-testid="dividir-item">
              <input type="checkbox" checked={esc.includes(c.lancamento_id)} onChange={() => setEsc((x) => (x.includes(c.lancamento_id) ? x.filter((i) => i !== c.lancamento_id) : [...x, c.lancamento_id]))} />
              <span>
                <b>
                  {c.tipo === "pagar" ? "Pagamento" : "Recebimento"} {c.numero} · {c.descricao}
                  {c.parcelas > 1 && ` (${c.parcela}/${c.parcelas})`}
                </b>
                <small>
                  {c.entidade_nome && `${c.entidade_nome} · `}vencimento {dataBRd(c.vencimento)}
                </small>
              </span>
              <span className="num">{brl(c.saldo)}</span>
            </label>
          ))}
        </div>
      </CorpoDaLista>
      <div className="fgrid g2" style={{ marginTop: 10 }}>
        <Field label="Tolerância (R$)" hint="Diferença aceita; registrada como desconto ou juros no maior lançamento.">
          <Input inputMode="decimal" value={tol} onChange={(e) => setTol(e.target.value)} placeholder="0,00" data-testid="dividir-tolerancia" />
        </Field>
      </div>
      <div className={`conc-aviso ${esc.length >= 2 && !fecha ? "warn" : "ok"}`} style={{ marginTop: 10 }} data-testid="dividir-soma">
        Soma dos lançamentos <b>{brl(soma)}</b> {fecha ? "=" : "≠"} linha do banco <b>{brl(alvo)}</b>. Diferença: {brl(Math.abs(dif))}
        {esc.length >= 2 && !fecha && (tolN > 0 ? ", acima da tolerância." : ".")}
      </div>
      {erro && <div className="conc-aviso warn">{erro}</div>}
      {confirmacao}
    </Modal>
  );
}

function OutroLancamento({ extrato, l, onClose, onEscolher }: { extrato: string; l: Linha; onClose: () => void; onEscolher: (c: Candidato) => void }) {
  const [q, setQ] = useState("");
  const lista = useQuery({
    queryKey: ["fin-candidatos", extrato, l.id, q],
    queryFn: () => api.call(api.client.GET("/financeiro/extratos/{id}/linhas/{linha_id}/candidatos", { params: { path: { id: extrato, linha_id: l.id }, query: { q: q || undefined } } })),
    placeholderData: keepPreviousData,
  });
  const valor = Math.abs(parseNum(l.valor));
  return (
    <Modal open onClose={onClose} title="Selecionar outro lançamento" wide>
      <p style={{ margin: "0 0 10px", color: "var(--text-2)" }}>
        Lançamentos {tipoDe(l) === "receber" ? "a receber" : "a pagar"} em aberto, ou baixados nesta conta e ainda sem linha do banco, do valor mais próximo de {brl(valor)}.
      </p>
      <label className="conc-busca">
        <MagnifyingGlass className="ic" />
        <ComMicrofone aoTexto={setQ}>
          <input placeholder="Descrição, nome ou nº do lançamento" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Buscar lançamento" data-testid="candidato-busca" />
        </ComMicrofone>
      </label>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="os lançamentos"
        vazio={(lista.data ?? []).length === 0 ? <p className="muted">Nenhum lançamento encontrado.</p> : null}
      >
        {(lista.data ?? []).map((c) => {
          const diferente = Math.abs(parseNum(c.valor) - valor) > 0.004;
          const nao = !c.baixa_id && parseNum(c.saldo) < valor;
          return (
            <div className="cand-opcao" key={`${c.lancamento_id}-${c.baixa_id ?? ""}`}>
              <CartaoCandidato c={c} extra={<span className={diferente ? "fin-neg" : ""}>{brl(c.valor)}</span>} />
              <button className="btn" disabled={nao || (!!c.baixa_id && diferente)} onClick={() => onEscolher(c)} title={nao ? PASSA_DO_SALDO : undefined} aria-describedby={nao ? `usar-candidato-motivo-${c.lancamento_id}-${c.baixa_id ?? ""}` : undefined} data-testid="usar-candidato">
                Conciliar com este
              </button>
              {nao && <Motivo id={`usar-candidato-motivo-${c.lancamento_id}-${c.baixa_id ?? ""}`}>{PASSA_DO_SALDO}</Motivo>}
            </div>
          );
        })}
      </CorpoDaLista>
    </Modal>
  );
}

function CriarDaLinha({ extrato, l, onClose, onDone }: { extrato: string; l: Linha; onClose: () => void; onDone: () => void }) {
  const tipo = tipoDe(l);
  const plano = useFinPlano();
  const formas = useFinFormas();
  const centros = useCentros();
  const planos = contasDoPlano(plano.data, tipo);
  const formasOk = (formas.data ?? []).filter((f) => f.ativo && (f.disponivel_em === "pagar_receber" || f.disponivel_em === tipo));
  const sugerido = /tarifa|tar\.|pacote/i.test(l.descricao) ? planos.find((p) => /tarifa/i.test(p.nome))?.id ?? "" : "";
  const [f, setF] = useState({ descricao: l.descricao, plano: "", centro: "", forma: "", obs: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));
  const planoId = f.plano || sugerido;
  const formaId = f.forma || formasOk.find((x) => x.tipo === "transferencia")?.id || formasOk[0]?.id || "";
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const salvar = async () => {
    setErros({});
    setSalvando(true);
    try {
      const r = await comGerente((codigo_gerente) =>
        api.call(
          api.client.POST("/financeiro/extratos/{id}/linhas/{linha_id}/criar-lancamento", {
            params: { path: { id: extrato, linha_id: l.id } },
            body: { descricao: f.descricao || undefined, plano_conta_id: planoId, centro_custo_id: f.centro || undefined, forma_pagamento_id: formaId, observacao: f.obs || undefined, codigo_gerente },
          }),
        ),
      );
      if (!r) return;
      onDone();
    } catch (e) {
      setErros(errosDe(e));
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open
      onClose={onClose}
      title={tipo === "pagar" ? "Criar pagamento a partir da linha" : "Criar recebimento a partir da linha"}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={salvando || !planoId || !formaId} data-testid="criar-confirmar">
            Criar e baixar
          </button>
        </>
      }
    >
      {gerenteNode}
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
        {brl(Math.abs(parseNum(l.valor)))} em {dataBRd(l.data)}: o lançamento é criado já baixado, com a data do banco e a conta deste extrato.
      </p>
      {erros._ && <div className="note warn">{erros._}</div>}
      <ErroApoio consultas={[[plano, OQUE.plano], [formas, OQUE.formas], [centros, OQUE.centros]]} />
      <div className="fgrid g2">
        <Field label="Descrição" span={2} error={erros.descricao}>
          <Input value={f.descricao} onChange={(e) => set("descricao", e.target.value)} maxLength={200} />
        </Field>
        <Field label="Plano de contas" req error={erros.plano_conta_id}>
          <SelectBusca value={planoId} onChange={(e) => set("plano", e.target.value)} placeholder="Selecione" options={planos.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="criar-plano" />
        </Field>
        <Field label="Centro de custo" error={erros.centro_custo_id}>
          <Select value={f.centro} onChange={(e) => set("centro", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
        <Field label="Forma de pagamento" req error={erros.forma_pagamento_id}>
          <Select value={formaId} onChange={(e) => set("forma", e.target.value)} options={formasOk.map((x) => ({ value: x.id, label: x.nome }))} data-testid="criar-forma" />
        </Field>
        <Field label="Observação" span={2}>
          <Input value={f.obs} onChange={(e) => set("obs", e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}

/** «2 lançamentos criados, 3 baixados» (UX-69); `comLancamento` fora só no lote, que já fala «criados» sem o substantivo. */
function resumoMovimento(criados: number, baixados: number, comLancamento = true) {
  const c = comLancamento ? contagem(criados, "lançamento criado", "lançamentos criados") : contagem(criados, "criado", "criados");
  return `${c}, ${contagem(baixados, "baixado", "baixados")}`;
}
