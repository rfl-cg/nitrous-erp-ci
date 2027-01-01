// A-01: «Tamanho da tela», o zoom da interface salvo na conta (acessibilidade para quem não lê o tamanho padrão).
// Decisão e motivos em docs/DESIGN-UI.md («Tamanho da tela»). Resumo:
// - o zoom é a propriedade CSS `zoom` no <html>: texto, botões, ícones, espaços e SVG crescem juntos, inclusive o que é px escrito no código;
// - o zoom NÃO muda as media queries nem as unidades vh/vw. Por isso: (1) o PostCSS do vite.config troca `Nvh`/`Nvw` por `calc(N * var(--vh))`;
//   (2) aqui as media queries de largura/altura em px são reescritas (× zoom) com `mediaText`, para o layout reorganizar pela largura
//   efetiva (a mesma regra do Reflow, WCAG 1.4.10): a 150%, uma janela de 1140 px vale como 760 px;
// - coordenadas de ponteiro e `getBoundingClientRect` vêm em px da tela: quem as escreve de volta em `style` divide por `zoomAtual()` (`emCss`).
// Em 100% nada disto age (sem `zoom`, sem reescrita de media query).
//
// TAMANHO-62: quem nunca escolheu fica no «Automático», decidido por aparelho (`automaticoDoAparelho`): 125% em computador com mouse e
// tela de 1600 px de CSS ou mais; 100% no resto (notebook, toque, Modo vendedor). E só amplia se a janela continuar de computador depois
// (`automaticoNaJanela`, reavaliado ao redimensionar). O script inline do index.html faz a mesma conta.

import { casa, CONSULTA_MOUSE } from "./midia.ts";
import { criarAvisos } from "./store-externo.ts";
import { apagar, gravar, ler } from "./armazenamento.ts";

export const TAMANHOS = [90, 100, 110, 125, 150, 175] as const;
export type Tamanho = (typeof TAMANHOS)[number];
export const TAMANHO_PADRAO: Tamanho = 100;
/** «Sem escolha»: o tamanho vem do aparelho. Nunca vai ao servidor (lá é a chave ausente). */
export const AUTOMATICO = 0;
export type Escolha = Tamanho | typeof AUTOMATICO;
export const ESCOLHAS: readonly Escolha[] = [AUTOMATICO, ...TAMANHOS];
/** O automático da tela grande, e a partir de que largura (px de CSS) a tela conta como grande. */
export const TAMANHO_TELA_GRANDE: Tamanho = 125;
export const LARGURA_TELA_GRANDE = 1600;
/** Abaixo desta largura efetiva a interface é a de celular (shell/modo-ui.ts). */
export const LARGURA_CELULAR = 768;
/** Largura efetiva mínima (px de CSS) que a interface precisa ter: o piso do Reflow (WCAG 1.4.10). Abaixo disso o zoom é limitado. */
export const LARGURA_MINIMA = 320;
/** Dica de primeira pintura (script inline do index.html lê esta chave): o valor certo vem da conta. */
export const CHAVE_DICA = "nitrous:tamanho-tela";

export const ehTamanho = (n: unknown): n is Tamanho => TAMANHOS.includes(n as Tamanho);

/** Maior tamanho que cabe: a largura efetiva (largura ÷ zoom) não pode passar abaixo de `LARGURA_MINIMA`. */
export function tamanhoEfetivo(pedido: number, largura: number): Tamanho {
  const alvo = ehTamanho(pedido) ? pedido : TAMANHO_PADRAO;
  const cabem = TAMANHOS.filter((t) => t <= alvo && (largura * 100) / t >= LARGURA_MINIMA);
  return cabem.length ? cabem[cabem.length - 1] : TAMANHOS[0];
}
/** O tamanho que vale numa janela: abaixo de 768 px (celular em pé ou janela estreita) a opção não existe e fica 100%, para uma
 * escolha antiga não prender ninguém (CEL-01). Quem usa o zoom num computador ou tablet continua com ele, ainda que a largura efetiva
 * passe a ser a de celular. */
export const tamanhoNaJanela = (pedido: number, largura: number): Tamanho => (largura < LARGURA_CELULAR ? TAMANHO_PADRAO : tamanhoEfetivo(pedido, largura));
export const cabe = (t: Tamanho, largura: number) => t <= TAMANHO_PADRAO || (largura * 100) / t >= LARGURA_MINIMA;

export type Aparelho = {
  mouse: boolean;
  /** `screen.width`: px de CSS do monitor, já descontada a escala do sistema (não muda ao redimensionar a janela). */
  tela: number;
  /** `outerWidth` e `innerWidth`: a razão entre eles é o zoom do navegador (o Chrome não o desconta de `screen.width`). */
  janelaFora: number;
  janelaDentro: number;
};

/**
 * O automático de um aparelho. A medida é a largura do monitor como a página a enxerga, `screen.width ÷ zoom do navegador`: assim um
 * Full HD com a escala do Windows em 125% (1536) ou com o navegador em 125% já está ampliado e não cresce de novo, e redimensionar a
 * janela não muda nada. O zoom do navegador só conta acima de 1,07 (as bordas de uma janela não maximizada dão 1,01 a 1,04).
 */
export function automaticoDoAparelho({ mouse, tela, janelaFora, janelaDentro }: Aparelho): Tamanho {
  const razao = janelaFora / janelaDentro;
  const largura = tela / (razao > 1.07 ? razao : 1);
  return mouse && largura >= LARGURA_TELA_GRANDE ? TAMANHO_TELA_GRANDE : TAMANHO_PADRAO;
}

/**
 * O automático numa janela: a ampliação do aparelho só vale se a largura efetiva continuar de computador. Sem isto, uma janela em meia
 * tela num monitor grande (768 a 959 px) viraria a interface de celular. A 125%, é preciso ter 960 px de janela. O `zoom` não muda
 * `innerWidth`, então a borda não entra em laço. Só o automático: um tamanho escolhido vale como foi escolhido.
 */
export const automaticoNaJanela = (doAparelho: Tamanho, janela: number): Tamanho => ((janela * 100) / doAparelho >= LARGURA_CELULAR ? doAparelho : TAMANHO_PADRAO);

/** O Modo vendedor não tem automático: é uma coluna de celular, também no computador. */
export const ehModoVendedor = (caminho: string) => /^\/campo(\/|$)/.test(caminho);

// O aparelho é decidido uma vez por carga (como a primeira pintura): trocar de monitor ou abrir o painel do navegador não faz a tela pular.
// A janela conta a cada leitura.
const doAparelho: Tamanho =
  typeof window === "undefined"
    ? TAMANHO_PADRAO
    : automaticoDoAparelho({ mouse: casa(CONSULTA_MOUSE), tela: window.screen.width, janelaFora: window.outerWidth, janelaDentro: window.innerWidth });

/** O tamanho do «Automático» nesta tela e nesta rota. */
export const tamanhoAutomatico = (caminho: string = location.pathname): Tamanho => (ehModoVendedor(caminho) ? TAMANHO_PADRAO : automaticoNaJanela(doAparelho, window.innerWidth));
export const resolver = (e: Escolha): Tamanho => (e === AUTOMATICO ? tamanhoAutomatico() : e);
export const rotuloDoTamanho = (e: Escolha, automatico: Tamanho) => (e === AUTOMATICO ? `Automático (${automatico}% nesta tela)` : `${e}%`);

/** Passo para o atalho: o vizinho na lista (`dir` = 1 aumenta, -1 diminui), pulando o que não cabe. */
export function vizinho(atual: Tamanho, dir: 1 | -1, largura: number): Tamanho {
  const i = TAMANHOS.indexOf(atual);
  for (let j = i + dir; j >= 0 && j < TAMANHOS.length; j += dir) if (cabe(TAMANHOS[j], largura)) return TAMANHOS[j];
  return atual;
}

// o script do index.html já pôs o zoom da dica antes da primeira pintura: parte dele
let zoom = typeof document === "undefined" ? 1 : (Number(document.documentElement.dataset.zoom) || 100) / 100;
const avisos = criarAvisos();

/** Fator aplicado agora (1 = 100%). */
export const zoomAtual = () => zoom;
/** Pixels da tela (ponteiro, getBoundingClientRect) → px de CSS dentro do zoom. */
export const emCss = (px: number) => px / zoom;
/** Canto de uma etiqueta que segue o ponteiro (px da tela → px de CSS): à direita e abaixo, virando de lado perto das bordas. */
export function aoLadoDoPonteiro(clientX: number, clientY: number, largura: number, altura: number) {
  const px = emCss(clientX), py = emCss(clientY);
  return {
    x: px + 14 + largura > emCss(innerWidth) - 6 ? Math.max(6, px - largura - 14) : px + 14,
    y: py + 14 + altura > emCss(innerHeight) - 6 ? Math.max(6, py - altura - 14) : py + 14,
  };
}
/** Largura da janela em px de CSS efetivos: é com ela que as media queries e o modo da interface decidem. */
export const larguraEfetiva = () => window.innerWidth / zoom;
export const assinarTamanho = avisos.assinar;

/** Aplica o tamanho pedido (já limitado pela largura da janela). Idempotente. */
export function aplicarTamanho(novoPedido: number) {
  const z = tamanhoNaJanela(novoPedido, window.innerWidth) / 100;
  if (z === zoom) return;
  zoom = z;
  const raiz = document.documentElement;
  if (z === 1) {
    raiz.style.removeProperty("zoom");
    raiz.style.removeProperty("--z");
    delete raiz.dataset.zoom;
  } else {
    raiz.style.setProperty("zoom", String(z));
    raiz.style.setProperty("--z", String(z));
    raiz.dataset.zoom = String(Math.round(z * 100)); // guarda-arred: zoom em %, não é dinheiro
  }
  // as media queries de largura/altura são reescritas pelo script do index.html (também antes da primeira pintura)
  (window as unknown as { __nitrousMedia?: (z: number) => void }).__nitrousMedia?.(z);
  avisos.avisar();
}

/** Guarda a escolha da conta como dica da próxima primeira pintura (sem dica = automático). */
export function guardarDica(e: Escolha) {
  if (e === AUTOMATICO) apagar("local", CHAVE_DICA);
  else gravar("local", CHAVE_DICA, String(e));
}

/** Para telas fora da casca (Modo vendedor): o mesmo que a primeira pintura usaria, sem ir ao servidor. */
export function aplicarDaDica() {
  const dica = Number(ler("local", CHAVE_DICA));
  aplicarTamanho(ehTamanho(dica) ? dica : tamanhoAutomatico());
}

// com sessão, a escolha da conta manda mesmo que o aparelho não guarde a dica (armazenamento bloqueado)
let daConta: Escolha | null = null;
/** A casca diz a escolha da conta (e a aplica); `null` ao sair dela, quando volta a valer a dica. */
export function definirEscolhaDaConta(e: Escolha | null) {
  daConta = e;
  if (e !== null) aplicarTamanho(resolver(e));
}

/** A janela mudou de largura: o que cabe e o automático mudam. Vale em qualquer tela, com ou sem sessão. */
export function reavaliarTamanho() {
  if (casa("print")) return; // a impressão tem a largura do papel
  if (daConta === null) aplicarDaDica();
  else aplicarTamanho(resolver(daConta));
}
