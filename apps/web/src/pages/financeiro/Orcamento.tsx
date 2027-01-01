import { msgErroLeitura } from "../../lib/erro";
import { Link } from "@tanstack/react-router";
import { ChartBar } from "@phosphor-icons/react";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { Empty, Field, Input, Select, Spinner } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { FinTabs, mv, OQUE } from "./comum";
import { n2 } from "../../lib/numeros";
import { ComMicrofone } from "../../ui/Microfone";
import { ACOES_ORCAMENTO, centavosOrcamento, linhaOrcamentoIgual, linhaOrcamentoVazia, MESES_ORCAMENTO, useOrcamentoDespesas } from "./orcamentoRegras";

const OrcamentoCelular = lazy(() => import("./celular/OrcamentoCelular"));

export function OrcamentoDespesas() {
  return <VistaPorModo celular={<OrcamentoCelular />} mesa={<OrcamentoDespesasDeMesa />} />;
}

function OrcamentoDespesasDeMesa() {
  const o = useOrcamentoDespesas();
  const aoAno = new Date().getFullYear();

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Orçamento de despesas</h1>
        </div>
        <div className="actions">
          <Link to="/relatorios/$grupo/$id" params={{ grupo: "financeiro", id: "orcado-realizado" }} className="btn" data-testid="orc-relatorio">
            <ChartBar className="ic" />
            Orçado e realizado
          </Link>
          {o.editar && (
            <button className="btn primary" onClick={() => void o.salvar()} disabled={o.salvando || o.sujas.length === 0} data-testid="orc-salvar">
              {o.sujas.length ? `Salvar alterações (${o.sujas.length})` : "Salvar alterações"}
            </button>
          )}
        </div>
      </div>
      <FinTabs />

      <div className="fin-banner reveal">
        <span>
          Defina quanto cada categoria do plano de contas pode gastar por mês, para todas as lojas ou para uma loja. O realizado é calculado pelas contas a pagar na data de
          competência (com o rateio por conta). Em <b>Avisar</b> a conta a pagar exibe «já gasto X de Y» e permite salvar; em <b>Parar</b> apenas quem tem a permissão de exceção pode salvar, informando o motivo.
        </span>
      </div>

      <div className="fin-busca reveal">
        <div className="fgrid g4">
          <Field label="Ano">
            <Select value={String(o.ano)} onChange={(e) => o.setAno(Number(e.target.value))} options={o.anos.map((a) => ({ value: String(a), label: String(a) }))} aria-label="Ano" data-testid="orc-ano" />
          </Field>
          <Field label="Orçamento de">
            <Select
              value={o.loja}
              onChange={(e) => o.setLoja(e.target.value)}
              options={[{ value: "geral", label: "Todas as lojas (geral)" }, ...(o.me.data?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
              aria-label="Loja do orçamento"
              data-testid="orc-loja"
            />
          </Field>
          <Field como="div" label="Categoria" span={2}>
            <ComMicrofone aoTexto={o.setBusca}>
              <Input value={o.busca} onChange={(e) => o.setBusca(e.target.value)} placeholder="Buscar por código ou nome" aria-label="Buscar categoria" />
            </ComMicrofone>
          </Field>
        </div>
      </div>

      {o.dados.isLoading || o.plano.isLoading ? (
        <Spinner />
      ) : o.dados.isError ? (
        <Empty title="Não foi possível carregar o orçamento" text={msgErroLeitura(o.dados.error, "Não foi possível concluir. Tente novamente.")} />
      ) : estadoDaLista(o.plano, o.categorias.length === 0) === "erro" ? (
        <ErroCarregar q={o.plano} oque={OQUE.plano} />
      ) : o.categorias.length === 0 ? (
        <Empty title="Nenhuma categoria de despesa" text="Cadastre contas de pagamento no plano de contas (Financeiro › Contas, plano e categorias) para orçá-las." />
      ) : (
        <div className="orc-grade reveal" data-testid="orc-grade">
          <div className="orc-linha orc-cab" aria-hidden="true">
            <div>Categoria</div>
            <div className="orc-meses">
              {MESES_ORCAMENTO.map((m) => (
                <div key={m}>{m}</div>
              ))}
            </div>
            <div className="r">Total do ano</div>
            <div>Ao exceder</div>
          </div>
          {o.categorias.map((c) => {
            const l = o.atual(c.id);
            const it = o.itens.get(c.id);
            const total = l.meses.reduce((s, m) => s + centavosOrcamento(m), 0);
            const real = (it?.realizado_centavos ?? []).reduce((s, v) => s + v, 0);
            const alterada = !!o.linhas[c.id] && !linhaOrcamentoIgual(o.linhas[c.id], o.base[c.id] ?? linhaOrcamentoVazia());
            return (
              <div className={`orc-linha${alterada ? " alterada" : ""}`} key={c.id} data-testid={`orc-linha-${c.codigo}`}>
                <div className="orc-cat">
                  <b>{c.codigo}</b> {c.nome}
                  {real > 0 && <small>Realizado no ano: R$ {mv(real / 100)}</small>}
                </div>
                <div className="orc-meses">
                  {MESES_ORCAMENTO.map((m, i) => {
                    const orc = centavosOrcamento(l.meses[i]);
                    const r = it?.realizado_centavos[i] ?? 0;
                    return (
                      <label className="orc-mes" key={m}>
                        <span>{m}</span>
                        <input
                          inputMode="decimal"
                          className="num"
                          value={l.meses[i]}
                          placeholder="0,00"
                          disabled={!o.editar}
                          onChange={(e) => o.mudar(c.id, (x) => ({ ...x, meses: x.meses.map((v, j) => (j === i ? e.target.value : v)) }))}
                          onBlur={() =>
                            o.mudar(c.id, (x) => ({
                              ...x,
                              meses: x.meses.map((v, j) => (j === i && centavosOrcamento(v) ? n2(centavosOrcamento(v) / 100) : j === i ? "" : v)),
                            }))
                          }
                          aria-label={`${c.nome}: orçado de ${m}`}
                          data-testid={`orc-${c.codigo}-${i + 1}`}
                        />
                        {r > 0 && <small className={orc > 0 && r > orc ? "estoura" : ""}>real. {mv(r / 100)}</small>}
                      </label>
                    );
                  })}
                </div>
                <div className="orc-total num r" data-label="Total do ano">
                  {mv(total / 100)}
                </div>
                <div className="orc-acao">
                  <Select
                    value={l.acao}
                    onChange={(e) => o.mudar(c.id, (x) => ({ ...x, acao: e.target.value }))}
                    options={ACOES_ORCAMENTO}
                    disabled={!o.editar}
                    aria-label={`${c.nome}: ao estourar`}
                    data-testid={`orc-acao-${c.codigo}`}
                  />
                  {o.editar && (
                    <button
                      type="button"
                      className="btn ghost sm"
                      onClick={() => o.mudar(c.id, (x) => ({ ...x, meses: x.meses.map(() => x.meses.find((v) => centavosOrcamento(v)) ?? "") }))}
                      disabled={!l.meses.some((v) => centavosOrcamento(v))}
                    >
                      Repetir em todos os meses
                    </button>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
      {o.ano !== aoAno && <p className="fin-sp orc-nota">Orçamento exibido: {o.ano}.</p>}
    </>
  );
}
