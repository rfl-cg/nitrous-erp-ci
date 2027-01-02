import { assinarTamanho, emCss } from "../lib/tamanho-tela.ts";
import { assinarModoUI } from "../shell/modo-ui.ts";
const MARGEM = 12;
const CAMPO = "input, select, textarea";

/** Ancestral que rola o campo (folha, painel); sem ele, é a própria página. */
function rolavel(el: HTMLElement): HTMLElement | null {
  for (let p = el.parentElement; p && p !== document.body && p !== document.documentElement; p = p.parentElement) {
    const o = getComputedStyle(p).overflowY;
    if ((o === "auto" || o === "scroll") && p.scrollHeight > p.clientHeight) return p;
  }
  return null;
}

/** Faixa vertical livre da tela, em px do `getBoundingClientRect`. */
export type Faixa = { cima: number; baixo: number };

/**
 * Quanto rolar para o retângulo `r` ficar inteiro na faixa `livre` (0: já está). `minimo` rola só o necessário;
 * `centro` (UX-22, ir ao campo com erro) leva ao meio da faixa quando precisa rolar. Mais alto que a faixa: o topo.
 */
export function ajusteRolagem(r: { top: number; bottom: number }, livre: Faixa, modo: "minimo" | "centro" = "minimo"): number {
  if (r.bottom - r.top > livre.baixo - livre.cima) return r.top - livre.cima;
  if (r.top >= livre.cima && r.bottom <= livre.baixo) return 0;
  if (modo === "centro") return (r.top + r.bottom) / 2 - (livre.cima + livre.baixo) / 2;
  return r.bottom > livre.baixo ? r.bottom - livre.baixo : r.top - livre.cima;
}

/**
 * Área livre da tela: a `visualViewport` (acima do teclado) menos o topo fixo e a barra de salvar (`comBarras`),
 * dentro da `caixa` que rola o campo, se houver, com uma margem pequena.
 */
function faixaLivre(caixa: HTMLElement | null, comBarras: boolean): Faixa {
  const vv = window.visualViewport;
  const vTopo = vv?.offsetTop ?? 0;
  const vBase = vv ? vv.offsetTop + vv.height : window.innerHeight;
  // no celular, a tela dos moldes tem o próprio topo (`.cel-cabeca`) e rodapé (`.cel-rodape`), no lugar dos da casca
  const topo = comBarras ? Math.max(0, ...[".top", ".cel-cabeca"].map((s) => document.querySelector(s)?.getBoundingClientRect().bottom ?? 0)) : 0;
  // a barra de baixo do celular (CEL-01) só conta quando está na tela: escondida, a caixa dela não tem altura
  const deBaixo = comBarras ? (document.querySelector(".cel-rodape") ?? document.querySelector(".savebar") ?? document.querySelector(".cs-barra")) : null;
  const caixaDeBaixo = deBaixo?.getBoundingClientRect();
  const barra = caixaDeBaixo?.height ? caixaDeBaixo.top : Infinity;
  const c = caixa?.getBoundingClientRect();
  return {
    cima: Math.max(vTopo, topo, c?.top ?? -Infinity) + MARGEM,
    baixo: Math.min(vBase, barra, c?.bottom ?? Infinity) - MARGEM,
  };
}

function rolar(r: { top: number; bottom: number }, caixa: HTMLElement | null, livre: Faixa, modo: "minimo" | "centro", behavior: ScrollBehavior): number {
  const ajuste = ajusteRolagem(r, livre, modo);
  // o ajuste vem em px da tela; a janela rola nessa unidade, mas dentro do zoom a caixa conta em px de CSS (A-01)
  if (ajuste) (caixa ?? window).scrollBy({ top: caixa ? emCss(ajuste) : ajuste, behavior });
  return ajuste;
}

/** O que rolou: a caixa (folha, painel) ou, sem ela, a página (`document`, onde o `scrollend` da página chega). */
export type Rolado = HTMLElement | Document;

/**
 * UX-22: leva o campo ao meio da área livre (só se ele não estiver inteiro nela), no computador e no toque; devolve
 * o que rolou (a caixa ou o `document`), ou `null` quando já estava inteiro. No passo a passo (`.asst`, tela cheia) e num diálogo valem só a caixa que rola e o teclado.
 */
export function rolarAteCampo(campo: HTMLElement, behavior: ScrollBehavior): Rolado | null {
  const caixa = rolavel(campo);
  return rolar(campo.getBoundingClientRect(), caixa, faixaLivre(caixa, !campo.closest('.asst, [role="dialog"]')), "centro", behavior) ? (caixa ?? document) : null;
}

/**
 * Rola só o necessário para o campo ficar inteiro na área livre: da `visualViewport` (acima do teclado)
 * menos a barra de salvar fixa, com uma margem pequena.
 */
function revelar(campo: HTMLElement) {
  if (!window.visualViewport || document.documentElement.dataset.ui === "desktop") return;
  // a folha ainda subindo põe o campo abaixo da tela e o ajuste rolaria o formulário para o meio: mede depois de ela chegar
  const subindo = campo.closest(".sheet")?.getAnimations().filter((x) => x.playState === "running") ?? [];
  if (subindo.length) {
    void Promise.allSettled(subindo.map((x) => x.finished)).then(() => {
      if (document.activeElement === campo) revelar(campo);
    });
    return;
  }
  rolar(campo.getBoundingClientRect(), rolavel(campo), faixaLivre(null, true), "minimo", "instant");
}

/**
 * Lista suspensa sob um campo (`ui/ListaSugestoes`): campo e lista têm de aparecer inteiros, acima do teclado e da barra de
 * salvar, no computador e no toque. Primeiro rola, na hora. Quando não há o que rolar que resolva (último campo do formulário,
 * janela baixa), numa janela a lista entra no fluxo (a janela cresce e rola) e na página ela abre para cima do campo. Numa
 * tabela (`.table-wrap`, que recorta o que flutua) a lista entra sempre no fluxo: a linha cresce enquanto ela está aberta.
 * Com `semRolar` (a pessoa já rolou a página com a lista aberta) só a lista se ajusta: a rolagem fica onde está.
 */
export function revelarComLista(campo: HTMLElement, lista: HTMLElement, semRolar = false) {
  delete lista.dataset.lado;
  lista.style.top = lista.style.bottom = lista.style.maxHeight = "";
  const janela = !!campo.closest('.asst, [role="dialog"]');
  const recortada = !!campo.closest(".table-wrap");
  if (recortada) lista.dataset.lado = "fluxo";
  const faixa = () => {
    const livre = faixaLivre(rolavel(campo), !janela);
    if (janela) return livre;
    // o que mais flutua sobre o formulário: a faixa de seções presa no topo (toque) e a dock embaixo do computador
    const secoes = document.querySelector(".form-nav")?.getBoundingClientRect();
    if (secoes && secoes.width > secoes.height) livre.cima = Math.max(livre.cima, secoes.bottom + MARGEM);
    const dock = document.documentElement.dataset.dock === "embaixo" ? document.querySelector(".dock")?.getBoundingClientRect() : undefined;
    if (dock?.height) livre.baixo = Math.min(livre.baixo, dock.top - MARGEM);
    return livre;
  };
  const juntos = () => ({ top: campo.getBoundingClientRect().top, bottom: lista.getBoundingClientRect().bottom });
  const trazer = () => {
    if (!semRolar) rolar(juntos(), rolavel(campo), faixa(), "minimo", "instant");
    const livre = faixa();
    const r = juntos();
    return { livre, coube: r.top >= livre.cima - 1 && r.bottom <= livre.baixo + 1 };
  };
  let { livre, coube } = trazer();
  if (!coube && janela && !recortada) {
    lista.dataset.lado = "fluxo";
    ({ livre, coube } = trazer());
  }
  if (coube) return;
  // ao menos duas opções à vista; o resto rola dentro da lista
  const limitar = (px: number) => Math.min(lista.offsetHeight, Math.max(96, Math.floor(emCss(px))));
  // pendurada na barra de filtros (toque), a lista abre acima da barra inteira, não por cima das linhas anteriores ao campo
  const pai = lista.offsetParent;
  const topo = pai?.matches(".toolbar") ? pai.getBoundingClientRect().top : campo.getBoundingClientRect().top;
  const abaixo = livre.baixo - lista.getBoundingClientRect().top;
  const acima = topo - livre.cima - 4;
  if (janela || recortada || acima <= abaixo || !lista.offsetParent) {
    lista.style.maxHeight = `${limitar(abaixo)}px`;
    return;
  }
  const altura = limitar(acima);
  // medido antes de virar a lista: sem ela embaixo a página encurta, a rolagem recua e a barra desce, e `topo` ficaria do desenho anterior
  const recuo = lista.offsetParent.getBoundingClientRect().bottom - topo;
  lista.dataset.lado = "acima";
  lista.style.maxHeight = `${altura}px`;
  // presa por baixo: resultados mais curtos encolhem a lista sem soltá-la do campo
  lista.style.top = "auto";
  lista.style.bottom = `${emCss(recuo) + 4}px`;
}

/** Onde estão a página e o que rola o campo: muda só quando algo rolou. */
export const posicaoDaRolagem = (campo: HTMLElement) => `${Math.round(window.scrollY)}:${Math.round(rolavel(campo)?.scrollTop ?? 0)}`;

let tocando = false;
/** Há um dedo na tela: ninguém rola a página por conta própria (a barra do navegador recolhendo também redimensiona). */
export const tocandoATela = () => tocando;

/** Uma única assinatura atende as barras de todas as telas, inclusive ao rotacionar. */
export function iniciarViewportFormulario() {
  const viewport = window.visualViewport;
  if (!viewport) return;
  let seguranca: ReturnType<typeof setTimeout> | undefined;
  const variaveis = () => {
    const root = document.documentElement;
    if (root.dataset.ui === "desktop") {
      // computador: sem variáveis de teclado. Tira as que sobraram de antes (a janela passou por celular ou tablet): o CSS volta aos valores de fábrica
      for (const v of ["--vv-h", "--vv-top", "--teclado"]) root.style.removeProperty(v);
      return;
    }
    // Pinch zoom não é teclado; não deslocar barras durante a ampliação.
    const zoom = viewport.scale !== 1;
    const teclado = zoom ? 0 : Math.max(0, window.innerHeight - viewport.height - viewport.offsetTop);
    // A-01: as variáveis entram em CSS dentro do zoom do <html>; px da tela viram px do zoom
    root.style.setProperty("--vv-h", `${emCss(zoom ? window.innerHeight : viewport.height)}px`);
    root.style.setProperty("--vv-top", `${emCss(zoom ? 0 : viewport.offsetTop)}px`);
    root.style.setProperty("--teclado", `${emCss(teclado)}px`);
  };
  const campoAtivo = () => {
    const el = document.activeElement;
    return el instanceof HTMLElement && el.matches(CAMPO) ? el : null;
  };
  // Só quando o teclado abre/fecha e quando o campo ganha o foco; nunca a cada `scroll`, para a pessoa poder rolar até outro campo.
  const reposicionar = () => {
    variaveis();
    const campo = campoAtivo();
    if (campo && !tocando) revelar(campo);
  };
  viewport.addEventListener("resize", reposicionar);
  viewport.addEventListener("scroll", variaveis);
  window.addEventListener("resize", reposicionar);
  document.addEventListener("focusin", () => {
    variaveis();
    const campo = campoAtivo();
    if (campo) requestAnimationFrame(() => revelar(campo));
  });
  // `tocando` volta a false no fim do toque, no cancelamento e, por segurança, 1,5 s depois do último toque.
  const soltar = () => { clearTimeout(seguranca); tocando = false; };
  document.addEventListener("touchstart", () => { tocando = true; clearTimeout(seguranca); seguranca = setTimeout(soltar, 1500); }, { passive: true });
  for (const ev of ["touchend", "touchcancel"]) document.addEventListener(ev, soltar, { passive: true });
  variaveis();
  assinarTamanho(variaveis); // o zoom mudou: as variáveis em px do zoom mudam junto
  // O modo muda no meio de um redimensionar (janela que encolhe e volta, rotação, zoom): sem isto as variáveis ficavam com a medida do
  // meio do caminho (ex.: 1 px de altura) e a barra de salvar, que se ancora nelas, saía da tela até o próximo evento.
  assinarModoUI(variaveis);
}
