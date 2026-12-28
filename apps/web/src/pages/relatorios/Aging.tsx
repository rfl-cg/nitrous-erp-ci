import type { Schemas } from "@nitrous/api-client";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { brl } from "../../lib/format";
import { useCan } from "../../lib/session";
import "./aging.css";
import { numeroPlano, virgula } from "../../lib/numeros";

type Bloco = Schemas["RelatorioBloco"];

// FIN-09: gráfico de barras empilhadas por faixa e a aba «Maiores devedores» do aging (receber e pagar).
// Os números vêm do mesmo relatório (blocos «Totais por faixa» e do ranking); nada é recalculado aqui.

const COR = ["ag-0", "ag-1", "ag-2", "ag-3", "ag-4", "ag-5"];

type Barra = { nome: string; total: number; valores: number[] };

/** Barras 100% empilhadas: a empresa toda e cada um dos maiores devedores, com legenda e resumo para leitor de tela. */
export function AgingGrafico({ lado, faixas, ranking }: { lado: "receber" | "pagar"; faixas: Bloco; ranking: Bloco }) {
  const [aberta, setAberta] = useState<number | null>(null);
  const rotulos = faixas.linhas.map((l) => l[0]);
  const geral: Barra = { nome: lado === "receber" ? "Todos os clientes" : "Todos os fornecedores", total: faixas.linhas.reduce((s, l) => s + Number(l[2]), 0), valores: faixas.linhas.map((l) => Number(l[2])) };
  const barras: Barra[] = [geral, ...ranking.linhas.map((l) => ({ nome: l[1], total: Number(l[8]), valores: [2, 3, 4, 5, 6, 7].map((i) => Number(l[i])) }))];
  const nomeFaixa = (i: number) => (i === 0 ? rotulos[i] : `${rotulos[i]} dias`);
  const resumo =
    geral.total > 0
      ? `Saldo em aberto de ${brl(geral.total.toFixed(2))}: ${geral.valores.map((v, i) => `${nomeFaixa(i)}, ${brl(v.toFixed(2))} (${virgula(faixas.linhas[i][3])}%)`).join("; ")}.` +
        (ranking.linhas[0] ? ` Maior saldo: ${ranking.linhas[0][1]}, ${brl(ranking.linhas[0][8])}.` : "")
      : "Nenhum saldo em aberto.";
  if (geral.total <= 0) return null;
  return (
    <section className="ag-graf rel-noprint" data-testid="aging-grafico" aria-label="Saldo em aberto por faixa de dias">
      <p className="ag-sr">{resumo}</p>
      <ul className="ag-leg" aria-hidden="true">
        {rotulos.map((r, i) => (
          <li key={r}><i className={COR[i]} />{nomeFaixa(i)}</li>
        ))}
      </ul>
      <p className="ag-nota">Cada barra soma 100% do saldo da sua linha. Toque ou clique na barra para ver os valores.</p>
      <div className="ag-barras">
        {barras.map((b, k) => (
          <div key={`${b.nome}-${k}`} className="ag-bloco">
            <button type="button" className="ag-linha" aria-expanded={aberta === k} onClick={() => setAberta(aberta === k ? null : k)} data-testid="aging-barra">
              <span className="ag-nome" title={b.nome}>{b.nome}</span>
              <span className="ag-trilho" aria-hidden="true">
                {b.valores.map((v, i) => v > 0 && <span key={i} className={`ag-seg ${COR[i]}`} style={{ flexGrow: v }} />)}
              </span>
              <b className="num ag-tot">{brl(b.total.toFixed(2))}</b>
            </button>
            {aberta === k && (
              <ul className="ag-det" data-testid="aging-barra-valores">
                {b.valores.map((v, i) => v > 0 && <li key={i}><i className={COR[i]} />{nomeFaixa(i)}: <b className="num">{brl(v.toFixed(2))}</b> ({numeroPlano((v * 100) / b.total, 1)}%)</li>)}
              </ul>
            )}
          </div>
        ))}
      </div>
    </section>
  );
}

/** Aba «Maiores devedores»: a tabela do ranking com «Ver títulos» e, no a receber, «Ver vencidos». */
export function AgingRanking({ lado, bloco }: { lado: "receber" | "pagar"; bloco: Bloco }) {
  const can = useCan();
  const rota = lado === "receber" ? "/financeiro/contas-a-receber" : "/financeiro/contas-a-pagar";
  const podeVer = can(lado === "receber" ? "financeiro.receber.ver" : "financeiro.pagar.ver");
  const col = (id: string) => bloco.colunas.findIndex((c) => c.id === id);
  const visiveis = bloco.colunas.filter((c) => !/^f\d$/.test(c.id) && c.id !== "entidade_tipo");
  return (
    <div className="table-wrap">
      <table aria-label={bloco.titulo} className="rel-tabela" data-testid="aging-ranking">
        <thead>
          <tr>
            {visiveis.map((c) => (
              <th key={c.id} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r" : ""}>{c.titulo}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {bloco.linhas.map((l, i) => {
            const id = l[col("acoes")];
            const nome = l[col("entidade")];
            const busca = { pessoa_id: id, pessoa_nome: nome, ...(l[col("entidade_tipo")] === "funcionario" ? { tipo: "funcionario" } : {}) };
            return (
              <tr key={i}>
                {visiveis.map((c) => {
                  const v = l[col(c.id)];
                  return (
                    <td key={c.id} data-label={c.titulo} className={c.tipo === "dinheiro" || c.tipo === "numero" ? "r num" : ""}>
                      {c.id === "acoes" ? (
                        id && podeVer ? (
                          <span className="ag-acoes">
                            <Link to={rota} search={busca as never} className="btn" data-testid="aging-ver-titulos">Ver títulos</Link>
                            {lado === "receber" && (
                              <Link to={rota} search={{ ...busca, status: "atrasado" } as never} className="btn" data-testid="aging-cobrar" title="Abre os títulos vencidos do cliente. A cobrança de cada conta (mensagem e régua) só é enviada após a sua confirmação.">
                                Ver vencidos
                              </Link>
                            )}
                          </span>
                        ) : (
                          <span className="vazio">------</span>
                        )
                      ) : c.id === "total" ? (
                        brl(v)
                      ) : c.id === "porcentagem" ? (
                        `${virgula(v)}%`
                      ) : (
                        v
                      )}
                    </td>
                  );
                })}
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
