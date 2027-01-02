// A linha de lista do celular (CEL-02), de 52 a 76 px: o nome primeiro, o valor em destaque e a situação em palavras.
// Na seleção a mesma linha vira caixa de marcar; segurar uma linha entra na seleção. Linha de produto não é esta:
// é a `LinhaProduto` (DESIGN-UI §2), que a ListaCelular aceita como qualquer outro `<li>`.
import { CaretRight, CheckSquare, Square, type Icon } from "@phosphor-icons/react";
import type { MouseEvent, ReactNode } from "react";
import { useSegurar } from "../../lib/segurar";
import "./celular.css";
import "./lista.css";

export type Tom = "sucesso" | "aviso" | "perigo" | "info" | "neutro";

export type LinhaProps = {
  titulo: string;
  secundaria?: ReactNode;
  /** Já formatado («R$ 1.234.567,89»). */
  valor?: string;
  situacao?: { texto: string; tom?: Tom; icone?: Icon; testid?: string };
  /** Foto ou selo antes do texto. */
  inicio?: ReactNode;
  aoTocar?: () => void;
  /** A linha abre folha ou diálogo sem trocar de rota: anuncia `aria-haspopup="dialog"` (A11Y-08). */
  abreDialogo?: boolean;
  /** Com endereço, a linha é um link. */
  href?: string;
  /** Mostra que a linha abre outra tela. */
  seta?: boolean;
  /** Da `useSelecao().daLinha(id)`: presente só no modo de seleção. */
  selecao?: { marcada: boolean; alternar: () => void; desabilitada?: boolean };
  /** Nome do alvo para o leitor de tela, quando o conteúdo sozinho não diz o que o toque faz. */
  rotulo?: string;
  /** Botão próprio ao lado do alvo (um botão não pode ficar dentro de outro). */
  acao?: ReactNode;
  /** `data-*` do item (estado do registro). */
  dados?: Record<`data-${string}`, string>;
  aoSegurar?: () => void;
  testid?: string;
};

export function Linha({ titulo, secundaria, valor, situacao, inicio, aoTocar, abreDialogo, href, seta, selecao, aoSegurar, testid, rotulo, acao, dados }: LinhaProps) {
  const segurar = useSegurar();
  const Sit = situacao?.icone;
  const gestos = aoSegurar && !selecao ? segurar(aoSegurar) : undefined;
  const conteudo = (
    <>
      {selecao && (selecao.marcada ? <CheckSquare className="cel-caixa marcada" weight="fill" aria-hidden="true" /> : <Square className="cel-caixa" aria-hidden="true" />)}
      {inicio}
      <span className="cel-linha-texto">
        <span className="cel-linha-titulo">{titulo}</span>
        {secundaria && <span className="cel-linha-sec">{secundaria}</span>}
      </span>
      {(valor || situacao) && (
        <span className="cel-linha-fim">
          {valor && <span className="cel-linha-valor">{valor}</span>}
          {situacao && (
            <span className="cel-situacao" data-tom={situacao.tom ?? "neutro"} data-testid={situacao.testid}>
              {Sit && <Sit aria-hidden="true" />}
              {situacao.texto}
            </span>
          )}
        </span>
      )}
      {seta && !selecao && <CaretRight className="cel-seta" aria-hidden="true" />}
    </>
  );
  const seguir = (e: MouseEvent) => {
    if (!aoTocar || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return; // só o endereço: o link segue
    e.preventDefault();
    aoTocar();
  };
  return (
    <li className={acao ? "cel-linha com-acao" : "cel-linha"} data-testid={testid} {...dados}>
      {selecao ? (
        <button type="button" role="checkbox" aria-checked={selecao.marcada} aria-label={rotulo} disabled={selecao.desabilitada} className="cel-linha-alvo" onClick={selecao.alternar}>
          {conteudo}
        </button>
      ) : href !== undefined ? (
        <a className="cel-linha-alvo" aria-label={rotulo} href={href} onClick={seguir} {...gestos}>
          {conteudo}
        </a>
      ) : aoTocar || aoSegurar ? (
        <button type="button" className="cel-linha-alvo" aria-label={rotulo} aria-haspopup={abreDialogo ? "dialog" : undefined} onClick={aoTocar} {...gestos}>
          {conteudo}
        </button>
      ) : (
        <div className="cel-linha-alvo">{conteudo}</div>
      )}
      {acao}
    </li>
  );
}
