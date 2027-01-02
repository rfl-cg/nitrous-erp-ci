// Uma seção de tela do celular (CEL-02): o título diz do que é, com um total ou um link ao lado.
// Usada pelos grupos da ListaCelular e pelas seções da Ficha.
import { useId, type ReactNode } from "react";
import "./celular.css";
import "./lista.css";

export type SecaoProps = {
  titulo: string;
  /** Total ou contagem à direita («R$ 979,90»). */
  resumo?: string;
  /** Link à direita («Ver todas»). */
  acao?: { rotulo: string; aoTocar: () => void };
  testid?: string;
  children: ReactNode;
};

export function Secao({ titulo, resumo, acao, testid, children }: SecaoProps) {
  const id = useId();
  return (
    <section className="cel-secao" aria-labelledby={id} data-testid={testid}>
      <header>
        <h2 id={id}>{titulo}</h2>
        {resumo && <span className="cel-secao-resumo">{resumo}</span>}
        {acao && (
          <button type="button" className="cel-link" onClick={acao.aoTocar}>
            {acao.rotulo}
          </button>
        )}
      </header>
      {children}
    </section>
  );
}
