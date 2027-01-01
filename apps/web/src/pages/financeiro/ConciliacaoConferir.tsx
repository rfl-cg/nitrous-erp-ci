import { ArrowCounterClockwise, ArrowLeft, CheckCircle, GitFork, ListChecks, MagnifyingGlass, Plus, Prohibit } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy } from "react";
import { fmtDataHoraCurta } from "../../lib/datas";
import { VistaPorModo, useEstadoDaTela } from "../../lib/estado-da-tela";
import { brl, plural } from "../../lib/format";
import { useCentros } from "../../lib/listas-apoio";
import { parseNum } from "../../lib/numeros";
import { totalPaginas } from "../../lib/paginacao";
import { CodigoGerenteModal } from "../../ui/CodigoGerenteModal";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, erroDoDetalhe, ErroOpcoes } from "../../ui/ErroCarregar";
import { ComMicrofone } from "../../ui/Microfone";
import { BotoesPagina } from "../../ui/Paginacao";
import { SelectBusca } from "../../ui/SelectBusca";
import { Button, Empty, Field, Input, Modal, Motivo, Select, Spinner, useToast } from "../../ui/ui";
import { dataBRd, FinTabs, OQUE, ROTA, useFinFormas, useFinPlano } from "./comum";
import { RegraModal } from "./ConciliacaoRegras";
import { ImportarExtratoModal } from "./Conciliacao";
import {
  FILTROS_LINHAS,
  LIMITES_LOTE,
  ORIGEM_PROPOSTA,
  PASSA_DO_SALDO,
  POR_PAGINA_CONFERIR,
  REGRA_CONC,
  regraInicialDaLinha,
  resumoMovimento,
  tipoDaLinha,
  useCandidatosDividirQuery,
  useCandidatosLinhaQuery,
  useConciliacaoConferirAcoes,
  useConciliacaoConferirEstado,
  useCriarDaLinha,
  useDividirLinha,
  useExtratoLinhasQuery,
  useExtratoLotesQuery,
  useLoteModal,
  type CandidatoConc,
  type LinhaExtrato,
  type PedidoLote,
  type ResultadoLote,
} from "./conciliacao-regras";

const ConciliacaoConferirCelular = lazy(() => import("./celular/ConciliacaoConferirCelular"));

function SeloLinha({ l }: { l: LinhaExtrato }) {
  if (l.situacao === "conciliada") return <span className="status sit-verde">Conciliada</span>;
  if (l.situacao === "ignorada") return <span className="status sit-cinza">Ignorada</span>;
  if (l.sugestao) return <span className="status sit-azul">Sugestão {l.sugestao.pontos}%</span>;
  if (l.proposta) return <span className="status sit-azul">{ORIGEM_PROPOSTA[l.proposta.origem]} {l.proposta.pontos}%</span>;
  return <span className="status sit-amarelo">Sem correspondência</span>;
}

function Valor({ v }: { v: string }) {
  const n = parseNum(v);
  return <b className={`num ${n < 0 ? "v-out" : "v-in"}`}>{n < 0 ? `−${brl(Math.abs(n))}` : brl(n)}</b>;
}

function CartaoCandidato({ c, destaque, extra }: { c: CandidatoConc; destaque?: boolean; extra?: React.ReactNode }) {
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
          {c.regra && ` · regra: ${REGRA_CONC[c.regra]}`}
        </small>
      </div>
      <span className="num">{extra ?? brl(c.valor)}</span>
    </div>
  );
}

export function ConciliacaoConferir({ id }: { id: string }) {
  return <VistaPorModo celular={<ConciliacaoConferirCelular id={id} />} mesa={<ConciliacaoConferirMesa id={id} />} />;
}

function ConciliacaoConferirMesa({ id }: { id: string }) {
  const nav = useNavigate();
  const toast = useToast();
  const estado = useConciliacaoConferirEstado(id);
  const dados = useExtratoLinhasQuery(id, estado.query);
  const lotes = useExtratoLotesQuery(id);
  const ex = dados.data?.extrato;
  const linhas = dados.data?.items ?? [];
  const acoes = useConciliacaoConferirAcoes(id, linhas, estado);
  const s = { ...estado, ...acoes };

  if (dados.isLoading) return <Spinner />;
  if (erroDoDetalhe(dados)) return <ErroCarregar q={dados} oque="o extrato" />;
  if (!ex) return <Empty title="Extrato não encontrado" action={<Link to="/financeiro/conciliacao" className="btn">Voltar</Link>} />;

  const atual = s.atual;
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
          <button className="btn" disabled={ex.pendentes > 0} onClick={() => void nav({ to: "/financeiro/conciliacao" })} data-testid="concluir">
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
              {FILTROS_LINHAS.map((f) => (
                <button key={f.value} aria-pressed={s.filtro === f.value} onClick={() => s.setFiltro(f.value)} data-testid={`filtro-${f.value || "todas"}`}>
                  {f.label}
                </button>
              ))}
            </span>
          </h3>
          {s.podeBaixar && ex.pendentes > 0 && (
            <div className="conc-bar" data-testid="lote-barra">
              {s.marcadas.length === 0 ? (
                <>
                  <label className="conc-lim">
                    <span>Confiança ≥</span>
                    <select value={s.limite} onChange={(e) => s.setLimite(Number(e.target.value))} aria-label="Confiança mínima" data-testid="lote-limite">
                      {LIMITES_LOTE.map((n) => (
                        <option key={n} value={n}>
                          {n} %
                        </option>
                      ))}
                    </select>
                  </label>
                  <button className="btn primary" disabled={s.ocupado || (dados.data?.com_proposta ?? 0) === 0} onClick={() => s.setLote({ limite: s.limite })} data-testid="aceitar-limite">
                    <ListChecks className="ic" />
                    Aceitar sugestões ≥ {s.limite} %
                  </button>
                  <button className="btn ghost" onClick={() => s.setMarc(linhas.filter((l) => l.situacao === "pendente" && l.proposta).map((l) => l.id))} data-testid="marcar-propostas">
                    Marcar as com proposta
                  </button>
                </>
              ) : (
                <>
                  <b data-testid="lote-selecionadas">
                    {s.marcadas.length} selecionada{s.marcadas.length > 1 ? "s" : ""}
                  </b>
                  <button className="btn primary" disabled={s.ocupado} onClick={() => s.setLote({ linha_ids: s.marcadas })} data-testid="aceitar-selecionadas">
                    <CheckCircle className="ic" />
                    Aceitar selecionadas
                  </button>
                  {s.marcadas.length === 1 && (
                    <>
                      <button
                        className="btn"
                        disabled={s.ocupado}
                        onClick={() => {
                          s.setSel(s.marcadas[0]);
                          s.setDividir(true);
                        }}
                        data-testid="dividir-selecionada"
                      >
                        <GitFork className="ic" />
                        Dividir
                      </button>
                      <button className="btn" disabled={s.ocupado} onClick={() => s.setRegraDe(linhas.find((l) => l.id === s.marcadas[0]) ?? null)} data-testid="regra-da-selecionada">
                        Criar regra
                      </button>
                    </>
                  )}
                  <button className="btn ghost" onClick={() => s.setMarc([])} data-testid="limpar-selecao">
                    Limpar
                  </button>
                </>
              )}
            </div>
          )}
          <label className="conc-busca">
            <MagnifyingGlass className="ic" />
            <ComMicrofone aoTexto={s.setQ}>
              <input placeholder="Buscar por texto, documento ou valor" value={s.q} onChange={(e) => s.setQ(e.target.value)} aria-label="Buscar nas linhas" />
            </ComMicrofone>
          </label>
          {linhas.length === 0 && (
            <p className="muted" style={{ padding: "16px 4px" }}>
              {s.filtro === "pendente" && !s.q ? "Nenhuma linha pendente. Tudo foi conferido." : "Nenhuma linha com esse filtro."}
            </p>
          )}
          {linhas.map((l) => (
            <div key={l.id} className={`linha-wrap ${s.podeBaixar && l.situacao === "pendente" ? "com-sel" : ""}`}>
              {s.podeBaixar && l.situacao === "pendente" && (
                <label className="linha-sel" title="Marcar para o lote">
                  <input type="checkbox" checked={s.marc.includes(l.id)} onChange={() => s.alterna(l.id)} aria-label={`Marcar ${l.descricao || "linha"} para o lote`} data-testid="linha-marcar" />
                </label>
              )}
              <button className={`linha-ext ${l.id === atual?.id ? "cur" : ""} ${l.situacao !== "pendente" ? "done" : ""}`} onClick={() => s.setSel(l.id)} data-testid="linha-ext" aria-current={l.id === atual?.id}>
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
                    <b>{b.origem === "limite" ? `Sugestões ≥ ${b.limite} %` : b.origem === "importacao" ? "Regras automáticas na importação" : "Linhas selecionadas"}</b>
                    <small>
                      {b.linhas} {plural(b.linhas, "linha", "linhas")} · {brl(b.total)} · {resumoMovimento(b.criados, b.baixados, false)} · {b.criado_por} em {fmtDataHoraCurta(b.criado_em)}
                      {b.desfeito_em ? " · desfeito" : b.restantes < b.linhas ? ` · ${b.restantes} ${plural(b.restantes, "ainda conciliada", "ainda conciliadas")}` : ""}
                    </small>
                  </span>
                  {s.podeBaixar && !b.desfeito_em && b.restantes > 0 && (
                    <button className="btn" disabled={s.ocupado} onClick={() => void s.desfazerLote(b)} data-testid="desfazer-lote">
                      <ArrowCounterClockwise className="ic" />
                      Desfazer lote
                    </button>
                  )}
                </div>
              ))}
            </details>
          )}
          {total > POR_PAGINA_CONFERIR && (
            <div className="actions" style={{ justifyContent: "space-between", padding: "6px 0" }}>
              <BotoesPagina
                pagina={s.page}
                total={total}
                tamanho={POR_PAGINA_CONFERIR}
                paginar={s.setPage}
                botaoClasse="btn ghost"
                meio={
                  <span className="muted">
                    Página {s.page} de {totalPaginas(total, POR_PAGINA_CONFERIR)}
                  </span>
                }
              />
            </div>
          )}
        </div>
        <div className="conc-col">
          {atual ? (
            <Detalhe
              l={atual}
              podeBaixar={s.podeBaixar}
              ocupado={s.ocupado}
              onConciliar={(c) => void s.conciliar(atual, c)}
              onOutro={() => s.setOutro(true)}
              onCriar={() => s.setCriar(true)}
              onIgnorar={() => void s.ignorar(atual)}
              onDesfazer={() => void s.desfazer(atual)}
              onAceitar={() => void s.aceitarProposta(atual)}
              onDividir={() => s.setDividir(true)}
              onRegra={() => s.setRegraDe(atual)}
            />
          ) : (
            <Empty title="Nenhum item para conferir aqui" text="Selecione outro filtro para ver as demais linhas." />
          )}
        </div>
      </div>
      {s.outro && atual && (
        <OutroLancamento
          extrato={id}
          l={atual}
          abertura={s.outroAb}
          onClose={() => s.setOutro(false)}
          onEscolher={(c) => {
            s.setOutro(false);
            void s.conciliar(atual, c);
          }}
        />
      )}
      {s.criar && atual && (
        <CriarDaLinha
          extrato={id}
          l={atual}
          abertura={s.criarAb}
          onClose={() => s.setCriar(false)}
          onDone={() => {
            s.setCriar(false);
            toast("Lançamento criado e baixado com a data do banco");
            s.refresh();
          }}
        />
      )}
      {s.lote && (
        <LoteModal
          extrato={id}
          pedido={s.lote}
          abertura={s.loteAb}
          onClose={() => s.setLote(null)}
          onDone={(r) => {
            s.setLote(null);
            s.setMarc([]);
            toast(`${r.conciliadas} ${plural(r.conciliadas, "linha conciliada", "linhas conciliadas")}: ${resumoMovimento(r.criados, r.baixados)}${r.falhas > 0 ? `; ${r.falhas} não incluídas` : ""}`);
            s.refresh();
          }}
        />
      )}
      {s.dividir && atual && (
        <DividirLinha
          extrato={id}
          l={atual}
          abertura={s.dividirAb}
          onClose={() => s.setDividir(false)}
          onDone={() => {
            s.setDividir(false);
            s.setMarc([]);
            toast("Linha conciliada com os lançamentos selecionados");
            s.refresh();
          }}
        />
      )}
      {s.regraDe && (
        <RegraModal
          inicial={regraInicialDaLinha(s.regraDe)}
          origemId={s.regraDe.id}
          abertura={s.regraDeAb}
          nota={`Criada a partir da linha ${s.regraDe.descricao} do extrato.`}
          onClose={() => s.setRegraDe(null)}
          onSaved={() => {
            s.setRegraDe(null);
            toast("Regra salva: já se aplica às próximas propostas");
            s.refresh();
          }}
        />
      )}
      {s.importar && <ImportarExtratoModal onClose={() => s.setImportar(false)} abertura={s.importarAb} escopo={`conferir:${id}`} />}
      {s.node}
      {s.gerenteNode}
    </>
  );
}

function Detalhe({
  l,
  podeBaixar,
  ocupado,
  onConciliar,
  onOutro,
  onCriar,
  onIgnorar,
  onDesfazer,
  onAceitar,
  onDividir,
  onRegra,
}: {
  l: LinhaExtrato;
  podeBaixar: boolean;
  ocupado: boolean;
  onConciliar: (c: CandidatoConc) => void;
  onOutro: () => void;
  onCriar: () => void;
  onIgnorar: () => void;
  onDesfazer: () => void;
  onAceitar: () => void;
  onDividir: () => void;
  onRegra: () => void;
}) {
  const tipo = tipoDaLinha(l);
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
          <p className="muted" style={{ fontSize: 12.5 }}>
            Esta linha liquidou {l.itens.length} lançamentos. Desfazer estorna a baixa de cada um.
          </p>
        </>
      )}
      {l.situacao === "conciliada" && l.lancamento && !l.agrupada && (
        <>
          <CartaoCandidato
            c={{ ...l.lancamento, regra: l.regra as CandidatoConc["regra"], pontos: 0 }}
            destaque
            extra={
              <Link to={`${ROTA[l.lancamento.tipo]}/$id`} params={{ id: l.lancamento.lancamento_id }}>
                Abrir
              </Link>
            }
          />
          <p className="muted" style={{ fontSize: 12.5 }}>
            {l.regra && `Regra: ${REGRA_CONC[l.regra] ?? l.regra}${l.regra_nome ? ` “${l.regra_nome}”` : ""}. `}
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
                <button className="btn primary" disabled={ocupado} onClick={() => onConciliar(l.sugestao as CandidatoConc)} data-testid="conciliar">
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
      <div className="saldo-note">
        Ao conciliar, a baixa usa a <b>data do banco</b> e a conta deste extrato. Juros e tarifas cobrados pelo banco constam como linhas próprias do extrato.
      </div>
    </div>
  );
}

function CartaoProposta({ p }: { p: NonNullable<LinhaExtrato["proposta"]> }) {
  if (p.acao === "baixar" && p.candidato)
    return (
      <>
        <CartaoCandidato c={{ ...p.candidato, pontos: p.pontos }} destaque />
        <p className="muted" style={{ fontSize: 12.5 }} data-testid="proposta-origem">
          {ORIGEM_PROPOSTA[p.origem]}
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

function LoteModal({ extrato, pedido, abertura, onClose, onDone }: { extrato: string; pedido: PedidoLote; abertura: number; onClose: () => void; onDone: (r: ResultadoLote) => void }) {
  const s = useLoteModal(extrato, pedido, abertura, onDone);
  const fechar = () => {
    if (s.gravando) return;
    s.descartar();
    onClose();
  };
  return (
    <>
      <Modal
        open
        onClose={fechar}
        title={s.falhas.length > 0 ? "Não foi possível conciliar" : `Aceitar ${s.ok} ${s.ok === 1 ? "linha" : "linhas"}?`}
        footer={
          <>
            <button className="btn ghost" onClick={fechar} disabled={s.gravando} data-testid="lote-cancelar">
              {s.falhas.length > 0 ? "Voltar" : "Cancelar"}
            </button>
            {s.falhas.some((i) => i.pede_codigo_gerente) && (
              <button className="btn primary" onClick={() => s.setPedindo({})} disabled={s.rodando} data-testid="lote-liberar">
                Liberar com código do gerente
              </button>
            )}
            {s.falhas.length > 0 && s.ok > 0 && (
              <Button type="button" onClick={() => void s.aceitar(true)} carregando={s.rodando} data-testid="lote-so-validas">
                Conciliar só as {s.ok} sem erro
              </Button>
            )}
            {s.falhas.length === 0 && (
              <Button type="button" className="primary" onClick={() => void s.aceitar(false)} carregando={s.rodando} disabled={!s.prev || s.ok === 0} data-testid="lote-confirmar">
                Aceitar {s.ok}
              </Button>
            )}
          </>
        }
      >
        <span ref={s.guarda} hidden />
        {s.erro && <div className="conc-aviso warn">{s.erro}</div>}
        {!s.prev && !s.erro && <Spinner />}
        {s.prev && s.falhas.length === 0 && (
          <div data-testid="lote-resumo">
            <p style={{ margin: "0 0 8px", color: "var(--text-2)" }}>
              {s.ok === 0 ? "Nenhuma linha pendente passa deste critério." : <>Serão conciliadas {s.partes.join(", ")}. Depois, é possível desfazer o lote de uma só vez.</>}
            </p>
            {s.ok > 0 && (
              <p style={{ margin: 0 }}>
                <b>Total movimentado: {brl(s.prev.total)}</b> ({resumoMovimento(s.prev.criados, s.prev.baixados)}).
              </p>
            )}
            {s.prev.criados > 0 && (
              <p style={{ margin: "8px 0 0", color: "var(--text-2)" }} data-testid="lote-aviso-criar">
                Regras de criar lançamento geram lançamentos novos, já baixados. Esta é uma simulação: nada foi salvo ainda.
              </p>
            )}
          </div>
        )}
        {s.prev && s.falhas.length > 0 && (
          <div data-testid="lote-falhas">
            <p style={{ margin: "0 0 8px", color: "var(--text-2)" }}>
              {s.falhas.length} {s.falhas.length === 1 ? "linha não pôde" : "linhas não puderam"} ser conciliada{s.falhas.length === 1 ? "" : "s"}. Por padrão, o lote é integral: nada foi salvo.
            </p>
            {s.falhas.map((i) => (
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
      <CodigoGerenteModal aberto={!!s.pedindo} titulo="Liberação do gerente" texto="Há pagamentos acima do seu teto do dia." acao="Liberar" erro={s.pedindo?.erro} aoFechar={() => s.setPedindo(null)} aoConfirmar={s.liberar} />
    </>
  );
}

function DividirLinha({ extrato, l, abertura, onClose, onDone }: { extrato: string; l: LinhaExtrato; abertura: number; onClose: () => void; onDone: () => void }) {
  const [q, setQ] = useEstadoDaTela(`dividir:${extrato}:${l.id}:ab:${abertura}:q`, "");
  const lista = useCandidatosDividirQuery(extrato, l.id, q);
  const cands = lista.data ?? [];
  const s = useDividirLinha(extrato, l, cands, abertura, onDone);
  const fechar = () => {
    setQ("");
    s.limpar();
    onClose();
  };
  return (
    <Modal
      open
      onClose={fechar}
      title={s.esc.length >= 2 ? `Conciliar ${s.esc.length} lançamentos com 1 linha` : "Dividir a linha em vários lançamentos"}
      wide
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          <button className="btn primary" disabled={!s.fecha || s.salvando} onClick={() => void s.confirmar()} data-testid="dividir-confirmar">
            Conciliar {s.esc.length >= 2 ? `os ${s.esc.length}` : ""}
          </button>
        </>
      }
    >
      {s.gerenteNode}
      <div className="conc-linha">
        <b>{l.descricao}</b>
        <span>
          {dataBRd(l.data)} · <Valor v={l.valor} />
        </span>
      </div>
      <p style={{ margin: "0 0 10px", color: "var(--text-2)" }}>
        Marque os lançamentos {tipoDaLinha(l) === "receber" ? "a receber" : "a pagar"} em aberto liquidados por esta linha (a maquininha paga várias vendas em um único crédito). A soma precisa corresponder ao valor do banco.
      </p>
      <label className="conc-busca">
        <MagnifyingGlass className="ic" />
        <ComMicrofone aoTexto={setQ}>
          <input placeholder="Descrição, nome ou nº do lançamento" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Buscar lançamento" data-testid="dividir-busca" />
        </ComMicrofone>
      </label>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista q={lista} oque="os lançamentos" vazio={cands.length === 0 ? <p className="muted">Nenhum lançamento em aberto encontrado.</p> : null}>
        <div className="dividir-lista">
          {cands.map((c) => (
            <label className="dividir-item" key={c.lancamento_id} data-testid="dividir-item">
              <input type="checkbox" checked={s.esc.includes(c.lancamento_id)} onChange={() => s.alternar(c.lancamento_id)} />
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
          <Input inputMode="decimal" value={s.tol} onChange={(e) => s.setTol(e.target.value)} placeholder="0,00" data-testid="dividir-tolerancia" />
        </Field>
      </div>
      <div className={`conc-aviso ${s.esc.length >= 2 && !s.fecha ? "warn" : "ok"}`} style={{ marginTop: 10 }} data-testid="dividir-soma">
        Soma dos lançamentos <b>{brl(s.soma)}</b> {s.fecha ? "=" : "≠"} linha do banco <b>{brl(s.alvo)}</b>. Diferença: {brl(Math.abs(s.dif))}
        {s.esc.length >= 2 && !s.fecha && (s.tolN > 0 ? ", acima da tolerância." : ".")}
      </div>
      {s.erro && <div className="conc-aviso warn">{s.erro}</div>}
      {s.confirmacao}
    </Modal>
  );
}

function OutroLancamento({ extrato, l, abertura, onClose, onEscolher }: { extrato: string; l: LinhaExtrato; abertura: number; onClose: () => void; onEscolher: (c: CandidatoConc) => void }) {
  const [q, setQ] = useEstadoDaTela(`outro:${extrato}:${l.id}:ab:${abertura}:q`, "");
  const lista = useCandidatosLinhaQuery(extrato, l.id, q);
  const valor = Math.abs(parseNum(l.valor));
  return (
    <Modal open onClose={onClose} title="Selecionar outro lançamento" wide>
      <p style={{ margin: "0 0 10px", color: "var(--text-2)" }}>
        Lançamentos {tipoDaLinha(l) === "receber" ? "a receber" : "a pagar"} em aberto, ou baixados nesta conta e ainda sem linha do banco, do valor mais próximo de {brl(valor)}.
      </p>
      <label className="conc-busca">
        <MagnifyingGlass className="ic" />
        <ComMicrofone aoTexto={setQ}>
          <input placeholder="Descrição, nome ou nº do lançamento" value={q} onChange={(e) => setQ(e.target.value)} aria-label="Buscar lançamento" data-testid="candidato-busca" />
        </ComMicrofone>
      </label>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista q={lista} oque="os lançamentos" vazio={(lista.data ?? []).length === 0 ? <p className="muted">Nenhum lançamento encontrado.</p> : null}>
        {(lista.data ?? []).map((c) => {
          const diferente = Math.abs(parseNum(c.valor) - valor) > 0.004;
          const nao = !c.baixa_id && parseNum(c.saldo) < valor;
          return (
            <div className="cand-opcao" key={`${c.lancamento_id}-${c.baixa_id ?? ""}`}>
              <CartaoCandidato c={c} extra={<span className={diferente ? "fin-neg" : ""}>{brl(c.valor)}</span>} />
              <button
                className="btn"
                disabled={nao || (!!c.baixa_id && diferente)}
                onClick={() => onEscolher(c)}
                title={nao ? PASSA_DO_SALDO : undefined}
                aria-describedby={nao ? `usar-candidato-motivo-${c.lancamento_id}-${c.baixa_id ?? ""}` : undefined}
                data-testid="usar-candidato"
              >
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

function CriarDaLinha({ extrato, l, abertura, onClose, onDone }: { extrato: string; l: LinhaExtrato; abertura: number; onClose: () => void; onDone: () => void }) {
  const plano = useFinPlano();
  const formas = useFinFormas();
  const centros = useCentros();
  const s = useCriarDaLinha(extrato, l, plano.data, formas.data, abertura, onDone);
  const fechar = () => {
    s.limpar();
    onClose();
  };
  return (
    <Modal
      open
      onClose={fechar}
      title={s.tipo === "pagar" ? "Criar pagamento a partir da linha" : "Criar recebimento a partir da linha"}
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={() => void s.salvar()} disabled={s.salvando || !s.planoId || !s.formaId} data-testid="criar-confirmar">
            Criar e baixar
          </button>
        </>
      }
    >
      {s.gerenteNode}
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
        {brl(Math.abs(parseNum(l.valor)))} em {dataBRd(l.data)}: o lançamento é criado já baixado, com a data do banco e a conta deste extrato.
      </p>
      {s.erros._ && <div className="note warn">{s.erros._}</div>}
      <ErroApoio consultas={[[plano, OQUE.plano], [formas, OQUE.formas], [centros, OQUE.centros]]} />
      <div className="fgrid g2">
        <Field label="Descrição" span={2} error={s.erros.descricao}>
          <Input value={s.f.descricao} onChange={(e) => s.set("descricao", e.target.value)} maxLength={200} />
        </Field>
        <Field label="Plano de contas" req error={s.erros.plano_conta_id}>
          <SelectBusca value={s.planoId} onChange={(e) => s.set("plano", e.target.value)} placeholder="Selecione" options={s.planos.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="criar-plano" />
        </Field>
        <Field label="Centro de custo" error={s.erros.centro_custo_id}>
          <Select value={s.f.centro} onChange={(e) => s.set("centro", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
        <Field label="Forma de pagamento" req error={s.erros.forma_pagamento_id}>
          <Select value={s.formaId} onChange={(e) => s.set("forma", e.target.value)} options={s.formasOk.map((x) => ({ value: x.id, label: x.nome }))} data-testid="criar-forma" />
        </Field>
        <Field label="Observação" span={2}>
          <Input value={s.f.obs} onChange={(e) => s.set("obs", e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}
