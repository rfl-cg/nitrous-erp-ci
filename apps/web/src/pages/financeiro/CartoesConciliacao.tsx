import type { Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, CreditCard, Gear, Link as LinkIcon, UploadSimple, Warning } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { createContext, lazy, useContext } from "react";
import { capitalizar } from "../../lib/datas";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, dataHoraBR, digits, plural } from "../../lib/format";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Button, Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { dataBRd, FinTabs, OQUE, useFinContas, useFinPlano } from "./comum";
import { BotoesPagina } from "../../ui/Paginacao";
import { PendenciasLink } from "./LinkMercadoPago";
import { PendenciasPoint } from "./MaquininhaPoint";
import { ComMicrofone } from "../../ui/Microfone";
import { SelectBusca } from "../../ui/SelectBusca";
import {
  ADQS,
  COMO_CASAMENTO,
  METODO_CARTAO,
  numeroCartao,
  SITUACAO_PARCELA,
  useCartoesAdquirentes,
  useCartoesArquivosQuery,
  useCartoesCandidatosQuery,
  useCartoesConfigQuery,
  useEncerrarPedidoSemDados,
  useCartoesLinhasRepasseQuery,
  useCartoesPaginaEstado,
  useCartoesParcelasQuery,
  useCartoesRepassesQuery,
  useCartoesResumoQuery,
  useConciliarRepasseAcao,
  useConfigCartoes,
  useImportarCartoes,
  useVincularParcelaAcao,
  type Adq,
  type ParcelaAdq,
  type RepasseAdq,
} from "./cartoes-conciliacao-regras";

const CartoesConciliacaoCelular = lazy(() => import("./celular/CartoesConciliacaoCelular"));

// CON-01: conciliação de cartões (Stone, Cielo, Rede, Getnet e PagSeguro). Importa o arquivo da adquirente (ou busca pela API da Central), casa cada parcela com a conta a
// receber de cartão, mostra a taxa cobrada contra a esperada e casa o repasse com a linha do extrato do banco, baixando as contas a
// receber com a taxa como despesa. O casamento com o extrato é o mesmo da Conciliação bancária (propostas e lote da OE-14).

const AdqCtx = createContext<Adq>(ADQS[0]);
const useAdq = () => useContext(AdqCtx);

export function CartoesConciliacao() {
  return <VistaPorModo celular={<CartoesConciliacaoCelular />} mesa={<CartoesConciliacaoMesa />} />;
}

function CartoesConciliacaoMesa() {
  const { adq, setAdqId, opcoes } = useCartoesAdquirentes();
  // key: ao trocar de adquirente a tela recomeça (filtros, páginas e abas não valem para a outra)
  return (
    <AdqCtx.Provider value={adq}>
      <CartoesPagina key={adq.id} onTrocar={setAdqId} opcoes={opcoes} />
    </AdqCtx.Provider>
  );
}

function CartoesPagina({ onTrocar, opcoes }: { onTrocar: (id: string) => void; opcoes: Adq[] }) {
  const adq = useAdq();
  const { id: ADQ, nome: ADQ_NOME, semArquivo } = adq;
  const s = useCartoesPaginaEstado(adq);
  const resumo = useCartoesResumoQuery(ADQ);
  const cfg = useCartoesConfigQuery(ADQ);
  const parcelas = useCartoesParcelasQuery(s.filtroP, s.aba === "parcelas");
  const repasses = useCartoesRepassesQuery(ADQ, s.fRep, s.pageR, s.registrosPorPagina, s.aba === "repasses");
  const arquivos = useCartoesArquivosQuery(ADQ, s.aba === "arquivos");
  const r = resumo.data;
  const c = cfg.data;
  useEncerrarPedidoSemDados(cfg.isError && !c, s.config, () => s.setConfig(false));
  const cartoes = s.montarCartoes(r);

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Conciliação de cartões</h1>
        </div>
        <div className="actions">
          <Select value={ADQ} onChange={(e) => onTrocar(e.target.value)} options={opcoes.map((a) => ({ value: a.id, label: a.nome }))} aria-label="Adquirente" data-testid="cartoes-adquirente" />
          {c?.conectada && s.podeAcao && (
            <Button onClick={() => void s.sincronizar()} carregando={s.ocupSync} data-testid="cartoes-sincronizar">
              <ArrowsClockwise className="ic" />
              Buscar na {ADQ_NOME}
            </Button>
          )}
          {s.podeAcao && (
            <Button className="ghost" onClick={() => s.setConfig(true)} carregando={s.config && !c && cfg.isFetching} data-testid="cartoes-config" aria-label="Configurar a conciliação de cartões">
              <Gear className="ic" />
              Configurar
            </Button>
          )}
          {s.podeAcao && !semArquivo && (
            <Button className="primary" onClick={() => s.setImportar(true)} data-testid="cartoes-importar">
              <UploadSimple className="ic" />
              Importar arquivo
            </Button>
          )}
        </div>
      </div>
      <FinTabs />
      <PendenciasPoint />
      <PendenciasLink />
      <div className="fin-banner reveal">
        <CreditCard className="ic" />
        <div>
          <b>{semArquivo ? "Vendas da maquininha Point:" : `Arquivo de conciliação da ${ADQ_NOME}, uma única vez:`}</b>{" "}
          {semArquivo ? "cada cobrança aprovada é registrada automaticamente, já vinculada à conta a receber; o repasse é conciliado com o extrato." : "o Nitrous concilia cada parcela com a conta a receber de cartão, confere a taxa e concilia o repasse com o extrato do banco."}{" "}
          {!c?.conectada && !semArquivo && (
            <>
              Para a busca diária automática, conecte a {ADQ_NOME} na <Link to="/configuracoes/integracoes">Central de integrações</Link>.
            </>
          )}{" "}
          Já importa o extrato do banco em <Link to="/financeiro/conciliacao">Conciliação bancária</Link>.
        </div>
      </div>
      {c && !c.conta_bancaria_id && s.podeAcao && (
        <div className="note warn" role="status" data-testid="cartoes-sem-conta">
          <Warning className="ic" />
          <div>
            Selecione a conta bancária onde a {ADQ_NOME} deposita para conciliar os repasses com o extrato.{" "}
            <button className="link" onClick={() => s.setConfig(true)}>
              Configurar agora
            </button>
          </div>
        </div>
      )}
      {/* UX-26: sem o resumo os cartões sumiam calados; sem a configuração, «Configurar» não abria e a conexão parecia desligada */}
      <ErroOpcoes q={resumo} oque="o resumo da conciliação de cartões" />
      <ErroOpcoes q={cfg} oque="a configuração da conciliação de cartões" />
      <div className="fin-cards reveal" data-testid="cartoes-resumo">
        {resumo.isLoading && <Spinner />}
        {cartoes.map((x) => (
          <button key={x.chave} className={`fin-card ${x.cor} ${x.on ? "on" : ""}`} onClick={x.ao} aria-pressed={x.on} data-testid={`cartoes-card-${x.chave}`}>
            <div className="tx">
              <span>{x.rotulo}</span>
              <b className="num">{x.valor}</b>
              <small>{x.nota}</small>
            </div>
          </button>
        ))}
      </div>
      <Tabs
        className="reveal"
        value={s.aba}
        onChange={s.setAba}
        items={[
          { value: "parcelas", label: "Parcelas" },
          { value: "repasses", label: "Repasses", count: r?.repasses_pendentes_qtd || undefined },
          { value: "arquivos", label: "Arquivos importados" },
        ]}
      />
      {s.aba === "parcelas" && (
        <>
          <section className="fin-busca reveal">
            <div className="fgrid g4">
              <Field label="Situação">
                <Select
                  value={s.fSituacao}
                  onChange={(e) => s.setFSituacao(e.target.value)}
                  placeholder="Todas"
                  options={Object.entries(SITUACAO_PARCELA).map(([value, x]) => ({ value, label: x.rotulo }))}
                  data-testid="cartoes-f-situacao"
                />
              </Field>
              <Field label="Conta a receber">
                <Select value={s.fConta} onChange={(e) => s.setFConta(e.target.value)} placeholder="Todas" options={[{ value: "casada", label: "Conciliada" }, { value: "sem_conta", label: "Sem conta" }]} />
              </Field>
              <Field label="Conciliação">
                <Select value={s.fConc} onChange={(e) => s.setFConc(e.target.value)} placeholder="Todas" options={[{ value: "pendente", label: "Sem baixa" }, { value: "conciliada", label: "Baixada pelo repasse" }]} />
              </Field>
              <Field como="div" label="NSU, autorização ou pedido">
                <ComMicrofone aoTexto={s.setFQ}>
                  <Input aria-label="NSU, autorização ou pedido" value={s.fQ} onChange={(e) => s.setFQ(e.target.value)} placeholder="Buscar" data-testid="cartoes-f-q" />
                </ComMicrofone>
              </Field>
              <Field label="Data de">
                <Input type="date" value={s.fDe} onChange={(e) => s.setFDe(e.target.value)} />
              </Field>
              <Field label="até">
                <Input type="date" value={s.fAte} onChange={(e) => s.setFAte(e.target.value)} />
              </Field>
              <Field label="Só taxa divergente">
                <Switch checked={s.fDiv} onChange={s.setFDiv} label="Só taxa divergente" />
              </Field>
            </div>
          </section>
          <AvisoAtualizar q={parcelas} />
          {estadoDaLista(parcelas, false) === "erro" ? (
            <ErroCarregar q={parcelas} oque="as parcelas" />
          ) : (
            <TabelaParcelas
              dados={parcelas.data}
              carregando={parcelas.isLoading}
              page={s.pageP}
              setPage={s.setPageP}
              porPagina={s.registrosPorPagina}
              podeAcao={s.podeAcao}
              onVincular={s.setVincular}
              onImportar={() => s.setImportar(true)}
              onSoltar={(p) => void s.soltarParcela(p)}
              onRevisar={(p) => void s.revisarParcela(p)}
              ocupSoltar={s.ocupSoltar}
              ocupRevisar={s.ocupRevisar}
            />
          )}
        </>
      )}
      {s.aba === "repasses" && (
        <>
          <section className="fin-busca reveal">
            <div className="fgrid g4">
              <Field label="Situação">
                <Select value={s.fRep} onChange={(e) => s.setFRep(e.target.value)} placeholder="Todos" options={[{ value: "pendente", label: "Sem extrato" }, { value: "conciliado", label: "Conciliados" }]} data-testid="cartoes-f-repasse" />
              </Field>
            </div>
            {s.podeAcao && (
              <div className="acts">
                <Button onClick={() => void s.reprocessar()} carregando={s.ocupReproc} data-testid="cartoes-reprocessar">
                  Conciliar novamente com as contas
                </Button>
                <Button className="primary" onClick={() => void s.conciliarTodos()} carregando={s.ocupLote} data-testid="cartoes-conciliar-todos">
                  Conciliar todos os prontos
                </Button>
              </div>
            )}
          </section>
          <AvisoAtualizar q={repasses} />
          {estadoDaLista(repasses, false) === "erro" ? (
            <ErroCarregar q={repasses} oque="os repasses" />
          ) : (
            <TabelaRepasses dados={repasses.data} carregando={repasses.isLoading} page={s.pageR} setPage={s.setPageR} porPagina={s.registrosPorPagina} podeAcao={s.podeAcao} onConciliar={s.setConciliar} />
          )}
        </>
      )}
      {s.aba === "arquivos" && (
        <CorpoDaLista
          q={arquivos}
          oque="os arquivos"
          vazio={!arquivos.data?.length ? <Empty icon={<UploadSimple className="ic" />} title="Nenhum arquivo importado" text={`Importe o arquivo de conciliação da ${ADQ_NOME} para começar.`} /> : null}
        >
          <TabelaResponsiva
            rotulo="Arquivos importados"
            className="table-wrap reveal"
            colunas={[
              { id: "ref", label: "Dia", prioridade: 1 },
              { id: "nome", label: "Arquivo", prioridade: 1 },
              { id: "vendas", label: "Vendas", prioridade: 2 },
              { id: "novas", label: "Novas", prioridade: 2 },
              { id: "rep", label: "Repasses", prioridade: 3 },
              { id: "quem", label: "Importado", prioridade: 2 },
            ]}
          >
            <table data-testid="cartoes-arquivos">
              <thead>
                <tr>
                  <th>Dia</th>
                  <th>Arquivo</th>
                  <th className="r">Vendas</th>
                  <th className="r">Novas</th>
                  <th className="r">Repasses</th>
                  <th>Importado</th>
                </tr>
              </thead>
              <tbody>
                {(arquivos.data ?? []).map((a) => (
                  <tr key={a.id}>
                    <td className="num">{dataBRd(a.data_referencia)}</td>
                    <td>
                      <div className="cell-name">
                        <b>{a.nome}</b>
                        <small>{a.origem === "api" ? `Pela API da ${ADQ_NOME}` : "Arquivo enviado"}</small>
                      </div>
                    </td>
                    <td className="r num">{a.transacoes}</td>
                    <td className="r num">{a.novas}</td>
                    <td className="r num">{a.pagamentos}</td>
                    <td>
                      <div className="cell-name">
                        <b>{a.importado_por}</b>
                        <small>{dataHoraBR(a.criado_em)}</small>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </CorpoDaLista>
      )}
      {s.importar && <ImportarModal abertura={s.importarAb} onClose={() => s.setImportar(false)} onFeito={s.invalidar} />}
      {s.config && c && <ConfigModal inicial={c} abertura={s.configAb} onClose={() => s.setConfig(false)} onFeito={s.invalidar} />}
      {s.vincular && <VincularModal parcela={s.vincular} abertura={s.vincularAb} onClose={() => s.setVincular(null)} onFeito={s.invalidar} />}
      {s.conciliar && <ConciliarModal repasse={s.conciliar} onClose={() => s.setConciliar(null)} onFeito={s.invalidar} />}
    </>
  );
}

function Rodape({ total, page, setPage, porPagina }: { total: number; page: number; setPage: (n: number) => void; porPagina: number }) {
  return (
    <div className="tbl-foot">
      <span>Registros · {total} no total</span>
      <div className="actions">
        <BotoesPagina pagina={page} total={total} tamanho={porPagina} paginar={setPage} botaoClasse="btn ghost" meio={<span>Página {page}</span>} />
      </div>
    </div>
  );
}

function TabelaParcelas({
  dados,
  carregando,
  page,
  setPage,
  porPagina,
  podeAcao,
  onVincular,
  onImportar,
  onSoltar,
  onRevisar,
  ocupSoltar,
  ocupRevisar,
}: {
  dados?: Schemas["PaginaParcelasAdquirente"];
  carregando: boolean;
  page: number;
  setPage: (n: number) => void;
  porPagina: number;
  podeAcao: boolean;
  onVincular: (p: ParcelaAdq) => void;
  onImportar: () => void;
  onSoltar: (p: ParcelaAdq) => void;
  onRevisar: (p: ParcelaAdq) => void;
  ocupSoltar: boolean;
  ocupRevisar: boolean;
}) {
  const { nome: ADQ_NOME, semArquivo } = useAdq();
  if (carregando) return <Spinner />;
  const itens = dados?.items ?? [];
  if (itens.length === 0)
    return (
      <Empty
        icon={<CreditCard className="ic" />}
        title="Nenhuma parcela encontrada"
        text={semArquivo ? "As vendas aparecem quando uma cobrança na maquininha é aprovada." : `Importe o arquivo de conciliação da ${ADQ_NOME} (ou limpe os filtros) para ver as vendas, as taxas e os repasses.`}
        action={
          podeAcao && !semArquivo && (
            <button className="btn primary" onClick={onImportar}>
              <UploadSimple className="ic" />
              Importar arquivo
            </button>
          )
        }
      />
    );
  return (
    <>
      <TabelaResponsiva
        rotulo="Parcelas"
        className="table-wrap reveal"
        colunas={[
          { id: "venda", label: "Venda", prioridade: 1 },
          { id: "parcela", label: "Parcela", prioridade: 2 },
          { id: "bruto", label: "Bruto", prioridade: 2 },
          { id: "taxa", label: "Taxa", prioridade: 1 },
          { id: "liquido", label: "Líquido", prioridade: 1 },
          { id: "data", label: "Data", prioridade: 2 },
          { id: "situacao", label: "Situação", prioridade: 1 },
          { id: "conta", label: "Conta a receber", prioridade: 1 },
        ]}
      >
        <table data-testid="cartoes-parcelas">
          <thead>
            <tr>
              <th>Venda</th>
              <th>Parcela</th>
              <th className="r">Bruto</th>
              <th className="r">Taxa</th>
              <th className="r">Líquido</th>
              <th>Data</th>
              <th>Situação</th>
              <th>Conta a receber</th>
            </tr>
          </thead>
          <tbody>
            {itens.map((p, k) => {
              const s = SITUACAO_PARCELA[p.situacao] ?? { rotulo: p.situacao, cor: "sit-azul", tom: "info" as const };
              return (
                <tr key={p.id} style={{ ["--i" as string]: k }} data-testid="cartoes-linha-parcela" data-nsu={p.nsu}>
                  <td>
                    <div className="cell-name">
                      <b className="num">{p.nsu}</b>
                      <small>{[p.bandeira, METODO_CARTAO[p.metodo], p.autorizacao && `aut. ${p.autorizacao}`].filter(Boolean).join(" · ")}</small>
                    </div>
                  </td>
                  <td className="num">
                    {p.numero}/{p.num_parcelas}
                  </td>
                  <td className="r num">{brl(p.valor_bruto)}</td>
                  <td className="r num">
                    {brl(numeroCartao(p.taxa_mdr) + numeroCartao(p.taxa_antecipacao))}
                    <small className="muted" style={{ display: "block" }}>
                      {p.taxa_pct ? `${p.taxa_pct}%` : p.antecipada ? "antecipada" : ""}
                      {p.taxa_esperada_pct && ` (esp. ${p.taxa_esperada_pct}%)`}
                    </small>
                    {p.revisao && (
                      <span className="status sit-amarelo" data-testid="cartoes-revisar" title={p.revisao}>
                        Revisar: alterada
                      </span>
                    )}
                    {p.divergente && (
                      <span className="status sit-vermelho" data-testid="cartoes-divergente">
                        Taxa diferente
                      </span>
                    )}
                  </td>
                  <td className="r num">{brl(p.valor_liquido)}</td>
                  <td className="num">
                    {p.pago_em ? dataBRd(p.pago_em) : dataBRd(p.previsao)}
                    <small className="muted" style={{ display: "block" }}>
                      {p.pago_em ? "paga" : "prevista"}
                      {p.antecipada && " · antecipada"}
                    </small>
                  </td>
                  <td>
                    <span className={`status ${s.cor}`}>{s.rotulo}</span>
                    {p.conciliada && <small className="muted" style={{ display: "block" }}>baixada pelo repasse</small>}
                    {p.venda_situacao === "cancelada_parcial" && <small className="muted" style={{ display: "block" }}>cancelamento parcial</small>}
                  </td>
                  <td>
                    {p.lancamento_id ? (
                      <div className="cell-name">
                        <Link to="/financeiro/contas-a-receber/$id" params={{ id: p.lancamento_id }}>
                          <b>Conta {p.lancamento_numero}</b>
                        </Link>
                        <small>{COMO_CASAMENTO[p.casamento] ? `casada ${COMO_CASAMENTO[p.casamento]}` : ""}</small>
                        {podeAcao && p.revisao && (
                          <button className="link" disabled={ocupRevisar} onClick={() => onRevisar(p)} data-testid="cartoes-revisada">
                            Marcar como revisada
                          </button>
                        )}
                        {podeAcao && !p.conciliada && (
                          <button className="link" disabled={ocupSoltar} onClick={() => onSoltar(p)}>
                            Desvincular
                          </button>
                        )}
                      </div>
                    ) : p.situacao === "cancelada" ? (
                      <span className="muted">—</span>
                    ) : podeAcao ? (
                      <button className="btn" style={{ height: 28 }} onClick={() => onVincular(p)} data-testid="cartoes-vincular">
                        <LinkIcon className="ic" /> Vincular
                      </button>
                    ) : (
                      <span className="muted">Sem conta</span>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </TabelaResponsiva>
      <Rodape total={dados?.total ?? 0} page={page} setPage={setPage} porPagina={porPagina} />
    </>
  );
}

function TabelaRepasses({ dados, carregando, page, setPage, porPagina, podeAcao, onConciliar }: { dados?: Schemas["PaginaRepassesAdquirente"]; carregando: boolean; page: number; setPage: (n: number) => void; porPagina: number; podeAcao: boolean; onConciliar: (r: RepasseAdq) => void }) {
  const { nome: ADQ_NOME } = useAdq();
  if (carregando) return <Spinner />;
  const itens = dados?.items ?? [];
  if (itens.length === 0) return <Empty icon={<CreditCard className="ic" />} title="Nenhum repasse registrado" text={`Os repasses constam no arquivo de conciliação do dia do pagamento da ${ADQ_NOME}.`} />;
  return (
    <>
      <TabelaResponsiva
        rotulo="Repasses"
        className="table-wrap reveal"
        colunas={[
          { id: "data", label: "Data", prioridade: 1 },
          { id: "carteira", label: "Arranjo", prioridade: 2 },
          { id: "valor", label: "Valor", prioridade: 1 },
          { id: "parcelas", label: "Parcelas", prioridade: 3 },
          { id: "taxa", label: "Taxa", prioridade: 2 },
          { id: "situacao", label: "Situação", prioridade: 1 },
          { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
        ]}
      >
        <table data-testid="cartoes-repasses">
          <thead>
            <tr>
              <th>Data</th>
              <th>Arranjo</th>
              <th className="r">Valor</th>
              <th className="r">Parcelas</th>
              <th className="r">Taxa</th>
              <th>Situação</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {itens.map((x, k) => (
              <tr key={x.id} style={{ ["--i" as string]: k }} data-testid="cartoes-linha-repasse">
                <td className="num">{dataBRd(x.data)}</td>
                <td>{x.carteira || "—"}</td>
                <td className="r num">{brl(x.valor)}</td>
                <td className="r num">{x.parcelas || "—"}</td>
                <td className="r num">{x.parcelas ? brl(x.taxa) : "—"}</td>
                <td>
                  {x.conciliado ? (
                    <div className="cell-name">
                      <span className="status sit-verde">Conciliado</span>
                      {x.extrato_id && (
                        <Link to="/financeiro/conciliacao/$id" params={{ id: x.extrato_id }}>
                          <small>Ver o extrato</small>
                        </Link>
                      )}
                    </div>
                  ) : x.pronto ? (
                    <div className="cell-name">
                      <span className="status sit-amarelo">Pronto para conciliar</span>
                      <small>{x.linhas_candidatas ? `${x.linhas_candidatas} ${plural(x.linhas_candidatas, "linha", "linhas")} no extrato` : "importe o extrato do banco"}</small>
                    </div>
                  ) : (
                    <div className="cell-name">
                      <span className="status sit-vermelho">Com pendência</span>
                      <small data-testid="cartoes-bloqueio">{x.bloqueio}</small>
                    </div>
                  )}
                </td>
                <td>
                  <div className="row-act show">
                    {!x.conciliado && podeAcao && (
                      <button className="btn primary" style={{ height: 28 }} disabled={!x.pronto || x.linhas_candidatas === 0} onClick={() => onConciliar(x)} data-testid="cartoes-conciliar">
                        Conciliar
                      </button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </TabelaResponsiva>
      <Rodape total={dados?.total ?? 0} page={page} setPage={setPage} porPagina={porPagina} />
    </>
  );
}

function ImportarModal({ abertura, onClose, onFeito }: { abertura: number; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const adq = useAdq();
  const s = useImportarCartoes(adq, abertura, onFeito);
  const fechar = () => {
    s.limpar();
    onClose();
  };
  return (
    <Modal
      open
      onClose={fechar}
      title={`Importar arquivo da ${adq.nome}`}
      footer={
        s.resultado ? (
          <button className="btn primary" onClick={fechar}>
            Fechar
          </button>
        ) : (
          <>
            <button className="btn ghost" onClick={fechar}>
              Cancelar
            </button>
            <Button className="primary" onClick={() => void s.enviar()} carregando={s.enviando} disabled={!s.arquivo} data-testid="cartoes-enviar">
              Importar
            </Button>
          </>
        )
      }
    >
      {s.resultado ? (
        <div data-testid="cartoes-resultado">
          <p style={{ marginTop: 0 }}>
            <b>{s.resultado.mensagem}</b>
          </p>
          <dl className="conc-previa">
            <div>
              <dt>Vendas no arquivo</dt>
              <dd className="num">{s.resultado.transacoes}</dd>
            </div>
            <div>
              <dt>Parcelas</dt>
              <dd className="num">{s.resultado.parcelas}</dd>
            </div>
            <div>
              <dt>Conciliadas com conta a receber</dt>
              <dd className="num">{s.resultado.casadas_contas}</dd>
            </div>
            <div>
              <dt>Ainda sem conta a receber</dt>
              <dd className="num">{s.resultado.sem_conta}</dd>
            </div>
            <div>
              <dt>Taxa diferente da esperada</dt>
              <dd className="num">{s.resultado.divergentes}</dd>
            </div>
            <div>
              <dt>Repasses com linha no extrato</dt>
              <dd className="num">{s.resultado.pagamentos_com_linha}</dd>
            </div>
          </dl>
        </div>
      ) : (
        <>
          <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
            Arquivo de conciliação da {adq.nome} ({adq.formato}): {adq.origem}. Reimportar o mesmo arquivo não duplica nada.
          </p>
          <Field label="Arquivo" req>
            <input type="file" accept={adq.aceita || undefined} onChange={(e) => s.setArquivo(e.target.files?.[0] ?? null)} data-testid="cartoes-arquivo" />
          </Field>
          {s.erro && (
            <div className="note warn" role="alert" data-testid="cartoes-erro">
              <Warning className="ic" />
              <div>{s.erro}</div>
            </div>
          )}
        </>
      )}
    </Modal>
  );
}

function ConfigModal({ inicial, abertura, onClose, onFeito }: { inicial: Schemas["ConfigAdquirente"]; abertura: number; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const adq = useAdq();
  const contas = useFinContas();
  const plano = useFinPlano();
  const s = useConfigCartoes(adq, inicial, abertura, plano.data, onClose, onFeito);
  const fechar = () => {
    s.limpar();
    onClose();
  };
  return (
    <Modal
      open
      onClose={fechar}
      title={`Configurar a conciliação da ${adq.nome}`}
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          <Button className="primary" onClick={() => void s.salvar()} carregando={s.salvando} data-testid="cartoes-config-salvar">
            Salvar
          </Button>
        </>
      }
    >
      <ErroApoio consultas={[[contas, OQUE.contas], [plano, OQUE.plano]]} />
      <div className="fgrid g2">
        <Field label={`${capitalizar(inicial.rotulo_codigo)} desta loja`} error={s.erros.codigo_afiliacao} hint={`Vincula a loja aos arquivos e à conexão da ${adq.nome}. Cada código se aplica a uma loja.`}>
          <Input value={s.f.codigo} onChange={(e) => s.set("codigo", digits(e.target.value))} inputMode="numeric" data-testid="cartoes-cfg-codigo" />
        </Field>
        <Field label={`Conta bancária onde a ${adq.nome} deposita`} error={s.erros.conta_bancaria_id} hint="As linhas do extrato desta conta são conciliadas com os repasses.">
          <Select value={s.f.conta} onChange={(e) => s.set("conta", e.target.value)} placeholder="Nenhuma" options={(contas.data?.items ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))} data-testid="cartoes-cfg-conta" />
        </Field>
        <Field label="Conta do plano para a taxa" error={s.erros.plano_taxa_id} hint="A taxa da adquirente é lançada como despesa nesta conta, na baixa. Vazio = tarifas da DRE.">
          <SelectBusca value={s.f.planoTaxa} onChange={(e) => s.set("planoTaxa", e.target.value)} placeholder="Tarifas (padrão da DRE)" options={s.despesas.map((p) => ({ value: p.id, label: `${p.codigo} ${p.nome}` }))} data-testid="cartoes-cfg-plano" />
        </Field>
        <Field label="Taxa esperada no crédito (%)" error={s.erros.mdr_credito} hint="Quando a forma de pagamento não tem taxa própria. 0 = não conferir.">
          <Input kind="decimal" value={s.f.mdrC} onChange={(e) => s.set("mdrC", e.target.value)} data-testid="cartoes-cfg-mdr-credito" />
        </Field>
        <Field label="Taxa esperada no débito (%)" error={s.erros.mdr_debito}>
          <Input kind="decimal" value={s.f.mdrD} onChange={(e) => s.set("mdrD", e.target.value)} data-testid="cartoes-cfg-mdr-debito" />
        </Field>
        <Field label="Tolerância da taxa (pontos %)" error={s.erros.tolerancia_taxa} hint="Diferença aceita antes de marcar como divergente.">
          <Input kind="decimal" value={s.f.tolTaxa} onChange={(e) => s.set("tolTaxa", e.target.value)} />
        </Field>
        <Field label="Tolerância de valor (R$)" error={s.erros.tolerancia_valor} hint="Na conciliação da parcela com a conta a receber e do repasse com o extrato.">
          <Input kind="moeda" value={s.f.tolValor} onChange={(e) => s.set("tolValor", e.target.value)} />
        </Field>
        <Field label="Tolerância de dias" error={s.erros.tolerancia_dias} hint="Entre a data prevista e o vencimento da conta, e entre o repasse e o extrato.">
          <Input kind="inteiro" value={s.f.dias} onChange={(e) => s.set("dias", e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}

function VincularModal({ parcela, abertura, onClose, onFeito }: { parcela: ParcelaAdq; abertura: number; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const s = useVincularParcelaAcao(parcela, abertura, onClose, onFeito);
  const cand = useCartoesCandidatosQuery(parcela.id, s.q);
  return (
    <Modal open onClose={onClose} title={`Vincular a venda ${parcela.nsu} (${parcela.numero}/${parcela.num_parcelas})`} footer={<button className="btn ghost" onClick={onClose}>Fechar</button>}>
      <p style={{ margin: "0 0 10px", color: "var(--text-2)" }}>
        Parcela de {brl(parcela.valor_bruto)} · {parcela.pago_em ? `paga em ${dataBRd(parcela.pago_em)}` : `prevista para ${dataBRd(parcela.previsao)}`}. Contas a receber de cartão em aberto, da mais próxima à mais distante:
      </p>
      <Field label="Buscar">
        <Input value={s.q} onChange={(e) => s.setQ(e.target.value)} placeholder="Descrição ou nº da conta" />
      </Field>
      <AvisoAtualizar q={cand} />
      <CorpoDaLista
        q={cand}
        oque="as contas a receber"
        vazio={!cand.data?.length ? <Empty title="Nenhuma conta a receber de cartão em aberto" text="Cadastre a venda no cartão em Contas a receber e volte aqui." /> : null}
      >
        <ul className="lista-simples" data-testid="cartoes-candidatos">
          {(cand.data ?? []).map((x) => (
            <li key={x.lancamento_id} style={{ display: "flex", gap: 10, alignItems: "center", justifyContent: "space-between", padding: "8px 0", borderBottom: "1px solid var(--border)" }}>
              <div className="cell-name">
                <b>
                  Conta {x.numero} · {x.descricao}
                </b>
                <small>
                  {x.forma} · parcela {x.parcela}/{x.parcelas} · vence {dataBRd(x.vencimento)} · saldo {brl(x.saldo)}
                </small>
              </div>
              <button className="btn" disabled={s.ocupado} onClick={() => void s.vincular(x.lancamento_id)} data-testid="cartoes-escolher-conta">
                Vincular
              </button>
            </li>
          ))}
        </ul>
      </CorpoDaLista>
    </Modal>
  );
}

function ConciliarModal({ repasse, onClose, onFeito }: { repasse: RepasseAdq; onClose: () => void; onFeito: () => Promise<unknown> }) {
  const s = useConciliarRepasseAcao(repasse, onClose, onFeito);
  const linhas = useCartoesLinhasRepasseQuery(repasse.id);
  return (
    <>
      {s.avisoMaquininha}
      <Modal open onClose={onClose} title={`Conciliar o repasse de ${dataBRd(repasse.data)}`} footer={<button className="btn ghost" onClick={onClose}>Fechar</button>}>
        <p style={{ margin: "0 0 10px", color: "var(--text-2)" }}>
          Repasse de {brl(repasse.valor)} ({repasse.parcelas} {plural(repasse.parcelas, "parcela", "parcelas")}, taxa de {brl(repasse.taxa)}). Selecione a linha do extrato que recebeu o depósito. Cada conta a receber é baixada pelo valor bruto, com a taxa como despesa; o banco recebe o valor líquido.
        </p>
        <CorpoDaLista
          q={linhas}
          oque="as linhas do extrato"
          vazio={!linhas.data?.length ? <Empty title="Nenhuma linha no extrato" text="Importe o extrato do banco em Conciliação bancária." /> : null}
        >
          <ul className="lista-simples" data-testid="cartoes-linhas-extrato">
            {(linhas.data ?? []).map((l) => (
              <li key={l.linha_id} style={{ display: "flex", gap: 10, alignItems: "center", justifyContent: "space-between", padding: "8px 0", borderBottom: "1px solid var(--border)" }}>
                <div className="cell-name">
                  <b className="num">{brl(l.valor)}</b>
                  <small>
                    {dataBRd(l.data)} · {l.descricao}
                  </small>
                </div>
                <Button className="primary" onClick={() => void s.conciliar(l.linha_id)} carregando={s.ocupado && s.linhaEnviando === l.linha_id} disabled={s.ocupado} data-testid="cartoes-escolher-linha">
                  Conciliar
                </Button>
              </li>
            ))}
          </ul>
        </CorpoDaLista>
      </Modal>
    </>
  );
}
