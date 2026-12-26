// DUP-240: as três linhas de estado que a lista de pessoas e a de itens escreviam dentro do `<tbody>` (carregando → erro → vazio).
// Irmã do `CorpoDaLista` (DUP-219), que devolve um nó fora de tabela: aqui cada estado é uma `<tr>` com uma célula que ocupa a largura toda.
// As linhas do conteúdo ficam com a tela (`itens.map(…)` logo depois).
import type { ReactNode } from "react";
import { ErroCarregar, estadoDaLista, type ConsultaComErro } from "./ErroCarregar";

/**
 * - carregando: 6 linhas `skeleton-row`;
 * - erro sem dado em cache: `ErroCarregar` com «Tentar de novo» (`oque` completa o título);
 * - `vazio` (o `Empty` já montado pela tela): só aparece quando `semLinhas` é verdadeiro e a consulta não está carregando nem com erro.
 * `colunas` é o número de colunas da tabela (o `colSpan` de cada célula).
 */
export function LinhasDaTabela({ q, colunas, oque, semLinhas, vazio }: { q: ConsultaComErro; colunas: number; oque: string; semLinhas: boolean; vazio: ReactNode }) {
  const estado = estadoDaLista(q, semLinhas);
  return (
    <>
      {q.isLoading &&
        Array.from({ length: 6 }).map((_, i) => (
          <tr key={i} className="skeleton-row">
            <td colSpan={colunas}>
              <span className="skeleton" />
            </td>
          </tr>
        ))}
      {estado === "erro" && (
        <tr>
          <td colSpan={colunas}>
            <ErroCarregar q={q} oque={oque} />
          </td>
        </tr>
      )}
      {estado === "vazio" && (
        <tr>
          <td colSpan={colunas}>{vazio}</td>
        </tr>
      )}
    </>
  );
}
