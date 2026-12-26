// DUP-198: o menu «Colunas» (botão com o ícone `Columns` + Popover com uma caixa de marcar por coluna) das listas e do relatório.
// Cada tela escrevia o seu; aqui está o único. O Popover (e o modo de toque, que vira Sheet) é o de `ui.tsx`.
// Quem guarda a escolha continua sendo a tela (`usePrefLocal` ou outro): este componente só desenha e avisa qual caixa mudou
// (`aoAlternar(id, marcada)`), e a tela monta a lista nova do jeito que já montava, então o que fica gravado não muda.
// As variantes de aparência existem porque as telas tinham marcação diferente (classes, `aria-label`, texto); cada uma
// passa o que já usava.
// V-07: a lista de vendas separa o menu em grupos com título («Colunas de hoje», «Colunas novas»), com texto de ajuda por
// coluna e coluna travada por falta de permissão. Quem não passa `grupos`, `sub` ou `bloqueio` desenha o menu de antes.
import { Columns, Lock } from "@phosphor-icons/react";
import { Fragment, type CSSProperties, type ReactNode } from "react";
import { alternarNaLista } from "../lib/alternar-na-lista.ts";
import { Popover } from "./ui";
import "./colunas-menu.css";

export { alternarNaLista };

export type ColunaMenu = {
  id: string;
  rotulo: string;
  /** Texto de ajuda sob o rótulo. */
  sub?: string;
  /** Coluna travada: a caixa fica desmarcada e desabilitada, com um cadeado; o texto diz o motivo (vira o `title`). */
  bloqueio?: string;
};
/** Parte do menu com título próprio e, à direita dele, uma ação opcional. */
export type GrupoColunas = { titulo: string; colunas: ColunaMenu[]; acao?: { rotulo: string; aoClicar: () => void; testId?: string } };

type Props = {
  /** Colunas que podem ser marcadas, na ordem em que aparecem no menu. */
  colunas?: ColunaMenu[];
  /** No lugar de `colunas`: as colunas em grupos com título, separados por uma linha. */
  grupos?: GrupoColunas[];
  /** Nota no fim do menu. */
  rodape?: ReactNode;
  /** Classe do menu (`Popover`), para a tela ajustar a largura. */
  classe?: string;
  /** Ids das colunas marcadas. */
  visiveis: string[];
  /** Chamado ao marcar (`marcada = true`) ou desmarcar uma coluna. A tela monta a lista nova e grava. */
  aoAlternar: (id: string, marcada: boolean) => void;
  /** Quando existe, o menu termina com o separador e «Restaurar padrão». */
  aoRestaurar?: () => void;
  /** Colunas que não podem ser desmarcadas (aparecem marcadas e desabilitadas, antes das outras). */
  fixas?: ColunaMenu[];
  /** Texto do `.h` no topo do menu («Colunas visíveis», ou a ajuda do relatório). */
  cabecalho?: string;
  /** `aria-label` do botão (e o texto dele na variante `botao`). */
  rotulo?: string;
  /** `title` do botão (só a variante `icone` das listas de cadastro usa). */
  title?: string;
  /**
   * `ghost`: `btn ghost` só com o ícone (listas de Vendas e Fiscal);
   * `icone`: `icon-btn` (Cadastros, Itens, Boletos);
   * `botao`: `btn` com o ícone e o `rotulo` escrito (Relatórios).
   */
  variante?: "ghost" | "icone" | "botao";
  /** Lado em que o menu abre. Padrão: `right` (só o Relatório abre à esquerda). */
  alinhar?: "left" | "right";
  /** Moldura do conteúdo. Padrão: a da variante `ghost` (`padding: 6`); nas outras, linhas soltas no menu (`.h`, `label.it`). */
  moldura?: { className?: string; style?: CSSProperties; testId?: string };
  /** Classe e estilo de cada linha (`label`). Padrão: `it` (na variante `ghost`, também `display: flex; gap: 8`). `className: null` deixa a linha sem classe. */
  linha?: { className?: string | null; style?: CSSProperties };
  /** `data-testid` do botão. */
  testId?: string;
  /** `data-testid` da caixa de marcar de cada coluna. */
  testIdColuna?: (id: string) => string;
};

const MOLDURA_GHOST = { style: { padding: 6 } } satisfies Props["moldura"];
const LINHA_GHOST = { className: "it", style: { display: "flex", gap: 8 } } satisfies Props["linha"];

export function ColunasMenu({ colunas = [], grupos = [], rodape, classe, visiveis, aoAlternar, aoRestaurar, fixas = [], cabecalho, rotulo = "Colunas", title, variante = "ghost", alinhar = "right", moldura = variante === "ghost" ? MOLDURA_GHOST : undefined, linha = variante === "ghost" ? LINHA_GHOST : undefined, testId, testIdColuna }: Props) {
  const classeLinha = linha?.className === undefined ? "it" : (linha.className ?? undefined);
  const caixa = (c: ColunaMenu) => (
    <label key={c.id} className={c.bloqueio ? `${classeLinha ?? ""} off`.trim() : classeLinha} style={linha?.style} title={c.bloqueio}>
      <input type="checkbox" checked={visiveis.includes(c.id) && !c.bloqueio} disabled={!!c.bloqueio} onChange={(e) => aoAlternar(c.id, e.target.checked)} data-testid={testIdColuna?.(c.id)} />
      {c.sub ? (
        <span className="nm">
          {c.rotulo}
          <em>{c.sub}</em>
        </span>
      ) : (
        c.rotulo
      )}
      {c.bloqueio && <Lock className="ic sm" aria-hidden="true" />}
    </label>
  );
  return (
    <Popover
      align={alinhar}
      className={classe}
      trigger={({ toggle, ref, open }) => (
        <button ref={ref} className={variante === "ghost" ? "btn ghost" : variante === "botao" ? "btn" : "icon-btn"} onClick={toggle} aria-expanded={open} aria-label={variante === "botao" ? undefined : rotulo} title={title} data-testid={testId}>
          <Columns className="ic" />
          {variante === "botao" && rotulo}
        </button>
      )}
    >
      {() => {
        const corpo = (
          <>
            {cabecalho && <div className="h">{cabecalho}</div>}
            {fixas.map((c) => (
              <label key={c.id} className={classeLinha} style={linha?.style}>
                <input type="checkbox" checked disabled /> {c.rotulo}
              </label>
            ))}
            {colunas.map(caixa)}
            {grupos.map((g, i) => (
              <Fragment key={g.titulo}>
                {i > 0 && <div className="sep" />}
                <div className="h">
                  {g.titulo}
                  {g.acao && (
                    <button type="button" onClick={g.acao.aoClicar} data-testid={g.acao.testId}>
                      {g.acao.rotulo}
                    </button>
                  )}
                </div>
                {g.colunas.map(caixa)}
              </Fragment>
            ))}
            {aoRestaurar && (
              <>
                <div className="sep" />
                <button className="it" onClick={aoRestaurar}>
                  Restaurar padrão
                </button>
              </>
            )}
            {rodape && <div className="foot">{rodape}</div>}
          </>
        );
        return moldura ? (
          <div className={`colunas-menu ${moldura.className ?? ""}`.trim()} style={moldura.style} data-testid={moldura.testId}>
            {corpo}
          </div>
        ) : (
          corpo
        );
      }}
    </Popover>
  );
}
