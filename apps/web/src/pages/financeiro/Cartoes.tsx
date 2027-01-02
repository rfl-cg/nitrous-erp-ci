import { CreditCard, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, digits } from "../../lib/format";
import { OQUE } from "../../lib/nomes-apoio";
import { porcentagem } from "../../lib/numeros";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { erroDoDetalhe, ErroApoio, ErroCarregar } from "../../ui/ErroCarregar";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { useModoUI } from "../../shell/modo-ui";
import { Empty, Field, Input, Modal, Select, Spinner, ThAcoes } from "../../ui/ui";
import { dataBRd, FinTabs, contasDoPlano } from "./comum";
import { SelectBusca } from "../../ui/SelectBusca";
import {
  mesDaRef,
  STATUS_FATURA,
  useCartaoForm,
  useCartoes,
  useCompraCartaoForm,
  useEditarItemForm,
  useEstornoItemForm,
  useFaturaDetalhe,
  type Cartao,
  type FaturaItem,
} from "./cartoes-regras";

const CartoesCelular = lazy(() => import("./celular/CartoesCelular"));

function SeloFatura({ status }: { status: string }) {
  const s = STATUS_FATURA[status] ?? { rotulo: status, cor: "cinza" };
  return <span className={`status sit-${s.cor}`}>{s.rotulo}</span>;
}

export function Cartoes() {
  return <VistaPorModo celular={<CartoesCelular />} mesa={<CartoesMesa />} />;
}

function CartoesMesa() {
  const st = useCartoes();

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Cartões de crédito</h1>
        </div>
        {st.can("financeiro.auxiliares.criar") && (
          <button className="btn primary" onClick={() => st.setEditar("novo")} data-testid="novo-cartao">
            <Plus className="ic" /> Novo cartão
          </button>
        )}
      </div>
      <FinTabs />
      <div className="fin-banner reveal">
        <CreditCard className="ic" />
        <div>
          <b>As compras no cartão ficam na fatura aberta; ao fechar, a fatura vira uma única conta a pagar.</b> A despesa é lançada na DRE na compra, e a saída do caixa ocorre no pagamento da fatura, sem contagem em duplicidade.
        </div>
      </div>

      <CorpoDaLista
        q={st.cartoes}
        oque="os cartões"
        vazio={st.lista.length === 0 ? <Empty icon={<CreditCard className="ic" />} title="Nenhum cartão cadastrado" text="Cadastre o cartão da empresa com o dia de fechamento, o de vencimento e o limite." /> : null}
      >
        <div className="cartoes-grade reveal">
          {st.lista.map((c) => {
            const limite = Number(c.limite);
            const razao = limite > 0 ? Math.min(1, Number(c.limite_usado) / limite) : 0;
            return (
              <section className="fsec cartao-card" key={c.id} data-testid="cartao-card">
                <header>
                  <h2>
                    {c.nome} {!c.ativo && <span className="status sit-cinza">Inativo</span>}
                  </h2>
                  <p>
                    Fecha dia {c.dia_fechamento} · vence dia {c.dia_vencimento}
                  </p>
                </header>
                {limite > 0 ? (
                  <div>
                    <div className="cartao-limite" role="img" aria-label={`Limite usado: ${porcentagem(razao)}`}>
                      <span style={{ width: `${razao * 100}%` }} />
                    </div>
                    <div className="cartao-valores">
                      <span>
                        Usado <b className="num">{brl(c.limite_usado)}</b>
                      </span>
                      <span>
                        Disponível <b className="num" data-testid="limite-disponivel">{brl(c.limite_disponivel)}</b>
                      </span>
                    </div>
                  </div>
                ) : (
                  <p className="hint">
                    Sem limite definido. Em uso: <b className="num">{brl(c.limite_usado)}</b>
                  </p>
                )}
                <div className="cartao-acoes">
                  {st.can("financeiro.pagar.criar") && c.ativo && (
                    <button className="btn primary" onClick={() => st.setCompra(c)} data-testid="lancar-compra">
                      Lançar compra
                    </button>
                  )}
                  {st.can("financeiro.auxiliares.editar") && (
                    <button className="btn ghost" onClick={() => st.setEditar(c)}>
                      Editar
                    </button>
                  )}
                </div>
              </section>
            );
          })}
        </div>
      </CorpoDaLista>

      <section className="fsec reveal" style={{ marginTop: 18 }}>
        <header>
          <h2>Faturas</h2>
          <p>Abertas recebem compras; fechadas já são conta a pagar</p>
        </header>
        {st.lista.length > 1 && (
          <div className="fgrid g4" style={{ marginBottom: 12 }}>
            <Field label="Cartão">
              <Select value={st.filtro} onChange={(e) => st.setFiltro(e.target.value)} placeholder="Todos" options={st.lista.map((c) => ({ value: c.id, label: c.nome }))} />
            </Field>
          </div>
        )}
        <CorpoDaLista
          q={st.faturas}
          oque="as faturas"
          vazio={st.itensFaturas.length === 0 ? <Empty icon={<CreditCard className="ic" />} title="Nenhuma fatura ainda" text="A primeira compra lançada no cartão abre a fatura." /> : null}
        >
          <TabelaResponsiva
            rotulo="Faturas do cartão"
            semEnvoltorioDesktop
            className="table-wrap"
            colunas={[
              { id: "mes", label: "Fatura", prioridade: 1 },
              { id: "cartao", label: "Cartão", prioridade: 2 },
              { id: "fechamento", label: "Fecha em", prioridade: 3 },
              { id: "vencimento", label: "Vence em", prioridade: 1 },
              { id: "status", label: "Situação", prioridade: 1 },
              { id: "total", label: "Total", prioridade: 1 },
              { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
            ]}
          >
            <table data-testid="tabela-faturas">
              <thead>
                <tr>
                  <th>Fatura</th>
                  <th>Cartão</th>
                  <th>Fecha em</th>
                  <th>Vence em</th>
                  <th>Situação</th>
                  <th className="r">Total</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {st.itensFaturas.map((f) => (
                  <tr key={f.id} data-testid="linha-fatura">
                    <td className="num">{mesDaRef(f.ref)}</td>
                    <td>{f.cartao_nome}</td>
                    <td className="num">{dataBRd(f.fechamento)}</td>
                    <td className="num">{dataBRd(f.vencimento)}</td>
                    <td>
                      <SeloFatura status={f.status} />
                    </td>
                    <td className="r num">{brl(f.total)}</td>
                    <td className="r">
                      <button className="btn ghost" onClick={() => st.setFatura(f.id)} data-testid="abrir-fatura">
                        Abrir
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </CorpoDaLista>
      </section>

      {st.editar && <CartaoModal inicial={st.editar === "novo" ? null : st.editar} onClose={() => st.setEditar(null)} onSaved={() => (st.setEditar(null), st.recarregar())} />}
      {st.compra && <CompraModal cartao={st.compra} onClose={() => st.setCompra(null)} onSaved={() => (st.setCompra(null), st.recarregar())} />}
      {st.fatura && <FaturaModal id={st.fatura} onClose={() => st.setFatura(null)} onChanged={st.recarregar} />}
    </>
  );
}

function CartaoModal({ inicial, onClose, onSaved }: { inicial: Cartao | null; onClose: () => void; onSaved: () => void }) {
  const form = useCartaoForm(inicial, onSaved, onClose);
  const { f, set, erros } = form;
  return (
    <Modal
      open
      onClose={form.fechar}
      title={inicial ? "Editar cartão" : "Novo cartão"}
      footer={
        <>
          <button className="btn ghost cartao-btn" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn primary cartao-btn" onClick={form.executar} disabled={form.ocupado} data-testid="salvar-cartao">
            {inicial ? "Atualizar" : "Cadastrar"}
          </button>
        </>
      }
    >
      <ErroApoio consultas={[[form.contas, OQUE.contas]]} />
      {erros._ && <div className="note warn">{erros._}</div>}
      <div className="fgrid g4">
        <Field label="Nome do cartão" req span={2} error={erros.nome}>
          <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} data-testid="cartao-nome" />
        </Field>
        <Field label="Dia do fechamento" req error={erros.dia_fechamento} hint="Mês sem esse dia fecha no último dia">
          <Input inputMode="numeric" value={f.fecha} onChange={(e) => set("fecha", digits(e.target.value, 2))} data-testid="cartao-fecha" />
        </Field>
        <Field label="Dia do vencimento" req error={erros.dia_vencimento} hint="Antes do fechamento, é lançado no mês seguinte">
          <Input inputMode="numeric" value={f.vence} onChange={(e) => set("vence", digits(e.target.value, 2))} data-testid="cartao-vence" />
        </Field>
        <Field label="Limite (R$)" error={erros.limite} hint="Vazio = sem controle de limite">
          <Input inputMode="decimal" value={f.limite} onChange={(e) => set("limite", e.target.value)} data-testid="cartao-limite" />
        </Field>
        <Field label="Conta que paga a fatura" span={2} error={erros.conta_pagamento_id} hint="Sugerida no momento do pagamento">
          <Select value={f.conta} onChange={(e) => set("conta", e.target.value)} placeholder="Selecionar no pagamento" options={(form.contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
        {inicial && (
          <Field label="Situação">
            <Select value={f.ativo ? "1" : "0"} onChange={(e) => set("ativo", e.target.value === "1")} options={[{ value: "1", label: "Ativo" }, { value: "0", label: "Inativo" }]} />
          </Field>
        )}
      </div>
    </Modal>
  );
}

function CompraModal({ cartao, onClose, onSaved }: { cartao: Cartao; onClose: () => void; onSaved: () => void }) {
  const form = useCompraCartaoForm(cartao, onSaved, onClose);
  const { f, set, erros } = form;
  return (
    <Modal
      open
      wide
      onClose={form.fechar}
      title={`Lançar compra no cartão ${cartao.nome}`}
      footer={
        <>
          <button className="btn ghost cartao-btn" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn primary cartao-btn" onClick={form.executar} disabled={form.ocupado} data-testid="salvar-compra">
            Lançar
          </button>
        </>
      }
    >
      <ErroApoio consultas={[[form.plano, OQUE.plano], [form.centros, OQUE.centros]]} />
      {erros._ && <div className="note warn">{erros._}</div>}
      <div className="fgrid g4">
        <Field label="Data da compra" req error={erros.data} hint="Após o fechamento, é lançada na fatura seguinte">
          <Input type="date" value={f.data} onChange={(e) => set("data", e.target.value)} />
        </Field>
        <Field label="Valor (R$)" req error={erros.valor}>
          <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} placeholder="0,00" data-testid="compra-valor" />
        </Field>
        <Field label="Parcelas" error={erros.parcelas} hint="Distribuído pelas faturas seguintes (n/N)">
          <Input inputMode="numeric" value={f.parcelas} onChange={(e) => set("parcelas", digits(e.target.value, 2))} data-testid="compra-parcelas" />
        </Field>
        <Field label="Descrição" req span={2} error={erros.descricao}>
          <Input value={f.descricao} onChange={(e) => set("descricao", e.target.value)} data-testid="compra-descricao" />
        </Field>
        <Field label="Plano de contas" req span={2} error={erros.plano_conta_id}>
          <SelectBusca value={f.plano} onChange={(e) => set("plano", e.target.value)} placeholder="Selecione" options={contasDoPlano(form.plano.data, "pagar").map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="compra-plano" />
        </Field>
        <Field label="Centro de custo" error={erros.centro_custo_id}>
          <Select value={f.centro} onChange={(e) => set("centro", e.target.value)} placeholder="Nenhum" options={(form.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
      </div>
    </Modal>
  );
}

function FaturaModal({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const celular = useModoUI() === "celular";
  const st = useFaturaDetalhe(id, onChanged, false);
  const f = st.f;
  const fechar = () => (st.limpar(), onClose());
  return (
    <>
      <Modal
        open
        wide
        onClose={fechar}
        title={f ? `Fatura ${f.cartao_nome} ${mesDaRef(f.ref)}` : "Fatura"}
        footer={
          f && (
            <>
              <button className="btn ghost cartao-btn" onClick={fechar}>
                Fechar janela
              </button>
              {st.can("financeiro.pagar.editar") && f.status === "aberta" && (
                <button className="btn primary cartao-btn" onClick={() => st.executarAgir("fechar")} disabled={st.agindo} data-testid="fechar-fatura">
                  Fechar fatura
                </button>
              )}
              {st.can("financeiro.pagar.editar") && f.status === "fechada" && (
                <button className="btn ghost cartao-btn" onClick={() => st.executarAgir("reabrir")} disabled={st.agindo} data-testid="reabrir-fatura">
                  Reabrir
                </button>
              )}
              {st.can("financeiro.baixar") && f.status === "fechada" && (
                <button className="btn primary cartao-btn" onClick={() => st.setPagando(true)} data-testid="pagar-fatura">
                  Pagar fatura
                </button>
              )}
            </>
          )
        }
      >
        {!f ? (
          erroDoDetalhe(st.q) ? <ErroCarregar q={st.q} oque="a fatura" /> : <Spinner />
        ) : (
          <>
            <ErroApoio consultas={[[st.contas, OQUE.contas]]} />
            <p className="hint">
              Fecha em {dataBRd(f.fechamento)} · vence em {dataBRd(f.vencimento)} · <SeloFatura status={f.status} />
              {f.paga_em && <> em {dataBRd(f.paga_em)}</>}
            </p>
            {/* no celular a lista vira cartões e o rodapé da tabela não vai junto: o total fica à vista aqui */}
            {celular && st.itensDaFatura.length > 0 && (
              <p className="hint">
                <b>Total da fatura</b>: <b className="num" data-testid="total-fatura">{brl(f.total)}</b>
              </p>
            )}
            {st.pagando && (
              <div className="fgrid g4" style={{ marginBottom: 12 }}>
                {st.erros._ && <div className="note warn">{st.erros._}</div>}
                <Field label="Pagar com a conta" error={st.erros.conta_bancaria_id}>
                  <Select value={st.pg.conta || st.sugerida} onChange={(e) => st.setPg((x) => ({ ...x, conta: e.target.value }))} placeholder="A da fatura" options={(st.contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} data-testid="pagar-conta" />
                </Field>
                <Field label="Data do pagamento" error={st.erros.data}>
                  <Input type="date" value={st.pg.data} onChange={(e) => st.setPg((x) => ({ ...x, data: e.target.value }))} data-testid="pagar-data" />
                </Field>
                <div style={{ display: "flex", alignItems: "flex-end", gap: 8 }}>
                  <button className="btn primary cartao-btn" onClick={st.executarPagar} disabled={st.pagandoAgora} data-testid="confirmar-pagamento">
                    Confirmar pagamento de {brl(f.total)}
                  </button>
                  <button className="btn ghost cartao-btn" onClick={() => st.setPagando(false)}>
                    Cancelar
                  </button>
                </div>
              </div>
            )}
            {st.itensDaFatura.length === 0 ? (
              <Empty icon={<CreditCard className="ic" />} title="Nenhuma compra nesta fatura" />
            ) : (
              <TabelaResponsiva
                rotulo="Itens da fatura"
                semEnvoltorioDesktop
                className="table-wrap"
                colunas={[
                  { id: "data", label: "Data", prioridade: 1 },
                  { id: "descricao", label: "Descrição", prioridade: 1 },
                  { id: "plano", label: "Plano de contas", prioridade: 3 },
                  { id: "parcela", label: "Parcela", prioridade: 2 },
                  { id: "valor", label: "Valor", prioridade: 1 },
                  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
                ]}
              >
                <table data-testid="itens-fatura">
                  <thead>
                    <tr>
                      <th>Data</th>
                      <th>Descrição</th>
                      <th>Plano de contas</th>
                      <th>Parcela</th>
                      <th className="r">Valor</th>
                      <ThAcoes />
                    </tr>
                  </thead>
                  <tbody>
                    {st.itensDaFatura.map((it) => (
                      <tr key={it.id} data-testid="item-fatura">
                        <td className="num">{dataBRd(it.data)}</td>
                        <td>
                          {it.descricao} {it.natureza === "estorno" && <span className="status sit-verde">Estorno</span>}
                          {it.natureza === "credito" && <span className="status sit-verde">Crédito</span>}
                        </td>
                        <td>{it.plano_conta}</td>
                        <td className="num">{it.parcelas > 1 ? `${it.parcela}/${it.parcelas}` : "À vista"}</td>
                        <td className="r num">{it.natureza === "compra" ? brl(it.valor) : `-${brl(it.valor)}`}</td>
                        <td className="r">
                          {st.can("financeiro.pagar.criar") && it.natureza === "compra" && Number(it.restante) > 0 && (
                            <button className="btn ghost cartao-btn" onClick={() => st.setEstornar(it)} data-testid="estornar-item">
                              Estornar
                            </button>
                          )}
                          {st.can("financeiro.pagar.editar") && it.natureza !== "credito" && (
                            <button className="icon-btn" onClick={() => st.setEditar(it)} aria-label={`Editar ${it.descricao}`} data-testid="editar-item">
                              <PencilSimple className="ic" />
                            </button>
                          )}
                          {st.can("financeiro.pagar.editar") && f.status === "aberta" && it.natureza !== "credito" && (
                            <button className="icon-btn" onClick={() => void st.excluir(it)} aria-label={`Excluir ${it.descricao}`}>
                              <Trash className="ic" />
                            </button>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                  <tfoot>
                    <tr>
                      <td colSpan={4}>
                        <b>Total da fatura</b>
                      </td>
                      <td className="r num" data-testid="total-fatura">
                        <b>{brl(f.total)}</b>
                      </td>
                      <td />
                    </tr>
                  </tfoot>
                </table>
              </TabelaResponsiva>
            )}
          </>
        )}
        {st.confirmNode}
      </Modal>
      {/* ao lado da fatura, não dentro: se as duas montam juntas (aparelho girado), a última aberta fica por cima */}
      {st.estornar && <EstornoModal item={st.estornar} onClose={() => st.setEstornar(null)} onSaved={() => (st.setEstornar(null), st.depois())} />}
      {st.editar && <ItemModal item={st.editar} onClose={() => st.setEditar(null)} onSaved={() => (st.setEditar(null), st.depois())} />}
    </>
  );
}

function EstornoModal({ item, onClose, onSaved }: { item: FaturaItem; onClose: () => void; onSaved: () => void }) {
  const form = useEstornoItemForm(item, onSaved, onClose);
  return (
    <Modal
      open
      onClose={form.fechar}
      title={`Estornar ${item.descricao}`}
      footer={
        <>
          <button className="btn ghost cartao-btn" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn primary cartao-btn" onClick={form.executar} disabled={form.ocupado} data-testid="confirmar-estorno">
            Estornar
          </button>
        </>
      }
    >
      {form.erros._ && <div className="note warn">{form.erros._}</div>}
      <p className="hint">Resta estornar {brl(item.restante)}. Compra parcelada: o estorno total cancela as parcelas futuras ainda abertas; o parcial é distribuído entre as restantes.</p>
      <div className="fgrid g4">
        <Field label="Valor do estorno (R$)" req error={form.erros.valor}>
          <Input inputMode="decimal" value={form.f.valor} onChange={(e) => form.setF((x) => ({ ...x, valor: e.target.value }))} data-testid="estorno-valor" />
        </Field>
        <Field label="Data do estorno" error={form.erros.data} hint="Define a fatura que recebe o crédito">
          <Input type="date" value={form.f.data} onChange={(e) => form.setF((x) => ({ ...x, data: e.target.value }))} />
        </Field>
      </div>
    </Modal>
  );
}

function ItemModal({ item, onClose, onSaved }: { item: FaturaItem; onClose: () => void; onSaved: () => void }) {
  const form = useEditarItemForm(item, onSaved, onClose);
  return (
    <Modal
      open
      onClose={form.fechar}
      title={`Editar ${item.descricao}`}
      footer={
        <>
          <button className="btn ghost cartao-btn" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn primary cartao-btn" onClick={form.executar} disabled={form.ocupado} data-testid="salvar-item">
            Salvar
          </button>
        </>
      }
    >
      <ErroApoio consultas={[[form.plano, OQUE.plano], [form.centros, OQUE.centros]]} />
      {form.erros._ && <div className="note warn">{form.erros._}</div>}
      {item.parcelas > 1 && <p className="hint">A alteração aplica-se a todas as parcelas da compra. Com o financeiro fechado no mês, não é possível.</p>}
      <div className="fgrid g4">
        <Field label="Descrição" req span={2} error={form.erros.descricao}>
          <Input value={form.f.descricao} onChange={(e) => form.setF((x) => ({ ...x, descricao: e.target.value }))} />
        </Field>
        <Field label="Plano de contas" req span={2} error={form.erros.plano_conta_id}>
          <SelectBusca value={form.f.plano} onChange={(e) => form.setF((x) => ({ ...x, plano: e.target.value }))} options={contasDoPlano(form.plano.data, "pagar").map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} />
        </Field>
        <Field label="Centro de custo" error={form.erros.centro_custo_id}>
          <Select value={form.f.centro} onChange={(e) => form.setF((x) => ({ ...x, centro: e.target.value }))} placeholder="Nenhum" options={(form.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
      </div>
    </Modal>
  );
}
