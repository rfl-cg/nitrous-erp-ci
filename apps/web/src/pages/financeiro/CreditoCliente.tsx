import type { Schemas } from "@nitrous/api-client";
import { HandCoins } from "@phosphor-icons/react";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { parseNum } from "../../lib/numeros";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { Empty, Field, Input, Modal, Select, ThAcoes } from "../../ui/ui";
import { BuscaEntidade, dataBRd, EntidadeEscolhida, FinTabs, OQUE, type EntidadeSel } from "./comum";
import {
  ROTULO_CREDITO,
  useAdiantamentoClienteForm,
  useCreditoCliente,
  useDevolverCredito,
} from "./credito-cliente-regras";

/** OE-29b: adiantamento e crédito do cliente. O crédito paga contas a receber na baixa (modal de baixa) e aparece aqui com o extrato. */
const CreditoClienteCelular = lazy(() => import("./celular/CreditoClienteCelular"));

export function CreditoCliente() {
  return <VistaPorModo celular={<CreditoClienteCelular />} mesa={<CreditoClienteMesa />} />;
}

function CreditoClienteMesa() {
  const st = useCreditoCliente(false);
  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Crédito do cliente</h1>
        </div>
        {st.podeNovo && (
          <button className="btn primary" onClick={() => st.setNovo(true)} data-testid="novo-adiantamento">
            Registrar adiantamento
          </button>
        )}
      </div>
      <FinTabs />
      <div className="fin-banner reveal">
        <HandCoins className="ic" />
        <div>
          <b>O valor adiantado é creditado imediatamente na conta bancária, mas ainda não é receita.</b> Ele é convertido em crédito do cliente e usado na baixa de uma conta a receber (opção «Pagar com o crédito do cliente»): a baixa quita a conta sem movimentar o caixa, e a receita é reconhecida nela.
        </div>
      </div>
      <section className="fsec reveal">
        <header>
          <h2>Clientes com crédito</h2>
          <p>
            Saldo total: <b className="num" data-testid="credito-total">{brl(st.lista.data?.saldo_total ?? "0")}</b>
          </p>
        </header>
        <AvisoAtualizar q={st.lista} />
        <CorpoDaLista q={st.lista} oque="os créditos dos clientes" vazio={st.clientes.length === 0 ? <Empty icon={<HandCoins className="ic" />} title="Nenhum cliente com crédito" /> : null}>
          <TabelaResponsiva rotulo="Clientes com crédito" semEnvoltorioDesktop className="table-wrap" colunas={[{ id: "cliente", label: "Cliente", prioridade: 1 }, { id: "saldo", label: "Saldo", prioridade: 1 }, { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" }]}>
            <table>
              <thead>
                <tr>
                  <th>Cliente</th>
                  <th className="r">Saldo</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {st.clientes.map((c) => (
                  <tr key={c.cliente_id} data-testid="linha-credito-cliente">
                    <td>{c.cliente_nome}</td>
                    <td className="r num">{brl(c.saldo)}</td>
                    <td className="r">
                      <button className="btn ghost sm" onClick={() => st.setCliente({ id: c.cliente_id, nome: c.cliente_nome, tipo: "cliente" })}>
                        Ver extrato
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </CorpoDaLista>
      </section>
      <section className="fsec reveal" style={{ marginTop: 18 }}>
        <header>
          <h2>Extrato do cliente</h2>
          <p>Entradas, usos e estornos, com o saldo acumulado</p>
        </header>
        {!st.cliente ? (
          <div className="fgrid g2">
            <BuscaEntidade tipo="cliente" onPick={st.setCliente} />
          </div>
        ) : (
          <>
            <p style={{ margin: "0 0 12px" }}>
              <b>{st.cliente.nome}</b> · saldo <b className="num" data-testid="extrato-saldo">{brl(st.extrato.data?.saldo ?? "0")}</b>{" "}
              <button className="btn ghost sm" onClick={() => st.setCliente(null)}>
                Alterar cliente
              </button>
            </p>
            <AvisoAtualizar q={st.extrato} />
            <CorpoDaLista q={st.extrato} oque="o extrato do crédito" vazio={(st.extrato.data?.linhas ?? []).length === 0 ? <Empty icon={<HandCoins className="ic" />} title="Este cliente ainda não tem crédito" /> : null}>
              {() => {
                const dados = st.extrato.data;
                if (!dados) return null;
                return (
                  <>
                    <TabelaResponsiva rotulo="Extrato do crédito" semEnvoltorioDesktop className="table-wrap" colunas={[{ id: "data", label: "Data", prioridade: 1 }, { id: "mov", label: "Movimento", prioridade: 1 }, { id: "valor", label: "Valor", prioridade: 1 }, { id: "saldo", label: "Saldo", prioridade: 1 }, { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" }]}>
                      <table>
                        <thead>
                          <tr>
                            <th>Data</th>
                            <th>Movimento</th>
                            <th className="r">Valor</th>
                            <th className="r">Saldo</th>
                            <ThAcoes />
                          </tr>
                        </thead>
                        <tbody>
                          {dados.linhas.map((l, i) => (
                            <tr key={i} data-testid="linha-extrato-credito">
                              <td className="num">{dataBRd(l.data)}</td>
                              <td>
                                {ROTULO_CREDITO[l.tipo] ?? l.tipo}
                                <small style={{ display: "block", color: "var(--text-2)" }}>{l.descricao}</small>
                              </td>
                              <td className="r num">
                                {parseNum(l.valor) > 0 ? "+" : ""}
                                {brl(l.valor)}
                              </td>
                              <td className="r num">{brl(l.saldo_apos)}</td>
                              <td className="r">
                                {l.tipo === "devolucao" && !l.desfeita && l.devolucao_id && st.can("financeiro.baixar") && (
                                  <button
                                    className="btn ghost sm"
                                    onClick={() => {
                                      const c = dados.creditos.find((x) => x.id === l.credito_id);
                                      if (c) void st.desfazer(l.devolucao_id ?? "", c);
                                    }}
                                    data-testid="desfazer-devolucao"
                                  >
                                    Desfazer
                                  </button>
                                )}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </TabelaResponsiva>
                    {st.can("financeiro.baixar") &&
                      st.can("financeiro.pagar.criar") &&
                      dados.creditos
                        .filter((c) => !c.cancelado_em && parseNum(c.saldo) > 0)
                        .map((c) => (
                          <p key={c.id} style={{ margin: "8px 0 0" }}>
                            {ROTULO_CREDITO[c.origem]} de {brl(c.valor)} em {dataBRd(c.data)}: sobram {brl(c.saldo)}.{" "}
                            <button className="btn ghost sm" onClick={() => st.setDevolver(c)} data-testid="devolver-credito">
                              Restituir em dinheiro
                            </button>
                          </p>
                        ))}
                    {st.can("financeiro.baixar") &&
                      dados.creditos
                        .filter((c) => !c.cancelado_em && parseNum(c.utilizado) === 0 && parseNum(c.devolvido) === 0)
                        .map((c) => (
                          <p key={c.id} style={{ margin: "8px 0 0" }}>
                            {ROTULO_CREDITO[c.origem]} de {brl(c.valor)} em {dataBRd(c.data)} ainda não foi usado.{" "}
                            <button className="btn ghost sm" onClick={() => void st.cancelar(c)}>
                              Cancelar crédito
                            </button>
                          </p>
                        ))}
                  </>
                );
              }}
            </CorpoDaLista>
          </>
        )}
      </section>
      {st.novo && (
        <AdiantamentoModal
          inicial={st.cliente}
          onClose={() => st.setNovo(false)}
          onDone={(c) => {
            st.setNovo(false);
            st.setCliente(c);
            st.recarregar();
          }}
        />
      )}
      {st.devolver && (
        <DevolverModal
          credito={st.devolver}
          onClose={() => st.setDevolver(null)}
          onDone={() => {
            st.setDevolver(null);
            st.recarregar();
          }}
        />
      )}
      {st.confirmNode}
    </>
  );
}

function DevolverModal({ credito, onClose, onDone }: { credito: Schemas["CreditoCliente"]; onClose: () => void; onDone: () => void }) {
  const form = useDevolverCredito(credito, onDone, onClose);
  return (
    <Modal
      open
      onClose={form.fechar}
      title="Restituir adiantamento em dinheiro"
      footer={
        <>
          <button className="btn ghost" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={form.executar} disabled={form.ocupado} aria-busy={form.ocupado} data-testid="confirmar-devolucao">
            Devolver
          </button>
        </>
      }
    >
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
        {credito.cliente_nome} · saldo do crédito <b className="num">{brl(credito.saldo)}</b>
      </p>
      {form.gerenteNode}
      {form.erros._ && <div className="note warn">{form.erros._}</div>}
      <ErroApoio consultas={[[form.contas, OQUE.contas]]} />
      <div className="fgrid g2">
        <Field label="Valor a devolver (R$)" req error={form.erros.valor}>
          <Input inputMode="decimal" value={form.f.valor} onChange={(e) => form.set("valor", e.target.value)} />
        </Field>
        <Field label="Data da saída" req error={form.erros.data} hint="Não pode cair em período fechado">
          <Input type="date" value={form.f.data} onChange={(e) => form.set("data", e.target.value)} />
        </Field>
        <Field label="Conta bancária" error={form.erros.conta_bancaria_id} hint="Vazio = a da forma de pagamento" span={2}>
          <Select value={form.f.conta} onChange={(e) => form.set("conta", e.target.value)} placeholder="A da forma" options={(form.contas.data?.items ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))} />
        </Field>
        <Field label="Observação" span={2}>
          <Input value={form.f.obs} onChange={(e) => form.set("obs", e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}

function AdiantamentoModal({ inicial, onClose, onDone }: { inicial: EntidadeSel | null; onClose: () => void; onDone: (c: EntidadeSel) => void }) {
  const form = useAdiantamentoClienteForm(inicial, onDone, onClose);
  return (
    <Modal
      open
      onClose={form.fechar}
      title="Registrar adiantamento"
      footer={
        <>
          <button className="btn ghost" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={form.executar} disabled={form.ocupado} aria-busy={form.ocupado} data-testid="confirmar-adiantamento">
            Registrar
          </button>
        </>
      }
    >
      {form.erros._ && <div className="note warn">{form.erros._}</div>}
      <ErroApoio consultas={[[form.contas, OQUE.contas], [form.formas, OQUE.formas]]} />
      <div className="fgrid g2">
        <Field como="grupo" label="Cliente" req span={2} error={form.erros.cliente_id}>
          <EntidadeEscolhida tipo="cliente" escolhida={form.cli} onPick={form.setCli} onLimpar={() => form.setCli(null)} rotulo="Alterar cliente" espalhado />
        </Field>
        <Field label="Valor recebido (R$)" req error={form.erros.valor}>
          <Input inputMode="decimal" value={form.f.valor} onChange={(e) => form.set("valor", e.target.value)} placeholder="0,00" data-testid="adiantamento-valor" />
        </Field>
        <Field label="Data do recebimento" req error={form.erros.data} hint="Não pode cair em período fechado">
          <Input type="date" value={form.f.data} onChange={(e) => form.set("data", e.target.value)} />
        </Field>
        <Field label="Conta bancária" error={form.erros.conta_bancaria_id} hint="Vazio = a da forma de pagamento">
          <Select
            value={form.f.conta}
            onChange={(e) => form.set("conta", e.target.value)}
            placeholder="A da forma"
            options={(form.contas.data?.items ?? []).filter((x) => x.ativo && (!form.lojaId || x.loja_ids.length === 0 || x.loja_ids.includes(form.lojaId))).map((x) => ({ value: x.id, label: x.nome }))}
          />
        </Field>
        <Field label="Forma de pagamento" error={form.erros.forma_pagamento_id}>
          <Select value={form.f.forma} onChange={(e) => form.set("forma", e.target.value)} placeholder="A primeira de recebimento" options={(form.formas.data ?? []).filter((x) => x.ativo && x.disponivel_em !== "pagar").map((x) => ({ value: x.id, label: x.nome }))} />
        </Field>
        <Field label="Observação" span={2}>
          <Input value={form.f.obs} onChange={(e) => form.set("obs", e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}
