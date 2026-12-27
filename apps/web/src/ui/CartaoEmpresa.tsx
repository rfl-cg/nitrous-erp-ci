import type { ReactNode } from "react";
import "./cartao-empresa.css";

/**
 * O cartão dos dados achados pelo CNPJ (CNPJ-62): o mesmo na primeira empresa e em cada loja nova. `visiveis` é quantas linhas já apareceram
 * (a revelação em sequência do primeiro cadastro); sem ele, todas.
 */
export function CartaoEmpresa({ cabecalho, linhas, buscando = false, visiveis, testid }: { cabecalho: ReactNode; linhas: [string, string][]; buscando?: boolean; visiveis?: number; testid: string }) {
  return (
    <div className="cfg-auto" data-testid={testid}>
      <div className="cfg-auto-h">{cabecalho}</div>
      <dl>
        {linhas.map(([rotulo, v], i) => (
          <div key={rotulo} style={{ display: "contents" }}>
            <dt>{rotulo}</dt>
            <dd>{buscando || (visiveis !== undefined && visiveis <= i) ? <span className="cfg-sk" /> : <span className="v on" data-testid={`${testid}-${i}`}>{v || "Não informado"}</span>}</dd>
          </div>
        ))}
      </dl>
    </div>
  );
}
