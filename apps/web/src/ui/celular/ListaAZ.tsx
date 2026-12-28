// A lista em ordem de agenda do celular (CEL-02, «Minha carteira» no protótipo aprovado): seções por letra com a letra
// presa no alto, índice lateral que acompanha o dedo e «#» para o que não começa por letra. Os dados vêm de uma `FonteAZ`
// (`az.ts`): a lista inteira do aparelho ou um servidor que pagina.
// Só as linhas perto da tela existem no documento (são 5.000 nomes numa carteira grande). As posições saem dos totais por
// letra e de uma altura de linha igual para todas, então saltar cai na letra certa mesmo antes de os nomes chegarem.
import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useDebouncedValor } from "../../lib/debounce";
import { CorpoDaLista } from "../CorpoDaLista";
import { AvisoAtualizar, FaixaErro, type ConsultaComErro } from "../ErroCarregar";
import { blocosAZ, letraEm, trechoAZ, type FonteAZ } from "./az";
import { EsqueletoLista } from "./Estados";
import { IndiceLetras } from "./IndiceLetras";
import { desenharLinha, useAncoras, type ComoDesenhar } from "./linhas";
import "./celular.css";
import "./lista.css";
import "./az.css";

export type ListaAZProps<T> = ComoDesenhar<T> & {
  fonte: FonteAZ<T>;
  /** A consulta das letras (ou da lista inteira): dá o carregando e o erro. */
  consulta: ConsultaComErro;
  /** Completa «Não foi possível carregar …» («os clientes»). */
  oque: string;
  /** Nome da lista para o leitor de tela («Clientes»). */
  rotulo: string;
  vazio: ReactNode;
  /** Uma página do servidor falhou com a lista na tela: o aviso fica à vista, e tocar nele busca de novo. */
  falha?: ConsultaComErro | null;
};

// a última altura medida vale para a próxima abertura: o «voltar» já encontra a lista do tamanho certo
let medidas = { cabecalho: 36, linha: 69 };
const resumoDasLetras = (blocos: readonly { letra: string; total: number }[]) => blocos.map((b) => `${b.letra}${b.total}`).join();

/** O que está preso no alto e embaixo da tela. */
function faixaDaTela(el: Element) {
  const tela = el.closest(".cel-tela");
  return {
    topo: tela?.querySelector(":scope > header, :scope > .cel-cabeca")?.getBoundingClientRect().bottom ?? 0,
    base: tela?.querySelector(":scope > .cel-barra, :scope > .cel-rodape")?.getBoundingClientRect().top ?? window.innerHeight,
  };
}

export function ListaAZ<T>({ fonte, consulta, oque, rotulo, vazio, falha, chave, linha, marca }: ListaAZProps<T>) {
  const vazia = !fonte.letras.some((l) => l.total > 0);
  return (
    <CorpoDaLista q={consulta} oque={oque} carregando={<EsqueletoLista />} vazio={vazia ? vazio : null}>
      {() => (
        <>
          <AvisoAtualizar q={consulta} />
          <Agenda fonte={fonte} rotulo={rotulo} como={{ chave, linha, marca }} />
          {falha && (
            <div className="cel-az-falha">
              <FaixaErro refazer={() => void falha.refetch()} texto={`Não foi possível carregar ${oque} deste trecho da lista.`} testid="az-falha" />
            </div>
          )}
        </>
      )}
    </CorpoDaLista>
  );
}

function Agenda<T>({ fonte, rotulo, como }: { fonte: FonteAZ<T>; rotulo: string; como: ComoDesenhar<T> }) {
  const [alturas, setAlturas] = useState(medidas);
  const blocos = useMemo(() => blocosAZ(fonte.letras, alturas.cabecalho, alturas.linha), [fonte.letras, alturas]);
  const ultimo = blocos[blocos.length - 1];
  const altura = ultimo ? ultimo.topo + ultimo.altura : 0;
  const area = useRef<HTMLDivElement>(null);
  const indice = useRef<HTMLUListElement | null>(null);
  const [vista, setVista] = useState({ de: 0, ate: window.innerHeight, topo: 0, visivel: window.innerHeight });
  const [atual, setAtual] = useState(() => blocos[0]?.letra ?? "");
  const agora = useRef(blocos);
  agora.current = blocos;
  // a letra pedida ao índice vale enquanto a página ficar onde o salto a deixou: numa lista curta ela não rola até a
  // letra, e medir pela posição voltaria à anterior (as setas não passariam dela)
  const salto = useRef<{ letra: string; y: number; letras: string } | null>(null);

  const medir = useCallback(() => {
    const el = area.current;
    if (!el || !el.getClientRects().length) return; // escondida (outra etapa ou aba)
    const { topo, base } = faixaDaTela(el);
    const caixa = el.getBoundingClientRect();
    if (indice.current) {
      // onde a lista começa com a página no alto, e dali não sai: o índice não pode andar debaixo do dedo
      indice.current.style.top = `${Math.max(topo, caixa.top + window.scrollY)}px`;
      indice.current.style.bottom = `${Math.max(0, window.innerHeight - base)}px`;
    }
    const s = salto.current;
    if (s && (Math.abs(window.scrollY - s.y) >= 1 || s.letras !== resumoDasLetras(agora.current))) salto.current = null;
    setAtual(salto.current?.letra ?? letraEm(agora.current, topo - caixa.top + 1));
    // em passos de algumas linhas: rolar não redesenha a cada quadro
    const passo = medidas.linha * 4;
    const de = Math.floor((topo - caixa.top) / passo) * passo;
    const ate = de + window.innerHeight + passo;
    const visivel = base - topo;
    setVista((v) => (v.de === de && v.ate === ate && v.topo === topo && v.visivel === visivel ? v : { de, ate, topo, visivel }));
  }, []);

  useLayoutEffect(() => {
    const el = area.current!;
    const observador = new ResizeObserver(medir); // o que está acima muda de altura, ou a etapa aparece
    observador.observe(el);
    observador.observe(document.body);
    window.addEventListener("scroll", medir, { passive: true });
    window.addEventListener("resize", medir);
    medir();
    return () => {
      observador.disconnect();
      window.removeEventListener("scroll", medir);
      window.removeEventListener("resize", medir);
    };
  }, [medir]);
  useLayoutEffect(medir, [medir, blocos]);

  // a altura de verdade, de uma linha e de uma letra já desenhadas (letra grande do aparelho muda as duas)
  useLayoutEffect(() => {
    const li = area.current?.querySelector(".cel-linha")?.getBoundingClientRect().height;
    const h2 = area.current?.querySelector(".cel-az-letra")?.getBoundingClientRect().height;
    if (!li || !h2 || (Math.abs(li - alturas.linha) < 0.5 && Math.abs(h2 - alturas.cabecalho) < 0.5)) return;
    medidas = { linha: li, cabecalho: h2 };
    setAlturas(medidas);
  }, [alturas.linha, alturas.cabecalho, vista, blocos]); // de novo quando há outras linhas à vista (a etapa apareceu)

  const trechos = trechoAZ(blocos, vista.de, vista.ate, alturas.cabecalho, alturas.linha);
  const primeiro = trechos[0];
  const final = trechos[trechos.length - 1];
  const faixa = useDebouncedValor(primeiro ? `${primeiro.bloco.inicio + primeiro.k0}:${final.bloco.inicio + final.k1}` : "0:0", 150);
  const precisa = useRef(fonte.precisa);
  precisa.current = fonte.precisa;
  useEffect(() => {
    const [de, ate] = faixa.split(":").map(Number);
    if (ate > de) precisa.current?.(de, ate);
  }, [faixa, fonte.letras]);

  const irPara = (letra: string) => {
    const el = area.current;
    const bloco = blocos.find((b) => b.letra === letra);
    if (!el || !bloco) return;
    window.scrollTo(0, window.scrollY + el.getBoundingClientRect().top + bloco.topo - faixaDaTela(el).topo);
    salto.current = { letra, y: window.scrollY, letras: resumoDasLetras(blocos) };
    medir();
  };
  const ligarIndice = useCallback(
    (el: HTMLUListElement | null) => {
      indice.current = el;
      if (el) medir();
    },
    [medir],
  );
  // sobra no fim para a última letra também chegar ao alto
  const sobra = ultimo && altura > vista.visivel ? Math.max(0, vista.visivel - ultimo.altura) : 0;

  return (
    <>
      <div ref={area} className="cel-az" style={{ height: altura + sobra }}>
        {trechos.map((t) => (
          <SecaoDaLetra key={t.bloco.letra} {...t} fonte={fonte} como={como} rotulo={rotulo} altLinha={alturas.linha} topoFixo={vista.topo} />
        ))}
      </div>
      <IndiceLetras
        letras={blocos.map((b) => b.letra)}
        atual={atual}
        aoEscolher={irPara}
        aoConfirmar={(letra) => {
          irPara(letra);
          requestAnimationFrame(() => area.current?.querySelector<HTMLElement>(`[data-letra="${letra}"] h2`)?.focus({ preventScroll: true }));
        }}
        refIndice={ligarIndice}
      />
    </>
  );
}

type SecaoDaLetraProps<T> = ReturnType<typeof trechoAZ>[number] & { fonte: FonteAZ<T>; como: ComoDesenhar<T>; rotulo: string; altLinha: number; topoFixo: number };

function SecaoDaLetra<T>({ bloco, k0, k1, fonte, como, rotulo, altLinha, topoFixo }: SecaoDaLetraProps<T>) {
  const id = useId();
  const itens = Array.from({ length: k1 - k0 }, (_, i) => fonte.item(bloco.inicio + k0 + i));
  const ref = useAncoras(itens.map((item) => (item === undefined ? undefined : como.chave(item))));
  return (
    <section className="cel-az-grupo" data-letra={bloco.letra} aria-labelledby={id} style={{ top: bloco.topo, height: bloco.altura }}>
      <h2 id={id} className="cel-az-letra" tabIndex={-1} style={{ top: topoFixo }}>
        {bloco.letra}
      </h2>
      <ul ref={ref} className="cel-cartao" aria-label={`${rotulo}: ${bloco.letra}`} aria-busy={itens.includes(undefined) || undefined} style={{ height: bloco.total * altLinha, paddingTop: k0 * altLinha }}>
        {itens.map((item, i) =>
          item === undefined ? (
            <li key={`espera-${k0 + i}`} className="cel-linha cel-az-espera">
              <div className="cel-linha-alvo">
                <span className="cel-az-osso" aria-hidden="true" />
                <span className="sr-only">Carregando</span>
              </div>
            </li>
          ) : (
            desenharLinha(item, como)
          ),
        )}
      </ul>
    </section>
  );
}
