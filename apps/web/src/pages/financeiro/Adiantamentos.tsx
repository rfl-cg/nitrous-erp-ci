import { msgErro } from "../../lib/erro";
import type { Schemas } from "@nitrous/api-client";
import { HandCoins } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { Empty, Field, Input, Select, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { CarregarMais, ContagemLista, TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, estadoDaLista } from "../../ui/ErroCarregar";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { dataBRd, EntidadeEscolhida, errosDe, FinTabs, hoje, OQUE, useFinContas, useFinFormas, type EntidadeSel } from "./comum";
import { cabecalhoIdempotencia, useIntencao } from "../../lib/idempotencia";
import { useCodigoGerente } from "../../ui/CodigoGerenteModal";

/** FIN-10: adiantamento a fornecedor. O dinheiro sai uma vez da conta e vira crédito do fornecedor, que abate as próximas contas a pagar. */
export function AdiantamentosLista() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const me = useMe();
  const { confirm, node } = useConfirm();
  const contas = useFinContas();
  const formas = useFinFormas();
  const [forn, setForn] = useState<EntidadeSel | null>(null);
  const [f, setF] = useState({ valor: "", conta: "", forma: "", data: hoje(), obs: "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));
  const intencao = useIntencao();
  const { comGerente, node: gerenteNode } = useCodigoGerente();
  const lojaId = me.data?.loja_atual?.id;
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));
  const formasOk = (formas.data ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === "pagar"));
  const lista = useListaPaginada(["fin-adiantamentos"], (page, per_page) => api.call(api.client.GET("/financeiro/adiantamentos", { params: { query: { page, per_page } } })));
  const podeAdiantar = can("financeiro.pagar.criar") && can("financeiro.baixar");

  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["fin-adiantamentos"] });
    qc.invalidateQueries({ queryKey: ["fin-adiantamento-saldo"] });
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };
  const salvar = async () => {
    setErros({});
    setSalvando(true);
    try {
      const body: Schemas["AdiantamentoInput"] = {
        fornecedor_id: forn?.id ?? "",
        valor: f.valor,
        conta_bancaria_id: f.conta || contasLoja[0]?.id || "",
        forma_pagamento_id: f.forma || formasOk[0]?.id || "",
        data: f.data,
        observacao: f.obs || undefined,
      };
      const r = await comGerente((codigo_gerente) =>
        intencao(body, (chave) => api.call(api.client.POST("/financeiro/adiantamentos", { params: { header: cabecalhoIdempotencia(chave) }, body: { ...body, codigo_gerente } }))),
      );
      if (!r) return;
      toast("Adiantamento pago: o valor foi convertido em crédito do fornecedor");
      setF({ valor: "", conta: "", forma: "", data: hoje(), obs: "" });
      setForn(null);
      recarregar();
    } catch (e) {
      setErros(errosDe(e));
    } finally {
      setSalvando(false);
    }
  };
  const estornar = async (a: Schemas["Adiantamento"]) => {
    if (!(await confirm("Estornar o adiantamento?", `O valor (${brl(a.valor)}) retorna à conta ${a.conta_nome} e o crédito do fornecedor é removido. Só é possível enquanto nenhuma conta tiver sido abatida com ele.`, "Estornar", true))) return;
    try {
      await api.call(api.client.POST("/financeiro/adiantamentos/{id}/estornar", { params: { path: { id: a.id } } }));
      toast("Adiantamento estornado");
      recarregar();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };

  const itens = lista.data?.items ?? [];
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
      {podeAdiantar && (
        <div className="form-body" style={{ paddingBottom: 0 }}>
          {erros._ && <div className="note warn">{erros._}</div>}
          <ErroApoio consultas={[[contas, OQUE.contas], [formas, OQUE.formas]]} />
          <section className="fsec reveal">
            <header>
              <h2>Pagar adiantado</h2>
              <p>Fornecedor, valor e conta de origem</p>
            </header>
            <div className="fgrid g4">
              <Field como="grupo" label="Fornecedor" req span={2} error={erros.fornecedor_id}>
                <EntidadeEscolhida
                  tipo="fornecedor"
                  escolhida={forn}
                  onPick={setForn}
                  onLimpar={() => setForn(null)}
                  rotulo="Alterar fornecedor"
                  espalhado
                />
              </Field>
              <Field label="Valor (R$)" req error={erros.valor}>
                <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} placeholder="0,00" data-testid="adiantamento-valor" />
              </Field>
              <Field label="Data do pagamento" req error={erros.data}>
                <Input type="date" value={f.data} onChange={(e) => set("data", e.target.value)} />
              </Field>
              <Field label="Conta bancária" req error={erros.conta_bancaria_id}>
                <Select value={f.conta || contasLoja[0]?.id || ""} onChange={(e) => set("conta", e.target.value)} options={contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="adiantamento-conta" />
              </Field>
              <Field label="Forma de pagamento" req error={erros.forma_pagamento_id}>
                <Select value={f.forma || formasOk[0]?.id || ""} onChange={(e) => set("forma", e.target.value)} options={formasOk.map((x) => ({ value: x.id, label: x.nome }))} />
              </Field>
              <Field label="Observações" span={2}>
                <Input value={f.obs} onChange={(e) => set("obs", e.target.value)} />
              </Field>
            </div>
          </section>
          <div className="savebar" style={{ marginLeft: 0, justifyContent: "flex-end" }}>
            <button className="btn primary" onClick={salvar} disabled={salvando} data-testid="adiantamento-salvar">
              Pagar adiantado
            </button>
          </div>
        </div>
      )}

      <section className="fsec reveal" style={{ marginTop: 18 }}>
        <header>
          <h2>Adiantamentos pagos</h2>
          <ContagemLista lista={lista} />
          <p>
            Crédito disponível: <b className="num" data-testid="adiantamento-saldo-total">{brl(lista.data?.saldo_total ?? "0")}</b>
          </p>
        </header>
        <AvisoAtualizar q={lista} />
        <CorpoDaLista
          q={lista}
          oque="os adiantamentos"
          vazio={itens.length === 0 ? <Empty icon={<HandCoins className="ic" />} title="Nenhum adiantamento ainda" /> : null}
        >
          <TabelaResponsiva rotulo="Adiantamentos pagos"
            paginada
            semEnvoltorioDesktop
            className="table-wrap"
            colunas={[{ id: "data", label: "Data", prioridade: 1 }, { id: "forn", label: "Fornecedor", prioridade: 1 }, { id: "valor", label: "Valor", prioridade: 1 }, { id: "saldo", label: "Saldo", prioridade: 1 }, { id: "conta", label: "Conta", prioridade: 2 }, { id: "sit", label: "Situação", prioridade: 1 }, { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" }]}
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
                {itens.map((a) => (
                  <tr key={a.id} data-testid="linha-adiantamento">
                    <td className="num">{dataBRd(a.data)}</td>
                    <td>{a.fornecedor_nome}</td>
                    <td className="r num">{brl(a.valor)}</td>
                    <td className="r num">{brl(a.saldo)}</td>
                    <td>{a.conta_nome}</td>
                    <td>{{ ativo: "Com saldo", usado: "Usado", estornado: "Estornado" }[a.situacao]}</td>
                    <td className="r">
                      {podeAdiantar && a.situacao === "ativo" && a.saldo === a.valor && (
                        <button className="btn ghost" onClick={() => estornar(a)} aria-label={`Estornar adiantamento de ${a.fornecedor_nome}`}>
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
        {estadoDaLista(lista, itens.length === 0) === "ok" && <CarregarMais lista={lista} avisarCorte={false} />}
      </section>
      {node}
      {gerenteNode}
    </>
  );
}
