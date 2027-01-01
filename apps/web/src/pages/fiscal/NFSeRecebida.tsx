import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useEffect } from "react";
import { brl, formatDoc } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { useAcaoUnicaDaTela, useEstadoDaTela, useReiniciarNaTela } from "../../lib/estado-da-tela";
import { useModoUI } from "../../shell/modo-ui";
import { Field, Input, Modal, Select, Spinner, useToast } from "../../ui/ui";
import { contasDoPlano, OQUE, StatusSelo, useFinContas, useFinFormas, useFinPlano } from "../financeiro/comum";
import { msgErro } from "../../lib/erro";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { dataBRd } from "./comum";
import { SelectBusca } from "../../ui/SelectBusca";

// A tabela das retenções cabe a 360 px: a observação e os cabeçalhos quebram a linha, com o respiro menor.
const CELA = { whiteSpace: "normal", paddingInline: 6 } as const;

const NfseRecebidaFolhaCelular = lazy(() => import("./celular/NfseRecebidaFolhaCelular"));

type RecEstado = { venc: string; forma: string; conta: string; pl: string; obs: string; confirmou: boolean; erros: Record<string, string>; inicializadoDe: string };
const REC_VAZIO: RecEstado = { venc: "", forma: "", conta: "", pl: "", obs: "", confirmou: false, erros: {}, inicializadoDe: "" };

/** NFS-e recebida (serviço contratado) em Notas de compras: quadro de retenções e lançamento da conta a pagar. */
export function NFSeRecebidaModal({ id, onClose, onMudou }: { id: string | null; onClose: () => void; onMudou: () => void }) {
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const me = useMe();
  const celular = useModoUI() === "celular";
  const ativo = !!id;
  // Não monta consultas de apoio quando a janela está fechada
  const plano = useFinPlano({ enabled: ativo });
  const formas = useFinFormas({ enabled: ativo });
  const contas = useFinContas({ enabled: ativo });
  const chave = `nfse-recebida:${id ?? "nenhuma"}`;
  const [st, setSt] = useEstadoDaTela<RecEstado>(chave, REC_VAZIO);
  const limpar = () => setSt(REC_VAZIO);
  const fechar = () => {
    limpar();
    onClose();
  };

  const q = useQuery({
    queryKey: ["fiscal-nfse-recebida", id],
    enabled: ativo,
    queryFn: () => api.call(api.client.GET("/fiscal/notas-compras/{id}/nfse", { params: { path: { id: id! } } })),
  });
  const d = q.data;
  const lojaId = me.data?.loja_atual?.id;
  const formasPagar = (formas.data ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === "pagar"));
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));
  const planos = contasDoPlano(plano.data, "pagar");

  useReiniciarNaTela(`${chave}:init`, d?.nota.id ?? "", () => {
    if (!d || st.inicializadoDe === d.nota.id) return;
    setSt((a) => ({ ...a, venc: d.vencimento_sugerido, obs: "", confirmou: false, erros: {}, inicializadoDe: d.nota.id }));
  });
  useEffect(() => {
    if (!ativo) return;
    const proxForma = st.forma || formasPagar[0]?.id || "";
    const fm = formasPagar.find((x) => x.id === proxForma);
    const proxConta = st.conta || (fm?.conta_bancaria_id && contasLoja.some((c) => c.id === fm.conta_bancaria_id) ? fm.conta_bancaria_id : contasLoja[0]?.id ?? "");
    if (proxForma !== st.forma || proxConta !== st.conta) {
      setSt((a) => ({ ...a, forma: a.forma || proxForma, conta: a.conta || proxConta }));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- escolhe a forma e a conta padrão quando as listas chegam
  }, [ativo, formas.data, contas.data, st.forma, st.conta]);

  const { executar: lancar, ocupado: salvando } = useAcaoUnicaDaTela(`${chave}:lancar`, async () => {
    if (!id) return;
    setSt((a) => ({ ...a, erros: {} }));
    try {
      const r = await api.call(
        api.client.POST("/fiscal/notas-compras/{id}/nfse/conta-a-pagar", {
          params: { path: { id } },
          body: { vencimento: st.venc, forma_pagamento_id: st.forma, conta_bancaria_id: st.conta, plano_conta_id: st.pl, observacao: st.obs || undefined, confirmar: st.confirmou || undefined },
        }),
      );
      qc.setQueryData(["fiscal-nfse-recebida", id], r);
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
      onMudou();
      limpar();
      toast(`Conta a pagar nº ${r.conta_pagar?.numero} lançada`);
    } catch (e) {
      if (e instanceof ApiError) setSt((a) => ({ ...a, erros: e.fields ?? {} }));
      toast(msgErro(e, "Não foi possível lançar a conta."), "erro");
    }
  });

  const podeLancar = !!(d?.pode_lancar && can("financeiro.pagar.criar"));
  const podeConfirmar = !!(st.pl && st.venc && st.forma && st.conta && ((d?.confirmacoes.length ?? 0) === 0 || st.confirmou));
  const sujo = !!(d?.pode_lancar && (st.pl !== "" || st.obs.trim() !== "" || (d.vencimento_sugerido && st.venc !== d.vencimento_sugerido)));

  const corpo = erroDoDetalhe(q) ? (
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
            <input type="checkbox" checked={st.confirmou} onChange={(e) => setSt((a) => ({ ...a, confirmou: e.target.checked }))} data-testid="nfse-confirmar" />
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
        <div className="grid-form" style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(min(100%, 11em), 1fr))", gap: 12 }}>
          <Field label="Vencimento" req error={st.erros.vencimento}>
            <Input type="date" value={st.venc} onChange={(e) => setSt((a) => ({ ...a, venc: e.target.value }))} data-testid="nfse-venc" />
          </Field>
          <Field label="Plano de contas" req error={st.erros.plano_conta_id}>
            <SelectBusca value={st.pl} onChange={(e) => setSt((a) => ({ ...a, pl: e.target.value }))} placeholder="Selecione" options={planos.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="nfse-plano" />
          </Field>
          <Field label="Forma de pagamento" req error={st.erros.forma_pagamento_id}>
            <Select value={st.forma} onChange={(e) => setSt((a) => ({ ...a, forma: e.target.value }))} placeholder="Selecione" options={formasPagar.map((x) => ({ value: x.id, label: x.nome }))} data-testid="nfse-forma" />
          </Field>
          <Field label="Conta bancária" req error={st.erros.conta_bancaria_id}>
            <Select value={st.conta} onChange={(e) => setSt((a) => ({ ...a, conta: e.target.value }))} placeholder="Selecione" options={contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="nfse-conta" />
          </Field>
          <Field label="Observação" span={2}>
            <Input value={st.obs} onChange={(e) => setSt((a) => ({ ...a, obs: e.target.value }))} />
          </Field>
        </div>
      ) : (
        <p className="muted" style={{ margin: 0 }}>
          Sem permissão para lançar contas a pagar.
        </p>
      )}
    </div>
  );

  if (celular) {
    if (!id) return null;
    return (
      <Suspense fallback={null}>
        <NfseRecebidaFolhaCelular
          open={!!id}
          sujo={sujo}
          salvando={salvando}
          podeLancar={podeLancar}
          podeConfirmar={podeConfirmar}
          onFechar={fechar}
          onLancar={() => void lancar()}
        >
          {corpo}
        </NfseRecebidaFolhaCelular>
      </Suspense>
    );
  }

  return (
    <Modal
      open={!!id}
      onClose={fechar}
      title="NFS-e recebida"
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Fechar
          </button>
          {podeLancar && (
            <button className="btn primary" onClick={() => void lancar()} disabled={salvando || !podeConfirmar} data-testid="lancar-conta-pagar-nfse">
              Lançar conta a pagar
            </button>
          )}
        </>
      }
    >
      {corpo}
    </Modal>
  );
}
