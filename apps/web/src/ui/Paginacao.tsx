import { CaretLeft, CaretRight } from "@phosphor-icons/react";
import type { CSSProperties, ReactNode } from "react";
import { faixaDaPagina, totalPaginas } from "../lib/paginacao";

/**
 * Navegação «Anterior / Próxima» do ROI, das promoções e da contagem cíclica (DUP-238): o par é o `BotoesPagina`,
 * com «Página N de M» no meio. Some com uma página só. O nome e a classe `roi-paginacao` ficam (CSS e E2E).
 */
export function Paginacao({ pagina, total, tamanho, paginar }: { pagina: number; total: number; tamanho: number; paginar: (p: number) => void }) {
  const paginas = totalPaginas(total, tamanho);
  if (paginas <= 1 && pagina <= 1) return null;
  return <nav aria-label="Paginação" className="roi-paginacao">
    <BotoesPagina pagina={pagina} total={total} tamanho={tamanho} paginar={paginar} meio={<span>Página {pagina} de {paginas}</span>} />
  </nav>;
}

/**
 * O par «Anterior / Próxima» das listas paginadas (DUP-235): desabilita na primeira e na última página,
 * mesmo texto e mesmas classes em toda tela. Cada tela mantém o próprio contêiner e a própria regra de
 * quando aparece (`total > N`, `paginas > 1`); o `meio` (opcional) fica entre os dois botões.
 * `icones`: ‹ › com `aria-label` (`rotulos`); no texto, `rotulos` só entra se a tela já tinha `aria-label`.
 */
export function BotoesPagina({ pagina, total, tamanho, paginar, botaoClasse = "btn", meio, rotulos, icones = false }: {
  pagina: number;
  total: number | null | undefined;
  tamanho: number;
  paginar: (pagina: number) => void;
  botaoClasse?: string;
  meio?: ReactNode;
  rotulos?: [string, string];
  icones?: boolean;
}) {
  const ultima = pagina >= totalPaginas(total, tamanho);
  return (
    <>
      <button type="button" className={botaoClasse} aria-label={rotulos?.[0]} disabled={pagina <= 1} onClick={() => paginar(pagina - 1)}>{icones ? <CaretLeft className="ic" /> : "Anterior"}</button>
      {meio}
      <button type="button" className={botaoClasse} aria-label={rotulos?.[1]} disabled={ultima} onClick={() => paginar(pagina + 1)}>{icones ? <CaretRight className="ic" /> : "Próxima"}</button>
    </>
  );
}

const OPCOES_POR_PAGINA = [20, 30, 40, 50, 60, 70, 80, 90, 100];

type Props = {
  /** Página atual (1…). Sem ela o rodapé só conta (o padrão é 1). */
  pagina?: number;
  total: number;
  /** Itens por página. Sem ele a lista toda cabe numa página. */
  tamanho?: number;
  paginar?: (pagina: number) => void;
  /** Texto da esquerda: «N {nome}». O plural vale a partir de 2 itens; sem `plural`, vale sempre `nome`. */
  nome?: string;
  plural?: string;
  /** `true`: «1–20 de 135 clientes». Padrão: só «135 clientes». */
  faixa?: boolean;
  /** Troca o texto inteiro da esquerda («Página 2 de 5»). */
  texto?: ReactNode;
  /** Vai depois do texto, depois de « · »: a soma dos cheques, o saldo ativo. */
  extra?: ReactNode;
  testidTexto?: string;
  /** Seletor «Por página», antes dos botões. */
  porPagina?: { valor: number; mudar: (n: number) => void; opcoes?: number[] };
  /** `texto`: Anterior/Próxima; `icones`: ‹ ›; `false`: só a contagem. */
  botoes?: "texto" | "icones" | false;
  /** Classe de cada botão (`btn`, `btn ghost`, `btn sm`). */
  botaoClasse?: string;
  /** Mostra o número da página entre os botões («2 de 5»; com ícones, «2/5»). */
  numero?: boolean;
  /** Com uma página só: some o rodapé inteiro (`tudo`) ou só os botões (`botoes`). Sem isto, aparece sempre. */
  esconder?: "tudo" | "botoes";
  /** `aria-label` dos botões de ícone (anterior, próxima). Movimentações mantém «Anterior»/«Próxima». */
  rotulos?: [string, string];
  /** `centro`: os botões ladeiam o texto, sem o grupo `.btns` (Configurações). */
  disposicao?: "direita" | "centro";
  style?: CSSProperties;
};

/**
 * Rodapé das listas paginadas (DUP-234): «1–20 de 135 clientes» à esquerda e «Anterior / Próxima» à direita.
 * Mesmo markup e mesmas classes (`.pager`, `.btns`, `.btn`) que cada tela escrevia à mão; as variantes de cada uma entram pelas props.
 */
export function RodapePaginacao({
  pagina = 1, total, tamanho, paginar, nome, plural, faixa = false, texto, extra, testidTexto, porPagina,
  botoes = "texto", botaoClasse = "btn", numero = false, esconder, rotulos = ["Página anterior", "Próxima página"], disposicao = "direita", style,
}: Props) {
  const porPag = tamanho ?? Math.max(total, 1);
  const paginas = totalPaginas(total, porPag);
  if (esconder === "tudo" && paginas <= 1) return null;
  const rotulo = total === 1 ? nome : plural ?? nome;
  const esquerda = texto ?? (
    <>
      {faixa ? `${faixaDaPagina(pagina, total, porPag)} de ` : ""}{total}{rotulo ? ` ${rotulo}` : ""}
      {extra ? <> · {extra}</> : null}
    </>
  );
  // A11Y-22: o rodapé é um marco de navegação (WCAG 2.4.1) e o texto da contagem é lido ao trocar de página (WCAG 4.1.3).
  // Telas com dois rodapés passam `nome` diferente a cada um, e o rótulo do marco muda com ele.
  const nomeMarco = plural ?? nome; // estável: o nome do marco não muda com a contagem (1 cliente → 2 clientes)
  const marco = `Paginação${nomeMarco ? ` de ${nomeMarco}` : ""}`;
  const contagem = (conteudo: ReactNode, testid?: string) => (
    <span role="status" aria-live="polite" aria-atomic="true" data-testid={testid}>{conteudo}</span>
  );
  const ir = (p: number) => paginar?.(p);
  const mostrarBotoes = botoes !== false && !(esconder === "botoes" && paginas <= 1);
  const meio = numero && (botoes === "icones"
    ? <span className="num muted">{pagina}/{paginas}</span>
    : <span>{pagina} de {paginas}</span>);
  const par = (centro?: ReactNode) => (
    <BotoesPagina pagina={pagina} total={total} tamanho={porPag} paginar={ir} botaoClasse={botaoClasse}
      icones={botoes === "icones"} rotulos={botoes === "icones" ? rotulos : undefined} meio={centro ?? meio} />
  );

  if (disposicao === "centro") {
    return (
      <nav className="pager" aria-label={marco} style={style}>
        {mostrarBotoes ? par(contagem(esquerda)) : contagem(esquerda)}
      </nav>
    );
  }
  return (
    <nav className="pager" aria-label={marco} style={style}>
      {contagem(esquerda, testidTexto)}
      {mostrarBotoes && (
        <div className="btns">
          {porPagina && (
            <>
              <span className="muted" style={{ marginRight: 6 }}>Por página</span>
              <select className="mini" value={porPagina.valor} onChange={(e) => porPagina.mudar(Number(e.target.value))} aria-label="Itens por página">
                {(porPagina.opcoes ?? OPCOES_POR_PAGINA).map((n) => <option key={n}>{n}</option>)}
              </select>
            </>
          )}
          {par()}
        </div>
      )}
    </nav>
  );
}
