import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, dataBR } from "../../lib/format";
import { buscarClientesCadastro, RECENTES_CLIENTE } from "../../lib/listas-apoio";
import { Field, Input, Select, Switch } from "../../ui/ui";
import { BuscaSelect } from "../itens/comum";
import { FidelidadeExtrato } from "./FidelidadeExtrato";
import { chaveDaConfig, useConfigLoja, useFidelidade, useResgate, type ConfigFidelidade } from "./fidelidade-regras";
import "./marketing.css";
import { Destaque } from "../../ui/Sugestao";

const FidelidadeCelular = lazy(() => import("./celular/FidelidadeCelular"));

function ConfigLoja({ inicial, pode }: { inicial: ConfigFidelidade; pode: boolean }) {
  const { c, set, salvar, salvando } = useConfigLoja(inicial);
  return (
    <fieldset className="mk-panel fid-loja" disabled={!pode}>
      <legend>{inicial.loja_nome}</legend>
      <div className="mk-fields">
        <span className="mk-check">
          <Switch checked={c.ativo} onChange={(v) => set("ativo", v)} label={`Programa de pontos ativado em ${inicial.loja_nome}`} /> {c.ativo ? "Ativado" : "Desativado"}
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
      {pode && <button type="button" className="btn primary" disabled={salvando} onClick={() => void salvar()}>Salvar regras</button>}
    </fieldset>
  );
}

function Resgate({ configs }: { configs: ConfigFidelidade[] }) {
  const { pode, cliente, setCliente, loja, setLoja, blocos, setBlocos, cfg, pontos, valor, resgatar, resgatando } = useResgate(configs);
  return (
    <section className="mk-panel fid-resgate">
      <h2>Pontos de um cliente</h2>
      <div className="mk-fields">
        <Field como="div" label="Cliente" span={2}>
          {cliente ? (
            <div className="busca-pick">
              <input value={cliente.nome} readOnly aria-label="Cliente selecionado" />
              <button type="button" className="btn" onClick={() => setCliente(null)}>Alterar</button>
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
              <button type="button" className="btn primary" disabled={resgatando} onClick={() => void resgatar()}>
                Gerar vale de {valor} ({pontos} pontos)
              </button>
            </div>
          )}
        </>
      )}
    </section>
  );
}

export function Fidelidade() {
  return <VistaPorModo celular={<FidelidadeCelular />} mesa={<FidelidadeMesa />} />;
}

function FidelidadeMesa() {
  const { pode, q } = useFidelidade();
  return (
    <section className="mk-page fid-page">
      <h1>Fidelidade</h1>
      <p>Pontos por compra, com validade. O cliente troca os pontos por vale-compra, o mesmo crédito das devoluções. Apenas vendas com cliente geram pontos; o programa vem desativado em cada loja.</p>
      {q.isLoading && <p>Carregando…</p>}
      {q.isError && <p role="alert">{q.error.message}</p>}
      {q.data && (
        <>
          <div className="fid-lojas">
            {q.data.map((c) => (
              <ConfigLoja key={chaveDaConfig(c)} inicial={c} pode={pode("marketing.fidelidade.editar")} />
            ))}
          </div>
          {q.data.length > 0 && <Resgate configs={q.data} />}
        </>
      )}
    </section>
  );
}
