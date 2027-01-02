// «Voltar» devolve a tela onde a pessoa estava. O roteador do app sobe a página a cada navegação e não guarda a posição
// (ligar o `scrollRestoration` dele mudaria todas as telas de hoje), então a Tela do celular guarda por entrada do histórico:
// voltar para a mesma entrada restaura; abrir a mesma tela de novo (entrada nova) começa no alto.
// A posição é a de uma LINHA (`data-ancora`; a tocada, ou a primeira à vista), e não só os pixels: as alturas de cima mudam entre a ida e a volta (linhas
// fora da tela são estimadas, foto que chega depois), e o número de pixels levaria a outro registro.
import { useLayoutEffect } from "react";

type Posicao = { y: number; ancora?: string; topo?: number };

const posicoes = new Map<string, Posicao>();
/** Quanto insistir, no máximo, enquanto o conteúdo (lista, fotos) chega. */
const PRAZO_MS = 3000;
/** Parada no lugar por este tempo, está assentada. */
const ASSENTADA_MS = 1000;

/** A chave da entrada do histórico, lida na hora: trocar o endereço sem sair da tela (filtro na URL) gera outra. */
const entrada = () => (window.history.state as { __TSR_key?: string } | null)?.__TSR_key ?? "";
const linha = (ancora: string) => document.querySelector<HTMLElement>(`.cel-tela [data-ancora="${CSS.escape(ancora)}"]`);

/** `tocada`: a linha que a pessoa tocou, que é a que ela espera reencontrar no mesmo lugar. */
function posicaoAtual(tocada?: HTMLElement | null): Posicao {
  const y = window.scrollY;
  if (tocada) return { y, ancora: tocada.dataset.ancora, topo: tocada.getBoundingClientRect().top };
  const topo = document.querySelector(".cel-tela > header, .cel-tela > .cel-cabeca")?.getBoundingClientRect().bottom ?? 0;
  // a primeira linha que aparece abaixo do topo (busca binária: a ordem no documento é a ordem na tela)
  const linhas = document.querySelectorAll<HTMLElement>(".cel-tela [data-ancora]:not([hidden] [data-ancora])");
  let a = 0;
  let b = linhas.length;
  while (a < b) {
    const meio = (a + b) >> 1;
    if (linhas[meio].getBoundingClientRect().bottom > topo + 1) b = meio;
    else a = meio + 1;
  }
  const el = linhas[a];
  return el ? { y, ancora: el.dataset.ancora, topo: el.getBoundingClientRect().top } : { y };
}

const DESISTE = ["touchstart", "pointerdown", "wheel", "keydown"];

export function useRolagemLembrada(nome: string) {
  useLayoutEffect(() => {
    const chave = () => `${entrada()}:${nome}`;
    const alvo = posicoes.get(chave());
    let restaurando = Boolean(alvo && alvo.y > 0);
    let quadro = 0;
    let inicio = 0;
    let parada = 0;
    const desistir = () => {
      restaurando = false;
      cancelAnimationFrame(quadro);
    };
    const tentar = (agora: number) => {
      if (!restaurando || !alvo) return;
      inicio ||= agora;
      const el = alvo.ancora === undefined ? null : linha(alvo.ancora);
      const falta = el ? el.getBoundingClientRect().top - alvo.topo! : alvo.y - window.scrollY;
      if (Math.abs(falta) >= 1) {
        window.scrollBy(0, falta);
        parada = 0;
      } else parada ||= agora;
      if (agora - inicio > PRAZO_MS || (parada && agora - parada > ASSENTADA_MS)) return desistir();
      quadro = requestAnimationFrame(tentar);
    };
    // depois do roteador, que sobe a página ao terminar de pintar a rota nova
    if (restaurando) quadro = requestAnimationFrame(tentar);
    const guardar = (tocada?: HTMLElement | null) => {
      if (!restaurando) posicoes.set(chave(), posicaoAtual(tocada));
    };
    const aoRolar = () => guardar();
    // o toque que abre um registro também guarda: o endereço pode ter mudado sem a página rolar
    const aoClicar = (e: Event) => guardar((e.target as Element).closest<HTMLElement>("[data-ancora]"));
    window.addEventListener("scroll", aoRolar, { passive: true });
    window.addEventListener("click", aoClicar, true);
    // a pessoa mexeu: a rolagem é dela
    for (const ev of DESISTE) window.addEventListener(ev, desistir, { passive: true, capture: true });
    return () => {
      desistir();
      window.removeEventListener("scroll", aoRolar);
      window.removeEventListener("click", aoClicar, true);
      for (const ev of DESISTE) window.removeEventListener(ev, desistir, { capture: true });
    };
  }, [nome]);
}
