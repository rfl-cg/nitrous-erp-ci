// «Voltar» devolve a tela onde a pessoa estava. O roteador do app sobe a página a cada navegação e não guarda a posição
// (ligar o `scrollRestoration` dele mudaria todas as telas de hoje), então a Tela do celular guarda por entrada do histórico:
// voltar para a mesma entrada restaura; abrir a mesma tela de novo (entrada nova) começa no alto.
import { useLayoutEffect } from "react";

const posicoes = new Map<string, number>();
/** Quanto esperar o conteúdo (lista que ainda chega) ficar alto o bastante. */
const PRAZO_MS = 3000;

export function useRolagemLembrada(nome: string) {
  useLayoutEffect(() => {
    const entrada = (window.history.state as { __TSR_key?: string } | null)?.__TSR_key ?? "";
    const chave = `${entrada}:${nome}`;
    const alvo = posicoes.get(chave) ?? 0;
    let observador: ResizeObserver | undefined;
    let prazo: number | undefined;
    let restaurando = alvo > 0;
    const desistir = () => {
      restaurando = false;
      observador?.disconnect();
      window.clearTimeout(prazo);
    };
    const tentar = () => {
      if (!restaurando) return;
      window.scrollTo(0, alvo);
      if (Math.abs(window.scrollY - alvo) < 2) desistir();
    };
    const guardar = () => {
      if (!restaurando) posicoes.set(chave, window.scrollY);
    };
    // depois do roteador, que sobe a página ao terminar de pintar a rota nova
    const quadro = requestAnimationFrame(() => {
      if (!restaurando) return;
      observador = new ResizeObserver(tentar);
      observador.observe(document.body);
      prazo = window.setTimeout(desistir, PRAZO_MS); // debounce:ok prazo para o conteúdo chegar, não digitação
      tentar();
    });
    window.addEventListener("scroll", guardar, { passive: true });
    // a pessoa mexeu: a rolagem é dela
    for (const ev of ["touchstart", "wheel", "keydown"]) window.addEventListener(ev, desistir, { passive: true });
    return () => {
      cancelAnimationFrame(quadro);
      desistir();
      window.removeEventListener("scroll", guardar);
      for (const ev of ["touchstart", "wheel", "keydown"]) window.removeEventListener(ev, desistir);
    };
  }, [nome]);
}
