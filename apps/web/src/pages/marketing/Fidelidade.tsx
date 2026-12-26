import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl, dataBR } from "../../lib/format";
import { buscarClientesCadastro } from "../../lib/listas-apoio";
import { api, useCan } from "../../lib/session";
import { Field, Input, Select, Switch, useToast } from "../../ui/ui";
import { BuscaSelect } from "../itens/comum";
import { FidelidadeExtrato } from "./FidelidadeExtrato";
import "./marketing.css";
import { Destaque } from "../../ui/Sugestao";
import { RECENTES_CLIENTE } from "../../lib/recentes";

type Config = {
  loja_id: string; loja_nome: string; ativo: boolean; pontos_por_real: string; pontos_resgate: number; valor_resgate: string; validade_meses: number; avisar_dias: number; ativo_desde: string;
};

const num = (s: string, padrao: number) => (Number.isFinite(parseInt(s, 10)) ? parseInt(s, 10) : padrao);

function ConfigLoja({ inicial, pode }: { inicial: Config; pode: boolean }) {
  const toast = useToast();
  const qc = useQueryClient();
  const [c, setC] = useState({ ...inicial, pontos_resgate: String(inicial.pontos_resgate), validade_meses: String(inicial.validade_meses), avisar_dias: String(inicial.avisar_dias) });
  const salvar = useMutation({
    mutationFn: () =>
      api.call(
        api.client.PUT("/fidelidade/config/{loja_id}", {
          params: { path: { loja_id: inicial.loja_id } },
          body: { ativo: c.ativo, pontos_por_real: c.pontos_por_real, pontos_resgate: num(c.pontos_resgate, 100), valor_resgate: c.valor_resgate, validade_meses: num(c.validade_meses, 12), avisar_dias: num(c.avisar_dias, 30) },
        }),
      ),
    onSuccess: () => {
      toast("Regras de pontos salvas.", "ok");
      void qc.invalidateQueries({ queryKey: ["fidelidade", "config"] });
    },
    onError: (e) => toast(e.message, "erro"),
  });
  const set = (k: keyof typeof c, v: string | boolean) => setC((x) => ({ ...x, [k]: v }));
  return (
    <fieldset className="mk-panel fid-loja" disabled={!pode}>
      <legend>{inicial.loja_nome}</legend>
      <div className="mk-fields">
        <span className="mk-check">
          <Switch checked={c.ativo} onChange={(v) => set("ativo", v)} label={`Programa de pontos ligado em ${inicial.loja_nome}`} /> {c.ativo ? "Ligado" : "Desligado"}
        </span>
        {inicial.ativo && inicial.ativo_desde && <span className="muted" data-testid="fid-ativo-desde">Ativo desde {dataBR(`${inicial.ativo_desde}T12:00:00`)}</span>}
      </div>
      <div className="mk-fields">
        <Field label="Pontos por R$ 1 vendido"><Input kind="decimal" value={c.pontos_por_real} onChange={(e) => set("pontos_por_real", e.target.value)} /></Field>
        <Field label="Pontos por vale"><Input kind="inteiro" value={c.pontos_resgate} onChange={(e) => set("pontos_resgate", e.target.value)} /></Field>
        <Field label="Valor do vale (R$)"><Input kind="moeda" value={c.valor_resgate} onChange={(e) => set("valor_resgate", e.target.value)} /></Field>
        <Field label="Validade dos pontos (meses)" hint="0 = não vencem"><Input kind="inteiro" value={c.validade_meses} onChange={(e) => set("validade_meses", e.target.value)} /></Field>
        <Field label="Avisar quantos dias antes" hint="0 = não avisa"><Input kind="inteiro" value={c.avisar_dias} onChange={(e) => set("avisar_dias", e.target.value)} /></Field>
      </div>
      {pode && <button type="button" className="btn primary" disabled={salvar.isPending} onClick={() => salvar.mutate()}>Salvar regras</button>}
    </fieldset>
  );
}

function Resgate({ configs }: { configs: Config[] }) {
  const pode = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const [cliente, setCliente] = useState<{ id: string; nome: string } | null>(null);
  const [loja, setLoja] = useState(configs[0]?.loja_id ?? "");
  const [blocos, setBlocos] = useState("1");
  const cfg = configs.find((c) => c.loja_id === loja) ?? configs[0];
  const n = Math.max(1, num(blocos, 1));
  const resgatar = useMutation({
    mutationFn: () => api.call(api.client.POST("/clientes/{id}/fidelidade/resgatar", { params: { path: { id: cliente!.id } }, body: { loja_id: cfg.loja_id, pontos: n * cfg.pontos_resgate } })),
    onSuccess: (r) => {
      toast(`Vale ${r.vale_codigo} de ${brl(r.valor)} gerado.`, "ok");
      void qc.invalidateQueries({ queryKey: ["fidelidade", "extrato"] });
    },
    onError: (e) => toast(e.message, "erro"),
  });
  return (
    <section className="mk-panel fid-resgate">
      <h2>Pontos de um cliente</h2>
      <div className="mk-fields">
        <Field como="div" label="Cliente" span={2}>
          {cliente ? (
            <div className="busca-pick">
              <input value={cliente.nome} readOnly aria-label="Cliente escolhido" />
              <button type="button" className="btn" onClick={() => setCliente(null)}>Trocar</button>
            </div>
          ) : (
            <BuscaSelect label="Cliente" placeholder="Digite para buscar o cliente" buscar={buscarClientesCadastro} recentes={RECENTES_CLIENTE} render={(p, q) => <Destaque texto={p.nome} q={q} />} onPick={(p) => setCliente({ id: p.id, nome: p.nome })} />
          )}
        </Field>
      </div>
      {cliente && (
        <>
          <FidelidadeExtrato clienteId={cliente.id} />
          {pode("marketing.fidelidade.resgatar") && cfg && (
            <div className="mk-fields fid-resgatar">
              <Field label="Loja"><Select value={loja} onChange={(e) => setLoja(e.target.value)} options={configs.map((c) => ({ value: c.loja_id, label: c.loja_nome }))} /></Field>
              <Field label={`Vales de ${brl(cfg.valor_resgate)} (${cfg.pontos_resgate} pontos cada)`}><Input kind="inteiro" value={blocos} onChange={(e) => setBlocos(e.target.value)} /></Field>
              <button type="button" className="btn primary" disabled={resgatar.isPending} onClick={() => resgatar.mutate()}>
                Gerar vale de {brl(Number(cfg.valor_resgate) * n)} ({n * cfg.pontos_resgate} pontos)
              </button>
            </div>
          )}
        </>
      )}
    </section>
  );
}

export function Fidelidade() {
  const pode = useCan();
  const q = useQuery({ queryKey: ["fidelidade", "config"], queryFn: () => api.call(api.client.GET("/fidelidade/config")) });
  return (
    <section className="mk-page fid-page">
      <h1>Fidelidade</h1>
      <p>Pontos por compra, com validade. O cliente troca os pontos por vale-compra, o mesmo crédito das devoluções. Só vendas com cliente rendem pontos; o programa começa desligado em cada loja.</p>
      {q.isLoading && <p>Carregando…</p>}
      {q.isError && <p role="alert">{q.error.message}</p>}
      {q.data && (
        <>
          <div className="fid-lojas">
            {q.data.map((c) => (
              <ConfigLoja key={`${c.loja_id}-${c.ativo}-${c.pontos_por_real}-${c.pontos_resgate}-${c.valor_resgate}-${c.validade_meses}-${c.avisar_dias}`} inicial={c} pode={pode("marketing.fidelidade.editar")} />
            ))}
          </div>
          {q.data.length > 0 && <Resgate configs={q.data} />}
        </>
      )}
    </section>
  );
}
