import { Fragment, Children, cloneElement, isValidElement, useEffect, useState, type MouseEvent, type PointerEvent, type ReactElement, type ReactNode, type HTMLAttributes } from "react";
import { useModoUI } from "../shell/modo-ui";
import { ListaTruncada } from "./ui";
import { contagemSelecionados } from "../lib/format";
import { useSegurar } from "../lib/segurar";
import { LinhasDaTabela } from "./LinhasDaTabela";

export type ColunaResponsiva = { id: string; label: string; prioridade: 1 | 2 | 3; papel?: "selecao" | "acoes"; /** só celular: a coluna não entra no cartão (aparece em outro lugar, ex.: a prévia rápida); tablet e computador não mudam */ semCartao?: boolean; /** no tablet, a coluna que recebe a linha secundária (padrão: a primeira de prioridade 1) */ principal?: boolean };
type Elemento = ReactElement<HTMLAttributes<HTMLElement> & { children?: ReactNode }>;
const elementos = (node: ReactNode): Elemento[] => Children.toArray(node).flatMap(n => {
  if (!isValidElement(n)) return [];
  const el = n as Elemento;
  return el.type === Fragment ? elementos(el.props.children) : [el];
});

const texto = (node: ReactNode): string => Children.toArray(node).map(n => isValidElement(n) ? texto((n.props as { children?: ReactNode }).children) : String(n)).join("");

/** Reutiliza as células e os handlers da tabela, inclusive permissões e menus.
 * Colunas seguem a ordem das células visíveis, sem inferir importância pela posição.
 */
/** Barra do lote no toque: `acoes` recebe o mesmo menu "Mais ações" da tela (ex.: um Popover). */
/** UI-08: classe da 5ª coluna da tabela (a que some até 760 px). `posicao` é o índice (a partir de 0) da célula na linha, contando a de seleção. Devolve `base` com a classe somada. */
export function col5Cel(posicao: number, base = ""): string | undefined {
  return (posicao === 4 ? `${base} col5-oculta-cel` : base).trim() || undefined;
}
export type LoteCartoes = { quantidade: number; acoes: ReactNode; limpar: () => void };

export function TabelaResponsiva({ children, colunas, className = "", semEnvoltorioDesktop = false, lote, reiniciar, semCartoes = false, paginada = false, total, rotulo, aoSegurar }: { /** segurar o cartão no celular (ver `ListaCartoes`) */ aoSegurar?: (chave: string) => void; /** A11Y-21: o nome da lista (o mesmo do título da tela, «Clientes»): vira o `aria-label` da `<table>` (computador e tablet) e da lista em cartões (celular). Sem ele a tabela fica sem nome para o leitor de tela. */ rotulo?: string; /** a lista já vem paginada pela API (`useListaPaginada` + `CarregarMais`): sem corte nem botão locais */ paginada?: boolean; /** total na API, para «Selecionar todos (N de TOTAL)» */ total?: number; children: Elemento; colunas?: ColunaResponsiva[]; className?: string; semEnvoltorioDesktop?: boolean; lote?: LoteCartoes; reiniciar?: string; semCartoes?: boolean }) {
  const modo = useModoUI();
  const secoesCab = elementos(children.props.children);
  const cabecalhos = elementos(elementos(secoesCab.find(s => s.type === "thead")?.props.children)[0]?.props.children);
  const celulas = cabecalhos.length ? cabecalhos : elementos(elementos(secoesCab.find(s => s.type === "tbody")?.props.children)[0]?.props.children);
  colunas ??= celulas.map((c, i) => ({ id: String(i), label: cabecalhos.length ? texto(c.props.children) : "", prioridade: 1 }));
  // `semCartoes`: tabela só com a linha de carregando/vazio (célula única), que não vira cartão.
  const tabela = rotulo ? cloneElement(children, { "aria-label": rotulo }) : children;
  if (modo === "desktop" || semCartoes) return semEnvoltorioDesktop ? tabela : <div className={className}>{tabela}</div>;
  const secoes = elementos(children.props.children);
  const corpo = secoes.find(s => s.type === "tbody");
  const legenda = secoes.find(s => s.type === "caption"); // o celular só leva o corpo da tabela: a legenda vira o título dos cartões
  if (modo === "celular") return <>{legenda && <div className={legenda.props.className}>{legenda.props.children}</div>}<ListaCartoes aoSegurar={aoSegurar} rotulo={rotulo} testid={(children.props as Record<string, unknown>)["data-testid"] as string | undefined} colunas={colunas} lote={lote} reiniciar={reiniciar} paginada={paginada} total={total} linhas={elementos(corpo?.props.children).filter(l => l.type !== LinhasDaTabela)} todos={elementos(elementos(secoes.find(s => s.type === "thead")?.props.children)[0]?.props.children)[colunas.findIndex(c => c.papel === "selecao")]?.props.children} /></>;
  // Tablet: prioridade 3 sai das colunas e prioridade 2 também abaixo de 900 px (classe `col-p2`, ver mobile.css);
  // o que sai vai para uma linha secundária na primeira coluna principal, para que nada some do toque.
  const principal = colunas.findIndex(c => c.principal);
  const alvo = principal >= 0 ? principal : colunas.findIndex(c => c.prioridade === 1 && !c.papel);
  return <div className={className}>{cloneElement(children, rotulo ? { "aria-label": rotulo } : {}, secoes.map(secao => ["thead", "tbody", "tfoot"].includes(String(secao.type)) ? cloneElement(secao, { key: String(secao.type) }, elementos(secao.props.children).map(linha => {
    const cels = elementos(linha.props.children);
    // contagem diferente: o cabeçalho e o corpo ainda se alinham por índice; só a linha secundária fica de fora
    if (import.meta.env.DEV && cels.length !== colunas.length) console.warn(`TabelaResponsiva: ${cels.length} células para ${colunas.length} colunas`);
    const secundarias = secao.type === "tbody" && cels.length === colunas.length ? campoSecundarios(colunas, cels) : [];
    return cloneElement(linha, {}, cels.flatMap((cel, i) => {
      const c = colunas[i];
      if (c?.prioridade === 3) return [];
      if (c?.prioridade === 2) return [cloneElement(cel, { className: `${cel.props.className ?? ""} col-p2`.trim() })];
      if (i === alvo && secundarias.length) return [cloneElement(cel, {}, <>{cel.props.children}<div className="cel-sec">{secundarias.map(({ c: col, cel: sec }) => <span key={col.id} className={col.prioridade === 2 ? "sec-p2" : undefined}><b>{col.label}:</b> {sec.props.children}</span>)}</div></>)];
      return [cel];
    }));
  })) : cloneElement(secao, { key: String(secao.type) })))}</div>;
}

/** Células das colunas de prioridade 2 e 3 que têm valor (sem «—»), para a linha secundária do tablet e do cartão. */
function campoSecundarios(colunas: ColunaResponsiva[], cels: Elemento[]) {
  return cels.flatMap((cel, i) => {
    const c = colunas[i];
    const vazio = Children.toArray(cel.props.children).length === 0 || texto(cel.props.children).trim() === "—";
    return c && c.prioridade !== 1 && !c.papel && !vazio ? [{ c, cel }] : [];
  });
}

/** Os `data-*` da linha (`data-testid`, `data-situacao`…) vão para o cartão: o mesmo seletor vale no desktop e no celular. */
function atributosData(props: object) {
  return Object.fromEntries(Object.entries(props).filter(([k]) => k.startsWith("data-")));
}

export function ListaCartoes({ aoSegurar, colunas, linhas, todos, lote, reiniciar, testid, paginada = false, total, rotulo }: { /** segurar o cartão (toque, ~450 ms) chama isto com a `key` da linha; o clique do fim do gesto é engolido */ aoSegurar?: (chave: string) => void; /** A11Y-21: nome da lista para o leitor de tela (o `rotulo` da `TabelaResponsiva`); sem ele vale «Lista em cartões» */ rotulo?: string; paginada?: boolean; total?: number; /** o `data-testid` da tabela original, para o mesmo seletor valer no desktop e nos cartões */ testid?: string; colunas: ColunaResponsiva[]; linhas: Elemento[]; todos?: ReactNode; lote?: LoteCartoes; reiniciar?: string }) {
  const [limite, setLimite] = useState(paginada ? Infinity : 30);
  useEffect(() => setLimite(paginada ? Infinity : 30), [reiniciar, paginada]);
  const [selecionando, setSelecionando] = useState(false);
  const selecao = colunas.findIndex(c => c.papel === "selecao");
  const segurar = useSegurar();
  /** Segurar o cartão fora de botões e links; no link o navegador mantém o menu dele («abrir em nova aba»). */
  const gestos = (chave: string) => {
    if (!aoSegurar) return {};
    const g = segurar(() => aoSegurar(chave));
    const noControle = (e: { target: EventTarget }) => !!(e.target as HTMLElement).closest("button, a, input, select, textarea, label");
    return {
      ...g,
      style: { userSelect: "none" } as const,
      onContextMenu: (e: MouseEvent) => !noControle(e) && e.preventDefault(),
      onPointerDown: (e: PointerEvent) => !noControle(e) && g.onPointerDown(e),
    };
  };
  return <section className="lista-cartoes" aria-label={rotulo ?? "Lista em cartões"} data-testid={testid}>
    {selecao >= 0 && <button className="btn" onClick={() => setSelecionando(!selecionando)} aria-pressed={selecionando}>{selecionando ? "Concluir seleção" : "Selecionar"}</button>}
    {selecionando && todos && <label className="cartao-todos">{todos}<span>Selecionar todos ({total !== undefined && total > linhas.length ? `${linhas.length} de ${total}` : linhas.length})</span></label>}
    {linhas.slice(0, limite).map((linha, index) => <article key={linha.key ?? index} className={`lista-cartao ${linha.props.className ?? ""}`} {...atributosData(linha.props)} onClick={e => { if (!(e.target as HTMLElement).closest("button, a, input, select, textarea, label, [role=button]")) linha.props.onClick?.(e); }}
      {...gestos(String(linha.key ?? index))}>
      {(() => {
        const cels = elementos(linha.props.children);
        const campo = (celula: Elemento, c: ColunaResponsiva, extra = "") => <div key={c.id} className={`cartao-campo ${c.papel ?? ""} ${extra}`.trim()}>
          {!c.papel && <small>{c.label}</small>}{celula.props.children}
        </div>;
        // prioridade 3 não ocupa coluna da tabela, mas aparece no fim do cartão (sem os valores vazios); as ações ficam por último
        const secundarios = cels.length === colunas.length ? campoSecundarios(colunas, cels).filter(({ c }) => c.prioridade === 3 && !c.semCartao) : [];
        return <>
          {cels.map((celula, i) => {
            const c = colunas[i];
            if (!c || c.prioridade === 3 || c.papel === "acoes" || (c.papel === "selecao" && !selecionando)) return null;
            return campo(celula, c);
          })}
          {secundarios.map(({ c, cel }) => campo(cel, c, "sec"))}
          {cels.map((celula, i) => colunas[i]?.papel === "acoes" ? campo(celula, colunas[i]) : null)}
        </>;
      })()}
    </article>)}
    {limite < linhas.length && <button className="btn" onClick={() => setLimite(n => n + 30)}>Carregar mais</button>}
    {lote && lote.quantidade > 0 && <div className="lote-cartoes" role="toolbar" aria-label="Ações em lote">
      <span className="count">{contagemSelecionados(lote.quantidade)}</span>
      {lote.acoes}
      <button className="btn ghost" onClick={lote.limpar}>Limpar</button>
    </div>}
  </section>;
}

/** PAG-02: «N de TOTAL» perto do título quando a lista paginada tem mais registros do que os carregados (some quando cabe tudo). */
export function ContagemLista({ lista }: { lista: { carregados: number; data?: { total: number } } }) {
  const total = lista.data?.total ?? 0;
  if (total <= lista.carregados) return null;
  return <span className="muted num contagem-lista" role="status" data-testid="contagem-lista">{lista.carregados} de {total}</span>;
}

/**
 * «Carregar mais N» da lista paginada pela API (`useListaPaginada`); some quando não há próxima página (e no computador).
 * Sem próxima página e com menos linhas que o `total` (o computador pede 200 de uma vez), mostra «Mostrando 200 de N»
 * (`ListaTruncada`, ROB-30) em vez de cortar calado. É o padrão (ROB-34), porque o corte é do `useListaPaginada` e vale
 * para toda lista; quem tiver motivo para não avisar passa `avisarCorte={false}` e explica num comentário.
 */
export function CarregarMais({ lista, carregados, avisarCorte = true }: { /** linhas já carregadas, quando a resposta não tem `items` (relatórios em blocos) */ carregados?: number; avisarCorte?: boolean; lista: { hasNextPage: boolean; isFetchingNextPage: boolean; fetchNextPage: () => unknown; porPagina: number; carregados: number; data?: { total: number } } }) {
  const total = lista.data?.total ?? 0;
  const tem = carregados ?? lista.carregados;
  if (!lista.hasNextPage) return avisarCorte && total > tem ? <ListaTruncada teto={tem} total={total} /> : null;
  const faltam = Math.min(lista.porPagina, total - tem);
  return <div className="pager carregar-mais rel-noprint">
    <button className="btn" type="button" data-testid="carregar-mais" disabled={lista.isFetchingNextPage} onClick={() => void lista.fetchNextPage()}>
      {lista.isFetchingNextPage ? "Carregando…" : `Carregar mais ${faltam}`}
    </button>
  </div>;
}
