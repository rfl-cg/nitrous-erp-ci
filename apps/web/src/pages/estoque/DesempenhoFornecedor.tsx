import type { Schemas } from "@nitrous/api-client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../../lib/format";
import { numeroAte, numeroCasas } from "../../lib/numeros";
import { api } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Spinner } from "../../ui/ui";
import { AVISO_VISAO_PARCIAL, nota1 } from "./NotaFornecedor";
import "./desempenho-fornecedor.css";

type Ficha = Schemas["DesempenhoFornecedor"];

const pct = (v?: number | null) => (v === undefined || v === null ? "—" : `${numeroCasas(v, 1)} %`);
const dias = (v?: number | null) => (v === undefined || v === null ? "—" : `${numeroAte(v, 1)} dias`);

/** Ficha › Desempenho (FOR-02): só leitura, calculada das compras, recebimentos e devoluções do período. */
export function DesempenhoFornecedor({ id }: { id: string }) {
  const [meses, setMeses] = useState<6 | 12>(12);
  const q = useQuery({
    queryKey: ["desempenho-fornecedor", id, meses],
    queryFn: () => api.call(api.client.GET("/desempenho-fornecedores/{id}", { params: { path: { id }, query: { meses } } })),
  });
  if (q.isLoading) return <Spinner />;
  if (q.error || !q.data) return <Empty title="Não foi possível carregar o desempenho" text="Tente novamente em instantes." />;
  const f: Ficha = q.data;
  return (
    <div className="dsf" data-testid="desempenho-fornecedor">
      <div className="dsf-topo">
        <div className="toolbar" role="group" aria-label="Período">
          {([6, 12] as const).map((m) => (
            <button key={m} className={`chip ${meses === m ? "on" : ""}`} aria-pressed={meses === m} onClick={() => setMeses(m)} data-testid={`desempenho-${m}`}>
              Últimos {m} meses
            </button>
          ))}
        </div>
        <span className="muted small">
          {f.compras} {f.compras === 1 ? "compra" : "compras"} no período
        </span>
      </div>

      {f.visao_parcial && (
        <p className="muted small" role="note" data-testid="desempenho-parcial">
          {AVISO_VISAO_PARCIAL}
        </p>
      )}

      {f.sem_dados ? (
        <Empty
          title="Sem dados para avaliar"
          text={f.compras === 0 ? "Este fornecedor não tem compras no período." : "As compras do período ainda estão dentro do prazo e sem recebimento: a nota aparece quando houver recebimento ou vencimento."}
        />
      ) : (
        <>
          <div className="stats">
            <div className="stat">
              <div className="l">Nota</div>
              <div className="v num" data-testid="desempenho-nota">{nota1(f.nota)} <small className="muted">/ 10</small></div>
              <div className="d">Média dos critérios abaixo, pelos pesos fixos</div>
            </div>
            <div className="stat">
              <div className="l">No prazo</div>
              <div className="v num">{pct(f.prazo.pct_no_prazo)}</div>
              <div className="d">
                {f.prazo.no_prazo} de {f.prazo.avaliadas} · prometido {dias(f.prazo.prometido_medio_dias)} · recebido {dias(f.prazo.recebido_medio_dias)}
              </div>
            </div>
            <div className="stat">
              <div className="l">Pedido recebido</div>
              <div className="v num">{pct(f.entrega.pct_recebido)}</div>
              <div className="d">
                {f.entrega.completas} de {f.entrega.avaliadas} completas · {f.entrega.linhas_a_menos} {f.entrega.linhas_a_menos === 1 ? "linha" : "linhas"} a menos
              </div>
            </div>
            <div className="stat">
              <div className="l">Devoluções</div>
              <div className="v num">{pct(f.devolucao.pct)}</div>
              <div className="d">
                {f.devolucao.comprado ? `${brl(f.devolucao.devolvido)} de ${brl(f.devolucao.comprado)}` : "—"}
              </div>
            </div>
          </div>

          <section className="dsf-bloco">
            <h3>Cálculo da nota</h3>
            <TabelaResponsiva rotulo="Cálculo da nota"
              className="table-wrap"
              colunas={[{ id: "c", label: "Critério", prioridade: 1, principal: true }, { id: "p", label: "Peso", prioridade: 1 }, { id: "n", label: "Nota", prioridade: 1 }, { id: "b", label: "", prioridade: 2 }]}
            >
              <table data-testid="desempenho-pesos">
                <thead>
                  <tr>
                    <th>Critério</th>
                    <th className="r">Peso</th>
                    <th className="r">Nota</th>
                    <th aria-hidden="true" />
                  </tr>
                </thead>
                <tbody>
                  {f.pesos.map((p) => (
                    <tr key={p.criterio}>
                      <td>{p.rotulo}</td>
                      <td className="r num">{p.peso} %</td>
                      <td className="r num">{p.nota === undefined ? (p.criterio === "preco" && f.preco_oculto ? "Oculto" : "Sem dado") : nota1(p.nota)}</td>
                      <td>
                        <span className="dsf-barra" aria-hidden="true">
                          <i style={{ width: `${((p.nota ?? 0) / 10) * 100}%` }} />
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </TabelaResponsiva>
            <p className="muted small">Critério sem dados é desconsiderado e os pesos dos demais são redistribuídos. {f.preco_oculto && "O preço é considerado apenas para quem tem acesso aos custos."}</p>
          </section>

          {(f.entrega.conferencias > 0 || f.entrega.divergentes.length > 0) && (
            <section className="dsf-bloco">
              <h3>Itens divergentes na conferência</h3>
              <p className="muted small">
                {f.entrega.conferencias} {f.entrega.conferencias === 1 ? "linha conferida" : "linhas conferidas"} às cegas · {f.entrega.diverg_a_menos} a menos · {f.entrega.diverg_a_mais} a mais · {f.entrega.avarias}{" "}
                {f.entrega.avarias === 1 ? "avaria" : "avarias"}
              </p>
              {f.entrega.divergentes.length > 0 && (
                <TabelaResponsiva rotulo="Itens divergentes na conferência"
                  className="table-wrap"
                  colunas={[{ id: "i", label: "Produto", prioridade: 1, principal: true }, { id: "e", label: "Esperado", prioridade: 1 }, { id: "r", label: "Recebido", prioridade: 1 }, { id: "v", label: "Vezes", prioridade: 2 }]}
                >
                  <table data-testid="desempenho-divergentes">
                    <thead>
                      <tr>
                        <th>Produto</th>
                        <th className="r">Esperado</th>
                        <th className="r">Recebido</th>
                        <th className="r">Vezes</th>
                      </tr>
                    </thead>
                    <tbody>
                      {f.entrega.divergentes.map((d) => (
                        <tr key={d.item_id}>
                          <td>
                            {d.nome} <span className="muted mono">#{d.codigo}</span>
                            {d.avaria && <small className="muted dsf-avaria">Avaria: {d.avaria}</small>}
                          </td>
                          <td className="r num">{Number(d.esperado)}</td>
                          <td className="r num">{Number(d.recebido)}</td>
                          <td className="r num">{d.vezes}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </TabelaResponsiva>
              )}
            </section>
          )}

          {f.preco && (
            <section className="dsf-bloco">
              <h3>Variação do custo</h3>
              <p className="muted small">
                Primeira e última compra de cada produto no período (precisa de duas compras ou mais). Variação média ponderada pelo valor comprado: <b>{pct(f.preco.variacao_pct)}</b> em {f.preco.itens_analisados}{" "}
                {f.preco.itens_analisados === 1 ? "produto" : "produtos"}.
              </p>
              {f.preco.piores.length > 0 && (
                <TabelaResponsiva rotulo="Variação do custo"
                  className="table-wrap"
                  colunas={[{ id: "i", label: "Produto", prioridade: 1, principal: true }, { id: "a", label: "Primeira", prioridade: 2 }, { id: "u", label: "Última", prioridade: 1 }, { id: "v", label: "Variação", prioridade: 1 }]}
                >
                  <table data-testid="desempenho-piores">
                    <thead>
                      <tr>
                        <th>Maior piora de custo</th>
                        <th className="r">Primeira</th>
                        <th className="r">Última</th>
                        <th className="r">Variação</th>
                      </tr>
                    </thead>
                    <tbody>
                      {f.preco.piores.map((p) => (
                        <tr key={p.item_id}>
                          <td>
                            {p.nome} <span className="muted mono">#{p.codigo}</span>
                          </td>
                          <td className="r num">{brl(p.primeiro)}</td>
                          <td className="r num">{brl(p.ultimo)}</td>
                          <td className={`r num ${p.variacao_pct > 0 ? "dsf-sobe" : "dsf-desce"}`}>
                            {p.variacao_pct > 0 ? "+" : p.variacao_pct < 0 ? "−" : ""}
                            {pct(Math.abs(p.variacao_pct))}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </TabelaResponsiva>
              )}
            </section>
          )}
        </>
      )}
    </div>
  );
}
