// O que a pessoa digitou e ainda não salvou: um ouvinte só, usado pelo «Recarregar» da troca de loja (TrocaEspera) e pela guarda da
// loja da tela (loja-da-tela.ts).
import { CAMADA_GAVETA, camadaAberta } from "./atalhos";

const NA_PAGINA = "main.page, main.cp-col, .cp-painel";
/** Janelas e gavetas ficam fora da página. */
const NA_CAMADA = ".modal, aside.drawer";
/** Onde há formulário. */
export const FORMULARIOS = `${NA_PAGINA}, ${NA_CAMADA}`;
/** Digitar aqui é procurar ou filtrar: não há o que perder. */
export const SO_PARA_ACHAR = 'input[type="search"], .sel-longa input, [role="search"], .toolbar, [class*="filtro"], .cp-busca, .cv-busca, .fin-busca, .rel-busca, .conc-busca, .wh-busca, .op-busca, .rastro-busca, .pager, .roi-paginacao, table input[type="checkbox"]';

/** O caminho da tela em que se digitou: qualquer campo da página; formulário na página; formulário numa janela ou gaveta. */
let qualquer = "";
let naPagina = "";
let naCamada = "";
function marcar(el: Element) {
  if (el.closest?.(NA_PAGINA)) qualquer = location.pathname;
  if (!el.closest?.(FORMULARIOS) || el.closest(SO_PARA_ACHAR)) return;
  if (el.closest(NA_CAMADA)) naCamada = location.pathname;
  else naPagina = location.pathname;
}
if (typeof document !== "undefined") {
  document.addEventListener("input", (e) => { if (e.isTrusted) marcar(e.target as Element); }, true);
}

/** Escolha sem o evento nativo do `<select>` (`ui/SelectBusca`): conta como preenchimento, também para o `onInput` da tela. */
export function escolheuEm(campo: Element) {
  marcar(campo);
  campo.dispatchEvent(new Event("input", { bubbles: true }));
}

/** Digitou em algum campo desta página (inclusive busca): «Recarregar» pergunta antes. */
export const digitouAqui = () => qualquer === location.pathname;

/** Há formulário preenchido nesta tela. O que foi digitado numa janela só conta enquanto ela está aberta. */
export const preencheuAqui = () => naPagina === location.pathname || (naCamada === location.pathname && camadaAberta(document, CAMADA_GAVETA));

/** O que foi digitado já não conta (descartado de propósito ou outra tela). */
export const esquecerPreenchido = () => { naPagina = ""; naCamada = ""; };

/** Uma gravação deu certo. Com uma janela aberta ela é da janela (cadastro rápido, ajuste): o formulário da página atrás continua. */
export function salvouOPreenchido() {
  naCamada = "";
  if (!camadaAberta(document, CAMADA_GAVETA)) naPagina = "";
}

/** A guarda de algum formulário aberto (useSaidaSegura) recusaria sair agora? Pergunta com um `beforeunload` de mentira. */
export function guardaRecusaria(): boolean {
  const saida = new Event("beforeunload", { cancelable: true });
  window.dispatchEvent(saida);
  return saida.defaultPrevented;
}
