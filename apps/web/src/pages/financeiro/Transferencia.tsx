import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ArrowsLeftRight, Trash } from "@phosphor-icons/react";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { Empty, Field, Input, Select, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { dataBRd, EntidadeEscolhida, FinTabs, OQUE, type EntidadeTipo } from "./comum";
import { SelectBusca } from "../../ui/SelectBusca";
import { TIPOS_TRANSF, useTransferencia, type EntidadeTransf } from "./transferencia-regras";

const TransferenciaCelular = lazy(() => import("./celular/TransferenciaCelular"));

export function Transferencia() {
  return <VistaPorModo celular={<TransferenciaCelular />} mesa={<TransferenciaMesa />} />;
}

/** «Tipo de entidade» e a busca: com quem o valor foi movimentado, opcional, em cada lado. */
function CamposEntidade({ lado, valor, onChange, erro }: { lado: "origem" | "destino"; valor: EntidadeTransf; onChange: (v: EntidadeTransf) => void; erro?: string }) {
  const rotulo = TIPOS_TRANSF.find((t) => t.value === valor.tipo)?.label ?? "";
  return (
    <>
      <Field label="Tipo de entidade">
        <Select value={valor.tipo} onChange={(e) => onChange({ tipo: e.target.value as EntidadeTipo, sel: null })} options={TIPOS_TRANSF} data-testid={`transf-tipo-${lado}`} />
      </Field>
      <Field como="grupo" label={rotulo} hint="Contraparte da movimentação. Opcional" span={2} error={erro}>
        <div data-testid={`transf-entidade-${lado}`}>
          <EntidadeEscolhida
            tipo={valor.tipo}
            escolhida={valor.sel}
            onPick={(sel) => onChange({ ...valor, sel })}
            onLimpar={() => onChange({ ...valor, sel: null })}
            rotulo={`Alterar a entidade ${lado === "origem" ? "da origem" : "do destino"}`}
            espalhado
          />
        </div>
      </Field>
    </>
  );
}

function TransferenciaMesa() {
  const st = useTransferencia({ protegido: false, confirmarAntes: false });

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Transferência entre contas</h1>
        </div>
      </div>
      <FinTabs />
      <div className="fin-banner reveal">
        <ArrowsLeftRight className="ic" />
        <div>
          <b>O valor sai da conta de origem como despesa e entra na conta de destino como receita, em um único passo.</b> Os dois lançamentos são criados já quitados, com o plano de contas Ajuste de caixa (1.5.2 e 2.3.1), salvo seleção de outro.
        </div>
      </div>
      {st.podeTransferir && (
        <div className="form-body" style={{ paddingBottom: 0 }}>
          {st.erros._ && <div className="note warn">{st.erros._}</div>}
          <ErroApoio consultas={[[st.contas, OQUE.contas], [st.plano, OQUE.plano], [st.centros, OQUE.centros], [st.formas, OQUE.formas]]} />
          <section className="fsec reveal">
            <header>
              <h2>Origem do valor</h2>
              <p>A conta de origem é debitada: é registrada uma despesa no valor da transferência</p>
            </header>
            <div className="fgrid g4">
              <Field label="Conta de origem" req error={st.erros.conta_origem_id}>
                <Select value={st.f.origem} onChange={(e) => st.set("origem", e.target.value)} placeholder="Selecione" options={st.contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="transf-origem" />
              </Field>
              <Field label="Plano de contas" hint="Padrão: 1.5.2 Ajuste de caixa" span={2} error={st.erros.plano_conta_id}>
                <SelectBusca value={st.f.planoO} onChange={(e) => st.set("planoO", e.target.value)} placeholder="1.5.2 - Ajuste de caixa" options={st.planosPag.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} />
              </Field>
              <Field label="Centro de custo">
                <Select value={st.f.centroO} onChange={(e) => st.set("centroO", e.target.value)} placeholder="Nenhum" options={(st.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
              </Field>
              <CamposEntidade lado="origem" valor={st.entO} onChange={st.setEntO} erro={st.erros.pessoa_id} />
            </div>
          </section>
          <section className="fsec reveal">
            <header>
              <h2>Destino do valor</h2>
              <p>A conta de destino é creditada: é registrada uma receita no mesmo valor</p>
            </header>
            <div className="fgrid g4">
              <Field label="Conta de destino" req error={st.erros.conta_destino_id}>
                <Select value={st.f.destino} onChange={(e) => st.set("destino", e.target.value)} placeholder="Selecione" options={st.contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="transf-destino" />
              </Field>
              <Field label="Plano de contas" hint="Padrão: 2.3.1 Ajuste de caixa" span={2} error={st.erros.destino_plano_conta_id}>
                <SelectBusca value={st.f.planoD} onChange={(e) => st.set("planoD", e.target.value)} placeholder="2.3.1 - Ajuste de caixa" options={st.planosRec.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} />
              </Field>
              <Field label="Centro de custo">
                <Select value={st.f.centroD} onChange={(e) => st.set("centroD", e.target.value)} placeholder="Nenhum" options={(st.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
              </Field>
              <CamposEntidade lado="destino" valor={st.entD} onChange={st.setEntD} erro={st.erros.destino_pessoa_id} />
            </div>
          </section>
          <section className="fsec reveal">
            <header>
              <h2>Informe os dados da transferência</h2>
              <p>Valor, forma de pagamento e datas dos dois lançamentos gerados</p>
            </header>
            <div className="fgrid g4">
              <Field label="Valor (R$)" req error={st.erros.valor}>
                <Input inputMode="decimal" value={st.f.valor} onChange={(e) => st.set("valor", e.target.value)} placeholder="0,00" data-testid="transf-valor" />
              </Field>
              <Field label="Forma de pagamento" req error={st.erros.forma_pagamento_id} hint="Apenas formas de pagamento e recebimento">
                <Select value={st.f.forma || st.formasOk[0]?.id || ""} onChange={(e) => st.set("forma", e.target.value)} options={st.formasOk.map((x) => ({ value: x.id, label: x.nome }))} />
              </Field>
              <Field label="Vencimento" req error={st.erros.vencimento} hint="Data da transferência">
                <Input type="date" value={st.f.venc} onChange={(e) => st.set("venc", e.target.value)} />
              </Field>
              <Field label="Data de competência" req error={st.erros.competencia}>
                <Input type="date" value={st.f.comp} onChange={(e) => st.set("comp", e.target.value)} />
              </Field>
              <Field label="Descrição" req span={2} error={st.erros.descricao}>
                <Input value={st.f.desc} onChange={(e) => st.set("desc", e.target.value)} />
              </Field>
              <Field label="Observações" span={2}>
                <Input value={st.f.obs} onChange={(e) => st.set("obs", e.target.value)} />
              </Field>
            </div>
          </section>
          <div className="savebar" style={{ marginLeft: 0, justifyContent: "flex-end" }}>
            <button className="btn primary" onClick={st.salvar} disabled={st.salvando} aria-busy={st.salvando} data-testid="transferir">
              Transferir
            </button>
          </div>
        </div>
      )}

      <section className="fsec reveal" style={{ marginTop: 18 }}>
        <header>
          <h2>Transferências realizadas</h2>
          <p>As mais recentes da loja ativa</p>
        </header>
        <AvisoAtualizar q={st.lista} />
        <CorpoDaLista
          q={st.lista}
          oque="as transferências"
          vazio={(st.lista.data?.items ?? []).length === 0 ? <Empty icon={<ArrowsLeftRight className="ic" />} title="Nenhuma transferência ainda" /> : null}
        >
          <TabelaResponsiva
            rotulo="Transferências realizadas"
            semEnvoltorioDesktop
            className="table-wrap"
            colunas={[
              { id: "data", label: "Data", prioridade: 1 },
              { id: "descricao", label: "Descrição", prioridade: 1 },
              { id: "de", label: "De", prioridade: 1 },
              { id: "para", label: "Para", prioridade: 1 },
              { id: "valor", label: "Valor", prioridade: 1 },
              { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
            ]}
          >
            <table>
              <thead>
                <tr>
                  <th>Data</th>
                  <th>Descrição</th>
                  <th>De</th>
                  <th>Para</th>
                  <th className="r">Valor</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {(st.lista.data?.items ?? []).map((t) => (
                  <tr key={t.id} data-testid="linha-transferencia">
                    <td className="num">{dataBRd(t.data)}</td>
                    <td>{t.descricao}</td>
                    <td>{t.conta_origem}</td>
                    <td>{t.conta_destino}</td>
                    <td className="r num">{brl(t.valor)}</td>
                    <td className="r">
                      {st.podeDesfazer && (
                        <button className="icon-btn" onClick={() => void st.desfazer(t.id)} disabled={st.desfazendo} aria-label={`Desfazer transferência de ${t.descricao}`}>
                          <Trash className="ic" />
                        </button>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </CorpoDaLista>
      </section>
      {st.confirmNode}
    </>
  );
}
