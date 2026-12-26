import { msgErroSimples } from "../../lib/erro";
import type { Schemas } from "@nitrous/api-client";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ArrowsLeftRight, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { Empty, Field, Input, Select, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../ui/ErroCarregar";
import { dataBRd, EntidadeEscolhida, ENTIDADES, errosDe, FinTabs, hoje, OQUE, useFinContas, useFinFormas, useFinPlano, type EntidadeSel, type EntidadeTipo } from "./comum";
import { useCentros } from "../../lib/listas-apoio";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { useIrParaErro } from "../../lib/ir-para-erro";
import { SelectBusca } from "../../ui/SelectBusca";

type Entidade = { tipo: EntidadeTipo; sel: EntidadeSel | null };
const SEM_ENTIDADE: Entidade = { tipo: "cliente", sel: null };
// a transferência liga uma pessoa (a API não recebe funcionário)
const TIPOS = ENTIDADES.filter((e) => e.value !== "funcionario");

/** «Tipo de entidade» e a busca: com quem o valor foi movimentado, opcional, em cada lado. */
function CamposEntidade({ lado, valor, onChange, erro }: { lado: "origem" | "destino"; valor: Entidade; onChange: (v: Entidade) => void; erro?: string }) {
  const rotulo = TIPOS.find((t) => t.value === valor.tipo)?.label ?? "";
  return (
    <>
      <Field label="Tipo de entidade">
        <Select value={valor.tipo} onChange={(e) => onChange({ tipo: e.target.value as EntidadeTipo, sel: null })} options={TIPOS} data-testid={`transf-tipo-${lado}`} />
      </Field>
      <Field como="grupo" label={rotulo} hint="Com quem o valor foi movimentado. Opcional" span={2} error={erro}>
        <div data-testid={`transf-entidade-${lado}`}>
          <EntidadeEscolhida tipo={valor.tipo} escolhida={valor.sel} onPick={(sel) => onChange({ ...valor, sel })} onLimpar={() => onChange({ ...valor, sel: null })} rotulo={`Trocar quem está no lado ${lado === "origem" ? "da origem" : "do destino"}`} espalhado />
        </div>
      </Field>
    </>
  );
}

export function Transferencia() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const { confirm, node } = useConfirm();
  const contas = useFinContas();
  const formas = useFinFormas();
  const plano = useFinPlano();
  const centros = useCentros();
  const vazio = { origem: "", planoO: "", centroO: "", destino: "", planoD: "", centroD: "", valor: "", forma: "", venc: hoje(), comp: hoje(), desc: "Transferência entre contas", obs: "" };
  const [f, setF] = useState(vazio);
  const [entO, setEntO] = useState<Entidade>(SEM_ENTIDADE);
  const [entD, setEntD] = useState<Entidade>(SEM_ENTIDADE);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro();
  const intencao = useIntencao();
  const set = (k: keyof typeof vazio, v: string) => setF((x) => ({ ...x, [k]: v }));
  const lojaId = me.data?.loja_atual?.id;
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));
  const formasOk = (formas.data ?? []).filter((x) => x.ativo && x.disponivel_em === "pagar_receber");
  const lista = useQuery({ queryKey: ["fin-transferencias"], queryFn: () => api.call(api.client.GET("/financeiro/transferencias", { params: { query: {} } })) });
  const planosPag = (plano.data ?? []).filter((p) => p.nivel === 3 && p.movimentacao === "pagamento" && p.ativo);
  const planosRec = (plano.data ?? []).filter((p) => p.nivel === 3 && p.movimentacao === "recebimento" && p.ativo);

  const salvar = async () => {
    setErros({});
    const body: Schemas["TransferenciaContasInput"] = {
      conta_origem_id: f.origem,
      plano_origem_id: f.planoO || undefined,
      centro_origem_id: f.centroO || undefined,
      pessoa_origem_id: entO.sel?.id,
      conta_destino_id: f.destino,
      plano_destino_id: f.planoD || undefined,
      centro_destino_id: f.centroD || undefined,
      pessoa_destino_id: entD.sel?.id,
      valor: f.valor,
      forma_pagamento_id: f.forma || formasOk[0]?.id || "",
      vencimento: f.venc,
      competencia: f.comp,
      descricao: f.desc,
      observacao: f.obs || undefined,
    };
    try {
      await intencao(body, (chave) => api.call(api.client.POST("/financeiro/transferencias", { params: { header: cabecalhoIdempotencia(chave) }, body })));
      toast("Transferência feita: dois lançamentos quitados");
      setF({ ...vazio, venc: hoje(), comp: hoje() });
      setEntO(SEM_ENTIDADE);
      setEntD(SEM_ENTIDADE);
      qc.invalidateQueries({ queryKey: ["fin-transferencias"] });
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
      qc.invalidateQueries({ queryKey: ["receber"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
    } catch (e) {
      setErros(errosDe(e));
      irParaErro();
    }
  };
  const desfazer = async (id: string) => {
    if (!(await confirm("Desfazer a transferência?", "Os dois lançamentos são estornados e excluídos; o dinheiro volta para a conta de origem.", "Desfazer", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/transferencias/{id}", { params: { path: { id } } }));
      toast("Transferência desfeita");
      qc.invalidateQueries({ queryKey: ["fin-transferencias"] });
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };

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
          <b>O valor sai da conta de origem como despesa e entra na conta de destino como receita, em um único passo.</b> Os dois lançamentos nascem quitados, com o plano de contas Ajuste de caixa (1.5.2 e 2.3.1), a menos que você escolha outro.
        </div>
      </div>
      {can("financeiro.pagar.criar") && can("financeiro.receber.criar") && can("financeiro.baixar") && (
        <div className="form-body" style={{ paddingBottom: 0 }}>
          {erros._ && <div className="note warn">{erros._}</div>}
          <ErroApoio consultas={[[contas, OQUE.contas], [plano, OQUE.plano], [centros, OQUE.centros], [formas, OQUE.formas]]} />
          <section className="fsec reveal">
            <header>
              <h2>De onde sai o dinheiro</h2>
              <p>A conta de origem é debitada: sai uma despesa no valor da transferência</p>
            </header>
            <div className="fgrid g4">
              <Field label="Conta de origem" req error={erros.conta_origem_id}>
                <Select value={f.origem} onChange={(e) => set("origem", e.target.value)} placeholder="Selecione" options={contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="transf-origem" />
              </Field>
              <Field label="Plano de contas" hint="Padrão: 1.5.2 Ajuste de caixa" span={2} error={erros.plano_conta_id}>
                <SelectBusca value={f.planoO} onChange={(e) => set("planoO", e.target.value)} placeholder="1.5.2 - Ajuste de caixa" options={planosPag.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} />
              </Field>
              <Field label="Centro de custo">
                <Select value={f.centroO} onChange={(e) => set("centroO", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
              </Field>
              <CamposEntidade lado="origem" valor={entO} onChange={setEntO} erro={erros.pessoa_id} />
            </div>
          </section>
          <section className="fsec reveal">
            <header>
              <h2>Para onde vai o dinheiro</h2>
              <p>A conta de destino é creditada: entra uma receita no mesmo valor</p>
            </header>
            <div className="fgrid g4">
              <Field label="Conta de destino" req error={erros.conta_destino_id}>
                <Select value={f.destino} onChange={(e) => set("destino", e.target.value)} placeholder="Selecione" options={contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="transf-destino" />
              </Field>
              <Field label="Plano de contas" hint="Padrão: 2.3.1 Ajuste de caixa" span={2} error={erros.destino_plano_conta_id}>
                <SelectBusca value={f.planoD} onChange={(e) => set("planoD", e.target.value)} placeholder="2.3.1 - Ajuste de caixa" options={planosRec.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} />
              </Field>
              <Field label="Centro de custo">
                <Select value={f.centroD} onChange={(e) => set("centroD", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
              </Field>
              <CamposEntidade lado="destino" valor={entD} onChange={setEntD} erro={erros.destino_pessoa_id} />
            </div>
          </section>
          <section className="fsec reveal">
            <header>
              <h2>Informe os dados da transferência</h2>
              <p>Valor, forma de pagamento e datas dos dois lançamentos gerados</p>
            </header>
            <div className="fgrid g4">
              <Field label="Valor (R$)" req error={erros.valor}>
                <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} placeholder="0,00" data-testid="transf-valor" />
              </Field>
              <Field label="Forma de pagamento" req error={erros.forma_pagamento_id} hint="Só formas de pagar e receber">
                <Select value={f.forma || formasOk[0]?.id || ""} onChange={(e) => set("forma", e.target.value)} options={formasOk.map((x) => ({ value: x.id, label: x.nome }))} />
              </Field>
              <Field label="Vencimento" req error={erros.vencimento} hint="Data em que a transferência aconteceu">
                <Input type="date" value={f.venc} onChange={(e) => set("venc", e.target.value)} />
              </Field>
              <Field label="Data de competência" req error={erros.competencia}>
                <Input type="date" value={f.comp} onChange={(e) => set("comp", e.target.value)} />
              </Field>
              <Field label="Descrição" req span={2} error={erros.descricao}>
                <Input value={f.desc} onChange={(e) => set("desc", e.target.value)} />
              </Field>
              <Field label="Observações" span={2}>
                <Input value={f.obs} onChange={(e) => set("obs", e.target.value)} />
              </Field>
            </div>
          </section>
          <div className="savebar" style={{ marginLeft: 0, justifyContent: "flex-end" }}>
            {/* salvar-unico:ok o segundo toque reusa a Idempotency-Key (ROB-19) e o servidor devolve a resposta original */}
            <button className="btn primary" onClick={salvar} data-testid="transferir">
              Transferir
            </button>
          </div>
        </div>
      )}

      <section className="fsec reveal" style={{ marginTop: 18 }}>
        <header>
          <h2>Transferências feitas</h2>
          <p>As mais recentes da loja ativa</p>
        </header>
        <AvisoAtualizar q={lista} />
        <CorpoDaLista
          q={lista}
          oque="as transferências"
          vazio={(lista.data?.items ?? []).length === 0 ? <Empty icon={<ArrowsLeftRight className="ic" />} title="Nenhuma transferência ainda" /> : null}
        >
          <TabelaResponsiva rotulo="Transferências feitas" semEnvoltorioDesktop className="table-wrap" colunas={[{ id: "data", label: "Data", prioridade: 1 }, { id: "descricao", label: "Descrição", prioridade: 1 }, { id: "de", label: "De", prioridade: 1 }, { id: "para", label: "Para", prioridade: 1 }, { id: "valor", label: "Valor", prioridade: 1 }, { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" }]}>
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
              {(lista.data?.items ?? []).map((t) => (
                <tr key={t.id} data-testid="linha-transferencia">
                  <td className="num">{dataBRd(t.data)}</td>
                  <td>{t.descricao}</td>
                  <td>{t.conta_origem}</td>
                  <td>{t.conta_destino}</td>
                  <td className="r num">{brl(t.valor)}</td>
                  <td className="r">
                    {can("financeiro.pagar.excluir") && can("financeiro.receber.excluir") && can("financeiro.baixar") && (
                      <button className="icon-btn" onClick={() => desfazer(t.id)} aria-label={`Desfazer transferência de ${t.descricao}`}>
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
      {node}
    </>
  );
}
