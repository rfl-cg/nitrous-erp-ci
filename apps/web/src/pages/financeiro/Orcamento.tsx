import { msgErro, msgErroLeitura } from "../../lib/erro";
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { ChartBar } from "@phosphor-icons/react";
import { useEffect, useMemo, useState } from "react";
import { NOMES_MES_CURTO, capitalizar } from "../../lib/datas.ts";
import { api, useCan, useMe } from "../../lib/session";
import { Empty, Field, Input, Select, Spinner, useToast } from "../../ui/ui";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { FinTabs, mv, OQUE, useFinPlano } from "./comum";
import { n2, paraCentavos, parseNum } from "../../lib/numeros";
import { ComMicrofone } from "../../ui/Microfone";

// FIN-08: grade categoria × mês do orçamento de despesas. No computador cada categoria é uma linha com os 12 meses; abaixo de 1100 px
// (tablet e celular) vira um cartão por categoria, sem rolagem lateral. Os valores são digitados em reais e vão à API em centavos.
const MESES = NOMES_MES_CURTO.map(capitalizar);
const ACOES = [
  { value: "mostrar", label: "Apenas exibir" },
  { value: "avisar", label: "Avisar" },
  { value: "parar", label: "Parar" },
];

type Linha = { acao: string; meses: string[] };
type Item = Schemas["OrcamentoDespesa"];

const reais = (cent: number) => (cent ? n2(cent / 100) : "");
const centavos = (s: string) => {
  const n = parseNum(s);
  return Number.isFinite(n) && n > 0 ? paraCentavos(n) : 0;
};
const vazia = (): Linha => ({ acao: "avisar", meses: Array(12).fill("") });
const dePronto = (it?: Item): Linha => (it ? { acao: it.acao, meses: it.meses_centavos.map(reais) } : vazia());
const igual = (a: Linha, b: Linha) => a.acao === b.acao && a.meses.every((m, i) => centavos(m) === centavos(b.meses[i]));

function useOrcamentos(ano: number, loja: string) {
  return useQuery({
    queryKey: ["fin-orcamento", ano, loja],
    queryFn: () => api.call(api.client.GET("/financeiro/orcamento-despesas", { params: { query: { ano, loja_id: loja } } })),
  });
}

export function OrcamentoDespesas() {
  const me = useMe();
  const can = useCan();
  const toast = useToast();
  const qc = useQueryClient();
  const plano = useFinPlano();
  const editar = can("financeiro.orcamento.editar");
  const [ano, setAno] = useState(new Date().getFullYear());
  const [loja, setLoja] = useState("geral");
  const [busca, setBusca] = useState("");
  const [linhas, setLinhas] = useState<Record<string, Linha>>({});
  const [salvando, setSalvando] = useState(false);
  const dados = useOrcamentos(ano, loja);

  const itens = useMemo(() => new Map((dados.data?.itens ?? []).map((i) => [i.categoria_id, i])), [dados.data]);
  const base = useMemo(() => {
    const m: Record<string, Linha> = {};
    for (const [id, it] of itens) m[id] = dePronto(it);
    return m;
  }, [itens]);
  // ao trocar de ano ou de loja (ou recarregar do servidor), a grade volta ao que está gravado
  useEffect(() => setLinhas({}), [dados.data, ano, loja]);

  const categorias = useMemo(
    () =>
      (plano.data ?? [])
        .filter((p) => p.nivel === 3 && p.movimentacao === "pagamento" && (p.ativo || itens.has(p.id)))
        .filter((p) => !busca.trim() || `${p.codigo} ${p.nome}`.toLowerCase().includes(busca.trim().toLowerCase())),
    [plano.data, itens, busca],
  );
  const atual = (id: string): Linha => linhas[id] ?? base[id] ?? vazia();
  const sujas = categorias.filter((c) => linhas[c.id] && !igual(linhas[c.id], base[c.id] ?? vazia()));
  const mudar = (id: string, f: (l: Linha) => Linha) => setLinhas((s) => ({ ...s, [id]: f(s[id] ?? base[id] ?? vazia()) }));

  const salvar = async () => {
    setSalvando(true);
    let feitos = 0;
    try {
      for (const c of sujas) {
        const l = linhas[c.id];
        await api.call(
          api.client.PUT("/financeiro/orcamento-despesas", {
            body: {
              ano,
              loja_id: loja === "geral" ? undefined : loja,
              categoria_id: c.id,
              acao: l.acao as "avisar",
              meses_centavos: l.meses.map(centavos),
              versao: itens.get(c.id)?.atualizado_em,
            },
          }),
        );
        feitos++;
      }
      toast(feitos === 1 ? "Orçamento salvo" : `${feitos} orçamentos salvos`);
    } catch (e) {
      toast(msgErro(e), "erro");
    } finally {
      setSalvando(false);
      await qc.invalidateQueries({ queryKey: ["fin-orcamento"] });
    }
  };

  const anos = [ano - 1, ano, ano + 1].filter((a, i, v) => v.indexOf(a) === i);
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
          {editar && (
            <button className="btn primary" onClick={salvar} disabled={salvando || sujas.length === 0} data-testid="orc-salvar">
              {sujas.length ? `Salvar alterações (${sujas.length})` : "Salvar alterações"}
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
            <Select value={String(ano)} onChange={(e) => setAno(Number(e.target.value))} options={anos.map((a) => ({ value: String(a), label: String(a) }))} aria-label="Ano" data-testid="orc-ano" />
          </Field>
          <Field label="Orçamento de">
            <Select
              value={loja}
              onChange={(e) => setLoja(e.target.value)}
              options={[{ value: "geral", label: "Todas as lojas (geral)" }, ...(me.data?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
              aria-label="Loja do orçamento"
              data-testid="orc-loja"
            />
          </Field>
          <Field como="div" label="Categoria" span={2}>
            <ComMicrofone aoTexto={setBusca}>
              <Input value={busca} onChange={(e) => setBusca(e.target.value)} placeholder="Buscar por código ou nome" aria-label="Buscar categoria" />
            </ComMicrofone>
          </Field>
        </div>
      </div>

      {dados.isLoading || plano.isLoading ? (
        <Spinner />
      ) : dados.isError ? (
        <Empty title="Não foi possível carregar o orçamento" text={msgErroLeitura(dados.error, "Não foi possível concluir. Tente novamente.")} />
      ) : estadoDaLista(plano, categorias.length === 0) === "erro" ? (
        // sem o plano de contas não há categoria para orçar: «Nenhuma categoria» enganaria
        <ErroCarregar q={plano} oque={OQUE.plano} />
      ) : categorias.length === 0 ? (
        <Empty title="Nenhuma categoria de despesa" text="Cadastre contas de pagamento no plano de contas (Financeiro › Contas, plano e categorias) para orçá-las." />
      ) : (
        <div className="orc-grade reveal" data-testid="orc-grade">
          <div className="orc-linha orc-cab" aria-hidden="true">
            <div>Categoria</div>
            <div className="orc-meses">
              {MESES.map((m) => (
                <div key={m}>{m}</div>
              ))}
            </div>
            <div className="r">Total do ano</div>
            <div>Ao exceder</div>
          </div>
          {categorias.map((c) => {
            const l = atual(c.id);
            const it = itens.get(c.id);
            const total = l.meses.reduce((s, m) => s + centavos(m), 0);
            const real = (it?.realizado_centavos ?? []).reduce((s, v) => s + v, 0);
            const alterada = !!linhas[c.id] && !igual(linhas[c.id], base[c.id] ?? vazia());
            return (
              <div className={`orc-linha${alterada ? " alterada" : ""}`} key={c.id} data-testid={`orc-linha-${c.codigo}`}>
                <div className="orc-cat">
                  <b>{c.codigo}</b> {c.nome}
                  {real > 0 && <small>Realizado no ano: R$ {mv(real / 100)}</small>}
                </div>
                <div className="orc-meses">
                  {MESES.map((m, i) => {
                    const orc = centavos(l.meses[i]);
                    const r = it?.realizado_centavos[i] ?? 0;
                    return (
                      <label className="orc-mes" key={m}>
                        <span>{m}</span>
                        <input
                          inputMode="decimal"
                          className="num"
                          value={l.meses[i]}
                          placeholder="0,00"
                          disabled={!editar}
                          onChange={(e) => mudar(c.id, (x) => ({ ...x, meses: x.meses.map((v, j) => (j === i ? e.target.value : v)) }))}
                          onBlur={() => mudar(c.id, (x) => ({ ...x, meses: x.meses.map((v, j) => (j === i && centavos(v) ? n2(centavos(v) / 100) : j === i ? "" : v)) }))}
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
                    onChange={(e) => mudar(c.id, (x) => ({ ...x, acao: e.target.value }))}
                    options={ACOES}
                    disabled={!editar}
                    aria-label={`${c.nome}: ao estourar`}
                    data-testid={`orc-acao-${c.codigo}`}
                  />
                  {editar && (
                    <button type="button" className="btn ghost sm" onClick={() => mudar(c.id, (x) => ({ ...x, meses: x.meses.map(() => x.meses.find((v) => centavos(v)) ?? "") }))} disabled={!l.meses.some((v) => centavos(v))}>
                      Repetir em todos os meses
                    </button>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
      {ano !== aoAno && <p className="fin-sp orc-nota">Orçamento exibido: {ano}.</p>}
    </>
  );
}
