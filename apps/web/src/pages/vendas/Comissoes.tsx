import { TabelaResponsiva } from "../../ui/ListaCartoes";
import type { Schemas } from "@nitrous/api-client";
import { FileXls, HandCoins, LockKey } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { salvarCsv } from "../../lib/csv";
import { brl } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { Empty, Select, Spinner } from "../../ui/ui";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { dataBRd, periodoDoMes, VendasTabs } from "./comum";
import { SemPrint } from "./Vales";
import { FiltroPeriodoVendedor } from "./FiltroPeriodoVendedor";
import { numeroAte, virgula } from "../../lib/numeros";
import { useFuncionarios } from "../../lib/listas-apoio";

type Relatorio = Schemas["RelatorioComissoes"];

const LIBERACAO = { integral: "Integral (na venda)", parcial: "Ao receber" } as const;

function exportarCSV(r: Relatorio) {
  const linhas: string[][] = [["Vendedor", "Liberação", "% comissão", "Tipo", "Data", "Nº venda", "Cliente", "Loja", "Total", "Recebido", "Base", "Comissão"]];
  for (const v of r.vendedores) {
    for (const x of v.vendas ?? []) linhas.push([v.nome, LIBERACAO[v.liberacao], virgula(v.percentual), "Venda", dataBRd(x.data), String(x.numero_venda), x.cliente_nome, x.loja_nome, virgula(x.total), virgula(x.recebido), virgula(x.base), virgula(x.comissao)]);
    for (const d of v.devolucoes ?? []) linhas.push([v.nome, LIBERACAO[v.liberacao], virgula(v.percentual), d.tipo === "troca" ? "Troca" : "Devolução", dataBRd(d.data), String(d.numero_venda), d.cliente_nome, d.loja_nome, virgula(d.valor), "", virgula(d.base), virgula(d.comissao)]);
    linhas.push([`Total de ${v.nome}`, "", "", "", "", "", "", "", "", "", virgula(v.base), virgula(v.comissao)]);
  }
  linhas.push(["Total geral", "", "", "", "", "", "", "", "", "", virgula(r.total_base), virgula(r.total_comissao)]);
  salvarCsv(linhas, `comissoes-${r.de}-a-${r.ate}.csv`);
}

export function ComissoesRelatorio() {
  const can = useCan();
  const me = useMe();
  const inicial = periodoDoMes();
  const [f, setF] = useState({ de: inicial.de, ate: inicial.ate, vendedor: "", loja: "" });
  const todos = can("vendas.comissoes.todos");
  const funcionarios = useFuncionarios({ enabled: todos && can("cadastros.funcionarios.ver") });
  const rel = useQuery({
    queryKey: ["/vendas/comissoes", f],
    queryFn: () => api.call(api.client.GET("/vendas/comissoes", { params: { query: { de: f.de || undefined, ate: f.ate || undefined, vendedor_id: f.vendedor || undefined, loja_id: f.loja || undefined } } })),
    placeholderData: keepPreviousData,
  });
  const r = rel.data;
  const neg = (v: string) => (Number(v) < 0 ? "com-neg" : "");

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>
            Comissões <SemPrint />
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
        <Empty icon={<HandCoins className="ic" />} title="Nenhuma comissão no período" text={`De ${dataBRd(r.de)} a ${dataBRd(r.ate)} nenhuma venda concretizada nem devolução gerou comissão. Só entram vendas com vendedor definido.`} />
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
            Integral: a comissão entra no dia da venda concretizada. Ao receber: proporcional ao que o cliente pagou no período. Cada item usa sua comissão ou o percentual padrão do vendedor, após descontos e sem frete. Devoluções abatem na data em que foram feitas. Vendas canceladas não contam.
          </p>
        </>
      )}
    </>
  );
}
