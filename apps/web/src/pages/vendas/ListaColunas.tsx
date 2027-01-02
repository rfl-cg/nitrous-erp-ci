import { ArrowSquareOut, Car, CheckSquare, Eye, Globe, Package, ShoppingBag, Storefront, WhatsappLogo } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { agoraBrasilia, capitalizar, diasCorridos, haTempo } from "../../lib/datas";
import { brl } from "../../lib/format";
import { numeroPlano, qtd } from "../../lib/numeros";
import { useFormatosGerais } from "../../lib/gerais";
import { useSegurar } from "../../lib/segurar";
import { api } from "../../lib/session";
import { emCss } from "../../lib/tamanho-tela";
import { useModoUI } from "../../shell/modo-ui";
import { ColunasMenu, alternarNaLista, type ColunaMenu } from "../../ui/ColunasMenu";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { LinkLinha } from "../../ui/LinkLinha";
import { Selo, seloNota } from "../../ui/SeloNota";
import { Sheet } from "../../ui/Sheet";
import { Spinner } from "../../ui/ui";
import { ETAPA, SituacaoSelo, dataBRd, type Etapa } from "./comum";
import type { Schemas } from "@nitrous/api-client";
import { comUnidade, LinhaProduto } from "../../ui/LinhaProduto";

type Resumo = Schemas["PedidoResumo"];
type Nota = NonNullable<Resumo["notas"]>[number];
type Pagamento = NonNullable<Resumo["pagamento"]>;
type Entrega = NonNullable<Resumo["entrega"]>;

/** Colunas que já existiam no seletor ("Colunas de hoje"). */
export const COLUNAS_HOJE = { numero: "Nº", nfe: "NF-e", cliente: "Cliente", data: "Data", entrega: "Entrega", situacao: "Situação", valor: "Valor", vendedor: "Vendedor", loja: "Loja" } as const;
/** Colunas novas (desligadas por padrão): rótulo, descrição no seletor e em que etapa existem. */
export const COLUNAS_NOVAS = {
  pagamento: { l: "Pagamento", sub: "Pago, parcial ou em aberto, com a forma", so: "venda" },
  separacao: { l: "Separação / entrega", sub: "A separar, separado, em rota, entregue", so: "venda" },
  validade: { l: "Validade", sub: "Vence em…, vencido e motivo da perda", so: "orcamento" },
  origem: { l: "Origem", sub: "Canal de venda do pedido", so: null },
  itens: { l: "Itens", sub: "Quantidade de linhas do pedido", so: null },
  margem: { l: "Margem %", sub: "Só com permissão de custo", so: null },
  atividade: { l: "Última atividade", sub: "Histórico de ações e responsáveis", so: null },
} as const satisfies Record<string, { l: string; sub: string; so: Etapa | null }>;
export type ColNova = keyof typeof COLUNAS_NOVAS;
export const NOVAS = Object.keys(COLUNAS_NOVAS) as ColNova[];
export const novaDaEtapa = (c: ColNova, etapa: Etapa) => !COLUNAS_NOVAS[c].so || COLUNAS_NOVAS[c].so === etapa;

/** «—» das colunas. A lista o desenha direto (não dentro da célula) para o toque saber que a célula está vazia. */
export const vazio = <span className="muted">—</span>;

// ---------- células ----------
/** Na lista, a nota em transmissão tem estado próprio; o resto é o selo das telas de notas. */
const seloDaLista = (n: Nota) => (n.status === "processando" ? { nome: "Em processamento", cor: "azul" } : seloNota(n));

export function NotaCel({ notas, podeVer }: { notas?: Nota[] | null; podeVer: boolean }) {
  if (!notas?.length) return vazio;
  return (
    <div className="nf-linha" data-testid="cel-nfe">
      {notas.map((n) => {
        const num = `${n.modelo === 65 ? "NFC-e " : ""}${n.numero}`;
        return (
          <div key={n.id} className="nf-linha-item">
            {podeVer ? (
              <span className="nf">
                <Link to={n.modelo === 65 ? "/fiscal/nfce/$id" : "/fiscal/nfe/$id"} params={{ id: n.id }} className="nf-link" title={`Abrir a ${n.modelo === 65 ? "NFC-e" : "NF-e"} ${n.numero}`}>
                  {num} <ArrowSquareOut className="ic" />
                </Link>
              </span>
            ) : (
              <span className="mono">{num}</span>
            )}
            <Selo s={seloDaLista(n)} />
          </div>
        );
      })}
    </div>
  );
}

export function PagamentoCel({ p }: { p: Pagamento }) {
  const formas = (p.formas ?? []).join(", ");
  if (p.situacao === "pago")
    return (
      <div className="cel2">
        <span className="status s-ok">Pago</span>
        {formas && <small>{formas}</small>}
      </div>
    );
  if (p.situacao === "parcial")
    return (
      <div className="cel2">
        <span className="status s-wait">Parcial</span>
        <small className="warn">
          Pendente {brl(p.restante)}
          {formas && ` · ${formas}`}
        </small>
      </div>
    );
  return (
    <div className="cel2">
      <span className="status s-draft">{p.situacao === "previsto" ? "Previsto" : "Em aberto"}</span>
      {formas && <small>{formas}</small>}
    </div>
  );
}

const PILL_ENTREGA: Record<string, string> = { a_separar: "s-wait", separado: "s-info", em_rota: "sit-roxo", entregue: "s-ok", nao_entregue: "s-cancel" };
export function EntregaCel({ e }: { e: Entrega }) {
  return (
    <div className="cel2">
      <span className={`status ${PILL_ENTREGA[e.status] ?? "s-draft"}`}>{capitalizar(e.rotulo)}</span>
      <small>Carga nº {e.numero}</small>
    </div>
  );
}

/** Dias de hoje (Brasília) até a data AAAA-MM-DD; negativo = já passou. */
const diasAte = (iso: string) => -diasCorridos(`${iso}T12:00:00`, agoraBrasilia());
/** Só o orçamento com validade, motivo de perda ou já convertido tem o que mostrar na coluna. */
export const temValidade = (r: Resumo) => r.etapa === "venda" || !!r.motivo_perda || !!r.validade_ate;
export function ValidadeCel({ r }: { r: Resumo }) {
  if (r.etapa === "venda") return (
    <div className="cel2">
      <span className="status s-ok">Convertido</span>
      <small>venda {r.numero_venda}</small>
    </div>
  );
  if (r.motivo_perda)
    return (
      <div className="cel2">
        <span className="status s-draft">Perdido</span>
        <small>{r.motivo_perda}</small>
      </div>
    );
  const d = diasAte(r.validade_ate);
  if (r.vencido || d < 0)
    return (
      <div className="cel2">
        <span className="status s-cancel">Vencido</span>
        <small className="neg">{`há ${-d} ${-d === 1 ? "dia" : "dias"} · ${dataBRd(r.validade_ate)}`}</small>
      </div>
    );
  if (d === 0)
    return (
      <div className="cel2">
        <span className="status s-wait">Vence hoje</span>
        <small>{dataBRd(r.validade_ate)}</small>
      </div>
    );
  return (
    <div className="cel2">
      {d <= 3 ? <span className="status s-wait">Vence em {d} {d === 1 ? "dia" : "dias"}</span> : <span>Vence em {d} dias</span>}
      <small>{dataBRd(r.validade_ate)}</small>
    </div>
  );
}

export function OrigemCel({ nome, canal }: { nome: string; canal?: string }) {
  const n = nome.toLowerCase();
  const [cls, Icone] = n.includes("mercado") ? (["ml", ShoppingBag] as const) : n.includes("shopee") ? (["sh", Package] as const) : n.includes("whats") ? (["wa", WhatsappLogo] as const) : n.includes("site") || n.includes("virtual") || n.includes("e-commerce") ? (["si", Globe] as const) : n.includes("extern") || n.includes("campo") ? (["ve", Car] as const) : canal === "canal" ? (["si", Globe] as const) : (["st", Storefront] as const);
  return (
    <span className={`orig ${cls}`}>
      <i>
        <Icone className="ic" />
      </i>
      {nome}
    </span>
  );
}

export function MargemCel({ pct }: { pct: string }) {
  const v = Number(pct);
  return <span className={`marg ${v < 12 ? "baixa" : v >= 30 ? "boa" : ""}`}>{numeroPlano(v, 1)}%</span>;
}

export function AtividadeCel({ a }: { a: NonNullable<Resumo["atividade"]> }) {
  const txt = capitalizar(a.verbo) + (a.ator ? ` por ${a.ator}` : "");
  return (
    <div className="ativ">
      <span className={a.tipo === "assinado" || a.tipo === "aberto" ? "viu" : undefined}>{txt}</span>
      <small>{haTempo(a.em, { depoisDe: "ontem" })}</small>
    </div>
  );
}

// ---------- seletor de colunas ----------
export function SeletorColunas({ etapa, cols, setCols, padrao, podeCusto }: { etapa: Etapa; cols: string[]; setCols: (c: string[]) => void; padrao: string[]; podeCusto: boolean }) {
  const hojeCols: ColunaMenu[] = (Object.keys(COLUNAS_HOJE) as (keyof typeof COLUNAS_HOJE)[]).filter((c) => c !== "nfe" || etapa === "venda").map((c) => ({ id: c, rotulo: COLUNAS_HOJE[c] }));
  const novas: ColunaMenu[] = NOVAS.filter((c) => novaDaEtapa(c, etapa)).map((c) => ({ id: c, rotulo: COLUNAS_NOVAS[c].l, sub: COLUNAS_NOVAS[c].sub, bloqueio: c === "margem" && !podeCusto ? "Requer a permissão de custo" : undefined }));
  return (
    <ColunasMenu
      classe="cols"
      moldura={{ style: { padding: 6 }, testId: "seletor-colunas" }}
      grupos={[
        { titulo: "Colunas atuais", colunas: hojeCols },
        { titulo: "Colunas novas", colunas: novas, acao: { rotulo: "Restaurar padrão", aoClicar: () => setCols([...padrao]), testId: "restaurar-colunas" } },
      ]}
      rodape={`A seleção é salva neste aparelho, por etapa.${podeCusto ? "" : " Margem % pede permissão de custo."}`}
      visiveis={cols}
      aoAlternar={(c, marcada) => setCols(alternarNaLista(cols, c, marcada))}
    />
  );
}

// ---------- prévia rápida ----------
export type AlvoPrevia = { id: string; numero: number; el: HTMLElement | null; teclado: boolean };

/**
 * Número do documento com a prévia. Continua sendo o link da linha (`LinkLinha`, A11Y-04): clicar ou Enter abre o documento;
 * a prévia vem do mouse parado (400 ms), da tecla Espaço com o foco no número e, no tablet, de segurar o dedo (o celular segura o cartão).
 */
export function NumeroComPrevia({ id, numero, href, aoAbrir }: { id: string; numero: number; href: string; aoAbrir: (a: AlvoPrevia) => void }) {
  const modo = useModoUI();
  const ref = useRef<HTMLSpanElement>(null);
  const t = useRef<number | undefined>(undefined);
  const abre = (teclado = false) => aoAbrir({ id, numero, el: ref.current, teclado });
  const limpa = () => window.clearTimeout(t.current);
  useEffect(() => limpa, []);
  const gesto = useSegurar()(() => abre());
  return (
    <span
      ref={ref}
      className="nlink"
      data-testid={`previa-gatilho-${numero}`}
      onPointerEnter={(e) => {
        if (e.pointerType !== "mouse" || modo !== "desktop") return;
        limpa();
        t.current = window.setTimeout(() => abre(), 400);
      }}
      onPointerLeave={() => (limpa(), gesto.onPointerLeave())}
      onPointerDown={(e) => modo === "tablet" && gesto.onPointerDown(e)}
      onPointerMove={gesto.onPointerMove}
      onPointerUp={gesto.onPointerUp}
      onPointerCancel={gesto.onPointerCancel}
      onClickCapture={limpa}
      onContextMenu={(e) => modo !== "desktop" && e.preventDefault()}
      onKeyDown={(e) => {
        if (e.key !== " ") return;
        e.preventDefault();
        e.stopPropagation();
        abre(true);
      }}
    >
      <LinkLinha href={href}>{numero}</LinkLinha>
    </span>
  );
}

/** Botão de olho do cartão (celular): abre a prévia sem depender de segurar. */
export function BotaoPrevia({ numero, aoAbrir }: { numero: number; aoAbrir: () => void }) {
  return (
    <button type="button" className="btn-prev" aria-label={`Prévia rápida do nº ${numero}`} onClick={(e) => (e.stopPropagation(), aoAbrir())}>
      <Eye className="ic" />
    </button>
  );
}

function ConteudoPrevia({ etapa, id, onClose, aoSelecionar, daLista }: { etapa: Etapa; id: string; onClose: () => void; aoSelecionar?: () => void; daLista?: boolean }) {
  const E = ETAPA[etapa];
  const fmt = useFormatosGerais();
  // a 1ª chave é a da lista: o que a invalida (excluir, mudar a situação, gerar venda…) refaz a prévia também
  const q = useQuery({ queryKey: [E.api, "previa", id], queryFn: () => api.call(api.client.GET(`${etapa === "venda" ? "/vendas" : "/orcamentos"}/{id}/previa` as "/vendas/{id}/previa", { params: { path: { id } } })), staleTime: 30_000 });
  const p = q.data;
  if (q.isLoading) return <Spinner />;
  if (!p) return <ErroCarregar q={q} oque="a prévia" />;
  return (
    <>
      <div className="qp-head">
        <div className="t">
          <b>
            {etapa === "venda" ? "Venda" : "Orçamento"} {p.numero}
          </b>
          <small>{p.cliente_nome || "Consumidor"}</small>
        </div>
        <div className="qp-tot">{brl(p.total)}</div>
      </div>
      <div className="qp-sec">
        <SituacaoSelo s={p.situacao} />
      </div>
      <div className="qp-sec">
        <h4>Itens · {p.itens_total}</h4>
        <ul className="qp-itens lp-lista">
          {p.itens.map((i, k) => (
            <LinhaProduto key={k} foto={i.foto_id} nome={i.nome} colunas={[{ titulo: "Quantidade", valor: comUnidade(qtd(i.quantidade), i.unidade) }, { titulo: "Preço", valor: fmt.valorUnit(i.valor_unit) }, { titulo: "Total", valor: brl(i.subtotal) }]} />
          ))}
          {p.itens_mais > 0 && <li className="mais">e mais {p.itens_mais} {p.itens_mais === 1 ? "item" : "itens"}</li>}
        </ul>
      </div>
      {(p.pagamento || p.notas?.length || p.entrega) && (
        <div className="qp-grid qp-sec">
          {p.pagamento && (
            <div>
              <h4>Pagamento</h4>
              <PagamentoCel p={p.pagamento} />
            </div>
          )}
          {etapa === "venda" && (
            <div>
              <h4>NF-e</h4>
              <NotaCel notas={p.notas} podeVer={false} />
            </div>
          )}
          {p.entrega && (
            <div>
              <h4>Entrega</h4>
              <EntregaCel e={p.entrega} />
            </div>
          )}
        </div>
      )}
      <div className="qp-foot">
        {aoSelecionar && (
          <button type="button" className="btn sm" onClick={() => (onClose(), aoSelecionar())}>
            <CheckSquare className="ic" /> Selecionar
          </button>
        )}
        <Link to={`${E.rota}/$id`} params={{ id }} state={daLista ? { daLista } : undefined} className="btn sm" onClick={onClose}>
          <Eye className="ic" /> Abrir
        </Link>
      </div>
    </>
  );
}

/** Cartão flutuante no computador; folha de baixo no toque. Fecha com Esc, clique fora, rolagem e ao tirar o mouse. */
export function PreviaRapida({ etapa, alvo, onClose, aoSelecionar, daLista }: { etapa: Etapa; alvo: AlvoPrevia | null; onClose: () => void; /** No celular, segurar a linha abre a prévia e é daqui que se entra na seleção. */ aoSelecionar?: (id: string) => void; /** A lista do celular marca a entrada do histórico para a seta do documento voltar a ela. */ daLista?: boolean }) {
  const modo = useModoUI();
  const ref = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<{ top: number; left: number } | null>(null);
  const sair = useRef<number | undefined>(undefined);
  const id = alvo?.id;
  useLayoutEffect(() => {
    if (!alvo?.el || modo !== "desktop") return;
    const el = alvo.el;
    const posiciona = () => {
      const b = el.getBoundingClientRect(); // A-01: retângulo e janela vêm em px da tela; o estilo é em px do zoom
      const h = ref.current?.offsetHeight ?? 320;
      setPos({ left: Math.max(8, Math.min(emCss(window.innerWidth) - 348, emCss(b.left) + 56)), top: Math.max(8, Math.min(emCss(b.top) - 12, emCss(window.innerHeight) - h - 8)) });
    };
    posiciona();
    // o conteúdo chega depois (carregamento) e muda a altura: reposiciona para não passar da borda de baixo
    const ro = typeof ResizeObserver === "undefined" || !ref.current ? null : new ResizeObserver(posiciona);
    if (ro && ref.current) ro.observe(ref.current);
    window.addEventListener("resize", posiciona);
    return () => {
      ro?.disconnect();
      window.removeEventListener("resize", posiciona);
    };
  }, [alvo, modo, id]);
  useEffect(() => {
    if (!alvo || modo !== "desktop") return;
    const esc = (e: KeyboardEvent) => e.key === "Escape" && (e.stopPropagation(), onClose(), alvo.teclado && alvo.el?.querySelector("a")?.focus());
    const fora = (e: PointerEvent) => !ref.current?.contains(e.target as Node) && !alvo.el?.contains(e.target as Node) && onClose();
    const sai = () => (sair.current = window.setTimeout(onClose, 160));
    const rolou = (e: Event) => !ref.current?.contains(e.target as Node) && onClose(); // rolar a própria prévia não a fecha
    const el = alvo.el;
    document.addEventListener("keydown", esc, true);
    document.addEventListener("pointerdown", fora);
    window.addEventListener("scroll", rolou, { passive: true, capture: true });
    if (!alvo.teclado) el?.addEventListener("pointerleave", sai);
    return () => {
      document.removeEventListener("keydown", esc, true);
      document.removeEventListener("pointerdown", fora);
      window.removeEventListener("scroll", rolou, true);
      el?.removeEventListener("pointerleave", sai);
      window.clearTimeout(sair.current);
    };
  }, [alvo, modo, onClose]);
  useEffect(() => {
    if (alvo?.teclado) ref.current?.focus({ preventScroll: true });
  }, [alvo, id]);
  if (!alvo) return null;
  if (modo !== "desktop")
    return (
      <Sheet open onClose={onClose} title={`Prévia do nº ${alvo.numero}`}>
        <div className="qp-folha" data-testid="previa-rapida">
          <ConteudoPrevia etapa={etapa} id={alvo.id} onClose={onClose} aoSelecionar={aoSelecionar && (() => aoSelecionar(alvo.id))} daLista={daLista} />
        </div>
      </Sheet>
    );
  return createPortal(
    <div
      ref={ref}
      className="qp open"
      role="dialog"
      tabIndex={-1}
      aria-label={`Prévia do nº ${alvo.numero}`}
      data-testid="previa-rapida"
      style={{ top: pos?.top ?? -9999, left: pos?.left ?? -9999 }}
      onPointerEnter={() => window.clearTimeout(sair.current)}
      onPointerLeave={() => !alvo.teclado && (sair.current = window.setTimeout(onClose, 160))}
      onKeyDown={(e) => {
        // o cartão fica no fim da página: sair dele com Tab volta ao número, em vez de cair fora do documento
        if (e.key !== "Tab") return;
        const abrir = ref.current?.querySelector<HTMLElement>(".qp-foot a");
        const fica = e.shiftKey ? false : !!abrir && document.activeElement === ref.current;
        if (fica) return;
        e.preventDefault();
        onClose();
        alvo.el?.querySelector("a")?.focus();
      }}
    >
      <ConteudoPrevia etapa={etapa} id={alvo.id} onClose={onClose} />
    </div>,
    document.body,
  );
}

