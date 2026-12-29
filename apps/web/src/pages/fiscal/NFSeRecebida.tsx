import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { brl, formatDoc } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { Field, Input, Modal, Select, Spinner, useToast } from "../../ui/ui";
import { contasDoPlano, OQUE, StatusSelo, useFinContas, useFinFormas, useFinPlano } from "../financeiro/comum";
import { msgErro } from "../../lib/erro";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { dataBRd } from "./comum";
import { SelectBusca } from "../../ui/SelectBusca";

// A tabela das retenções cabe a 360 px: a observação e os cabeçalhos quebram a linha, com o respiro menor.
const CELA = { whiteSpace: "normal", paddingInline: 6 } as const;

/** NFS-e recebida (serviço contratado) em Notas de compras: quadro de retenções e lançamento da conta a pagar. */
export function NFSeRecebidaModal({ id, onClose, onMudou }: { id: string | null; onClose: () => void; onMudou: () => void }) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const me = useMe();
  const plano = useFinPlano();
  const formas = useFinFormas();
  const contas = useFinContas();
  const [venc, setVenc] = useState("");
  const [forma, setForma] = useState("");
  const [conta, setConta] = useState("");
  const [pl, setPl] = useState("");
  const [obs, setObs] = useState("");
  const [confirmou, setConfirmou] = useState(false);
  const [erros, setErros] = useState<Record<string, string>>({});
  const q = useQuery({
    queryKey: ["fiscal-nfse-recebida", id],
    enabled: !!id,
    queryFn: () => api.call(api.client.GET("/fiscal/notas-compras/{id}/nfse", { params: { path: { id: id! } } })),
  });
  const d = q.data;
  const lojaId = me.data?.loja_atual?.id;
  const formasPagar = (formas.data ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === "pagar"));
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));
  const planos = contasDoPlano(plano.data, "pagar");
  useEffect(() => {
    if (!d) return;
    setVenc(d.vencimento_sugerido);
    setObs("");
    setConfirmou(false);
    setErros({});
  }, [d?.nota.id]); // eslint-disable-line react-hooks/exhaustive-deps -- recomeça o formulário só ao abrir outra nota
  useEffect(() => {
    if (!forma && formasPagar.length) setForma(formasPagar[0].id);
    if (!conta && contasLoja.length) {
      const fm = formasPagar.find((x) => x.id === forma);
      setConta(fm?.conta_bancaria_id && contasLoja.some((c) => c.id === fm.conta_bancaria_id) ? fm.conta_bancaria_id : contasLoja[0].id);
    }
  }, [formas.data, contas.data, forma, conta]); // eslint-disable-line react-hooks/exhaustive-deps -- escolhe a forma e a conta padrão quando as listas chegam

  const { executar: lancar, ocupado: salvando } = useAcaoUnica(async () => {
    if (!id) return;
    setErros({});
    try {
      const r = await api.call(
        api.client.POST("/fiscal/notas-compras/{id}/nfse/conta-a-pagar", {
          params: { path: { id } },
          body: { vencimento: venc, forma_pagamento_id: forma, conta_bancaria_id: conta, plano_conta_id: pl, observacao: obs || undefined, confirmar: confirmou || undefined },
        }),
      );
      qc.setQueryData(["fiscal-nfse-recebida", id], r);
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
      onMudou();
      toast(`Conta a pagar nº ${r.conta_pagar?.numero} lançada`);
    } catch (e) {
      if (e instanceof ApiError) setErros(e.fields ?? {});
      toast(msgErro(e, "Não foi possível lançar a conta."), "erro");
    }
  });

  return (
    <Modal
      open={!!id}
      onClose={onClose}
      title="NFS-e recebida"
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Fechar
          </button>
          {d?.pode_lancar && can("financeiro.pagar.criar") && (
            <button className="btn primary" onClick={() => void lancar()} disabled={salvando || !pl || !venc || !forma || !conta || (d.confirmacoes.length > 0 && !confirmou)} data-testid="lancar-conta-pagar-nfse">
              Lançar conta a pagar
            </button>
          )}
        </>
      }
    >
      {erroDoDetalhe(q) ? (
        <ErroCarregar q={q} oque="a NFS-e recebida" />
      ) : !d ? (
        <Spinner />
      ) : (
        <div data-testid="nfse-recebida" style={{ display: "grid", gap: 14 }}>
          <ErroApoio consultas={[[plano, OQUE.plano], [formas, OQUE.formas], [contas, OQUE.contas]]} />
          <div>
            <b>{d.nota.fornecedor_nome}</b> <small className="muted mono">{formatDoc(d.nota.fornecedor_documento)}</small>
            <div className="muted" style={{ fontSize: 13 }}>
              NFS-e nº {d.nota.numero} · emitida em {dataBRd(d.nota.emissao)}
              {d.descricao ? ` · ${d.descricao}` : ""}
            </div>
            {!d.fornecedor_cadastrado && <div className="muted" style={{ fontSize: 13 }}>O prestador ainda não é fornecedor: será cadastrado ao lançar a conta.</div>}
          </div>
          <div className="table-wrap">
            <table aria-label="Retenções da NFS-e recebida">
              <thead>
                <tr>
                  <th style={CELA}>Retenção</th>
                  <th className="r" style={CELA}>Valor</th>
                  <th style={CELA}>Retida pela empresa</th>
                </tr>
              </thead>
              <tbody>
                {d.retencoes.length === 0 && (
                  <tr>
                    <td colSpan={3} className="muted">
                      Nenhuma retenção na nota.
                    </td>
                  </tr>
                )}
                {d.retencoes.map((r) => (
                  <tr key={r.tributo} data-testid={`retencao-${r.tributo}`}>
                    <td style={CELA}>
                      {r.tributo}
                      {r.nota && <small className="muted"> · {r.nota}</small>}
                    </td>
                    <td className="r num" style={{ paddingInline: CELA.paddingInline }}>{brl(r.valor)}</td>
                    <td style={CELA}>{r.retido ? "Sim" : "Não"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <dl className="resumo" style={{ margin: 0, display: "grid", gridTemplateColumns: "minmax(0, 1fr) auto", gap: "4px 16px" }}>
            <dt>Valor do serviço</dt>
            <dd className="num">{brl(d.valor_servico)}</dd>
            <dt>Descontos</dt>
            <dd className="num">{brl(d.descontos)}</dd>
            <dt>Retenções da empresa</dt>
            <dd className="num">{brl(d.total_retido)}</dd>
            <dt>
              <b>A pagar ao prestador</b>
            </dt>
            <dd className="num" data-testid="valor-pagar">
              <b>{brl(d.valor_pagar)}</b>
            </dd>
          </dl>
          {d.avisos.map((a) => (
            <p key={a} className="muted" style={{ margin: 0, fontSize: 13 }}>
              {a}
            </p>
          ))}
          {d.pode_lancar && d.confirmacoes.length > 0 && (
            <div data-testid="nfse-confirmacoes" style={{ display: "grid", gap: 6 }}>
              {d.confirmacoes.map((a) => (
                <p key={a} style={{ margin: 0, fontSize: 13 }}>
                  {a}
                </p>
              ))}
              <label style={{ display: "flex", gap: 8, alignItems: "center", minHeight: 44 }}>
                <input type="checkbox" checked={confirmou} onChange={(e) => setConfirmou(e.target.checked)} data-testid="nfse-confirmar" />
                Confirmo a conferência dos pontos acima
              </label>
            </div>
          )}
          {d.conta_pagar ? (
            <p style={{ margin: 0 }} data-testid="conta-pagar-lancada">
              Conta a pagar{" "}
              <Link to="/financeiro/contas-a-pagar/$id" params={{ id: d.conta_pagar.id }} className="mono">
                nº {d.conta_pagar.numero}
              </Link>{" "}
              · vence em {dataBRd(d.conta_pagar.vencimento)} · {brl(d.conta_pagar.valor)} <StatusSelo status={d.conta_pagar.status} />
            </p>
          ) : !d.pode_lancar ? (
            <p className="muted" style={{ margin: 0 }}>
              {d.motivo}
            </p>
          ) : can("financeiro.pagar.criar") ? (
            <div className="grid-form" style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(200px, 1fr))", gap: 12 }}>
              <Field label="Vencimento" req error={erros.vencimento}>
                <Input type="date" value={venc} onChange={(e) => setVenc(e.target.value)} data-testid="nfse-venc" />
              </Field>
              <Field label="Plano de contas" req error={erros.plano_conta_id}>
                <SelectBusca value={pl} onChange={(e) => setPl(e.target.value)} placeholder="Selecione" options={planos.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="nfse-plano" />
              </Field>
              <Field label="Forma de pagamento" req error={erros.forma_pagamento_id}>
                <Select value={forma} onChange={(e) => setForma(e.target.value)} placeholder="Selecione" options={formasPagar.map((x) => ({ value: x.id, label: x.nome }))} data-testid="nfse-forma" />
              </Field>
              <Field label="Conta bancária" req error={erros.conta_bancaria_id}>
                <Select value={conta} onChange={(e) => setConta(e.target.value)} placeholder="Selecione" options={contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="nfse-conta" />
              </Field>
              <Field label="Observação" span={2}>
                <Input value={obs} onChange={(e) => setObs(e.target.value)} />
              </Field>
            </div>
          ) : (
            <p className="muted" style={{ margin: 0 }}>
              Sem permissão para lançar contas a pagar.
            </p>
          )}
        </div>
      )}
    </Modal>
  );
}
