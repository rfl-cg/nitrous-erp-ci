import type { ReactNode } from "react";

/** Tabela com os mesmos valores do gráfico: alternativa para leitor de tela e para quem prefere números. */
export function TabelaAlt({ colunas, linhas, legenda }: { colunas: string[]; linhas: ReactNode[][]; legenda?: string }) {
  return (
    <div className="pn-tabela-wrap" tabIndex={0} role="region" aria-label={legenda ?? "Tabela de valores"}>
      <table aria-label={legenda ?? "Tabela de valores"} className="pn-tabela">
        <thead>
          <tr>{colunas.map((c) => <th key={c} scope="col">{c}</th>)}</tr>
        </thead>
        <tbody>
          {linhas.map((l, i) => <tr key={i}>{l.map((c, j) => <td key={j} className="num">{c}</td>)}</tr>)}
        </tbody>
      </table>
    </div>
  );
}
