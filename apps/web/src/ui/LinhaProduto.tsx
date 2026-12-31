import { Fragment, type ButtonHTMLAttributes, type LiHTMLAttributes, type ReactNode } from "react";
import { FotoProduto } from "./FotoProduto";
import "./linha-produto.css";

// A linha de produto do projeto (docs/DESIGN-UI.md §2, Rafael, 26/12/2026): foto, nome e cada número com o próprio título, o total à
// direita e mais forte. Nada de «5×» nem «30 un × R$ 27,90». Mudam só os títulos de um assunto para o outro.

export type ColunaProduto = { titulo: string; valor: ReactNode; tom?: "mudo" | "aviso" | "perigo" | "ok"; testid?: string };

export { comUnidade } from "../lib/numeros";

/** Os pedaços da segunda linha («código · variação · lote»), sem separador sobrando quando um deles está vazio. */
export function juntar(...partes: ReactNode[]) {
  const cheias = partes.filter((x) => x !== false && x !== null && x !== undefined && x !== "");
  if (cheias.length === 0) return null;
  return cheias.map((x, i) => (
    <Fragment key={i}>
      {i > 0 && " · "}
      {x}
    </Fragment>
  ));
}

type Props = Omit<LiHTMLAttributes<HTMLElement>, "title" | "children"> & {
  /** `foto_id` do produto; vazio mostra o ícone de pacote no mesmo quadro. */
  foto?: string | null;
  nome: ReactNode;
  /** Código, variação, lote, canal, desconto. */
  secundaria?: ReactNode;
  /** Entradas vazias (`false`, `null`) somem: é assim que o campo oculto (custo sem permissão, conferência cega) fica de fora. */
  colunas?: (ColunaProduto | false | null | undefined)[];
  /** Menos/mais ou «Adicionar»: fica no lugar da última coluna. */
  controle?: ReactNode;
  /** Caixa de marcar, antes da foto. */
  marca?: ReactNode;
  /** Toque na foto (só com foto cadastrada): o quadro vira um botão com este rótulo. */
  toqueFoto?: { rotulo: string; aoTocar: () => void };
  /** Toque no nome e na segunda linha, que viram um botão (recebe também os gestos de pressionar e segurar). */
  toque?: ButtonHTMLAttributes<HTMLButtonElement>;
  /** `div` quando a linha não é item de uma lista (cartão solto, célula). */
  como?: "li" | "div";
  children?: ReactNode;
};

const visiveis = (colunas: Props["colunas"]) => (colunas ?? []).filter((c): c is ColunaProduto => !!c);

/** Só as colunas com título, para quem já tem o produto identificado em volta (comparação de revisões, por exemplo).
 *  `total` diz se a última é o total, à direita e mais forte. */
export function ColunasProduto({ colunas, total = true }: { colunas: Props["colunas"]; total?: boolean }) {
  const cols = visiveis(colunas);
  return (
    <dl className="lp-cols">
      {cols.map((c, i) => (
        <div key={c.titulo} className={`lp-col ${total && i > 0 && i === cols.length - 1 ? "lp-fim" : ""} ${c.tom ? `lp-t-${c.tom}` : ""}`} data-testid={c.testid}>
          <dt>{c.titulo}</dt>
          <dd>{c.valor}</dd>
        </div>
      ))}
    </dl>
  );
}

export function LinhaProduto({ foto, nome, secundaria, colunas, controle, marca, toqueFoto, toque, como: Linha = "li", children, className = "", ...resto }: Props) {
  const cols = visiveis(colunas);
  return (
    <Linha {...resto} className={`lp ${controle ? "lp-com-controle" : ""} ${className}`}>
      {marca}
      {toqueFoto && foto ? (
        <button type="button" className="lp-foto-bt" aria-label={toqueFoto.rotulo} onClick={toqueFoto.aoTocar}>
          <FotoProduto id={foto} />
        </button>
      ) : (
        <FotoProduto id={foto} />
      )}
      <div className="lp-corpo">
        {toque ? (
          <button type="button" {...toque} className={`lp-toque ${toque.className ?? ""}`}>
            <span className="lp-nome">{nome}</span>
            {secundaria ? <span className="lp-sec">{secundaria}</span> : null}
          </button>
        ) : (
          <>
            <div className="lp-nome">{nome}</div>
            {secundaria ? <div className="lp-sec">{secundaria}</div> : null}
          </>
        )}
        {(cols.length > 0 || controle) && (
          <div className="lp-pe">
            {cols.length > 0 && <ColunasProduto colunas={cols} total={!controle} />}
            {controle ? <div className="lp-controle">{controle}</div> : null}
          </div>
        )}
        {children}
      </div>
    </Linha>
  );
}

/** Produto numa célula de tabela com colunas próprias: a tabela já tem os títulos, a célula ganha só a foto de 40 px. */
export function CelulaProduto({ foto, children }: { foto?: string | null; children: ReactNode }) {
  return (
    <span className="lp-cel">
      <FotoProduto id={foto} w={96} className="cp-foto-mini" />
      <span className="lp-cel-tx">{children}</span>
    </span>
  );
}
