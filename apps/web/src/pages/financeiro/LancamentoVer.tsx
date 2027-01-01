import type { Schemas } from "@nitrous/api-client";
import { ArrowLeft, CheckCircle, Copy, DownloadSimple, Envelope, HandCoins, Paperclip, PencilSimple, QrCode, Trash, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, useRef, useState } from "react";
import { rotuloAcaoLancamento } from "../../lib/auditoria-rotulos";
import { msgErro } from "../../lib/erro";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, dataHoraBR, salvarArquivo } from "../../lib/format";
import { parseNum, tamanhoArquivo } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { AprovacaoCaixa } from "../../ui/AprovacaoCaixa";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroCarregar, erroDoDetalhe, estadoDaLista } from "../../ui/ErroCarregar";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ListaEnvios } from "../../ui/ListaEnvios";
import { Mencionar } from "../../ui/Mencionar";
import { Mudancas } from "../../ui/Mudancas";
import { Empty, Popover, Spinner, Tabs, ThAcoes, useToast } from "../../ui/ui";
import { TarefasDaConta } from "../agenda/TarefasDaConta";
import { AbaterAdiantamentoModal, ErroSaldoAdiantamento } from "./AbaterAdiantamento";
import { DuplicarModal } from "./AjusteMassa";
import { EnviarBoletoModal } from "./BoletoEnvio";
import { CobrancaConta } from "./CobrancaConta";
import { dataBRd, FinTabs, ItensImpressao, RECEBIDO, ROTA, StatusSelo, TITULO, type Tipo } from "./comum";
import { EnvioDocumentoModal } from "./EnvioDocumento";
import { BaixaModal } from "./Lancamentos";
import { CANAL_ENVIO, DOC_ENVIO, NOME_ORIGEM, useLancamentoVer, type AbaVer } from "./lancamento-ver-regras";
import { PixModal } from "./Pix";

const LancamentoVerCelular = lazy(() => import("./celular/LancamentoVerCelular"));

/** O nome de quem paga ou recebe, com o link para o cadastro de quem pode abri-lo; `null` = só o texto. */
export function entidadeLink(l: Schemas["Lancamento"], can: (p: string) => boolean) {
  if (!l.entidade_id || !l.entidade_tipo) return null;
  const rota = ({ cliente: "clientes", fornecedor: "fornecedores", transportadora: "transportadoras", funcionario: "funcionarios" } as const)[l.entidade_tipo];
  if (!can(`cadastros.${rota}.ver`)) return null;
  return (
    <Link to={`/cadastros/${rota}/$id` as "/cadastros/clientes/$id"} params={{ id: l.entidade_id }} data-testid="link-entidade">
      {l.entidade_nome}
    </Link>
  );
}

/** O número da NF-e, com o link para a nota emitida (origem «nota») ou para a compra que a lançou (origem «compra»). */
export function notaLink(l: Schemas["Lancamento"], can: (p: string) => boolean) {
  if (!l.origem_id) return null;
  if (l.origem === "nota" && l.origem_tipo && can("fiscal.notas.ver")) {
    const rota = l.origem_tipo === "65" ? "/fiscal/nfce" : "/fiscal/nfe";
    return (
      <Link to={`${rota}/$id` as "/fiscal/nfe/$id"} params={{ id: l.origem_id }} data-testid="link-nota">
        {l.nfe || "Ver a nota"}
      </Link>
    );
  }
  if (l.origem === "compra" && l.origem_tipo && can("estoque.compras.editar")) {
    const rota = l.origem_tipo === "servico" ? "/estoque/compras-servicos" : "/estoque/compras-produtos";
    return (
      <Link to={`${rota}/$id/editar` as "/estoque/compras-produtos/$id/editar"} params={{ id: l.origem_id }} data-testid="link-nota">
        {l.nfe || "Ver a compra"}
      </Link>
    );
  }
  return null;
}

/** Anexos do lançamento (GAP-01): PDF e imagens até 5 MB, 20 por lançamento; baixam só com login. */
export function AnexosLancamento({ tipo, id, podeEditar }: { tipo: Tipo; id: string; podeEditar: boolean }) {
  const qc = useQueryClient();
  const toast = useToast();
  const arquivo = useRef<HTMLInputElement>(null);
  const [enviando, setEnviando] = useState(false);
  const chave = ["anexos", "lancamento", id];
  const anexos = useQuery({ queryKey: chave, queryFn: () => api.call(api.client.GET("/anexos", { params: { query: { entidade: "lancamento", entidade_id: id } } })) });
  const anexar = async (f: File) => {
    setEnviando(true);
    try {
      await api.upload(`/anexos?entidade=lancamento&entidade_id=${id}`, f);
      qc.invalidateQueries({ queryKey: chave });
      qc.invalidateQueries({ queryKey: [tipo, "eventos", id] });
      toast("Anexo enviado");
    } catch (e) {
      toast(msgErro(e), "erro");
    } finally {
      setEnviando(false);
      if (arquivo.current) arquivo.current.value = "";
    }
  };
  const baixar = async (aid: string) => {
    try {
      const { blob, nome } = await api.download(`/anexos/${aid}`);
      salvarArquivo(blob, nome);
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const remover = async (aid: string) => {
    try {
      await api.call(api.client.DELETE("/anexos/{id}", { params: { path: { id: aid } } }));
      qc.invalidateQueries({ queryKey: chave });
      qc.invalidateQueries({ queryKey: [tipo, "eventos", id] });
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const lista = anexos.data ?? [];
  return (
    <div className="fsec" data-testid="anexos-lancamento">
      <header>
        <h2>Anexos</h2>
        <p>Comprovantes, boletos e notas em PDF ou imagem (JPG, PNG, GIF ou WebP), até 5 MB cada e 20 por lançamento.</p>
      </header>
      {podeEditar && (
        <div className="addrow">
          <button className="btn ghost" onClick={() => arquivo.current?.click()} disabled={enviando}>
            <Paperclip className="ic" />
            {enviando ? "Enviando…" : "Adicionar anexo"}
          </button>
          <input ref={arquivo} type="file" hidden accept="application/pdf,image/jpeg,image/png,image/gif,image/webp" onChange={(e) => e.target.files?.[0] && anexar(e.target.files[0])} aria-label="Arquivo do anexo" />
        </div>
      )}
      <CorpoDaLista q={anexos} oque="os anexos" vazio={lista.length === 0 ? <small className="muted">Nenhum anexo.</small> : null}>
        <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
          {lista.map((a) => (
            <li key={a.id} style={{ display: "flex", alignItems: "center", gap: 8, padding: "6px 0", borderBottom: "1px solid var(--border)" }}>
              <button className="btn ghost" style={{ minWidth: 0, flex: 1, justifyContent: "flex-start", overflow: "hidden" }} onClick={() => baixar(a.id)} aria-label={`Baixar ${a.nome}`}>
                <DownloadSimple className="ic" />
                <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{a.nome}</span>
              </button>
              <small className="muted" style={{ whiteSpace: "nowrap" }}>
                {tamanhoArquivo(a.tamanho)} · {dataHoraBR(a.criado_em)}
              </small>
              {podeEditar && (
                <button className="icon-btn rm" aria-label={`Excluir ${a.nome}`} onClick={() => remover(a.id)}>
                  <Trash className="ic" />
                </button>
              )}
            </li>
          ))}
        </ul>
      </CorpoDaLista>
    </div>
  );
}

export function LancamentoVer({ tipo, id }: { tipo: Tipo; id: string }) {
  return <VistaPorModo celular={<LancamentoVerCelular tipo={tipo} id={id} />} mesa={<LancamentoVerMesa tipo={tipo} id={id} />} />;
}

function LancamentoVerMesa({ tipo, id }: { tipo: Tipo; id: string }) {
  const can = useCan();
  const qc = useQueryClient();
  const nav = useNavigate();
  const [aba, setAba] = useState<AbaVer>("baixas");
  const v = useLancamentoVer(tipo, id, { eventos: aba === "eventos", envios: aba === "envios", anotacoes: aba === "anotacoes" }, false);

  if (v.q.isLoading) return <Spinner />;
  if (erroDoDetalhe(v.q)) return <ErroCarregar q={v.q} oque="o lançamento" />;
  const l = v.l;
  if (!l) return <Empty title="Lançamento não encontrado" action={<Link to={ROTA[tipo]} className="btn">Voltar</Link>} />;
  const ativas = l.baixas.filter((b) => !b.estornada);

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">
            <Link to={ROTA[tipo]} className="back">
              <ArrowLeft className="ic" /> {TITULO[tipo]}
            </Link>{" "}
            › Visualizar
          </div>
          <h1>
            {l.descricao}
            {l.parcelas > 1 && <small className="muted"> ({l.parcela}/{l.parcelas})</small>}
          </h1>
          <div className="sub">
            Nº {l.numero} · criado em {dataHoraBR(l.criado_em)}
          </div>
        </div>
        <div className="actions">
          {v.podeBaixar && (
            <button className="btn primary" onClick={() => v.setBaixar(true)} data-testid="baixar">
              <CheckCircle className="ic" />
              {tipo === "pagar" ? "Baixar pagamento" : "Baixar recebimento"}
            </button>
          )}
          {v.podeAbater && v.adiant.data && (
            <button className="btn" onClick={() => v.setAbater(true)} data-testid="abater-adiantamento">
              <HandCoins className="ic" />
              Abater adiantamento ({brl(v.adiant.data.saldo)} disponível)
            </button>
          )}
          {v.editavel && (
            <Link to={`${ROTA[tipo]}/$id/editar`} params={{ id }} className="btn">
              <PencilSimple className="ic" />
              Editar
            </Link>
          )}
          <Popover align="right" trigger={gatilhoMais({ soIcone: true })}>
            {(close) => (
              <>
                {v.podePix && (
                  <button className="it" onClick={() => (close(), v.setPix(true))} data-testid="gerar-pix">
                    <QrCode className="ic" />
                    Gerar Pix
                  </button>
                )}
                {v.podeBoleto && (
                  <button className="it" onClick={() => (close(), v.setBoleto(true))} data-testid="enviar-boleto">
                    <Envelope className="ic" />
                    Enviar boleto
                  </button>
                )}
                {v.podeEstornar && (
                  <button className="it" onClick={() => (close(), void v.estornar())}>
                    <X className="ic" />
                    Cancelar confirmação
                  </button>
                )}
                {v.ag.menu(close)}
                <ItensImpressao tipo={tipo} id={l.id} status={l.status} fechar={close} />
                {v.podeEnviarFatura && (
                  <button className="it" onClick={() => (close(), v.setEnviarDoc("fatura"))} data-testid="enviar-fatura">
                    <Envelope className="ic" />
                    Enviar fatura por e-mail
                  </button>
                )}
                {v.podeEnviarRecibo && (
                  <button className="it" onClick={() => (close(), v.setEnviarDoc("recibo"))} data-testid="enviar-recibo">
                    <Envelope className="ic" />
                    Enviar recibo por e-mail
                  </button>
                )}
                {v.podeDuplicar && (
                  <button className="it" onClick={() => (close(), v.setDup(true))}>
                    <Copy className="ic" />
                    Duplicar
                  </button>
                )}
                {v.podeCancelar && (
                  <button className="it" onClick={() => (close(), void v.cancelar())}>
                    <X className="ic" />
                    Cancelar {v.rotulo}
                  </button>
                )}
                {v.podeExcluir && (
                  <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), void v.excluir())}>
                    <Trash className="ic" />
                    Excluir
                  </button>
                )}
              </>
            )}
          </Popover>
        </div>
      </div>
      <FinTabs />
      {v.podeBaixar && <ErroSaldoAdiantamento q={v.adiant} />}
      {v.ag.form(`${l.descricao} (${v.rotulo} nº ${l.numero})`)}

      <div className="fin-ver">
        <div>
          {v.mostrarAlcada && <AprovacaoCaixa tipo="pagamento" alvoId={id} soAvisa />}
          <section className="fsec reveal">
            <header>
              <h2>
                {tipo === "pagar" ? "Pagamento" : "Recebimento"} nº {l.numero}
              </h2>
              <p>Vencimento em {dataBRd(l.vencimento)}</p>
            </header>
            <div style={{ display: "flex", alignItems: "center", gap: 12, marginBottom: 14, flexWrap: "wrap" }}>
              <span className="fin-big">{brl(l.valor)}</span>
              <StatusSelo status={l.status} />
              {l.situacao_nome && l.situacao_nome !== "Confirmado" && l.situacao_nome !== "Em aberto" && <span className="pill-t">{l.situacao_nome}</span>}
            </div>
            <div className="fin-kv">
              <div>
                <span>Valor base</span>
                <b className="num">{brl(l.valor_base)}</b>
              </div>
              <div>
                <span>Juros</span>
                <b className="num">{parseNum(l.juros) ? `+ ${brl(l.juros)}` : "—"}</b>
              </div>
              <div>
                <span>Desconto</span>
                <b className="num">{parseNum(l.desconto) ? `− ${brl(l.desconto)}` : "—"}</b>
              </div>
              <div>
                <span>{RECEBIDO[tipo]} até agora</span>
                <b className="num" data-testid="valor-pago">
                  {brl(l.valor_pago)}
                </b>
              </div>
              <div>
                <span>Saldo em aberto</span>
                <b className="num" data-testid="saldo">
                  {brl(l.saldo)}
                </b>
              </div>
              <div>
                <span>Compensação</span>
                <b>{l.data_baixa ? dataBRd(l.data_baixa) : "—"}</b>
              </div>
              <div>
                <span>Competência</span>
                <b>{dataBRd(l.competencia)}</b>
              </div>
              <div>
                <span>Forma de pagamento</span>
                <b>{l.forma_nome}</b>
              </div>
              <div>
                <span>Conta bancária</span>
                <b>{l.conta_bancaria_nome}</b>
              </div>
              <div>
                <span>Plano de contas</span>
                <b>
                  {l.plano_conta_codigo} {l.plano_conta_nome}
                </b>
              </div>
              <div>
                <span>Centro de custo</span>
                <b>{l.centro_custo_nome || "—"}</b>
              </div>
              <div>
                <span>{tipo === "pagar" ? "Fornecedor" : "Cliente"}</span>
                <b>{entidadeLink(l, can) ?? (l.entidade_nome || "—")}</b>
              </div>
              <div>
                <span>NF-e</span>
                <b className="mono">{notaLink(l, can) ?? (l.nfe || "—")}</b>
              </div>
              <div>
                <span>Loja</span>
                <b>{l.loja_nome}</b>
              </div>
              <div>
                <span>Origem</span>
                <b>{NOME_ORIGEM(tipo, l.origem)}</b>
              </div>
            </div>
            {l.observacao && <p style={{ marginTop: 14, color: "var(--text-2)" }}>{l.observacao}</p>}
          </section>

          {l.rateio.length > 0 && (
            <section className="fsec reveal">
              <header>
                <h2>Rateio</h2>
                <p>Como o valor se divide entre planos de contas e centros de custo</p>
              </header>
              <TabelaResponsiva
                rotulo="Rateio"
                semEnvoltorioDesktop
                className="table-wrap"
                colunas={[
                  { id: "plano", label: "Plano de contas", prioridade: 1 },
                  { id: "centro", label: "Centro de custo", prioridade: 1 },
                  { id: "pct", label: "%", prioridade: 2 },
                  { id: "valor", label: "Valor", prioridade: 1 },
                ]}
              >
                <table>
                  <thead>
                    <tr>
                      <th>Plano de contas</th>
                      <th>Centro de custo</th>
                      <th className="r">%</th>
                      <th className="r">Valor</th>
                    </tr>
                  </thead>
                  <tbody>
                    {l.rateio.map((r, i) => (
                      <tr key={i}>
                        <td>
                          {r.plano_conta_codigo} {r.plano_conta_nome}
                        </td>
                        <td>{r.centro_custo_nome || <span className="muted">—</span>}</td>
                        <td className="r num">{r.percentual}</td>
                        <td className="r num">{brl(r.valor)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TabelaResponsiva>
            </section>
          )}

          {l.parcelas_grupo.length > 1 && (
            <section className="fsec reveal">
              <header>
                <h2>Parcelas</h2>
                <p>Todas as parcelas deste parcelamento</p>
              </header>
              <TabelaResponsiva
                rotulo="Parcelas"
                semEnvoltorioDesktop
                className="table-wrap"
                colunas={[
                  { id: "parcela", label: "Parcela", prioridade: 1 },
                  { id: "numero", label: "Nº", prioridade: 1 },
                  { id: "vencimento", label: "Vencimento", prioridade: 1 },
                  { id: "situacao", label: "Situação", prioridade: 1 },
                  { id: "valor", label: "Valor", prioridade: 1 },
                ]}
              >
                <table>
                  <thead>
                    <tr>
                      <th>Parcela</th>
                      <th>Nº</th>
                      <th>Vencimento</th>
                      <th>Situação</th>
                      <th className="r">Valor</th>
                    </tr>
                  </thead>
                  <tbody>
                    {l.parcelas_grupo.map((p) => (
                      <tr key={p.id} style={p.id === id ? { background: "var(--surface-2)" } : undefined}>
                        <td>
                          {p.parcela}/{l.parcelas}
                        </td>
                        <td className="mono">
                          <Link to={`${ROTA[tipo]}/$id`} params={{ id: p.id }}>
                            {p.numero}
                          </Link>
                        </td>
                        <td className="num">{dataBRd(p.vencimento)}</td>
                        <td>
                          <StatusSelo status={p.status} />
                        </td>
                        <td className="r num">{brl(p.valor)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TabelaResponsiva>
            </section>
          )}

          <TarefasDaConta origemTipo="lancamento" origemId={id} />

          <Tabs
            items={[
              { value: "baixas" as AbaVer, label: "Baixas", count: ativas.length },
              ...(tipo === "receber" && can("financeiro.receber.ver") ? [{ value: "cobranca" as AbaVer, label: "Cobrança" }] : []),
              { value: "anotacoes" as AbaVer, label: "Anotações" },
              { value: "eventos" as AbaVer, label: "Eventos" },
              { value: "anexos" as AbaVer, label: "Anexos" },
              { value: "envios" as AbaVer, label: "Envios" },
            ]}
            value={aba}
            onChange={setAba}
          />
          {aba === "baixas" &&
            (l.baixas.length === 0 ? (
              <Empty title="Nenhuma baixa ainda" text={`Quando o ${v.rotulo} for baixado (total ou parcialmente), o histórico aparece aqui.`} />
            ) : (
              <TabelaResponsiva
                rotulo="Baixas"
                className="table-wrap"
                colunas={[
                  { id: "data", label: "Data", prioridade: 1 },
                  { id: "valor", label: "Valor quitado", prioridade: 1 },
                  { id: "juros", label: "Juros e multa", prioridade: 2 },
                  { id: "desconto", label: "Desconto", prioridade: 2 },
                  { id: "tarifa", label: "Tarifa", prioridade: 2 },
                  { id: "forma", label: "Forma · conta", prioridade: 1 },
                  { id: "quem", label: "Usuário", prioridade: 2 },
                  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
                ]}
              >
                <table data-testid="baixas">
                  <thead>
                    <tr>
                      <th>Data</th>
                      <th className="r">Valor quitado</th>
                      <th className="r">Juros e multa</th>
                      <th className="r">Desconto</th>
                      <th className="r">Tarifa</th>
                      <th>Forma · conta</th>
                      <th>Usuário</th>
                      <ThAcoes />
                    </tr>
                  </thead>
                  <tbody>
                    {l.baixas.map((b) => (
                      <tr key={b.id} className={b.estornada ? "estornada" : undefined} style={b.estornada ? { opacity: 0.55 } : undefined}>
                        <td className="num">{dataBRd(b.data)}</td>
                        <td className="r num">{brl(b.valor)}</td>
                        <td className="r num">
                          {brl(parseNum(b.juros) + parseNum(b.multa))}
                          {b.juros_plano_nome && (
                            <small className="muted" style={{ display: "block" }}>
                              {b.juros_plano_nome}
                            </small>
                          )}
                        </td>
                        <td className="r num">
                          {brl(b.desconto)}
                          {b.desconto_plano_nome && (
                            <small className="muted" style={{ display: "block" }}>
                              {b.desconto_plano_nome}
                            </small>
                          )}
                        </td>
                        <td className="r num">
                          {brl(b.tarifa)}
                          {b.tarifa_plano_nome && (
                            <small className="muted" style={{ display: "block" }}>
                              {b.tarifa_plano_nome}
                            </small>
                          )}
                        </td>
                        <td>
                          {b.forma_nome} · {b.conta_nome}
                          {b.observacao && (
                            <small className="muted" style={{ display: "block" }}>
                              {b.observacao}
                            </small>
                          )}
                        </td>
                        <td>
                          {b.ator_nome}
                          {b.estornada && (
                            <small className="muted" style={{ display: "block" }}>
                              Estornada por {b.estornada_por} em {dataHoraBR(b.estornada_em)}
                            </small>
                          )}
                        </td>
                        <td className="r">
                          {!b.estornada && can("financeiro.baixar") && l.origem !== "transferencia" && l.origem !== "adiantamento" && (
                            <button className="btn ghost" onClick={() => void v.estornar(b.id)}>
                              Estornar
                            </button>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TabelaResponsiva>
            ))}
          {aba === "cobranca" && tipo === "receber" && <CobrancaConta id={id} />}
          {aba === "anotacoes" && (
            <div className="fsec">
              <header>
                <h2>Anotações</h2>
                <p>Comentários da equipe sobre este lançamento</p>
              </header>
              {estadoDaLista(v.notas, false) === "erro" && <ErroCarregar q={v.notas} oque="as anotações" />}
              {(v.notas.data ?? []).map((n) => (
                <div key={n.id} className="mov-it">
                  <div>
                    <b>{n.ator_nome}</b>
                    <small>{dataHoraBR(n.criado_em)}</small>
                    <div>{n.texto}</div>
                  </div>
                </div>
              ))}
              <div className="addrow">
                <input
                  value={v.nota}
                  onChange={(e) => v.setNota(e.target.value)}
                  placeholder="Informe um comentário…"
                  aria-label="Novo comentário"
                  style={{ flex: 1, minWidth: 220, height: 34, padding: "0 10px", border: "1px solid var(--border-strong)", borderRadius: "var(--radius)", background: "var(--surface)", color: "var(--text)", font: "inherit" }}
                  onKeyDown={(e) => e.key === "Enter" && void v.anotar()}
                />
                <button className="btn" onClick={() => void v.anotar()} disabled={!v.nota.trim()}>
                  Comentar
                </button>
              </div>
              <Mencionar m={v.mencoes} texto={v.nota} mudar={v.setNota} />
            </div>
          )}
          {aba === "eventos" && (
            <div className="fsec">
              <header>
                <h2>Histórico</h2>
                <p>Histórico completo deste lançamento</p>
              </header>
              {estadoDaLista(v.eventos, false) === "erro" && <ErroCarregar q={v.eventos} oque="o histórico" />}
              <ul className="fin-timeline">
                {(v.eventos.data ?? []).map((ev) => (
                  <li key={ev.id} title={rotuloAcaoLancamento(ev.acao).codigo} className={ev.acao === "baixa" ? "ok" : ev.acao === "cancelado" || ev.acao === "baixa_estornada" ? "mau" : ""}>
                    {rotuloAcaoLancamento(ev.acao).texto}
                    {ev.acao === "atualizado" && <Mudancas dados={ev.dados} />}
                    <small>
                      {ev.ator_nome} · {dataHoraBR(ev.criado_em)}
                    </small>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {aba === "envios" && (
            <div className="fsec">
              <header>
                <h2>Envios</h2>
                <p>Recibo, fatura, boleto e Pix enviados ao cliente</p>
              </header>
              <CorpoDaLista q={v.envios} oque="os envios">
                <ListaEnvios
                  classe="fin-timeline"
                  vazioTitulo="Ainda não há envios."
                  vazioTexto="O histórico de envios para este lançamento será exibido aqui"
                  itens={(v.envios.data ?? []).map((e) => ({
                    id: e.id,
                    falhou: e.status === "falhou",
                    texto: `${DOC_ENVIO[e.documento] ?? e.documento} · ${CANAL_ENVIO[e.canal] ?? e.canal} para ${e.destino} · ${e.status === "enviado" ? "Enviado" : `Falhou${e.erro ? `: ${e.erro}` : ""}`}`,
                    meta: e.ator_nome,
                    criado_em: e.criado_em,
                  }))}
                />
              </CorpoDaLista>
            </div>
          )}
          {aba === "anexos" && <AnexosLancamento tipo={tipo} id={id} podeEditar={can(`financeiro.${tipo}.editar`) && l.status !== "cancelado"} />}
        </div>

        <aside className="fin-resumo reveal">
          <h3>Linha do tempo</h3>
          <ul className="fin-timeline" style={{ marginTop: 10 }}>
            <li>
              A cobrança foi criada
              <small>{dataHoraBR(l.criado_em)}</small>
            </li>
            <li className={l.status === "atrasado" ? "mau" : ""}>
              Vencimento
              <small>{dataBRd(l.vencimento)}</small>
            </li>
            {ativas.map((b) => (
              <li key={b.id} className="ok">
                {b.valor === l.valor || l.status === "confirmado" ? "Baixa registrada" : "Baixa parcial"} · {brl(b.valor)}
                <small>
                  {dataBRd(b.data)} · {b.ator_nome}
                </small>
              </li>
            ))}
            {l.status === "cancelado" && <li className="mau">Cancelado</li>}
          </ul>
        </aside>
      </div>
      {v.baixar && <BaixaModal tipo={tipo} lanc={l} onClose={() => v.setBaixar(false)} onDone={() => (v.setBaixar(false), v.recarregar())} />}
      {v.enviarDoc && <EnvioDocumentoModal tipo={tipo} id={l.id} modelo={v.enviarDoc} onClose={() => v.setEnviarDoc(null)} />}
      {v.abater && v.adiant.data && (
        <AbaterAdiantamentoModal
          lanc={l}
          disponivel={v.adiant.data.saldo}
          onClose={() => v.setAbater(false)}
          onDone={() => (v.setAbater(false), qc.invalidateQueries({ queryKey: ["fin-adiantamento-saldo"] }), v.recarregar())}
        />
      )}
      {v.boleto && <EnviarBoletoModal contas={[{ id: l.id, numero: l.numero }]} onClose={() => (v.setBoleto(false), v.recarregar())} />}
      {v.pix && <PixModal lancamento={l} onClose={() => v.setPix(false)} onBaixar={v.podeBaixar ? () => (v.setPix(false), v.setBaixar(true)) : undefined} />}
      {v.dup && <DuplicarModal tipo={tipo} lanc={l} onClose={() => v.setDup(false)} onDone={(n) => (v.setDup(false), v.recarregar(), nav({ to: `${ROTA[tipo]}/$id/editar`, params: { id: n.id } }))} />}
      {v.node}
    </>
  );
}
