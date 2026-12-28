import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { FileXls, HandCoins, LockKey } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { brl } from "../../lib/format";
import { useFuncionarios } from "../../lib/listas-apoio";
import { useCan, useMe } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { Empty, Select, Spinner } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { dataBRd, periodoDoMes, VendasTabs } from "./comum";
import { FiltroPeriodoVendedor } from "./FiltroPeriodoVendedor";
import { numeroAte } from "../../lib/numeros";
import { exportarCSVComissoes, LIBERACAO_COMISSAO, useComissoesRelatorioQuery } from "./comissoes-regras";

const ComissoesRelatorioCelular = lazy(() => import("./celular/ComissoesCelular").then((m) => ({ default: m.ComissoesRelatorioCelular })));
const LIBERACAO = LIBERACAO_COMISSAO;
const exportarCSV = exportarCSVComissoes;

export function ComissoesRelatorio() {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <ComissoesRelatorioCelular />
    </Suspense>
  ) : (
    <ComissoesRelatorioMesa />
  );
}

function ComissoesRelatorioMesa() {
  const can = useCan();
  const me = useMe();
  const inicial = periodoDoMes();
  const [f, setF] = useState({ de: inicial.de, ate: inicial.ate, vendedor: "", loja: "" });
  const todos = can("vendas.comissoes.todos");
  const funcionarios = useFuncionarios({ enabled: todos && can("cadastros.funcionarios.ver") });
  const rel = useComissoesRelatorioQuery(f);
  const r = rel.data;
  const neg = (v: string) => (Number(v) < 0 ? "com-neg" : "");

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>
            Comissões
          </h1>
        </div>
        <div className="actions">
          {can("vendas.comissoes.fechar|vendas.comissoes.ver|vendas.comissoes.todos") && (
            <Link className="btn" to="/vendas/comissoes/fechamentos" data-testid="comissoes-fechamentos">
              <LockKey className="ic" />
              {can("vendas.comissoes.fechar") ? "Fechar comissões" : "Fechamentos"}
            </Link>
          )}
          <button className="btn" disabled={!r || rel.isFetching || rel.isError || r.vendedores.length === 0} onClick={() => r && exportarCSV(r)} data-testid="comissoes-exportar" title="Colunas do Excel: sem print">
            <FileXls className="ic" />
            Exportar
          </button>
        </div>
      </div>
      <VendasTabs />
      <div className="toolbar reveal">
        <FiltroPeriodoVendedor valor={f} onChange={setF} nome="Comissões" testid="comissoes" vendedores={todos ? (funcionarios.data?.items ?? []) : undefined} />
        <Select
          value={f.loja}
          onChange={(e) => setF({ ...f, loja: e.target.value })}
          placeholder={me.data?.loja_atual?.nome ?? "Loja atual"}
          options={[{ value: "todas", label: "Todas as lojas" }, ...(me.data?.lojas ?? []).map((l) => ({ value: l.id, label: l.nome }))]}
          aria-label="Loja"
          style={{ width: 180 }}
        />
      </div>
      {todos && <ErroOpcoes q={funcionarios} oque="os vendedores" />}

      {rel.isError ? (
        <p role="alert">Não foi possível carregar as comissões. Confira o período e suas permissões.</p>
      ) : rel.isLoading || !r ? (
        <Spinner />
      ) : r.vendedores.length === 0 ? (
        <Empty icon={<HandCoins className="ic" />} title="Nenhuma comissão no período" text={`De ${dataBRd(r.de)} a ${dataBRd(r.ate)}, nenhuma venda concretizada ou devolução gerou comissão. São consideradas apenas vendas com vendedor definido.`} />
      ) : (
        <>
          <div className="com-resumo reveal" data-testid="comissoes-resumo">
            <div>
              <small>Vendas</small>
              <b className="num">{r.qtd_vendas}</b>
            </div>
            <div>
              <small>Devoluções</small>
              <b className="num">{r.qtd_devolucoes}</b>
            </div>
            <div>
              <small>Base de cálculo</small>
              <b className="num">{brl(r.total_base)}</b>
            </div>
            <div>
              <small>Abatido por devoluções</small>
              <b className="num">{brl(r.total_abatido)}</b>
            </div>
            <div>
              <small>Comissão</small>
              <b className="num" data-testid="comissoes-total">
                {brl(r.total_comissao)}
              </b>
            </div>
          </div>
          {r.vendedores.map((v) => (
            <section key={v.vendedor_id} className="com-vendedor reveal" data-testid={`comissao-${v.nome}`}>
              <header>
                <div>
                  <h2>{v.nome}</h2>
                  <small className="muted">
                    {numeroAte(Number(v.percentual), 3)}% · {LIBERACAO[v.liberacao]} · Percentual padrão; itens podem ter comissão própria
                  </small>
                </div>
                <div className="com-tot">
                  <span>Vendas <b className="num">{v.vendas.length}</b></span>
                  <span>
                    Base <b className="num">{brl(v.base)}</b>
                  </span>
                  <span>
                    Comissão <b className={`num ${neg(v.comissao)}`}>{brl(v.comissao)}</b>
                  </span>
                </div>
              </header>
              <TabelaResponsiva rotulo={`Comissões de ${v.nome}`} className="table-wrap"><table>
                  <thead>
                    <tr>
                      <th>Data</th>
                      <th>Venda</th>
                      <th>Cliente</th>
                      <th>Loja</th>
                      <th className="r">Total</th>
                      {v.liberacao === "parcial" && <th className="r">Recebido</th>}
                      <th className="r">Base</th>
                      <th className="r">Comissão</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(v.vendas ?? []).map((x) => (
                      <tr key={x.pedido_id}>
                        <td>{dataBRd(x.data)}</td>
                        <td>
                          <Link to="/vendas/$id" params={{ id: x.pedido_id }}>
                            Nº {x.numero_venda}
                          </Link>
                        </td>
                        <td>{x.cliente_nome || "—"}</td>
                        <td>{x.loja_nome}</td>
                        <td className="r num">{brl(x.total)}</td>
                        {v.liberacao === "parcial" && <td className="r num">{brl(x.recebido)}</td>}
                        <td className="r num">{brl(x.base)}</td>
                        <td className="r num">{brl(x.comissao)}</td>
                      </tr>
                    ))}
                    {(v.devolucoes ?? []).map((d) => (
                      <tr key={d.devolucao_id} className="com-dev">
                        <td>{dataBRd(d.data)}</td>
                        <td>
                          <Link to="/vendas/$id" params={{ id: d.pedido_id }}>
                            {d.tipo === "troca" ? "Troca" : "Devolução"} nº {d.codigo} (venda {d.numero_venda})
                          </Link>
                        </td>
                        <td>{d.cliente_nome || "—"}</td>
                        <td>{d.loja_nome}</td>
                        <td className="r num">{brl(d.valor)}</td>
                        {v.liberacao === "parcial" && <td />}
                        <td className={`r num ${neg(d.base)}`}>{brl(d.base)}</td>
                        <td className={`r num ${neg(d.comissao)}`}>{brl(d.comissao)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table></TabelaResponsiva>
            </section>
          ))}
          <p className="muted reveal" style={{ fontSize: 13 }}>
            Integral: a comissão é lançada no dia da venda concretizada. Ao receber: proporcional ao valor pago pelo cliente no período. Cada item usa sua comissão ou o percentual padrão do vendedor, após descontos e sem frete. Devoluções são abatidas na data em que ocorreram. Vendas canceladas não são consideradas.
          </p>
        </>
      )}
    </>
  );
}
