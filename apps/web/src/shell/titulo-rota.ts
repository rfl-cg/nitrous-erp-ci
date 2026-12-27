import { useRouter } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { temCamadaAberta } from "../ui/layers";
import type { Modulo } from "./modules";

import { classificarFoco, deveMoverFoco, ID_CONTEUDO, podeTrocarTitulo, rotuloDoCaminho, textoDoTitulo, TITULO_BASE, tituloDaTela } from "./titulo-rota-regras";

// A11Y-09: as regras puras (e o teste de unidade delas) ficam em titulo-rota-regras.ts; aqui só o gancho do roteador.
type Troca = { pathname: string; eraPrimeira: boolean; voltou: boolean; pathChanged: boolean; anterior: { el: Element; texto: string } | null; viuGatilho: boolean; focoDecidido: boolean };
const indiceHistorico = () => (history.state?.__TSR_index as number | undefined) ?? 0;

/**
 * Chamado no Shell: depois de cada rota resolvida, põe o título da aba, anuncia a tela e leva o foco ao `main#conteudo`.
 * Devolve o texto do aviso (para a região `role="status"`).
 */
export function useTituloDaRota(lista: readonly Pick<Modulo, "label" | "to" | "grupos">[]): string {
  const router = useRouter();
  const [anuncio, setAnuncio] = useState("");
  // o último título que este gancho pôs: sobrevive à reinscrição (a lista do menu muda quando as permissões chegam)
  const nossoRef = useRef<string | null>(null);
  // o h1 que deu o título da tela atual: na troca de rota a tela de antes ainda pode estar montada (transição), e o h1 dela não vale
  const h1Ref = useRef<{ el: Element; texto: string } | null>(null);
  // Estado da navegação fora do efeito: o Suspense que esconde a tela durante o download de uma rota preguiçosa desliga e religa os
  // efeitos do Shell no meio da troca. Sem isso a troca em andamento era cancelada e a seguinte contava como «primeira» (sem foco no conteúdo).
  const estado = useRef<{ primeira: boolean; indice: number; pendente: Troca | null }>({ primeira: true, indice: indiceHistorico(), pendente: null });
  useEffect(() => {
    const e = estado.current;
    let parar: (() => void) | null = null;
    const aplicar = (h1: Element | null | undefined, pathname: string, anunciar: boolean) => {
      if (h1) h1Ref.current = { el: h1, texto: textoDoTitulo(h1) };
      const titulo = tituloDaTela(textoDoTitulo(h1) || rotuloDoCaminho(pathname, lista));
      if (podeTrocarTitulo(document.title, nossoRef.current)) { document.title = titulo; nossoRef.current = titulo; }
      if (anunciar) setAnuncio(titulo.replace(` · ${TITULO_BASE}`, ""));
    };
    const foco = () => {
      const main = document.getElementById(ID_CONTEUDO);
      const ativo = document.activeElement as HTMLElement | null;
      return classificarFoco({ ativo: !!ativo, ehCorpo: ativo === document.body, ehMain: ativo === main, dentroDoMain: !!main && !!ativo && main.contains(ativo), gatilho: !!ativo?.matches("[aria-haspopup], [aria-expanded]") });
    };
    // Uma troca de rota: título, aviso e foco. Fica em `e.pendente` até o aviso sair, para ser retomada se o efeito for religado.
    const processar = (t: Troca) => {
      parar?.();
      e.pendente = t;
      const fim = () => { if (e.pendente === t) e.pendente = null; };
      // Espera 3 quadros para a tela montar (autoFocus) e a gaveta devolver o foco; decide no último, com o foco de então.
      let quadros = 0;
      let quadro = 0;
      const passo = () => {
        if (foco() === "gatilho") t.viuGatilho = true;
        if (++quadros < 3) { quadro = requestAnimationFrame(passo); return; }
        const main = document.getElementById(ID_CONTEUDO);
        // main escondido (display: none) não recebe o foco: espera ele voltar (até ~2 s)
        if (main && !main.getClientRects().length && quadros < 120) { quadro = requestAnimationFrame(passo); return; }
        if (!t.focoDecidido) {
          t.focoDecidido = true;
          if (main && deveMoverFoco({ primeira: t.eraPrimeira, voltou: t.voltou, camadaAberta: temCamadaAberta(), caminhoMudou: t.pathChanged, foco: foco(), viuGatilho: t.viuGatilho })) main.focus({ preventScroll: true });
        }
        const anterior = t.anterior;
        const h1 = () => [...(main?.querySelectorAll("h1") ?? [])].find((el) => { const texto = textoDoTitulo(el); return texto && !(anterior && el === anterior.el && texto === anterior.texto); });
        if (h1() || !main) { aplicar(h1(), t.pathname, true); return fim(); }
        // a tela ainda carrega os dados: o título da aba usa o módulo já, mas o aviso só sai quando o h1 aparecer ou a espera (2 s) acabar
        aplicar(null, t.pathname, false);
        const obs = new MutationObserver(() => { if (h1()) { aplicar(h1(), t.pathname, true); fim(); parar?.(); } });
        obs.observe(main, { childList: true, subtree: true, characterData: true });
        const prazo = setTimeout(() => { aplicar(h1() ?? main.querySelector("h1"), t.pathname, true); fim(); parar?.(); }, 2000);
        parar = () => { obs.disconnect(); clearTimeout(prazo); parar = null; };
      };
      quadro = requestAnimationFrame(passo);
      parar = () => { cancelAnimationFrame(quadro); parar = null; };
    };
    const tratar = ({ pathChanged, toLocation }: { pathChanged: boolean; toLocation: { pathname: string } }) => {
      const novo = indiceHistorico();
      const voltou = novo < e.indice;
      e.indice = novo;
      const eraPrimeira = e.primeira;
      e.primeira = false;
      if (!pathChanged && !eraPrimeira) return;
      // o h1 da tela de antes ainda pode estar montado (transição): não vale como título da nova
      processar({ pathname: toLocation.pathname, eraPrimeira, voltou, pathChanged, anterior: eraPrimeira ? null : h1Ref.current, viuGatilho: false, focoDecidido: false });
    };
    const desfazer = router.subscribe("onResolved", tratar);
    if (e.pendente) processar(e.pendente); // efeito religado no meio de uma troca: continua de onde parou
    // O Shell pode montar depois que a rota já resolveu (ex.: «Pular tudo» da configuração inicial leva ao Início):
    // sem esse caso, a primeira tela ficava com o título de fábrica até a próxima navegação.
    else if (e.primeira && router.state.status === "idle") tratar({ pathChanged: true, toLocation: router.state.resolvedLocation ?? router.state.location });
    return () => { desfazer(); parar?.(); };
  }, [router, lista]);
  return anuncio;
}
