// A moldura de uma tela do celular (CEL-02): Topo preso no alto, o conteúdo rolando com a página e a barra de baixo encostada.
// Rola o documento (e não uma caixa) para a barra do navegador recolher e para «voltar» reencontrar a posição.
import type { ReactNode } from "react";
import { useRolagemLembrada } from "./useRolagemLembrada";
import "./celular.css";

export type TelaProps = {
  /** O `Topo` (ou `TopoSelecao`). */
  topo?: ReactNode;
  /** `BarraInferior` nas telas de lista e início; `RodapeTarefa` dentro de uma tarefa. Uma barra por vez. */
  rodape?: ReactNode;
  children: ReactNode;
  /** Nome da tela para lembrar a rolagem («clientes», «cliente:123»). */
  nome: string;
  testid?: string;
};

export function Tela({ topo, rodape, children, nome, testid }: TelaProps) {
  useRolagemLembrada(nome);
  return (
    <div className="cel cel-tela" data-testid={testid}>
      {topo}
      <main className="cel-corpo">{children}</main>
      {rodape}
    </div>
  );
}
