import { ponteiroFino, ponteiroGrosso } from "../lib/midia";
import { ArrowLeft, ArrowRight, Check, ListChecks, X } from "@phosphor-icons/react";
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { createPortal } from "react-dom";
import "./assistente.css";
import { Spinner, useConfirm } from "./ui";
import { alvoDeTexto, conteudoEscondido, SELETOR_MODAL } from "../lib/atalhos";
import { assinarTamanho, emCss } from "../lib/tamanho-tela";

/** Uma etapa do passo a passo. Só apresentação: não conhece cliente, funcionário nem fiscal. */
export type Etapa = {
  id: string; // casa com data-etapa nos blocos do formulário (vários ids separados por espaço em um bloco que serve a mais de uma etapa)
  titulo: string; // "Dados": nome na barra de etapas
  cabecalho?: string; // h2 da lateral/topo; padrão = titulo
  icone?: ReactNode;
  texto: ReactNode; // o mini texto
  dicas?: { icone: ReactNode; texto: ReactNode }[]; // só no computador
  opcional?: boolean; // mostra "Pular" quando vazia
  rotuloPular?: string; // texto do botão quando a etapa opcional está vazia (padrão: "Pular")
  vazia?: () => boolean; // decide o "Pular"
  visivel?: () => boolean; // ex.: some "Crédito" na transportadora
  valida?: () => boolean | string; // false bloqueia (botão desabilitado); texto bloqueia e explica ao clicar. Nunca duplica regra do servidor
};

/** Índice e navegação entre as etapas visíveis. */
export function useEtapas(etapas: Etapa[]) {
  const [i, setI] = useState(0);
  const visiveis = etapas.filter((e) => e.visivel?.() ?? true);
  const atualI = Math.min(i, visiveis.length - 1);
  const ir = (n: number) => setI(Math.max(0, Math.min(n, visiveis.length - 1)));
  /** Vai à etapa `n` se ela existe; `true` quando trocou (quem rola até um campo espera a nova pintura). */
  const trocar = (n: number) => {
    if (n < 0 || n === atualI) return false;
    setI(n);
    return true;
  };
  const irPara = (id: string) => trocar(visiveis.findIndex((e) => e.id === id));
  return {
    visiveis,
    i: atualI,
    atual: visiveis[atualI],
    ir,
    irPara,
    proxima: () => ir(atualI + 1),
    anterior: () => ir(atualI - 1),
    /** Leva à etapa do bloco (o `data-etapa` mais próximo) onde está o elemento, p.ex. o primeiro campo com erro (`lib/ir-para-erro.ts`). */
    irParaErro: (el: Element | null) => {
      const ids = (el?.closest("[data-etapa]")?.getAttribute("data-etapa") ?? "").split(" ");
      return trocar(visiveis.findIndex((e) => ids.includes(e.id)));
    },
  };
}

export type EtapasEstado = ReturnType<typeof useEtapas>;

type Props = {
  titulo: string;
  et: EtapasEstado;
  /** "Ver formulário completo". Sem ele, os atalhos não aparecem (passo a passo que não tem versão numa tela só). */
  onCompleto?: () => void;
  /** Texto da confirmação ao fechar com dado digitado (padrão: o de cadastro). */
  descartar?: { titulo: string; texto: string; rotulo: string };
  /** `data-testid` do botão Próximo (padrão: assistente-proximo). */
  testidProximo?: string;
  /** Há dado digitado? Pede confirmação antes de fechar. */
  sujo: () => boolean;
  onFechar: () => void;
  /** Chamado ao avançar (já validada a etapa), p.ex. para consultar o CNPJ ao sair do documento. */
  aoAvancar?: (de: Etapa) => void;
  /** Roda antes de avançar (p.ex. salvar a etapa); só avança se resolver para true. */
  antesDeAvancar?: (de: Etapa) => boolean | Promise<boolean>;
  /** Última etapa: o salvar do formulário. */
  salvar: () => void;
  salvarNovo?: () => void;
  salvando?: boolean;
  rotuloSalvar: string;
  /** Etapa de revisão (somente leitura). Quando a etapa atual tem este id, ela aparece no lugar dos blocos. */
  revisao?: { id: string; conteudo: ReactNode };
  /** Aviso ou conteúdo extra no topo do corpo da etapa (faixas de status). */
  children: ReactNode;
};

/** Mantém o assistente do tamanho da área visível (teclado virtual) no celular. */
function useAreaVisivel(ref: React.RefObject<HTMLDivElement | null>) {
  useEffect(() => {
    const vv = window.visualViewport;
    const el = ref.current;
    if (!vv || !el) return;
    // A-01: a área visível vem em px da tela e o estilo é em px do zoom: sem dividir, o rodapé com os botões sai da janela
    const ajusta = () => {
      el.style.setProperty("--asst-h", `${emCss(vv.height)}px`);
      el.style.setProperty("--asst-top", `${emCss(vv.offsetTop)}px`);
    };
    ajusta();
    const pararTamanho = assinarTamanho(ajusta);
    vv.addEventListener("resize", ajusta);
    vv.addEventListener("scroll", ajusta);
    return () => {
      pararTamanho();
      vv.removeEventListener("resize", ajusta);
      vv.removeEventListener("scroll", ajusta);
    };
  }, [ref]);
}

export function Assistente({ titulo, et, onCompleto, descartar, testidProximo, sujo, onFechar, aoAvancar, antesDeAvancar, salvar, salvarNovo, salvando, rotuloSalvar, revisao, children }: Props) {
  const raiz = useRef<HTMLDivElement>(null);
  const corpo = useRef<HTMLDivElement>(null);
  const cab = useRef<HTMLHeadingElement>(null);
  const { confirm, node: confirmNode } = useConfirm();
  const [bloqueio, setBloqueio] = useState("");
  const { visiveis, i, atual } = et;
  const ultima = !!revisao && atual?.id === revisao.id;
  const total = visiveis.length;

  useAreaVisivel(raiz);

  // o assistente é uma tela cheia por cima do app: o resto (dock, topo, página) sai do alcance do Tab e dos leitores de tela
  useEffect(() => {
    const app = document.getElementById("root");
    app?.setAttribute("inert", "");
    return () => app?.removeAttribute("inert");
  }, []);

  // mostra só os blocos da etapa atual; os outros ficam montados (nada digitado se perde)
  useLayoutEffect(() => {
    corpo.current?.querySelectorAll<HTMLElement>("[data-etapa]").forEach((b) => {
      b.hidden = !(b.dataset.etapa ?? "").split(" ").includes(atual?.id ?? "");
    });
  });

  // ao mudar de etapa: rola ao topo e leva o foco (campo marcado como inicial, no mouse; senão o título)
  const primeira = useRef(true);
  useEffect(() => {
    setBloqueio("");
    corpo.current?.scrollTo({ top: 0 });
    if (primeira.current) {
      primeira.current = false;
      if (!ponteiroFino()) return;
    }
    const campo = ponteiroFino() ? corpo.current?.querySelector<HTMLElement>("[data-autofocus]:not([hidden] *)") : null;
    (campo ?? cab.current)?.focus({ preventScroll: true });
  }, [atual?.id]);

  const fechar = async () => {
    if (sujo() && !(await confirm(descartar?.titulo ?? "Descartar o cadastro?", descartar?.texto ?? "Os dados digitados serão perdidos.", descartar?.rotulo ?? "Descartar", true))) return;
    onFechar();
  };

  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key === "Escape" && !conteudoEscondido() && !document.querySelector(SELETOR_MODAL)) fechar();
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  });

  const v = atual?.valida?.() ?? true;
  const bloqueada = v === false;
  const pular = !!atual?.opcional && !!atual.vazia?.();
  const avancando = useRef(false);
  const [esperando, setEsperando] = useState(false);

  const avancar = async () => {
    if (!atual || ultima || avancando.current) return;
    if (typeof v === "string") return setBloqueio(v);
    if (v === false) return;
    if (antesDeAvancar) {
      // a gravação da etapa (antesDeAvancar) roda uma vez só: duplo clique ou Enter repetido não manda de novo
      avancando.current = true;
      setEsperando(true);
      try {
        if (!(await antesDeAvancar(atual))) return;
      } finally {
        avancando.current = false;
        setEsperando(false);
      }
    }
    aoAvancar?.(atual);
    et.proxima();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    const t = e.target as HTMLElement;
    if (e.key === "Enter" && t.tagName === "INPUT" && !["checkbox", "radio", "file", "button"].includes((t as HTMLInputElement).type)) {
      e.preventDefault();
      avancar();
    }
  };

  // no toque, o campo focado nunca fica atrás da barra de botões nem do teclado
  const onFocusCapture = (e: React.FocusEvent) => {
    if (ponteiroGrosso() && alvoDeTexto(e)) {
      const alvo = e.target as HTMLElement;
      setTimeout(() => alvo.scrollIntoView({ block: "center", behavior: "smooth" }), 250);
    }
  };

  if (!atual) return null;
  return createPortal(
    <div className="asst" ref={raiz} role="region" aria-label={titulo} onKeyDown={onKeyDown}>
      <header className="asst-h">
        <div className="asst-brand">
          <img className="mark" src="/favicon.svg" alt="" width="24" height="24" />
          <span>nitrous</span>
        </div>
        <span className="asst-ttl">{titulo}</span>
        <span className="asst-sp" />
        {onCompleto && (
          <button className="btn ghost asst-full-h" type="button" onClick={onCompleto}>
            <ListChecks className="ic" /> Ver formulário completo
          </button>
        )}
        <button className="icon-btn" type="button" onClick={fechar} aria-label="Fechar">
          <X className="ic" />
        </button>
      </header>

      <nav className="asst-steps" aria-label="Etapas">
        <ol>
          {visiveis.map((e, n) => (
            <li key={e.id} className={n === i ? "on" : n < i ? "done" : ""} aria-current={n === i ? "step" : undefined}>
              {n < i ? (
                <button type="button" onClick={() => et.ir(n)} aria-label={`Voltar à etapa ${n + 1}: ${e.titulo}`}>
                  <span className="asst-dot">
                    <Check weight="bold" />
                  </span>
                  <span className="nm">{e.titulo}</span>
                </button>
              ) : (
                <>
                  <span className="asst-dot">{n + 1}</span>
                  <span className="nm">{e.titulo}</span>
                </>
              )}
            </li>
          ))}
        </ol>
      </nav>
      <div className="asst-prog" aria-hidden="true">
        <div className="t">
          <span>
            <b>{i + 1}</b> de {total}
          </span>
          <span>{atual.titulo}</span>
        </div>
        <div className="bar">
          {visiveis.map((e, n) => (
            <i key={e.id} className={n < i ? "d" : n === i ? "o" : ""} />
          ))}
        </div>
      </div>
      <p className="asst-sr" aria-live="polite" data-testid="assistente-passo">
        {`Etapa ${i + 1} de ${total}: ${atual.titulo}`}
      </p>

      <div className="asst-main" ref={corpo} onFocusCapture={onFocusCapture}>
        <div className="asst-card">
          <aside className="asst-ai">
            {atual.icone && <div className="ico">{atual.icone}</div>}
            <div className="tx">
              <h2 tabIndex={-1} ref={cab}>
                {atual.cabecalho ?? atual.titulo}
              </h2>
              <p className="mini">{atual.texto}</p>
              {atual.opcional && <span className="opt">Opcional</span>}
              {onCompleto && (
                <button className="asst-lnk asst-full-i" type="button" onClick={onCompleto}>
                  Ver formulário completo
                </button>
              )}
            </div>
            {atual.dicas && (
              <ul>
                {atual.dicas.map((d, n) => (
                  <li key={n}>
                    {d.icone}
                    <span>{d.texto}</span>
                  </li>
                ))}
              </ul>
            )}
          </aside>
          <div className="asst-af">
            {ultima && revisao ? revisao.conteudo : null}
            <div className="form-body">{children}</div>
          </div>
        </div>
      </div>

      <footer className={`asst-ab${ultima && salvarNovo ? " asst-ab-final" : ""}`}>
        <div className="in">
          {bloqueio && (
            <p className="asst-bloqueio" role="alert">
              {bloqueio}
            </p>
          )}
          <button className="btn ghost" type="button" onClick={et.anterior} disabled={i === 0 || !!salvando}>
            <ArrowLeft className="ic" /> Voltar
          </button>
          <span className="asst-sp" />
          {ultima ? (
            <>
              {salvarNovo && (
                <button className="btn" type="button" onClick={salvarNovo} disabled={salvando}>
                  Salvar e novo
                </button>
              )}
              <button className="btn primary" type="button" onClick={salvar} disabled={salvando} data-testid="salvar">
                {salvando && <Spinner />}
                {salvando ? "Salvando…" : rotuloSalvar}
              </button>
            </>
          ) : (
            <button className={`btn ${pular ? "" : "primary"}`} type="button" onClick={avancar} disabled={bloqueada || esperando || !!salvando} data-testid={testidProximo ?? "assistente-proximo"}>
              {esperando && <Spinner />}
              {esperando ? "Salvando…" : pular ? (atual.rotuloPular ?? "Pular") : "Próximo"} {!esperando && <ArrowRight className="ic" />}
            </button>
          )}
        </div>
      </footer>
      {confirmNode}
    </div>,
    document.body,
  );
}
