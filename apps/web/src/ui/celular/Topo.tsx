// O alto da tela do celular (CEL-02): voltar, título que se entende sozinho, até duas ações e a busca no próprio lugar.
// Na seleção de várias linhas o `TopoSelecao` toma o lugar dele.
import { ArrowLeft, CaretDown, MagnifyingGlass, X, type Icon } from "@phosphor-icons/react";
import { useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { useModoUI } from "../../shell/modo-ui";
import { useLayer } from "../layers";
import "./celular.css";

export type AcaoTopo = {
  /** Nome da ação para o leitor de tela e para o teste («Editar cliente»). */
  rotulo: string;
  icone: Icon;
  aoTocar: () => void;
  /** Contagem sobre o ícone (itens do pedido); 0 não mostra. */
  selo?: number;
  abre?: "dialog";
  testid?: string;
};

export type BuscaTopo = { rotulo: string; valor: string; aoMudar: (valor: string) => void };

export type TopoProps = {
  titulo: string;
  /** `data-testid` do título, quando a tela do computador já tinha um. */
  testidTitulo?: string;
  subtitulo?: string;
  /** O subtítulo vira botão (trocar de loja). */
  aoTocarSubtitulo?: () => void;
  aoVoltar?: () => void;
  /** No máximo duas; com `busca`, a lupa ocupa uma delas. */
  acoes?: readonly [AcaoTopo?, AcaoTopo?];
  busca?: BuscaTopo;
};

function BotaoTopo({ rotulo, icone: Icone, aoTocar, selo, abre, testid }: AcaoTopo) {
  return (
    <button type="button" className="cel-topo-bt" aria-label={selo ? `${rotulo} (${selo})` : rotulo} aria-haspopup={abre} data-testid={testid} onClick={aoTocar}>
      <Icone aria-hidden="true" />
      {selo ? <span className="cel-selo" aria-hidden="true">{selo}</span> : null}
    </button>
  );
}

/** O título em até duas linhas; cortado (nome comprido), um toque mostra inteiro. */
function TituloDoTopo({ titulo, testid }: { titulo: string; testid?: string }) {
  const ref = useRef<HTMLHeadingElement>(null);
  const [cortado, setCortado] = useState(false);
  const [inteiro, setInteiro] = useState(false);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || inteiro) return;
    const medir = () => setCortado(el.scrollHeight > el.clientHeight + 1);
    medir();
    const observador = new ResizeObserver(medir);
    observador.observe(el);
    return () => observador.disconnect();
  }, [titulo, inteiro]);
  return (
    <div className="cel-topo-nome">
      <h1 ref={ref} data-testid={testid} className={inteiro ? "inteiro" : undefined}>
        {titulo}
      </h1>
      {(cortado || inteiro) && <button type="button" className="cel-topo-mais" aria-expanded={inteiro} aria-label={inteiro ? "Recolher o título" : "Ver o título completo"} onClick={() => setInteiro(!inteiro)} />}
    </div>
  );
}

export function Topo({ titulo, testidTitulo, subtitulo, aoTocarSubtitulo, aoVoltar, acoes, busca }: TopoProps) {
  const [buscando, setBuscando] = useState(() => Boolean(busca?.valor));
  const fechar = () => {
    busca?.aoMudar("");
    setBuscando(false);
  };
  if (busca && buscando)
    return (
      <header className="cel-topo cel-topo-busca">
        <button type="button" className="cel-topo-bt" aria-label="Fechar busca" onClick={fechar}>
          <ArrowLeft aria-hidden="true" />
        </button>
        <input
          type="search"
          autoFocus
          enterKeyHint="search"
          autoComplete="off"
          aria-label={busca.rotulo}
          placeholder={busca.rotulo}
          value={busca.valor}
          onChange={(e) => busca.aoMudar(e.target.value)}
          onKeyDown={(e) => e.key === "Escape" && fechar()}
        />
        {busca.valor && (
          <button type="button" className="cel-topo-bt" aria-label="Limpar busca" onClick={() => busca.aoMudar("")}>
            <X aria-hidden="true" />
          </button>
        )}
      </header>
    );
  return (
    <header className={`cel-topo ${aoVoltar ? "com-voltar" : ""}`}>
      {aoVoltar && (
        <button type="button" className="cel-topo-bt" aria-label="Voltar" onClick={aoVoltar}>
          <ArrowLeft aria-hidden="true" />
        </button>
      )}
      <div className="cel-topo-titulo">
        <TituloDoTopo titulo={titulo} testid={testidTitulo} />
        {subtitulo &&
          (aoTocarSubtitulo ? (
            <button type="button" className="cel-topo-sub" onClick={aoTocarSubtitulo}>
              {subtitulo}
              <CaretDown aria-hidden="true" />
            </button>
          ) : (
            <p className="cel-topo-sub">{subtitulo}</p>
          ))}
      </div>
      {busca && <BotaoTopo rotulo={busca.rotulo} icone={MagnifyingGlass} aoTocar={() => setBuscando(true)} />}
      {acoes?.map((a) => a && <BotaoTopo key={a.rotulo} {...a} />)}
    </header>
  );
}

export type TopoSelecaoProps = {
  /** «3 contas selecionadas»: o texto concorda com o que está na lista. */
  titulo: string;
  aoFechar: () => void;
  aoSelecionarTodos?: () => void;
  rotuloTodos?: string;
  children?: ReactNode;
};

/** Seleção de várias linhas: o «voltar» do aparelho e o Esc saem dela sem sair da tela. */
export function TopoSelecao({ titulo, aoFechar, aoSelecionarTodos, rotuloTodos = "Selecionar todos", children }: TopoSelecaoProps) {
  const ref = useRef<HTMLElement>(null);
  const toque = useModoUI() !== "desktop";
  useLayer(true, ref, aoFechar, false, toque);
  return (
    <header className="cel-topo" ref={ref}>
      <button type="button" className="cel-topo-bt" aria-label="Fechar seleção" onClick={aoFechar}>
        <X aria-hidden="true" />
      </button>
      <div className="cel-topo-titulo">
        <h1 aria-live="polite">{titulo}</h1>
      </div>
      {aoSelecionarTodos && (
        <button type="button" className="cel-link" onClick={aoSelecionarTodos}>
          {rotuloTodos}
        </button>
      )}
      {children}
    </header>
  );
}
