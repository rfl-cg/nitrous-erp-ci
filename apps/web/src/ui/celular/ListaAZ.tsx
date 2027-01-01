// A lista em ordem de agenda do celular (CEL-02, «Minha carteira» no protótipo aprovado): seções por letra com a letra
// presa no alto, índice lateral que acompanha o dedo e «#» para o que não começa por letra. Os dados vêm de uma `FonteAZ`
// (`az.ts`): a lista inteira do aparelho ou um servidor que pagina.
// Só as linhas perto da tela existem no documento (são 5.000 nomes numa carteira grande). As posições partem dos totais por
// letra e da altura estimada, e cada linha desenhada é medida pelo conteúdo (2 linhas ou letra a 200 %) sem cortar.
import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from "react";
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

// As medidas sobrevivem à ida a um documento: o «voltar» encontra a lista do mesmo tamanho e cai na mesma linha. A base é por
// rótulo e vale enquanto a largura e o tamanho da letra (`layout`) não mudarem; as linhas são de uma lista (as últimas 8).
type Base = { cabecalho: number; linha: number; layout: string };
type Medicao = { linhas: Map<number, number>; layout: string };
const PADRAO: Base = { cabecalho: 36, linha: 69, layout: "" };
const bases = new Map<string, Base>();
const medicoes = new Map<string, Medicao>();
function medicaoDe(lista: string): Medicao {
  let m = medicoes.get(lista);
  if (!m) {
    if (medicoes.size >= 8) medicoes.delete(medicoes.keys().next().value!);
    medicoes.set(lista, (m = { linhas: new Map(), layout: "" }));
  }
  return m;
}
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
  const [alturas, setAlturas] = useState(() => bases.get(rotulo) ?? PADRAO);
  const alturasRef = useRef(alturas);
  alturasRef.current = alturas;
  const letrasResumo = useMemo(() => resumoDasLetras(fonte.letras), [fonte.letras]);
  const medicao = useMemo(() => medicaoDe(`${rotulo}|${letrasResumo}`), [rotulo, letrasResumo]);
  const medicaoRef = useRef(medicao);
  medicaoRef.current = medicao;
  const [versaoMedidas, setVersaoMedidas] = useState(0);
  const blocos = useMemo(() => {
    void versaoMedidas;
    return blocosAZ(fonte.letras, alturas.cabecalho, alturas.linha, medicao.linhas);
  }, [fonte.letras, alturas, versaoMedidas, medicao]);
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

  const remedir = useCallback(() => {
    const el = area.current;
    if (!el || !el.getClientRects().length) return;
    const amostra = el.querySelector<HTMLElement>(".cel-linha-titulo") ?? el;
    const fonteBase = getComputedStyle(el).fontSize;
    const chave = `${Math.round(el.clientWidth)}:${fonteBase}:${getComputedStyle(amostra).fontSize}`;
    const m = medicaoRef.current;
    const trocouLayout = Boolean(m.layout && m.layout !== chave);
    if (trocouLayout) m.linhas.clear();
    m.layout = chave;

    const h2 = el.querySelector<HTMLElement>(".cel-az-letra")?.getBoundingClientRect().height;
    const linhas = el.querySelectorAll<HTMLElement>(".cel-linha[data-az-i]:not(.cel-az-espera)");
    let mudouMapa = trocouLayout;
    let menorLinha = Infinity;
    linhas.forEach((li) => {
      const idx = Number(li.dataset.azI);
      const h = li.getBoundingClientRect().height;
      if (!Number.isFinite(idx) || !h) return;
      if (h < menorLinha) menorLinha = h;
      const anterior = m.linhas.get(idx);
      if (anterior === undefined || Math.abs(anterior - h) >= 0.5) {
        m.linhas.set(idx, h);
        mudouMapa = true;
      }
    });

    const cur = alturasRef.current;
    const novoCab = h2 && Math.abs(h2 - cur.cabecalho) >= 0.5 ? h2 : cur.cabecalho;
    // a altura base calibra uma vez por largura/fonte (e recalibra quando o texto amplia para 200 %)
    const calibra = cur.layout !== chave && Number.isFinite(menorLinha);
    if (calibra || novoCab !== cur.cabecalho) {
      const prox = { cabecalho: novoCab, linha: calibra ? menorLinha : cur.linha, layout: calibra ? chave : cur.layout };
      bases.set(rotulo, prox);
      alturasRef.current = prox;
      setAlturas(prox);
    } else if (mudouMapa) {
      setVersaoMedidas((v) => v + 1);
    }
  }, [rotulo]);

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
    const passo = Math.max(1, alturasRef.current.linha) * 4;
    const de = Math.floor((topo - caixa.top) / passo) * passo;
    const ate = de + window.innerHeight + passo;
    const visivel = base - topo;
    setVista((v) => (v.de === de && v.ate === ate && v.topo === topo && v.visivel === visivel ? v : { de, ate, topo, visivel }));
  }, []);

  useLayoutEffect(() => {
    const el = area.current!;
    const aoRedimensionar = () => {
      remedir();
      medir();
    };
    const observador = new ResizeObserver(aoRedimensionar); // o que está acima muda de altura, ou a etapa aparece
    observador.observe(el);
    observador.observe(document.body);
    window.addEventListener("scroll", medir, { passive: true });
    window.addEventListener("resize", aoRedimensionar);
    aoRedimensionar();
    return () => {
      observador.disconnect();
      window.removeEventListener("scroll", medir);
      window.removeEventListener("resize", aoRedimensionar);
    };
  }, [medir, remedir]);
  useLayoutEffect(() => {
    // as linhas do salto só são medidas depois dele: a letra pedida continua no alto quando o que está acima cresce
    const s = salto.current;
    const el = area.current;
    const bloco = s && blocos.find((b) => b.letra === s.letra);
    if (el && bloco && Math.abs(window.scrollY - s.y) < 1) {
      window.scrollTo(0, window.scrollY + el.getBoundingClientRect().top + bloco.topo - faixaDaTela(el).topo);
      s.y = window.scrollY;
    }
    medir();
  }, [medir, blocos]);

  const trechos = trechoAZ(blocos, vista.de, vista.ate, alturas.cabecalho, alturas.linha, 8, medicao.linhas);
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
      <div ref={area} className="cel-az" style={{ height: altura + sobra, "--az-linha": `${alturas.linha}px` } as CSSProperties}>
        {trechos.map((t) => (
          <SecaoDaLetra key={t.bloco.letra} {...t} fonte={fonte} como={como} rotulo={rotulo} topoFixo={vista.topo} aoMedir={remedir} />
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

type SecaoDaLetraProps<T> = ReturnType<typeof trechoAZ>[number] & { fonte: FonteAZ<T>; como: ComoDesenhar<T>; rotulo: string; topoFixo: number; aoMedir: () => void };

function SecaoDaLetra<T>({ bloco, k0, k1, acima, abaixo, fonte, como, rotulo, topoFixo, aoMedir }: SecaoDaLetraProps<T>) {
  const id = useId();
  const secRef = useRef<HTMLElement>(null);
  const itens = Array.from({ length: k1 - k0 }, (_, i) => fonte.item(bloco.inicio + k0 + i));
  const ref = useAncoras(itens.map((item) => (item === undefined ? undefined : como.chave(item))));

  useLayoutEffect(() => {
    const filhos = ref.current?.children;
    if (filhos) {
      for (let i = 0; i < filhos.length; i++) filhos[i].setAttribute("data-az-i", String(bloco.inicio + k0 + i));
    }
    aoMedir();
  });

  useLayoutEffect(() => {
    const sec = secRef.current;
    if (!sec) return;
    const obs = new ResizeObserver(aoMedir);
    obs.observe(sec);
    return () => obs.disconnect();
  }, [aoMedir]);

  return (
    <section ref={secRef} className="cel-az-grupo" data-letra={bloco.letra} aria-labelledby={id} style={{ top: bloco.topo }}>
      <h2 id={id} className="cel-az-letra" tabIndex={-1} style={{ top: topoFixo }}>
        {bloco.letra}
      </h2>
      <ul ref={ref} className="cel-cartao" aria-label={`${rotulo}: ${bloco.letra}`} aria-busy={itens.includes(undefined) || undefined} style={{ paddingTop: acima, paddingBottom: abaixo }}>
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
