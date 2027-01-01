import { HandCoins } from "@phosphor-icons/react";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { Empty, Field, Input, Select, ThAcoes } from "../../ui/ui";
import { CarregarMais, ContagemLista, TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, estadoDaLista } from "../../ui/ErroCarregar";
import { dataBRd, EntidadeEscolhida, FinTabs, OQUE } from "./comum";
import { SITUACAO_ADIANTAMENTO, useAdiantamentos } from "./adiantamentos-regras";

/** FIN-10: adiantamento a fornecedor. O dinheiro sai uma vez da conta e vira crédito do fornecedor, que abate as próximas contas a pagar. */
const AdiantamentosCelular = lazy(() => import("./celular/AdiantamentosCelular"));

export function AdiantamentosLista() {
  return <VistaPorModo celular={<AdiantamentosCelular />} mesa={<AdiantamentosListaMesa />} />;
}

function AdiantamentosListaMesa() {
  const st = useAdiantamentos(false);

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Adiantamentos a fornecedores</h1>
        </div>
      </div>
      <FinTabs />
      <div className="fin-banner reveal">
        <HandCoins className="ic" />
        <div>
          <b>O pagamento antecipado sai da conta uma só vez e vira crédito do fornecedor.</b> Na baixa de uma conta a pagar desse fornecedor, use «Abater adiantamento»: o saldo da conta diminui sem nova saída de dinheiro.
        </div>
      </div>
      {st.podeAdiantar && (
        <div className="form-body" style={{ paddingBottom: 0 }}>
          {st.erros._ && <div className="note warn">{st.erros._}</div>}
          <ErroApoio consultas={[[st.contas, OQUE.contas], [st.formas, OQUE.formas]]} />
          <section className="fsec reveal">
            <header>
              <h2>Pagar adiantado</h2>
              <p>Fornecedor, valor e conta de origem</p>
            </header>
            <div className="fgrid g4">
              <Field como="grupo" label="Fornecedor" req span={2} error={st.erros.fornecedor_id}>
                <EntidadeEscolhida
                  tipo="fornecedor"
                  escolhida={st.forn}
                  onPick={st.setForn}
                  onLimpar={() => st.setForn(null)}
                  rotulo="Alterar fornecedor"
                  espalhado
                />
              </Field>
              <Field label="Valor (R$)" req error={st.erros.valor}>
                <Input inputMode="decimal" value={st.f.valor} onChange={(e) => st.set("valor", e.target.value)} placeholder="0,00" data-testid="adiantamento-valor" />
              </Field>
              <Field label="Data do pagamento" req error={st.erros.data}>
                <Input type="date" value={st.f.data} onChange={(e) => st.set("data", e.target.value)} />
              </Field>
              <Field label="Conta bancária" req error={st.erros.conta_bancaria_id}>
                <Select value={st.f.conta || st.contasLoja[0]?.id || ""} onChange={(e) => st.set("conta", e.target.value)} options={st.contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="adiantamento-conta" />
              </Field>
              <Field label="Forma de pagamento" req error={st.erros.forma_pagamento_id}>
                <Select value={st.f.forma || st.formasOk[0]?.id || ""} onChange={(e) => st.set("forma", e.target.value)} options={st.formasOk.map((x) => ({ value: x.id, label: x.nome }))} />
              </Field>
              <Field label="Observações" span={2}>
                <Input value={st.f.obs} onChange={(e) => st.set("obs", e.target.value)} />
              </Field>
            </div>
          </section>
          <div className="savebar" style={{ marginLeft: 0, justifyContent: "flex-end" }}>
            <button className="btn primary" onClick={st.salvar} disabled={st.salvando} aria-busy={st.salvando} data-testid="adiantamento-salvar">
              Pagar adiantado
            </button>
          </div>
        </div>
      )}

      <section className="fsec reveal" style={{ marginTop: 18 }}>
        <header>
          <h2>Adiantamentos pagos</h2>
          <ContagemLista lista={st.lista} />
          <p>
            Crédito disponível: <b className="num" data-testid="adiantamento-saldo-total">{brl(st.lista.data?.saldo_total ?? "0")}</b>
          </p>
        </header>
        <AvisoAtualizar q={st.lista} />
        <CorpoDaLista
          q={st.lista}
          oque="os adiantamentos"
          vazio={st.itens.length === 0 ? <Empty icon={<HandCoins className="ic" />} title="Nenhum adiantamento ainda" /> : null}
        >
          <TabelaResponsiva
            rotulo="Adiantamentos pagos"
            paginada
            semEnvoltorioDesktop
            className="table-wrap"
            colunas={[
              { id: "data", label: "Data", prioridade: 1 },
              { id: "forn", label: "Fornecedor", prioridade: 1 },
              { id: "valor", label: "Valor", prioridade: 1 },
              { id: "saldo", label: "Saldo", prioridade: 1 },
              { id: "conta", label: "Conta", prioridade: 2 },
              { id: "sit", label: "Situação", prioridade: 1 },
              { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
            ]}
          >
            <table>
              <thead>
                <tr>
                  <th>Data</th>
                  <th>Fornecedor</th>
                  <th className="r">Valor</th>
                  <th className="r">Saldo</th>
                  <th>Conta</th>
                  <th>Situação</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {st.itens.map((a) => (
                  <tr key={a.id} data-testid="linha-adiantamento">
                    <td className="num">{dataBRd(a.data)}</td>
                    <td>{a.fornecedor_nome}</td>
                    <td className="r num">{brl(a.valor)}</td>
                    <td className="r num">{brl(a.saldo)}</td>
                    <td>{a.conta_nome}</td>
                    <td>{SITUACAO_ADIANTAMENTO[a.situacao]?.rotulo ?? a.situacao}</td>
                    <td className="r">
                      {st.podeAdiantar && a.situacao === "ativo" && a.saldo === a.valor && (
                        <button className="btn ghost" onClick={() => void st.estornar(a)} disabled={st.estornando} aria-label={`Estornar adiantamento de ${a.fornecedor_nome}`}>
                          Estornar
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </CorpoDaLista>
        {/* ContagemLista já diz «200 de N» no título; o aviso do CarregarMais repetiria */}
        {estadoDaLista(st.lista, st.itens.length === 0) === "ok" && <CarregarMais lista={st.lista} avisarCorte={false} />}
      </section>
      {st.confirmNode}
      {st.gerenteNode}
    </>
  );
}
