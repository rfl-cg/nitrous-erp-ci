// UX-22: depois de uma gravação recusada, leva a pessoa ao primeiro campo com erro. Antes, quatro telas tinham cada
// uma o seu `document.querySelector(".has-error …")` com `setTimeout` e `scrollIntoView` (PessoaForm, Funcionarios,
// fiscal/Auxiliares e ItemForm) e as outras telas compridas não rolavam: aparecia «Confira os campos» e o campo
// estava três telas acima. Agora é um gancho só, que espera o React pintar, rola (com a margem do topo fixo, da barra
// de salvar e do teclado: ui/viewport-formulario.ts), dá o foco ao campo e anuncia o rótulo ao leitor de tela.
import { useCallback, useEffect, useRef, useState } from "react";
import { rolarAteCampo } from "../ui/viewport-formulario.ts";
import { reduzMovimento } from "./midia.ts";

/** O que marca um campo com erro: o `Field` com `error` (`.has-error`). Telas com outra marca passam o seletor. */
export const SELETOR_ERRO = ".has-error";
/** Campo com erro que também aceita a mensagem sozinha (`small.err` sob uma grade, lista de opções ou célula). */
export const SELETOR_ERRO_COM_MENSAGEM = ".has-error, small.err";
const FOCAVEL = 'input:not([type="hidden"]):not([disabled]), select:not([disabled]), textarea:not([disabled]), button:not([disabled]), [tabindex]:not([tabindex="-1"])';
/** Prazo para o fim de uma rolagem suave quando o navegador não avisa (`scrollend`). */
const PRAZO_ROLAGEM = 700;

/**
 * Antes de rolar: recebe o primeiro campo com erro na ordem da página (mesmo escondido, como numa etapa fechada) e
 * devolve `true` quando mudou algo que precisa de nova pintura antes de rolar (p.ex. `et.irParaErro`, que troca a etapa).
 */
export type AntesDeRolar = (campo: Element | null) => boolean | void;

/** Onde procurar no passo a passo: o `.asst` (tela cheia por cima da página, que fica `inert` e pode ter erros seus). */
export const RAIZ_ASSISTENTE = ".asst";

/**
 * UX-22c: onde procurar num formulário em camada (modal, folha do toque ou gaveta aberta): a camada, para um erro na
 * página por trás não ganhar. A cópia que só anima a saída (`.saindo`) não conta; com camadas empilhadas vale a de cima.
 */
export const RAIZ_CAMADA = '.modal-overlay:not(.saindo) > [role="dialog"], aside.drawer.open';

/**
 * Campo que de fato aparece e se alcança: não está num bloco `hidden`, numa etapa fechada nem num `display: none`, nem
 * atrás de um `inert` (a página sob o passo a passo).
 */
const visivel = (el: Element) => (el as HTMLElement).getClientRects().length > 0 && !el.closest("[inert]");

/**
 * Primeiro campo com erro na ordem da página; com `soVisivel`, só os que aparecem. `raiz`: seletor do contêiner onde
 * procurar (p.ex. `RAIZ_ASSISTENTE`); sem ele, a página inteira. Mais de um contêiner (camadas empilhadas): o último,
 * que é o de cima. Raiz pedida que não está na tela: nada.
 */
export function primeiroErro(seletor = SELETOR_ERRO, soVisivel = true, raiz?: string): HTMLElement | null {
  const onde = raiz ? Array.from(document.querySelectorAll(raiz)).at(-1) : document;
  if (!onde) return null;
  const todos = Array.from(onde.querySelectorAll<HTMLElement>(seletor));
  return (soVisivel ? todos.find(visivel) : todos[0]) ?? null;
}

/**
 * UX-22c: onde procurar o controle quando a marca do erro é só a mensagem (`small.err` ao lado de um `input.cell`
 * numa célula, numa lista de opções ou na `<legend>` de um grupo de rádios): a célula, o grupo ou o bloco do campo.
 */
const CONTEINER_DO_CAMPO = 'td, th, fieldset, .f, [role="group"], [role="radiogroup"]';

/** Primeiro controle focável e visível dentro de `onde`; com `marcadoAntes`, o marcado com erro (`aria-invalid`) ganha. */
function primeiroFocavel(onde: Element, marcadoAntes = false): HTMLElement | null {
  const todos = Array.from(onde.querySelectorAll<HTMLElement>(FOCAVEL)).filter(visivel);
  return (marcadoAntes ? todos.find((el) => el.matches('[aria-invalid="true"]')) : undefined) ?? todos[0] ?? null;
}

/**
 * O controle que recebe o foco: o próprio elemento, se focável, o primeiro focável dentro dele ou, quando ele é só a
 * mensagem de erro, o controle do contêiner mais próximo (a `<legend>` leva ao seu `<fieldset>`): o marcado com
 * `aria-invalid`, que numa célula com dois campos diz qual errou, ou o primeiro.
 */
export function alvoDoFoco(campo: HTMLElement): HTMLElement | null {
  if (campo.matches(FOCAVEL)) return campo;
  const dentro = primeiroFocavel(campo);
  if (dentro) return dentro;
  const caixa = campo.parentElement?.closest(CONTEINER_DO_CAMPO);
  return caixa ? primeiroFocavel(caixa, true) : null;
}

/** Rótulo do campo para o anúncio: o texto do `Field` (`<span>` antes do controle), o `aria-label` ou o `<label for>`. */
export function rotuloDoCampo(campo: HTMLElement, controle: HTMLElement | null): string {
  const doField = campo.matches(".f") ? campo.querySelector(":scope > span")?.textContent : null;
  const aria = controle?.getAttribute("aria-label") ?? campo.getAttribute("aria-label");
  const porId = controle?.id ? document.querySelector(`label[for="${CSS.escape(controle.id)}"]`)?.textContent : null;
  return (doField || aria || porId || "").replace(/\s+/g, " ").trim();
}

/** A mensagem de erro do campo: o próprio `.err` (marca só a mensagem) ou o `.err` dentro dele (o `Field`). */
export function mensagemDoErro(campo: HTMLElement): string {
  const msg = campo.matches(".err") ? campo.textContent : campo.querySelector(".err")?.textContent;
  return (msg ?? "").replace(/\s+/g, " ").trim();
}

/** Texto do anúncio ao leitor de tela: o rótulo do campo; sem rótulo, a própria mensagem de erro; sem nada, o genérico. */
export const textoDoAnuncio = (rotulo: string, mensagem = "") =>
  rotulo ? `Corrija o campo: ${rotulo}` : mensagem || "Corrija o campo destacado";

let regiao: HTMLElement | null = null;
/** Região `aria-live` única (fora do `#root`, que fica `inert` sob o passo a passo); o mesmo texto repetido anuncia de novo. */
function anunciar(texto: string) {
  if (!regiao?.isConnected) {
    regiao = document.createElement("div");
    regiao.className = "sr-only";
    regiao.setAttribute("role", "status");
    regiao.setAttribute("aria-live", "polite");
    regiao.dataset.testid = "anuncio-erro";
    document.body.append(regiao);
  }
  const r = regiao;
  r.textContent = "";
  requestAnimationFrame(() => { r.textContent = texto; });
}

/** Rola até o campo (suave, ou na hora com menos movimento pedido), dá o foco quando a rolagem termina e anuncia. */
function irAoCampo(campo: HTMLElement) {
  const controle = alvoDoFoco(campo);
  anunciar(textoDoAnuncio(rotuloDoCampo(campo, controle), mensagemDoErro(campo)));
  const suave = !reduzMovimento();
  const rolado = rolarAteCampo(campo, suave ? "smooth" : "instant");
  if (!controle) return;
  // o foco espera a rolagem: focar antes faria o ajuste do teclado (viewport-formulario) cortar a rolagem suave
  const focar = () => controle.focus({ preventScroll: true });
  if (!rolado || !suave) return focar();
  // só o fim da rolagem do que rolou conta (o `scrollend` da página chega ao `document`; o de uma caixa, a ela)
  let feito = false;
  const uma = () => {
    if (feito) return;
    feito = true;
    clearTimeout(prazo);
    rolado.removeEventListener("scrollend", uma);
    focar();
  };
  const prazo = setTimeout(uma, PRAZO_ROLAGEM);
  rolado.addEventListener("scrollend", uma);
}

/** FOCO-75: quantos quadros esperar a aba ou etapa do campo com erro aparecer (cerca de 160 ms a 60 quadros por segundo). */
export const QUADROS_ATE_APARECER = 10;

/**
 * FOCO-75: o primeiro campo com erro que aparece. A troca de aba ou etapa pode levar mais de uma
 * pintura: enquanto há campo com erro e nenhum aparece, tenta de novo por até `quadros`. Sem nenhum campo com erro,
 * desiste na primeira. Devolve o cancelamento.
 */
export function quandoAparecer(seletor: string, raiz: string | undefined, achou: (campo: HTMLElement) => void, quadros = QUADROS_ATE_APARECER): () => void {
  let quadro = 0;
  const tentar = (restam: number) => {
    const campo = primeiroErro(seletor, true, raiz);
    if (campo) return achou(campo);
    if (restam > 0 && primeiroErro(seletor, false, raiz)) quadro = requestAnimationFrame(() => tentar(restam - 1));
  };
  tentar(quadros);
  return () => cancelAnimationFrame(quadro);
}

/**
 * Gancho único para ir ao primeiro campo com erro. Chame o retorno depois de pôr os erros no estado (no `catch` da
 * gravação): ele espera o React pintar (`useEffect` + `requestAnimationFrame`), acha o primeiro campo visível com
 * erro, rola até ele com a margem do topo, da barra de salvar e do teclado, dá o foco e anuncia «Corrija o campo: …».
 * Passo a passo: passe `antes` (`(el) => et.irParaErro(el)`), que troca a etapa; a rolagem espera a nova pintura. E
 * passe `raiz` (`RAIZ_ASSISTENTE`), para um erro na página por trás (p.ex. o cadastro rápido embutido) não ganhar.
 * Modal, folha ou gaveta: passe `RAIZ_CAMADA`, pelo mesmo motivo.
 */
export function useIrParaErro(seletor = SELETOR_ERRO, raiz?: string) {
  const [vez, setVez] = useState(0);
  const pedido = useRef<{ antes?: AntesDeRolar; fase: "achar" | "rolar" } | null>(null);
  useEffect(() => {
    if (!pedido.current) return;
    let parar: (() => void) | undefined;
    const quadro = requestAnimationFrame(() => {
      const p = pedido.current;
      if (!p) return;
      if (p.fase === "achar" && p.antes?.(primeiroErro(seletor, false, raiz))) {
        p.fase = "rolar"; // a troca (de etapa) pinta primeiro; o efeito roda de novo depois dela
        setVez((v) => v + 1);
        return;
      }
      pedido.current = null;
      parar = quandoAparecer(seletor, raiz, irAoCampo);
    });
    return () => {
      cancelAnimationFrame(quadro);
      parar?.();
    };
  }, [vez, seletor, raiz]);
  return useCallback((antes?: AntesDeRolar) => {
    pedido.current = { antes, fase: "achar" };
    setVez((v) => v + 1);
  }, []);
}

/**
 * UX-22d: modal de um campo só cujo erro da gravação (uma frase, p.ex. de `msgErroSimples`) aparece nesse campo, como a
 * justificativa do cancelamento da nota. `falhou(msg)` mostra o erro e leva a ele (rola, dá o foco e anuncia), como nos
 * formulários; `setErro` só troca o texto (limpar ao abrir ou fechar).
 */
export function useErroNoCampo(raiz = RAIZ_CAMADA) {
  const [erro, setErro] = useState("");
  const irParaErro = useIrParaErro(SELETOR_ERRO, raiz);
  const falhou = useCallback(
    (msg: string) => {
      setErro(msg);
      if (msg) irParaErro();
    },
    [irParaErro],
  );
  return [erro, setErro, falhou] as const;
}
