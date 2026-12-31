import { RodapePaginacao } from "../../ui/Paginacao";
import type { Schemas } from "@nitrous/api-client";
import { ArrowUUpLeft, Bank, Checks, DotsThree, Handshake, MagnifyingGlass, Plus, Trash, X } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, iniciaisAttrs, plural } from "../../lib/format";
import { TabelaResponsiva, type ColunaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { Empty, Field, Input, Modal, Popover, Select, Spinner, ThAcoes } from "../../ui/ui";
import { dataBRd, EntidadeEscolhida, FinTabs, OQUE } from "./comum";
import { CampoBusca } from "../../ui/CampoBusca";
import { DestaqueNaLista } from "../../ui/Sugestao";
import {
  SITUACAO_CHEQUE,
  useCheques,
  useDepositarCheque,
  useDevolverCheque,
  useNovoCheque,
  useRepassarCheque,
  type Cheque,
} from "./cheques-regras";
import "./boletos.css"; // o resumo por situação usa .bol-resumo

// CHQ-01: cheques recebidos (pré-datados). Lista, carteira por data e as ações de cada cheque. A baixa da parcela e o estorno
// acontecem no servidor, pelo caminho de sempre do Financeiro; aqui só se pede a ação e se mostra o resultado.

const ChequesCelular = lazy(() => import("./celular/ChequesCelular"));

export function ChequesLista() {
  return <VistaPorModo celular={<ChequesCelular />} mesa={<ChequesListaMesa />} />;
}

function SeloCheque({ c }: { c: Cheque }) {
  const s = SITUACAO_CHEQUE[c.status] ?? { rotulo: c.status, cor: "cinza" };
  return (
    <span className="cell-name">
      <span className={`status sit-${s.cor}`}>{s.rotulo}</span>
      {c.status === "devolvido" && c.devolvido_motivo && (
        <small>
          {c.devolucoes > 1 ? `${c.devolucoes} devoluções · ` : ""}
          {c.devolvido_motivo}
        </small>
      )}
      {c.status === "em_carteira" && c.dias_para_bom_para < 0 && (
        <small>
          bom para vencido há {-c.dias_para_bom_para} {plural(-c.dias_para_bom_para, "dia", "dias")}
        </small>
      )}
    </span>
  );
}

function ChequesListaMesa() {
  const st = useCheques(false);

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Cheques recebidos</h1>
        </div>
        <div className="actions">
          {st.can("financeiro.cheques.criar") && (
            <button className="btn primary" onClick={() => st.setNovo(true)} data-testid="novo-cheque">
              <Plus className="ic" />
              Novo cheque
            </button>
          )}
        </div>
      </div>
      <FinTabs />

      <div className="toolbar reveal">
        <button className={`chip ${st.visao === "lista" ? "on" : ""}`} onClick={() => st.setVisao("lista")} aria-pressed={st.visao === "lista"} data-testid="visao-lista">
          Lista
        </button>
        <button className={`chip ${st.visao === "carteira" ? "on" : ""}`} onClick={() => st.setVisao("carteira")} aria-pressed={st.visao === "carteira"} data-testid="visao-carteira">
          Em carteira por data
        </button>
      </div>

      {st.visao === "carteira" ? (
        estadoDaLista(st.carteira, false) === "erro" ? (
          <ErroCarregar q={st.carteira} oque="a carteira" />
        ) : (
          <>
            <AvisoAtualizar q={st.carteira} />
            <Carteira dados={st.carteira.data} carregando={st.carteira.isLoading} />
          </>
        )
      ) : (
        <>
          {st.resumo.length > 0 && (
            <div className="bol-resumo reveal" role="group" aria-label="Situação dos cheques">
              {st.resumo.map((r) => (
                <button
                  key={r.status}
                  aria-pressed={st.situacao === r.status}
                  onClick={() => (st.setSituacao(st.situacao === r.status ? "" : r.status), st.setPage(1))}
                  data-testid={`resumo-${r.status}`}
                >
                  <span>{SITUACAO_CHEQUE[r.status]?.rotulo ?? r.status}</span>
                  <b>{brl(r.valor)}</b>
                  <small className="muted">
                    {r.quantidade} {plural(r.quantidade, "cheque", "cheques")}
                  </small>
                </button>
              ))}
            </div>
          )}

          <div className="toolbar reveal">
            <CampoBusca valor={st.q} aoMudar={st.setQ} rotulo="Buscar cheque" data-testid="busca-cheque" placeholder="Número, emitente ou cliente" />
            <label className="filter-input">
              <span className="muted">Bom para de</span>
              <input type="date" value={st.de} onChange={(e) => (st.setDe(e.target.value), st.setPage(1))} aria-label="Bom para a partir de" />
            </label>
            <label className="filter-input">
              <span className="muted">até</span>
              <input type="date" value={st.ate} onChange={(e) => (st.setAte(e.target.value), st.setPage(1))} aria-label="Bom para até" />
            </label>
            {(st.filtrando || st.situacao) && (
              <button className="chip" onClick={st.limpar}>
                <X className="ic" />
                Limpar filtros
              </button>
            )}
          </div>

          <AvisoAtualizar q={st.lista} />
          <CorpoDaLista
            q={st.lista}
            oque="os cheques"
            vazio={
              st.itens.length === 0 ? (
                st.vazioTotal ? (
                  <div className="reveal" data-testid="cheques-vazio">
                    <Empty
                      icon={<Checks className="ic" />}
                      title="Nenhum cheque recebido"
                      text="Registre o cheque pré-datado do cliente vinculado à parcela a receber. Aqui é possível acompanhar o «bom para», depositar, compensar, devolver ou repassar a um fornecedor."
                      action={
                        st.can("financeiro.cheques.criar") && (
                          <button className="btn primary" onClick={() => st.setNovo(true)}>
                            <Plus className="ic" />
                            Novo cheque
                          </button>
                        )
                      }
                    />
                  </div>
                ) : (
                  <Empty icon={<MagnifyingGlass className="ic" />} title="Nada encontrado" text="Altere os filtros para ver outros cheques." />
                )
              ) : null
            }
          >
            <>
              <TabelaResponsiva
                rotulo="Cheques recebidos"
                className="table-wrap reveal"
                reiniciar={`${st.busca}${st.situacao}${st.de}${st.ate}${st.page}`}
                colunas={[
                  { id: "bom", label: "Bom para", prioridade: 1 },
                  { id: "cheque", label: "Cheque", prioridade: 1 },
                  { id: "cliente", label: "Cliente", prioridade: 1 },
                  { id: "emitente", label: "Emitente", prioridade: 3 },
                  { id: "parcela", label: "Parcela", prioridade: 2 },
                  { id: "situacao", label: "Situação", prioridade: 1 },
                  { id: "valor", label: "Valor", prioridade: 1 },
                  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" as const },
                ] satisfies ColunaResponsiva[]}
              >
                <table data-testid="tabela-cheques">
                  <thead>
                    <tr>
                      <th>Bom para</th>
                      <th>Cheque</th>
                      <th>Cliente</th>
                      <th>Emitente</th>
                      <th>Parcela</th>
                      <th>Situação</th>
                      <th className="r">Valor</th>
                      <ThAcoes />
                    </tr>
                  </thead>
                  <tbody>
                    {st.itens.map((c, k) => (
                      <tr key={c.id} style={{ ["--i" as string]: k }} data-testid="linha-cheque" className={st.busca0.cheque === c.id ? "sel" : undefined}>
                        <td className="num">{dataBRd(c.bom_para)}</td>
                        <td>
                          <div className="cell-name">
                            <b className="mono">
                              nº <DestaqueNaLista texto={String(c.numero)} q={st.busca} />
                            </b>
                            <small>
                              {c.banco} · ag. {c.agencia || "—"} · c/c {c.conta || "—"}
                            </small>
                          </div>
                        </td>
                        <td>
                          <div className="cell-name" {...iniciaisAttrs(c.cliente_nome)}>
                            <b>
                              <DestaqueNaLista texto={c.cliente_nome} q={st.busca} />
                            </b>
                          </div>
                        </td>
                        <td>
                          <DestaqueNaLista texto={c.emitente} q={st.busca} />
                        </td>
                        <td>
                          <Link to="/financeiro/contas-a-receber/$id" params={{ id: c.lancamento_id }}>
                            nº {c.lancamento_numero}
                          </Link>
                          <small className="muted"> ({c.lancamento_parcela})</small>
                        </td>
                        <td>
                          <SeloCheque c={c} />
                        </td>
                        <td className="r num">{brl(c.valor)}</td>
                        <td>
                          <div className="row-act">
                            {st.can("financeiro.cheques.editar") && st.can("financeiro.baixar") && (
                              <Acoes
                                c={c}
                                onDepositar={st.setDepositar}
                                onCompensar={(x) => void st.compensar(x)}
                                onDevolver={st.setDevolver}
                                onRepassar={st.setRepassar}
                                onReapresentar={(x) => void st.reapresentar(x)}
                              />
                            )}
                            {c.status === "em_carteira" && st.can("financeiro.cheques.excluir") && (
                              <button className="icon-btn" aria-label={`Excluir o cheque ${c.numero}`} onClick={() => void st.excluir(c)} data-testid="excluir-cheque">
                                <Trash className="ic" />
                              </button>
                            )}
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TabelaResponsiva>
              <RodapePaginacao
                pagina={st.page}
                total={st.lista.data?.total ?? 0}
                tamanho={st.registrosPorPagina}
                paginar={st.setPage}
                nome="cheques"
                extra={<b className="num">{brl(st.lista.data?.soma)}</b>}
                botaoClasse="btn ghost"
                numero
                esconder="botoes"
              />
            </>
          </CorpoDaLista>
        </>
      )}

      {st.novo && <NovoChequeModal onClose={() => st.setNovo(false)} onDone={() => (st.setNovo(false), st.recarregar())} />}
      {st.depositar && <DepositarModal cheque={st.depositar} onClose={() => st.setDepositar(null)} onDone={() => (st.setDepositar(null), st.recarregar())} />}
      {st.devolver && <DevolverModal cheque={st.devolver} onClose={() => st.setDevolver(null)} onDone={() => (st.setDevolver(null), st.recarregar())} />}
      {st.repassar && <RepassarModal cheque={st.repassar} onClose={() => st.setRepassar(null)} onDone={() => (st.setRepassar(null), st.recarregar())} />}
      {st.confirmNode}
    </>
  );
}

function Acoes({
  c,
  onDepositar,
  onCompensar,
  onDevolver,
  onRepassar,
  onReapresentar,
}: {
  c: Cheque;
  onDepositar: (c: Cheque) => void;
  onCompensar: (c: Cheque) => void;
  onDevolver: (c: Cheque) => void;
  onRepassar: (c: Cheque) => void;
  onReapresentar: (c: Cheque) => void;
}) {
  const pode = (c.status === "devolvido" && c.devolucoes <= 1) || c.status === "em_carteira" || c.status === "depositado" || c.status === "compensado" || c.status === "repassado";
  if (!pode) return null;
  return (
    <Popover
      align="right"
      trigger={({ toggle, ref, open }) => (
        <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Ações do cheque ${c.numero}`} data-testid="acoes-cheque">
          <DotsThree className="ic" />
        </button>
      )}
    >
      {(close) => (
        <div className="cheque-acoes">
          {c.status === "em_carteira" && (
            <>
              <button className="it" onClick={() => (close(), onDepositar(c))} data-testid="cheque-depositar">
                <Bank className="ic" />
                Depositar
              </button>
              <button className="it" onClick={() => (close(), onRepassar(c))} data-testid="cheque-repassar">
                <Handshake className="ic" />
                Repassar a fornecedor
              </button>
            </>
          )}
          {c.status === "devolvido" && c.devolucoes <= 1 && (
            <button className="it" onClick={() => (close(), onReapresentar(c))} data-testid="cheque-reapresentar">
              <ArrowUUpLeft className="ic" />
              Reapresentar
            </button>
          )}
          {c.status === "depositado" && (
            <button className="it" onClick={() => (close(), onCompensar(c))} data-testid="cheque-compensar">
              <Checks className="ic" />
              Compensar
            </button>
          )}
          {(c.status === "depositado" || c.status === "compensado" || c.status === "repassado") && (
            <button className="it" onClick={() => (close(), onDevolver(c))} data-testid="cheque-devolver">
              <ArrowUUpLeft className="ic" />
              Devolver
            </button>
          )}
        </div>
      )}
    </Popover>
  );
}

function Carteira({ dados, carregando }: { dados?: Schemas["ChequeCarteira"]; carregando: boolean }) {
  if (carregando) return <Spinner />;
  if (!dados || dados.dias.length === 0) return <Empty icon={<Checks className="ic" />} title="Carteira vazia" text="Nenhum cheque aguardando o «bom para»." />;
  return (
    <>
      <div className="table-wrap reveal" data-testid="cheques-carteira">
        <table aria-label="Em carteira por data">
          <thead>
            <tr>
              <th>Bom para</th>
              <th className="r">Cheques</th>
              <th className="r">Valor</th>
            </tr>
          </thead>
          <tbody>
            {dados.dias.map((d) => (
              <tr key={d.bom_para} data-testid="linha-carteira">
                <td className="num">
                  <Link to="/financeiro/cheques" search={{ de: d.bom_para, ate: d.bom_para } as never}>
                    {dataBRd(d.bom_para)}
                  </Link>
                  {d.atrasado && (
                    <span className="status sit-vermelho" style={{ marginLeft: 8 }}>
                      vencido
                    </span>
                  )}
                </td>
                <td className="r num">{d.quantidade}</td>
                <td className="r num">{brl(d.valor)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <RodapePaginacao total={dados.quantidade} nome="cheques" extra={<b className="num">{brl(dados.valor)}</b>} botoes={false} />
    </>
  );
}

function NovoChequeModal({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const form = useNovoCheque(onDone, onClose);
  const { cliente, setCliente, parcela, setParcela, f, set, erros, parcelas, abertas, escolhida } = form;
  return (
    <Modal
      open
      wide
      onClose={form.fechar}
      title="Novo cheque recebido"
      footer={
        <>
          <button className="btn ghost" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={form.salvar} disabled={form.salvando} data-testid="cheque-salvar">
            Registrar
          </button>
        </>
      }
    >
      <div className="fgrid g2">
        <Field como="grupo" label="Cliente" req error={erros.cliente_id} span={2}>
          <EntidadeEscolhida
            tipo="cliente"
            escolhida={cliente}
            onPick={(p) => setCliente({ id: p.id, nome: p.nome })}
            onLimpar={() => (setCliente(null), setParcela(""))}
            rotulo="Alterar cliente"
          />
        </Field>
        <Field label="Parcela a receber" req error={erros.lancamento_id} span={2} hint={escolhida ? `Saldo em aberto: ${brl(escolhida.saldo)}` : undefined}>
          <Select
            value={parcela}
            onChange={(e) => setParcela(e.target.value)}
            placeholder={cliente ? (abertas.length ? "Selecione a parcela" : parcelas.isError ? "Não foi possível carregar as parcelas" : "Nenhuma parcela em aberto") : "Selecione o cliente primeiro"}
            disabled={!cliente}
            data-testid="cheque-parcela"
            options={abertas.map((l) => ({ value: l.id, label: `nº ${l.numero} · ${l.descricao} (${l.parcela}/${l.parcelas}) · vence ${dataBRd(l.vencimento)} · ${brl(l.saldo)}` }))}
          />
        </Field>
        <Field label="Nº do cheque" req error={erros.numero}>
          <Input inputMode="numeric" value={f.numero} onChange={(e) => set("numero", e.target.value)} data-testid="cheque-numero" />
        </Field>
        <Field label="Banco" req error={erros.banco}>
          <Input value={f.banco} onChange={(e) => set("banco", e.target.value)} placeholder="Código ou nome" data-testid="cheque-banco" />
        </Field>
        <Field label="Agência" error={erros.agencia}>
          <Input inputMode="numeric" value={f.agencia} onChange={(e) => set("agencia", e.target.value)} />
        </Field>
        <Field label="Conta" error={erros.conta}>
          <Input value={f.conta} onChange={(e) => set("conta", e.target.value)} />
        </Field>
        <Field label="Emitente" req error={erros.emitente} span={2}>
          <Input value={f.emitente} onChange={(e) => set("emitente", e.target.value)} placeholder="Assinante do cheque" data-testid="cheque-emitente" />
        </Field>
        <Field label="Valor" req error={erros.valor}>
          <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} data-testid="cheque-valor" />
        </Field>
        <Field label="Bom para" req error={erros.bom_para}>
          <Input type="date" value={f.bom_para} onChange={(e) => set("bom_para", e.target.value)} data-testid="cheque-bom-para" />
        </Field>
      </div>
    </Modal>
  );
}

function DepositarModal({ cheque, onClose, onDone }: { cheque: Cheque; onClose: () => void; onDone: () => void }) {
  const form = useDepositarCheque(cheque, onDone, onClose, false);
  return (
    <>
      <Modal
        open
        onClose={form.fechar}
        title={`Depositar o cheque nº ${cheque.numero}`}
        footer={
          <>
            <button className="btn ghost" onClick={form.fechar}>
              Cancelar
            </button>
            <button className="btn primary" onClick={form.depositar} disabled={form.depositando} data-testid="cheque-depositar-ok">
              Depositar
            </button>
          </>
        }
      >
        <p className="muted">
          {cheque.cliente_nome} · {brl(cheque.valor)} · bom para {dataBRd(cheque.bom_para)}
        </p>
        <ErroApoio consultas={[[form.contas, OQUE.contas]]} />
        <div className="fgrid g2">
          <Field label="Conta do depósito" req error={form.erro} span={2}>
            <Select
              value={form.conta}
              onChange={(e) => form.setConta(e.target.value)}
              placeholder="Selecione a conta"
              options={(form.contas.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }))}
              data-testid="cheque-conta"
            />
          </Field>
          <Field label="Dia do depósito">
            <Input type="date" value={form.data} onChange={(e) => form.setData(e.target.value)} />
          </Field>
        </div>
      </Modal>
      {form.confirmNode}
    </>
  );
}

function DevolverModal({ cheque, onClose, onDone }: { cheque: Cheque; onClose: () => void; onDone: () => void }) {
  const form = useDevolverCheque(cheque, onDone, onClose);
  return (
    <Modal
      open
      onClose={form.fechar}
      title={`Devolver o cheque nº ${cheque.numero}`}
      footer={
        <>
          <button className="btn ghost" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn danger" onClick={form.executar} disabled={form.ocupado} aria-busy={form.ocupado} data-testid="cheque-devolver-ok">
            Devolver
          </button>
        </>
      }
    >
      <p className="muted">A baixa da parcela é estornada (fica no histórico) e o cliente recebe um alerta, exibido na próxima venda.</p>
      <div className="fgrid g2">
        <Field label="Motivo" req error={form.erro} span={2}>
          <Input value={form.motivo} onChange={(e) => form.setMotivo(e.target.value)} placeholder="Ex.: 11 sem fundos" maxLength={300} data-testid="cheque-motivo" />
        </Field>
        <Field label="Dia da devolução">
          <Input type="date" value={form.data} onChange={(e) => form.setData(e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}

function RepassarModal({ cheque, onClose, onDone }: { cheque: Cheque; onClose: () => void; onDone: () => void }) {
  const form = useRepassarCheque(cheque, onDone, onClose);
  return (
    <Modal
      open
      wide
      onClose={form.fechar}
      title={`Repassar o cheque nº ${cheque.numero}`}
      footer={
        <>
          <button className="btn ghost" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={form.executar} disabled={form.ocupado} aria-busy={form.ocupado} data-testid="cheque-repassar-ok">
            Repassar
          </button>
        </>
      }
    >
      {form.gerenteNode}
      <p className="muted">O cheque de {brl(cheque.valor)} quita a conta a pagar do fornecedor e a parcela do cliente. Só aparecem contas com saldo para o valor do cheque.</p>
      <div className="fgrid g2">
        <Field como="grupo" label="Fornecedor" req span={2}>
          <EntidadeEscolhida
            tipo="fornecedor"
            escolhida={form.forn}
            onPick={(p) => form.setForn({ id: p.id, nome: p.nome })}
            onLimpar={() => (form.setForn(null), form.setConta(""))}
            rotulo="Alterar fornecedor"
          />
        </Field>
        <Field label="Conta a pagar" req error={form.erro} span={2}>
          <Select
            value={form.conta}
            onChange={(e) => form.setConta(e.target.value)}
            disabled={!form.forn}
            placeholder={form.forn ? (form.abertas.length ? "Selecione a conta" : form.contas.isError ? "Não foi possível carregar as contas" : "Nenhuma conta com saldo suficiente") : "Selecione o fornecedor primeiro"}
            options={form.abertas.map((l) => ({ value: l.id, label: `nº ${l.numero} · ${l.descricao} · vence ${dataBRd(l.vencimento)} · saldo ${brl(l.saldo)}` }))}
            data-testid="cheque-conta-pagar"
          />
        </Field>
        <Field label="Dia do repasse">
          <Input type="date" value={form.data} onChange={(e) => form.setData(e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}
