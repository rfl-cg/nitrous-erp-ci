import type { Schemas } from "@nitrous/api-client";
import { HandCoins } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../../lib/erro";
import { brl } from "../../lib/format";
import { n2, parseNum } from "../../lib/numeros";
import { api, useCan, useMe } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { Empty, Field, Input, Modal, Select, ThAcoes, useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { BuscaEntidade, dataBRd, EntidadeEscolhida, errosDe, FinTabs, hoje, OQUE, useFinContas, useFinFormas, type EntidadeSel } from "./comum";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";

/** OE-29b: adiantamento e crédito do cliente. O crédito paga contas a receber na baixa (modal de baixa) e aparece aqui com o extrato. */
const ROTULO: Record<string, string> = { estorno_devolucao: "Devolução desfeita", adiantamento: "Adiantamento", excedente: "Excedente", uso: "Pagou conta a receber", estorno_uso: "Baixa estornada", cancelamento: "Crédito cancelado", devolucao: "Devolvido em dinheiro" };

export function CreditoCliente() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [cliente, setCliente] = useState<EntidadeSel | null>(null);
  const [novo, setNovo] = useState(false);
  const [devolver, setDevolver] = useState<Schemas["CreditoCliente"] | null>(null);
  const lista = useQuery({ queryKey: ["fin-creditos"], queryFn: () => api.call(api.client.GET("/financeiro/creditos-cliente", { params: { query: { com_saldo: true } } })) });
  const extrato = useQuery({
    enabled: !!cliente,
    queryKey: ["fin-credito-extrato", cliente?.id],
    queryFn: () => api.call(api.client.GET("/financeiro/clientes/{id}/credito", { params: { path: { id: cliente!.id } } })),
  });
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["fin-creditos"] });
    qc.invalidateQueries({ queryKey: ["fin-credito-extrato"] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
    qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };
  const cancelar = async (c: Schemas["CreditoCliente"]) => {
    if (!(await confirm("Cancelar o crédito?", `O recebimento de ${brl(c.valor)} será estornado e o crédito será removido. Disponível apenas para crédito não utilizado.`, "Cancelar crédito", true))) return;
    try {
      await api.call(api.client.POST("/financeiro/creditos-cliente/{id}/cancelar", { params: { path: { id: c.id } } }));
      toast("Crédito cancelado");
      recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const desfazer = async (devolucaoId: string, c: Schemas["CreditoCliente"]) => {
    if (!(await confirm("Desfazer a devolução?", "A saída de dinheiro é estornada e o valor retorna ao saldo do crédito. Indisponível se a saída já foi conciliada com o extrato ou se o período está fechado.", "Desfazer devolução", true))) return;
    try {
      await api.call(api.client.POST("/financeiro/creditos-cliente/{id}/devolucoes/{devolucao_id}/desfazer", { params: { path: { id: c.id, devolucao_id: devolucaoId } } }));
      toast("Devolução desfeita");
      recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const podeNovo = can("financeiro.receber.criar") && can("financeiro.baixar");
  const clientes = lista.data?.clientes ?? [];
  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Crédito do cliente</h1>
        </div>
        {podeNovo && (
          <button className="btn primary" onClick={() => setNovo(true)} data-testid="novo-adiantamento">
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
            Saldo total: <b className="num" data-testid="credito-total">{brl(lista.data?.saldo_total ?? "0")}</b>
          </p>
        </header>
        <AvisoAtualizar q={lista} />
        <CorpoDaLista q={lista} oque="os créditos dos clientes" vazio={clientes.length === 0 ? <Empty icon={<HandCoins className="ic" />} title="Nenhum cliente com crédito" /> : null}>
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
                {clientes.map((c) => (
                  <tr key={c.cliente_id} data-testid="linha-credito-cliente">
                    <td>{c.cliente_nome}</td>
                    <td className="r num">{brl(c.saldo)}</td>
                    <td className="r">
                      <button className="btn ghost sm" onClick={() => setCliente({ id: c.cliente_id, nome: c.cliente_nome, tipo: "cliente" })}>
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
        {!cliente ? (
          <div className="fgrid g2">
            <BuscaEntidade tipo="cliente" onPick={setCliente} />
          </div>
        ) : (
          <>
            <p style={{ margin: "0 0 12px" }}>
              <b>{cliente.nome}</b> · saldo <b className="num" data-testid="extrato-saldo">{brl(extrato.data?.saldo ?? "0")}</b>{" "}
              <button className="btn ghost sm" onClick={() => setCliente(null)}>
                Alterar cliente
              </button>
            </p>
            <AvisoAtualizar q={extrato} />
            <CorpoDaLista q={extrato} oque="o extrato do crédito" vazio={(extrato.data?.linhas ?? []).length === 0 ? <Empty icon={<HandCoins className="ic" />} title="Este cliente ainda não tem crédito" /> : null}>
              {() => {
                const dados = extrato.data;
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
                            {ROTULO[l.tipo] ?? l.tipo}
                            <small style={{ display: "block", color: "var(--text-2)" }}>{l.descricao}</small>
                          </td>
                          <td className="r num">{parseNum(l.valor) > 0 ? "+" : ""}{brl(l.valor)}</td>
                          <td className="r num">{brl(l.saldo_apos)}</td>
                          <td className="r">
                            {l.tipo === "devolucao" && !l.desfeita && l.devolucao_id && can("financeiro.baixar") && (
                              <button className="btn ghost sm" onClick={() => { const c = dados.creditos.find((x) => x.id === l.credito_id); if (c) desfazer(l.devolucao_id ?? "", c); }} data-testid="desfazer-devolucao">
                                Desfazer
                              </button>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </TabelaResponsiva>
                {can("financeiro.baixar") && can("financeiro.pagar.criar") &&
                  dados.creditos
                    .filter((c) => !c.cancelado_em && parseNum(c.saldo) > 0)
                    .map((c) => (
                      <p key={c.id} style={{ margin: "8px 0 0" }}>
                        {ROTULO[c.origem]} de {brl(c.valor)} em {dataBRd(c.data)}: sobram {brl(c.saldo)}.{" "}
                        <button className="btn ghost sm" onClick={() => setDevolver(c)} data-testid="devolver-credito">
                          Restituir em dinheiro
                        </button>
                      </p>
                    ))}
                {can("financeiro.baixar") &&
                  dados.creditos
                    .filter((c) => !c.cancelado_em && parseNum(c.utilizado) === 0 && parseNum(c.devolvido) === 0)
                    .map((c) => (
                      <p key={c.id} style={{ margin: "8px 0 0" }}>
                        {ROTULO[c.origem]} de {brl(c.valor)} em {dataBRd(c.data)} ainda não foi usado.{" "}
                        <button className="btn ghost sm" onClick={() => cancelar(c)}>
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
      {novo && (
        <AdiantamentoModal
          inicial={cliente}
          onClose={() => setNovo(false)}
          onDone={(c) => {
            setNovo(false);
            setCliente(c);
            recarregar();
          }}
        />
      )}
      {devolver && (
        <DevolverModal
          credito={devolver}
          onClose={() => setDevolver(null)}
          onDone={() => {
            setDevolver(null);
            recarregar();
          }}
        />
      )}
      {node}
    </>
  );
}

function DevolverModal({ credito, onClose, onDone }: { credito: Schemas["CreditoCliente"]; onClose: () => void; onDone: () => void }) {
  const toast = useToast();
  const contas = useFinContas();
  const [f, setF] = useState({ valor: n2(parseNum(credito.saldo)), data: hoje(), conta: "", obs: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));
  const intencao = useIntencao();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const salvar = async () => {
    setErros({});
    const body: Schemas["DevolucaoCreditoInput"] = { valor: f.valor, data: f.data, conta_bancaria_id: f.conta || undefined, observacao: f.obs || undefined };
    try {
      const r = await comGerente((codigo_gerente) =>
        intencao({ id: credito.id, body }, (chave) => api.call(api.client.POST("/financeiro/creditos-cliente/{id}/devolver", { params: { path: { id: credito.id }, header: cabecalhoIdempotencia(chave) }, body: { ...body, codigo_gerente } }))),
      );
      if (!r) return;
      toast("Adiantamento devolvido: o valor foi debitado da conta e o saldo do crédito diminuiu");
      onDone();
    } catch (e) {
      setErros(errosDe(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique não devolve duas vezes
  return (
    <Modal
      open
      onClose={onClose}
      title="Restituir adiantamento em dinheiro"
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="confirmar-devolucao">
            Devolver
          </button>
        </>
      }
    >
      <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>
        {credito.cliente_nome} · saldo do crédito <b className="num">{brl(credito.saldo)}</b>
      </p>
      {gerenteNode}
      {erros._ && <div className="note warn">{erros._}</div>}
      <ErroApoio consultas={[[contas, OQUE.contas]]} />
      <div className="fgrid g2">
        <Field label="Valor a devolver (R$)" req error={erros.valor}>
          <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} />
        </Field>
        <Field label="Data da saída" req error={erros.data} hint="Não pode cair em período fechado">
          <Input type="date" value={f.data} onChange={(e) => set("data", e.target.value)} />
        </Field>
        <Field label="Conta bancária" error={erros.conta_bancaria_id} hint="Vazio = a da forma de pagamento" span={2}>
          <Select value={f.conta} onChange={(e) => set("conta", e.target.value)} placeholder="A da forma" options={(contas.data?.items ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))} />
        </Field>
        <Field label="Observação" span={2}>
          <Input value={f.obs} onChange={(e) => set("obs", e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}

function AdiantamentoModal({ inicial, onClose, onDone }: { inicial: EntidadeSel | null; onClose: () => void; onDone: (c: EntidadeSel) => void }) {
  const toast = useToast();
  const me = useMe();
  const contas = useFinContas();
  const formas = useFinFormas();
  const [cli, setCli] = useState<EntidadeSel | null>(inicial);
  const [f, setF] = useState({ valor: "", data: hoje(), conta: "", forma: "", obs: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));
  const lojaId = me.data?.loja_atual?.id;
  const salvar = async () => {
    setErros({});
    if (!cli) return setErros({ cliente_id: "Selecione o cliente." });
    const body: Schemas["AdiantamentoClienteInput"] = { cliente_id: cli.id, valor: f.valor, data: f.data, conta_bancaria_id: f.conta || undefined, forma_pagamento_id: f.forma || undefined, observacao: f.obs || undefined };
    try {
      await api.call(api.client.POST("/financeiro/creditos-cliente", { body }));
      toast(`Adiantamento de ${brl(parseNum(f.valor))} registrado: o valor foi convertido em crédito de ${cli.nome}`);
      onDone(cli);
    } catch (e) {
      setErros(errosDe(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique não registra dois adiantamentos
  return (
    <Modal
      open
      onClose={onClose}
      title="Registrar adiantamento"
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="confirmar-adiantamento">
            Registrar
          </button>
        </>
      }
    >
      {erros._ && <div className="note warn">{erros._}</div>}
      <ErroApoio consultas={[[contas, OQUE.contas], [formas, OQUE.formas]]} />
      <div className="fgrid g2">
        <Field como="grupo" label="Cliente" req span={2} error={erros.cliente_id}>
          <EntidadeEscolhida tipo="cliente" escolhida={cli} onPick={setCli} onLimpar={() => setCli(null)} rotulo="Alterar cliente" espalhado />
        </Field>
        <Field label="Valor recebido (R$)" req error={erros.valor}>
          <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} placeholder="0,00" data-testid="adiantamento-valor" />
        </Field>
        <Field label="Data do recebimento" req error={erros.data} hint="Não pode cair em período fechado">
          <Input type="date" value={f.data} onChange={(e) => set("data", e.target.value)} />
        </Field>
        <Field label="Conta bancária" error={erros.conta_bancaria_id} hint="Vazio = a da forma de pagamento">
          <Select value={f.conta} onChange={(e) => set("conta", e.target.value)} placeholder="A da forma" options={(contas.data?.items ?? []).filter((x) => x.ativo && (!lojaId || x.loja_ids.length === 0 || x.loja_ids.includes(lojaId))).map((x) => ({ value: x.id, label: x.nome }))} />
        </Field>
        <Field label="Forma de pagamento" error={erros.forma_pagamento_id}>
          <Select value={f.forma} onChange={(e) => set("forma", e.target.value)} placeholder="A primeira de recebimento" options={(formas.data ?? []).filter((x) => x.ativo && x.disponivel_em !== "pagar").map((x) => ({ value: x.id, label: x.nome }))} />
        </Field>
        <Field label="Observação" span={2}>
          <Input value={f.obs} onChange={(e) => set("obs", e.target.value)} />
        </Field>
      </div>
    </Modal>
  );
}
